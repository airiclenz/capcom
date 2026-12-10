package index

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/airiclenz/capcom/internal/diagnose"
	"github.com/airiclenz/capcom/internal/store"
	"github.com/airiclenz/capcom/internal/tree"
)

// claim is one name a node file claims: its id or one of its Aliases, with how far the file was
// read for its aliases.
type claim struct {
	name  string
	path  string
	kind  string
	parse tree.ParseState
}

// The verdicts of a walk file, kept in file_verdicts.verdict: a node of the tree, or left out for a
// repeated id it has or lies below.
const (
	verdictKept            = "kept"
	verdictRepeatedID      = "repeated-id"
	verdictBelowRepeatedID = "below-repeated-id"
)

// The refusals of a name, kept in name_verdicts.refusal: two files claim it, or only an unusable
// file does.
const (
	refusalDuplicate = "duplicate"
	refusalUnusable  = "unusable"
)

// parseStateNames are the claims.parse of each tree.ParseState a file that claims names has.
var parseStateNames = map[tree.ParseState]string{
	tree.ParsedFile:   "parsed",
	tree.UnparsedFile: "unparsed",
	tree.UnreadFile:   "unread",
}

// parseStateNamed returns the tree.ParseState stored as name in claims.parse, or zero for a name
// parseStateNames has not.
func parseStateNamed(name string) tree.ParseState {
	for state, stateName := range parseStateNames {
		if stateName == name {
			return state
		}
	}
	return 0
}

// leftOutVerdicts are the file_verdicts.verdict of each reason tree.DecideMembership leaves a walk
// file out for.
var leftOutVerdicts = map[tree.LeftOutReason]string{
	tree.RepeatedIDFile:  verdictRepeatedID,
	tree.BelowRepeatedID: verdictBelowRepeatedID,
}

// refusalNames are the name_verdicts.refusal of each reason tree.DecideMembership refuses a name
// for.
var refusalNames = map[tree.RefusalReason]string{
	tree.DuplicateRefusal: refusalDuplicate,
	tree.UnusableRefusal:  refusalUnusable,
}

// kindFacts are the facts of the files of one kind that tree.DecideMembership decides from, and
// which of them are clean: parsed, valid files with their own node rows.
type kindFacts struct {
	facts   []tree.FileFact
	isClean map[string]bool
	// roots are the roots the kind's tree is stored across, as rootsOf gives them: nil for a tree
	// of one root.
	roots []string
}

// persistMembership brings the stored membership verdicts to tree.DecideMembership's verdicts on
// the files of each kind, as the rows of this refresh record them, and warns about every repeated
// id and every alias two clean files claim (ADR 0002: names are unique across the tree). parsed
// lists the files this refresh read and parsed again, whose node rows it inserted anew. It runs
// after replaceWalkClaims, once the files and claims rows are current, so a node comes back once
// its rival is gone and a clean file is never read again for it. An issue and a Note never clash.
// A refresh that finds nothing to write decides no membership when the stored verdicts refuse
// nothing (hasRefusingVerdicts), since they then give no warning; otherwise it runs
// isMembershipStored instead, which gives the same warnings and writes nothing. removed lists the
// files this refresh dropped, and isRebuilt tells that it rebuilt every table: when it did not,
// persistChangedMembership first tries to decide only the names of the files it changed.
func (r *refresher) persistMembership(parsed, removed []string, isRebuilt bool) error {
	if !isRebuilt {
		isPersisted, err := r.persistChangedMembership(parsed, removed)
		if err != nil || isPersisted {
			return err
		}
	}
	for _, nodes := range []nodeTable{issueNodes, noteNodes} {
		if err := r.persistMembershipOf(nodes, parsed); err != nil {
			return err
		}
	}
	return nil
}

// maxChangedMembership is the most files a refresh may have parsed again or dropped for
// persistChangedMembership to decide their names alone: beyond it, one decision over every file
// is the quicker.
const maxChangedMembership = 256

// persistChangedMembership stores the membership verdicts tree.DecideMembership would give, reading
// only the names of parsed, the files this refresh parsed again, and the verdicts of those files
// and of removed, the files it dropped, when it can tell them without deciding every file:
// isPersisted reports that it did. It can when the stored verdicts refuse no name and leave no
// file out, so every name the files before this refresh claimed was claimed once; no claims row is
// left, so every file is a parsed, valid walk file; and every name a file of parsed claims, its id
// or an alias, no other file and no other claim of its own claims. Every file is then kept, no
// name is refused and nothing is warned about, as deciding every file would find: the verdicts of
// removed are dropped, a kept verdict is stored for each file of parsed that had none, and the
// excluded flag of their rows is cleared. Otherwise it writes nothing and persistMembership
// decides every file.
func (r *refresher) persistChangedMembership(parsed, removed []string) (isPersisted bool, err error) {
	if len(parsed)+len(removed) > maxChangedMembership {
		return false, nil
	}
	isRefusing, err := hasStoredRefusals(r.ctx, r.tx, true)
	if err != nil || isRefusing {
		return false, err
	}
	changedOf := map[string][]string{}
	for _, nodes := range []nodeTable{issueNodes, noteNodes} {
		paths, err := r.nodePathsAmong(nodes, parsed)
		if err != nil {
			return false, err
		}
		isUnique, err := r.areNamesUnique(nodes, paths)
		if err != nil || !isUnique {
			return false, err
		}
		changedOf[nodes.kind] = paths
	}
	changed, err := r.keepChangedFiles(changedOf, removed)
	if err != nil {
		return false, err
	}
	r.verdictChanged = append(r.verdictChanged, changed...)
	for _, nodes := range []nodeTable{issueNodes, noteNodes} {
		if err := r.updateExcluded(nodes, nil, slices.Concat(changedOf[nodes.kind], changed)); err != nil {
			return false, err
		}
	}
	return true, nil
}

// nodePathsAmong returns the paths among paths that have a row in the table of nodes, in path
// order.
func (r *refresher) nodePathsAmong(nodes nodeTable, paths []string) ([]string, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	encoded, err := json.Marshal(paths)
	if err != nil {
		return nil, fmt.Errorf("read changed %s: %w", nodes.table, err)
	}
	rows, err := r.tx.QueryContext(r.ctx, `SELECT path FROM `+nodes.table+`
		WHERE path IN (SELECT value FROM json_each(?)) ORDER BY path`, string(encoded))
	if err != nil {
		return nil, fmt.Errorf("read changed %s: %w", nodes.table, err)
	}
	var found []string
	for rows.Next() {
		var filePath string
		if err := rows.Scan(&filePath); err != nil {
			rows.Close()
			return nil, fmt.Errorf("read changed %s: %w", nodes.table, err)
		}
		found = append(found, filePath)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, fmt.Errorf("read changed %s: %w", nodes.table, err)
	}
	return found, nil
}

// areNamesUnique reports whether every name the files at paths, all of the kind of nodes, claim,
// each its id and its aliases, is claimed once among the files of that kind: by no other claim of
// its own file, no other file of paths and no other file of the kind.
func (r *refresher) areNamesUnique(nodes nodeTable, paths []string) (bool, error) {
	if len(paths) == 0 {
		return true, nil
	}
	encodedPaths, err := json.Marshal(paths)
	if err != nil {
		return false, fmt.Errorf("read changed names: %w", err)
	}
	aliasesOf, _, err := namesByPath(r.ctx, r.tx, `SELECT path, alias FROM aliases
		WHERE kind = ? AND path IN (SELECT value FROM json_each(?)) ORDER BY rowid`, nodes.kind, string(encodedPaths))
	if err != nil {
		return false, fmt.Errorf("read changed names: %w", err)
	}
	isClaimed := map[string]bool{}
	var names []string
	for _, filePath := range paths {
		for _, name := range append([]string{tree.IDOf(filePath)}, aliasesOf[filePath]...) {
			if isClaimed[name] {
				return false, nil
			}
			isClaimed[name] = true
			names = append(names, name)
		}
	}
	encodedNames, err := json.Marshal(names)
	if err != nil {
		return false, fmt.Errorf("read changed names: %w", err)
	}
	var isTaken bool
	err = r.tx.QueryRowContext(r.ctx, `SELECT EXISTS (SELECT 1 FROM `+nodes.table+`
			WHERE id IN (SELECT value FROM json_each(?1)) AND path NOT IN (SELECT value FROM json_each(?2)))
		OR EXISTS (SELECT 1 FROM aliases WHERE kind = ?3
			AND alias IN (SELECT value FROM json_each(?1)) AND path NOT IN (SELECT value FROM json_each(?2)))`,
		string(encodedNames), string(encodedPaths), nodes.kind).Scan(&isTaken)
	if err != nil {
		return false, fmt.Errorf("read changed names: %w", err)
	}
	return !isTaken, nil
}

// keepChangedFiles brings the file_verdicts rows of the changed files to every file kept: it drops
// the rows of removed and stores a kept verdict, with the id its path gives, for each file of
// changedOf, the files parsed again by kind, that has none. changed lists the path of every row it
// dropped or stored.
func (r *refresher) keepChangedFiles(changedOf map[string][]string, removed []string) (changed []string, err error) {
	paths := slices.Concat(changedOf[kindIssue], changedOf[kindNote], removed)
	encoded, err := json.Marshal(paths)
	if err != nil {
		return nil, fmt.Errorf("read file verdicts: %w", err)
	}
	stored, _, err := namesByPath(r.ctx, r.tx, `SELECT path, verdict FROM file_verdicts
		WHERE path IN (SELECT value FROM json_each(?))`, string(encoded))
	if err != nil {
		return nil, fmt.Errorf("read file verdicts: %w", err)
	}
	for _, filePath := range removed {
		if _, isStored := stored[filePath]; isStored {
			changed = append(changed, filePath)
		}
	}
	if err := r.deleteRows(`DELETE FROM file_verdicts WHERE path = ?`, "file verdicts", changed); err != nil {
		return nil, err
	}
	for _, kind := range []string{kindIssue, kindNote} {
		var fresh []fileVerdict
		for _, filePath := range changedOf[kind] {
			if _, isStored := stored[filePath]; isStored {
				continue
			}
			fresh = append(fresh, fileVerdict{path: filePath, id: tree.IDOf(filePath), verdict: verdictKept})
			changed = append(changed, filePath)
		}
		if err := r.insertFileVerdicts(kind, fresh); err != nil {
			return nil, err
		}
	}
	return changed, nil
}

// persistMembershipOf runs persistMembership over the files of one kind: decideMembership's
// verdicts and warnings, then storeMembership.
func (r *refresher) persistMembershipOf(nodes nodeTable, parsed []string) error {
	read, membership, err := r.decideMembership(nodes.kind)
	if err != nil {
		return err
	}
	return r.storeMembership(nodes, read.facts, membership, parsed)
}

// isMembershipStored reports whether the membership verdicts decideMembership gives on the files of
// each kind, as the rows record them, are the stored ones, writing nothing. It gives r the
// membership warnings of every kind it decides, as persistMembership does; it stops at the first
// kind whose verdicts differ. A refresh that finds nothing to write runs it only when
// hasRefusingVerdicts reports true.
func (r *refresher) isMembershipStored() (bool, error) {
	for _, nodes := range []nodeTable{issueNodes, noteNodes} {
		read, membership, err := r.decideMembership(nodes.kind)
		if err != nil {
			return false, err
		}
		isStored, err := r.areVerdictsStored(nodes.kind, read.facts, membership)
		if err != nil || !isStored {
			return false, err
		}
	}
	return true, nil
}

// hasRefusingVerdicts reports whether the stored membership verdicts refuse a name or leave a file
// out: a name_verdicts row, or a file_verdicts verdict other than kept. Every conflict
// tree.DecideMembership finds refuses a name, and a directory is warned about only beside a
// repeated id, so verdicts with neither give no membership warning.
func (r *refresher) hasRefusingVerdicts() (bool, error) {
	return hasStoredRefusals(r.ctx, r.tx, false)
}

// hasStoredRefusals reports whether the membership verdicts q reads refuse a name or leave a file
// out: a name_verdicts row, or a file_verdicts verdict other than kept; and, when isClaimCounted, a
// claims row, the claim of a file a walk left out.
func hasStoredRefusals(ctx context.Context, q querier, isClaimCounted bool) (bool, error) {
	query := `SELECT EXISTS (SELECT 1 FROM name_verdicts)
		OR EXISTS (SELECT 1 FROM file_verdicts WHERE verdict <> ?)`
	if isClaimCounted {
		query += ` OR EXISTS (SELECT 1 FROM claims)`
	}
	var isRefusing bool
	if err := q.QueryRowContext(ctx, query, verdictKept).Scan(&isRefusing); err != nil {
		return false, fmt.Errorf("read membership verdicts: %w", err)
	}
	return isRefusing, nil
}

// decideMembership decides the membership of the files of kind from the rows of this refresh with
// one tree.DecideMembership, and warns: below a repeated id (warnBelowRepeatedIDs), about every
// repeated id, and about every alias two clean files claim. It reads the rows and writes none, so
// a refresh that writes and one that only checks give the same warnings.
func (r *refresher) decideMembership(kind string) (kindFacts, tree.Membership, error) {
	read, err := r.membershipFacts(kind)
	if err != nil {
		return kindFacts{}, tree.Membership{}, fmt.Errorf("read indexed names: %w", err)
	}
	membership := tree.DecideMembership(read.facts)
	if err := r.warnBelowRepeatedIDs(read, membership); err != nil {
		return kindFacts{}, tree.Membership{}, err
	}
	r.warnings = append(r.warnings, diagnose.NameClashes(membership.IDConflicts)...)
	for _, conflict := range membership.AliasConflicts {
		// A file with problems is warned about by its own problems, and a file left out below a
		// repeated id by the directory it lies in: the warnings stay a function of the clean files.
		if !read.isClean[conflict.Key] {
			continue
		}
		other, isOtherAlias := conflict.Other, conflict.IsOtherAlias
		if !read.isClean[other] {
			claimant, isFound := read.firstCleanClaimant(membership.Names[conflict.Name].Claims, conflict.Key)
			if !isFound {
				continue
			}
			other, isOtherAlias = read.facts[claimant.Fact].Key, claimant.IsAlias
		}
		problem := tree.DuplicateAliasError(conflict.Key, other, conflict.Name, isOtherAlias)
		r.warn(diagnose.Duplicate, problem.Path, 0, problem.Message())
	}
	return read, membership, nil
}

// storeMembership stores membership, the verdicts on facts, the files of the kind of nodes,
// writing only the verdict rows that differ from the stored ones, and keeps each node row's
// excluded flag marking whether a repeated id leaves it out. A flag is set only where it can be
// wrong: on the rows of parsed, the files this refresh parsed again, whose rows were inserted
// anew, and on the rows whose verdict changed; every other row keeps the verdict its flag was set
// from.
func (r *refresher) storeMembership(
	nodes nodeTable,
	facts []tree.FileFact,
	membership tree.Membership,
	parsed []string,
) error {
	verdicts := fileVerdictsOf(facts, membership)
	changed, err := r.updateFileVerdicts(nodes.kind, verdicts)
	if err != nil {
		return err
	}
	r.verdictChanged = append(r.verdictChanged, changed...)
	if err := r.updateNameVerdicts(nodes.kind, nameVerdictsOf(membership)); err != nil {
		return err
	}
	return r.updateExcluded(nodes, verdicts, append(slices.Clip(parsed), changed...))
}

// updateFileVerdicts makes verdicts, the verdicts of the walk files of kind, the file_verdicts rows
// of kind: it drops each stored row that is not among them and inserts each of them that is not
// stored. changed lists the path of every row it dropped or inserted.
func (r *refresher) updateFileVerdicts(kind string, verdicts []fileVerdict) (changed []string, err error) {
	stored, err := r.storedFileVerdicts(kind)
	if err != nil {
		return nil, err
	}
	storedByPath := make(map[string]fileVerdict, len(stored))
	for _, verdict := range stored {
		storedByPath[verdict.path] = verdict
	}
	var stale []string
	var fresh []fileVerdict
	for _, verdict := range verdicts {
		previous, isStored := storedByPath[verdict.path]
		delete(storedByPath, verdict.path)
		if isStored && previous == verdict {
			continue
		}
		if isStored {
			stale = append(stale, verdict.path)
		}
		fresh = append(fresh, verdict)
		changed = append(changed, verdict.path)
	}
	for _, verdict := range stored {
		if _, isGone := storedByPath[verdict.path]; isGone {
			stale = append(stale, verdict.path)
			changed = append(changed, verdict.path)
		}
	}
	if err := r.deleteRows(`DELETE FROM file_verdicts WHERE path = ?`, "file verdicts", stale); err != nil {
		return nil, err
	}
	return changed, r.insertFileVerdicts(kind, fresh)
}

// updateNameVerdicts makes verdicts, the verdicts of the refused names of kind, the name_verdicts
// rows of kind: it drops each stored row that is not among them and inserts each of them that is
// not stored.
func (r *refresher) updateNameVerdicts(kind string, verdicts []nameVerdict) error {
	stored, err := r.storedNameVerdicts(kind)
	if err != nil {
		return err
	}
	storedByName := make(map[string]nameVerdict, len(stored))
	for _, verdict := range stored {
		storedByName[verdict.name] = verdict
	}
	var stale []string
	var fresh []nameVerdict
	for _, verdict := range verdicts {
		previous, isStored := storedByName[verdict.name]
		delete(storedByName, verdict.name)
		if isStored && previous == verdict {
			continue
		}
		if isStored {
			stale = append(stale, verdict.name)
		}
		fresh = append(fresh, verdict)
	}
	for _, verdict := range stored {
		if _, isGone := storedByName[verdict.name]; isGone {
			stale = append(stale, verdict.name)
		}
	}
	err = r.deleteRows(`DELETE FROM name_verdicts WHERE name = ? AND kind = ?`, "name verdicts", stale, kind)
	if err != nil {
		return err
	}
	return r.insertNameVerdicts(kind, fresh)
}

// deleteRows runs query, a DELETE, once for each of keys, with the key as its first parameter and
// args as the rest; what names the rows it drops in its error.
func (r *refresher) deleteRows(query, what string, keys []string, args ...any) error {
	if len(keys) == 0 {
		return nil
	}
	remove, err := r.tx.PrepareContext(r.ctx, query)
	if err != nil {
		return fmt.Errorf("drop %s: %w", what, err)
	}
	defer remove.Close()
	for _, key := range keys {
		if _, err := remove.ExecContext(r.ctx, append([]any{key}, args...)...); err != nil {
			return fmt.Errorf("drop the %s of %s: %w", what, key, err)
		}
	}
	return nil
}

// updateExcluded sets the excluded flag of the node rows of nodes at paths: set where verdicts, the
// verdicts of the walk files of their kind, leave the file out, and cleared otherwise. A flag that
// already holds is not written, and a path with no row of nodes is passed over.
func (r *refresher) updateExcluded(nodes nodeTable, verdicts []fileVerdict, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	isLeftOut := map[string]bool{}
	for _, verdict := range verdicts {
		if verdict.verdict != verdictKept {
			isLeftOut[verdict.path] = true
		}
	}
	var excluded, included []string
	for _, path := range paths {
		if isLeftOut[path] {
			excluded = append(excluded, path)
		} else {
			included = append(included, path)
		}
	}
	flags := []struct {
		isExcluded bool
		paths      []string
	}{{false, included}, {true, excluded}}
	for _, flag := range flags {
		if len(flag.paths) == 0 {
			continue
		}
		encoded, err := json.Marshal(flag.paths)
		if err != nil {
			return fmt.Errorf("exclude left-out %s: %w", nodes.table, err)
		}
		_, err = r.tx.ExecContext(r.ctx, `UPDATE `+nodes.table+` SET excluded = ?
			WHERE excluded <> ? AND path IN (SELECT value FROM json_each(?))`,
			flag.isExcluded, flag.isExcluded, string(encoded))
		if err != nil {
			return fmt.Errorf("exclude left-out %s: %w", nodes.table, err)
		}
	}
	return nil
}

// warnBelowRepeatedIDs leaves the files membership, the verdict on read's facts, leaves out below a
// repeated id out of the warnings: each stops being one of read's clean files, so no alias conflict
// of its is warned about, and the findings of its own file leave r.warnings, the directory it lies
// in standing for them. A file of a repeated id itself stays clean and keeps its findings. It then
// warns about each directory beside a file of a repeated id that is a directory on disk, as
// tree.RepeatedIDDirProblems finds them, naming it relative to the working tree root. A directory
// whose Lstat fails other than by being gone fails the refresh, naming it relative too.
func (r *refresher) warnBelowRepeatedIDs(read kindFacts, membership tree.Membership) error {
	isBelow := map[string]bool{}
	for _, file := range membership.LeftOut {
		if file.Reason != tree.BelowRepeatedID {
			continue
		}
		key := read.facts[file.Fact].Key
		isBelow[key] = true
		delete(read.isClean, key)
	}
	if len(isBelow) > 0 {
		r.warnings = slices.DeleteFunc(r.warnings, func(finding diagnose.Finding) bool {
			return isBelow[finding.Path]
		})
	}

	// The facts' keys are slash paths relative to the working tree root; the dirs, each mirrored
	// into every root of its tree, are Lstat'ed on disk.
	mirrored := mirroredDirs(membership.RepeatedIDDirs, read.roots)
	dirs := make([]tree.RepeatedIDDir, len(mirrored))
	for i, dir := range mirrored {
		dirs[i] = tree.RepeatedIDDir{Path: filepath.Join(r.worktreeRoot, filepath.FromSlash(dir.Path)), ID: dir.ID}
	}
	problems, err := tree.RepeatedIDDirProblems(dirs)
	if err != nil {
		return relativePathError(r.worktreeRoot, err)
	}
	for _, problem := range problems {
		kind, _ := diagnose.TreeKind(problem)
		problemPath, _ := store.RelativePath(r.worktreeRoot, problem.Path)
		r.warn(kind, problemPath, 0, problem.Message())
	}
	return nil
}

// mirroredDirs returns dirs, the directories beside the files of a repeated id as slash paths, each
// followed by its mirrored path below every other of roots, the roots of its tree as slash paths,
// each path once. A dir with no Root, as in a tree of one root, is returned alone.
func mirroredDirs(dirs []tree.RepeatedIDDir, roots []string) []tree.RepeatedIDDir {
	seen := map[string]bool{}
	mirrored := make([]tree.RepeatedIDDir, 0, len(dirs))
	add := func(dir tree.RepeatedIDDir) {
		if !seen[dir.Path] {
			seen[dir.Path] = true
			mirrored = append(mirrored, dir)
		}
	}
	for _, dir := range dirs {
		add(dir)
		rest, isBelow := strings.CutPrefix(dir.Path, dir.Root+"/")
		if dir.Root == "" || !isBelow {
			continue
		}
		for _, root := range roots {
			add(tree.RepeatedIDDir{Path: root + "/" + rest, ID: dir.ID, Root: root})
		}
	}
	return mirrored
}

// rootsOf returns the roots the tree of kind is stored across, relative to the working tree root
// with forward slashes, when there are several, and nil for a tree of one root, whose facts carry
// no Root.
func (r *refresher) rootsOf(kind string) []string {
	if kind != kindIssue || len(r.issueRoots) < 2 {
		return nil
	}
	return r.issueRoots
}

// rootOf returns the one of roots that path, a slash path relative to the working tree root, lies
// below, or "" when it lies below none of them.
func rootOf(path string, roots []string) string {
	for _, root := range roots {
		if strings.HasPrefix(path, root+"/") {
			return root
		}
	}
	return ""
}

// firstCleanClaimant returns the first of claims, a name's claims in DecideMembership's order,
// whose file is clean and comes before the file key, and whether there is one.
func (k kindFacts) firstCleanClaimant(claims []tree.NameClaim, key string) (tree.NameClaim, bool) {
	for _, claim := range claims {
		claimKey := k.facts[claim.Fact].Key
		if claimKey == key {
			break
		}
		if k.isClean[claimKey] {
			return claim, true
		}
	}
	return tree.NameClaim{}, false
}

// membershipFacts builds the facts of every file of kind from the rows of this refresh, reading no
// file. Every files row is a walk file, the ones below a repeated id included: a clean one with the
// aliases its aliases rows record, a file with problems with the aliases and the parse state its
// claims rows record, which is unusable. Every other claims row is a claim-only file's, with its
// parse state: a file the walk refused to read or a node file under an orphan directory, which
// refuses names and never leaves a file out.
func (r *refresher) membershipFacts(kind string) (kindFacts, error) {
	read := kindFacts{isClean: map[string]bool{}, roots: r.rootsOf(kind)}
	aliasesOf, _, err := namesByPath(r.ctx, r.tx,
		`SELECT path, alias FROM aliases WHERE kind = ? ORDER BY rowid`, kind)
	if err != nil {
		return kindFacts{}, err
	}
	claimsOf, claimPaths, err := namesByPath(r.ctx, r.tx,
		`SELECT path, name FROM claims WHERE kind = ? ORDER BY rowid`, kind)
	if err != nil {
		return kindFacts{}, err
	}
	// Every claims row of a file records the same parse state.
	parseNamesOf, _, err := namesByPath(r.ctx, r.tx,
		`SELECT DISTINCT path, parse FROM claims WHERE kind = ?`, kind)
	if err != nil {
		return kindFacts{}, err
	}
	parseOf := make(map[string]tree.ParseState, len(parseNamesOf))
	for filePath, names := range parseNamesOf {
		parseOf[filePath] = parseStateNamed(names[0])
	}
	files, err := r.indexedFiles(kind)
	if err != nil {
		return kindFacts{}, err
	}

	isTaken := map[string]bool{}
	for _, file := range files {
		isTaken[file.path] = true
		id := tree.IDOf(file.path)
		if !file.hasProblems {
			read.isClean[file.path] = true
			fact := walkFact(file.path, id, aliasesOf[file.path], tree.ParsedFile)
			fact.Root = rootOf(file.path, read.roots)
			read.facts = append(read.facts, fact)
			continue
		}
		fact := walkFact(file.path, id, claimedAliases(file.path, claimsOf[file.path]), parseOf[file.path])
		fact.Root = rootOf(file.path, read.roots)
		fact.IsUsable = false
		read.facts = append(read.facts, fact)
	}
	for _, claimPath := range claimPaths {
		if isTaken[claimPath] {
			continue
		}
		aliases := claimedAliases(claimPath, claimsOf[claimPath])
		fact := walkFact(claimPath, tree.IDOf(claimPath), aliases, parseOf[claimPath])
		fact.Root = rootOf(claimPath, read.roots)
		fact.Origin = tree.ClaimOnlyOrigin
		fact.IsUsable = false
		read.facts = append(read.facts, fact)
	}
	return read, nil
}

// walkFact returns the fact of the usable walk file at key, a slash path relative to the working
// tree root, with its id, aliases and parse state.
func walkFact(key, id string, aliases []string, parse tree.ParseState) tree.FileFact {
	return tree.FileFact{
		Key:      key,
		ID:       id,
		Dir:      path.Dir(key),
		Aliases:  aliases,
		Parse:    parse,
		IsUsable: true,
		Origin:   tree.WalkOrigin,
	}
}

// claimedAliases returns the aliases among names, the claims of the file at filePath, that
// tree.CheckAliases passes: its id and any name it repeats are none.
func claimedAliases(filePath string, names []string) []string {
	aliases, _ := tree.CheckAliases(filePath, "node", tree.IDOf(filePath), names)
	return aliases
}

// indexedFile is a files row of one kind: the file's path, and whether it has problems.
type indexedFile struct {
	path        string
	hasProblems bool
}

// indexedFiles reads every files row of kind, in path order.
func (r *refresher) indexedFiles(kind string) ([]indexedFile, error) {
	rows, err := r.tx.QueryContext(r.ctx,
		`SELECT path, problems IS NOT NULL FROM files WHERE kind = ? ORDER BY path`, kind)
	if err != nil {
		return nil, err
	}
	var files []indexedFile
	for rows.Next() {
		var file indexedFile
		if err := rows.Scan(&file.path, &file.hasProblems); err != nil {
			rows.Close()
			return nil, err
		}
		files = append(files, file)
	}
	return files, errors.Join(rows.Err(), rows.Close())
}

// namesByPath reads the path and name pairs query selects through tx: the names of each path in
// their order, and the paths in the order each first appears.
func namesByPath(ctx context.Context, tx *sql.Tx, query string, args ...any) (map[string][]string, []string, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, nil, err
	}
	names := map[string][]string{}
	var paths []string
	for rows.Next() {
		var filePath, name string
		if err := rows.Scan(&filePath, &name); err != nil {
			rows.Close()
			return nil, nil, err
		}
		if _, isSeen := names[filePath]; !isSeen {
			paths = append(paths, filePath)
		}
		names[filePath] = append(names[filePath], name)
	}
	return names, paths, errors.Join(rows.Err(), rows.Close())
}

// fileVerdict is one file_verdicts row of a kind: a walk file, its id and its verdict.
type fileVerdict struct {
	path    string
	id      string
	verdict string
}

// fileVerdictsOf returns the verdict of every walk file among facts that membership gives: kept,
// or left out and why. They are in path order, as storedFileVerdicts reads them.
func fileVerdictsOf(facts []tree.FileFact, membership tree.Membership) []fileVerdict {
	verdicts := make([]fileVerdict, 0, len(membership.Kept)+len(membership.LeftOut))
	for _, i := range membership.Kept {
		verdicts = append(verdicts, fileVerdict{path: facts[i].Key, id: facts[i].ID, verdict: verdictKept})
	}
	for _, file := range membership.LeftOut {
		fact := facts[file.Fact]
		verdicts = append(verdicts, fileVerdict{path: fact.Key, id: fact.ID, verdict: leftOutVerdicts[file.Reason]})
	}
	slices.SortFunc(verdicts, func(a, b fileVerdict) int { return cmp.Compare(a.path, b.path) })
	return verdicts
}

// nameVerdict is one name_verdicts row of a kind: a refused name, why, and the conflict that
// refuses it.
type nameVerdict struct {
	name         string
	refusal      string
	path         string
	other        string
	isAlias      bool
	isOtherAlias bool
}

// nameVerdictsOf returns a verdict for every name membership refuses, in name order, as
// storedNameVerdicts reads them.
func nameVerdictsOf(membership tree.Membership) []nameVerdict {
	var verdicts []nameVerdict
	for name, verdict := range membership.Names {
		if verdict.Refusal == 0 {
			continue
		}
		conflict := verdict.Conflict
		verdicts = append(verdicts, nameVerdict{
			name:         name,
			refusal:      refusalNames[verdict.Refusal],
			path:         conflict.Key,
			other:        conflict.Other,
			isAlias:      conflict.IsAlias,
			isOtherAlias: conflict.IsOtherAlias,
		})
	}
	slices.SortFunc(verdicts, func(a, b nameVerdict) int { return cmp.Compare(a.name, b.name) })
	return verdicts
}

// areVerdictsStored reports whether membership, the verdicts on facts, the files of kind, are the
// file_verdicts and name_verdicts rows of kind.
func (r *refresher) areVerdictsStored(
	kind string,
	facts []tree.FileFact,
	membership tree.Membership,
) (bool, error) {
	storedFiles, err := r.storedFileVerdicts(kind)
	if err != nil {
		return false, err
	}
	if !slices.Equal(storedFiles, fileVerdictsOf(facts, membership)) {
		return false, nil
	}
	storedNames, err := r.storedNameVerdicts(kind)
	if err != nil {
		return false, err
	}
	return slices.Equal(storedNames, nameVerdictsOf(membership)), nil
}

// storedFileVerdicts reads the file_verdicts rows of kind, in path order.
func (r *refresher) storedFileVerdicts(kind string) ([]fileVerdict, error) {
	rows, err := r.tx.QueryContext(r.ctx,
		`SELECT path, id, verdict FROM file_verdicts WHERE kind = ? ORDER BY path`, kind)
	if err != nil {
		return nil, fmt.Errorf("read file verdicts: %w", err)
	}
	var verdicts []fileVerdict
	for rows.Next() {
		var verdict fileVerdict
		if err := rows.Scan(&verdict.path, &verdict.id, &verdict.verdict); err != nil {
			rows.Close()
			return nil, fmt.Errorf("read file verdicts: %w", err)
		}
		verdicts = append(verdicts, verdict)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, fmt.Errorf("read file verdicts: %w", err)
	}
	return verdicts, nil
}

// storedNameVerdicts reads the name_verdicts rows of kind, in name order.
func (r *refresher) storedNameVerdicts(kind string) ([]nameVerdict, error) {
	rows, err := r.tx.QueryContext(r.ctx, `SELECT name, refusal, path, other, is_alias, is_other_alias
		FROM name_verdicts WHERE kind = ? ORDER BY name`, kind)
	if err != nil {
		return nil, fmt.Errorf("read name verdicts: %w", err)
	}
	var verdicts []nameVerdict
	for rows.Next() {
		var verdict nameVerdict
		err := rows.Scan(
			&verdict.name, &verdict.refusal, &verdict.path, &verdict.other,
			&verdict.isAlias, &verdict.isOtherAlias,
		)
		if err != nil {
			rows.Close()
			return nil, fmt.Errorf("read name verdicts: %w", err)
		}
		verdicts = append(verdicts, verdict)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, fmt.Errorf("read name verdicts: %w", err)
	}
	return verdicts, nil
}

// insertFileVerdicts stores verdicts, the verdicts of the walk files of kind.
func (r *refresher) insertFileVerdicts(kind string, verdicts []fileVerdict) error {
	insert, err := r.tx.PrepareContext(r.ctx, `INSERT INTO file_verdicts (path, kind, id, verdict) VALUES (?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("store file verdicts: %w", err)
	}
	defer insert.Close()
	for _, verdict := range verdicts {
		if _, err := insert.ExecContext(r.ctx, verdict.path, kind, verdict.id, verdict.verdict); err != nil {
			return fmt.Errorf("store the verdict of %s: %w", verdict.path, err)
		}
	}
	return nil
}

// insertNameVerdicts stores verdicts, the verdicts of the refused names of kind.
func (r *refresher) insertNameVerdicts(kind string, verdicts []nameVerdict) error {
	insert, err := r.tx.PrepareContext(r.ctx, `INSERT INTO name_verdicts
		(kind, name, refusal, path, other, is_alias, is_other_alias) VALUES (?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("store name verdicts: %w", err)
	}
	defer insert.Close()
	for _, verdict := range verdicts {
		_, err := insert.ExecContext(
			r.ctx, kind, verdict.name, verdict.refusal,
			verdict.path, verdict.other, verdict.isAlias, verdict.isOtherAlias,
		)
		if err != nil {
			return fmt.Errorf("store the verdict of %q: %w", verdict.name, err)
		}
	}
	return nil
}
