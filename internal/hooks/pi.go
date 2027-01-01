package hooks

import _ "embed"

// PiPath is the pi extension InstallPi writes, relative to the working tree root. pi loads it when
// it starts in that directory and the user trusts the project.
const PiPath = ".pi/extensions/capcom.ts"

// piExtension is the extension InstallPi writes: a TypeScript module that runs capcom prime and adds
// the Briefing to the model's context. It is not ompExtension, since pi has other events and another
// package name than OMP.
//
//go:embed pi_extension.ts
var piExtension []byte

// InstallPi writes the capcom prime extension to PiPath in the working tree at worktreeRoot,
// creating the directory when missing, and reports whether it wrote the file. The file is read and
// written as InstallCopilot does. A file that is not a regular file, is larger than 1 MiB, cannot be
// read or replaced, or that MergePi refuses fails as *Error naming PiPath and is left untouched; a
// failed write of a new file returns nodefile.WriteFileAtomic's error as is.
func InstallPi(worktreeRoot string) (Status, error) {
	return installFile(worktreeRoot, PiPath, MergePi)
}

// InspectPi reports what InstallPi would do in the working tree at worktreeRoot and writes nothing.
// It fails with the same *Error on a file InstallPi cannot read or MergePi refuses; a write failure
// only InstallPi can meet.
func InspectPi(worktreeRoot string) (Status, error) {
	status, _, err := planFile(worktreeRoot, PiPath, MergePi)
	return status, err
}

// MergePi returns the capcom prime extension and Added for blank content, which a missing file has.
// Content that already runs capcom prime is returned unchanged with Present, so an edited extension
// is kept. Any other content fails as *Error naming PiPath.
func MergePi(content []byte) (merged []byte, status Status, err error) {
	return mergeExtension(PiPath, piExtension, content)
}
