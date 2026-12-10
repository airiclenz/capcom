package nodestore

import (
	"errors"
	"io/fs"
	"path/filepath"

	"github.com/airiclenz/capcom/internal/tree"
)

// Create writes a new node of the kind, named id, below the node parent names (its id, one of its
// Aliases or a unique id prefix; "" places it at the top of the tree), with the content build
// returns. It returns the node written and the tree problems that do not concern it, their paths
// relative to the working tree root with forward slashes, for the caller to report as warnings.
//
// It runs, in this order, stopping at the first failure:
//  1. id validation: an invalid id fails with an error wrapping tree.ErrInvalidID.
//  2. the Tree load: a tree that cannot be loaded at all fails with its *tree.Error or tree.Errors.
//     A Kind given a claims source (WithClaims) asks it first who holds id; when it reports the
//     trees clean, Create loads no tree: the claim is the source's holder, the parent resolves
//     through the Kind's resolver, failing as it does, and step 5 finds no problem.
//  3. the claim: a file that holds id, as tree.Tree.Claimant finds it with RecoverAliases, is an
//     *ExistsError at that file worded by how it holds id: a node of the tree answering to id, as
//     its id or one of its Aliases; a node file inside an orphan directory, which the tree leaves
//     out; a file left out for its repeated id; or a node file that does not parse but whose raw
//     frontmatter still lists id as an alias.
//  4. the --parent resolution: tree.ErrNotFound or tree.ErrAmbiguous, unwrapped, or, for a name
//     two files claim, a *tree.Error wrapping tree.ErrDuplicate that names both files, or, for a
//     name only an unusable file claims, a *tree.UnusableError naming it, which matches
//     tree.ErrNotFound; then the parent's children directory, at its mirrored path in the
//     creation root, existing as anything but a real directory, a *tree.Error naming it.
//  5. triage: a tree problem naming the new file, the parent's file or the parent's children
//     directory blocks the write and comes back as the failure, a tree.Errors.
//  6. build, whose failure is returned as it is.
//  7. validation: a node that does not validate fails with a *FileError at the new file, listing
//     every problem and citing the first problem's line.
//  8. the parent re-check: below a parent, the parent's node file is checked again, and a parent
//     file another session removed or cannot be checked fails with a *FileError at it, creating
//     neither the parent's children directory nor the new file.
//  9. the format gate, after every check: when the new file carries a key line of a newer store
//     format than the store declares, whatever the line holds, the Kind's FormatGate refuses the
//     write, by default with a *store.FormatError naming the new file, and nothing is written.
//  10. the exclusive write, which never replaces a file: a file that appeared at the new node's
//     path since the claim fails with the *ExistsError naming it; any other failure is returned
//     as it is.
//
// Once a node written at the top of the tree has landed, the Kind's sync hook runs (WithSync), its
// outcome on the Written's Effects; a node written below a parent runs none. The Tree load, the
// parent re-check and the write go through the Kind's FS (WithFS), and the gate is the Kind's
// FormatGate (WithFormatGate).
func (k *Kind[T]) Create(
	id string,
	parent string,
	build func() (T, error),
) (Written, tree.Errors, error) {
	if err := tree.ValidateID(id); err != nil {
		return Written{}, nil, err
	}
	path, parentPath, warnings, err := k.newNodeFile(id, parent)
	if err != nil {
		return Written{}, nil, err
	}

	node, err := build()
	if err != nil {
		return Written{}, nil, err
	}
	encoded, err := k.encode(path, node)
	if err != nil {
		return Written{}, nil, err
	}
	if parentPath != "" {
		// Writing below a parent whose node file is gone would recreate its children directory
		// with no node file.
		if _, err := k.fsys.Lstat(parentPath); err != nil {
			return Written{}, nil, k.fileError(parentPath, err)
		}
	}
	if err := k.gateFormat(path, encoded); err != nil {
		return Written{}, nil, err
	}
	written, err := k.place(path, id, encoded, createFile)
	if errors.Is(err, fs.ErrExist) {
		// Another writer placed the file after the claim passed.
		return Written{}, nil, k.existsError(id, tree.Node{ID: id, Path: path})
	}
	if err != nil {
		return Written{}, nil, err
	}
	if parentPath == "" {
		k.runSync(&written.Effects)
	}
	return written, warnings, nil
}

// newNodeFile runs Create's steps 2 to 5 for the new node id below the node parent names ("" at the
// top): it returns the new node's file, the file of that parent ("" at the top) and the tree
// problems that concern neither. It asks the Kind's claims source first and loads the tree only
// when the source does not report the trees clean.
func (k *Kind[T]) newNodeFile(id string, parent string) (string, string, tree.Errors, error) {
	path, parentPath, isClean, err := k.newNodeFileFromClaims(id, parent)
	if err != nil || isClean {
		return path, parentPath, nil, err
	}
	return k.newNodeFileFromTree(id, parent)
}

// newNodeFileFromClaims runs newNodeFile through the Kind's claims source, which a clean pair of
// trees leaves with no problem to report: the id is checked against the source's holder, the
// parent resolved through the Kind's resolver and the new file placed by tree.NewNodePath. isClean
// is false, with nothing else, when the Kind has no claims source or no resolver or the source
// does not report the trees clean; a failure of the source itself comes back as it is.
func (k *Kind[T]) newNodeFileFromClaims(
	id string,
	parent string,
) (path string, parentPath string, isClean bool, err error) {
	if k.claims == nil || k.resolver == nil {
		return "", "", false, nil
	}
	claim, isTaken, isClean, err := k.claims(id)
	if err != nil || !isClean {
		return "", "", false, err
	}
	if isTaken {
		claim.Path = filepath.Join(k.worktreeRoot, claim.Path)
		return "", "", true, k.claimRefusal(id, claim)
	}
	if parent != "" {
		target, err := k.resolver.Resolve(parent)
		if err != nil {
			return "", "", true, k.resolveFailure(err)
		}
		parentPath = filepath.Join(k.worktreeRoot, filepath.FromSlash(target.Path))
	}
	path, err = tree.NewNodePath(k.roots, id, parentPath)
	if err != nil {
		return "", "", true, k.resolveFailure(err)
	}
	return path, parentPath, true, nil
}

// newNodeFileFromTree runs newNodeFile through the Tree load: the id is checked by
// tree.Tree.Claimant with RecoverAliases, the parent resolved and the new file placed by
// newNodePath, and the load's problems triaged against the new file and the parent's.
func (k *Kind[T]) newNodeFileFromTree(id string, parent string) (string, string, tree.Errors, error) {
	nodes, problems, err := k.load()
	if err != nil {
		return "", "", nil, err
	}
	claim, isTaken, err := nodes.Claimant(id, "", k.RecoverAliases)
	if err != nil {
		return "", "", nil, err
	}
	if isTaken {
		return "", "", nil, k.claimRefusal(id, claim)
	}
	path, parentPath, err := newNodePath(nodes, id, parent)
	if err != nil {
		return "", "", nil, k.resolveFailure(err)
	}
	warnings, err := k.triage(problems, k.relative(path), k.relative(parentPath))
	if err != nil {
		return "", "", nil, err
	}
	return path, parentPath, warnings, nil
}

// newNodePath returns the file of the new node id, below the node parent resolves to or at the top
// of the tree when parent is "", and the file of that parent node, "" at the top. The new file is
// always in the tree's first root, the creation root, below a parent whose file is in another root
// too, at the mirrored path of the parent's children directory. A parent that does not resolve
// fails as tree.Resolve does.
func newNodePath(nodes *tree.Tree, id string, parent string) (string, string, error) {
	parentNode := tree.Node{}
	if parent != "" {
		resolved, err := nodes.Resolve(parent)
		if err != nil {
			return "", "", err
		}
		parentNode = resolved
	}
	path, err := nodes.PathIn(nodes.Roots()[0], id, parentNode.ID)
	if err != nil {
		return "", "", err
	}
	return path, parentNode.Path, nil
}
