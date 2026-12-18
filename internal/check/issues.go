package check

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/internal/diagnose"
	"github.com/airiclenz/capcom/internal/issue"
	"github.com/airiclenz/capcom/internal/nodestore"
	"github.com/airiclenz/capcom/internal/store"
	"github.com/airiclenz/capcom/internal/tree"
)

// Heal moves every issue of the opened store s whose file lies in the wrong root of the issue tree,
// as a hand edit of its status leaves it, to the mirrored path in the root it belongs in
// (nodestore.Kind.Relocate), and returns each move made, ordered by id. It moves nothing
// below the store format that keeps closed issues apart (store.Store.ClosedRootInUse). It reads the
// files and never the index, and leaves alone every file Run reports a problem for that leaves its
// root unknown: one that does not parse or whose status the config does not declare, one whose id
// another file also has, in either root, one whose file is also under a second name, in the other
// root or its own (tree.Tree.LinkedCopies), and one below a directory without its node file. The
// load problems of the tree are Run's to report, not failures here.
//
// Heal writes, as Rejoin does, so only the commands that may move a file call it, ahead of Run:
// Run itself stays read-only. A directory that cannot be read fails it before any move, and
// a move that fails stops it, returning the moves already made with the failure, typed as
// nodestore.Kind.Relocate types it.
func Heal(s *store.Store) ([]nodestore.Written, error) {
	if !s.ClosedRootInUse() {
		return nil, nil
	}
	loaded, err := tree.Load(s.IssueRoots(), "issue", nil)
	var problems tree.Errors
	if err != nil && !errors.As(err, &problems) {
		return nil, err
	}
	// A file under two names, a move stopped after its link, in two roots or in one, is Run's to
	// report: which name is its own is the user's to choose.
	isLinked := map[string]bool{}
	for _, linked := range loaded.LinkedCopies() {
		isLinked[linked.Of] = true
	}
	issues := nodestore.Issues(s, nil)
	var moves []nodestore.Written
	for _, node := range loaded.Nodes() {
		if isLinked[node.Path] {
			continue
		}
		written, isMoved, err := issues.Relocate(node.Path)
		if err != nil {
			return moves, err
		}
		if isMoved {
			moves = append(moves, written)
		}
	}
	return moves, nil
}

// parsedIssue is one issue file of the tree with what parsing it gave.
type parsedIssue struct {
	node     tree.Node
	issue    issue.Issue
	isParsed bool
	// fields is the Field findings of the file's Reading.
	fields []diagnose.Finding
}

// issues checks the issue tree: its load problems, each file's frontmatter and fields, its plan,
// its deps and the dependency cycles. The dependency graph holds the issue files Load left out for
// a repeated id too, so a dep on one of them is no missing dep and a cycle through one is reported,
// but only the loaded issues are checked one by one, and only they can give a warning for a
// missing Acceptance section.
func (c *checker) issues() error {
	parsed := map[string]issue.Issue{}
	fields := map[string][]diagnose.Finding{}
	reader := nodestore.IssueReader(c.store.Config)
	// Only the reading's Field findings are check's own: its parse finding goes to addParseFailure,
	// and loadTree reports the alias problems. loadTree calls readAliases concurrently: the file is
	// read and decoded unlocked, and what it records, into c.problems, parsed and fields, is
	// recorded in one step holding c.mu.
	readAliases := func(path string) ([]string, error) {
		data, isRead, err := c.readFile(path)
		if !isRead {
			return nil, err
		}
		reading := reader.Decode(c.store.Relative(path), data)
		c.mu.Lock()
		defer c.mu.Unlock()
		c.checkConflictMarkers(path, data)
		if !reading.IsParsed() {
			c.addParseFailure(path, reading.Parse[0])
			return nil, nil
		}
		parsed[path] = reading.Node
		fields[path] = reading.Fields
		return reading.Aliases, nil
	}
	aliasesLine := func(path string) int { return parsed[path].AliasesLine() }
	loaded, err := c.loadTree(c.store.IssueRoots(), "issue", readAliases, aliasesLine)
	if err != nil {
		return err
	}

	loadedCount := len(loaded.Nodes())
	nodes := slices.Concat(loaded.Nodes(), loaded.LeftOut())
	// Counted from the tree the load returned, never in readAliases, so a load that starts over
	// counts each file once.
	c.issueFiles = len(nodes)
	entries := make([]parsedIssue, 0, len(nodes))
	for _, node := range nodes {
		found, isParsed := parsed[node.Path]
		entries = append(entries, parsedIssue{
			node:     node,
			issue:    found,
			isParsed: isParsed,
			fields:   fields[node.Path],
		})
	}
	graph := issue.NewDepGraph(graphNodes(entries))
	for _, entry := range entries[:loadedCount] {
		if entry.isParsed {
			c.checkIssue(entry, graph)
		}
	}
	c.checkCycles(entries, graph)
	c.warnings = c.acceptanceWarnings(entries[:loadedCount])
	return nil
}

// graphNodes turns the tree's issues into dependency graph nodes. A file that does not parse is a
// node without deps, so a dependency on it still resolves by id.
func graphNodes(entries []parsedIssue) []issue.Node {
	nodes := make([]issue.Node, 0, len(entries))
	for _, entry := range entries {
		nodes = append(nodes, issue.Node{
			ID:       entry.node.ID,
			ParentID: entry.node.ParentID,
			Deps:     entry.issue.Deps,
			Aliases:  entry.node.Aliases,
		})
	}
	return nodes
}

// checkIssue checks one parsed issue: its fields against the config, as its Reading found them, its
// plan, its standing mark, its deps and its related links, and that each key line of the issue
// tree's format table, whatever it holds, sits in a store declaring the key's format.
func (c *checker) checkIssue(entry parsedIssue, graph issue.DepGraph) {
	path := entry.node.Path
	for _, finding := range entry.fields {
		c.add(path, finding.Line, kindCode(finding.Code), finding.Message)
	}
	if plan := entry.issue.Plan; plan != "" {
		if _, isFound := c.store.Config.PlanPath(c.store.WorktreeRoot, plan); !isFound {
			c.add(path, entry.issue.PlanLine(), diagnose.MissingPlan, c.store.Config.MissingPlanMessage(plan))
		}
	}
	c.checkStanding(entry)
	for _, dep := range entry.issue.Deps {
		if _, isFound := graph.Resolve(dep); !isFound {
			c.add(path, entry.issue.DepsLine(), diagnose.MissingDep, fmt.Sprintf(
				"dependency %q names no issue by id or by an alias only one issue has",
				dep,
			))
		}
	}
	c.checkRelated(entry, graph)
	formats := nodestore.IssueDescriptor(c.store.Config).Formats
	addKeysFormatTooOld(c, path, entry.issue, formats, c.store.Config.Format)
}

// checkStanding reports a standing issue whose status is in a closed category or the doing
// category, at the standing key's line. A status the config does not declare is a Field problem
// already, so it is left alone here.
func (c *checker) checkStanding(entry parsedIssue) {
	if !entry.issue.IsStanding {
		return
	}
	status := entry.issue.Status
	category, isDeclared := c.store.Config.CategoryOf(status)
	if !isDeclared || (!category.IsClosed() && category != config.CategoryDoing) {
		return
	}
	c.add(entry.node.Path, entry.issue.StandingLine(), diagnose.Standing, fmt.Sprintf(
		"standing issue has status %q in the %s category; a standing issue only groups its "+
			"children and is never claimed or closed: move it out of that category, or run "+
			"capcom update %s --no-standing",
		status,
		category,
		entry.node.ID,
	))
}

// checkRelated checks the related links of one parsed issue: each must resolve to an issue other
// than the issue itself, by id or by an alias. Both problems cite the related key's line.
func (c *checker) checkRelated(entry parsedIssue, graph issue.DepGraph) {
	path := entry.node.Path
	for _, related := range entry.issue.Related {
		id, isFound := graph.Resolve(related)
		switch {
		case !isFound:
			c.add(path, entry.issue.RelatedLine(), diagnose.MissingRelated, fmt.Sprintf(
				"related %q names no issue by id or by an alias only one issue has",
				related,
			))
		case id == entry.node.ID:
			c.add(path, entry.issue.RelatedLine(), diagnose.Field, fmt.Sprintf(
				"related %q names the issue itself",
				related,
			))
		}
	}
}

// checkCycles records each dependency cycle once, at the deps line of the issue it starts with:
// the first of entries with that id.
func (c *checker) checkCycles(entries []parsedIssue, graph issue.DepGraph) {
	byID := make(map[string]parsedIssue, len(entries))
	for _, entry := range entries {
		if _, isSeen := byID[entry.node.ID]; !isSeen {
			byID[entry.node.ID] = entry
		}
	}
	for _, cycle := range graph.Cycles() {
		first := byID[cycle[0]]
		c.add(first.node.Path, first.issue.DepsLine(), diagnose.Cycle, fmt.Sprintf(
			"dependency cycle: %s",
			strings.Join(cycle, " -> "),
		))
	}
}
