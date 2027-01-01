package hooks

import (
	"bytes"
	_ "embed"
)

// OMPPath is the OMP (oh-my-pi) extension InstallOMP writes, relative to the working tree root. OMP
// loads it when it starts in that directory.
const OMPPath = ".omp/extensions/capcom.ts"

// ompExtension is the extension InstallOMP writes: a TypeScript module that runs capcom prime and
// adds the Briefing to the model's context. OMP has no hooks file that names a shell command.
//
//go:embed omp_extension.ts
var ompExtension []byte

// extensionPrimeCall is the part of ompExtension and piExtension that runs capcom prime. A file
// holding it briefs its agent, whatever else its owner changed.
const extensionPrimeCall = `pi.exec("capcom", ["prime"]`

// extensionForeignMessage refuses a file at OMPPath or PiPath that does not run capcom prime: source
// code of another origin cannot be merged into.
const extensionForeignMessage = "the file exists and does not run " + PrimeCommand + "; move it away and run init again"

// InstallOMP writes the capcom prime extension to OMPPath in the working tree at worktreeRoot,
// creating the directory when missing, and reports whether it wrote the file. The file is read and
// written as InstallCopilot does. A file that is not a regular file, is larger than 1 MiB, cannot be
// read or replaced, or that MergeOMP refuses fails as *Error naming OMPPath and is left untouched; a
// failed write of a new file returns nodefile.WriteFileAtomic's error as is.
func InstallOMP(worktreeRoot string) (Status, error) {
	return installFile(worktreeRoot, OMPPath, MergeOMP)
}

// InspectOMP reports what InstallOMP would do in the working tree at worktreeRoot and writes
// nothing. It fails with the same *Error on a file InstallOMP cannot read or MergeOMP refuses; a
// write failure only InstallOMP can meet.
func InspectOMP(worktreeRoot string) (Status, error) {
	status, _, err := planFile(worktreeRoot, OMPPath, MergeOMP)
	return status, err
}

// MergeOMP returns the capcom prime extension and Added for blank content, which a missing file
// has. Content that already runs capcom prime is returned unchanged with Present, so an edited
// extension is kept. Any other content fails as *Error naming OMPPath.
func MergeOMP(content []byte) (merged []byte, status Status, err error) {
	return mergeExtension(OMPPath, ompExtension, content)
}

// mergeExtension is the merge rule of MergeOMP and MergePi for the extension file at path: blank
// content gives a copy of extension and Added, content that runs capcom prime comes back unchanged
// with Present, and any other content fails as *Error naming path.
func mergeExtension(path string, extension, content []byte) (merged []byte, status Status, err error) {
	switch {
	case len(bytes.TrimSpace(content)) == 0:
		return bytes.Clone(extension), Added, nil
	case bytes.Contains(content, []byte(extensionPrimeCall)):
		return content, Present, nil
	default:
		return nil, "", &Error{Path: path, Message: extensionForeignMessage}
	}
}
