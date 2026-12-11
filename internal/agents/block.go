// Package agents owns the Managed block: the part of a hand-written agent guide between
// `<!-- BEGIN CAPCOM -->` and `<!-- END CAPCOM -->` that capcom writes, kept in the block file its
// callers name (AGENTS.md by default). The block is
// rendered deterministically from the top level of the Knowledge tree, whether the config
// declares a doing status, which its claim line needs, and whether the store's format keeps closed
// issues under .capcom/issues-closed/, which its map of the store names. A write splices it in by
// its markers, or appends it when absent, keeping every byte outside the markers and the file's
// line ending.
// Sync is the one way callers reconcile the block with the Knowledge tree: it reads the top level
// and inspects, refreshes or writes in one pass. The block is read and written only in a
// file inside the working tree: a block file that links outside it is never read or written. Guides
// checks that the other agent guides beside AGENTS.md (CLAUDE.md, GEMINI.md) reach the block, by
// being AGENTS.md through a link or by an `@AGENTS.md` import line, and appends that line to the
// ones that do not. When the block file is not AGENTS.md, AgentsGuide checks the same of AGENTS.md
// against the block file.
package agents

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/internal/knowledge"
	"github.com/airiclenz/capcom/internal/nodefile"
	"github.com/airiclenz/capcom/internal/nodestore"
	"github.com/airiclenz/capcom/internal/store"
	"github.com/airiclenz/capcom/internal/tree"
)

// FileName is AGENTS.md, at the working tree root: the block file unless the caller names another,
// and the file every other agent guide reaches.
const FileName = "AGENTS.md"

// The marker lines that delimit the Managed block.
const (
	BeginMarker = "<!-- BEGIN CAPCOM -->"
	EndMarker   = "<!-- END CAPCOM -->"
)

// Line endings the block is spliced in.
const (
	lineFeed       = "\n"
	carriageReturn = "\r"
	crlf           = carriageReturn + lineFeed
)

// newFilePermissions are the permissions of a newly created block file.
const newFilePermissions = 0o644

// blockHeader is the fixed part of the block between the begin marker and the command list.
const blockHeader = `<!-- Managed by capcom: run "capcom agents" to refresh. Edits inside these markers are overwritten. -->
## Issues and knowledge: capcom

capcom is the issue register of record for this repository. Issues and Knowledge Notes are
markdown files under ` + "`.capcom/`" + `, versioned with the code; track work there and nowhere else.

Without a ` + "`capcom`" + ` binary, install it from https://github.com/airiclenz/capcom#install.

`

// loopOpening is the command list up to the claim line: finding work, reading it and reading what it
// needs.
const loopOpening = "- `capcom next`: the most urgent ready issue, in full\n" +
	"- `capcom ready`: the issues ready to work on, most urgent first\n" +
	"- `capcom show <id>`: one issue in full, with what blocks it; `capcom show <id> --section acceptance` reads one section\n" +
	"- `capcom context <id>`: the issue with its deps, plan and the Notes that apply; run it before you start\n"

// claimLine is the claim line: capcom start claims the Issue and takes the Tree lock in one step.
const claimLine = "- `capcom start <id>`: claim it and take the Tree lock before you start\n"

// loopClosing is the command list after the claim line: the rest of the work loop, then the other
// commands, capcom apply beside capcom create and each search beside its outline, then where their
// flags are.
const loopClosing = "- `capcom log <id> <text>`: note progress as work lands\n" +
	"- `capcom close <id> --reason <text>`: close an issue; it names the issues this made ready\n" +
	"- `capcom finish <id> --reason <text>`: close it and free the Tree lock; it names the issue to work on next\n" +
	"- `capcom reopen <id> --reason <text>`: undo a close\n" +
	"- `capcom create --id <slug> --title <title> [--dep <id>]`: file a new issue\n" +
	"- `capcom apply <file>`: file a linked set of issues in one call, all or none\n" +
	"- `capcom dep add <id> <dep-id>`: make an issue wait for another; `capcom dep list <id>` shows both sides\n" +
	"- `capcom list <id>...`: the status of several issues in one call; `not found` means the id is free\n" +
	"- `capcom list --tree --depth 2`: the outline of the issues\n" +
	"- `capcom search <word>... --excerpt`: find issues by words in the id, title or body\n" +
	"- `capcom know tree`: the outline of the Knowledge tree; `capcom know show <id>...` reads one Note or several in one call\n" +
	"- `capcom know search <word>... --excerpt`: find Notes by words in the id, title or body\n" +
	"\n" +
	"Each command's flags are in `capcom <cmd> --help`.\n" +
	"\n"

// guidanceOpening is the paragraph of the block, after the command list, on what an issue's body
// holds.
const guidanceOpening = `An issue's body says what is wrong or wanted, why, and how to tell it is done (` + "`## Acceptance`" + `),
readable on its own; a plan says how and in what order.

`

// storeMap is the map of the store when every issue lives under .capcom/issues/: a store whose
// format keeps no closed issues apart.
const storeMap = `Where things are: an issue is ` + "`.capcom/issues/<id>.md`" + `, and its children sit in the directory
` + "`.capcom/issues/<id>/`" + ` beside it; Notes follow the same shape under ` + "`.capcom/knowledge/`" + `.
`

// closedRootStoreMap is the map of the store when closed issues live under .capcom/issues-closed/,
// each at the path it would have under .capcom/issues/ (store format 7 and above).
const closedRootStoreMap = `Where things are: an open issue is ` + "`.capcom/issues/<id>.md`" + `, and its children sit in the
directory ` + "`.capcom/issues/<id>/`" + ` beside it; a closed one sits at the same path under
` + "`.capcom/issues-closed/`" + `, and close and reopen move it. Notes follow the same shape under
` + "`.capcom/knowledge/`" + `.
`

// guidanceClosing is the rest of the guidance after the map of the store: that a capcom write is
// already validated and capcom check is for hand edits and merges, and the Standing Parent rule.
const guidanceClosing = `Prefer capcom commands: a capcom write is already validated, so ` + "`capcom check`" + ` is for after a
hand edit or a merge.

A standing issue (` + "`standing: true`" + ` in its file) only groups its children: never claim or close it.

`

// blockGuidance is the part of the block between the command list and the Tree lock paragraph:
// what an issue's body holds, the map of the store, naming .capcom/issues-closed/ for closed issues
// when isClosedRootInUse, that a capcom write is already validated and capcom check is for hand
// edits and merges, and the Standing Parent rule.
func blockGuidance(isClosedRootInUse bool) string {
	if isClosedRootInUse {
		return guidanceOpening + closedRootStoreMap + guidanceClosing
	}
	return guidanceOpening + storeMap + guidanceClosing
}

// lockOpening is the Tree lock paragraph up to its capcom start sentence: taking the lock with
// capcom lock acquire, and resuming it from the Lock token capcom keeps for the session.
const lockOpening = `Tree lock: before a change that spans several files or commits, it is recommended to claim this
worktree with ` + "`capcom lock acquire --purpose <text>`" + `. capcom keeps the Lock token for the session:
running the same acquire again resumes the lock after a restart or compaction and prints the token
again (or pass ` + "`--token <token>`" + `).
`

// lockStartSentence is the Tree lock paragraph's capcom start sentence, left out with the claim
// line when the config declares no doing status.
const lockStartSentence = "`capcom start <id>` takes the lock for an issue, and running the same start again resumes it too.\n"

// lockClosing is the Tree lock paragraph after its capcom start sentence: the holder's own capcom
// writes renew the lock, so touch is for work that outlasts the TTL without one; touch, release and
// check need no token from the holder process; and a capcom write is warned, never refused, while
// another session holds the lock, the holder's own writes staying silent (ADR 0016, ADR 0017).
const lockClosing = `Every capcom write you make under the lock renews it, so run ` + "`capcom lock touch`" + ` only when work
outlasts the lock's TTL (two hours by default) without one, and ` + "`capcom lock release`" + ` when done; in
the session that holds the lock neither needs a token. When ` + "`capcom lock check`" + ` exits 3, another
session holds this worktree: ask the user before editing it. The lock is signalled, not enforced: a
capcom write is never refused, and your own writes under your lock are silent. A write that warns,
naming the holder, means another session holds this worktree: ask the user before writing more.

`

// Headings of the Knowledge list.
const (
	knowledgeHeading = "Knowledge tree, top level:"
	noNotesLine      = "Knowledge tree, top level: no Notes yet."
)

// Shape is what of the store's config, beside the Knowledge tree's top level, shapes the block.
type Shape struct {
	// DoingStatus is the configured doing status, the empty string when the config declares none,
	// which leaves the claim line and the Tree lock paragraph's capcom start sentence out. Only
	// whether it is empty shapes the block, so renaming the doing status does not stale it.
	DoingStatus string
	// IsClosedRootInUse is a store whose format keeps closed issues under .capcom/issues-closed/
	// (store format 7 and above), which the map of the store then names. Below that format the
	// block is the one capcom rendered before the closed issues root existed.
	IsClosedRootInUse bool
}

// ShapeOf is the Shape of opened's config: its doing status, the empty string when it declares
// none, and whether its format keeps closed issues apart (store.Store.ClosedRootInUse).
func ShapeOf(opened *store.Store) Shape {
	doingStatus, _ := opened.Config.DefaultStatus(config.CategoryDoing)
	return Shape{DoingStatus: doingStatus, IsClosedRootInUse: opened.ClosedRootInUse()}
}

// Note is one top-level Note as the block lists it.
type Note struct {
	ID    string
	Title string
}

// State is what Sync found in the block file.
type State int

const (
	// StateAbsent is a block file without the block, no block file at all, or a block file that
	// links outside the working tree when the mode does not write.
	StateAbsent State = iota
	// StateCurrent is a block equal to what render produces now.
	StateCurrent
	// StateStale is a block that differs from what render produces now.
	StateStale
)

// Mode is what Sync does with the block once it knows its State.
type Mode int

const (
	// ModeInspect reports the State and writes nothing.
	ModeInspect Mode = iota
	// ModeRefresh rewrites a stale block only, leaving a block file without the block, or no
	// block file, as it is.
	ModeRefresh
	// ModeWrite brings the block up to date: a stale block is replaced, an absent one appended,
	// and a missing block file created, with its missing directories.
	ModeWrite
)

// Status is the block's State and, when the block is present, the 1-based line of its begin
// marker.
type Status struct {
	State State
	Line  int
	// IsOutside is a block file that links outside the working tree, which is not read: its State
	// is StateAbsent, though the file may hold the block.
	IsOutside bool
}

// Error is a block file whose markers cannot be told apart: a marker repeated, an end marker
// before the begin marker, or a begin marker never closed. Line is the offending marker's line.
// It is also a block file that cannot be read, being not a regular file or larger than 1 MiB, and
// one a write refuses because it, or the directory it would be created in, links outside the
// working tree; Line is 0 then. Path is the file's name in the working tree: the block file, or the
// agent guide Guides or AgentsGuide refuses to read.
type Error struct {
	Path    string
	Line    int
	Message string
}

// Error renders "path:line: message", or "path: message" when Line is 0.
func (e *Error) Error() string {
	if e.Line == 0 {
		return fmt.Sprintf("%s: %s", e.Path, e.Message)
	}
	return fmt.Sprintf("%s:%d: %s", e.Path, e.Line, e.Message)
}

// guidePath returns the AGENTS.md of the working tree at worktreeRoot, the default block file.
func guidePath(worktreeRoot string) string {
	return namedGuidePath(worktreeRoot, FileName)
}

// namedGuidePath returns the agent guide name, a path relative to the working tree in slash form,
// of the working tree at worktreeRoot.
func namedGuidePath(worktreeRoot, name string) string {
	return filepath.Join(worktreeRoot, filepath.FromSlash(name))
}

// topNotes reads the top level of the Knowledge tree in knowledgeDir, ordered by id, straight from
// the files. A retired Note is left out, and with it its whole subtree, and so is a Note labelled
// knowledge.LabelBackground. A Note file the Note reader judges unusable (one that
// nodefile.ReadRegularFile refuses unread, that does not parse, or whose fields or aliases do not
// validate) is left out, as the index leaves it out of `capcom know tree`, and so is one a load
// problem names (a duplicate id or alias, an invalid or repeated alias); `capcom check` reports
// each. It fails only when the tree or a Note file cannot be read.
func topNotes(knowledgeDir string) ([]Note, error) {
	reader := nodestore.NoteReader()
	readings := map[string]nodestore.Reading[knowledge.Note]{}
	readContent := func(path string) (tree.Content, error) {
		// The findings are not reported here, so the path relative to knowledgeDir names them.
		reading, err := reader.Read(path, filepath.ToSlash(relativeTo(knowledgeDir, path)))
		if err != nil {
			return tree.Content{}, fmt.Errorf("%s: %w", path, err)
		}
		readings[path] = reading
		return contentOf(reading), nil
	}
	loaded, err := tree.LoadContent([]string{knowledgeDir}, "note", readContent)
	var problems tree.Errors
	if err != nil && !errors.As(err, &problems) {
		return nil, err
	}
	isNamed := map[string]bool{}
	for _, problem := range problems {
		isNamed[problem.Path] = true
		isNamed[problem.Other] = true
	}

	var notes []Note
	for _, node := range loaded.Nodes() {
		if node.ParentID != "" || isNamed[node.Path] {
			continue
		}
		reading := readings[node.Path]
		note := reading.Node
		if !reading.IsUsable() || note.IsRetired || knowledge.IsBackground(note.Labels) {
			continue
		}
		notes = append(notes, Note{ID: node.ID, Title: note.Title})
	}
	return notes, nil
}

// contentOf is the tree.Content of a Note file the Note reader read as reading: unread when the
// read was refused, its recovered aliases when it does not parse, and its aliases and usable
// verdict when it parses.
func contentOf(reading nodestore.Reading[knowledge.Note]) tree.Content {
	switch {
	case !reading.IsRead():
		return tree.Content{Parse: tree.UnreadFile}
	case !reading.IsParsed():
		return tree.Content{Aliases: reading.Aliases, Parse: tree.UnparsedFile}
	default:
		return tree.Content{Aliases: reading.Aliases, Parse: tree.ParsedFile, IsUsable: reading.IsUsable()}
	}
}

// relativeTo returns path relative to dir, or path itself when it cannot be made relative.
func relativeTo(dir, path string) string {
	relative, err := filepath.Rel(dir, path)
	if err != nil {
		return path
	}
	return relative
}

// render returns the block for notes and shape, the begin and end markers included, with LF line
// endings and no line ending after the end marker. The claim line and the Tree lock paragraph's
// capcom start sentence name capcom start, and are left out when shape.DoingStatus is empty, the
// config declaring no doing status; any other doing status renders the same block. The map of the
// store names .capcom/issues-closed/ when shape.IsClosedRootInUse. Titles are flattened onto one
// line.
func render(notes []Note, shape Shape) string {
	var block strings.Builder
	block.WriteString(BeginMarker + lineFeed)
	block.WriteString(blockHeader)
	block.WriteString(loopOpening)
	if shape.DoingStatus != "" {
		block.WriteString(claimLine)
	}
	block.WriteString(loopClosing)
	block.WriteString(blockGuidance(shape.IsClosedRootInUse))
	block.WriteString(lockOpening)
	if shape.DoingStatus != "" {
		block.WriteString(lockStartSentence)
	}
	block.WriteString(lockClosing)
	if len(notes) == 0 {
		block.WriteString(noNotesLine + lineFeed)
	} else {
		block.WriteString(knowledgeHeading + lineFeed + lineFeed)
		for _, note := range notes {
			block.WriteString("- `" + note.ID + "`: " + flatten(note.Title) + lineFeed)
		}
	}
	block.WriteString(EndMarker)
	return block.String()
}

// inspect reads blockFile, a path relative to worktreeRoot in slash form, and reports whether its
// block is absent, current or stale against notes and shape. A missing file is StateAbsent,
// and so is one that links outside the working tree, which is not read. Line endings are ignored in
// the comparison, so a CRLF file holding the current block is current. It fails with an *Error on
// markers that cannot be told apart and on a file that is not a regular file or is larger than
// 1 MiB, and when the file cannot be read.
func inspect(worktreeRoot, blockFile string, notes []Note, shape Shape) (Status, error) {
	return reconcile(worktreeRoot, blockFile, notes, shape, ModeInspect)
}

// write brings the block of blockFile, a path relative to worktreeRoot in slash form, up to date
// with notes and shape and returns the Status found before writing. A stale block is replaced
// in place, an absent one is appended after a blank line, and a missing file is created holding the
// block alone, its missing directories with it; a current block leaves the file untouched. Every
// byte outside the markers is kept, and the block takes the file's line ending (CRLF when the file
// has any). It fails as inspect does, and when the file cannot be written. A block file that links
// outside the working tree, or a missing one whose directory does, fails it with an *Error, the
// file it links to neither read nor written.
func write(worktreeRoot, blockFile string, notes []Note, shape Shape) (Status, error) {
	return reconcile(worktreeRoot, blockFile, notes, shape, ModeWrite)
}

// Sync reconciles the block of blockFile, a path relative to worktreeRoot in slash form (FileName
// for AGENTS.md), with the top level of the Knowledge tree in knowledgeDir and with shape, what of
// the store's config shapes the block (see Shape), as mode says, and returns the Status found before
// any write. It reads the file once: the Status it reports is the one it acted on. It fails as
// topNotes does, as inspect does, and, when mode writes, as write does. A block file that links
// outside the working tree is never read: ModeWrite fails as write does, and the other modes report
// StateAbsent with IsOutside set. Every error names blockFile.
func Sync(worktreeRoot, blockFile, knowledgeDir string, shape Shape, mode Mode) (Status, error) {
	notes, err := topNotes(knowledgeDir)
	if err != nil {
		return Status{}, err
	}
	return reconcile(worktreeRoot, blockFile, notes, shape, mode)
}

// reconcile resolves blockFile, a path relative to worktreeRoot in slash form, reads it, finds its
// block's Status against notes and shape and, when mode calls for it, writes the block render
// produces for them to the same file. A block file that links outside the working tree is neither
// read nor written, and a missing one is not created in a directory that links outside it.
func reconcile(worktreeRoot, blockFile string, notes []Note, shape Shape, mode Mode) (Status, error) {
	blockFile = slashPath(blockFile)
	file, err := resolveBlockFile(worktreeRoot, blockFile, mode)
	if err != nil {
		return Status{}, err
	}
	if file.isOutside {
		return Status{State: StateAbsent, IsOutside: true}, nil
	}

	content, err := readGuide(file)
	if err != nil {
		return Status{}, err
	}
	span, err := findBlock(blockFile, content)
	if err != nil {
		return Status{}, err
	}
	block := render(notes, shape)
	status := statusOf(content, span, block)
	if !mode.writes(status.State) {
		return status, nil
	}
	spliced := splice(content, span, block)
	err = nodefile.WriteFileAtomicVerbatim(file.path, bytes.NewReader(spliced), file.perm)
	if err != nil {
		return status, fmt.Errorf("%s: %w", blockFile, err)
	}
	return status, nil
}

// resolveBlockFile resolves blockFile, a path relative to worktreeRoot in slash form, as reconcile
// reads and writes it. When mode writes, a block file outside the working tree, or a missing one
// whose nearest existing directory lies outside it, fails with the outsideError naming blockFile;
// any other error is wrapped naming blockFile.
func resolveBlockFile(worktreeRoot, blockFile string, mode Mode) (guideFile, error) {
	file, err := resolveGuide(worktreeRoot, blockFile)
	if err != nil {
		return guideFile{}, fmt.Errorf("%s: %w", blockFile, err)
	}
	if mode != ModeWrite {
		return file, nil
	}
	if file.isOutside {
		return guideFile{}, outsideError(blockFile, file.path)
	}
	if !file.isMissing {
		return file, nil
	}

	// A missing block file is created with its directories: refuse a directory that leads outside.
	directory, err := existingDirectory(filepath.Dir(file.path))
	if err != nil {
		return guideFile{}, fmt.Errorf("%s: %w", blockFile, err)
	}
	isInside, err := isInsideTree(worktreeRoot, directory)
	if err != nil {
		return guideFile{}, fmt.Errorf("%s: %w", blockFile, err)
	}
	if !isInside {
		return guideFile{}, outsideError(blockFile, directory)
	}
	return file, nil
}

// existingDirectory returns directory, its links resolved, or the nearest of its ancestors that
// exists when it does not.
func existingDirectory(directory string) (string, error) {
	for {
		resolved, err := filepath.EvalSymlinks(directory)
		if !errors.Is(err, fs.ErrNotExist) {
			return resolved, err
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			return "", err
		}
		directory = parent
	}
}

// slashPath is name, a path relative to the working tree, cleaned and in slash form.
func slashPath(name string) string {
	return path.Clean(filepath.ToSlash(name))
}

// guideFile is the file an agent guide of a working tree, AGENTS.md or another, is read from and
// written to.
type guideFile struct {
	// name is the guide's path relative to the working tree, in slash form, as errors name it.
	name string
	// path is the guide's resolved target, so a symlinked guide stays a link, or the guide's own
	// path when it is missing.
	path string
	// perm is the mode a write keeps: the target's, or newFilePermissions for a missing guide.
	perm fs.FileMode
	// isMissing is a guide that does not exist, or whose link dangles: it reads as no content.
	isMissing bool
	// isOutside is a guide whose target lies outside the working tree; perm is unset then.
	isOutside bool
}

// resolveGuide resolves the agent guide name, a path relative to worktreeRoot in slash form, to the
// file it is read from and written to. A missing guide, or one whose link dangles, is the guide's
// own path with newFilePermissions. A target outside the working tree is marked isOutside and is
// not touched.
func resolveGuide(worktreeRoot, name string) (guideFile, error) {
	path := namedGuidePath(worktreeRoot, name)
	target, err := filepath.EvalSymlinks(path)
	if errors.Is(err, fs.ErrNotExist) {
		return guideFile{name: name, path: path, perm: newFilePermissions, isMissing: true}, nil
	}
	if err != nil {
		return guideFile{}, err
	}

	isInside, err := isInsideTree(worktreeRoot, target)
	if err != nil {
		return guideFile{}, err
	}
	if !isInside {
		return guideFile{name: name, path: target, isOutside: true}, nil
	}
	info, err := os.Stat(target)
	if err != nil {
		return guideFile{}, err
	}
	return guideFile{name: name, path: target, perm: info.Mode().Perm()}, nil
}

// isInsideTree reports whether target, a path with its links resolved, lies inside the working tree
// at worktreeRoot, its links resolved too. It fails when worktreeRoot cannot be resolved.
func isInsideTree(worktreeRoot, target string) (bool, error) {
	root, err := filepath.EvalSymlinks(worktreeRoot)
	if err != nil {
		return false, err
	}
	relative, err := filepath.Rel(root, target)
	if err != nil {
		// Rel fails only on paths it cannot relate, such as ones on different volumes: outside.
		return false, nil
	}
	return filepath.IsLocal(relative), nil
}

// outsideError is the refusal of a write to the block file name, which links to target, outside
// the working tree, or would be created in it.
func outsideError(name, target string) *Error {
	return &Error{
		Path:    name,
		Message: "links to " + target + ", outside the working tree; the capcom block is not read or written",
	}
}

// writes reports whether mode rewrites a block found in state.
func (m Mode) writes(state State) bool {
	switch {
	case state == StateCurrent:
		return false
	case m == ModeWrite:
		return true
	case m == ModeRefresh:
		return state == StateStale
	default:
		return false
	}
}

// statusOf compares the block span locates in content with block, the one render produces now,
// carriage returns stripped.
func statusOf(content []byte, span blockSpan, block string) Status {
	if !span.isFound {
		return Status{State: StateAbsent}
	}
	existing := strings.ReplaceAll(string(content[span.start:span.end]), carriageReturn, "")
	if existing == block {
		return Status{State: StateCurrent, Line: span.line}
	}
	return Status{State: StateStale, Line: span.line}
}

// readGuide reads the file guide resolved to through nodefile.ReadRegularFile, returning nil content
// when the guide is missing or its file no longer exists. A file that is not a regular file, or is
// larger than 1 MiB, is refused with an *Error naming the guide, without blocking or reading it
// whole.
func readGuide(guide guideFile) ([]byte, error) {
	if guide.isMissing {
		return nil, nil
	}
	content, err := nodefile.ReadRegularFile(guide.path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil
	case errors.Is(err, tree.ErrNotRegular):
		return nil, unreadableError(guide.name, tree.ErrNotRegular)
	case errors.Is(err, tree.ErrTooLarge):
		return nil, unreadableError(guide.name, tree.ErrTooLarge)
	case err != nil:
		return nil, fmt.Errorf("%s: %w", guide.name, err)
	}
	return content, nil
}

// unreadableError is the refusal of the guide name that the guarded reader refused with refusal,
// its message the refusal's own text.
func unreadableError(name string, refusal error) *Error {
	return &Error{Path: name, Message: refusal.Error()}
}

// blockSpan locates the block in a file: from the start of the begin marker to the end of the end
// marker, before its line ending. line is the begin marker's 1-based line.
type blockSpan struct {
	isFound bool
	start   int
	end     int
	line    int
}

// findBlock scans content, the file name in the working tree, for the marker lines, a marker being
// a line that is exactly the marker apart from surrounding white space. Its *Error names name.
func findBlock(name string, content []byte) (blockSpan, error) {
	var span blockSpan
	isEnded := false
	offset := 0
	for number := 1; offset < len(content); number++ {
		lineEnd := bytes.IndexByte(content[offset:], '\n')
		next := offset + lineEnd + 1
		if lineEnd < 0 {
			next = len(content)
		}
		line := string(content[offset:next])
		switch text := strings.TrimSpace(line); {
		case text == BeginMarker && span.isFound:
			return blockSpan{}, markerError(name, number, "a second "+BeginMarker+"; keep one capcom block")
		case text == BeginMarker:
			span = blockSpan{isFound: true, start: offset + strings.Index(line, BeginMarker), line: number}
		case text == EndMarker && isEnded:
			return blockSpan{}, markerError(name, number, "a second "+EndMarker+"; keep one capcom block")
		case text == EndMarker && !span.isFound:
			return blockSpan{}, markerError(name, number, EndMarker+" without a "+BeginMarker+" before it")
		case text == EndMarker:
			span.end = offset + strings.Index(line, EndMarker) + len(EndMarker)
			isEnded = true
		}
		offset = next
	}
	if span.isFound && !isEnded {
		return blockSpan{}, markerError(name, span.line, BeginMarker+" is never closed by "+EndMarker)
	}
	return span, nil
}

// markerError is the *Error of the file name whose marker at line cannot be told apart.
func markerError(name string, line int, message string) *Error {
	return &Error{Path: name, Line: line, Message: message}
}

// splice puts block, given with LF line endings, into content in place of span, or appends it
// after a blank line when span is not found. The block takes content's line ending.
func splice(content []byte, span blockSpan, block string) []byte {
	lineEnding := lineFeed
	if bytes.Contains(content, []byte(crlf)) {
		lineEnding = crlf
		block = strings.ReplaceAll(block, lineFeed, crlf)
	}
	if span.isFound {
		spliced := make([]byte, 0, len(content)+len(block))
		spliced = append(spliced, content[:span.start]...)
		spliced = append(spliced, block...)
		return append(spliced, content[span.end:]...)
	}

	var appended bytes.Buffer
	appended.Write(content)
	if len(content) > 0 {
		if !bytes.HasSuffix(content, []byte(lineFeed)) {
			appended.WriteString(lineEnding)
		}
		appended.WriteString(lineEnding)
	}
	appended.WriteString(block + lineEnding)
	return appended.Bytes()
}

// lineBreaks flattens a title onto one line.
var lineBreaks = strings.NewReplacer(crlf, " ", lineFeed, " ", carriageReturn, " ")

// flatten puts text onto one line.
func flatten(text string) string {
	return lineBreaks.Replace(text)
}
