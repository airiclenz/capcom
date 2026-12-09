// Package elsewhere finds the issue changes that exist on other branches but not in HEAD (ADR
// 0004). It reads git only, never fetches and never merges: each local or remote-tracking branch
// whose tip is recent and that holds commits HEAD lacks contributes one Entry per issue file it
// added, modified or removed since its merge base with HEAD, except a modified file whose branch
// copy is larger than 1 MiB, which is never read and gets a warning instead. An issue file moved
// between the open and closed issue roots (Roots) is one modified file, or none when the move left
// its content as it was. A remote-tracking branch is as fresh as the last fetch. Branches checked
// out in other worktrees are local branches too and are scanned like any other; uncommitted
// changes in other worktrees are not.
package elsewhere

import (
	"errors"
	"fmt"
	"path"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/airiclenz/capcom/internal/gitx"
	"github.com/airiclenz/capcom/internal/issue"
	"github.com/airiclenz/capcom/internal/tree"
)

const (
	// head is the revision every branch is compared against.
	head = "HEAD"
	// issueExtension is the extension of an issue file; other files below the pathspecs are skipped.
	issueExtension = ".md"
	// hiddenPrefix marks file names the issue tree skips, temp files included.
	hiddenPrefix = "."
	day          = 24 * time.Hour
	// maxBranchCopySize is the largest branch copy of an issue file the scan reads, in bytes:
	// 1 MiB, the size the issue tree reads a node file up to.
	maxBranchCopySize int64 = 1 << 20
	// copiesPerBatch is how many branch copies one `git cat-file --batch` reads. Each batch's bytes
	// are dropped before the next is read, so a hostile branch makes the scan hold at most
	// copiesPerBatch × maxBranchCopySize bytes of copies at once.
	copiesPerBatch = 64
)

// errLineBreak reports a branch copy the scan does not read because its path holds a line break,
// which `git cat-file --batch` cannot be asked for.
var errLineBreak = errors.New("path holds a line break; its branch copy is not read")

// The git calls the scan makes per branch and per batch of copies, variables so the package's
// tests can count them, watch them overlap and make them fail.
var (
	changedFiles = gitx.ChangedFiles
	readBlobs    = gitx.ReadBlobs
)

// Change is how a branch changed an issue file relative to its merge base with HEAD.
type Change string

// The changes an Entry reports.
const (
	Added    Change = "added"
	Modified Change = "modified"
	Removed  Change = "removed"
)

// Entry is one issue file changed on a branch that HEAD has not merged.
type Entry struct {
	// ID is the issue id: the file name without .md.
	ID string `json:"id"`
	// Branch is the branch's short name: a local branch without refs/heads/, e.g. "fix-login", a
	// remote-tracking one without refs/remotes/, e.g. "origin/fix-login".
	Branch string `json:"branch"`
	// Change is how the branch changed the file.
	Change Change `json:"change"`
	// Status is the status in the branch copy of a Modified file; empty for Added and Removed, and
	// for a copy that does not parse.
	Status string `json:"status,omitempty"`
	// Path is the file, relative to the worktree root with forward slashes.
	Path string `json:"path"`
}

// String renders the entry as `<id>: <status> on <branch> (unmerged)`, with `added`, `removed`
// or, for a copy without a readable status, `modified` in place of the status.
func (e Entry) String() string {
	state := string(e.Change)
	if e.Change == Modified && e.Status != "" {
		state = e.Status
	}
	return fmt.Sprintf("%s: %s on %s (unmerged)", e.ID, state, e.Branch)
}

// Options configures one Scan.
type Options struct {
	// WorktreeRoot is the top directory of the worktree whose HEAD is the reference.
	WorktreeRoot string
	// Pathspecs limit the scan to these paths, relative to WorktreeRoot with forward slashes: the
	// issue directory, or single issue files.
	Pathspecs []string
	// Days is the window: a branch whose tip is older than this many days is ignored. 0 turns the
	// scan off: Scan returns an empty Report before any git call, whatever the branches' dates.
	Days int
	// Now is the time the window is measured back from.
	Now time.Time
	// Roots are the two issue roots an issue file moves between when it closes or reopens; the
	// zero value scans Pathspecs as given and pairs nothing.
	Roots Roots
}

// Roots names the open and closed issue roots, relative to WorktreeRoot with forward slashes.
// With both set, a scan reads each pathspec below one root at its mirror below the other too,
// whatever the store format of HEAD, since another branch may hold an issue in either root. It
// also counts a file a branch removed below one root and added at the same relative path below the
// other as one move: dropped when the content is unchanged, as capcom upgrade moves a closed issue,
// and otherwise one Modified entry at the added path, as close and reopen move one.
type Roots struct {
	// Open is the root new issues are created in, e.g. ".capcom/issues".
	Open string
	// Closed is the root closed issues live in, e.g. ".capcom/issues-closed".
	Closed string
}

// isSet reports whether both roots are named, which is when the scan mirrors and pairs.
func (r Roots) isSet() bool {
	return r.Open != "" && r.Closed != ""
}

// mirror returns the slash path filePath has below the other root, and false for a path below
// neither root or when the roots are not set.
func (r Roots) mirror(filePath string) (string, bool) {
	if !r.isSet() {
		return "", false
	}
	if rest, isBelow := cutRoot(filePath, r.Open); isBelow {
		return r.Closed + rest, true
	}
	if rest, isBelow := cutRoot(filePath, r.Closed); isBelow {
		return r.Open + rest, true
	}
	return "", false
}

// cutRoot returns the part of filePath after root, "" for root itself and starting with "/"
// otherwise, and false when filePath does not lie at or below root.
func cutRoot(filePath, root string) (string, bool) {
	if filePath == root {
		return "", true
	}
	rest, isBelow := strings.CutPrefix(filePath, root+"/")
	return "/" + rest, isBelow
}

// withMirrors returns pathspecs followed by the mirror of each one that has a mirror and is not
// already listed.
func (r Roots) withMirrors(pathspecs []string) []string {
	extended := slices.Clone(pathspecs)
	for _, pathspec := range pathspecs {
		if mirrored, hasMirror := r.mirror(pathspec); hasMirror && !slices.Contains(extended, mirrored) {
			extended = append(extended, mirrored)
		}
	}
	return extended
}

// joinMoves returns changes, in their order, with each move between the roots joined: a Removed
// file whose mirror is Added counts once, as a Modified change at the added path, or not at all
// when both hold the same content.
func (r Roots) joinMoves(changes []gitx.FileChange) []gitx.FileChange {
	isAdded := map[string]bool{}
	for _, change := range changes {
		if change.Kind == gitx.Added {
			isAdded[change.Path] = true
		}
	}

	// formerBlobs maps the added path of each move to the content the removed path held.
	formerBlobs := map[string]string{}
	isMovedAway := map[string]bool{}
	for _, change := range changes {
		mirrored, hasMirror := r.mirror(change.Path)
		if change.Kind == gitx.Removed && hasMirror && isAdded[mirrored] {
			formerBlobs[mirrored] = change.Blob
			isMovedAway[change.Path] = true
		}
	}

	joined := make([]gitx.FileChange, 0, len(changes))
	for _, change := range changes {
		if isMovedAway[change.Path] {
			continue
		}
		if formerBlob, isMovedHere := formerBlobs[change.Path]; isMovedHere {
			if formerBlob == change.Blob {
				continue
			}
			change.Kind = gitx.Modified
		}
		joined = append(joined, change)
	}
	return joined
}

// Report is the outcome of a Scan.
type Report struct {
	// Entries are ordered by branch, local branches before remote-tracking ones and each group by
	// name, then by path.
	Entries []Entry
	// Warnings describe every part of the scan that failed; the rest of the scan still ran.
	Warnings []string
}

// Scan reports the issue files changed on other local and remote-tracking branches. It never
// fails: a git error, an unborn HEAD or a branch copy that does not parse becomes a warning, and
// an unparsable copy is still reported as Modified. A branch copy larger than 1 MiB is not read:
// it becomes a warning and is not reported. The branch checked out in WorktreeRoot and its
// remote-tracking upstream are never reported, and a local branch and a remote-tracking branch of
// the same name that hold the same work are reported once (see withoutDuplicates). With
// options.Days 0 it runs no git command and returns an empty Report.
func Scan(options Options) Report {
	var report Report
	if options.Days == 0 {
		return report
	}
	branches, err := gitx.Branches(options.WorktreeRoot)
	if err != nil {
		report.warn("list branches: %v", err)
		return report
	}

	candidates := otherRecentBranches(branches, options)
	if len(candidates) == 0 {
		return report
	}

	hasHead, err := gitx.HasCommit(options.WorktreeRoot, head)
	switch {
	case err != nil:
		report.warn("resolve HEAD: %v", err)
		return report
	case !hasHead:
		report.warn("HEAD has no commit yet; other branches not compared")
		return report
	}

	unmerged, err := unmergedBranches(options.WorktreeRoot, candidates)
	if err != nil {
		report.warn("list unmerged branches: %v", err)
		return report
	}
	options.Pathspecs = options.Roots.withMirrors(options.Pathspecs)
	report.scanBranches(options, report.withoutDuplicates(options.WorktreeRoot, unmerged))
	return report
}

// unmergedBranches returns those of branches that hold commits HEAD lacks, in their order, from
// one `git for-each-ref --no-merged` over every branch.
func unmergedBranches(worktreeRoot string, branches []gitx.Branch) ([]gitx.Branch, error) {
	refs, err := gitx.UnmergedRefs(worktreeRoot, head)
	if err != nil {
		return nil, err
	}

	isUnmerged := make(map[string]bool, len(refs))
	for _, ref := range refs {
		isUnmerged[ref] = true
	}
	var unmerged []gitx.Branch
	for _, branch := range branches {
		if isUnmerged[branch.Ref] {
			unmerged = append(unmerged, branch)
		}
	}
	return unmerged, nil
}

// otherRecentBranches returns the branches a scan compares with HEAD: every branch whose tip is
// inside the window, except the one checked out in WorktreeRoot and its upstream when that is a
// remote-tracking branch. A local upstream (`git switch -c feat --track main`) stays a candidate,
// since it is a branch of its own whose work HEAD may lack.
func otherRecentBranches(branches []gitx.Branch, options Options) []gitx.Branch {
	var currentUpstream string
	for _, branch := range branches {
		if branch.IsCurrent {
			currentUpstream = branch.Upstream
		}
	}

	cutoff := options.Now.Add(-time.Duration(options.Days) * day)
	var candidates []gitx.Branch
	for _, branch := range branches {
		isCurrentUpstream := branch.IsRemote && branch.Ref == currentUpstream
		if !branch.IsCurrent && !isCurrentUpstream && branch.Tip.After(cutoff) {
			candidates = append(candidates, branch)
		}
	}
	return candidates
}

// withoutDuplicates drops, from each pair of a local branch and a remote-tracking branch with the
// same name below the remote (x and origin/x), the one whose work the other already holds: the
// remote-tracking branch when its tip is the local tip or an ancestor of it, otherwise the local
// branch when its tip is an ancestor of the remote-tracking tip. A diverged pair keeps both, and
// so does a pair git fails to compare, with a warning.
func (r *Report) withoutDuplicates(worktreeRoot string, branches []gitx.Branch) []gitx.Branch {
	localByName := map[string]gitx.Branch{}
	for _, branch := range branches {
		if !branch.IsRemote {
			localByName[branch.Name] = branch
		}
	}

	redundantRefs := map[string]bool{}
	for _, remote := range branches {
		if !remote.IsRemote {
			continue
		}
		_, name, _ := strings.Cut(remote.Name, "/")
		local, hasLocal := localByName[name]
		if !hasLocal {
			continue
		}
		if ref := r.redundantRef(worktreeRoot, local, remote); ref != "" {
			redundantRefs[ref] = true
		}
	}

	kept := make([]gitx.Branch, 0, len(branches))
	for _, branch := range branches {
		if !redundantRefs[branch.Ref] {
			kept = append(kept, branch)
		}
	}
	return kept
}

// redundantRef returns the full ref of the one of local and remote whose work the other holds, the
// remote-tracking one when they point at the same commit, or "" when they diverged or git fails
// to compare them.
func (r *Report) redundantRef(worktreeRoot string, local, remote gitx.Branch) string {
	if remote.Commit == local.Commit {
		return remote.Ref
	}
	isRemoteBehind, err := gitx.IsAncestor(worktreeRoot, remote.Ref, local.Ref)
	if err != nil {
		r.warn("branch %s: %v", remote.Name, err)
		return ""
	}
	if isRemoteBehind {
		return remote.Ref
	}
	isLocalBehind, err := gitx.IsAncestor(worktreeRoot, local.Ref, remote.Ref)
	if err != nil {
		r.warn("branch %s: %v", local.Name, err)
		return ""
	}
	if isLocalBehind {
		return local.Ref
	}
	return ""
}

// scanBranches adds the entries and warnings of branches, each of which HEAD has not merged, in
// their order. It runs in two passes: first the changed files of every branch, then the status of
// every Modified file's branch copy, read through one `git cat-file --batch` per copiesPerBatch
// copies.
func (r *Report) scanBranches(options Options, branches []gitx.Branch) {
	scans := listAllChanges(options, branches)
	var copies []branchCopy
	for _, scan := range scans {
		copies = append(copies, scan.modifiedCopies()...)
	}
	for start := 0; start < len(copies); start += copiesPerBatch {
		readStatuses(options.WorktreeRoot, copies[start:min(start+copiesPerBatch, len(copies))])
	}
	for _, scan := range scans {
		r.Entries = append(r.Entries, scan.keptEntries()...)
		r.Warnings = append(r.Warnings, scan.found.Warnings...)
	}
}

// branchScan is what the scan found on one branch. Its entries and warnings stay apart from the
// Report until both passes are done, so the Report lists them in branch order.
type branchScan struct {
	branch gitx.Branch
	// found holds the branch's entries and its warnings, each in path order. The second pass sets
	// the Status of the Modified entries.
	found Report
	// isDropped marks, by index in found.Entries, the entries the Report leaves out: those whose
	// branch copy is larger than maxBranchCopySize.
	isDropped []bool
}

// listAllChanges runs listChanges over branches, on at most runtime.NumCPU() workers at once since
// each runs its own git process, and returns the scans in branch order.
func listAllChanges(options Options, branches []gitx.Branch) []*branchScan {
	scans := make([]*branchScan, len(branches))
	indexes := make(chan int)
	var workers sync.WaitGroup
	for range min(runtime.NumCPU(), len(branches)) {
		workers.Go(func() {
			// Each worker writes only the slots of the indexes it receives, so no two share one.
			for index := range indexes {
				scans[index] = listChanges(options, branches[index])
			}
		})
	}
	for index := range branches {
		indexes <- index
	}
	close(indexes)
	workers.Wait()
	return scans
}

// listChanges runs the first pass over branch, one HEAD has not merged: the entries of every issue
// file it changed, with no status yet, or a warning when git fails on it.
func listChanges(options Options, branch gitx.Branch) *branchScan {
	scan := &branchScan{branch: branch}
	changes, err := changedFiles(options.WorktreeRoot, head, branch.Ref, options.Pathspecs)
	if err != nil {
		scan.found.warn("branch %s: %v", branch.Name, err)
		return scan
	}
	for _, change := range options.Roots.joinMoves(changes) {
		id, isIssue := issueID(change.Path)
		if !isIssue {
			continue
		}
		// gitx names its change kinds exactly as Change does.
		entry := Entry{ID: id, Branch: branch.Name, Change: Change(change.Kind), Path: change.Path}
		scan.found.Entries = append(scan.found.Entries, entry)
	}
	scan.isDropped = make([]bool, len(scan.found.Entries))
	return scan
}

// modifiedCopies returns the branch copies of the branch's Modified entries, in path order.
func (s *branchScan) modifiedCopies() []branchCopy {
	var copies []branchCopy
	for index, entry := range s.found.Entries {
		if entry.Change == Modified {
			copies = append(copies, branchCopy{scan: s, index: index})
		}
	}
	return copies
}

// keptEntries returns the branch's entries, less the dropped ones.
func (s *branchScan) keptEntries() []Entry {
	kept := make([]Entry, 0, len(s.found.Entries))
	for index, entry := range s.found.Entries {
		if !s.isDropped[index] {
			kept = append(kept, entry)
		}
	}
	return kept
}

// branchCopy is the branch copy of one Modified entry of a branchScan.
type branchCopy struct {
	scan *branchScan
	// index is the entry's index in scan.found.Entries.
	index int
}

// path returns the issue file the copy is of, relative to the worktree root.
func (c branchCopy) path() string {
	return c.scan.found.Entries[c.index].Path
}

// object returns the copy's git object name. It names the copy by the tip commit Branches listed,
// not by the ref, so the copy read is the one in the commit the first pass compared.
func (c branchCopy) object() string {
	return c.scan.branch.Commit + ":" + c.path()
}

// hasLineBreak reports whether the copy's path holds a line break, which ends an object name in
// the input of `git cat-file --batch`.
func (c branchCopy) hasLineBreak() bool {
	return strings.Contains(c.path(), "\n")
}

// readStatuses reads copies through one `git cat-file --batch` and sets the status of each. A
// copy whose path holds a line break is not asked for; when git reads no copy at all, every copy
// gets git's error.
func readStatuses(worktreeRoot string, copies []branchCopy) {
	objects := make([]string, 0, len(copies))
	for _, branchCopy := range copies {
		if !branchCopy.hasLineBreak() {
			objects = append(objects, branchCopy.object())
		}
	}
	blobs, err := readBlobs(worktreeRoot, objects, maxBranchCopySize)
	for _, branchCopy := range copies {
		blob := blobs[branchCopy.object()]
		switch {
		case branchCopy.hasLineBreak():
			blob = gitx.Blob{Err: fmt.Errorf("%s: %w", branchCopy.path(), errLineBreak)}
		case err != nil:
			blob = gitx.Blob{Err: err}
		}
		branchCopy.setStatus(blob)
	}
}

// setStatus sets the status of the copy's entry from blob, the copy as git read it, or records a
// warning when the copy could not be read or parsed. A copy larger than maxBranchCopySize was never
// read: it gets one warning and its entry is dropped; every other entry is kept, with no status
// when its copy could not be read or parsed.
func (c branchCopy) setStatus(blob gitx.Blob) {
	scan, entry := c.scan, &c.scan.found.Entries[c.index]
	if errors.Is(blob.Err, gitx.ErrBlobTooLarge) {
		scan.found.warn("branch %s: %s: %v", scan.branch.Name, entry.Path, tree.ErrTooLarge)
		scan.isDropped[c.index] = true
		return
	}
	if blob.Err != nil {
		scan.found.warn("branch %s: %v", scan.branch.Name, blob.Err)
		return
	}
	parsed, err := issue.Parse(scan.branch.Name+":"+entry.Path, blob.Data)
	if err != nil {
		scan.found.warn("branch %s: %v", scan.branch.Name, err)
		return
	}
	entry.Status = parsed.Status
}

// warn records one warning, prefixed so a reader knows it comes from the Elsewhere scan.
func (r *Report) warn(format string, args ...any) {
	r.Warnings = append(r.Warnings, "elsewhere: "+fmt.Sprintf(format, args...))
}

// issueID returns the id of the issue file at the slash path filePath, and false for a file the
// issue tree does not read (another extension, or a hidden or temp file).
func issueID(filePath string) (string, bool) {
	name := path.Base(filePath)
	if strings.HasPrefix(name, hiddenPrefix) {
		return "", false
	}
	return strings.CutSuffix(name, issueExtension)
}
