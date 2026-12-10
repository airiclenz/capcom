package ui

import (
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/airiclenz/capcom/internal/index"
	"github.com/airiclenz/capcom/internal/issue"
	"github.com/airiclenz/capcom/internal/knowledge"
	"github.com/airiclenz/capcom/internal/nodestore"
	"github.com/airiclenz/capcom/internal/store"
	"github.com/airiclenz/capcom/internal/ui/markdown"
)

// The pieces of an issue's detail header.
const (
	headerSeparator = " · "
	// headerStatusPrefix opens the header line of an issue's status, priority and type.
	headerStatusPrefix = "status: "
	listSeparator      = ", "
	codeMark           = "`"
	// standingYes is the standing line's value for an issue that carries the standing mark.
	standingYes = "yes"
	// extKeyPrefix opens the header line of each key of an issue's ext map: `ext.<key>: <value>`.
	extKeyPrefix = "ext."
	// headerTimeLayout is how the header shows the created and closed times, in UTC.
	headerTimeLayout = "2006-01-02 15:04"
	// loadingFormat is the one line the detail pane draws, with the id, while it shows no issue or
	// Note and a read is pending.
	loadingFormat = "loading %s…"
)

// The status bar's report of a detail read that waits too long.
const (
	// detailWatchDelay is how long a detail read stays pending before the status bar reports it.
	detailWatchDelay = 2 * time.Second
	// detailWatchInterval is how often the report is brought up to date while the read stays
	// pending.
	detailWatchInterval = time.Second
	// detailWaitFormat is the report, with the id read and the whole seconds it has waited.
	detailWaitFormat = "reading %s: waiting %ds"
	// detailHolderFormat follows the report, with the purpose the session's mutex is held for,
	// while it is held.
	detailHolderFormat = " on %s"
)

// detailWatchMsg asks whether the detail read numbered seq, asked for at requested, is still
// pending, so the status bar reports how long it has waited.
type detailWatchMsg struct {
	seq       int
	requested time.Time
}

// detailMsg carries one read of an issue or a Note for the detail pane: whether it is a Note,
// its id, the markdown source the pane renders (the frontmatter header, then the body or why
// the file could not be read), the file's ETag ("" when it did not parse) and the snapshot of
// every issue and Note id in the index that the read took. An issue's read also carries the
// parsed issue and its parent's id, which a write's conflict prompt compares against. seq is the
// number requestDetail or requestNoteDetail gave the read, 0 for a read neither asked for, such
// as a write conflict's.
type detailMsg struct {
	isNote   bool
	id       string
	seq      int
	source   string
	etag     string
	ids      map[string]bool
	node     issue.Issue
	parentID string
}

// issueDetail is the issue or Note the detail pane shows: what its read carried, and its source rendered
// at renderedWidth. The rendering is cached per (source, width): it is redone only when either
// changes, and IsID reads the ids snapshot, never the index.
type issueDetail struct {
	id     string
	isNote bool
	source string
	// etag is the ETag of the file as read, which a write checks it against; "" when the file did
	// not parse.
	etag string
	ids  map[string]bool
	// node is the issue as read and parentID its parent's id, the version on screen a write's
	// conflict prompt compares the file on disk with; both are zero for a Note.
	node     issue.Issue
	parentID string
	// isOutdated reports a re-read of it dropped before it answered, so the file may be newer
	// than what the pane shows and landing on it again reads it anew.
	isOutdated bool

	rendered       markdown.Rendered
	renderedSource string
	renderedWidth  int
}

// isID reports whether text is the id of an issue or Note in the snapshot the read took.
func (d issueDetail) isID(text string) bool {
	return d.ids[text]
}

// linkAt returns the target of the followable link drawn at column col of line line of the
// rendering, and false when no link covers that cell.
func (d issueDetail) linkAt(line, col int) (string, bool) {
	for _, link := range d.rendered.Links {
		if link.Line == line && col >= link.Col && col < link.Col+link.Width {
			return link.Target, true
		}
	}
	return "", false
}

// pendingDetail is the one detail read the pane waits on: the id it reads, whether it reads a
// Note, and the number it was asked with. Its zero value, seq 0, is no read pending.
type pendingDetail struct {
	id     string
	isNote bool
	seq    int
}

// isPending reports whether a read is pending.
func (p pendingDetail) isPending() bool {
	return p.seq != 0
}

// requestDetail returns the command that reads the issue entry names for the detail pane, and
// makes it the pending read under the next sequence number, so any read asked for before it no
// longer applies. The pane is drawn again, so it says it is loading while it shows nothing.
func (m model) requestDetail(entry index.Entry) (model, tea.Cmd) {
	m = m.pendDetail(entry.ID, false)
	load := loadDetail(m.session, entry, m.detailPending.seq)
	return m.renderDetail(), tea.Batch(load, m.watchDetail(detailWatchDelay, m.now()))
}

// requestNoteDetail is requestDetail for the Note entry names.
func (m model) requestNoteDetail(note index.NoteEntry) (model, tea.Cmd) {
	m = m.pendDetail(note.ID, true)
	load := loadNoteDetail(m.session, note, m.detailPending.seq)
	return m.renderDetail(), tea.Batch(load, m.watchDetail(detailWatchDelay, m.now()))
}

// pendDetail makes the read of id, a Note's when isNote, the pending read under the next
// sequence number, and traces it as requested. The report of the read it replaces goes with it,
// and a re-read of the shown issue or Note it replaces marks that outdated.
func (m model) pendDetail(id string, isNote bool) model {
	m = m.outdateShownReRead()
	m.detailSeq++
	m.detailPending = pendingDetail{id: id, isNote: isNote, seq: m.detailSeq}
	m.detailNotice = ""
	m.tracer.write(traceRequested, readFields(id, isNote, m.detailSeq)...)
	return m
}

// readFields returns the trace fields naming a detail read: its id, whether it reads a Note, and
// its sequence number.
func readFields(id string, isNote bool, seq int) []traceField {
	return []traceField{{"id", id}, {"note", isNote}, {"seq", seq}}
}

// watchDetail returns the tick that asks, after delay, whether the pending read, asked for at
// requested, is still pending.
func (m model) watchDetail(delay time.Duration, requested time.Time) tea.Cmd {
	seq := m.detailPending.seq
	return m.detailTick(delay, func(time.Time) tea.Msg {
		return detailWatchMsg{seq: seq, requested: requested}
	})
}

// applyDetailWatch reports in the status bar a read still pending: its id, the whole seconds it
// has waited and, while the session's mutex is held, the purpose it is held for. It asks again
// after detailWatchInterval, so the report stays current until the read applies or a newer one
// replaces it. A tick for a read no longer pending changes nothing and asks for no other.
func (m model) applyDetailWatch(msg detailWatchMsg) (model, tea.Cmd) {
	if !m.detailPending.isPending() || msg.seq != m.detailPending.seq {
		return m, nil
	}
	waited := int(m.now().Sub(msg.requested) / time.Second)
	m.detailNotice = fmt.Sprintf(detailWaitFormat, m.detailPending.id, waited)
	if purpose, _, isHeld := m.session.holder(); isHeld {
		m.detailNotice += fmt.Sprintf(detailHolderFormat, purpose)
	}
	m.tracer.write(traceWatch, traceField{"id", m.detailPending.id}, traceField{"notice", m.detailNotice})
	return m, m.watchDetail(detailWatchInterval, msg.requested)
}

// clearPendingDetail drops the pending read, so its answer no longer applies, the loading line
// with it while the pane shows no issue or Note, and the status bar's report of its wait. Every
// site that drops the pending read goes through it. A dropped re-read of the shown issue or Note
// marks that outdated.
func (m model) clearPendingDetail() model {
	m = m.outdateShownReRead()
	if m.detailPending.isPending() && m.issue.id == "" {
		m.detail = nil
	}
	m.detailPending = pendingDetail{}
	m.detailNotice = ""
	return m
}

// outdateShownReRead marks the shown issue or Note outdated when the pending read, about to be
// dropped or replaced, re-reads it: that read's answer will no longer apply, so the pane may keep
// a body older than the file. The read that next applies to it clears the mark.
func (m model) outdateShownReRead() model {
	if m.detailPending.isPending() && m.issue.id != "" && m.detailPending.id == m.issue.id {
		m.issue.isOutdated = true
	}
	return m
}

// clearDetail empties the detail pane, as an empty selection leaves it: no issue or Note shown,
// no rows, no detail selection, its top on screen and no read pending.
func (m model) clearDetail() model {
	m.issue = issueDetail{}
	m.sel = detailSel{}
	m.detail = nil
	m.detailOffset = 0
	return m.clearPendingDetail()
}

// wantsDetail reports whether the selection id, a Note's when isNote, needs a read for the
// detail pane: not while a read of it is pending, nor while the pane shows it unless a re-read of
// it was dropped (isOutdated), so the edit that re-read would have shown still lands. Landing on
// the shown id drops a pending read of any other id, so its late answer is dropped too; a pending
// re-read of the shown id, as a live refresh asks for, stays pending.
func (m model) wantsDetail(id string, isNote bool) (model, bool) {
	pending := m.detailPending
	switch {
	case pending.isPending() && pending.id == id && pending.isNote == isNote:
		return m, false
	case id == m.issue.id && !m.issue.isOutdated:
		return m.clearPendingDetail(), false
	}
	return m, true
}

// loadDetail returns a command that reads the issue at entry's path for the detail pane, through
// the session, as readIssueDetail does, its message carrying seq. Ids that cannot be read show
// `<path>: <error>` in place of the body, under a header from the index entry, and keep no ETag.
func loadDetail(s *session, entry index.Entry, seq int) tea.Cmd {
	return func() tea.Msg {
		msg := detailMsg{id: entry.ID}
		err := s.do(func(opened *store.Store, issueIndex *index.Index) error {
			var readErr error
			msg, readErr = readIssueDetail(opened, issueIndex, entry)
			return readErr
		})
		if err != nil {
			msg.source = issueHeader(entry) + fmt.Sprintf("%s: %v", entry.Path, err)
		}
		msg.seq = seq
		return msg
	}
}

// readIssueDetail reads the issue at entry's path for the detail pane: the file with
// nodestore.IssueReader and the ids issueIndex holds. A file that does not parse shows `<path>:
// <error>` in place of its body, under a header from the index entry, and keeps no ETag. It fails
// only when the ids cannot be read. The caller holds the session's mutex.
func readIssueDetail(opened *store.Store, issueIndex *index.Index, entry index.Entry) (detailMsg, error) {
	msg := detailMsg{id: entry.ID, parentID: entry.ParentID}
	ids, err := indexIDs(issueIndex)
	if err != nil {
		return msg, err
	}
	msg.ids = ids
	absolute := filepath.Join(opened.WorktreeRoot, filepath.FromSlash(entry.Path))
	reading, readErr := nodestore.IssueReader(opened.Config).Read(absolute, entry.Path)
	msg.source, msg.etag = issueSource(entry, reading, readErr)
	if msg.etag != "" {
		msg.node = reading.Node
	}
	return msg, nil
}

// indexIDs returns the set of every issue id, Closed ones included, and every Note id, retired
// ones included, that the index holds.
func indexIDs(issueIndex *index.Index) (map[string]bool, error) {
	issueIDs, err := issueIndex.ListIDs(index.Filter{IsClosedIncluded: true})
	if err != nil {
		return nil, err
	}
	notes, err := issueIndex.Notes(true)
	if err != nil {
		return nil, err
	}
	ids := make(map[string]bool, len(issueIDs)+len(notes))
	for _, id := range issueIDs {
		ids[id] = true
	}
	for _, note := range notes {
		ids[note.ID] = true
	}
	return ids, nil
}

// issueSource returns the markdown the detail pane renders for the issue file entry names, and
// the ETag to keep: the header and body from the file when it parses, or the header from entry
// and the read's failure, `<path>: <error>`, with no ETag when it does not.
func issueSource(entry index.Entry, reading nodestore.Reading[issue.Issue], err error) (string, string) {
	switch {
	case err != nil:
		return issueHeader(entry) + fmt.Sprintf("%s: %v", entry.Path, err), ""
	case !reading.IsRead():
		return issueHeader(entry) + reading.Refusal[0].String(), ""
	case !reading.IsParsed():
		return issueHeader(entry) + reading.Parse[0].String(), ""
	}
	parsed := reading.Node
	entry.Title = parsed.Title
	entry.Status = parsed.Status
	entry.Priority = parsed.Priority
	entry.Type = parsed.Type
	entry.Labels = parsed.Labels
	entry.Deps = parsed.Deps
	entry.Related = parsed.Related
	entry.Plan = parsed.Plan
	entry.IsStanding = parsed.IsStanding
	entry.Aliases = parsed.Aliases
	entry.Created = parsed.Created
	entry.Closed = parsed.Closed
	entry.Reason = parsed.Reason
	entry.Ext = parsed.Ext
	return issueHeader(entry) + parsed.Body, reading.ETag
}

// issueHeader returns the markdown header of an issue's detail: its title as a heading, its
// status, priority and type on one line, then its labels, parent, deps, related issues, plan,
// standing mark, aliases, created and closed times and close reason, each line left out when
// empty, then one `ext.<key>: <value>` line per key of its ext map, sorted by key, and a blank
// line before the body. The parent, deps and related issues are code spans, so
// the renderer makes the ones naming an id links; the times read in UTC to the minute.
func issueHeader(entry index.Entry) string {
	var text strings.Builder
	fmt.Fprintf(&text, "# %s\n\n", oneLine(entry.Title))
	fmt.Fprintf(&text, "%s%s%s%s", headerStatusPrefix, entry.Status, headerSeparator, priorityText(entry.Priority))
	if entry.Type != "" {
		text.WriteString(headerSeparator + entry.Type)
	}
	text.WriteString("\n")
	var parent []string
	if entry.ParentID != "" {
		parent = []string{entry.ParentID}
	}
	writeHeaderLine(&text, "labels", strings.Join(entry.Labels, listSeparator))
	writeHeaderLine(&text, "parent", idSpans(parent))
	writeHeaderLine(&text, "deps", idSpans(entry.Deps))
	writeHeaderLine(&text, "related", idSpans(entry.Related))
	writeHeaderLine(&text, "plan", entry.Plan)
	writeHeaderLine(&text, "standing", standingText(entry.IsStanding))
	writeHeaderLine(&text, "aliases", strings.Join(entry.Aliases, listSeparator))
	writeHeaderLine(&text, "created", headerTime(entry.Created))
	writeHeaderLine(&text, "closed", headerTime(entry.Closed))
	writeHeaderLine(&text, "reason", oneLine(entry.Reason))
	for _, key := range slices.Sorted(maps.Keys(entry.Ext)) {
		fmt.Fprintf(&text, "%s%s: %s\n", extKeyPrefix, key, oneLine(entry.Ext[key]))
	}
	text.WriteString("\n")
	return text.String()
}

// headerPriority matches the P<n> of an issue's rendered status line, after the status and before
// the type, the line's end, or the separator a wrap before the type leaves at the line's end,
// capturing P<n> and, within it, the priority.
var headerPriority = regexp.MustCompile(` · (P([0-9]))(?: · | ·\s*$|\s*$)`)

// paintHeaderPriority returns lines, the rendered detail of an issue, with the P<n> of its status
// line painted as th paints that priority. The status line is the first after the title, which
// issueHeader writes on one line, and the blank line under it, sought from the title's second
// line on, since a blank title renders as a line with no text; a pane so narrow that the line
// wraps before its P<n>, which then opens the next line, leaves it plain. lines is changed in place.
func paintHeaderPriority(th theme, lines []string) []string {
	if len(lines) == 0 {
		return lines
	}
	statusLine := slices.IndexFunc(lines[1:], func(line string) bool {
		return strings.TrimSpace(ansi.Strip(line)) == ""
	}) + 2
	if statusLine == 1 || statusLine >= len(lines) || !strings.HasPrefix(lines[statusLine], headerStatusPrefix) {
		return lines
	}
	line := lines[statusLine]
	match := headerPriority.FindStringSubmatchIndex(line)
	if match == nil {
		return lines
	}
	tokenStart, tokenEnd := match[2], match[3]
	priority, err := strconv.Atoi(line[match[4]:match[5]])
	if err != nil {
		return lines
	}
	lines[statusLine] = line[:tokenStart] + th.priority(priority).Render(line[tokenStart:tokenEnd]) + line[tokenEnd:]
	return lines
}

// writeHeaderLine writes the header line `<key>: <value>` to text, or nothing when value is
// empty.
func writeHeaderLine(text *strings.Builder, key, value string) {
	if value == "" {
		return
	}
	fmt.Fprintf(text, "%s: %s\n", key, value)
}

// standingText is the standing line's value for an issue's standing mark: standingYes, or "" when
// it carries none, so the line is left out.
func standingText(isStanding bool) string {
	if isStanding {
		return standingYes
	}
	return ""
}

// idSpans returns ids as code spans joined by the list separator, so the renderer makes the ones
// naming an id links; "" when there are none.
func idSpans(ids []string) string {
	spans := make([]string, 0, len(ids))
	for _, id := range ids {
		spans = append(spans, codeSpan(id))
	}
	return strings.Join(spans, listSeparator)
}

// headerTime returns moment as a header shows it, in UTC to the minute; "" when it is zero.
func headerTime(moment time.Time) string {
	if moment.IsZero() {
		return ""
	}
	return moment.UTC().Format(headerTimeLayout)
}

// codeSpan wraps an id or a ref in a markdown code span.
func codeSpan(id string) string {
	return codeMark + id + codeMark
}

// loadNoteDetail returns a command that reads the Note at entry's path for the detail pane,
// through the session: the file with nodestore.NoteReader and the ids the index holds, its
// message carrying seq. A file that does not parse shows `<path>: <error>` in place of its body,
// under a header from the index entry, and keeps no ETag.
func loadNoteDetail(s *session, entry index.NoteEntry, seq int) tea.Cmd {
	return func() tea.Msg {
		msg := detailMsg{isNote: true, id: entry.ID, seq: seq}
		err := s.do(func(opened *store.Store, issueIndex *index.Index) error {
			ids, err := indexIDs(issueIndex)
			if err != nil {
				return err
			}
			msg.ids = ids
			absolute := filepath.Join(opened.WorktreeRoot, filepath.FromSlash(entry.Path))
			reading, readErr := nodestore.NoteReader().Read(absolute, entry.Path)
			msg.source, msg.etag = noteSource(entry, reading, readErr)
			return nil
		})
		if err != nil {
			msg.source = noteHeader(entry) + fmt.Sprintf("%s: %v", entry.Path, err)
		}
		return msg
	}
}

// noteSource returns the markdown the detail pane renders for the Note file entry names, and the
// ETag to keep: the header and body from the file when it parses, or the header from entry and
// the read's failure, `<path>: <error>`, with no ETag when it does not.
func noteSource(entry index.NoteEntry, reading nodestore.Reading[knowledge.Note], err error) (string, string) {
	switch {
	case err != nil:
		return noteHeader(entry) + fmt.Sprintf("%s: %v", entry.Path, err), ""
	case !reading.IsRead():
		return noteHeader(entry) + reading.Refusal[0].String(), ""
	case !reading.IsParsed():
		return noteHeader(entry) + reading.Parse[0].String(), ""
	}
	parsed := reading.Node
	entry.Title = parsed.Title
	entry.Labels = parsed.Labels
	entry.Refs = parsed.Refs
	entry.IsRetired = parsed.IsRetired
	entry.SupersededBy = parsed.SupersededBy
	entry.Aliases = parsed.Aliases
	return noteHeader(entry) + parsed.Body, reading.ETag
}

// noteHeader returns the markdown header of a Note's detail: its title as a heading, then its
// labels, refs, retired flag (only when true), superseded-by Notes and aliases, each line left out
// when empty, and a blank line before the body. The refs and superseded-by Notes are code spans,
// so the renderer makes the ones naming an issue or Note id links and leaves file refs inert.
func noteHeader(entry index.NoteEntry) string {
	var text strings.Builder
	fmt.Fprintf(&text, "# %s\n\n", oneLine(entry.Title))
	retired := ""
	if entry.IsRetired {
		retired = "true"
	}
	writeHeaderLine(&text, "labels", strings.Join(entry.Labels, listSeparator))
	writeHeaderLine(&text, "refs", idSpans(entry.Refs))
	writeHeaderLine(&text, "retired", retired)
	writeHeaderLine(&text, "superseded-by", idSpans(entry.SupersededBy))
	writeHeaderLine(&text, "aliases", strings.Join(entry.Aliases, listSeparator))
	text.WriteString("\n")
	return text.String()
}

// applyDetail takes in a read of an issue or a Note for the detail pane, unless the selection
// has moved on since it was asked for, and shows it from its top with the detail selection
// cleared; a read of the issue or Note shown already, as a live refresh takes, keeps the scroll.
// A Note's read applies only on the Knowledge tab and an issue's only on the others, so an issue
// and a Note sharing an id never take each other's place. A read requestDetail or
// requestNoteDetail asked for applies only while it is the pending read, so a stale one never
// replaces a newer one; the pending read's answer clears it, applied or not. The read is traced
// as applied, or as stale with the reason it was dropped.
func (m model) applyDetail(msg detailMsg) model {
	isPendingRead := msg.seq != 0 && msg.seq == m.detailPending.seq
	if isPendingRead {
		m = m.clearPendingDetail()
	}
	fields := readFields(msg.id, msg.isNote, msg.seq)
	if reason := m.staleReason(msg, isPendingRead); reason != "" {
		m.tracer.write(traceStale, append(fields, traceField{"reason", reason})...)
		return m
	}
	m.tracer.write(traceApplied, fields...)
	isShown := m.issue.id == msg.id
	if !isShown {
		m.sel = detailSel{}
	}
	m.issue = issueDetail{
		id:       msg.id,
		isNote:   msg.isNote,
		source:   msg.source,
		etag:     msg.etag,
		ids:      msg.ids,
		node:     msg.node,
		parentID: msg.parentID,
	}
	if !isShown {
		m.detailOffset = 0
	}
	return m.renderDetail()
}

// The reasons a detail read's answer is dropped, as its stale trace line names them.
const (
	// staleDeselected: the sidebar selects nothing.
	staleDeselected = "deselected"
	// staleSelectionMoved: the sidebar selects another id.
	staleSelectionMoved = "selection-moved"
	// staleOtherTab: an issue's read on the Knowledge tab, or a Note's on another tab.
	staleOtherTab = "other-tab"
	// staleSuperseded: a newer read was asked for after it.
	staleSuperseded = "superseded"
)

// staleReason returns why the read msg answers no longer applies, "" when it does: the sidebar
// selects nothing or another id, the read is of the other kind than the tab shows, or a newer
// read was asked for after it. isPendingRead reports msg answering the pending read.
func (m model) staleReason(msg detailMsg, isPendingRead bool) string {
	selectedID, isSelected := m.sidebarSelection()
	switch {
	case !isSelected:
		return staleDeselected
	case selectedID != msg.id:
		return staleSelectionMoved
	case msg.isNote != (m.tab == TabKnowledge):
		return staleOtherTab
	case msg.seq != 0 && !isPendingRead:
		return staleSuperseded
	}
	return ""
}

// renderDetail fills the detail pane with the shown issue or Note rendered at the pane's width, rendering
// again only when the source or the width changed since the last time. A re-render that rewrites a
// line the detail selection spans clears the selection. With no issue or Note shown and a read
// pending, the pane holds only the loading line. Each rendering is traced with its line count.
func (m model) renderDetail() model {
	width := m.detailWidth()
	if m.issue.id == "" && m.detailPending.isPending() && width > 0 {
		loading := fit(fmt.Sprintf(loadingFormat, m.detailPending.id), width)
		m.detail = []string{m.theme.mutedRow.Render(loading)}
		m.detailOffset = 0
	}
	if m.issue.id == "" || width <= 0 {
		return m
	}
	if m.issue.renderedSource != m.issue.source || m.issue.renderedWidth != width {
		m.issue.rendered = markdown.Render(
			m.markdownTheme,
			m.issue.source,
			width,
			markdown.Options{IsID: m.issue.isID},
		)
		if !m.issue.isNote {
			m.issue.rendered.Lines = paintHeaderPriority(m.theme, m.issue.rendered.Lines)
		}
		m.issue.renderedSource = m.issue.source
		m.issue.renderedWidth = width
		m.tracer.write(
			traceRendered,
			traceField{"id", m.issue.id},
			traceField{"lines", len(m.issue.rendered.Lines)},
			traceField{"width", width},
		)
	}
	if !m.sel.spanUnchanged(m.detail, m.issue.rendered.Lines) {
		m.sel = detailSel{}
	}
	m.detail = m.issue.rendered.Lines
	return m.scrollDetail(0)
}

// detailWidth returns the columns of the detail pane's text: the whole width where the panes are as
// wide as the screen, one pane or stacked, what the sidebar, the separator and its margins leave in
// the split layout, either less the scrollbar's gutter and bar at the pane's right edge.
func (m model) detailWidth() int {
	return max(m.width-m.detailLeft()-scrollbarColumns, 0)
}
