package store_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/airiclenz/capcom/store"
)

// The shape of the generated store: a personal task store after about five years, most of its
// Issues closed.
const (
	scaleIssueCount    = 10000
	scaleClosedCount   = 9000
	scaleNoteCount     = 300
	scaleNotesPerGroup = 10
	scaleMaxDepth      = 3
	scaleMaxDeps       = 3
	scaleMaxLogs       = 4
	scaleMaxLabels     = 2
	scaleMaxPriority   = 4
)

// scaleParentChance is the chance that a generated Issue is the child of an earlier one in the
// same tree, scaleDepChance the chance that it depends on earlier Issues, and scaleSearchChance
// the chance that its body holds scaleSearchWord, so search finds a few hits rather than every
// Issue.
const (
	scaleParentChance = 0.3
	scaleDepChance    = 0.3
	scaleSearchChance = 0.05
	scaleSearchWord   = "throughput"
)

// scaleSeed seeds the store content, so every run generates the same Issues and Notes.
const scaleSeed = 20261210

// scaleCreatedStep is the time between the created stamps of two generated Issues, so the
// 10,000 of them span about five years from scaleEpoch; a closed Issue closes at most
// scaleMaxOpenDays after it was created.
const (
	scaleCreatedStep  = 4 * time.Hour
	scaleMaxOpenDays  = 60
	scaleStampLayout  = time.RFC3339
	scaleLogDayLayout = time.DateOnly
)

// scaleEpoch is the created stamp of the first generated Issue; content dates are fixed so the
// files are the same on every run.
var scaleEpoch = time.Date(2021, time.January, 4, 9, 0, 0, 0, time.UTC)

// scaleWords is the vocabulary of generated titles and bodies. It never holds scaleSearchWord.
var scaleWords = strings.Fields(`garden invoice dentist passport groceries budget train ticket
	email backup laptop photo album birthday present insurance renew tax return bike repair
	kitchen paint shelf library book meeting notes recipe plant water letter bank call plumber`)

// The statuses generated Issues take, repeated to weight them.
var (
	scaleOpenStatuses   = []string{"open", "open", "open", "active", "parked"}
	scaleClosedStatuses = []string{"done", "done", "done", "dropped"}
)

var scaleTypes = []string{"bug", "feature", "task", "chore"}

var scaleLabels = []string{"home", "work", "money", "health", "errand", "someday"}

// scaleIssue is one generated Issue as its file needs it.
type scaleIssue struct {
	id       string
	path     string
	depth    int
	isClosed bool
	isParent bool
	title    string
	status   string
	kind     string
	priority int
	labels   []string
	deps     []string
	created  time.Time
	closed   time.Time
	body     string
}

// scaleStore is a generated store: its root and the open Issues with no children, in id order,
// which the close benchmark closes one by one.
type scaleStore struct {
	root       string
	openLeaves []string
}

// scaleID is the id of generated Issue number.
func scaleID(number int) string {
	return fmt.Sprintf("scale-%05d", number)
}

// BenchmarkScale measures the operations a program runs most, through the public package, on a
// store of scaleIssueCount Issues, scaleClosedCount of them in issues-closed/, and scaleNoteCount
// Notes. The store is generated once per run; each sub-benchmark measures one operation. Note
// store-layout-scale records the numbers and the budgets they are held to.
func BenchmarkScale(b *testing.B) {
	generated := newScaleStore(b)
	root := generated.root
	ctx := context.Background()

	b.Run("cold-build", func(b *testing.B) {
		for range b.N {
			b.StopTimer()
			removeScaleIndex(b, root)
			b.StartTimer()
			handle, err := store.Open(ctx, root)
			b.StopTimer()
			if err != nil {
				b.Fatalf("Open: %v", err)
			}
			if err := handle.Close(); err != nil {
				b.Fatalf("Close: %v", err)
			}
			b.StartTimer()
		}
	})

	b.Run("warm-refresh", func(b *testing.B) {
		handle := openScaleHandle(b, root)
		for range b.N {
			changes, err := handle.Refresh(ctx)
			if err != nil {
				b.Fatalf("Refresh: %v", err)
			}
			if !isNoChange(changes) {
				b.Fatalf("Refresh reports changes on an untouched store: %+v", changes)
			}
		}
	})

	b.Run("ready", func(b *testing.B) {
		handle := openScaleHandle(b, root)
		for range b.N {
			ready, err := handle.Ready(ctx, store.ReadyOptions{})
			if err != nil {
				b.Fatalf("Ready: %v", err)
			}
			if len(ready) == 0 {
				b.Fatal("Ready lists no Issue")
			}
		}
	})

	showID := scaleID(scaleIssueCount - 1)
	b.Run("show", func(b *testing.B) {
		handle := openScaleHandle(b, root)
		for range b.N {
			if _, err := handle.Issue(ctx, showID); err != nil {
				b.Fatalf("Issue(%s): %v", showID, err)
			}
		}
	})

	b.Run("search", func(b *testing.B) {
		handle := openScaleHandle(b, root)
		for range b.N {
			found, err := handle.Search(ctx, scaleSearchWord, store.SearchOptions{})
			if err != nil {
				b.Fatalf("Search: %v", err)
			}
			if len(found.Issues) == 0 {
				b.Fatalf("Search(%s) finds no Issue", scaleSearchWord)
			}
		}
	})

	// The framework runs a sub-benchmark several times, so the ids created and closed count on
	// across its rounds.
	createdCount := 0
	b.Run("create", func(b *testing.B) {
		handle := openScaleHandle(b, root)
		for range b.N {
			spec := store.NewIssue{
				ID:    fmt.Sprintf("scale-new-%05d", createdCount),
				Title: "Renew the library card",
				Body:  "Bring the old card and a photo.\n",
			}
			createdCount++
			if _, err := handle.Create(ctx, spec); err != nil {
				b.Fatalf("Create(%s): %v", spec.ID, err)
			}
		}
	})

	closedCount := 0
	b.Run("close", func(b *testing.B) {
		handle := openScaleHandle(b, root)
		for range b.N {
			if closedCount == len(generated.openLeaves) {
				b.Fatalf("every one of the %d generated open leaf Issues is closed", closedCount)
			}
			id := generated.openLeaves[closedCount]
			closedCount++
			if _, err := handle.CloseIssue(ctx, id, "Done.", store.CloseOptions{}); err != nil {
				b.Fatalf("CloseIssue(%s): %v", id, err)
			}
		}
	})
}

// treeExtIssueCount is how many open Issues BenchmarkTreeExt lists, and treeExtGroupSize how many
// of them one top-level Issue and its children make up.
const (
	treeExtIssueCount = 1000
	treeExtGroupSize  = 10
)

// BenchmarkTreeExt measures Tree over treeExtIssueCount open Issues, as a program that keeps its
// own fields in the ext map lists them: with no ext map on any Issue, and with one on each.
func BenchmarkTreeExt(b *testing.B) {
	ctx := context.Background()
	for _, bc := range []struct {
		name string
		ext  string
	}{
		{"without-ext", ""},
		{"with-ext", "ext:\n  due: 2026-12-24\n  order: \"0042\"\n  start: 2026-12-20\n"},
	} {
		b.Run(bc.name, func(b *testing.B) {
			root := newBareStore(b)
			for number := range treeExtIssueCount {
				group := number / treeExtGroupSize
				path := fmt.Sprintf(".capcom/issues/group-%03d.md", group)
				if number%treeExtGroupSize != 0 {
					path = fmt.Sprintf(".capcom/issues/group-%03d/task-%04d.md", group, number)
				}
				writeScaleFile(b, root, path, "---\ntitle: Renew the library card\nstatus: open\ntype: task\n"+
					"priority: 2\nlabels: [home]\ncreated: 2026-12-10T10:00:00Z\n"+bc.ext+"---\n\nBring a photo.\n")
			}
			waitOutRacySecond()
			handle := openScaleHandle(b, root)
			for b.Loop() {
				nodes, err := handle.Tree(ctx, store.TreeOptions{})
				if err != nil {
					b.Fatalf("Tree: %v", err)
				}
				if want := treeExtIssueCount / treeExtGroupSize; len(nodes) != want {
					b.Fatalf("Tree shows %d top-level Issues, want %d", len(nodes), want)
				}
			}
		})
	}
}

// openScaleHandle opens root and closes the handle when the benchmark ends.
func openScaleHandle(b *testing.B, root string) *store.Store {
	b.Helper()
	handle, err := store.Open(context.Background(), root)
	if err != nil {
		b.Fatalf("Open(%s): %v", root, err)
	}
	b.Cleanup(func() {
		if err := handle.Close(); err != nil {
			b.Errorf("Close: %v", err)
		}
	})
	return handle
}

func isNoChange(changes store.Changes) bool {
	for _, ids := range []store.NodeIDs{changes.Added, changes.Changed, changes.Removed} {
		if len(ids.Issues) > 0 || len(ids.Notes) > 0 {
			return false
		}
	}
	return true
}

// removeScaleIndex deletes the index of the store at root together with the WAL sidecars SQLite
// keeps beside it (sidecarSuffixes in internal/index), so the next Open builds it from nothing.
func removeScaleIndex(b *testing.B, root string) {
	b.Helper()
	path := filepath.Join(root, ".git", "capcom", "index.db")
	for _, name := range []string{path, path + "-wal", path + "-shm"} {
		if err := os.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			b.Fatalf("Remove: %v", err)
		}
	}
}

// newBareStore creates a bare store in a new git repository in a temp dir of b and returns its
// root.
func newBareStore(b *testing.B) string {
	b.Helper()
	root := b.TempDir()
	b.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	b.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	b.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(root))
	if output, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil {
		b.Fatalf("git init: %v\n%s", err, output)
	}
	handle, err := store.Init(context.Background(), root)
	if err != nil {
		b.Fatalf("Init: %v", err)
	}
	if err := handle.Close(); err != nil {
		b.Fatalf("Close: %v", err)
	}
	return root
}

// waitOutRacySecond returns once the second the files were written in has passed. The index
// re-reads a file whose mtime or change time falls in the second of the refresh that recorded it
// (racy-clean), so the first Open must start after that second, or every later call re-reads the
// files and the index is never warm.
func waitOutRacySecond() {
	time.Sleep(time.Until(time.Now().Truncate(time.Second).Add(time.Second)))
}

// newScaleStore creates a bare store and writes the generated Issues and Notes into it as files,
// as a program that never commits leaves them.
func newScaleStore(b *testing.B) scaleStore {
	b.Helper()
	root := newBareStore(b)

	random := rand.New(rand.NewPCG(scaleSeed, scaleIssueCount))
	issues := scaleIssues(random)
	var openLeaves []string
	for _, item := range issues {
		writeScaleFile(b, root, item.path, scaleIssueFile(item))
		if !item.isClosed && !item.isParent {
			openLeaves = append(openLeaves, item.id)
		}
	}
	for number := range scaleNoteCount {
		path, content := scaleNote(random, number)
		writeScaleFile(b, root, path, content)
	}
	waitOutRacySecond()
	return scaleStore{root: root, openLeaves: openLeaves}
}

// scaleIssues generates the Issues: the first scaleClosedCount closed, in issues-closed/, the rest
// open. Each is the child of an earlier one in its own tree or top level, at most scaleMaxDepth
// deep, and depends only on earlier Issues, so the deps are acyclic.
func scaleIssues(random *rand.Rand) []scaleIssue {
	issues := make([]scaleIssue, scaleIssueCount)
	for number := range issues {
		item := &issues[number]
		item.id = scaleID(number)
		item.isClosed = number < scaleClosedCount
		treeRoot, firstInTree, statuses := ".capcom/issues", scaleClosedCount, scaleOpenStatuses
		if item.isClosed {
			treeRoot, firstInTree, statuses = ".capcom/issues-closed", 0, scaleClosedStatuses
		}
		item.path = treeRoot + "/" + item.id + ".md"
		item.depth = 1
		if number > firstInTree && random.Float64() < scaleParentChance {
			parent := &issues[firstInTree+random.IntN(number-firstInTree)]
			if parent.depth < scaleMaxDepth {
				parent.isParent = true
				item.path = strings.TrimSuffix(parent.path, ".md") + "/" + item.id + ".md"
				item.depth = parent.depth + 1
			}
		}
		item.title = scaleSentence(random, 4)
		item.status = statuses[random.IntN(len(statuses))]
		item.kind = scaleTypes[random.IntN(len(scaleTypes))]
		item.priority = random.IntN(scaleMaxPriority + 1)
		for range random.IntN(scaleMaxLabels + 1) {
			label := scaleLabels[random.IntN(len(scaleLabels))]
			if !slices.Contains(item.labels, label) {
				item.labels = append(item.labels, label)
			}
		}
		if number > 0 && random.Float64() < scaleDepChance {
			for range 1 + random.IntN(scaleMaxDeps) {
				dep := scaleID(random.IntN(number))
				if !slices.Contains(item.deps, dep) {
					item.deps = append(item.deps, dep)
				}
			}
		}
		item.created = scaleEpoch.Add(time.Duration(number) * scaleCreatedStep)
		if item.isClosed {
			item.closed = item.created.AddDate(0, 0, 1+random.IntN(scaleMaxOpenDays))
		}
		item.body = scaleIssueBody(random, item.created)
	}
	return issues
}

// scaleIssueBody generates an Issue body: a paragraph, which holds scaleSearchWord at
// scaleSearchChance, an Acceptance section and a Log of up to scaleMaxLogs entries.
func scaleIssueBody(random *rand.Rand, created time.Time) string {
	var body strings.Builder
	for range 3 {
		body.WriteString(scaleSentence(random, 8) + " ")
	}
	if random.Float64() < scaleSearchChance {
		body.WriteString("Check the " + scaleSearchWord + " first.")
	}
	body.WriteString("\n\n## Acceptance\n\n- " + scaleSentence(random, 6) + "\n")
	logCount := random.IntN(scaleMaxLogs + 1)
	if logCount == 0 {
		return body.String()
	}
	body.WriteString("\n## Log\n\n")
	for entry := range logCount {
		day := created.AddDate(0, 0, entry).Format(scaleLogDayLayout)
		body.WriteString("- " + day + " owner: " + scaleSentence(random, 5) + "\n")
	}
	return body.String()
}

// scaleIssueFile renders item as an Issue file.
func scaleIssueFile(item scaleIssue) string {
	var file strings.Builder
	file.WriteString("---\n")
	file.WriteString("title: " + item.title + "\n")
	file.WriteString("status: " + item.status + "\n")
	file.WriteString("type: " + item.kind + "\n")
	file.WriteString(fmt.Sprintf("priority: %d\n", item.priority))
	if len(item.labels) > 0 {
		file.WriteString("labels: [" + strings.Join(item.labels, ", ") + "]\n")
	}
	if len(item.deps) > 0 {
		file.WriteString("deps: [" + strings.Join(item.deps, ", ") + "]\n")
	}
	file.WriteString("created: " + item.created.Format(scaleStampLayout) + "\n")
	if item.isClosed {
		file.WriteString("closed: " + item.closed.Format(scaleStampLayout) + "\n")
		file.WriteString("reason: Done.\n")
	}
	file.WriteString("---\n\n" + item.body)
	return file.String()
}

// scaleNote generates Note number as its path and file: every scaleNotesPerGroup-th Note is a
// top-level group and the Notes after it are its children.
func scaleNote(random *rand.Rand, number int) (path, content string) {
	group := number / scaleNotesPerGroup
	path = fmt.Sprintf(".capcom/knowledge/scale-topic-%02d.md", group)
	if number%scaleNotesPerGroup != 0 {
		path = fmt.Sprintf(".capcom/knowledge/scale-topic-%02d/scale-note-%04d.md", group, number)
	}
	var body strings.Builder
	for range 4 {
		body.WriteString(scaleSentence(random, 10) + " ")
	}
	content = "---\ntitle: " + scaleSentence(random, 6) + "\n---\n\n" + strings.TrimSpace(body.String()) + "\n"
	return path, content
}

// scaleSentence returns count random words of scaleWords as a sentence.
func scaleSentence(random *rand.Rand, count int) string {
	words := make([]string, count)
	for position := range words {
		words[position] = scaleWords[random.IntN(len(scaleWords))]
	}
	return strings.ToUpper(words[0][:1]) + strings.Join(words, " ")[1:] + "."
}

// writeScaleFile writes content to path, relative to root, creating its directories.
func writeScaleFile(b *testing.B, root, path, content string) {
	b.Helper()
	full := filepath.Join(root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		b.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		b.Fatalf("WriteFile: %v", err)
	}
}
