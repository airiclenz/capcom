package store

import (
	"fmt"
	"maps"
	"slices"

	"github.com/airiclenz/capcom/internal/briefing"
	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/internal/index"
	"github.com/airiclenz/capcom/internal/issue"
	"github.com/airiclenz/capcom/internal/knowledge"
)

// issueFrom is the Issue whose file node parsed from, with content etag: entry, the index entry
// the Issue resolved to, gives its id, path and parent, and cfg the category of its status.
func issueFrom(entry index.Entry, node issue.Issue, etag string, cfg config.Config) Issue {
	category, _ := cfg.CategoryOf(node.Status) // an undeclared status has none
	return Issue{
		ID:         entry.ID,
		Path:       entry.Path,
		ParentID:   entry.ParentID,
		Title:      node.Title,
		Status:     node.Status,
		Category:   Category(category),
		Type:       node.Type,
		Priority:   node.Priority,
		Labels:     slices.Clone(node.Labels),
		Deps:       slices.Clone(node.Deps),
		Related:    slices.Clone(node.Related),
		Plan:       node.Plan,
		IsStanding: node.IsStanding,
		Aliases:    slices.Clone(node.Aliases),
		Created:    node.Created,
		Closed:     node.Closed,
		Reason:     node.Reason,
		Ext:        maps.Clone(node.Ext),
		Body:       node.Body,
		ETag:       etag,
	}
}

// noteFrom is the Note whose file node parsed from, with content etag: entry, the index entry the
// Note resolved to, gives its id, path and parent.
func noteFrom(entry index.NoteEntry, node knowledge.Note, etag string) Note {
	return Note{
		ID:           entry.ID,
		Path:         entry.Path,
		ParentID:     entry.ParentID,
		Title:        node.Title,
		Labels:       slices.Clone(node.Labels),
		Refs:         slices.Clone(node.Refs),
		IsRetired:    node.IsRetired,
		SupersededBy: slices.Clone(node.SupersededBy),
		Aliases:      slices.Clone(node.Aliases),
		Body:         node.Body,
		ETag:         etag,
	}
}

// configFrom is the Config cfg declares.
func configFrom(cfg config.Config) Config {
	statuses := make([]Status, 0, len(cfg.Statuses))
	for _, status := range cfg.Statuses {
		statuses = append(statuses, Status{Name: status.Name, Category: Category(status.Category)})
	}
	return Config{Statuses: statuses, Types: slices.Clone(cfg.Types)}
}

// issueSummaryFrom is the IssueSummary of the index entry entry.
func issueSummaryFrom(entry index.Entry) IssueSummary {
	return IssueSummary{
		ID:         entry.ID,
		Path:       entry.Path,
		ParentID:   entry.ParentID,
		Title:      entry.Title,
		Status:     entry.Status,
		Category:   Category(entry.Category),
		Type:       entry.Type,
		Priority:   entry.Priority,
		Labels:     slices.Clone(entry.Labels),
		Deps:       slices.Clone(entry.Deps),
		Related:    slices.Clone(entry.Related),
		Plan:       entry.Plan,
		IsStanding: entry.IsStanding,
		Aliases:    slices.Clone(entry.Aliases),
		Created:    entry.Created,
		Closed:     entry.Closed,
		Reason:     entry.Reason,
		Ext:        maps.Clone(entry.Ext),
	}
}

// noteSummaryFrom is the NoteSummary of the index entry entry.
func noteSummaryFrom(entry index.NoteEntry) NoteSummary {
	return NoteSummary{
		ID:           entry.ID,
		Path:         entry.Path,
		ParentID:     entry.ParentID,
		Title:        entry.Title,
		Labels:       slices.Clone(entry.Labels),
		Refs:         slices.Clone(entry.Refs),
		IsRetired:    entry.IsRetired,
		SupersededBy: slices.Clone(entry.SupersededBy),
		Aliases:      slices.Clone(entry.Aliases),
	}
}

// readyItemFrom is the ReadyItem of item, one Issue of a Ready-list.
func readyItemFrom(item briefing.ReadyItem) ReadyItem {
	verdict := item.Readiness
	converted := ReadyItem{
		Issue:        issueSummaryFrom(item.Entry),
		IsReady:      verdict.IsReady,
		IsHidden:     verdict.IsHidden,
		Unblocks:     slices.Clone(item.Unblocks),
		OpenChildren: slices.Clone(verdict.OpenChildren),
		HeldBy:       verdict.HeldBy,
		DroppedDeps:  slices.Clone(verdict.DroppedDeps),
	}
	for _, blocker := range verdict.Blocking {
		converted.Blocking = append(converted.Blocking, Blocker{Dep: blocker.Dep, Reason: blocker.Reason})
	}
	return converted
}

// depStepFrom is the DepStep of step, one step of a walk over graph.
func depStepFrom(graph index.EntryGraph, step issue.WalkStep) DepStep {
	return DepStep{
		ID:       step.ID,
		Issue:    issueSummaryFrom(graph.Entry(step.ID)),
		Via:      step.Via,
		Depth:    step.Depth,
		Cut:      step.Cut,
		IsRepeat: step.IsRepeat,
	}
}

// planStateFrom is the index plan state filter selects; an unknown filter fails.
func planStateFrom(filter PlanFilter) (index.PlanState, error) {
	switch filter {
	case PlanAny:
		return index.PlanAny, nil
	case PlanPlanned:
		return index.PlanSet, nil
	case PlanUnplanned:
		return index.PlanUnset, nil
	}
	return index.PlanAny, fmt.Errorf("store: unknown PlanFilter %d", filter)
}
