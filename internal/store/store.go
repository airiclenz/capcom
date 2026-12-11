// Package store locates a repository's capcom store: the `.capcom` directory at the root of the
// git working tree that holds config.yaml, issues/ and knowledge/. The store root is resolved at
// startup from the working directory and carried as a field, never hard-coded elsewhere
// (ADR 0004), so a different store layout stays possible later.
package store

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/internal/gitx"
	"github.com/airiclenz/capcom/internal/nodefile"
)

// Layout of a store, relative to the working tree root.
const (
	dirName         = ".capcom"
	configFile      = "config.yaml"
	issuesDir       = "issues"
	issuesClosedDir = "issues-closed"
	knowledgeDir    = "knowledge"
)

const (
	dirPermissions  = 0o755
	filePermissions = 0o644
)

// ErrNotInitialized reports a git working tree without a store; `capcom init` creates one.
var ErrNotInitialized = errors.New("no capcom store here; run capcom init")

// ErrNotGitRepository reports a directory outside any git working tree; capcom requires one. Open
// and Init wrap it as "working directory <cwd> is not inside a git repository".
var ErrNotGitRepository = errors.New("not inside a git repository")

// Store is an opened capcom store. Every path is absolute.
type Store struct {
	// Root is the store directory (`.capcom` in the working tree root).
	Root string
	// WorktreeRoot is the top directory of the git working tree, with symlinks resolved.
	WorktreeRoot string
	// GitDir is this worktree's git directory.
	GitDir string
	// GitCommonDir is the git directory shared by every worktree of the repository.
	GitCommonDir string
	// Config is the store's parsed config.yaml.
	Config config.Config
}

// Open finds the store of the git working tree containing cwd, from any directory inside it, and
// loads its config. It fails with ErrNotGitRepository outside a working tree, ErrNotInitialized
// when the tree has no store, a *config.Error when config.yaml is invalid, and an error wrapping
// nodefile.ErrNotRegular or nodefile.ErrTooLarge when config.yaml is not a regular file or is larger than
// 1 MiB.
func Open(cwd string) (*Store, error) {
	store, err := locate(cwd)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(store.Root); errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%s: %w", store.Root, ErrNotInitialized)
	}
	if err := store.loadConfig(); err != nil {
		return nil, err
	}
	return store, nil
}

// Init creates the store of the git working tree containing cwd: config.yaml with the default
// configuration, issues/ and knowledge/. It creates only what is missing and never overwrites, so
// a re-run is a no-op. A store it creates gets config.DefaultFile at config.FormatVersion; an
// existing store without config.yaml gets config.KeylessFile, so it stays at format 1 (ADR 0009).
// It returns the opened store and the paths it created, relative to the
// working tree root with forward slashes, in creation order.
func Init(cwd string) (*Store, []string, error) {
	store, err := locate(cwd)
	if err != nil {
		return nil, nil, err
	}

	var created []string
	isNewStore := false
	for _, dir := range []string{"", issuesDir, knowledgeDir} {
		isNew, err := store.createDir(dir)
		if err != nil {
			return nil, nil, err
		}
		if isNew {
			created = append(created, store.relative(dir))
		}
		if dir == "" {
			isNewStore = isNew
		}
	}
	isNew, err := store.createConfig(isNewStore)
	if err != nil {
		return nil, nil, err
	}
	if isNew {
		created = append(created, store.relative(configFile))
	}

	if err := store.loadConfig(); err != nil {
		return nil, nil, err
	}
	return store, created, nil
}

// InspectInit reports what Init would do in the git working tree containing cwd and creates
// nothing. It returns the located store and the paths Init would create, relative to the working
// tree root with forward slashes, in Init's creation order: none for a complete store. The store's
// Config is the one Init would leave it with: config.Default() for a store Init would create, the
// default configuration at config.MissingFormat for an existing store without config.yaml, and
// config.yaml as Open reads it otherwise. Something other than a directory at a store directory's
// path fails as Init fails on it; so do a config.yaml Open cannot read and any other failure to
// look at a path.
func InspectInit(cwd string) (*Store, []string, error) {
	store, err := locate(cwd)
	if err != nil {
		return nil, nil, err
	}

	var created []string
	isNewStore := false
	for _, dir := range []string{"", issuesDir, knowledgeDir} {
		info, err := os.Stat(filepath.Join(store.Root, dir))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			created = append(created, store.relative(dir))
			isNewStore = isNewStore || dir == ""
		case err != nil:
			return nil, nil, fmt.Errorf("%s: %w", store.relative(dir), err)
		case !info.IsDir():
			return nil, nil, fmt.Errorf("%s: exists and is not a directory", store.relative(dir))
		}
	}
	_, err = os.Lstat(store.ConfigPath())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, fmt.Errorf("%s: %w", store.relative(configFile), err)
	}
	if err != nil {
		created = append(created, store.relative(configFile))
	}

	if isNewStore {
		store.Config = config.Default()
		return store, created, nil
	}
	if err := store.loadConfig(); err != nil {
		return nil, nil, err
	}
	return store, created, nil
}

// IssuesDir returns the directory that holds the issue tree.
func (s *Store) IssuesDir() string {
	return filepath.Join(s.Root, issuesDir)
}

// IssuesClosedDir returns the directory that holds the closed issues of a store whose format keeps
// them apart (ClosedRootInUse), each at the path it would have under IssuesDir. It may not exist:
// nothing creates it before the first closed issue moves there.
func (s *Store) IssuesClosedDir() string {
	return filepath.Join(s.Root, issuesClosedDir)
}

// ClosedRootInUse reports whether the store's format keeps closed issues under IssuesClosedDir
// (config.FormatClosedDir and above); below it every issue lives under IssuesDir.
func (s *Store) ClosedRootInUse() bool {
	return s.Config.Format >= config.FormatClosedDir
}

// IssueRoots returns the directories the issue tree is stored across: IssuesDir, where new issues
// are created, followed by IssuesClosedDir when ClosedRootInUse.
func (s *Store) IssueRoots() []string {
	roots := []string{s.IssuesDir()}
	if s.ClosedRootInUse() {
		roots = append(roots, s.IssuesClosedDir())
	}
	return roots
}

// IssuesPathspec returns the git pathspec of the whole issue tree: IssuesDir relative to
// WorktreeRoot, with forward slashes, followed by IssuesClosedDir the same way when ClosedRootInUse.
// It returns nil when the issue tree lies outside the worktree, where no pathspec can name it.
func (s *Store) IssuesPathspec() []string {
	roots := s.IssueRoots()
	pathspecs := make([]string, 0, len(roots))
	for _, root := range roots {
		relative, isInside := RelativePath(s.WorktreeRoot, root)
		if !isInside {
			return nil
		}
		pathspecs = append(pathspecs, relative)
	}
	return pathspecs
}

// KnowledgeDir returns the directory that holds the Knowledge tree.
func (s *Store) KnowledgeDir() string {
	return filepath.Join(s.Root, knowledgeDir)
}

// ConfigPath returns the path of the store's config.yaml.
func (s *Store) ConfigPath() string {
	return filepath.Join(s.Root, configFile)
}

// RaiseFormat raises config.yaml to declare at least store format version and reports whether it
// changed the file; only capcom upgrade calls it, since a store format is raised on request alone
// (ADR 0019). The file is written exactly as config.RaiseFormat returns it, which
// keeps every other byte, CRLF line endings included, and it keeps its permission bits. A missing
// config.yaml means format 1 to the releases before format 2, so it is created holding only the
// format key. A store already at version or above is left untouched. s.Config is not reloaded. A
// config.yaml that is not a regular file, or is larger than 1 MiB, fails as Open fails on it; one
// that fails to parse, or whose format key config.RaiseFormat cannot rewrite in place, fails with
// a *config.Error naming the file relative to the working tree root, and is left untouched.
func (s *Store) RaiseFormat(version int) (bool, error) {
	path := s.ConfigPath()
	data, err := s.readConfig()
	isMissing := errors.Is(err, fs.ErrNotExist)
	if err != nil && !isMissing {
		return false, err
	}
	raised, isChanged, err := config.RaiseFormat(s.relative(configFile), data, version)
	if err != nil || !isChanged {
		return false, err
	}
	if isMissing {
		err = nodefile.WriteFileAtomicVerbatim(path, bytes.NewReader(raised), filePermissions)
	} else {
		err = nodefile.ReplaceFileVerbatim(path, bytes.NewReader(raised))
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// FormatError refuses a write of a node file carrying a key line of a newer store format than
// config.yaml declares (ADR 0019): Key needs format Needed, and the store declares Declared. Path,
// when set, is the node file the write would have written, relative to the working tree root with
// forward slashes.
type FormatError struct {
	Path     string
	Key      string
	Needed   int
	Declared int
}

// Message says which key needs which format and what the store declares, without the file.
func (e *FormatError) Message() string {
	return fmt.Sprintf(
		"%s needs store format %d, but the store declares format %d",
		e.Key, e.Needed, e.Declared,
	)
}

// Hint names the command that raises the store to the format the key needs, which every capcom
// release older than that format then cannot read: a raise is the user's decision.
func (e *FormatError) Hint() string {
	return fmt.Sprintf(
		"ask the user before raising it for everyone: capcom upgrade --format %d",
		e.Needed,
	)
}

// Error is the file, when known, the Message and the Hint, so a caller that shows only the error's
// text still names capcom upgrade.
func (e *FormatError) Error() string {
	text := e.Message() + "; " + e.Hint()
	if e.Path == "" {
		return text
	}
	return e.Path + ": " + text
}

// RequireFormat refuses a write of a file carrying the line of key, which needs store format
// version, with a *FormatError when s.Config, the config.yaml the store was opened with, declares
// an older format; it returns nil otherwise. It never reads or writes config.yaml.
func (s *Store) RequireFormat(key string, version int) error {
	if s.Config.Format >= version {
		return nil
	}
	return &FormatError{Key: key, Needed: version, Declared: s.Config.Format}
}

// locate resolves the store paths for cwd without touching the store itself.
func locate(cwd string) (*Store, error) {
	paths, err := gitx.Discover(cwd)
	if errors.Is(err, gitx.ErrNotWorkTree) {
		return nil, fmt.Errorf("working directory %s is %w", cwd, ErrNotGitRepository)
	}
	if err != nil {
		return nil, err
	}
	return &Store{
		Root:         filepath.Join(paths.WorktreeRoot, dirName),
		WorktreeRoot: paths.WorktreeRoot,
		GitDir:       paths.GitDir,
		GitCommonDir: paths.GitCommonDir,
	}, nil
}

// loadConfig reads and parses config.yaml. A missing file means the default configuration at
// config.MissingFormat, the format a store without config.yaml declares (ADR 0009).
func (s *Store) loadConfig() error {
	data, err := s.readConfig()
	if errors.Is(err, fs.ErrNotExist) {
		s.Config = config.Default()
		s.Config.Format = config.MissingFormat
		return nil
	}
	if err != nil {
		return err
	}
	parsed, err := config.Parse(s.relative(configFile), data)
	if err != nil {
		return err
	}
	s.Config = parsed
	return nil
}

// readConfig reads config.yaml through the guarded reader, so a symlink, a named pipe or a device
// in its place is never followed or read. A missing file is the reader's own fs.ErrNotExist error,
// for the caller's missing-file branch. Every other failure names the file relative to the working
// tree root: an entry that is not a regular file wraps nodefile.ErrNotRegular, one larger than 1 MiB
// wraps nodefile.ErrTooLarge, and any other failure wraps the reader's error.
func (s *Store) readConfig() ([]byte, error) {
	data, err := nodefile.ReadRegularFile(s.ConfigPath())
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		return data, err
	}
	displayPath := s.relative(configFile)
	for _, refusal := range []error{nodefile.ErrNotRegular, nodefile.ErrTooLarge} {
		if errors.Is(err, refusal) {
			return nil, fmt.Errorf("%s: %w", displayPath, refusal)
		}
	}
	return nil, fmt.Errorf("%s: %w", displayPath, err)
}

// createDir creates the store subdirectory name ("" for the store root) and reports whether it
// was missing.
func (s *Store) createDir(name string) (bool, error) {
	path := filepath.Join(s.Root, name)
	info, err := os.Stat(path)
	if err == nil {
		if !info.IsDir() {
			return false, fmt.Errorf("%s: exists and is not a directory", s.relative(name))
		}
		return false, nil
	}
	if err := os.Mkdir(path, dirPermissions); err != nil {
		return false, fmt.Errorf("%s: %w", s.relative(name), err)
	}
	return true, nil
}

// writeConfigExclusive is the write createConfig creates config.yaml with: nodefile's
// WriteFileExclusive unless a test swapped it to fail the write partway.
var writeConfigExclusive = nodefile.WriteFileExclusive

// createConfig writes config.yaml unless anything is at its path, and reports whether it wrote it.
// It writes config.DefaultFile into a store created by the same Init (isNewStore), and
// config.KeylessFile into an existing one, whose missing config.yaml declares format 1. It looks
// before it writes, so a re-run on a complete store writes nothing, even where .capcom is not
// writable. The write is atomic: config.yaml is either absent or the whole template afterwards,
// also when the write fails, so a re-run of Init repairs a failed one. A config.yaml that appears
// between the look and the write is left as it is and reported unwritten.
func (s *Store) createConfig(isNewStore bool) (bool, error) {
	path := filepath.Join(s.Root, configFile)
	_, err := os.Lstat(path)
	if err == nil {
		return false, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return false, fmt.Errorf("%s: %w", s.relative(configFile), err)
	}
	template := config.KeylessFile
	if isNewStore {
		template = config.DefaultFile
	}
	err = writeConfigExclusive(path, strings.NewReader(template))
	if errors.Is(err, fs.ErrExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// relative names a path inside the store relative to the working tree root, with forward
// slashes, for messages and output.
func (s *Store) relative(name string) string {
	return filepath.ToSlash(filepath.Join(dirName, name))
}

// RelativePath names path relative to the working tree root with forward slashes, for messages,
// findings and index rows, and reports whether path lies inside root, the one containment verdict.
// A relative path is taken as already relative to root and kept; it is inside when it is local
// (filepath.IsLocal). An absolute path outside root, or one filepath.Rel cannot relate to root, is
// returned as given with forward slashes and reported outside. A name that only begins with "..",
// such as "..foo", is inside.
func RelativePath(root, path string) (string, bool) {
	if !filepath.IsAbs(path) {
		return filepath.ToSlash(path), filepath.IsLocal(path)
	}
	relative, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsLocal(relative) {
		return filepath.ToSlash(path), false
	}
	return filepath.ToSlash(relative), true
}

// Relative names path relative to the working tree root with forward slashes, as RelativePath
// does, for messages and output; a path outside the working tree is returned as given with forward
// slashes.
func (s *Store) Relative(path string) string {
	relative, _ := RelativePath(s.WorktreeRoot, path)
	return relative
}
