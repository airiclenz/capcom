package nodestore

import (
	"errors"
	"slices"
	"strings"

	"github.com/airiclenz/capcom/internal/tree"
)

// load loads the kind's tree through the Kind's FS with ReadContent, so its Resolve refuses every
// name an unusable file claims, and the problems tree.LoadContentFS reports while still returning
// the tree of what it could place. A failure that returns no tree is returned with its files
// relative to the working tree root.
func (k *Kind[T]) load() (*tree.Tree, tree.Errors, error) {
	nodes, err := tree.LoadContentFS(k.fsys, k.roots, k.codec.Noun, k.ReadContent)
	if err == nil {
		return nodes, nil, nil
	}
	var problems tree.Errors
	if errors.As(err, &problems) {
		return nodes, problems, nil
	}
	var problem *tree.Error
	if errors.As(err, &problem) {
		return nil, nil, k.relativeTreeError(problem)
	}
	return nil, nil, err
}

// triage splits problems by the files a write touches, targets, given relative to the working tree
// root with forward slashes ("" entries are ignored). A problem blocks the write when it names a
// target as its file or as the other file of a duplicate, or is an orphan directory where a
// target's children go, in any root of the tree; the blocking problems come back as the failure.
// Every other problem is returned, its paths relative to the working tree root.
func (k *Kind[T]) triage(problems tree.Errors, targets ...string) (tree.Errors, error) {
	roots := make([]string, 0, len(k.roots))
	for _, root := range k.roots {
		roots = append(roots, k.relative(root))
	}
	var blocking tree.Errors
	var rest tree.Errors
	for _, problem := range problems {
		relative := k.relativeTreeError(problem)
		if isBlockingProblem(relative, targets, roots) {
			blocking = append(blocking, relative)
			continue
		}
		rest = append(rest, relative)
	}
	if len(blocking) > 0 {
		return nil, blocking
	}
	return rest, nil
}

// isBlockingProblem reports whether problem, its paths relative like targets, concerns one of
// targets: it is the target's file, the other file of the target's duplicate, or an orphan
// directory at the target's children directory, or at its mirrored path in another of roots, the
// roots of the tree relative like targets.
func isBlockingProblem(problem *tree.Error, targets []string, roots []string) bool {
	for _, target := range targets {
		if target == "" {
			continue
		}
		if problem.Path == target || problem.Other == target {
			return true
		}
		if !errors.Is(problem, tree.ErrOrphanDirectory) {
			continue
		}
		if slices.Contains(MirroredPaths(tree.ChildrenDir(target), roots), problem.Path) {
			return true
		}
	}
	return false
}

// MirroredPaths returns path, relative like roots and lying below one of them, at the same place
// below every root of roots; a path below none of them is returned alone.
func MirroredPaths(path string, roots []string) []string {
	for _, root := range roots {
		rest, isBelow := strings.CutPrefix(path, root+"/")
		if !isBelow {
			continue
		}
		mirrored := make([]string, 0, len(roots))
		for _, other := range roots {
			mirrored = append(mirrored, other+"/"+rest)
		}
		return mirrored
	}
	return []string{path}
}

// resolveFailure returns err, a failure of tree.Resolve, with the files of a duplicate's *tree.Error
// and the file of an *tree.UnusableError relative to the working tree root; any other failure
// comes back as it is.
func (k *Kind[T]) resolveFailure(err error) error {
	var problem *tree.Error
	if errors.As(err, &problem) {
		return k.relativeTreeError(problem)
	}
	var unusable *tree.UnusableError
	if errors.As(err, &unusable) {
		return &tree.UnusableError{Arg: unusable.Arg, Path: k.relative(unusable.Path)}
	}
	return err
}

// relativeTreeError returns a copy of problem whose Path and Other are relative to the working tree
// root with forward slashes; a path outside it is kept as it is.
func (k *Kind[T]) relativeTreeError(problem *tree.Error) *tree.Error {
	relative := *problem
	relative.Path = k.relative(problem.Path)
	relative.Other = k.relative(problem.Other)
	return &relative
}
