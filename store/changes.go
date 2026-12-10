package store

import (
	"context"
	"maps"
	"slices"

	"github.com/airiclenz/capcom/internal/index"
)

// Changes is what changed outside a handle between two calls of its Refresh: the Issues and Notes
// added, changed and removed by anything but the handle's own writes, such as a hand edit, a git
// pull or merge, a capcom command, or a write through another handle on the same root.
type Changes struct {
	// Added are the Issues and Notes that appeared, a rename's new id included.
	Added NodeIDs
	// Changed are the Issues and Notes whose file got new content or moved: an edit, a close, a
	// reopen, a reparent.
	Changed NodeIDs
	// Removed are the Issues and Notes that went away, a rename's old id included.
	Removed NodeIDs
}

// NodeIDs names Issues and Notes by id, each kind in id order; never nil.
type NodeIDs struct {
	Issues []string
	Notes  []string
}

// Refresh brings the store's index up to date with the files on disk, as every read does, and
// returns what changed outside the handle since it was opened or Refresh last returned: what
// every refresh since found, those its reads made included, and what a capcom command indexed in
// between. The handle's own writes never appear, and an Issue or Note that came and went again
// between two calls does not either. It gives up with ctx's error when ctx ends during the
// refresh, and the changes it found then stay for the next call.
func (s *Store) Refresh(ctx context.Context) (Changes, error) {
	var changes Changes
	err := s.read(ctx, func(*sharedRoot) error {
		changes = s.changes.take()
		return nil
	})
	return changes, err
}

// changeKind is how an Issue or a Note changed outside a handle.
type changeKind int

// The kinds of change.
const (
	changeAdded changeKind = iota + 1
	changeChanged
	changeRemoved
)

// changeTracker keeps, for one handle, the Issues and Notes as the handle last saw them in the
// index and the outside changes found since its Refresh last returned. It is read and written
// only while holding the root's mutex.
type changeTracker struct {
	// generation is the index's generation the stamps seen belong to.
	generation string
	issues     nodeTracker
	notes      nodeTracker
	// isBaselineDue makes the next observe take the index as it is as the baseline, accumulating
	// nothing: a handle's write could not bring the index up to date after it wrote.
	isBaselineDue bool
}

// nodeTracker keeps the stamps last seen and the pending changes of one kind of node.
type nodeTracker struct {
	seen    map[string]index.Stamp
	pending map[string]changeKind
}

// observe folds into the pending changes what changed in the index since the tracker last read
// it. Reading the generation first keeps it cheap while nothing was written to the index.
func (c *changeTracker) observe(idx *index.Index) error {
	generation, err := idx.Generation()
	if err != nil {
		return err
	}
	if generation != "" && generation == c.generation && !c.isBaselineDue {
		return nil
	}
	stamps, err := idx.Stamps()
	if err != nil {
		return err
	}
	if c.isBaselineDue {
		c.adopt(stamps)
		return nil
	}
	c.issues.observe(stamps.Issues)
	c.notes.observe(stamps.Notes)
	c.generation = stamps.Generation
	return nil
}

// rebaseline brings the index up to date and takes it as the tracker's baseline, accumulating
// nothing: the changes since are the handle's own. isWritten tells that the handle's writes
// landed, so the refresh goes straight to its write pass (index.RefreshAfterWrite). When that
// fails, the next observe takes the baseline instead, so the handle's own changes are still never
// reported.
func (c *changeTracker) rebaseline(idx *index.Index, isWritten bool) {
	if err := c.takeRefreshed(idx, isWritten); err != nil {
		// The write this follows has landed; failing it for this would misreport it, so the
		// baseline is taken on the next call, which reports the failure if it persists.
		c.isBaselineDue = true
	}
}

// takeRefreshed brings the index up to date, through its write pass alone when isWritten, and takes
// its stamps as seen: only the ones that refresh changed when patch can, every one otherwise.
func (c *changeTracker) takeRefreshed(idx *index.Index, isWritten bool) error {
	refresh := idx.Refresh
	if isWritten {
		refresh = idx.RefreshAfterWrite
	}
	if _, err := refresh(); err != nil {
		return err
	}
	isPatched, err := c.patch(idx)
	if err != nil || isPatched {
		return err
	}
	stamps, err := idx.Stamps()
	if err != nil {
		return err
	}
	c.adopt(stamps)
	return nil
}

// patch takes as seen the stamps of the files the latest refresh of idx changed, reading only
// those, when that refresh found the index at the generation the tracker last read and no
// refresh wrote to it since; the stamps seen then become the index's at that refresh's
// generation. isPatched is false, and nothing changed, when it cannot tell: another writer wrote
// to the index since the tracker read it, or before it read the changed stamps back.
func (c *changeTracker) patch(idx *index.Index) (isPatched bool, err error) {
	if c.isBaselineDue {
		return false, nil
	}
	paths, left, isKnown := idx.Report().StampsChangedSince(c.generation)
	if !isKnown {
		return false, nil
	}
	changed, err := idx.StampsOf(paths)
	if err != nil || changed.Generation != left {
		return false, err
	}
	isChangedPath := make(map[string]bool, len(paths))
	for _, path := range paths {
		isChangedPath[path] = true
	}
	c.issues.patch(changed.Issues, isChangedPath)
	c.notes.patch(changed.Notes, isChangedPath)
	c.generation = left
	return true, nil
}

// adopt takes stamps as what the tracker has seen, keeping the pending changes.
func (c *changeTracker) adopt(stamps index.Stamps) {
	c.issues.seen = stamps.Issues
	c.notes.seen = stamps.Notes
	c.generation = stamps.Generation
	c.isBaselineDue = false
}

// take returns the pending changes and forgets them.
func (c *changeTracker) take() Changes {
	changes := Changes{
		Added:   NodeIDs{Issues: c.issues.pendingOf(changeAdded), Notes: c.notes.pendingOf(changeAdded)},
		Changed: NodeIDs{Issues: c.issues.pendingOf(changeChanged), Notes: c.notes.pendingOf(changeChanged)},
		Removed: NodeIDs{Issues: c.issues.pendingOf(changeRemoved), Notes: c.notes.pendingOf(changeRemoved)},
	}
	c.issues.pending = nil
	c.notes.pending = nil
	return changes
}

// observe records the changes from the stamps last seen to current, and takes current as seen.
func (n *nodeTracker) observe(current map[string]index.Stamp) {
	for id, previous := range n.seen {
		stamp, isPresent := current[id]
		switch {
		case !isPresent:
			n.record(id, changeRemoved)
		case stamp != previous:
			n.record(id, changeChanged)
		}
	}
	for id := range current {
		if _, wasSeen := n.seen[id]; !wasSeen {
			n.record(id, changeAdded)
		}
	}
	n.seen = current
}

// patch takes changed, the stamps the files at the paths isChangedPath marks hold now, as seen in
// place of the stamps seen at those paths.
func (n *nodeTracker) patch(changed map[string]index.Stamp, isChangedPath map[string]bool) {
	if len(isChangedPath) == 0 {
		return
	}
	maps.DeleteFunc(n.seen, func(_ string, stamp index.Stamp) bool {
		return isChangedPath[stamp.Path]
	})
	if n.seen == nil {
		n.seen = map[string]index.Stamp{}
	}
	maps.Copy(n.seen, changed)
}

// record folds one change of id into its pending change, so the pending change spans every
// change since Refresh last returned: an add then a remove cancel out, a remove then an add is a
// change, and a change keeps an add an add.
func (n *nodeTracker) record(id string, kind changeKind) {
	if n.pending == nil {
		n.pending = map[string]changeKind{}
	}
	previous, isPending := n.pending[id]
	switch {
	case !isPending:
		n.pending[id] = kind
	case kind == changeRemoved && previous == changeAdded:
		delete(n.pending, id)
	case kind == changeRemoved:
		n.pending[id] = changeRemoved
	case previous == changeRemoved:
		n.pending[id] = changeChanged
	}
}

// pendingOf returns the ids pending with kind, sorted; never nil.
func (n *nodeTracker) pendingOf(kind changeKind) []string {
	ids := []string{}
	for id, pending := range n.pending {
		if pending == kind {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}
