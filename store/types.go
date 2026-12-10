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
