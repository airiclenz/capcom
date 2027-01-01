package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/airiclenz/capcom/internal/briefing"
	"github.com/airiclenz/capcom/internal/check"
	"github.com/airiclenz/capcom/internal/cli/output"
	"github.com/airiclenz/capcom/internal/index"
	"github.com/airiclenz/capcom/internal/lock"
	"github.com/airiclenz/capcom/internal/proc"
	"github.com/airiclenz/capcom/internal/store"
	"github.com/airiclenz/capcom/internal/uiweb"
	"github.com/airiclenz/capcom/internal/websrv"
)

const kindPrime = "prime"

// flagAdditionalContext makes capcom prime print the Briefing as the JSON a GitHub Copilot
// sessionStart hook reads (writeAdditionalContext).
const flagAdditionalContext = "additional-context"

// The advice the Briefing gives on this worktree's Tree lock, one line per state. A free, held or
// stale lock has a second form, WithStart, for a store whose config.yaml declares a doing status:
// it also names capcom start, which takes the lock for an Issue and resumes it when run again. A
// held or stale lock whose holder process the caller descends from gets worktreeLockOwn instead,
// with the lock's purpose.
const (
	worktreeLockFree = "this worktree: free; before a multi-file change run " +
		"capcom lock acquire --purpose <text>"
	worktreeLockFreeWithStart = worktreeLockFree + ", or capcom start <id> for an issue"
	worktreeLockHeld          = "this worktree: held; if it is yours, run the same " +
		"capcom lock acquire --purpose <text> again to resume it (or pass --token <token>), " +
		"otherwise ask the user before editing it"
	worktreeLockHeldWithStart = "this worktree: held; if it is yours, run the same " +
		"capcom lock acquire --purpose <text> or capcom start <id> again to resume it " +
		"(or pass --token <token>), otherwise ask the user before editing it"
	worktreeLockStale = "this worktree: stale; if it is yours, run the same acquire again to " +
		"resume it (or pass --token <token>), otherwise ask the user before editing it"
	worktreeLockStaleWithStart = "this worktree: stale; if it is yours, run the same acquire or start " +
		"again to resume it (or pass --token <token>), otherwise ask the user before editing it"
	worktreeLockInvalid = "this worktree: invalid; its lock record does not parse, so acquire fails; " +
		"ask the user before capcom lock break frees it"
	worktreeLockUnreadable = "this worktree: unreadable; its lock record cannot be read; " +
		"ask the user before editing it"
	worktreeLockOwn = "this worktree: held by this session (%s)"
)

// webUILine is the Briefing's line on the web UI live for this worktree, its URL in place of %s.
const webUILine = "web ui: %s\n"

// The Briefing's lines on this worktree's boards: the live board it hosts, its address in place
// of %s, and the board it joined, with the join record's default name, that name's last-seen
// unread count and how long ago it was seen.
const (
	primeBoardHostingLine = "board: hosting %s\n"
	primeBoardJoinedLine  = "board: joined as %s, %d unread (seen %s ago)\n"
)

// agentsBlockMissingLine is the Briefing's line on a block file (agents.file) that holds no
// Managed block, the file's name in place of %s.
const agentsBlockMissingLine = "agent guide: no capcom block in %s; run capcom agents so every agent " +
	"learns the commands, or install the capcom Claude Code plugin\n"

// agentsBlockMissing is the agents_block value of a block file that holds no Managed block.
const agentsBlockMissing = "missing"

// primeListCap is how many issues each Ready list of the Briefing shows; the count covers all.
const primeListCap = 15

// primeData is the --json data of capcom prime. A section whose source failed is left out, and the
// failure is one of the envelope's warnings.
type primeData struct {
	ReadyPlanned   *primeListData  `json:"ready_planned,omitempty"`
	ReadyUnplanned *primeListData  `json:"ready_unplanned,omitempty"`
	Doing          []issueData     `json:"doing,omitzero"`
	Locks          []lockData      `json:"locks,omitzero"`
	Worktree       *primeWorktree  `json:"worktree,omitempty"`
	WebUI          string          `json:"web_ui,omitempty"`
	Board          *primeBoard     `json:"board,omitempty"`
	BrokenRefs     []check.Problem `json:"broken_refs,omitzero"`
	UnsharedRefs   []check.Problem `json:"unshared_refs,omitzero"`
	CheckProblems  *int            `json:"check_problems,omitempty"`
	AgentsBlock    string          `json:"agents_block,omitempty"`
}

// primeWorktree is the Tree lock state of this worktree: its key, its state as the text names it,
// and the advice, the text's `this worktree:` line.
type primeWorktree struct {
	Key    string `json:"key"`
	State  string `json:"state"`
	Advice string `json:"advice"`
}

// primeBoard is this worktree's boards as the board records say: the address of the live board
// it hosts, left out when none, and the board it joined, left out when it keeps no join record.
type primeBoard struct {
	Hosting string            `json:"hosting,omitempty"`
	Joined  *primeBoardJoined `json:"joined,omitempty"`
}

// primeBoardJoined is the join record's default name, that name's last-seen unread count and when
// it was seen.
type primeBoardJoined struct {
	Name   string    `json:"name"`
	Unread int       `json:"unread"`
	Seen   time.Time `json:"seen"`
}

// primeListData is one capped Ready list: how many issues there are, and the first primeListCap.
type primeListData struct {
	Count  int              `json:"count"`
	Issues []primeReadyData `json:"issues"`
}

// primeReadyData is one Ready Issue of the Briefing, with the other worktree that has claimed it,
// if any.
type primeReadyData struct {
	issueData
	TakenBy *takenData `json:"taken_by,omitempty"`
}

// The help text of capcom prime.
const (
	primeLong = "Print the Briefing an agent session starts with: the Ready Issues, split into those with a " +
		"plan and those without, each list capped at 15; the Issues in progress; the Tree locks held " +
		"in every worktree; changes to Issues on other branches that are not merged yet; Note refs " +
		"that no longer resolve, and those a clone lacks; and the number of problems capcom check " +
		"finds.\n\n" +
		"A Ready Issue another worktree of the clone has started is marked `-- taken in <worktree> by " +
		"<holder>`, as capcom ready marks it.\n\n" +
		"While capcom ui --web serves this worktree, a line after the Tree locks names its URL.\n\n" +
		"While this worktree hosts a capcom board, a line names its address; while it keeps the " +
		"record of a board it joined, a line names the name it joined as and the unread count it " +
		"last saw. prime reads both from disk and never connects to the board.\n\n" +
		"It never fails: a part that cannot be read becomes a warning line, and the command exits " +
		"0.\n\n" +
		"init --claude-hooks and init --codex-hooks run it at session start and before compaction; " +
		"init --apogee-hooks, init --omp-hooks and init --pi-hooks run it at session start and after " +
		"compaction.\n\n" +
		"With --additional-context it prints the same text as the additionalContext string of one " +
		"JSON object, which a GitHub Copilot sessionStart hook reads; init --copilot-hooks runs it " +
		"that way at session start."
	primeExample = "  capcom prime          # the session-start Briefing\n" +
		"  capcom prime --json   # the same Briefing as a JSON envelope"
)

// newPrimeCommand prints the Briefing an agent session starts with: Ready work split planned and
// unplanned, the issues in progress, every worktree's Tree lock, issue changes on other branches,
// broken and unshared Note refs, the count of check problems, the URL of a live web UI and the
// boards this worktree hosts and joined. It never fails: a source that cannot be read
// becomes one warning line, and the command exits 0. With --additional-context it prints the
// text as a GitHub Copilot sessionStart hook's JSON (writeAdditionalContext); combined with
// --json that is a usage error.
func (a *app) newPrimeCommand() *cobra.Command {
	var isAdditionalContext bool
	cmd := &cobra.Command{
		Use:     "prime",
		Short:   "Print the session Briefing: ready work, locks, other branches and store health",
		Long:    primeLong,
		Example: primeExample,
		Args:    cobra.NoArgs,
		RunE: runE(func(cmd *cobra.Command, _ []string) error {
			if !isAdditionalContext {
				return a.emit(cmd, primeResult(a.callerAncestry))
			}
			if a.isJSON {
				return output.UsageErrorf("--%s and --%s cannot be combined", flagAdditionalContext, flagJSON)
			}
			return a.writeAdditionalContext(cmd, primeResult(a.callerAncestry))
		}),
	}
	cmd.Flags().BoolVar(&isAdditionalContext, flagAdditionalContext, false,
		"print the Briefing as the JSON a GitHub Copilot sessionStart hook reads")
	return cmd
}

// additionalContext is the JSON a GitHub Copilot sessionStart hook reads: the text Copilot adds to
// the session's context.
type additionalContext struct {
	AdditionalContext string `json:"additionalContext"`
}

// writeAdditionalContext writes result to stdout as one additionalContext object and a line break,
// its string byte for byte what plain prime prints: emit renders it as text, with the warnings it
// adds, into a buffer first. The JSON is encoded without HTML escaping, so the text's < > & stay.
func (a *app) writeAdditionalContext(cmd *cobra.Command, result output.Result) error {
	var text bytes.Buffer
	stdoutRenderer := a.renderer
	a.renderer = output.NewRenderer(output.FormatText, &text, a.stderr)
	err := a.emit(cmd, result)
	a.renderer = stdoutRenderer
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(a.stdout)
	encoder.SetEscapeHTML(false)
	return encoder.Encode(additionalContext{AdditionalContext: text.String()})
}

// primeResult composes the Briefing of the working directory and renders it, telling the holder
// process of this worktree's lock apart through ancestry, the caller's. It opens the store and the
// index through briefing.Compose, rather than through the shared annotationIndex, so that their
// failures are warnings too.
func primeResult(ancestry func() []proc.Process) output.Result {
	now := time.Now()
	cwd, err := os.Getwd()
	if err != nil {
		failure := briefing.Failure{Section: briefing.SectionStore, Err: err}
		return renderBriefing(briefing.Briefing{Failures: []briefing.Failure{failure}}, now, ancestry)
	}
	return renderBriefing(briefing.Compose(cwd, now, briefing.WithWebUI(readWebUI)), now, ancestry)
}

// readWebUI returns the URL of the web UI live for the worktree s belongs to, the empty string when
// none is; reading its server record removes a stale one.
func readWebUI(s *store.Store) (string, error) {
	instance, isLive, err := websrv.Live(uiweb.RecordPath(s))
	if err != nil || !isLive {
		return "", err
	}
	return instance.URL(), nil
}

// renderBriefing renders composed as prime's result, with lock ages measured back from now and the
// holder process of this worktree's lock told apart through ancestry, the caller's. A section
// composed left out is left out of the text and the data, and each failure is one warning. A block
// file without the Managed block adds the agent guide line after the health lines. A live web UI
// adds its line right after the lock lines, or in their place when the lock section is left out,
// and the board lines follow it.
func renderBriefing(
	composed briefing.Briefing, now time.Time, ancestry func() []proc.Process,
) (result output.Result) {
	warnings := primeWarnings(composed.Failures)
	defer func() {
		// A Briefing must never cost the session its start: even a defect becomes a warning.
		if recovered := recover(); recovered != nil {
			warnings = append(warnings, fmt.Sprintf("prime: internal error: %v", recovered))
			result = output.Result{Kind: kindPrime, Data: primeData{}, Warnings: warnings}
		}
	}()

	var data primeData
	var text strings.Builder
	if work := composed.Work; work != nil {
		var overview lock.Overview // without the lock section no Issue counts as taken
		if composed.LockOverview != nil {
			overview = *composed.LockOverview
		}
		data.ReadyPlanned = addCappedList(&text, "ready, planned", work.ReadyPlanned, overview)
		data.ReadyUnplanned = addCappedList(&text, "ready, unplanned", work.ReadyUnplanned, overview)
		data.Doing = issueListData(work.Doing)
		fmt.Fprintf(&text, "doing: %d\n", len(work.Doing))
		text.WriteString(indentLines(issueLines(work.Doing, nil)))
	}
	if overview := composed.LockOverview; overview != nil {
		data.Locks, data.Worktree = addLocks(&text, *overview, composed.HasDoingStatus, now, ancestry)
	}
	if url := composed.WebUI; url != "" {
		data.WebUI = url
		fmt.Fprintf(&text, webUILine, flatten(url))
	}
	if board := composed.Board; board != nil {
		data.Board = addBoard(&text, *board, now)
	}
	if health := composed.Health; health != nil {
		data.BrokenRefs = append([]check.Problem{}, health.BrokenRefs...)
		if len(health.UnsharedRefs) > 0 {
			data.UnsharedRefs = append([]check.Problem{}, health.UnsharedRefs...)
		}
		data.CheckProblems = &health.ProblemCount
		addHealth(&text, *health)
	}
	if blockFile := composed.AgentsFileWithoutBlock; blockFile != "" {
		data.AgentsBlock = agentsBlockMissing
		fmt.Fprintf(&text, agentsBlockMissingLine, blockFile)
	}
	return output.Result{
		Kind:      kindPrime,
		Data:      data,
		Text:      text.String(),
		Warnings:  warnings,
		Elsewhere: composed.Elsewhere,
	}
}

// addBoard writes the line on the board this worktree hosts, then the one on the board it joined,
// with the seen age measured back from now, and returns their data. The address, which carries
// the token, is on the hosting line only.
func addBoard(text *strings.Builder, board briefing.Board, now time.Time) *primeBoard {
	data := &primeBoard{Hosting: board.Hosting}
	if board.Hosting != "" {
		fmt.Fprintf(text, primeBoardHostingLine, flatten(board.Hosting))
	}
	if joined := board.Joined; joined != nil {
		data.Joined = &primeBoardJoined{Name: joined.Name, Unread: joined.Unread, Seen: joined.Seen}
		seenAge := lock.AgeText(now.Sub(joined.Seen))
		fmt.Fprintf(text, primeBoardJoinedLine, flatten(joined.Name), joined.Unread, seenAge)
	}
	return data
}

// primeWarnings renders each failure as one warning line: `<section>: <error>` on one line, the
// store's typed as any store failure is, and an Elsewhere scan warning as the scan worded it.
func primeWarnings(failures []briefing.Failure) []string {
	warnings := make([]string, 0, len(failures))
	for _, failure := range failures {
		err := failure.Err
		switch failure.Section {
		case briefing.SectionElsewhere:
			warnings = append(warnings, err.Error())
			continue
		case briefing.SectionStore:
			err = output.StoreFailure(err)
		}
		warnings = append(warnings, string(failure.Section)+": "+flatten(err.Error()))
	}
	return warnings
}

// addCappedList writes the heading and the first primeListCap issues of one Ready list, each marked
// when another worktree in overview has claimed it.
func addCappedList(text *strings.Builder, heading string, entries []index.Entry, overview lock.Overview) *primeListData {
	shown := entries[:min(len(entries), primeListCap)]
	fmt.Fprintf(text, "%s: %d", heading, len(entries))
	if len(shown) < len(entries) {
		fmt.Fprintf(text, ", first %d shown", len(shown))
	}
	text.WriteString("\n")
	issues := make([]primeReadyData, 0, len(shown))
	for _, entry := range shown {
		taken := takenBy(overview, entry)
		line := strings.TrimSuffix(issueLines([]index.Entry{entry}, nil), "\n")
		text.WriteString(indentLines(line + takenSuffix(taken) + "\n"))
		issues = append(issues, primeReadyData{issueData: newIssueData(entry), TakenBy: taken})
	}
	return &primeListData{Count: len(entries), Issues: issues}
}

// addLocks writes the Tree lock of every worktree that has one, with its age and stale flag, then
// every orphaned record as free, uncounted, then the advice on the lock of the overview's own
// worktree (worktreeLockLine), naming capcom start when hasDoingStatus. It returns the data of
// every lock and orphaned record and that worktree's state with the same advice.
func addLocks(
	text *strings.Builder, overview lock.Overview, hasDoingStatus bool, now time.Time,
	ancestry func() []proc.Process,
) ([]lockData, *primeWorktree) {
	held := overview.Locks
	data := make([]lockData, 0, len(held)+len(overview.Orphans))
	fmt.Fprintf(text, "locks: %d\n", len(held))
	for _, status := range held {
		data = append(data, newLockData(lockStateName(status.State()), status, ""))
		record := status.Record
		fmt.Fprintf(text, "  %s: held by %s for %s, heartbeat %s ago: %s",
			status.Key,
			record.Holder,
			lock.AgeText(now.Sub(record.Since)),
			lock.AgeText(now.Sub(record.Heartbeat)),
			flatten(record.Purpose),
		)
		if status.IsStale {
			text.WriteString(" (stale)")
		}
		text.WriteString("\n")
	}
	for _, status := range overview.Orphans {
		entry := newLockData(lockStateName(status.State()), status, "")
		data = append(data, entry)
		text.WriteString("  " + lockText(entry))
	}
	advice := worktreeLockLine(overview, hasDoingStatus, ancestry)
	text.WriteString(advice + "\n")
	worktree := &primeWorktree{Key: overview.Key, State: lockStateName(overview.State), Advice: advice}
	return data, worktree
}

// worktreeLockLine returns the advice on the lock of overview's own worktree: worktreeLockOwn when
// that lock is held, live or stale, by a holder process the caller descends from, and
// worktreeLockAdvice otherwise. The caller's ancestry is read only for a record that names a holder
// process.
func worktreeLockLine(overview lock.Overview, hasDoingStatus bool, ancestry func() []proc.Process) string {
	own := overview.Own
	isLocked := overview.State == lock.StateHeld || overview.State == lock.StateStale
	if isLocked && own.Record.Process != nil && own.HeldBy(ancestry()) {
		return fmt.Sprintf(worktreeLockOwn, flatten(own.Record.Purpose))
	}
	return worktreeLockAdvice(overview.State, hasDoingStatus)
}

// worktreeLockAdvice returns the advice on a worktree's lock in state, one line per state; a free,
// held or stale lock's advice names capcom start too when hasDoingStatus, the config declaring a
// doing status.
func worktreeLockAdvice(state lock.State, hasDoingStatus bool) string {
	switch {
	case state == lock.StateHeld && hasDoingStatus:
		return worktreeLockHeldWithStart
	case state == lock.StateHeld:
		return worktreeLockHeld
	case state == lock.StateStale && hasDoingStatus:
		return worktreeLockStaleWithStart
	case state == lock.StateStale:
		return worktreeLockStale
	case state == lock.StateInvalid:
		return worktreeLockInvalid
	case state == lock.StateUnreadable:
		return worktreeLockUnreadable
	case hasDoingStatus:
		return worktreeLockFreeWithStart
	default:
		return worktreeLockFree
	}
}

// addHealth writes the broken Note refs, the unshared Note refs when there are any, and the count
// of every check problem.
func addHealth(text *strings.Builder, health briefing.Health) {
	fmt.Fprintf(text, "broken Note refs: %d\n", len(health.BrokenRefs))
	for _, problem := range health.BrokenRefs {
		text.WriteString("  " + problem.String() + "\n")
	}
	if len(health.UnsharedRefs) > 0 {
		fmt.Fprintf(text, "unshared Note refs: %d\n", len(health.UnsharedRefs))
		for _, problem := range health.UnsharedRefs {
			text.WriteString("  " + problem.String() + "\n")
		}
	}
	if health.ProblemCount == 0 {
		text.WriteString("check: no problems\n")
		return
	}
	noun := "problems"
	if health.ProblemCount == 1 {
		noun = "problem"
	}
	fmt.Fprintf(text, "check: %d %s; run capcom check\n", health.ProblemCount, noun)
}

// indentLines indents every line of text by textIndent.
func indentLines(text string) string {
	if text == "" {
		return ""
	}
	return textIndent + strings.ReplaceAll(strings.TrimSuffix(text, "\n"), "\n", "\n"+textIndent) + "\n"
}
