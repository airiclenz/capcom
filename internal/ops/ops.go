// Package ops is the write glue both front ends share (ADR 0012): it joins the in-memory rules of
// `issue` to the atomic, ETag-checked writes of `nodestore`, one function per write. Every edit
// resolves a reference through the Catalog, takes an if-match ETag ("" skips the check) and returns
// a typed result, never rendered text; the caller words and renders failures. A create
// (CreateIssue) takes the new issue's id instead, and the value checks (values.go) refuse a field
// value as a typed *ValueError before anything is read.
//
// The edit contract every write follows: once the reference has resolved, the returned
// nodestore.Written names the node's id and file even when the write fails, its ETag empty. A
// refusal of the change itself (a status rule, a missing Log author) is a *ChangeError at the
// node's file, distinct from the store's own failures (*nodestore.ConflictError,
// *nodestore.FileError, a tree resolution error), which return unwrapped. A move or removal of an
// issue (MoveIssue, RemoveIssue, in move.go) is the exception: it resolves its reference against the
// issue tree it loads, not the Catalog, and returns the store's result and failure as they are.
// The writes on Notes (Notes, in notes.go) follow the same contract, resolving through a
// NoteCatalog, with their move and removal (Notes.Move, Notes.Remove) the same exception.
package ops

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/internal/gitx"
	"github.com/airiclenz/capcom/internal/index"
	"github.com/airiclenz/capcom/internal/issue"
	"github.com/airiclenz/capcom/internal/nodefile"
	"github.com/airiclenz/capcom/internal/nodestore"
	"github.com/airiclenz/capcom/internal/store"
	"github.com/airiclenz/capcom/internal/tree"
)

// The refusals of a write's own input, returned before anything is read.
var (
	// ErrBlankReason refuses a close or reopen whose reason is empty or only white space.
	ErrBlankReason = errors.New("the reason is empty")
	// ErrBlankLog refuses a Log entry whose text is empty or only white space.
	ErrBlankLog = errors.New("the log text is empty")
	// ErrNoDoingStatus refuses a claim when config.yaml declares no status in the doing category.
	ErrNoDoingStatus = errors.New("config.yaml declares no status in the doing category")
)

// ChangeError is a refusal of the change an edit applied to the parsed node: Path is the node's
// file, relative to the working tree root with forward slashes, and Err the change's own error.
type ChangeError struct {
	Path string
	Err  error
}

// Error names the file and the change's refusal.
func (e *ChangeError) Error() string {
	return fmt.Sprintf("%s: %v", e.Path, e.Err)
}

// Unwrap returns the change's error, so errors.Is and errors.As see through to it.
func (e *ChangeError) Unwrap() error {
	return e.Err
}

// Catalog is what the writes read of the issues they act on: *index.Index is one, read from its
// latest refresh. Resolve finds the usable issue a reference names, failing as index.Index.Resolve
// does (an error matching tree.ErrNotFound, a *tree.AmbiguousError, a duplicate or unusable
// claim); List returns the usable issues filter selects, in tree order.
type Catalog interface {
	Resolve(ref string) (index.Entry, error)
	List(filter index.Filter) ([]index.Entry, error)
}

// Ops runs the writes on the issues of one open store, resolving references through its Catalog.
// The Catalog is read, never refreshed: the caller refreshes it when it needs the writes reflected,
// and before a create (CreateIssue), which checks the new id through a Catalog that reports who
// holds a name (an *index.Index): a stale one misses an id written since at another path.
type Ops struct {
	store   *store.Store
	catalog Catalog
	// fsys is the file system every write reads and writes the issue tree through.
	fsys nodefile.FS
	// gate refuses a write of a file carrying a key line of a newer store format than the store
	// declares, as store.Store.RequireFormat does (nodestore.FormatGate).
	gate nodestore.FormatGate
}

// New returns the writes on the issues of s, resolving references through x, reading and writing
// the disk and refusing a file that needs a newer store format than s's config declares.
func New(s *store.Store, x Catalog) *Ops {
	return &Ops{store: s, catalog: x, fsys: nodefile.Disk{}, gate: s.RequireFormat}
}

// Staged returns the writes on the issues of s that read and write the issue tree through fsys,
// ask gate whether a file may carry a key line of a later store format, and resolve references
// through c: over a staging overlay (stage.Overlay), with c its Catalog, every write lands in the
// overlay and nothing reaches the disk until the overlay's plan is applied.
func Staged(s *store.Store, fsys nodefile.FS, gate nodestore.FormatGate, c Catalog) *Ops {
	return &Ops{store: s, catalog: c, fsys: fsys, gate: gate}
}

// Store returns the store whose issues the writes act on: its config and working tree root are
// the ones every write judges and names files by.
func (o *Ops) Store() *store.Store {
	return o.store
}

// issues returns the node store of the issue tree every write goes through: it resolves references
// through the Ops's Catalog, reads and writes through its FS and asks its gate whether a file may
// carry a key line of a later store format. When the Catalog reports who holds a name, as an
// *index.Index does, it is the claims source a create asks before it loads the tree.
func (o *Ops) issues() *nodestore.Kind[issue.Issue] {
	kind := nodestore.Issues(o.store, issueResolver{catalog: o.catalog})
	kind = kind.WithFS(o.fsys).WithFormatGate(o.gate)
	if holders, isHolderCatalog := o.catalog.(holderCatalog); isHolderCatalog {
		kind = kind.WithClaims(holders.IssueHolder)
	}
	return kind
}

// holderCatalog is a Catalog that also reports the live holder of a name and whether its latest
// refresh found the trees clean (nodestore.ClaimsFunc): *index.Index is one; a staged Catalog is
// not, so a staged create loads the tree.
type holderCatalog interface {
	IssueHolder(name string) (claim tree.Claim, isFound, isClean bool, err error)
}

// EditNode changes the node ref names through kind (nodestore.Kind.Edit): it checks ifMatch, applies
// change to the parsed node, validates and writes it atomically. It returns the node written; on a
// failure after ref resolved, the Written still names the node's id and file. A failure of change
// is a *ChangeError at that file; every other failure is Kind.Edit's, unwrapped.
func EditNode[T any](
	kind *nodestore.Kind[T],
	ref string,
	ifMatch string,
	change func(T) (T, error),
) (nodestore.Written, error) {
	var changeErr error
	written, err := kind.Edit(ref, ifMatch, func(node T) (T, error) {
		edited, err := change(node)
		changeErr = err
		return edited, err
	})
	if err != nil && err == changeErr {
		return written, &ChangeError{Path: written.Path, Err: err}
	}
	return written, err
}

// EditIssue changes the issue ref names as EditNode does, through the issue tree's node store.
func (o *Ops) EditIssue(
	ref string,
	ifMatch string,
	change func(issue.Issue) (issue.Issue, error),
) (nodestore.Written, error) {
	return EditNode(o.issues(), ref, ifMatch, change)
}

// SetStatus moves the issue ref names to status, which must not cross into or out of a closed
// category nor move a standing issue into the doing category (issue.SetStatus); a refusal is a
// *ChangeError wrapping the *issue.StatusError.
func (o *Ops) SetStatus(ref string, ifMatch string, status string) (nodestore.Written, error) {
	return o.EditIssue(ref, ifMatch, func(target issue.Issue) (issue.Issue, error) {
		return issue.SetStatus(target, o.store.Config, status)
	})
}

// Claim moves the issue ref names to the first status of the doing category, as SetStatus does. It
// fails with ErrNoDoingStatus, writing nothing, when config.yaml declares none.
func (o *Ops) Claim(ref string, ifMatch string) (nodestore.Written, error) {
	status, isDeclared := o.store.Config.DefaultStatus(config.CategoryDoing)
	if !isDeclared {
		return nodestore.Written{}, ErrNoDoingStatus
	}
	return o.SetStatus(ref, ifMatch, status)
}

// CloseResult is the outcome of one close: the issue written and the ids of the todo issues the
// close made Ready, in node order, never nil.
type CloseResult struct {
	nodestore.Written
	NewlyReady []string
}

// Close closes the issue ref names, as a Closer of its own does.
func (o *Ops) Close(
	ref string,
	ifMatch string,
	status string,
	reason string,
	at time.Time,
) (CloseResult, error) {
	closer, err := o.NewCloser()
	if err != nil {
		return CloseResult{}, err
	}
	return closer.Close(ref, ifMatch, status, reason, at)
}

// Closer closes the issues of one batch against a single read of the issue tree, so the issues
// each close makes Ready count the closes before it in the batch. It is not safe for concurrent
// use.
type Closer struct {
	ops        *Ops
	nodes      []issue.Node
	closing    map[string]config.Category
	isReported map[string]bool
}

// NewCloser reads every usable issue from the Catalog, Closed ones included, and returns a Closer
// over them. The Catalog is not refreshed after the writes, so the issues are read once, before
// them.
func (o *Ops) NewCloser() (*Closer, error) {
	nodes, err := o.IssueNodes()
	if err != nil {
		return nil, err
	}
	return &Closer{
		ops:        o,
		nodes:      nodes,
		closing:    map[string]config.Category{},
		isReported: map[string]bool{},
	}, nil
}

// Close moves the issue ref names to status, a status in a closed category, recording at as its
// closed time and reason as why (issue.Close); at is stored as given. A blank reason fails with
// ErrBlankReason, writing nothing. An issue already Closed, judged on its file, is a *ChangeError
// wrapping issue.ErrAlreadyClosed, and a standing one is one wrapping issue.ErrStanding.
// NewlyReady names the issues this close made Ready given the batch's earlier closes, leaving out
// any an earlier close of the batch already named.
func (c *Closer) Close(
	ref string,
	ifMatch string,
	status string,
	reason string,
	at time.Time,
) (CloseResult, error) {
	if strings.TrimSpace(reason) == "" {
		return CloseResult{}, ErrBlankReason
	}
	cfg := c.ops.store.Config
	written, err := c.ops.EditIssue(ref, ifMatch, func(target issue.Issue) (issue.Issue, error) {
		return issue.Close(target, cfg, status, reason, at)
	})
	if err != nil {
		return CloseResult{Written: written}, err
	}

	category, _ := cfg.CategoryOf(status)
	c.closing[written.ID] = category
	result := CloseResult{Written: written, NewlyReady: []string{}}
	for _, id := range issue.NewlyReady(c.nodes, cfg, c.closing) {
		if !c.isReported[id] {
			c.isReported[id] = true
			result.NewlyReady = append(result.NewlyReady, id)
		}
	}
	return result, nil
}

// Reopen moves the Closed issue ref names to status, a status outside the closed categories,
// clears its closed time and reason, and appends "reopened: <reason>" to its Log, dated at and
// attributed to author, or to the author git would record when author is empty (issue.Reopen). A
// blank reason fails with ErrBlankReason and an author CheckAuthor refuses with its *ValueError,
// both writing nothing; a refusal of issue.Reopen, or a failure to name the author, is a
// *ChangeError.
func (o *Ops) Reopen(
	ref string,
	ifMatch string,
	status string,
	reason string,
	author string,
	at time.Time,
) (nodestore.Written, error) {
	if strings.TrimSpace(reason) == "" {
		return nodestore.Written{}, ErrBlankReason
	}
	if err := CheckAuthor(author); err != nil {
		return nodestore.Written{}, err
	}
	name := func() (string, error) { return o.logAuthor(author) }
	return o.EditIssue(ref, ifMatch, func(target issue.Issue) (issue.Issue, error) {
		return issue.Reopen(target, o.store.Config, status, reason, name, at)
	})
}

// AppendLog appends text to the Log of the issue ref names, dated at and attributed to author, or
// to the author git would record (gitx.AuthorName) when author is empty. A blank text fails with
// ErrBlankLog and an author CheckAuthor refuses with its *ValueError, both writing nothing; a
// failure to name the author is a *ChangeError.
func (o *Ops) AppendLog(
	ref string,
	ifMatch string,
	text string,
	author string,
	at time.Time,
) (nodestore.Written, error) {
	if strings.TrimSpace(text) == "" {
		return nodestore.Written{}, ErrBlankLog
	}
	if err := CheckAuthor(author); err != nil {
		return nodestore.Written{}, err
	}
	return o.EditIssue(ref, ifMatch, func(target issue.Issue) (issue.Issue, error) {
		name, err := o.logAuthor(author)
		if err != nil {
			return issue.Issue{}, err
		}
		return target.AppendLog(at, name, text), nil
	})
}

// logAuthor returns the name a Log entry records: author when it is not empty, else the author git
// would record (gitx.AuthorName), failing as gitx.AuthorName does.
func (o *Ops) logAuthor(author string) (string, error) {
	if author != "" {
		return author, nil
	}
	return gitx.AuthorName(o.store.WorktreeRoot)
}

// nodeCatalog is a Catalog that also reads the Node of every usable issue, Closed ones included,
// in tree order, without the rest of each entry: *index.Index is one, and a staged Catalog that is
// not one is read through List.
type nodeCatalog interface {
	IssueNodes() ([]issue.Node, error)
}

// IssueNodes returns the Node of every usable issue in the Catalog, Closed ones included.
func (o *Ops) IssueNodes() ([]issue.Node, error) {
	if catalog, isNodeCatalog := o.catalog.(nodeCatalog); isNodeCatalog {
		return catalog.IssueNodes()
	}
	entries, err := o.catalog.List(index.Filter{IsClosedIncluded: true})
	if err != nil {
		return nil, err
	}
	return index.Nodes(entries), nil
}

// issueResolver resolves an issue reference through the Catalog: the Resolver of the issue tree's
// node store.
type issueResolver struct {
	catalog Catalog
}

// Resolve resolves ref to the issue it names, failing as Catalog.Resolve does.
func (r issueResolver) Resolve(ref string) (nodestore.Target, error) {
	entry, err := r.catalog.Resolve(ref)
	if err != nil {
		return nodestore.Target{}, err
	}
	return nodestore.Target{ID: entry.ID, Path: entry.Path}, nil
}
