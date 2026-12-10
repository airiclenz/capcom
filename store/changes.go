package store

import (
	"context"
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
	// generation is the index's generation when the tracker last read its stamps.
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
// nothing: the changes since are the handle's own. When that fails, the next observe takes the
// baseline instead, so the handle's own changes are still never reported.
func (c *changeTracker) rebaseline(idx *index.Index) {
	stamps, err := refreshedStamps(idx)
	if err != nil {
		// The write this follows has landed; failing it for this would misreport it, so the
		// baseline is taken on the next call, which reports the failure if it persists.
		c.isBaselineDue = true
		return
	}
	c.adopt(stamps)
}

// refreshedStamps brings the index up to date and reads its stamps.
func refreshedStamps(idx *index.Index) (index.Stamps, error) {
	if _, err := idx.Refresh(); err != nil {
		return index.Stamps{}, err
	}
	return idx.Stamps()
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
