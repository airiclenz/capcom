package index

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/internal/issue"
	"github.com/airiclenz/capcom/internal/tree"
)

// PlanState selects issues by whether their plan field is set. The index never reads the plans
// directories, so a set field that resolves to no file still counts as set; whether an issue is
// Planned is briefing's to decide.
type PlanState int

// The plan states a Filter can ask for.
const (
	// PlanAny keeps issues with and without a plan.
	PlanAny PlanState = iota
	// PlanSet keeps only issues whose plan field is set.
	PlanSet
	// PlanUnset keeps only issues whose plan field is not set.
	PlanUnset
)

// Filter selects the issues List returns. Empty fields select everything; within one list field
// any value matches, except Labels, where the issue must carry every one.
type Filter struct {
	Statuses   []string
	Categories []config.Category
	// Labels must all be on the issue.
	Labels []string
	// NoLabels must all be absent from the issue.
	NoLabels   []string
	Types      []string
	Priorities []int
	// ParentID keeps only the direct children of that issue.
	ParentID string
	// PlanContains keeps only issues whose plan holds this text, case-sensitively.
	PlanContains string
	Plan         PlanState
	// IsClosedIncluded keeps Closed issues (category done or dropped), which are left out otherwise.
	IsClosedIncluded bool
	// Limit caps the number of issues returned; 0 returns all of them.
	Limit int
}

// List returns the usable issues filter selects, in tree order: by path, so every issue comes
// right before its children. Every row comes from one read snapshot. A filter that selects every
// usable issue reads them without first reading their ids.
func (x *Index) List(filter Filter) (entries []Entry, err error) {
	err = x.snapshot(func(q querier) error {
		entries, err = x.list(q, filter)
		return err
	})
	return entries, err
}

// list reads the issues List returns for filter through q.
func (x *Index) list(q querier, filter Filter) ([]Entry, error) {
	if filter.isEveryUsableIssue() {
		beforeAllIssuesRead()
		return x.loadAllIssues(q)
	}
	ids, err := x.listIDs(q, filter)
	if err != nil {
		return nil, err
	}
	return x.issues(q, ids)
}

// IssueNodes returns the Node of every usable issue, Closed ones included, in tree order: what
// Nodes returns for List(Filter{IsClosedIncluded: true}), read from one read snapshot without the
// columns and lists a Node leaves out. The Index keeps the nodes it read, so a later call while the
// index is still at the same generation reads no issue row; every call returns its own copy.
func (x *Index) IssueNodes() (nodes []issue.Node, err error) {
	err = x.snapshot(func(q querier) error {
		nodes, err = x.loadIssueNodes(q)
		return err
	})
	return nodes, err
}

// IssueNodesAndList returns what IssueNodes returns and what List returns for filter, both from
// one read snapshot, so every entry is the issue of one of the nodes, however another process
// changes the index meanwhile.
func (x *Index) IssueNodesAndList(filter Filter) (nodes []issue.Node, entries []Entry, err error) {
	err = x.snapshot(func(q querier) error {
		nodes, err = x.loadIssueNodes(q)
		if err != nil {
			return err
		}
		entries, err = x.list(q, filter)
		return err
	})
	return nodes, entries, err
}

// isEveryUsableIssue reports whether f selects every usable issue: Closed ones included, and
// every other field empty. A field added to Filter must be checked here too.
func (f Filter) isEveryUsableIssue() bool {
	return f.IsClosedIncluded && len(f.Statuses) == 0 && len(f.Categories) == 0 &&
		len(f.Labels) == 0 && len(f.NoLabels) == 0 && len(f.Types) == 0 && len(f.Priorities) == 0 &&
		f.ParentID == "" && f.PlanContains == "" && f.Plan == PlanAny && f.Limit == 0
}

// ListIDs returns the ids of the issues List returns for filter, in the same order, without
// reading the issues themselves.
func (x *Index) ListIDs(filter Filter) ([]string, error) {
	return x.listIDs(x.db, filter)
}

// listIDs reads the ids ListIDs returns through q.
func (x *Index) listIDs(q querier, filter Filter) ([]string, error) {
	order, orderArgs := x.issueOrder()
	query, args := filter.sql(order, orderArgs)
	return x.strings(context.Background(), q, query, args...)
}

// issueOrder returns the ORDER BY terms that put the issues rows in tree order, and their
// arguments: by path, a file below the closed issues' root taken at the path it mirrors below the
// issues directory, so a closed issue sorts among its open siblings and below its parent; then by
// path, so the two files of an id held in both roots keep one order. Below the store format that
// keeps closed issues apart, it is the path alone. issueOrderKey gives the same order in Go, so
// the two change together.
func (x *Index) issueOrder() (string, []any) {
	if !x.store.ClosedRootInUse() {
		return "path", nil
	}
	roots := relativeRoots(x.store.WorktreeRoot, x.store.IssueRoots())
	open, closed := roots[0]+"/", roots[1]+"/"
	// substr counts characters, not bytes.
	rest := utf8.RuneCountInString(closed) + 1
	return "CASE WHEN instr(path, ?) = 1 THEN ? || substr(path, ?) ELSE path END, path", []any{closed, open, rest}
}

// issueOrderKey returns what issueOrder sorts the issue at a path by before the path itself: the
// path, and a closed issue's taken at the path it mirrors below the issues directory. Go compares
// strings bytewise, as SQLite's BINARY collation does, so sorting by the key and then by the path
// gives issueOrder's order.
func (x *Index) issueOrderKey() func(path string) string {
	if !x.store.ClosedRootInUse() {
		return func(path string) string { return path }
	}
	roots := relativeRoots(x.store.WorktreeRoot, x.store.IssueRoots())
	open, closed := roots[0]+"/", roots[1]+"/"
	return func(path string) string {
		if rest, isClosed := strings.CutPrefix(path, closed); isClosed {
			return open + rest
		}
		return path
	}
}

// sql builds the query selecting the ids filter keeps, ordered by order with its arguments
// orderArgs, and its arguments.
func (f Filter) sql(order string, orderArgs []any) (string, []any) {
	conditions := []string{"excluded = 0"}
	var args []any
	addIn := func(column string, values []any) {
		if len(values) == 0 {
			return
		}
		conditions = append(conditions, column+" IN ("+placeholders(len(values))+")")
		args = append(args, values...)
	}
	addIn("status", toAny(f.Statuses))
	categories := make([]string, 0, len(f.Categories))
	for _, category := range f.Categories {
		categories = append(categories, string(category))
	}
	addIn("category", toAny(categories))
	addIn("type", toAny(f.Types))
	addIn("priority", toAny(f.Priorities))

	for _, label := range f.Labels {
		conditions = append(conditions, "EXISTS (SELECT 1 FROM labels WHERE labels.path = issues.path AND labels.kind = ? AND label = ?)")
		args = append(args, kindIssue, label)
	}
	if len(f.NoLabels) > 0 {
		conditions = append(conditions, "NOT EXISTS (SELECT 1 FROM labels WHERE labels.path = issues.path AND labels.kind = ? AND label IN ("+
			placeholders(len(f.NoLabels))+"))")
		args = append(args, kindIssue)
		args = append(args, toAny(f.NoLabels)...)
	}
	if f.ParentID != "" {
		conditions = append(conditions, "parent = ?")
		args = append(args, f.ParentID)
	}
	if f.PlanContains != "" {
		conditions = append(conditions, "instr(plan, ?) > 0")
		args = append(args, f.PlanContains)
	}
	switch f.Plan {
	case PlanSet:
		conditions = append(conditions, "plan <> ''")
	case PlanUnset:
		conditions = append(conditions, "plan = ''")
	}
	if !f.IsClosedIncluded {
		closed := config.ClosedCategories()
		conditions = append(conditions, "category NOT IN ("+placeholders(len(closed))+")")
		for _, category := range closed {
			args = append(args, string(category))
		}
	}

	query := "SELECT id FROM issues WHERE " + strings.Join(conditions, " AND ") + " ORDER BY " + order
	args = append(args, orderArgs...)
	if f.Limit > 0 {
		query += " LIMIT ?"
		args = append(args, f.Limit)
	}
	return query, args
}

// Resolve finds the usable issue an argument names (ADR 0002), as tree.ResolveIn finds it among
// the names the latest refresh's membership verdicts stored: an exact id first, then an Alias, then
// the one id the name is a prefix of. It fails with an error matching tree.ErrNotFound when nothing
// matches, and with a *tree.AmbiguousError when the prefix matches several ids: every file's id
// counts, a file with problems or one left out for a repeated id included. A name two files claim,
// or that stands for a repeated id, fails with a *tree.Error wrapping tree.ErrDuplicate, and a name
// only an unusable file claims with a *tree.UnusableError naming that file, never as a prefix. An
// issue file with problems is no usable issue: its exact id fails as an unusable claim too. Every
// row comes from one read snapshot.
func (x *Index) Resolve(arg string) (entry Entry, err error) {
	err = x.snapshot(func(q querier) error {
		id, err := x.resolveID(q, issueNodes, arg)
		if err != nil {
			return err
		}
		entry, err = x.resolved(q, arg, id)
		return err
	})
	return entry, err
}

// ResolvePrefix finds the usable issue an argument names as an id prefix alone, as
// tree.ResolvePrefixIn finds it among the names the latest refresh stored: what Resolve finds for
// an argument whose exact name matches nothing. Unlike Resolve, an exact id or Alias is not matched
// as such and its stored refusal is not consulted: an Alias resolves only as a prefix of some id. It
// fails as Resolve does on that path: with a *tree.NotFoundError when the prefix matches no id, a
// *tree.AmbiguousError when it matches several, and as that id would when the one id it matches is
// refused. Every row comes from one read snapshot.
func (x *Index) ResolvePrefix(arg string) (entry Entry, err error) {
	err = x.snapshot(func(q querier) error {
		id, err := tree.ResolvePrefixIn(snapshotNames{x: x, q: q, nodes: issueNodes}, arg)
		if err != nil {
			return err
		}
		entry, err = x.resolved(q, arg, id)
		return err
	})
	return entry, err
}

// resolveID finds the id of the usable node of one kind that arg names, through tree.ResolveIn
// over the kind's names as q reads them. Its errors quote arg as given, not its normalised name.
func (x *Index) resolveID(q querier, nodes nodeTable, arg string) (string, error) {
	return tree.ResolveIn(snapshotNames{x: x, q: q, nodes: nodes}, arg)
}

// IssueNames returns every id and Alias of a usable issue, each once and in order: the names an
// argument could have meant, from one read snapshot.
func (x *Index) IssueNames() ([]string, error) {
	return x.names(issueNodes)
}

// NoteNames returns every id and Alias of a usable Note, each once and in order, as IssueNames
// does for issues.
func (x *Index) NoteNames() ([]string, error) {
	return x.names(noteNodes)
}

// names returns every id and Alias of the usable nodes of one kind, each once and in order.
func (x *Index) names(nodes nodeTable) (names []string, err error) {
	table := nodes.table
	err = x.snapshot(func(q querier) error {
		names, err = x.strings(context.Background(), q, `SELECT id FROM `+table+` WHERE excluded = 0
			UNION SELECT aliases.alias FROM aliases JOIN `+table+` ON `+table+`.path = aliases.path
			WHERE aliases.kind = ? AND `+table+`.excluded = 0 ORDER BY 1`, nodes.kind)
		return err
	})
	return names, err
}

// IsNameClaimed reports whether any file of the issue tree or the Knowledge tree claims name,
// exactly as given, as its id or an Alias: a usable issue, open or closed, or Note, and a file the
// index leaves out that still claims it, such as one with problems, one left out for a repeated
// id, or one below an orphan directory. Both kinds are read from one read snapshot.
func (x *Index) IsNameClaimed(name string) (isClaimed bool, err error) {
	err = x.snapshot(func(q querier) error {
		for _, nodes := range []nodeTable{issueNodes, noteNodes} {
			match, err := (snapshotNames{x: x, q: q, nodes: nodes}).Match(name)
			if err != nil {
				return err
			}
			if match.ID != "" || match.Refusal != 0 {
				isClaimed = true
				return nil
			}
		}
		return nil
	})
	return isClaimed, err
}

// IssueHolder returns the live holder of name, exactly as given: the usable issue, open or
// closed, whose id or Alias it is, as a tree.LiveClaim whose Path is the issue's file relative to
// the worktree root, with isFound false when no usable issue holds it. isClean reports whether the
// latest refresh of this Index found both trees clean and the index still holds what it left:
// that refresh gave no warning, so it left no file out and found no problem; no name is refused
// and no file is left out by a stored verdict; no file a walk left out claims a name; and the
// index is at the generation that refresh left. Only on a clean refresh is the holder what
// tree.(*Tree).Claimant gives on the issue tree loaded from the same files: otherwise a file the
// index leaves out may claim name too. Both come from one read snapshot.
func (x *Index) IssueHolder(name string) (claim tree.Claim, isFound, isClean bool, err error) {
	err = x.snapshot(func(q querier) error {
		if isClean, err = x.isCleanIn(q); err != nil {
			return err
		}
		claim, isFound, err = (snapshotNames{x: x, q: q, nodes: issueNodes}).holder(name)
		return err
	})
	return claim, isFound, isClean, err
}

// isCleanIn reports whether the latest refresh of x found both trees clean, as IssueHolder
// describes it, reading the generation and the stored verdicts and claims through q.
func (x *Index) isCleanIn(q querier) (bool, error) {
	if len(x.report.Warnings) > 0 || x.report.generation == "" {
		return false, nil
	}
	generation, err := readGeneration(q)
	if err != nil {
		return false, x.databaseError(err)
	}
	if generation != x.report.generation {
		return false, nil
	}
	isRefusing, err := hasStoredRefusals(context.Background(), q, true)
	if err != nil {
		return false, x.databaseError(err)
	}
	return !isRefusing, nil
}

// snapshotNames is the tree.NameReader of one kind as a read snapshot of the index holds them: the
// stored membership verdicts and the usable node rows.
type snapshotNames struct {
	x     *Index
	q     querier
	nodes nodeTable
}

// Match returns the stored refusal of name among the names of the kind, and the usable node whose
// id or alias it is.
func (n snapshotNames) Match(name string) (tree.NameMatch, error) {
	ctx := context.Background()
	match, err := n.refusal(ctx, name)
	if err != nil {
		return tree.NameMatch{}, err
	}
	table := n.nodes.table
	exact, err := n.x.strings(ctx, n.q, `SELECT id FROM `+table+` WHERE id = ? AND excluded = 0`, name)
	if err != nil || len(exact) == 1 {
		match.ID = firstOf(exact)
		return match, err
	}
	owners, err := n.x.strings(ctx, n.q, `SELECT `+table+`.id FROM aliases
		JOIN `+table+` ON `+table+`.path = aliases.path
		WHERE aliases.kind = ? AND aliases.alias = ? AND `+table+`.excluded = 0`, n.nodes.kind, name)
	if err != nil || len(owners) == 1 {
		match.ID, match.IsAlias = firstOf(owners), true
	}
	return match, err
}

// holder returns the usable node of the kind whose id or alias name is, as Match finds it, as a
// tree.LiveClaim whose Path is its file relative to the worktree root; false when none is.
func (n snapshotNames) holder(name string) (tree.Claim, bool, error) {
	match, err := n.Match(name)
	if err != nil || match.ID == "" {
		return tree.Claim{}, false, err
	}
	paths, err := n.x.strings(context.Background(), n.q, `SELECT path FROM `+n.nodes.table+`
		WHERE id = ? AND excluded = 0`, match.ID)
	if err != nil || len(paths) != 1 {
		return tree.Claim{}, false, err
	}
	claim := tree.Claim{
		Path:    filepath.FromSlash(paths[0]),
		Holder:  match.ID,
		IsAlias: match.IsAlias,
		Kind:    tree.LiveClaim,
	}
	return claim, true, nil
}

// PrefixCandidates returns the ids of the kind's walk files that name is a prefix of, from the
// stored file verdicts.
func (n snapshotNames) PrefixCandidates(name string) ([]string, error) {
	if name == "" {
		return nil, nil
	}
	return n.x.strings(context.Background(), n.q, `SELECT DISTINCT id FROM file_verdicts
		WHERE kind = ?1 AND substr(id, 1, length(?2)) = ?2 ORDER BY id`, n.nodes.kind, name)
}

// refusal returns a match carrying the stored refusal of name among the names of the kind and the
// conflict behind it, or no refusal when nothing refuses it.
func (n snapshotNames) refusal(ctx context.Context, name string) (tree.NameMatch, error) {
	match := tree.NameMatch{Conflict: tree.Conflict{Name: name}}
	var reason string
	err := n.q.QueryRowContext(ctx, `SELECT refusal, path, other, is_alias, is_other_alias
		FROM name_verdicts WHERE kind = ? AND name = ?`, n.nodes.kind, name).Scan(
		&reason, &match.Conflict.Key, &match.Conflict.Other,
		&match.Conflict.IsAlias, &match.Conflict.IsOtherAlias,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return tree.NameMatch{}, nil
	}
	if err != nil {
		return tree.NameMatch{}, fmt.Errorf("%s: query: %w", Path(n.x.store), err)
	}
	for refusal, stored := range refusalNames {
		if stored == reason {
			match.Refusal = refusal
			return match, nil
		}
	}
	return tree.NameMatch{}, fmt.Errorf("%s: unknown refusal %q of %s %q", Path(n.x.store), reason, n.nodes.kind, name)
}

// EntryOf returns the Entry a refresh stores for the valid issue i, parsed from the file at path
// (relative to the working tree root, either separator) whose id and parentID that path gives: the
// path with forward slashes, the Category cfg gives i's status ("" for a status cfg does not
// declare), the times in UTC to the second and an empty list or ext map as nil. It shares no slice
// or map with i.
func EntryOf(path, id, parentID string, i issue.Issue, cfg config.Config) Entry {
	category, _ := cfg.CategoryOf(i.Status)
	return Entry{
		ID:         id,
		Path:       filepath.ToSlash(path),
		ParentID:   parentID,
		Status:     i.Status,
		Category:   category,
		Type:       i.Type,
		Priority:   i.Priority,
		Plan:       i.Plan,
		Created:    storedTime(i.Created),
		Closed:     storedTime(i.Closed),
		Reason:     i.Reason,
		Title:      i.Title,
		IsStanding: i.IsStanding,
		Labels:     storedList(i.Labels),
		Deps:       storedList(i.Deps),
		Related:    storedList(i.Related),
		Aliases:    storedList(i.Aliases),
		Ext:        storedExt(i.Ext),
	}
}

// storedTime returns value as the index reads it back: in UTC, truncated to the second, as
// formatTime stores it.
func storedTime(value time.Time) time.Time {
	return value.UTC().Truncate(time.Second)
}

// storedList returns a copy of values as the index reads it back: nil when there are none.
func storedList(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	return slices.Clone(values)
}

// storedExt returns a copy of ext as the index reads it back: nil when it holds no key.
func storedExt(ext map[string]string) map[string]string {
	if len(ext) == 0 {
		return nil
	}
	return maps.Clone(ext)
}

// Node returns the issue as the ready rules and the Dependency graph see it.
func (e Entry) Node() issue.Node {
	return issue.Node{
		ID:         e.ID,
		ParentID:   e.ParentID,
		Category:   e.Category,
		IsStanding: e.IsStanding,
		Labels:     e.Labels,
		Deps:       e.Deps,
		Aliases:    e.Aliases,
	}
}

// Nodes returns the Node of each of entries, in their order.
func Nodes(entries []Entry) []issue.Node {
	nodes := make([]issue.Node, 0, len(entries))
	for _, entry := range entries {
		nodes = append(nodes, entry.Node())
	}
	return nodes
}

// firstOf returns the first value, or "" when there is none.
func firstOf(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

// resolved reads the issue arg resolved to through q; it is gone only if the index changed
// underneath.
func (x *Index) resolved(q querier, arg, id string) (Entry, error) {
	entry, found, err := x.readIssue(q, id)
	if err == nil && !found {
		err = fmt.Errorf("id %q %w", arg, tree.ErrNotFound)
	}
	return entry, err
}

// SearchIssues returns the usable issues Search finds for text, best match first. Every row comes
// from one read snapshot.
func (x *Index) SearchIssues(text string) ([]Entry, error) {
	return x.searchIssues(text, matchExpression)
}

// SearchIssuesAnyWord returns the usable issues whose id, title or body contains at least one word
// of text, ranked by FTS5 rank then id. Words match as Search's do, FTS5 operators included.
// Every row comes from one read snapshot.
func (x *Index) SearchIssuesAnyWord(text string) ([]Entry, error) {
	return x.searchIssues(text, anyMatchExpression)
}

// searchIssues reads, from one snapshot, the usable issues searchIDs finds for text through
// expression.
func (x *Index) searchIssues(text string, expression func(words []string) string) (entries []Entry, err error) {
	err = x.snapshot(func(q querier) error {
		ids, err := x.searchIDs(q, text, expression)
		if err != nil {
			return err
		}
		entries, err = x.issues(q, ids)
		return err
	})
	return entries, err
}

// beforeEntryRead runs once before issues reads its entries, with the first id, once before
// loadAllIssues reads the lists of the rows it read, with the first id, and before noteList reads
// each entry; tests swap it to change the index between the read of the ids and the read of the
// entries.
var beforeEntryRead = func(id string) {}

// beforeAllIssuesRead runs when List reads every usable issue without an id list, before it
// reads; tests swap it to see which path List took.
var beforeAllIssuesRead = func() {}

// issues reads the indexed issue of each id through q, in order, in a fixed number of queries
// however many ids there are. An id no usable issue has, gone only if the index changed
// underneath, fails with an error matching tree.ErrNotFound.
func (x *Index) issues(q querier, ids []string) ([]Entry, error) {
	entries := make([]Entry, 0, len(ids))
	if len(ids) == 0 {
		return entries, nil
	}
	beforeEntryRead(ids[0])
	byID, err := x.loadIssues(q, ids)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		entry, found := byID[id]
		if !found {
			return nil, fmt.Errorf("id %q %w", id, tree.ErrNotFound)
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

// placeholders returns count comma-separated SQL parameters.
func placeholders(count int) string {
	return strings.TrimSuffix(strings.Repeat("?, ", count), ", ")
}

// toAny converts values to query arguments.
func toAny[T any](values []T) []any {
	converted := make([]any, 0, len(values))
	for _, value := range values {
		converted = append(converted, value)
	}
	return converted
}
