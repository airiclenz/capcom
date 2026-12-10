package ops

import (
	"slices"

	"github.com/airiclenz/capcom/internal/issue"
	"github.com/airiclenz/capcom/internal/nodestore"
)

// AddRelated links the issue ref names to the issue otherRef names, writing the canonical id of the
// other into its related list, as EditIssue does. A link already there, on either issue, by an id
// or an Alias, in the Catalog or in the file as the edit reads it, leaves the list as it is and the
// file is written unchanged. reflist decides the edit against the related list and the Dependency
// graph the Catalog holds: a self-link and an otherRef naming no issue are each its
// *reflist.Refusal, returned beside the first issue's located Written before anything is written.
func (o *Ops) AddRelated(ref string, ifMatch string, otherRef string) (nodestore.Written, error) {
	holder, err := o.catalog.Resolve(ref)
	if err != nil {
		return nodestore.Written{}, err
	}
	located := nodestore.Written{ID: holder.ID, Path: holder.Path}
	graph, err := o.DepGraph()
	if err != nil {
		return located, err
	}
	addition, err := o.ReferenceList(graph, holder.ID, holder.Related).Add(otherRef)
	if err != nil {
		return located, err
	}
	other, err := o.catalog.Resolve(addition.ID)
	if err != nil {
		return located, err
	}
	namesHolder := func(entry string) bool {
		named, isFound := graph.Resolve(entry)
		return isFound && named == holder.ID
	}
	isLinked := addition.IsPresent || slices.ContainsFunc(other.Related, namesHolder)
	return o.EditIssue(holder.ID, ifMatch, func(target issue.Issue) (issue.Issue, error) {
		// A stale Catalog misses a link the file names, so the file read again decides as well.
		if !isLinked && !slices.ContainsFunc(target.Related, namesIssue(graph, addition.ID)) {
			target.Related = append(slices.Clone(target.Related), addition.ID)
		}
		return target, nil
	})
}

// RemoveRelated removes the link between the issue ref names and the issue otherRef names from the
// issue that holds it: every related entry of the first naming the other, or failing that, every
// entry of the other naming the first, so the references may come in either order. An otherRef
// that is not exactly an issue's id or Alias removes the first issue's entry that is its text,
// before it is matched as a prefix; one naming no issue at all is matched only by its text.
//
// A reference reflist refuses is its *reflist.Refusal, returned beside the first issue's located
// Written before anything is written; so is a link neither issue holds: the *reflist.Refusal of
// reason NotFound whose Holder is the other issue and whose ID is the first. A removal that drops
// no entry as the edit reads the holder's file is a *ChangeError at the holder's file wrapping the
// *reflist.Refusal of reason NotFound, the Written then naming the holder.
func (o *Ops) RemoveRelated(ref string, ifMatch string, otherRef string) (nodestore.Written, error) {
	first, err := o.catalog.Resolve(ref)
	if err != nil {
		return nodestore.Written{}, err
	}
	located := nodestore.Written{ID: first.ID, Path: first.Path}
	graph, err := o.DepGraph()
	if err != nil {
		return located, err
	}
	removal, err := o.ReferenceList(graph, first.ID, first.Related).Remove(otherRef)
	if err != nil {
		return located, err
	}
	holderID := first.ID
	if _, err := removal.Drop(first.Related); removal.ID != "" && err != nil {
		other, err := o.catalog.Resolve(removal.ID)
		if err != nil {
			return located, err
		}
		reverse, err := o.ReferenceList(graph, other.ID, other.Related).Remove(first.ID)
		if err != nil {
			return located, err
		}
		if _, err := reverse.Drop(other.Related); err != nil {
			return located, err
		}
		holderID, removal = other.ID, reverse
	}
	return o.EditIssue(holderID, ifMatch, func(target issue.Issue) (issue.Issue, error) {
		dropped, err := removal.Drop(target.Related)
		if err != nil {
			return issue.Issue{}, err
		}
		target.Related = WithoutEntries(target.Related, dropped)
		return target, nil
	})
}
