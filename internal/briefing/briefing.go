package briefing

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/airiclenz/capcom/internal/agents"
	"github.com/airiclenz/capcom/internal/boardlink"
	"github.com/airiclenz/capcom/internal/check"
	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/internal/diagnose"
	"github.com/airiclenz/capcom/internal/elsewhere"
	"github.com/airiclenz/capcom/internal/index"
	"github.com/airiclenz/capcom/internal/lock"
	"github.com/airiclenz/capcom/internal/store"
	"github.com/airiclenz/capcom/internal/websrv"
)

// The sources Compose reads through a seam, so a test can make one fail or panic.
var (
	// openIndex opens the index readWork reads.
	openIndex = index.Open
	// readyList is the Ready-list readWork reads.
	readyList = ReadyList
	// listIssues is the index query readWork reads the doing issues with.
	listIssues = (*index.Index).List
	// runCheck is the check readHealth runs.
	runCheck = check.Run
)

// Section names the source of one Failure of the Briefing.
type Section string

// The sections a Failure names, in the order Compose reads their sources.
const (
	SectionStore     Section = "store"
	SectionIndex     Section = "index"
	SectionReady     Section = "ready"
	SectionDoing     Section = "doing"
	SectionLocks     Section = "locks"
	SectionCheck     Section = "check"
	SectionElsewhere Section = "elsewhere"
	SectionBoard     Section = "board"
	SectionWebUI     Section = "web ui"
	// SectionInternal is a defect in Compose itself, recovered from a panic.
	SectionInternal Section = "prime"
)

// Failure is one source of the Briefing that could not be read.
type Failure struct {
	Section Section
	Err     error
}

// Briefing is what capcom tells an agent at the start of a session, as data. A section is nil when
// its source failed; the failure is then one of Failures.
type Briefing struct {
	// Work is the Ready work and the issues in progress, nil when the store, the index, the
	// Ready-list or the doing query failed.
	Work *Work
	// LockOverview is the Lock overview of the repository, with the state of the worktree the
	// store belongs to: nil when the lock directory could not be listed.
	LockOverview *lock.Overview
	// Health is what check found, nil when check failed.
	Health *Health
	// Elsewhere is the issue changes on other branches, nil when there are none.
	Elsewhere []elsewhere.Entry
	// HasDoingStatus is whether the store's config.yaml declares a doing status, which capcom
	// start needs; false when the store could not be opened.
	HasDoingStatus bool
	// AgentsFileWithoutBlock is the configured block file (agents.file) when it holds no Managed
	// block: it is missing, or carries no capcom markers. It is the empty string when the file
	// holds the block, current or stale, when it links outside the working tree, and when it could
	// not be read or its markers cannot be told apart, which capcom check reports.
	AgentsFileWithoutBlock string
	// WebUI is the URL of the web UI live for this worktree, as the WithWebUI reader returned it:
	// the empty string when none is live, when the reader failed and when Compose was given none.
	WebUI string
	// Board is the board this worktree hosts and the one it joined, as their records say: nil when
	// it hosts no live board and keeps no join record, and when neither record could be read.
	Board *Board
	// Failures are in the order Compose reads the sources: store, index, ready, doing, locks (one
	// per invalid or unreadable lock record when the rest were listed), check, then one per
	// Elsewhere scan warning, worded as the scan wrote it, then board (one per record that cannot
	// be read), then web ui.
	Failures []Failure
}

// Board is what this worktree's board records say, read without a network call.
type Board struct {
	// Hosting is the address of the live board this worktree hosts, the text of its server's
	// Instance.URL with the token: the empty string when it hosts none.
	Hosting string
	// Joined is the board this worktree joined, nil when it keeps no join record.
	Joined *BoardJoin
}

// BoardJoin is the join record's default name and what that name last saw on the board.
type BoardJoin struct {
	// Name is the default name post, read and wait use.
	Name string
	// Unread is the count of messages unread for Name in the last reply.
	Unread int
	// Seen is when that reply arrived.
	Seen time.Time
}

// Work is the Briefing's issue sections, each in Ready-list order.
type Work struct {
	// ReadyPlanned is the Ready issues that carry a plan.
	ReadyPlanned []index.Entry
	// ReadyUnplanned is the Ready issues without one.
	ReadyUnplanned []index.Entry
	// Doing is the issues whose status is in the doing category.
	Doing []index.Entry
}

// Health is the store's check result as the Briefing shows it.
type Health struct {
	// BrokenRefs is the check problems of Note refs that name no file, never nil.
	BrokenRefs []check.Problem
	// UnsharedRefs is the check problems of Note refs that resolve here but name a path a clone
	// lacks, never nil.
	UnsharedRefs []check.Problem
	// ProblemCount counts every check problem, the broken and unshared refs included.
	ProblemCount int
}

// WebUIReader reads the URL of the web UI live for the worktree s belongs to: the empty string
// when none is live.
type WebUIReader func(s *store.Store) (url string, err error)

// Option adds an optional source to Compose.
type Option func(*composeOptions)

// composeOptions is the optional sources Compose reads.
type composeOptions struct {
	readWebUI WebUIReader
}

// WithWebUI makes Compose read Briefing.WebUI through read, as its last source, once the store is
// open. The caller supplies the reader, so briefing needs nothing of the web UI.
func WithWebUI(read WebUIReader) Option {
	return func(options *composeOptions) { options.readWebUI = read }
}

// Compose reads the Briefing of the store cwd belongs to, with lock ages and the Elsewhere window
// measured back from now, and the optional sources opts add. It never fails: a source that cannot be read leaves its section out and
// becomes one Failure, and a store that cannot be opened leaves every section out. Even a defect
// becomes a Failure of SectionInternal, so a Briefing never costs a session its start.
//
// Once the store is open, its sources are read concurrently, each into its own part, and the parts
// are joined in source order, so the Briefing is the one a sequential read would compose. A
// source that panics leaves every section out: the Failures are those of the sources before it and
// its own, then the one of SectionInternal.
func Compose(cwd string, now time.Time, opts ...Option) (composed Briefing) {
	defer func() {
		if recovered := recover(); recovered != nil {
			composed = internalFailure(composed.Failures, recovered)
		}
	}()

	s, err := store.Open(cwd)
	if err != nil {
		composed.fail(SectionStore, err)
		return composed
	}
	_, composed.HasDoingStatus = s.Config.DefaultStatus(config.CategoryDoing)
	var options composeOptions
	for _, opt := range opts {
		opt(&options)
	}
	sources := []func(part *Briefing){
		func(part *Briefing) { part.readWork(s) },
		func(part *Briefing) { part.readLocks(s) },
		func(part *Briefing) { part.readHealth(s) },
		func(part *Briefing) { part.scanElsewhere(s, now) },
		func(part *Briefing) { part.readAgentsBlock(s) },
		func(part *Briefing) { part.readBoard(s) },
	}
	if options.readWebUI != nil {
		sources = append(sources, func(part *Briefing) { part.readWebUI(s, options.readWebUI) })
	}
	parts := readSources(sources...)
	for _, part := range parts {
		composed.Failures = append(composed.Failures, part.Failures...)
		if part.recovered != nil {
			return internalFailure(composed.Failures, part.recovered)
		}
		composed.absorb(part.Briefing)
	}
	return composed
}

// sourcePart is what one source of the Briefing read, with the value of the panic it was
// recovered from, nil when it did not panic.
type sourcePart struct {
	Briefing
	recovered any
}

// readSources runs every source at once, each into its own part, and returns the parts in the
// order of sources once every source is done. A source that panics leaves the recovered value on
// its part.
func readSources(sources ...func(part *Briefing)) []sourcePart {
	parts := make([]sourcePart, len(sources))
	var readers sync.WaitGroup
	for i, read := range sources {
		readers.Go(func() {
			// Each reader writes only its own part, so no two share one.
			defer func() { parts[i].recovered = recover() }()
			read(&parts[i].Briefing)
		})
	}
	readers.Wait()
	return parts
}

// absorb sets b's sections from the ones part read, leaving the sections part left out.
func (b *Briefing) absorb(part Briefing) {
	if part.Work != nil {
		b.Work = part.Work
	}
	if part.LockOverview != nil {
		b.LockOverview = part.LockOverview
	}
	if part.Health != nil {
		b.Health = part.Health
	}
	if part.Elsewhere != nil {
		b.Elsewhere = part.Elsewhere
	}
	if part.AgentsFileWithoutBlock != "" {
		b.AgentsFileWithoutBlock = part.AgentsFileWithoutBlock
	}
	if part.WebUI != "" {
		b.WebUI = part.WebUI
	}
	if part.Board != nil {
		b.Board = part.Board
	}
}

// readBoard sets Board from the two board records of s's worktree, the live hosted one and the
// join record, and never dials the board. A record that cannot be read is one Failure of
// SectionBoard, and Board keeps what the other record says.
func (b *Briefing) readBoard(s *store.Store) {
	dir := index.Dir(s)
	var board Board
	instance, isHosting, err := websrv.Live(boardlink.HostedRecordPath(dir))
	if err != nil {
		b.fail(SectionBoard, err)
	} else if isHosting {
		board.Hosting = instance.URL()
	}
	record, isJoined, err := boardlink.ReadRecord(boardlink.JoinRecordPath(dir))
	if err != nil {
		b.fail(SectionBoard, err)
	} else if isJoined {
		state := record.Names[record.Name]
		board.Joined = &BoardJoin{Name: record.Name, Unread: state.Unread, Seen: state.Seen}
	}
	if board.Hosting != "" || board.Joined != nil {
		b.Board = &board
	}
}

// readWebUI sets WebUI through read; a read that fails is one Failure of SectionWebUI.
func (b *Briefing) readWebUI(s *store.Store, read WebUIReader) {
	url, err := read(s)
	if err != nil {
		b.fail(SectionWebUI, err)
		return
	}
	b.WebUI = url
}

// internalFailure returns the Briefing of a defect recovered as recovered: every section left
// out, failures followed by one of SectionInternal.
func internalFailure(failures []Failure, recovered any) Briefing {
	return Briefing{Failures: append(failures, Failure{
		Section: SectionInternal,
		Err:     fmt.Errorf("internal error: %v", recovered),
	})}
}

// fail records that section's source failed with err.
func (b *Briefing) fail(section Section, err error) {
	b.Failures = append(b.Failures, Failure{Section: section, Err: err})
}

// readWork sets Work from the refreshed index: the Ready-list split planned and unplanned, an issue
// being planned only when its plan resolves to a file (isPlanned), and the issues in a doing
// status.
func (b *Briefing) readWork(s *store.Store) {
	// The refresh report Open leaves on Report is never read on purpose: its warnings are the
	// findings of the per-file verdicts that left files out of the index, which check reports
	// too, so readHealth already counts each of them in ProblemCount. Repeating them would flood
	// the session start with one line per broken file.
	opened, err := openIndex(s, index.ModeRefresh)
	if errors.Is(err, index.ErrBusy) {
		// A busy index needs a retry, not a rebuild: its message already says so.
		b.fail(SectionIndex, err)
		return
	}
	if err != nil {
		b.fail(SectionIndex, fmt.Errorf("%w; run capcom reindex", err))
		return
	}
	defer func() {
		if err := opened.Close(); err != nil {
			b.fail(SectionIndex, err)
		}
	}()

	ready, err := readyList(opened, s.Config, ReadyOptions{})
	if err != nil {
		b.fail(SectionReady, err)
		return
	}
	doing, err := listIssues(opened, index.Filter{Categories: []config.Category{config.CategoryDoing}})
	if err != nil {
		b.fail(SectionDoing, err)
		return
	}
	work := &Work{Doing: doing}
	for _, item := range ready {
		if isPlanned(s.Config, s.WorktreeRoot, item.Entry.Plan) {
			work.ReadyPlanned = append(work.ReadyPlanned, item.Entry)
		} else {
			work.ReadyUnplanned = append(work.ReadyUnplanned, item.Entry)
		}
	}
	b.Work = work
}

// readLocks sets LockOverview to the Lock overview with s's worktree's state; each lock record
// that is invalid or cannot be read becomes one Failure of SectionLocks.
func (b *Briefing) readLocks(s *store.Store) {
	overview, err := lock.ForWorktree(s).Overview()
	if err != nil {
		b.fail(SectionLocks, err)
		return
	}
	b.LockOverview = &overview
	for _, problem := range overview.Problems {
		b.fail(SectionLocks, problem)
	}
}

// readHealth sets Health from a check of the opened store s.
func (b *Briefing) readHealth(s *store.Store) {
	problems, err := runCheck(s)
	if err != nil {
		b.fail(SectionCheck, err)
		return
	}
	health := &Health{
		BrokenRefs:   []check.Problem{},
		UnsharedRefs: []check.Problem{},
		ProblemCount: len(problems),
	}
	for _, problem := range problems {
		switch problem.Code {
		case diagnose.BrokenRef:
			health.BrokenRefs = append(health.BrokenRefs, problem)
		case diagnose.UnsharedRef:
			health.UnsharedRefs = append(health.UnsharedRefs, problem)
		}
	}
	b.Health = health
}

// scanElsewhere sets Elsewhere from a scan of the issue tree on other branches, within the
// store's Elsewhere window, below both issue roots whatever the store's format. A store outside its
// worktree has no pathspec, so nothing is scanned.
func (b *Briefing) scanElsewhere(s *store.Store, now time.Time) {
	pathspecs := s.IssuesPathspec()
	if pathspecs == nil {
		return
	}
	report := elsewhere.Scan(elsewhere.Options{
		WorktreeRoot: s.WorktreeRoot,
		Pathspecs:    pathspecs,
		Days:         s.Config.Elsewhere.Days,
		Now:          now,
		Roots: elsewhere.Roots{
			Open:   s.Relative(s.IssuesDir()),
			Closed: s.Relative(s.IssuesClosedDir()),
		},
	})
	b.Elsewhere = report.Entries
	for _, warning := range report.Warnings {
		b.fail(SectionElsewhere, errors.New(warning))
	}
}

// readAgentsBlock sets AgentsFileWithoutBlock when the block file of the opened store s holds no
// Managed block: it is missing or carries no capcom markers. A block file that links outside the
// working tree sets nothing, and neither does any error, a block file whose markers cannot be told
// apart included: capcom check reports, or fails on, the same inspection.
func (b *Briefing) readAgentsBlock(s *store.Store) {
	blockFile := s.Config.Agents.File
	status, err := agents.Sync(s.WorktreeRoot, blockFile, s.KnowledgeDir(), agents.ShapeOf(s), agents.ModeInspect)
	if err != nil || status.State != agents.StateAbsent || status.IsOutside {
		return
	}
	b.AgentsFileWithoutBlock = blockFile
}
