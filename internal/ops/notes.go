package ops

import (
	"fmt"
	"slices"
	"strings"

	"github.com/airiclenz/capcom/internal/edit"
	"github.com/airiclenz/capcom/internal/index"
	"github.com/airiclenz/capcom/internal/knowledge"
	"github.com/airiclenz/capcom/internal/nodestore"
	"github.com/airiclenz/capcom/internal/reflist"
	"github.com/airiclenz/capcom/internal/store"
	"github.com/airiclenz/capcom/internal/tree"
)

// NoteNames returns the reflist.NamesFunc over notes, a superseded-by entry as the file writes it
// naming the Note whose id it is, else the one Note of notes listing it as an Alias. An alias two
// Notes list names neither.
func NoteNames(notes []index.NoteEntry) reflist.NamesFunc {
	byID := make(map[string]bool, len(notes))
	for _, note := range notes {
		byID[note.ID] = true
	}
	byAlias := map[string]string{}
	for _, note := range notes {
		for _, alias := range note.Aliases {
			if _, isClaimed := byAlias[alias]; isClaimed {
				byAlias[alias] = ""
				continue
			}
			byAlias[alias] = note.ID
		}
	}
	return func(entry string) (string, bool) {
		if byID[entry] {
			return entry, true
		}
		id := byAlias[entry]
		return id, id != ""
	}
}

// EditSuccessors applies the addArgs, then the removeArgs, to entries, a superseded-by list as the
// file writes it, each decided by list against entries as the edits before it left them; entries
// itself is left as it is. An addition appends the id its argument resolves to unless an entry
// already names that Note, by id or by any Alias; a removal drops the entries it matches, and one
// matching none changes nothing. It fails on the first argument list.Add or list.Remove refuses,
// with that error unchanged.
func EditSuccessors(
	list reflist.List,
	addArgs []string,
	removeArgs []string,
	entries []string,
) ([]string, error) {
	entries = slices.Clone(entries)
	for _, arg := range addArgs {
		list.Entries = entries
		addition, err := list.Add(arg)
		if err != nil {
			return nil, err
		}
		if !addition.IsPresent {
			entries = append(entries, addition.ID)
		}
	}
	for _, arg := range removeArgs {
		list.Entries = entries
		removal, err := list.Remove(arg)
		if err != nil {
			return nil, err
		}
		// Drop's only failure is a removal that drops no entry: a silent no-op here.
		if dropped, err := removal.Drop(entries); err == nil {
			entries = WithoutEntries(entries, dropped)
		}
	}
	return entries, nil
}

// GitDirRefError refuses a new Ref inside the git directory, which a clone never has: Ref is the
// Ref as given and Message why it is refused, as knowledge.Verify words it.
type GitDirRefError struct {
	Ref     string
	Message string
}

// Error names the Ref and why it is refused.
func (e *GitDirRefError) Error() string {
	return fmt.Sprintf("ref %q %s", e.Ref, e.Message)
}

// NoteCatalog is what the Note writes read of the Notes they act on: *index.Index is one, read from
// its latest refresh. ResolveNote finds the usable Note a reference names, failing as
// index.Index.ResolveNote does; Notes returns the usable Notes, the retired ones too when
// isRetiredIncluded.
type NoteCatalog interface {
	ResolveNote(ref string) (index.NoteEntry, error)
	Notes(isRetiredIncluded bool) ([]index.NoteEntry, error)
}

// Notes runs the writes on the Notes of one open store, resolving references through its
// NoteCatalog, which it reads and never refreshes. Every write that may have changed the top of the
// Knowledge tree runs its sync hook once it has landed (nodestore.Kind.WithSync), the outcome on
// the result's Effects; a nil hook runs nothing, so no write of Notes touches a file outside the
// Knowledge tree, such as AGENTS.md.
type Notes struct {
	store   *store.Store
	catalog NoteCatalog
	sync    nodestore.SyncFunc
}

// NewNotes returns the writes on the Notes of s, resolving references through c and running sync
// after each write that may have changed the top of the Knowledge tree; sync may be nil.
func NewNotes(s *store.Store, c NoteCatalog, sync nodestore.SyncFunc) *Notes {
	return &Notes{store: s, catalog: c, sync: sync}
}

// NewNote describes the Note Notes.Add writes.
type NewNote struct {
	// ID is the new Note's id, the caller's choice.
	ID string
	// Parent names the Note to add it below; "" places it at the top of the tree.
	Parent string
	// Title is the Note's title.
	Title string
	// Labels are its labels, kept once each, empty ones dropped.
	Labels []string
	// Refs are the paths or path#symbols it depends on, kept as given.
	Refs []string
	// Body returns the text of its body; nil gives none. It runs only once every check has passed,
	// just before the file is encoded, so a body read from a file or stdin is read last.
	Body func() (string, error)
}

// NoteWritten is the outcome of a Note write that wrote one Note file: the Note written, with the
// Effects of its write; the tree problems that do not concern it, for the caller to report as
// warnings (Add only); and the Findings of the Refs the write added that do not resolve here or
// that git ignores, which capcom check fails on.
type NoteWritten struct {
	nodestore.Written
	Problems   tree.Errors
	Unresolved []knowledge.Finding
}

// Add writes the new Note spec describes through the Knowledge tree's node store
// (nodestore.Kind.Create). Before the id is weighed against the tree it refuses a Ref of the wrong
// form with knowledge.ValidateRef's error and a Ref inside the git directory with a
// *GitDirRefError; then every check of Kind.Create runs, with the Note built at its build step,
// where spec.Body runs. Every failure returns unwrapped, with a zero NoteWritten. A Note added at
// the top of the tree runs the sync hook.
func (n *Notes) Add(spec NewNote) (NoteWritten, error) {
	if err := validateRefs(spec.Refs); err != nil {
		return NoteWritten{}, err
	}
	unresolved, err := n.checkNewRefs(spec.Refs)
	if err != nil {
		return NoteWritten{}, err
	}
	written, problems, err := n.kind().Create(spec.ID, spec.Parent, func() (knowledge.Note, error) {
		return buildNote(spec)
	})
	if err != nil {
		return NoteWritten{}, err
	}
	return NoteWritten{Written: written, Problems: problems, Unresolved: unresolved}, nil
}

// buildNote returns the Note spec describes, its body the text spec.Body returns as noteBody
// shapes it.
func buildNote(spec NewNote) (knowledge.Note, error) {
	note := knowledge.Note{
		Title:  spec.Title,
		Labels: edit.List(nil, spec.Labels, nil),
		Refs:   spec.Refs,
	}
	if spec.Body == nil {
		return note, nil
	}
	text, err := spec.Body()
	if err != nil {
		return knowledge.Note{}, err
	}
	note.Body = noteBody(text)
	return note, nil
}

// NoteUpdate describes the changes Notes.Update applies to a Note: a nil field, or an empty list,
// leaves its part of the Note as it is.
type NoteUpdate struct {
	// Title is the new title.
	Title *string
	// AddLabels are labels to add, kept once each; RemoveLabels are removed after.
	AddLabels    []string
	RemoveLabels []string
	// AddRefs are Refs to add, kept once each; RemoveRefs are removed after.
	AddRefs    []string
	RemoveRefs []string
	// IsRetired sets the retired mark when true and clears it when false.
	IsRetired *bool
	// AddSuccessors reference Notes to add to the superseded-by list; RemoveSuccessors reference
	// entries to remove from it after (EditSuccessors).
	AddSuccessors    []string
	RemoveSuccessors []string
	// Body is the whole new body, shaped as Add shapes one; nil keeps the body.
	Body *string
	// Replacements apply to the body in order, after Body, each against the body the ones before it
	// left.
	Replacements []Replacement
	// Appends are added to the end of the body in order, after the replacements.
	Appends []string
}

// Update applies u to the Note ref names (EditNode on the Knowledge tree's node store), then runs
// the sync hook. When u edits the superseded-by list, ref is first resolved through the
// NoteCatalog, failing unwrapped as it does, and the list's edits are decided against every usable
// Note, retired ones included (NoteNames). The changes apply in this order: title, labels, Refs,
// the retired mark, the superseded-by list, Body, the replacements and the appends. A change it
// refuses is a *ChangeError at the Note's file: a Ref of the wrong form (knowledge.ValidateRef's
// error), an added Ref inside the git directory (*GitDirRefError), a superseded-by edit reflist
// refuses (its *reflist.Refusal) and a replacement whose old text does not occur exactly once
// (*ReplacementError); nothing is written then. The Findings name the added Refs the Note keeps
// that do not resolve here or that git ignores. Once ref has resolved, the NoteWritten names the
// Note's id and file even when the write fails.
func (n *Notes) Update(ref string, ifMatch string, u NoteUpdate) (NoteWritten, error) {
	var successors reflist.List
	if u.isEditingSuccessors() {
		located, list, err := n.successorList(ref)
		if err != nil {
			return NoteWritten{Written: located}, err
		}
		successors = list
	}
	var unresolved []knowledge.Finding
	written, err := EditNode(n.kind(), ref, ifMatch, func(note knowledge.Note) (knowledge.Note, error) {
		var err error
		note, unresolved, err = n.applyUpdate(u, successors, note)
		return note, err
	})
	return NoteWritten{Written: written, Unresolved: unresolved}, err
}

// isEditingSuccessors reports whether u edits the superseded-by list.
func (u NoteUpdate) isEditingSuccessors() bool {
	return len(u.AddSuccessors) > 0 || len(u.RemoveSuccessors) > 0
}

// applyUpdate applies u to note in the order Update gives, deciding the superseded-by edits
// against successors, and returns the Findings editRefs reports on the added Refs.
func (n *Notes) applyUpdate(
	u NoteUpdate,
	successors reflist.List,
	note knowledge.Note,
) (knowledge.Note, []knowledge.Finding, error) {
	if u.Title != nil {
		note.Title = *u.Title
	}
	note.Labels = edit.List(note.Labels, u.AddLabels, u.RemoveLabels)
	refs, unresolved, err := n.editRefs(note.Refs, u.AddRefs, u.RemoveRefs)
	if err != nil {
		return knowledge.Note{}, nil, err
	}
	note.Refs = refs
	if u.IsRetired != nil {
		note.IsRetired = *u.IsRetired
	}
	if u.isEditingSuccessors() {
		entries, err := EditSuccessors(successors, u.AddSuccessors, u.RemoveSuccessors, note.SupersededBy)
		if err != nil {
			return knowledge.Note{}, nil, err
		}
		note.SupersededBy = entries
	}
	if u.Body != nil {
		note.Body = noteBody(*u.Body)
	}
	body, err := EditBody(note.Body, u.Replacements, u.Appends)
	if err != nil {
		return knowledge.Note{}, nil, err
	}
	note.Body = body
	return note, unresolved, nil
}

// editRefs returns refs with addRefs added, then removeRefs removed, as an ordered set, and the
// Findings checkNewRefs reports on the added Refs the result keeps. It fails on an added Ref of
// the wrong form or inside the git directory.
func (n *Notes) editRefs(refs []string, addRefs []string, removeRefs []string) ([]string, []knowledge.Finding, error) {
	if err := validateRefs(addRefs); err != nil {
		return nil, nil, err
	}
	// Refs merge like labels: an ordered set, added before removed.
	refs = edit.List(refs, addRefs, removeRefs)
	kept := slices.DeleteFunc(edit.List(nil, addRefs, nil), func(ref string) bool {
		return !slices.Contains(refs, ref)
	})
	unresolved, err := n.checkNewRefs(kept)
	if err != nil {
		return nil, nil, err
	}
	return refs, unresolved, nil
}

// validateRefs checks the form of every one of refs, failing with knowledge.ValidateRef's error on
// the first of the wrong form.
func validateRefs(refs []string) error {
	for _, ref := range refs {
		if err := knowledge.ValidateRef(ref); err != nil {
			return err
		}
	}
	return nil
}

// checkNewRefs checks refs, each of a valid form, against the working tree as know verify checks
// the Refs of a Note. It refuses the first Ref inside the git directory with a *GitDirRefError,
// since a clone never has that path, and returns the Findings of the Refs that do not resolve here
// or that git ignores.
func (n *Notes) checkNewRefs(refs []string) ([]knowledge.Finding, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	notes := []knowledge.NoteFile{{Note: knowledge.Note{Refs: refs}}}
	findings, err := knowledge.Verify(nodestore.RefRepository(n.store), notes)
	if err != nil {
		return nil, err
	}
	for _, finding := range findings {
		if finding.IsInGitDir {
			return nil, &GitDirRefError{Ref: finding.Ref, Message: finding.Message}
		}
	}
	return findings, nil
}

// successorList resolves ref through the NoteCatalog and returns the Note it names, located, and
// its superseded-by list, whose edits reflist decides as it decides deps and related: the
// NoteCatalog resolves an argument, and every usable Note, retired ones included, names an entry by
// exact id or Alias (NoteNames). The list's Entries are left unset, for applyUpdate to fill from
// the Note as read. A failure to resolve ref returns a zero Written.
func (n *Notes) successorList(ref string) (nodestore.Written, reflist.List, error) {
	holder, err := n.catalog.ResolveNote(ref)
	if err != nil {
		return nodestore.Written{}, reflist.List{}, err
	}
	located := nodestore.Written{ID: holder.ID, Path: holder.Path}
	notes, err := n.catalog.Notes(true)
	if err != nil {
		return located, reflist.List{}, err
	}
	return located, reflist.List{Holder: holder.ID, Resolve: n.resolveID, Names: NoteNames(notes)}, nil
}

// resolveID resolves ref to the id of the Note it names, failing as NoteCatalog.ResolveNote does:
// the reflist.ResolveFunc of a Note's superseded-by list.
func (n *Notes) resolveID(ref string) (string, error) {
	entry, err := n.catalog.ResolveNote(ref)
	return entry.ID, err
}

// Move renames the Note ref names (its id, one of its Aliases or a unique id prefix), moves it
// below another, or both, as to says, carrying its subtree along (nodestore.Kind.Move): a rename
// keeps the old id as an Alias and rewrites every superseded-by entry naming the Note, and a rename
// or a re-parent rewrites every Note Ref naming its file or children directory. It refuses with a
// *nodestore.ConflictError, before anything moves, when ifMatch is set and is not the Note file's
// etag, then runs the sync hook once the move has landed.
//
// It resolves ref and to.Parent against the Knowledge tree it loads, never through the
// NoteCatalog, and a failure returns a zero Moved, failing as Kind.Move does. Beside the Note moved
// it returns the tree problems that concern neither the Note, its new file nor its new parent, for
// the caller to report.
func (n *Notes) Move(ref string, to nodestore.Destination, ifMatch string) (nodestore.Moved, tree.Errors, error) {
	return n.kind().Move(ref, to, ifMatch)
}

// Remove deletes the file of the Note ref names (its id, one of its Aliases or a unique id
// prefix), with its own children directory when that is empty and the parent's when the removal
// emptied it, and drops every superseded-by entry naming it (nodestore.Kind.Remove), then runs the
// sync hook. A Note with children is refused, and so is a stale ifMatch, with a
// *nodestore.ConflictError.
//
// It resolves ref against the Knowledge tree it loads, never through the NoteCatalog, and a
// failure returns a zero Removed, failing as Kind.Remove does. Beside the Note removed it returns
// the tree problems that concern neither the Note nor its parent, for the caller to report.
func (n *Notes) Remove(ref string, ifMatch string) (nodestore.Removed, tree.Errors, error) {
	return n.kind().Remove(ref, ifMatch, false)
}

// kind returns the node store of the Knowledge tree every Note write goes through: it resolves
// references through the NoteCatalog and runs the Notes' sync hook.
func (n *Notes) kind() *nodestore.Kind[knowledge.Note] {
	return nodestore.Notes(n.store, noteResolver{catalog: n.catalog}).WithSync(n.sync)
}

// noteResolver resolves a Note reference through the NoteCatalog: the Resolver of the Knowledge
// tree's node store.
type noteResolver struct {
	catalog NoteCatalog
}

// Resolve resolves ref to the Note it names, failing as NoteCatalog.ResolveNote does.
func (r noteResolver) Resolve(ref string) (nodestore.Target, error) {
	entry, err := r.catalog.ResolveNote(ref)
	if err != nil {
		return nodestore.Target{}, err
	}
	return nodestore.Target{ID: entry.ID, Path: entry.Path}, nil
}

// noteBody shapes text as a whole Note body: CRLF line endings read as LF, blank text is no body,
// and any other text follows the blank line after the frontmatter and ends in a line break.
func noteBody(text string) string {
	text = edit.NormalizeNewlines(text)
	if strings.TrimSpace(text) == "" {
		return ""
	}
	return "\n" + edit.WithFinalNewline(text)
}
