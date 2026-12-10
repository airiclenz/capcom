package index

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/airiclenz/capcom/internal/diagnose"
	"github.com/airiclenz/capcom/internal/nodestore"
	"github.com/airiclenz/capcom/internal/store"
	"github.com/airiclenz/capcom/internal/tree"
)

// lstat stats a node file the walk found, on several goroutines at once (statNodes). It is a
// variable so a test can remove the file between the walk and its stat.
var lstat = os.Lstat

// linkedPairAge is how old the change time of a file under two names must be before the index
// refresh warns about the pair (warnLinkedPairs): a move links the file at its new path before it
// removes the old one, so a younger pair is most likely a move still under way.
const linkedPairAge = 5 * time.Second

// statWorkers is the most goroutines walkIssues stats the walked node files on at once; a test sets
// it to 1 to stat them one at a time, in walk order.
var statWorkers = min(runtime.GOMAXPROCS(0), 8)

// walkIssues lists the node files of the tree stored across roots (the issue tree, in one root or
// two, or the Knowledge tree), in path order, with paths relative to worktreeRoot. It adapts
// tree.Walk, the one directory walk, walking every root in one walk, so a node's parent and an
// orphan directory are decided across all of them: each node file is stat'ed for the refresh to
// compare, on a few goroutines at once (statNodes), and each walk problem — a file whose
// name is not a valid id, an entry that is not a regular file, a node file over 1 MiB, a directory
// without a valid node file in any root, left out with its whole subtree — is warned about
// through r. A missing root reads as empty. A file gone before its stat is skipped. Every node file the
// walk keeps is listed, the ones below a repeated id included: persistMembership leaves those out
// by the one membership verdict of the refresh. Each is listed with its size and mtime and with
// the change time and identity changeStamp gives it. A walk or stat failure names its path relative to
// worktreeRoot.
// It also returns the names the files the walk leaves out claim, as tree.ClaimOnlyFacts, the one
// builder tree.Load claims through, finds them with content, the ContentFunc of the tree's kind,
// over the walk problems, without their kind, and the node files the walk left out as a second
// name of a file it kept, as tree.WalkLinked gives them, for the caller to warn about
// (warnLinkedPairs).
func walkIssues(
	worktreeRoot string,
	roots []string,
	content tree.ContentFunc,
	r *refresher,
) ([]foundFile, []claim, []tree.LinkedCopy, error) {
	nodes, linked, problems, err := tree.WalkLinked(roots)
	if err != nil {
		return nil, nil, nil, relativePathError(worktreeRoot, err)
	}
	for _, problem := range problems {
		// A walk reports only invalid ids, entries left out unread and orphan directories, each
		// wrapping a sentinel TreeKind knows.
		kind, _ := diagnose.TreeKind(problem)
		path, _ := store.RelativePath(worktreeRoot, problem.Path)
		r.warn(kind, path, 0, problem.Message())
	}
	// The noun only words the alias problems ClaimOnlyFacts drops.
	claims := factClaims(worktreeRoot, tree.ClaimOnlyFacts(problems, "node", content))

	stats := statNodes(nodes)
	found := make([]foundFile, 0, len(nodes))
	rootPrefix := worktreeRoot + string(filepath.Separator)
	for index, node := range nodes {
		path := relativeBelow(worktreeRoot, rootPrefix, node.Path)
		info, err := stats[index].info, stats[index].err
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, nil, nil, fmt.Errorf("%s: %w", path, err)
		}
		ctime, identity := changeStamp(node.Path, info)
		found = append(found, foundFile{
			path:     path,
			absolute: node.Path,
			id:       node.ID,
			parentID: node.ParentID,
			size:     info.Size(),
			mtime:    info.ModTime().UnixNano(),
			ctime:    ctime,
			identity: identity,
		})
	}
	byPath := func(a, b foundFile) int { return strings.Compare(a.path, b.path) }
	if !slices.IsSortedFunc(found, byPath) {
		slices.SortFunc(found, byPath)
	}
	return found, claims, linked, nil
}

// warnLinkedPairs warns through r, as a duplicate, about each of linked, a node file the walk left
// out as a second name of a file it kept, naming both paths relative to worktreeRoot, once the
// file's change time is linkedPairAge before the refresh start or more, or unknown (changeStamp
// gives 0): a move stopped after its link left it, and capcom check reports it. A younger pair is
// most likely a move still under way, and a copy gone before its stat a move that finished: neither
// is warned about. Any other stat failure leaves the age unknown.
func warnLinkedPairs(worktreeRoot string, linked []tree.LinkedCopy, r *refresher) {
	for _, pair := range linked {
		var ctime int64
		info, err := lstat(pair.Node.Path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err == nil {
			ctime, _ = changeStamp(pair.Node.Path, info)
		}
		if ctime != 0 && r.refreshed-ctime < linkedPairAge.Nanoseconds() {
			continue
		}
		path, _ := store.RelativePath(worktreeRoot, pair.Node.Path)
		other, _ := store.RelativePath(worktreeRoot, pair.Of)
		r.warn(diagnose.Duplicate, path, 0, fmt.Sprintf(
			"the same file as %s, under a second name, as a move stopped after its link leaves it; "+
				"run capcom check", other))
	}
}

// relativeBelow returns path relative to worktreeRoot with forward slashes, as store.RelativePath
// gives it: cut from rootPrefix, worktreeRoot followed by a separator, when path starts with it,
// as the clean path a walk of a root below worktreeRoot joins does, and through
// store.RelativePath otherwise.
func relativeBelow(worktreeRoot, rootPrefix, path string) string {
	if rest, isBelow := strings.CutPrefix(path, rootPrefix); isBelow && filepath.IsLocal(rest) {
		return filepath.ToSlash(rest)
	}
	relative, _ := store.RelativePath(worktreeRoot, path)
	return relative
}

// nodeStat is what lstat gave for one node file.
type nodeStat struct {
	info fs.FileInfo
	err  error
}

// statNodes returns the lstat of the file of each of nodes, by index, read on at most statWorkers
// goroutines at once, so walkIssues, taking them in walk order, sees what statting them one at a
// time gives, the first failure included. With fewer than two workers or two nodes it stats them
// one at a time, in order.
func statNodes(nodes []tree.Node) []nodeStat {
	stats := make([]nodeStat, len(nodes))
	workers := min(statWorkers, len(nodes))
	if workers < 2 {
		for index, node := range nodes {
			info, err := lstat(node.Path)
			stats[index] = nodeStat{info: info, err: err}
		}
		return stats
	}
	indexes := make(chan int)
	var statters sync.WaitGroup
	for range workers {
		statters.Go(func() {
			// Each statter writes only the slots of the indexes it receives, so no two share one.
			for index := range indexes {
				info, err := lstat(nodes[index].Path)
				stats[index] = nodeStat{info: info, err: err}
			}
		})
	}
	for index := range nodes {
		indexes <- index
	}
	close(indexes)
	statters.Wait()
	return stats
}

// factClaims returns the claims of facts, as tree.ClaimOnlyFacts builds them: each fact's id and
// its Aliases, at its Key relative to worktreeRoot and with its parse state, its kind left for the
// caller to set.
func factClaims(worktreeRoot string, facts []tree.FileFact) []claim {
	var claims []claim
	for _, fact := range facts {
		path, _ := store.RelativePath(worktreeRoot, fact.Key)
		claims = append(claims, claim{name: fact.ID, path: path, parse: fact.Parse})
		for _, alias := range fact.Aliases {
			claims = append(claims, claim{name: alias, path: path, parse: fact.Parse})
		}
	}
	return claims
}

// contentThrough returns the tree.ContentFunc that reads through reader, the Kind reader of one
// tree, naming each file relative to worktreeRoot: a file that parses gives its Aliases, one that
// does not gives the ones its raw frontmatter still recovers, and one the reader refuses unread
// gives none. Any other read failure is returned.
func contentThrough[T any](worktreeRoot string, reader nodestore.Reader[T]) tree.ContentFunc {
	return func(path string) (tree.Content, error) {
		relPath, _ := store.RelativePath(worktreeRoot, path)
		reading, err := reader.Read(path, relPath)
		switch {
		case err != nil:
			return tree.Content{}, err
		case !reading.IsRead():
			return tree.Content{Parse: tree.UnreadFile}, nil
		case !reading.IsParsed():
			return tree.Content{Aliases: reading.Aliases, Parse: tree.UnparsedFile}, nil
		}
		return tree.Content{Aliases: reading.Aliases, Parse: tree.ParsedFile, IsUsable: reading.IsUsable()}, nil
	}
}

// relativePathError returns err naming its path relative to worktreeRoot when it is an
// *fs.PathError, and err unchanged otherwise.
func relativePathError(worktreeRoot string, err error) error {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		path, _ := store.RelativePath(worktreeRoot, pathErr.Path)
		return fmt.Errorf("%s: %w", path, err)
	}
	return err
}
