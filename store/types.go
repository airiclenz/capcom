package store

import "time"

// Category is the category a configured status belongs to, which decides how capcom treats an
// Issue in that status.
type Category string

// The categories a status can belong to.
const (
	// CategoryTodo is work not started yet; only an Issue in it can be ready.
	CategoryTodo Category = "todo"
	// CategoryDoing is work in progress.
	CategoryDoing Category = "doing"
	// CategoryWaiting is work on hold.
	CategoryWaiting Category = "waiting"
	// CategoryDone is finished work: the Issue is closed.
	CategoryDone Category = "done"
	// CategoryDropped is work abandoned: the Issue is closed.
	CategoryDropped Category = "dropped"
)

// Issue is one Issue of the store, as its file holds it when it was read. It shares no slice or
// map with the store or with any other value the package returned.
type Issue struct {
	// ID is the Issue's id, its file name without the .md extension.
	ID string
	// Path is the Issue's file, relative to the working tree root with forward slashes.
	Path string
	// ParentID is the id of the Issue's parent, or "" for an Issue at the top of the tree.
	ParentID string
	Title    string
	Status   string
	// Category is the category the config gives Status, or "" for a status it does not declare.
	Category Category
	Type     string
	// Priority runs from 0, the most urgent, to 4.
	Priority int
	Labels   []string
	// Deps are the ids of the Issues this one depends on.
	Deps []string
	// Related are the ids of the Issues this one links to without depending on them.
	Related []string
	// Plan is the basename of the Issue's plan document, or "".
	Plan string
	// IsStanding marks a standing Issue: one that only groups its children.
	IsStanding bool
	// Aliases are the Issue's former ids.
	Aliases []string
	// Created is when the Issue was created, in UTC to the second.
	Created time.Time
	// Closed is when the Issue was last closed, in UTC to the second; zero while it is open.
	Closed time.Time
	// Reason says why the Issue was closed.
	Reason string
	// Ext is the Issue's ext map: text a program keeps on the Issue, which capcom stores and
	// writes back but never interprets. Nil when the Issue has none.
	Ext map[string]string
	// Body is the markdown after the frontmatter.
	Body string
	// ETag identifies the file's content as it was read; a write given it as its if-match etag
	// fails when the file changed since.
	ETag string
}

// Note is one Note of the store's Knowledge tree, as its file holds it when it was read. It shares
// no slice with the store or with any other value the package returned.
type Note struct {
	// ID is the Note's id, its file name without the .md extension.
	ID string
	// Path is the Note's file, relative to the working tree root with forward slashes.
	Path string
	// ParentID is the id of the Note's parent, or "" for a Note at the top of the tree.
	ParentID string
	Title    string
	Labels   []string
	// Refs are the files, directories and symbols the Note depends on, in file order.
	Refs []string
	// IsRetired is the Note's own retired flag; a Note under a retired ancestor keeps false.
	IsRetired bool
	// SupersededBy are the ids of the Notes that replace this one, in file order.
	SupersededBy []string
	// Aliases are the Note's former ids.
	Aliases []string
	// Body is the markdown after the frontmatter.
	Body string
	// ETag identifies the file's content as it was read; a write given it as its if-match etag
	// fails when the file changed since.
	ETag string
}

// Status is one status the store's config declares, with the category it belongs to.
type Status struct {
	Name     string
	Category Category
}

// Config is what the store's config.yaml declares for its Issues.
type Config struct {
	// Statuses are the declared statuses, in the file's order.
	Statuses []Status
	// Types are the declared Issue types, in the file's order.
	Types []string
}

// IssueSummary is an Issue as the store's index lists it: every field of Issue but its ext map,
// body and etag, which only its file holds; Issue reads those. It shares no slice with the store
// or with any other value the package returned.
type IssueSummary struct {
	// ID is the Issue's id, its file name without the .md extension.
	ID string
	// Path is the Issue's file, relative to the working tree root with forward slashes.
	Path string
	// ParentID is the id of the Issue's parent, or "" for an Issue at the top of the tree.
	ParentID string
	Title    string
	Status   string
	// Category is the category the config gives Status, or "" for a status it does not declare.
	Category Category
	Type     string
	// Priority runs from 0, the most urgent, to 4.
	Priority int
	Labels   []string
	// Deps are the ids of the Issues this one depends on, as its file writes them.
	Deps []string
	// Related are the ids of the Issues this one links to without depending on them.
	Related []string
	// Plan is the basename of the Issue's plan document, or "".
	Plan string
	// IsStanding marks a standing Issue: one that only groups its children.
	IsStanding bool
	// Aliases are the Issue's former ids.
	Aliases []string
	// Created is when the Issue was created, in UTC to the second.
	Created time.Time
	// Closed is when the Issue was last closed, in UTC to the second; zero while it is open.
	Closed time.Time
	// Reason says why the Issue was closed.
	Reason string
}

// NoteSummary is a Note as the store's index lists it: every field of Note but its body and etag,
// which only its file holds; Note reads those. It shares no slice with the store or with any other
// value the package returned.
type NoteSummary struct {
	// ID is the Note's id, its file name without the .md extension.
	ID string
	// Path is the Note's file, relative to the working tree root with forward slashes.
	Path string
	// ParentID is the id of the Note's parent, or "" for a Note at the top of the tree.
	ParentID string
	Title    string
	Labels   []string
	// Refs are the files, directories and symbols the Note depends on, in file order.
	Refs []string
	// IsRetired is the Note's own retired flag; a Note under a retired ancestor keeps false.
	IsRetired bool
	// SupersededBy are the ids of the Notes that replace this one, in file order.
	SupersededBy []string
	// Aliases are the Note's former ids.
	Aliases []string
}

// IssueNode is one Issue of the Issue tree Tree returns, with the children the tree shows.
type IssueNode struct {
	Issue IssueSummary
	// Children are the Issue's children the tree shows, in tree order.
	Children []IssueNode
}

// NoteNode is one Note of the Knowledge tree KnowledgeTree returns, with the children the tree
// shows.
type NoteNode struct {
	Note NoteSummary
	// Children are the Note's children the tree shows, in id order.
	Children []NoteNode
}

// TreeOptions selects the Issues Tree shows. The zero value shows every Issue that is not closed.
type TreeOptions struct {
	// IsClosedIncluded also shows the closed Issues and their subtrees, as capcom list --tree --all.
	IsClosedIncluded bool
}

// KnowledgeTreeOptions selects the Notes KnowledgeTree shows. The zero value shows every Note that
// is neither retired nor background, as capcom know tree does.
type KnowledgeTreeOptions struct {
	// IsRetiredIncluded also shows the retired Notes and their subtrees.
	IsRetiredIncluded bool
	// IsBackgroundIncluded also shows the Notes labelled background and their subtrees.
	IsBackgroundIncluded bool
}

// PlanFilter selects Issues by whether they are Planned: whether their plan resolves to a file in
// one of the plans directories the config names.
type PlanFilter int

// The plan filters.
const (
	// PlanAny keeps every Issue, planned or not.
	PlanAny PlanFilter = iota
	// PlanPlanned keeps the Issues whose plan resolves to a file.
	PlanPlanned
	// PlanUnplanned keeps the Issues without a plan that resolves to a file, a plan that names no
	// file included.
	PlanUnplanned
)

// ReadyOptions selects the Issues Ready lists, as the flags of capcom ready do. The zero value
// lists every Ready Issue that carries no ready.hide label.
type ReadyOptions struct {
	// Labels must all be on the Issue.
	Labels []string
	// NoLabels must all be absent from the Issue.
	NoLabels []string
	// Plan keeps the Issues by whether they are Planned.
	Plan PlanFilter
	// IsNotReadyIncluded also lists the todo Issues the ready rules hold back, as capcom ready --all.
	IsNotReadyIncluded bool
	// IsHiddenIncluded also lists the Issues carrying a label the config's ready.hide lists.
	IsHiddenIncluded bool
	// Limit caps the number of Issues listed; 0 or below lists all of them.
	Limit int
}

// ReadyItem is one Issue Ready lists, with the ready rules' verdict on it.
type ReadyItem struct {
	Issue IssueSummary
	// IsReady is true when nothing keeps the Issue back; false only on an Issue listed through
	// ReadyOptions.IsNotReadyIncluded.
	IsReady bool
	// IsHidden is true when the Issue carries a label the config's ready.hide lists.
	IsHidden bool
	// Unblocks are the ids of the todo Issues that become Ready when this one alone is closed as
	// done, in tree order. Only a Ready Issue carries them.
	Unblocks []string
	// Blocking are the dependencies that are not closed, in the file's order.
	Blocking []Blocker
	// OpenChildren are the ids of the direct children that are not closed, in tree order.
	OpenChildren []string
	// HeldBy is the id of the nearest ancestor in the waiting or dropped category, or "".
	HeldBy string
	// DroppedDeps are the dependencies counted as satisfied only because they were dropped, in
	// the file's order.
	DroppedDeps []string
}

// Blocker is one dependency that keeps an Issue from being Ready.
type Blocker struct {
	// Dep is the dependency as the Issue's file writes it.
	Dep string
	// Reason is "missing" when Dep names no Issue, and otherwise the category of the Issue it
	// names: todo, doing or waiting.
	Reason string
}

// DepStep is one Issue a walk of the dependencies or the dependents of an Issue reaches.
type DepStep struct {
	// ID is the id of the Issue reached, or, on a missing step, the dependency as the file writes it.
	ID string
	// Issue is the Issue reached; the zero IssueSummary on a missing step.
	Issue IssueSummary
	// Via is the id of the Issue this step hangs under: the Issue walked from on depth 1, an
	// earlier step's Issue below it.
	Via string
	// Depth is how many edges this step lies from the Issue walked from: 1 for its own neighbours.
	Depth int
	// Cut is how many neighbours of this Issue the depth cap left out; 0 below the cap.
	Cut int
	// IsRepeat is true when the walk reached this Issue before, the Issue walked from included:
	// the step stands for it without walking its neighbours again.
	IsRepeat bool
	// IsMissing is true on a dependency of the Issue walked from that names no Issue.
	IsMissing bool
}

// SearchOptions narrows what Search finds.
type SearchOptions struct {
	// NoteLabels must all be on a Note it finds; they narrow no Issue.
	NoteLabels []string
	// IsRetiredIncluded also finds the retired Notes and the Notes under a retired one.
	IsRetiredIncluded bool
}

// SearchResult is what Search finds: the Issues and the Notes, each best match first.
type SearchResult struct {
	Issues []IssueHit
	// IsEveryWordInIssues is true when every Issue in Issues holds every word searched for;
	// false when none held them all, so Issues holds the Issues holding some of them.
	IsEveryWordInIssues bool
	Notes               []NoteHit
	// IsEveryWordInNotes says of Notes what IsEveryWordInIssues says of Issues.
	IsEveryWordInNotes bool
}

// IssueHit is one Issue Search finds.
type IssueHit struct {
	Issue IssueSummary
	// Excerpt are the body lines holding a word searched for, as capcom search --excerpt prints
	// them; nil when only the id or title matched.
	Excerpt []string
}

// NoteHit is one Note Search finds.
type NoteHit struct {
	Note NoteSummary
	// Excerpt are the body lines holding a word searched for, as capcom know search --excerpt
	// prints them; nil when only the id or title matched.
	Excerpt []string
}
