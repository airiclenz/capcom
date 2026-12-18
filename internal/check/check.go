// Package check validates a whole store at once, for `capcom check`: the config, the issue tree
// and the Knowledge tree, read straight from the files and never from the index. It owns no rule
// of its own beyond resolving deps, related links, plans and superseded-by links, and checking that
// a Note's format-3 keys sit in a store declaring format 3; it collects what the config parser,
// the tree loader, the issue and Note parsers and validators, the git conflict-marker scan of
// package rawfm, the dependency cycle search and the Ref verifier report, each as a
// Problem citing the file and, when known, the line (ADR 0006). It also reports a block file (the
// file config.yaml names under agents.file, AGENTS.md by default) whose capcom Managed block is out
// of date or whose markers are tangled, and one that cannot be read, being not a regular file or
// larger than 1 MiB; a block file without the block, or no block file at all, is no problem. When
// the block file carries the block and is not AGENTS.md, it reports an AGENTS.md that neither
// resolves to the block file nor imports it, one that still holds capcom markers, and one that
// cannot be read. When the block file carries the block, it reports each agent guide config.yaml
// lists under agents.guides that neither resolves to AGENTS.md nor imports it, and one that cannot
// be read; a missing guide, or one that links outside the working tree, is no problem.
//
// At the store format that keeps closed issues apart, Run reads the issue tree across both of its
// roots, and an id in both is a repeated id like any other. Two steps write: Rejoin merges back an
// issue a merge in progress left in both roots, while git's index holds its common ancestor, and
// Heal moves an issue whose file a hand edit left in the wrong root to the root it belongs in; Run
// never writes.
//
// Apart from the problems, SeedWarnings lists the seeded Notes the base set of this binary holds a
// newer text for, as warnings: such a Note is valid, and Run never reports it. RunWithWarnings
// also lists, from the issues it read, the open, non-standing issues whose body has no Acceptance
// section, as warnings too, and MentionWarnings lists each backticked near miss of an item id in
// the body of an open issue or of a Note.
package check

import (
	"cmp"
	"errors"
	"slices"
	"sync"

	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/internal/diagnose"
	"github.com/airiclenz/capcom/internal/rawfm"
	"github.com/airiclenz/capcom/internal/store"
)

// Run validates the opened store s and returns every problem it finds, ordered by path and line,
// or nil for a valid store. It fails when a store file or directory cannot be read.
func Run(s *store.Store) ([]Problem, error) {
	result, err := RunWithWarnings(s)
	return result.Problems, err
}

// Result is what RunWithWarnings found in one store: its problems and warnings, and how many issue
// and Note files it checked.
type Result struct {
	// Problems is every problem found, ordered by path and line, or nil for a valid store.
	Problems []Problem
	// Warnings is one warning for every open, non-standing issue whose body has no Acceptance
	// section, ordered by path, or nil when there is none.
	Warnings []string
	// IssueFiles is the number of issue files checked, across both roots of the issue tree: each
	// file the load kept or left out for a repeated id, parsed or not, counted once however many
	// times the load started over.
	IssueFiles int
	// NoteFiles is the number of Note files checked, counted as IssueFiles is.
	NoteFiles int
}

// RunWithWarnings validates the opened store s as Run does and also returns, from the same read
// of the issue tree, one warning for every open, non-standing issue whose body has no Acceptance
// section (issue.NeedsAcceptanceWarning), and the number of issue and Note files it checked. Each
// warning names the issue's file and the command that adds the section. A warning is no Problem:
// a store whose only findings are warnings is valid.
func RunWithWarnings(s *store.Store) (Result, error) {
	run := checker{store: s}
	if err := run.issues(); err != nil {
		return Result{}, err
	}
	if err := run.notes(); err != nil {
		return Result{}, err
	}
	if err := run.agentsBlock(); err != nil {
		return Result{}, err
	}
	slices.SortStableFunc(run.problems, func(a, b Problem) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Line, b.Line))
	})
	return Result{
		Problems:   run.problems,
		Warnings:   run.warnings,
		IssueFiles: run.issueFiles,
		NoteFiles:  run.noteFiles,
	}, nil
}

// ConfigProblems turns err, a store.Open failure, into the problems check reports for it: the one
// config problem when config.yaml cannot be used, since every issue rule reads the config, and nil
// for any other failure.
func ConfigProblems(err error) []Problem {
	var configFailure *config.Error
	if !errors.As(err, &configFailure) {
		return nil
	}
	return []Problem{{
		Path:    configFailure.Path,
		Line:    configFailure.Line,
		Code:    diagnose.Config,
		Message: configFailure.Message,
	}}
}

// checker collects the problems of one store, the warnings of its issues without an Acceptance
// section, and the number of issue and Note files it checked.
type checker struct {
	store    *store.Store
	problems []Problem
	// warnings is the warnings of the open, non-standing issues without an Acceptance section
	// (checker.acceptanceWarnings), set once the issue tree is loaded.
	warnings []string
	// issueFiles and noteFiles are the number of issue and Note files the tree loads found
	// (checker.loadTree), set once each tree is loaded.
	issueFiles int
	noteFiles  int
	// mu guards problems, and the maps the issue and Note read callbacks fill, while
	// tree.LoadParallelOnRetry calls those callbacks concurrently. Every other step runs on one
	// goroutine, before or after the load, and takes no lock.
	mu sync.Mutex
}

// add records one problem at the absolute or worktree-relative path.
func (c *checker) add(path string, line int, code diagnose.Kind, message string) {
	c.problems = append(c.problems, Problem{
		Path:    c.store.Relative(path),
		Line:    line,
		Code:    code,
		Message: message,
	})
}

// checkConflictMarkers records every git conflict marker in the issue or Note file at path. A read
// callback calls it holding c.mu.
func (c *checker) checkConflictMarkers(path string, data []byte) {
	for _, marker := range rawfm.ConflictMarkers(data) {
		c.add(path, marker.Line, diagnose.Conflict, rawfm.ConflictMessage(marker))
	}
}

// addParseFailure records failure, the finding that the file at path does not parse, at the line
// its parser blamed. A parser blames a conflict marker in the frontmatter with the conflict
// problem's own words, which checkConflictMarkers has already recorded, so that failure is not
// recorded twice. A read callback calls it holding c.mu, in the same locked step as
// checkConflictMarkers.
func (c *checker) addParseFailure(path string, failure diagnose.Finding) {
	conflict := Problem{Path: c.store.Relative(path), Line: failure.Line, Code: diagnose.Conflict, Message: failure.Message}
	if slices.Contains(c.problems, conflict) {
		return
	}
	c.add(path, failure.Line, diagnose.Frontmatter, failure.Message)
}
