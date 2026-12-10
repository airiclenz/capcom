package store

import (
	"maps"
	"slices"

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
