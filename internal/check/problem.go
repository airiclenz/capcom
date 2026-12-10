package check

import (
	"errors"
	"fmt"

	"github.com/airiclenz/capcom/internal/diagnose"
	"github.com/airiclenz/capcom/internal/nodefile"
	"github.com/airiclenz/capcom/internal/nodestore"
	"github.com/airiclenz/capcom/internal/tree"
)

// Problem is one thing wrong with the store: a diagnose.Finding, which the index reports too.
type Problem = diagnose.Finding

// addFormatTooOld records a format-too-old problem at line, the line of key, a key that needs
// store format needed in a store declaring format declared. Its advice names capcom upgrade, the
// one command that raises the format, as a write's refusal does (ADR 0019).
func (c *checker) addFormatTooOld(path string, line int, key string, needed int, declared int) {
	c.add(path, line, diagnose.FormatTooOld, fmt.Sprintf(
		"%s needs store format %d, but the store declares format %d: "+
			"ask the user before raising it for everyone: capcom upgrade --format %d",
		key,
		needed,
		declared,
		needed,
	))
}

// addKeysFormatTooOld records a format-too-old problem at each key line of node, parsed from the
// file path, that formats, its kind's format table, gates above declared, the store's format: a
// key line needs its format whatever it holds, an empty list or retired: false included.
func addKeysFormatTooOld[T any](
	c *checker,
	path string,
	node T,
	formats []nodestore.KeyFormat[T],
	declared int,
) {
	for _, row := range formats {
		if line := row.Line(node); line > 0 && declared < row.Format {
			c.addFormatTooOld(path, line, row.Key, row.Format, declared)
		}
	}
}

// loadTree loads the tree stored across roots, recording each of its load problems with every file it names
// relative to the working tree root, and returns what could be placed. A repeated id is recorded
// as the index warns it, through diagnose.NameClashes: one problem for every file of the id, each
// naming another. So is each name of a file the walk found under two names, the walk keeping one
// (tree.Tree.LinkedCopies), with a message saying so (linkedNameMessage). noun names one node of
// the kind, "issue" or "Note", as tree.Load takes it.
// aliases is called concurrently, on tree.LoadParallelOnRetry's goroutines, so it must be safe for
// that; loadTree records the load problems after it returns. aliasesLine returns the line of the
// aliases key in the file at a path aliases parsed, or 0; an alias problem cites it, as the index's
// warning does. When the load starts over, a node file gone at its read, the problems aliases
// recorded in the first pass are dropped, so each problem is recorded once, at the path the
// second pass read.
func (c *checker) loadTree(
	roots []string,
	noun string,
	aliases tree.AliasFunc,
	aliasesLine func(path string) int,
) (*tree.Tree, error) {
	recorded := len(c.problems)
	// The first pass's aliases calls have all returned before the second pass's begin, so the
	// rewind needs no lock.
	dropFirstPass := func() { c.problems = c.problems[:recorded] }
	loaded, err := tree.LoadParallelOnRetry(roots, noun, aliases, dropFirstPass)
	var problems tree.Errors
	if err != nil && !errors.As(err, &problems) {
		return loaded, err
	}
	// Recorded first, as the repeated ids are, both names of a linked pair come before their other
	// problems at the same line.
	for _, linked := range loaded.LinkedCopies() {
		name, other := c.store.Relative(linked.Node.Path), c.store.Relative(linked.Of)
		c.add(name, 0, diagnose.Duplicate, linkedNameMessage(noun, linked.Node.ID, other))
		c.add(other, 0, diagnose.Duplicate, linkedNameMessage(noun, linked.Node.ID, name))
	}
	var conflicts []tree.Conflict
	var others tree.Errors
	for _, problem := range problems {
		if !isRepeatedID(problem) {
			others = append(others, problem)
			continue
		}
		conflicts = append(conflicts, tree.Conflict{
			Key:   c.store.Relative(problem.Path),
			Other: c.store.Relative(problem.Other),
			Name:  tree.IDOf(problem.Path),
		})
	}
	// Recorded first, a file's repeated id stays before its other problems at the same line once
	// Run sorts the problems.
	for _, finding := range diagnose.NameClashes(conflicts) {
		c.add(finding.Path, finding.Line, finding.Code, finding.Message)
	}
	for _, problem := range others {
		relative := *problem
		relative.Other = c.store.Relative(problem.Other)
		line := 0
		if problem.Alias != "" {
			line = aliasesLine(problem.Path)
		}
		// Every problem tree.Load reports wraps a sentinel TreeKind knows; any other is reported
		// as a duplicate.
		code := diagnose.Duplicate
		if kind, isKnown := diagnose.TreeKind(problem); isKnown {
			code = kindCode(kind)
		}
		c.add(problem.Path, line, code, relative.Message())
	}
	return loaded, nil
}

// isRepeatedID reports whether problem is tree.Load's report of a node file whose id an earlier
// node file has, a tree.DuplicateIDError: the one duplicate that names another file but no alias.
func isRepeatedID(problem *tree.Error) bool {
	kind, isKnown := diagnose.TreeKind(problem)
	return isKnown && kind == diagnose.Duplicate && problem.Alias == "" && problem.Other != ""
}

// linkedNameMessage words the problem of one name of a node file the walk found under two names,
// one file, the node id, whose other name is other; noun names one node of the kind, "issue" or
// "Note". A move stopped after its link (a close, reopen or mv, of an issue or a Note) leaves it
// so, the two names in two roots or in one, and removing the name that is not at the node's own
// path ends the move.
func linkedNameMessage(noun string, id string, other string) string {
	return fmt.Sprintf("%v id %q: the same file as %s, under a second name, as a move stopped after "+
		"its link leaves it; remove the name that is not at the %s's own path",
		tree.ErrDuplicate, id, other, noun)
}

// kindCode is the Problem code of a problem of kind: a repeated alias is a duplicate, and every
// other Kind is its own code.
func kindCode(kind diagnose.Kind) diagnose.Kind {
	if kind == diagnose.RepeatedAlias {
		return diagnose.Duplicate
	}
	return kind
}

// readRegularFile is the read readFile makes, nodefile.ReadRegularFile; a test swaps it to change
// the tree mid-load.
var readRegularFile = nodefile.ReadRegularFile

// readFile reads the issue or Note file at path through nodefile.ReadRegularFile. A file it refuses
// unread, one no longer a regular file or grown past 1 MiB since the walk, is recorded as a
// not-regular problem, as the walk records one, and isRead is false with no error. Any other
// failed read is an error naming the file. It is safe to call concurrently: the read takes no lock,
// and recording the refusal holds c.mu.
func (c *checker) readFile(path string) (data []byte, isRead bool, err error) {
	data, err = readRegularFile(path)
	if refusal := diagnose.ReadRefusal(err); refusal != nil {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.add(path, 0, diagnose.NotRegular, refusal.Error())
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("%s: %w", c.store.Relative(path), err)
	}
	return data, true, nil
}
