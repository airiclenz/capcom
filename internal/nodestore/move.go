package nodestore

import (
	"errors"

	"github.com/airiclenz/capcom/internal/nodefile"
	"github.com/airiclenz/capcom/internal/tree"
)

// Destination is where Move takes a node: a new id, a new parent, or both.
type Destination struct {
	// ID is the node's new id; "" keeps its id.
	ID string
	// Parent names the node to move it below (its id, one of its Aliases or a unique id prefix);
	// "" is the top of the tree. It is used only when IsReparented.
	Parent string
	// IsReparented reports whether the node moves below Parent; otherwise it keeps its parent.
	IsReparented bool
}

// Moved is the outcome of a Move: the node written at its new id and file, with its new etag, and
// where it was before. Every path is relative to the working tree root with forward slashes, and a
// file the move carried along inside the node's children directory is named at its new path.
type Moved struct {
	Written
	// OldID is the node's id before the move.
	OldID string
	// OldPath is the node file before the move.
	OldPath string
	// ChildrenDirs are the node's children directory in every root of its tree, before and after
	// the move, relative to the working tree root with forward slashes, in the order of the roots,
	// whether or not the directory exists there: a file inside one now lives below its New.
	ChildrenDirs []tree.DirRename
	// Unread are the files of other nodes that do not parse, so the references in them to the
	// moved node could not be checked and were left as they are.
	Unread []string
	// UnreadNotes are the Note files that do not parse or cannot be read, so their Refs to the
	// moved node file or its children directory could not be checked and were left as they are, and
	// the Knowledge directory itself when it could not be walked. A Note file Unread names is left
	// out.
	UnreadNotes []string
	// RefsRewritten are the Note files whose Refs the move rewrote to the new path of the node file
	// or its children directory, in walk order.
	RefsRewritten []string
	// LeftInPlace are the emptied old parent directories the move's cleanup could not remove, each
	// a *FileError at the directory saying why. The move itself has landed.
	LeftInPlace []*FileError
}

// Move renames the node ref names (its id, one of its Aliases or a unique id prefix), moves it
// below another, or both, as to says, carrying its subtree along. A rename keeps the old id as an
// Alias and renames, in every node file, the node's own among them, the entries of the kind's
// reference fields that name the old id or an Alias, keeping one entry per new id; the node's own
// self-refused fields (a Note's superseded-by) drop an entry naming the new id. A rename and a
// re-parent alike rewrite, in every Note file of the store, each Ref naming the node file, its
// children directory or a path below it to its new path, keeping its `#symbol`; a Note that cannot
// be checked is reported in Moved.UnreadNotes and never fails the move. Every file the move
// rewrites whose frontmatter held a YAML comment, the node's own file among them, is named on
// Effects.DroppedComments at its path after the move. It returns the node moved and the tree
// problems that do not concern it, their paths relative to the working tree root with forward
// slashes, for the caller to report as warnings once it has renamed the paths inside the moved
// children directory.
//
// It resolves ref and to.Parent against the Tree it loads, never through the Resolver, and runs,
// in this order, stopping at the first failure:
//  1. the Tree load: a tree that cannot be loaded at all fails with its *tree.Error or tree.Errors.
//  2. the resolution of ref, then of to.Parent: tree.ErrNotFound or tree.ErrAmbiguous, unwrapped,
//     or, for a name two files claim, a *tree.Error wrapping tree.ErrDuplicate naming both files,
//     or, for a name only an unusable file claims, a *tree.UnusableError naming it, which matches
//     tree.ErrNotFound. The exact id of a node whose file does not parse resolves, and fails at
//     the plan.
//  3. the plan: an id another node holds is an *ExistsError; a new parent whose children path
//     exists as anything but a real directory is the *tree.Error naming that path and wrapping
//     tree.ErrNotDirectory; the node file that does not parse, or any other refusal (an invalid
//     id, a parent inside the node's own subtree), a *FileError.
//  4. on a rename, the claim: a file other than the node's own that holds the new id, as
//     tree.Tree.Claimant finds it with RecoverAliases, is an *ExistsError at that file worded by
//     how it holds the id: a node file inside an orphan directory, a file left out for its repeated
//     id, or a node file that does not parse but whose raw frontmatter still lists the new id as an
//     alias. It runs before triage, so such a file is refused even where triage would block.
//  5. triage: a tree problem naming the node's file, its new file, the new parent's file or one of
//     their children directories blocks the move and comes back as the failure, a tree.Errors.
//  6. the etag check: when ifMatch is set and is not the node file's etag, a *ConflictError.
//  7. the renames and rewrites, taken back on failure: a file the move rewrites that changed since
//     the plan read it is a *ConflictError at that file naming any step that could not be taken
//     back, with no etags; any other failure a *FileError at the node's file naming the failing
//     path and any step that could not be taken back. Once they have landed, an emptied old parent
//     directory the move's cleanup could not remove is no failure: Moved.LeftInPlace names it.
//
// Once the renames and rewrites have landed, the Kind's sync hook runs (WithSync), its outcome on
// the Moved's Effects.
func (k *Kind[T]) Move(ref string, to Destination, ifMatch string) (Moved, tree.Errors, error) {
	nodes, problems, err := k.load()
	if err != nil {
		return Moved{}, nil, err
	}
	node, err := nodes.Resolve(ref)
	if err != nil {
		return Moved{}, nil, k.resolveFailure(err)
	}
	destination := tree.Destination{ID: node.ID, ParentID: node.ParentID}
	if to.ID != "" {
		destination.ID = to.ID
	}
	parentPath := ""
	if to.IsReparented {
		parent, err := resolveParent(nodes, to.Parent)
		if err != nil {
			return Moved{}, nil, k.resolveFailure(err)
		}
		destination.ParentID, parentPath = parent.ID, parent.Path
	}

	move, err := k.planNodeMove(nodes, node, destination)
	if err != nil {
		return Moved{}, nil, k.planFailure(err, node)
	}
	isRenamed := move.NewID != node.ID
	if isRenamed {
		claim, isTaken, err := nodes.Claimant(move.NewID, node.Path, k.RecoverAliases)
		if err != nil {
			return Moved{}, nil, err
		}
		if isTaken {
			return Moved{}, nil, k.claimRefusal(move.NewID, claim)
		}
	}
	warnings, err := k.triage(problems, k.relative(node.Path), k.relative(move.NewPath), k.relative(parentPath))
	if err != nil {
		return Moved{}, nil, err
	}
	if current := nodefile.ETag(move.original); ifMatch != "" && ifMatch != current {
		return Moved{}, nil, k.conflictError(node.Path, ifMatch, current)
	}
	leftInPlace, err := k.applyMove(move.Move)
	if err != nil {
		if changed := k.applyChangedFailure(err); changed != nil {
			return Moved{}, nil, changed
		}
		return Moved{}, nil, k.fileError(node.Path, err)
	}

	moved := Moved{
		Written: Written{ID: move.NewID, Path: k.relative(move.NewPath), ETag: nodefile.ETag(move.content)},
		OldID:   node.ID,
		OldPath: k.relative(node.Path),
	}
	moved.ChildrenDirs = k.movedDirs(move)
	moved.Unread = k.movedPaths(move, move.unread)
	moved.UnreadNotes = k.movedPaths(move, move.unreadNotes)
	moved.RefsRewritten = k.movedPaths(move, move.refsRewritten)
	for _, path := range k.movedPaths(move, move.commented) {
		moved.DroppedComments.add(path)
	}
	for _, failure := range leftInPlace {
		moved.LeftInPlace = append(moved.LeftInPlace, k.cleanupFailure(failure, node))
	}
	k.runSync(&moved.Effects)
	return moved, warnings, nil
}

// movedPaths returns paths, files the plan of move read, relative to the working tree root with
// forward slashes and at where each lives after the move: a file inside the moved node's children
// directory, in any root, is named below its new one. It returns nil for no paths.
func (k *Kind[T]) movedPaths(move *nodeMove, paths []string) []string {
	if len(paths) == 0 {
		return nil
	}
	relative := make([]string, 0, len(paths))
	for _, path := range paths {
		relative = append(relative, k.relative(path))
	}
	// A path is moved exactly as a Ref naming it is rewritten.
	moved, _ := k.movedRefs(move.Move, relative)
	return moved
}

// movedDirs returns the moved node's children directory in every root of the tree, before and
// after move, relative to the working tree root with forward slashes, in the order of the roots.
func (k *Kind[T]) movedDirs(move *nodeMove) []tree.DirRename {
	dirs := make([]tree.DirRename, 0, len(move.ChildrenDirs))
	for _, dir := range move.ChildrenDirs {
		dirs = append(dirs, tree.DirRename{Old: k.relative(dir.Old), New: k.relative(dir.New)})
	}
	return dirs
}

// resolveParent returns the node parent resolves to in nodes, or the zero node, the top of the
// tree, for "". A parent that does not resolve fails as tree.Resolve does.
func resolveParent(nodes *tree.Tree, parent string) (tree.Node, error) {
	if parent == "" {
		return tree.Node{}, nil
	}
	return nodes.Resolve(parent)
}

// planFailure types err, the failure of the plan of a move of node: a new id another node holds
// is an *ExistsError naming that node's file; an unknown node or parent stays tree.ErrNotFound; a
// *tree.Error, a new parent's children path that is not a real directory, stays that *tree.Error,
// its path relative to the working tree root, as Create returns it; everything else, the node file
// that does not parse among it, is a *FileError at the node's file, at its line when known.
func (k *Kind[T]) planFailure(err error, node tree.Node) error {
	var taken *tree.TakenError
	if errors.As(err, &taken) {
		return k.existsError(taken.ID, taken.Owner)
	}
	if errors.Is(err, tree.ErrNotFound) {
		return err
	}
	var problem *tree.Error
	if errors.As(err, &problem) {
		return k.relativeTreeError(problem)
	}
	return k.fileError(node.Path, err)
}
