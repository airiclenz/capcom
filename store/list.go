package store

import (
	"context"

	"github.com/airiclenz/capcom/internal/briefing"
	"github.com/airiclenz/capcom/internal/index"
	"github.com/airiclenz/capcom/internal/issue"
	"github.com/airiclenz/capcom/internal/nodestore"
	"github.com/airiclenz/capcom/internal/outline"
)

// Tree returns the Issue tree as capcom list --tree shows it: the top-level Issues, each with the
// children the tree shows below it, in tree order. A closed Issue and its subtree are left out
// unless options.IsClosedIncluded is set. An Issue whose file has problems is left out, its
// children joining the top level.
func (s *Store) Tree(ctx context.Context, options TreeOptions) ([]IssueNode, error) {
	var nodes []IssueNode
	err := s.read(ctx, func(shared *sharedRoot) error {
		entries, err := shared.index.List(index.Filter{IsClosedIncluded: true})
		if err != nil {
			return err
		}
		tree := outline.Issues(entries, options.IsClosedIncluded)
		nodes = treeNodes(tree, "", func(entry index.Entry) string { return entry.ID },
			func(entry index.Entry, children []IssueNode) IssueNode {
				return IssueNode{Issue: issueSummaryFrom(entry), Children: children}
			})
		return nil
	})
	return nodes, err
}

// KnowledgeTree returns the Knowledge tree as capcom know tree shows it: the top-level Notes, each
// with the children the tree shows below it, every level in id order. A retired Note, a Note
// labelled background and their subtrees are left out unless options includes them.
func (s *Store) KnowledgeTree(ctx context.Context, options KnowledgeTreeOptions) ([]NoteNode, error) {
	var nodes []NoteNode
	err := s.read(ctx, func(shared *sharedRoot) error {
		notes, err := shared.index.Notes(options.IsRetiredIncluded)
		if err != nil {
			return err
		}
		tree := outline.Notes(notes, options.IsBackgroundIncluded)
		nodes = treeNodes(tree, "", func(entry index.NoteEntry) string { return entry.ID },
			func(entry index.NoteEntry, children []NoteNode) NoteNode {
				return NoteNode{Note: noteSummaryFrom(entry), Children: children}
			})
		return nil
	})
	return nodes, err
}

// treeNodes converts the children tree shows under parentID, each with the children it shows in
// turn, to nodes in group order: idOf gives an entry's id and node its node holding children. A
// parent that shows no children gets nil.
func treeNodes[E, N any](
	tree *outline.Tree[E],
	parentID string,
	idOf func(entry E) string,
	node func(entry E, children []N) N,
) []N {
	shown := tree.Shown(parentID)
	if len(shown) == 0 {
		return nil
	}
	nodes := make([]N, 0, len(shown))
	for _, entry := range shown {
		nodes = append(nodes, node(entry, treeNodes(tree, idOf(entry), idOf, node)))
	}
	return nodes
}

// Ready returns the Issues capcom ready lists for the same options: the Ready Issues in the todo
// category, most urgent first, then the one that unblocks more Issues first, then in tree order,
// each with the ready rules' verdict. A filter never changes a verdict: the rules judge every
// Issue. An unknown options.Plan fails.
func (s *Store) Ready(ctx context.Context, options ReadyOptions) ([]ReadyItem, error) {
	var items []ReadyItem
	err := s.read(ctx, func(shared *sharedRoot) error {
		listed, err := readyList(shared, options)
		if err != nil {
			return err
		}
		items = make([]ReadyItem, 0, len(listed))
		for _, item := range listed {
			items = append(items, readyItemFrom(item))
		}
		return nil
	})
	return items, err
}

// Next returns the first Ready Issue Ready lists for the same options, read in full from its file:
// the one capcom next shows, except that capcom next passes over an Issue another worktree of the
// clone has claimed through its Tree lock, which Next does not look at. options.Limit and
// options.IsNotReadyIncluded are ignored. When no Issue is Ready it returns false and no error.
func (s *Store) Next(ctx context.Context, options ReadyOptions) (Issue, bool, error) {
	var next Issue
	isFound := false
	err := s.read(ctx, func(shared *sharedRoot) error {
		options.Limit, options.IsNotReadyIncluded = 1, false
		listed, err := readyList(shared, options)
		if err != nil || len(listed) == 0 {
			return err
		}
		entry := listed[0].Entry
		reading, err := readNode(ctx, shared, nodestore.IssueReader(shared.store.Config), entry.Path)
		if err != nil {
			return err
		}
		next, isFound = issueFrom(entry, reading.Node, reading.ETag, shared.store.Config), true
		return nil
	})
	return next, isFound, err
}

// readyList is the Ready-list of the shared root for options, its plans resolved under the
// working tree root.
func readyList(shared *sharedRoot, options ReadyOptions) ([]briefing.ReadyItem, error) {
	plan, err := planStateFrom(options.Plan)
	if err != nil {
		return nil, err
	}
	return briefing.ReadyList(shared.index, shared.store.Config, briefing.ReadyOptions{
		Labels:             options.Labels,
		NoLabels:           options.NoLabels,
		Plan:               plan,
		Root:               shared.store.WorktreeRoot,
		IsNotReadyIncluded: options.IsNotReadyIncluded,
		IsHiddenIncluded:   options.IsHiddenIncluded,
		Limit:              max(options.Limit, 0),
	})
}

// Deps walks the dependencies of the Issue ref names, resolved as Issue resolves it, as capcom dep
// list prints them: depth first, maxDepth levels deep (0 walks every level). The Issue's own
// dependencies come in its file's order: one that names no Issue is a missing step, and one the
// file names again is a repeat step. An Issue the walk reached before is a repeat step without its
// branch. A name nothing answers to fails with ErrNotFound, and a prefix of several ids with an
// *AmbiguousError.
func (s *Store) Deps(ctx context.Context, ref string, maxDepth int) ([]DepStep, error) {
	var steps []DepStep
	err := s.walk(ctx, ref, func(graph index.EntryGraph, entry index.Entry) {
		branches := index.DepBranches(graph.DepGraph().Walk(entry.ID, issue.WalkDeps, maxDepth))
		for _, dep := range entry.Deps {
			id, isFound := graph.DepGraph().Resolve(dep)
			if !isFound {
				steps = append(steps, DepStep{ID: dep, Via: entry.ID, Depth: 1, IsMissing: true})
				continue
			}
			branch, isFirst := branches[id]
			if !isFirst {
				// The file names this Issue again, by id or by alias; the first carried its branch.
				repeat := issue.WalkStep{ID: id, Via: entry.ID, Depth: 1, IsRepeat: true}
				steps = append(steps, depStepFrom(graph, repeat))
				continue
			}
			delete(branches, id)
			for _, step := range branch {
				steps = append(steps, depStepFrom(graph, step))
			}
		}
	})
	return steps, err
}

// Dependents walks the Issues that depend on the Issue ref names, resolved as Issue resolves it,
// as capcom dep list prints them: depth first, maxDepth levels deep (0 walks every level), each
// level in tree order. An Issue the walk reached before is a repeat step without its branch. It
// fails as Deps does.
func (s *Store) Dependents(ctx context.Context, ref string, maxDepth int) ([]DepStep, error) {
	var steps []DepStep
	err := s.walk(ctx, ref, func(graph index.EntryGraph, entry index.Entry) {
		for _, step := range graph.DepGraph().Walk(entry.ID, issue.WalkDependents, maxDepth) {
			steps = append(steps, depStepFrom(graph, step))
		}
	})
	return steps, err
}

// walk resolves ref as Issue does and runs fn with the Dependency graph of every Issue, closed
// ones included, and the resolved Issue's index entry.
func (s *Store) walk(ctx context.Context, ref string, fn func(graph index.EntryGraph, entry index.Entry)) error {
	return s.read(ctx, func(shared *sharedRoot) error {
		entry, err := shared.index.Resolve(ref)
		if err != nil {
			return fromResolve(err)
		}
		graph, err := shared.index.EntryGraph()
		if err != nil {
			return err
		}
		fn(graph, entry)
		return nil
	})
}

// Search finds the Issues and the Notes whose id, title or body contains every word of text, as
// capcom search and capcom know search do: each word as a whole word, ignoring case; a kind none
// of whose files holds every word gives the ones holding some of them. Each kind comes best match
// first, each hit with its excerpt. Closed Issues are found too; retired Notes only with
// options.IsRetiredIncluded. Blank text finds nothing.
func (s *Store) Search(ctx context.Context, text string, options SearchOptions) (SearchResult, error) {
	var result SearchResult
	err := s.read(ctx, func(shared *sharedRoot) error {
		issues, isEveryIssueWord, err := index.SearchEveryWordFirst(
			func() ([]index.Entry, error) { return shared.index.SearchIssues(text) },
			func() ([]index.Entry, error) { return shared.index.SearchIssuesAnyWord(text) },
		)
		if err != nil {
			return err
		}
		notes, isEveryNoteWord, err := index.SearchEveryWordFirst(
			func() ([]index.NoteEntry, error) {
				return shared.index.SearchNotes(text, options.NoteLabels, options.IsRetiredIncluded)
			},
			func() ([]index.NoteEntry, error) {
				return shared.index.SearchNotesAnyWord(text, options.NoteLabels, options.IsRetiredIncluded)
			},
		)
		if err != nil {
			return err
		}
		result, err = searchResult(shared.index, text, issues, notes)
		result.IsEveryWordInIssues, result.IsEveryWordInNotes = isEveryIssueWord, isEveryNoteWord
		return err
	})
	return result, err
}

// searchResult is the SearchResult of the hits issues and notes for text, each with the excerpt
// its indexed body gives; every body is read in one query.
func searchResult(x *index.Index, text string, issues []index.Entry, notes []index.NoteEntry) (SearchResult, error) {
	paths := make([]string, 0, len(issues)+len(notes))
	for _, entry := range issues {
		paths = append(paths, entry.Path)
	}
	for _, entry := range notes {
		paths = append(paths, entry.Path)
	}
	bodies, err := x.Bodies(paths)
	if err != nil {
		return SearchResult{}, err
	}
	var result SearchResult
	for _, entry := range issues {
		result.Issues = append(result.Issues, IssueHit{
			Issue:   issueSummaryFrom(entry),
			Excerpt: index.Excerpt(bodies[entry.Path], text),
		})
	}
	for _, entry := range notes {
		result.Notes = append(result.Notes, NoteHit{
			Note:    noteSummaryFrom(entry),
			Excerpt: index.Excerpt(bodies[entry.Path], text),
		})
	}
	return result, nil
}
