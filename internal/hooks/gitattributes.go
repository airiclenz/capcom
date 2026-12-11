package hooks

import (
	"bytes"
	"path/filepath"
	"slices"
	"strings"
)

// GitattributesPath is the .gitattributes file InstallMergeAttribute adds to, relative to the
// working tree root.
const GitattributesPath = ".gitattributes"

// mergeDriverAttribute is the .gitattributes line that hands the open issues root's files to the
// capcom-log merge driver.
const mergeDriverAttribute = ".capcom/issues/**/*.md merge=capcom-log"

// ClosedMergeDriverAttribute is the .gitattributes line that hands the files of the closed issues
// root, which store format 7 adds, to the capcom-log merge driver.
const ClosedMergeDriverAttribute = ".capcom/issues-closed/**/*.md merge=capcom-log"

// Line endings of a .gitattributes file.
const (
	lineEndingLF   = "\n"
	lineEndingCRLF = "\r\n"
)

// InstallMergeAttribute appends the merge driver lines of both issue roots to the .gitattributes
// file in the working tree at worktreeRoot, creating the file when missing, and reports whether it
// wrote the file. A file that already holds both lines is left as it is, so a re-run changes
// nothing. The file is read through nodefile.ReadRegularFile, so a symlink is never followed and a
// named pipe never blocks. An existing file keeps its bytes, its permissions and its line ending:
// it is replaced byte for byte through nodefile.ReplaceFileVerbatim, never through
// nodefile.WriteFileAtomic, which would turn CRLF into LF and reset the mode. A file that is not a
// regular file, is larger than 1 MiB, or cannot be read or replaced fails as *Error naming
// GitattributesPath; a failed write of a new file returns nodefile.WriteFileAtomic's error as is.
func InstallMergeAttribute(worktreeRoot string) (Status, error) {
	return installFile(worktreeRoot, GitattributesPath, mergeAttribute)
}

// InspectMergeAttribute reports what InstallMergeAttribute would do to the .gitattributes file in
// the working tree at worktreeRoot and writes nothing: Added when InstallMergeAttribute would write
// the file, Present when it already holds both lines. It reads the file as InstallMergeAttribute
// does, so it fails with the same *Error on a file InstallMergeAttribute cannot read; a write
// failure only InstallMergeAttribute can meet.
func InspectMergeAttribute(worktreeRoot string) (Status, error) {
	status, _, err := planFile(worktreeRoot, GitattributesPath, mergeAttribute)
	return status, err
}

// mergeAttribute is AppendMergeAttribute as a mergeFunc.
func mergeAttribute(content []byte) ([]byte, Status, error) {
	appended, isAdded := AppendMergeAttribute(content)
	return appended, statusOf(isAdded), nil
}

// ExtendMergeAttribute adds the closed issues root's merge driver line to the .gitattributes file
// in the working tree at worktreeRoot when the file already hands the open issues root to the
// driver, and reports whether it wrote the file (AppendClosedMergeAttribute). A missing file is
// never created. The file is read and replaced as InstallMergeAttribute reads and replaces it, and
// fails as it does.
func ExtendMergeAttribute(worktreeRoot string) (isAdded bool, err error) {
	path := filepath.Join(worktreeRoot, GitattributesPath)
	content, isMissing, err := readWorktreeFile(path, GitattributesPath)
	if err != nil || isMissing {
		return false, err
	}
	extended, isAdded := AppendClosedMergeAttribute(content)
	if !isAdded {
		return false, nil
	}
	if err := writeWorktreeFile(path, GitattributesPath, extended, false); err != nil {
		return false, err
	}
	return true, nil
}

// AppendMergeAttribute returns the .gitattributes content with the merge driver line of each issue
// root it lacks appended, the open root's first, ended as the file's lines are: CRLF when the
// content holds a CRLF, LF otherwise. A last line without a line ending gets one first. Content
// that already holds both lines, however their fields are spaced, comes back unchanged with
// isAdded false. content itself is never modified.
func AppendMergeAttribute(content []byte) (appended []byte, isAdded bool) {
	appended = content
	for _, line := range []string{mergeDriverAttribute, ClosedMergeDriverAttribute} {
		var isLineAdded bool
		appended, isLineAdded = appendAttribute(appended, line)
		isAdded = isAdded || isLineAdded
	}
	return appended, isAdded
}

// AppendClosedMergeAttribute returns the .gitattributes content with the closed issues root's
// merge driver line appended when the content holds the open issues root's line and lacks the
// closed one, both however their fields are spaced, ended as AppendMergeAttribute ends it.
// Otherwise the content comes back unchanged with isAdded false. content itself is never modified.
func AppendClosedMergeAttribute(content []byte) (appended []byte, isAdded bool) {
	if !hasAttribute(content, mergeDriverAttribute) {
		return content, false
	}
	return appendAttribute(content, ClosedMergeDriverAttribute)
}

// appendAttribute returns the .gitattributes content with attribute appended as its last line,
// ended as AppendMergeAttribute describes, or content unchanged with isAdded false when it already
// holds the line. content itself is never modified.
func appendAttribute(content []byte, attribute string) (appended []byte, isAdded bool) {
	if hasAttribute(content, attribute) {
		return content, false
	}
	ending := lineEndingLF
	if bytes.Contains(content, []byte(lineEndingCRLF)) {
		ending = lineEndingCRLF
	}
	appended = make([]byte, 0, len(content)+len(ending)+len(attribute)+len(ending))
	appended = append(appended, content...)
	if len(content) > 0 && !bytes.HasSuffix(content, []byte(lineEndingLF)) {
		appended = append(appended, ending...)
	}
	appended = append(appended, attribute...)
	return append(appended, ending...), true
}

// hasAttribute reports whether the .gitattributes content holds the line attribute, however its
// fields are spaced.
func hasAttribute(content []byte, attribute string) bool {
	want := strings.Fields(attribute)
	for line := range strings.Lines(string(content)) {
		if slices.Equal(strings.Fields(line), want) {
			return true
		}
	}
	return false
}
