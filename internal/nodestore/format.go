package nodestore

import (
	"bytes"
	"errors"
	"io/fs"

	"github.com/airiclenz/capcom/internal/nodefile"
)

// Formatted is the outcome of a Format: the node files it rewrote, or with isCheck would rewrite,
// and its warnings, each naming its file relative to the working tree root with forward slashes.
type Formatted struct {
	// Paths are the rewritten files, in tree order.
	Paths []string
	// Warnings are every tree problem, as a *tree.Error, then, file by file, a *FileError for each
	// file that does not parse and one for each validation problem of a file that does not validate.
	Warnings []error
}

// Format brings every node file the kind's tree places to its canonical form: a file whose bytes
// differ from the serialization of its parsed node is rewritten, unless isCheck, and listed either
// way. It never resolves an argument, so it works on a Kind without a Resolver. Unlike Create and
// Edit it asks no FormatGate: it rewrites a file even when the file carries a key line of a newer
// store format than config.yaml declares, a line capcom check reports, and it raises no format.
//
// A tree problem, and a file that does not parse or validate, is a warning and the file is left
// alone. A tree that cannot be loaded at all fails as it is, its files relative to the working
// tree root; a node file gone since the load, moved or removed by another session, is skipped, and
// one that cannot be read otherwise, or that nodefile.ReadRegularFile refuses unread (not a regular
// file, or larger than 1 MiB), fails with a *FileError at it. Right before it rewrites a file it
// reads the file again: a file gone by then is skipped and not listed, any other read failure is a
// *FileError at it as before, and bytes that are no longer the ones first read fail with a
// *ConflictError at it with no etags, leaving the newer file as it is. A file removed or moved between the re-read and the write fails with a *FileError
// at it and is not recreated; any other failed write is returned as it is. Files rewritten before a
// failure stay rewritten; an edit landing between the re-read and the write is still overwritten.
func (k *Kind[T]) Format(isCheck bool) (Formatted, error) {
	nodes, problems, err := k.load()
	if err != nil {
		return Formatted{}, err
	}
	var formatted Formatted
	for _, problem := range problems {
		formatted.Warnings = append(formatted.Warnings, k.relativeTreeError(problem))
	}

	for _, node := range nodes.Nodes() {
		path := k.relative(node.Path)
		data, err := nodefile.ReadRegularFile(node.Path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return Formatted{}, k.fileError(node.Path, err)
		}
		parsed, err := k.codec.Parse(path, data)
		if err != nil {
			formatted.Warnings = append(formatted.Warnings, k.fileError(node.Path, err))
			continue
		}
		if invalid := k.codec.Validate(path, parsed); len(invalid) > 0 {
			for _, problem := range invalid {
				formatted.Warnings = append(formatted.Warnings, k.fileError(node.Path, problem))
			}
			continue
		}
		if bytes.Equal(data, k.codec.Serialize(parsed)) {
			continue
		}
		if !isCheck {
			isGone, err := k.formatRecheck(node.Path, data)
			if err != nil {
				return Formatted{}, err
			}
			if isGone {
				continue
			}
			if _, err := k.write(node.Path, node.ID, parsed, replaceFile); err != nil {
				return Formatted{}, err
			}
		}
		formatted.Paths = append(formatted.Paths, path)
	}
	return formatted, nil
}

// formatRecheck reads the node file at path again right before Format rewrites it, and reports
// whether the file is gone, moved or removed by another session since Format first read it. It
// fails as Format documents when the file cannot be read otherwise or no longer holds data, the
// bytes Format first read.
func (k *Kind[T]) formatRecheck(path string, data []byte) (bool, error) {
	beforeRecheck(path)
	current, err := nodefile.ReadRegularFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, k.fileError(path, err)
	}
	if !bytes.Equal(current, data) {
		return false, k.changedError(path, nil)
	}
	return false, nil
}
