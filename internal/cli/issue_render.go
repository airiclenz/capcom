package cli

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/airiclenz/capcom/internal/cli/output"
	"github.com/airiclenz/capcom/internal/index"
	"github.com/airiclenz/capcom/internal/issue"
)

// textIndent is the indentation per tree depth in issue lines.
const textIndent = "  "

// kvListSeparator joins a list field's values in a --kv line, as the failure record joins its
// SUGGESTIONS= and VALID= lists.
const kvListSeparator = ","

// extKeyPrefix opens the show line, `ext.<key>: <value>`, and the --kv line, `ext.<key>=<value>`,
// of each key of an issue's ext map.
const extKeyPrefix = "ext."

// issueData is one issue in the --json data of list, show and search. Lists are always present,
// empty when the file has none; standing is left out when false; Ext, ETag and Body are set by
// show only, as only show reads the issue's file, and Ext is left out when the map is empty.
type issueData struct {
	ID         string            `json:"id"`
	Path       string            `json:"path"`
	Parent     string            `json:"parent,omitempty"`
	Title      string            `json:"title"`
	Status     string            `json:"status"`
	Category   string            `json:"category"`
	Type       string            `json:"type"`
	Priority   int               `json:"priority"`
	Labels     []string          `json:"labels"`
	Deps       []string          `json:"deps"`
	Plan       string            `json:"plan,omitempty"`
	IsStanding bool              `json:"standing,omitempty"`
	Aliases    []string          `json:"aliases"`
	Created    string            `json:"created,omitempty"`
	Closed     string            `json:"closed,omitempty"`
	Reason     string            `json:"reason,omitempty"`
	Ext        map[string]string `json:"ext,omitempty"`
	ETag       string            `json:"etag,omitempty"`
	Body       *string           `json:"body,omitempty"`
	// Excerpt holds the body lines a search hit matches on, set only by search --excerpt.
	Excerpt []string `json:"excerpt,omitempty"`
}

// newIssueData converts an indexed issue to its --json form, without its ext map, which newShowData
// adds.
func newIssueData(entry index.Entry) issueData {
	return issueData{
		ID:         entry.ID,
		Path:       entry.Path,
		Parent:     entry.ParentID,
		Title:      entry.Title,
		Status:     entry.Status,
		Category:   string(entry.Category),
		Type:       entry.Type,
		Priority:   entry.Priority,
		Labels:     nonNil(entry.Labels),
		Deps:       nonNil(entry.Deps),
		Plan:       entry.Plan,
		IsStanding: entry.IsStanding,
		Aliases:    nonNil(entry.Aliases),
		Created:    formatTimestamp(entry.Created),
		Closed:     formatTimestamp(entry.Closed),
		Reason:     entry.Reason,
	}
}

// issueListData converts indexed issues to their --json form, an empty list when there are none.
func issueListData(entries []index.Entry) []issueData {
	data := make([]issueData, 0, len(entries))
	for _, entry := range entries {
		data = append(data, newIssueData(entry))
	}
	return data
}

// issueLines renders one line per issue, `id  status  P<n>  title`, never wrapped. With
// issueRoots set (the directories the issue tree is stored across, relative to the working tree
// root, with forward slashes) each id is indented two spaces per tree depth, counted below the root
// that holds its file.
func issueLines(entries []index.Entry, issueRoots []string) string {
	var text strings.Builder
	for _, entry := range entries {
		if len(issueRoots) > 0 {
			depth := strings.Count(pathBelowRoot(entry.Path, issueRoots), "/")
			text.WriteString(strings.Repeat(textIndent, depth))
		}
		fmt.Fprintf(&text, "%s  %s  P%d  %s\n", entry.ID, entry.Status, entry.Priority, flatten(entry.Title))
	}
	return text.String()
}

// pathBelowRoot returns path relative to the first of roots it lies below, all with forward
// slashes, or path unchanged when it lies below none.
func pathBelowRoot(path string, roots []string) string {
	for _, root := range roots {
		if rest, isBelow := strings.CutPrefix(path, root+"/"); isBelow {
			return rest
		}
	}
	return path
}

// The statuses of a row of list <id>... whose argument no usable issue answers to.
const (
	// missingNotFound: nothing claims the name.
	missingNotFound = "not_found"
	// missingUnusable: only an unusable file claims the name.
	missingUnusable = "unusable"
	// missingDuplicate: two files claim the name, or it stands for a repeated id.
	missingDuplicate = "duplicate"
)

// missingIssueData is one row of list <id>... in --json whose argument no usable issue answers
// to: the argument as given, why (one of the missing statuses) and, when unusable, the file that
// claims it.
type missingIssueData struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Path   string `json:"path,omitempty"`
}

// missingIssueLine renders a missing row: `<arg>  not found`, `<arg>  unusable <path>` or
// `<arg>  duplicate`.
func missingIssueLine(missing missingIssueData) string {
	switch missing.Status {
	case missingUnusable:
		return missing.ID + "  unusable " + missing.Path + "\n"
	case missingNotFound:
		return missing.ID + "  not found\n"
	default:
		return missing.ID + "  " + missing.Status + "\n"
	}
}

// showData is one issue in the --json data of show: the shared form, plus its Related links as
// showLinks lists them, whether it is Ready (todo category only) and what blocks it, the ids of
// the issues that depend on it, and how many of its direct children are Closed (left out when it has
// none). Related and Dependents are always present.
type showData struct {
	issueData
	Related    []string      `json:"related"`
	Ready      *bool         `json:"ready,omitempty"`
	Blocking   []blockerData `json:"blocking,omitempty"`
	Dependents []string      `json:"dependents"`
	Children   *childrenData `json:"children,omitempty"`
}

// childrenData counts an issue's direct children: all of them, and those that are Closed.
type childrenData struct {
	Total  int `json:"total"`
	Closed int `json:"closed"`
}

// childProgress counts the direct children of the issue with id, Closed ones included, and how
// many of them are Closed, as progressOf does. It returns nil for an issue without children.
func (a *app) childProgress(id string) (*childrenData, error) {
	children, err := a.issueIndex.List(index.Filter{ParentID: id, IsClosedIncluded: true})
	if err != nil {
		return nil, err
	}
	return progressOf(children), nil
}

// progressOf counts children, an issue's direct children with Closed ones included, and how many
// of them are Closed (category done or dropped). It returns nil when there are none.
func progressOf(children []index.Entry) *childrenData {
	if len(children) == 0 {
		return nil
	}
	progress := &childrenData{Total: len(children)}
	for _, child := range children {
		if child.Category.IsClosed() {
			progress.Closed++
		}
	}
	return progress
}

// showFacts is what show tells about an issue beyond its file: its Related links as showLinks
// lists them, the ready rules' verdict when the issue is in the todo category (nil otherwise), the
// ids of the issues that depend on it, in tree order, and its direct children's count (nil when it
// has none).
type showFacts struct {
	related    []string
	readiness  *issue.Readiness
	dependents []string
	children   *childrenData
}

// newShowData converts an indexed issue and what show tells about it to show's --json form.
func newShowData(entry index.Entry, facts showFacts) showData {
	shown := showData{
		issueData:  newIssueData(entry),
		Related:    facts.related,
		Dependents: facts.dependents,
		Children:   facts.children,
	}
	shown.Ext = entry.Ext
	if facts.readiness != nil {
		shown.Ready = &facts.readiness.IsReady
		for _, blocker := range facts.readiness.Blocking {
			shown.Blocking = append(shown.Blocking, blockerData{Dep: blocker.Dep, Reason: blocker.Reason})
		}
	}
	return shown
}

// issueText renders one issue in full: its id, location, etag and frontmatter as `key: value`
// lines in the file's key order, a blank line, then the body byte for byte. After category comes
// ready, for an issue in the todo category: `yes`, or `no (<reasons>)` worded as ready --all words
// them; after deps come the issue's dependents, `<closed>/<total> closed` for its direct children,
// and its Related links as facts carries them; after reason comes one `ext.<key>: <value>` line per
// key of its ext map, sorted by key. Empty fields are left out, except priority and an ext key.
func issueText(entry index.Entry, etag string, facts showFacts, body string) string {
	fields := []output.KVPair{
		{Key: "id", Value: entry.ID},
		{Key: "path", Value: entry.Path},
		{Key: "etag", Value: etag},
		{Key: "parent", Value: entry.ParentID},
		{Key: "title", Value: entry.Title},
		{Key: "status", Value: entry.Status},
		{Key: "category", Value: string(entry.Category)},
		{Key: "ready", Value: readyText(facts.readiness)},
		{Key: "type", Value: entry.Type},
		{Key: "priority", Value: fmt.Sprint(entry.Priority)},
		{Key: "labels", Value: flowList(entry.Labels)},
		{Key: "deps", Value: flowList(entry.Deps)},
		{Key: "dependents", Value: flowList(facts.dependents)},
		{Key: "children", Value: childrenText(facts.children)},
		{Key: "related", Value: flowList(facts.related)},
		{Key: "plan", Value: entry.Plan},
		{Key: "standing", Value: standingText(entry.IsStanding)},
		{Key: "aliases", Value: flowList(entry.Aliases)},
		{Key: "created", Value: formatTimestamp(entry.Created)},
		{Key: "closed", Value: formatTimestamp(entry.Closed)},
		{Key: "reason", Value: entry.Reason},
	}
	var text strings.Builder
	for _, field := range fields {
		if field.Value != "" {
			text.WriteString(field.Key + ": " + flatten(field.Value) + "\n")
		}
	}
	writeExtLines(&text, entry.Ext)
	if body == "" {
		return text.String()
	}
	if !strings.HasPrefix(body, "\n") {
		text.WriteString("\n")
	}
	text.WriteString(body)
	if !strings.HasSuffix(body, "\n") {
		text.WriteString("\n")
	}
	return text.String()
}

// writeExtLines writes one `ext.<key>: <value>` line per key of ext to text, sorted by key; a key
// with an empty value is written as `ext.<key>:`.
func writeExtLines(text *strings.Builder, ext map[string]string) {
	for _, key := range sortedExtKeys(ext) {
		text.WriteString(extKeyPrefix + key + ":")
		if value := ext[key]; value != "" {
			text.WriteString(" " + flatten(value))
		}
		text.WriteString("\n")
	}
}

// standingText is the standing line's value for an issue's standing mark: "true", or "" when
// false so the line is left out.
func standingText(isStanding bool) string {
	if !isStanding {
		return ""
	}
	return "true"
}

// childrenText is the children line's value for a count: "" without one, `<closed>/<total> closed`
// otherwise.
func childrenText(children *childrenData) string {
	if children == nil {
		return ""
	}
	return fmt.Sprintf("%d/%d closed", children.Closed, children.Total)
}

// readyText is the ready line's value for a verdict: "" without one, `yes` when the issue is Ready,
// and otherwise `no (<reasons>)`.
func readyText(verdict *issue.Readiness) string {
	switch {
	case verdict == nil:
		return ""
	case verdict.IsReady:
		return "yes"
	default:
		return "no (" + notReadyReasons(*verdict) + ")"
	}
}

// issueKV is the --kv record of one issue. STATUS is the outcome of looking it up; the issue's own
// status is ISSUE_STATUS. ETAG is the file's etag, for update --if-match. Every key up to PLAN is
// present, with an empty value when the file leaves the field out; lists are comma-separated. Then
// comes one lower-case `ext.<key>=<value>` line per key of the issue's ext map, sorted by key.
func issueKV(entry index.Entry, etag string) output.KVRecord {
	pairs := []output.KVPair{
		{Key: "ID", Value: entry.ID},
		{Key: "ETAG", Value: etag},
		{Key: "ISSUE_STATUS", Value: entry.Status},
		{Key: "CATEGORY", Value: string(entry.Category)},
		{Key: "TITLE", Value: entry.Title},
		{Key: "TYPE", Value: entry.Type},
		{Key: "PRIORITY", Value: strconv.Itoa(entry.Priority)},
		{Key: "LABELS", Value: strings.Join(entry.Labels, kvListSeparator)},
		{Key: "PARENT", Value: entry.ParentID},
		{Key: "DEPS", Value: strings.Join(entry.Deps, kvListSeparator)},
		{Key: "PLAN", Value: entry.Plan},
	}
	for _, key := range sortedExtKeys(entry.Ext) {
		pairs = append(pairs, output.KVPair{Key: extKeyPrefix + key, Value: entry.Ext[key]})
	}
	return output.KVRecord{Pairs: pairs}
}

// sortedExtKeys returns the keys of an ext map in the order show and --kv print them, sorted.
func sortedExtKeys(ext map[string]string) []string {
	return slices.Sorted(maps.Keys(ext))
}

// flowList renders a list the way an issue file's frontmatter writes it: `[a, b]`, or "" when empty.
func flowList(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return "[" + strings.Join(values, ", ") + "]"
}

// formatTimestamp renders a time as RFC3339 UTC, and a zero time as "".
func formatTimestamp(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}

// flatten keeps a value on one line.
func flatten(value string) string {
	return output.KVLineBreaks.Replace(value)
}

// nonNil returns values, or an empty list in place of nil so --json writes [].
func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}
