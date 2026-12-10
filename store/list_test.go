package store_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/airiclenz/capcom/internal/cli"
	"github.com/airiclenz/capcom/store"
)

// issueWith returns the file of an open task titled title at priority, with extra frontmatter
// lines (each ending in a newline) and body.
func issueWith(title string, priority int, extra, body string) string {
	return "---\ntitle: " + title + "\nstatus: open\ntype: task\npriority: " + strconv.Itoa(priority) + "\n" +
		extra + "created: 2026-12-10T10:00:00Z\n---\n\n" + body
}

// doneIssue returns the file of an Issue titled title closed as done.
func doneIssue(title string) string {
	return "---\ntitle: " + title + "\nstatus: done\ntype: task\npriority: 2\n" +
		"created: 2026-12-01T10:00:00Z\nclosed: 2026-12-02T10:00:00Z\nreason: done\n---\n"
}

// noteFile returns the file of a Note titled title, with extra frontmatter lines and body.
func noteFile(title, extra, body string) string {
	return "---\ntitle: " + title + "\n" + extra + "---\n\n" + body
}

// writeReadyStore writes Issues whose Ready-list exercises every ordering rule of capcom ready:
// priority, then how many Issues each unblocks, then tree order; a blocked, a held and a hidden
// Issue stay out.
func writeReadyStore(t *testing.T, root string) {
	t.Helper()
	writeNode(t, root, ".capcom/issues/zeta-urgent.md", issueWith("Zeta urgent", 0, "", ""))
	writeNode(t, root, ".capcom/issues/alpha-plain.md", issueWith("Alpha plain", 2, "", ""))
	writeNode(t, root, ".capcom/issues/beta-unblocker.md", issueWith("Beta unblocker", 2, "", ""))
	writeNode(t, root, ".capcom/issues/gamma-blocked.md", issueWith("Gamma blocked", 2, "deps: [beta-unblocker]\n", ""))
	writeNode(t, root, ".capcom/issues/delta-low.md", issueWith("Delta low", 4, "", ""))
	writeNode(t, root, ".capcom/issues/held-epic.md", "---\ntitle: Held epic\nstatus: parked\ntype: task\n"+
		"priority: 2\ncreated: 2026-12-10T10:00:00Z\n---\n")
	writeNode(t, root, ".capcom/issues/held-epic/held-part.md", issueWith("Held part", 2, "", ""))
}

// ids returns the ids of the Issues of items, in order.
func ids(items []store.ReadyItem) []string {
	listed := make([]string, 0, len(items))
	for _, item := range items {
		listed = append(listed, item.Issue.ID)
	}
	return listed
}

// commandReadyIDs runs capcom ready --json in root and returns the ids it lists, in order.
func commandReadyIDs(t *testing.T, root string) []string {
	t.Helper()
	t.Chdir(root)
	var stdout, stderr bytes.Buffer
	args := []string{"ready", "--json", "--no-elsewhere"}
	if code := cli.Run(args, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("capcom ready exited %d: %s%s", code, stdout.String(), stderr.String())
	}
	var result struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		t.Fatalf("capcom ready --json: %v\n%s", err, stdout.String())
	}
	listed := make([]string, 0, len(result.Data))
	for _, item := range result.Data {
		listed = append(listed, item.ID)
	}
	return listed
}

func TestReady_SameStore_ListsAsCapcomReady(t *testing.T) {
	root, handle := initStore(t)
	writeReadyStore(t, root)

	got, err := handle.Ready(context.Background(), store.ReadyOptions{})
	if err != nil {
		t.Fatalf("Ready: %v", err)
	}

	want := []string{"zeta-urgent", "beta-unblocker", "alpha-plain", "delta-low"}
	if !slices.Equal(ids(got), want) {
		t.Errorf("Ready = %v, want %v", ids(got), want)
	}
	if command := commandReadyIDs(t, root); !slices.Equal(ids(got), command) {
		t.Errorf("Ready = %v, capcom ready = %v", ids(got), command)
	}
	if !got[1].IsReady || !slices.Equal(got[1].Unblocks, []string{"gamma-blocked"}) {
		t.Errorf("beta-unblocker = %+v, want Ready and unblocking gamma-blocked", got[1])
	}
}

func TestReady_NotReadyIncluded_CarriesWhatHoldsEachBack(t *testing.T) {
	root, handle := initStore(t)
	writeReadyStore(t, root)

	got, err := handle.Ready(context.Background(), store.ReadyOptions{IsNotReadyIncluded: true})
	if err != nil {
		t.Fatalf("Ready: %v", err)
	}

	byID := map[string]store.ReadyItem{}
	for _, item := range got {
		byID[item.Issue.ID] = item
	}
	blocked := byID["gamma-blocked"]
	if blocked.IsReady || !slices.Equal(blocked.Blocking, []store.Blocker{{Dep: "beta-unblocker", Reason: "todo"}}) {
		t.Errorf("gamma-blocked = %+v, want not Ready, blocked by beta-unblocker (todo)", blocked)
	}
	if held := byID["held-part"]; held.IsReady || held.HeldBy != "held-epic" {
		t.Errorf("held-part = %+v, want not Ready, held by held-epic", held)
	}
}

func TestReady_Options_FilterAndLimit(t *testing.T) {
	root, handle := initStore(t)
	writeNode(t, root, ".capcom/issues/tagged.md", issueWith("Tagged", 2, "labels: [home]\n", ""))
	writeNode(t, root, ".capcom/issues/planned.md", issueWith("Planned", 2, "plan: trip\n", ""))
	writeNode(t, root, "docs/plans/trip.md", "# Trip\n")
	writeNode(t, root, ".capcom/issues/plain.md", issueWith("Plain", 3, "", ""))

	cases := []struct {
		name    string
		options store.ReadyOptions
		want    []string
	}{
		{"labels", store.ReadyOptions{Labels: []string{"home"}}, []string{"tagged"}},
		{"no labels", store.ReadyOptions{NoLabels: []string{"home"}}, []string{"planned", "plain"}},
		{"planned", store.ReadyOptions{Plan: store.PlanPlanned}, []string{"planned"}},
		{"unplanned", store.ReadyOptions{Plan: store.PlanUnplanned}, []string{"tagged", "plain"}},
		{"limit", store.ReadyOptions{Limit: 1}, []string{"planned"}},
		{"negative limit lists all", store.ReadyOptions{Limit: -1}, []string{"planned", "tagged", "plain"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := handle.Ready(context.Background(), tc.options)

			if err != nil {
				t.Fatalf("Ready: %v", err)
			}
			if !slices.Equal(ids(got), tc.want) {
				t.Errorf("Ready = %v, want %v", ids(got), tc.want)
			}
		})
	}
}

func TestReady_UnknownPlanFilter_Fails(t *testing.T) {
	_, handle := initStore(t)

	_, err := handle.Ready(context.Background(), store.ReadyOptions{Plan: store.PlanFilter(9)})

	if err == nil || !strings.Contains(err.Error(), "PlanFilter") {
		t.Errorf("Ready with PlanFilter(9) = %v, want an unknown PlanFilter error", err)
	}
}

func TestNext_ReadyIssues_ReadsTheFirstInFull(t *testing.T) {
	root, handle := initStore(t)
	writeReadyStore(t, root)
	writeNode(t, root, ".capcom/issues/zeta-urgent.md", issueWith("Zeta urgent", 0, "ext:\n  owner: ana\n", "Now.\n"))

	got, isFound, err := handle.Next(context.Background(), store.ReadyOptions{IsNotReadyIncluded: true, Limit: 3})

	if err != nil || !isFound {
		t.Fatalf("Next = %v, %v; want an Issue", isFound, err)
	}
	if got.ID != "zeta-urgent" || got.Body != "\nNow.\n" || got.Ext["owner"] != "ana" || got.ETag == "" {
		t.Errorf("Next = %+v, want zeta-urgent in full", got)
	}
}

func TestNext_NothingReady_ReportsNoneFound(t *testing.T) {
	root, handle := initStore(t)
	writeNode(t, root, ".capcom/issues/blocked.md", issueWith("Blocked", 2, "deps: [gone]\n", ""))

	got, isFound, err := handle.Next(context.Background(), store.ReadyOptions{})

	if err != nil || isFound || got.ID != "" {
		t.Errorf("Next = %+v, %v, %v; want nothing found and no error", got, isFound, err)
	}
}

func TestNext_UnknownPlanFilter_Fails(t *testing.T) {
	_, handle := initStore(t)

	_, _, err := handle.Next(context.Background(), store.ReadyOptions{Plan: store.PlanFilter(-1)})

	if err == nil {
		t.Error("Next with PlanFilter(-1) succeeded, want an error")
	}
}

// writeTreeStore writes a parent with an open and a closed child, and a top-level Issue.
func writeTreeStore(t *testing.T, root string) {
	t.Helper()
	writeNode(t, root, ".capcom/issues/house.md", issueWith("House", 2, "", ""))
	writeNode(t, root, ".capcom/issues/house/roof.md", issueWith("Roof", 2, "", ""))
	writeNode(t, root, ".capcom/issues/house/roof/gutter.md", issueWith("Gutter", 2, "", ""))
	writeNode(t, root, ".capcom/issues-closed/house/door.md", doneIssue("Door"))
	writeNode(t, root, ".capcom/issues/garden.md", issueWith("Garden", 2, "", ""))
}

// issueOutline renders nodes as one "<depth dots><id>" entry per node, depth first.
func issueOutline(nodes []store.IssueNode, depth int) []string {
	var lines []string
	for _, node := range nodes {
		lines = append(lines, strings.Repeat(".", depth)+node.Issue.ID)
		lines = append(lines, issueOutline(node.Children, depth+1)...)
	}
	return lines
}

func TestTree_Options_ShowTheIssueTree(t *testing.T) {
	root, handle := initStore(t)
	writeTreeStore(t, root)

	cases := []struct {
		name    string
		options store.TreeOptions
		want    []string
	}{
		{"open only", store.TreeOptions{}, []string{"garden", "house", ".roof", "..gutter"}},
		{"closed included", store.TreeOptions{IsClosedIncluded: true},
			[]string{"garden", "house", ".door", ".roof", "..gutter"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := handle.Tree(context.Background(), tc.options)

			if err != nil {
				t.Fatalf("Tree: %v", err)
			}
			if lines := issueOutline(got, 0); !slices.Equal(lines, tc.want) {
				t.Errorf("Tree = %v, want %v", lines, tc.want)
			}
		})
	}
}

func TestTree_Issue_CarriesItsSummary(t *testing.T) {
	root, handle := initStore(t)
	writeTreeStore(t, root)

	got, err := handle.Tree(context.Background(), store.TreeOptions{})
	if err != nil {
		t.Fatalf("Tree: %v", err)
	}

	roof := got[1].Children[0].Issue
	if roof.ID != "roof" || roof.ParentID != "house" || roof.Path != ".capcom/issues/house/roof.md" ||
		roof.Title != "Roof" || roof.Category != store.CategoryTodo || roof.Priority != 2 {
		t.Errorf("roof = %+v", roof)
	}
}

// noteOutline renders nodes as one "<depth dots><id>" entry per node, depth first.
func noteOutline(nodes []store.NoteNode, depth int) []string {
	var lines []string
	for _, node := range nodes {
		lines = append(lines, strings.Repeat(".", depth)+node.Note.ID)
		lines = append(lines, noteOutline(node.Children, depth+1)...)
	}
	return lines
}

func TestKnowledgeTree_Options_ShowTheKnowledgeTree(t *testing.T) {
	root, handle := initStore(t)
	writeNode(t, root, ".capcom/knowledge/rules.md", noteFile("Rules", "", "Rules.\n"))
	writeNode(t, root, ".capcom/knowledge/rules/quiet.md", noteFile("Quiet", "", ""))
	writeNode(t, root, ".capcom/knowledge/rules/old.md", noteFile("Old", "retired: true\n", ""))
	writeNode(t, root, ".capcom/knowledge/aside.md", noteFile("Aside", "labels: [background]\n", ""))

	cases := []struct {
		name    string
		options store.KnowledgeTreeOptions
		want    []string
	}{
		{"default", store.KnowledgeTreeOptions{}, []string{"rules", ".quiet"}},
		{"retired included", store.KnowledgeTreeOptions{IsRetiredIncluded: true}, []string{"rules", ".old", ".quiet"}},
		{"background included", store.KnowledgeTreeOptions{IsBackgroundIncluded: true},
			[]string{"aside", "rules", ".quiet"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := handle.KnowledgeTree(context.Background(), tc.options)

			if err != nil {
				t.Fatalf("KnowledgeTree: %v", err)
			}
			if lines := noteOutline(got, 0); !slices.Equal(lines, tc.want) {
				t.Errorf("KnowledgeTree = %v, want %v", lines, tc.want)
			}
		})
	}
}

// writeDepStore writes trip → (flights, gone, flights again by alias) and flights → passport,
// so trip's walk holds a missing and a repeated dependency.
func writeDepStore(t *testing.T, root string) {
	t.Helper()
	writeNode(t, root, ".capcom/issues/trip.md", issueWith("Trip", 2, "deps: [flights, gone, fly]\n", ""))
	writeNode(t, root, ".capcom/issues/flights.md", issueWith("Flights", 2, "deps: [passport]\naliases: [fly]\n", ""))
	writeNode(t, root, ".capcom/issues/passport.md", issueWith("Passport", 2, "", ""))
}

// stepLine renders step as one ">" per depth, its id and its via, then " repeat", " missing" and
// " cut" marks.
func stepLine(step store.DepStep) string {
	line := strings.Repeat(">", step.Depth) + step.ID + " via " + step.Via
	if step.IsRepeat {
		line += " repeat"
	}
	if step.IsMissing {
		line += " missing"
	}
	if step.Cut > 0 {
		line += " cut"
	}
	return line
}

// stepLines renders every step of steps with stepLine.
func stepLines(steps []store.DepStep) []string {
	lines := make([]string, 0, len(steps))
	for _, step := range steps {
		lines = append(lines, stepLine(step))
	}
	return lines
}

func TestDeps_Depths_WalkTheDependencies(t *testing.T) {
	root, handle := initStore(t)
	writeDepStore(t, root)

	cases := []struct {
		name     string
		maxDepth int
		want     []string
	}{
		{"one level", 1, []string{">flights via trip cut", ">gone via trip missing", ">flights via trip repeat"}},
		{"every level", 0, []string{">flights via trip", ">>passport via flights", ">gone via trip missing",
			">flights via trip repeat"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := handle.Deps(context.Background(), "trip", tc.maxDepth)

			if err != nil {
				t.Fatalf("Deps: %v", err)
			}
			if lines := stepLines(got); !slices.Equal(lines, tc.want) {
				t.Errorf("Deps = %v, want %v", lines, tc.want)
			}
		})
	}
}

func TestDeps_Step_CarriesTheIssueReached(t *testing.T) {
	root, handle := initStore(t)
	writeDepStore(t, root)

	got, err := handle.Deps(context.Background(), "trip", 1)
	if err != nil {
		t.Fatalf("Deps: %v", err)
	}

	if got[0].Issue.ID != "flights" || got[0].Issue.Title != "Flights" || got[1].Issue.ID != "" {
		t.Errorf("Deps issues = %+v, %+v; want flights, then a missing step without one", got[0].Issue, got[1].Issue)
	}
}

func TestDependents_Depths_WalkTheDependents(t *testing.T) {
	root, handle := initStore(t)
	writeDepStore(t, root)

	cases := []struct {
		name     string
		maxDepth int
		want     []string
	}{
		{"one level", 1, []string{">flights via passport cut"}},
		{"every level", 0, []string{">flights via passport", ">>trip via flights"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := handle.Dependents(context.Background(), "passport", tc.maxDepth)

			if err != nil {
				t.Fatalf("Dependents: %v", err)
			}
			if lines := stepLines(got); !slices.Equal(lines, tc.want) {
				t.Errorf("Dependents = %v, want %v", lines, tc.want)
			}
		})
	}
}

func TestDepWalks_NameNothingAnswersTo_FailWithErrNotFound(t *testing.T) {
	_, handle := initStore(t)

	_, depsErr := handle.Deps(context.Background(), "nothing", 0)
	_, dependentsErr := handle.Dependents(context.Background(), "nothing", 0)

	if !errors.Is(depsErr, store.ErrNotFound) || !errors.Is(dependentsErr, store.ErrNotFound) {
		t.Errorf("Deps = %v, Dependents = %v; want ErrNotFound", depsErr, dependentsErr)
	}
}

// writeSearchStore writes an Issue and a Note whose bodies mention the harbour, and an Issue and
// a labelled Note that mention only the boat.
func writeSearchStore(t *testing.T, root string) {
	t.Helper()
	writeNode(t, root, ".capcom/issues/moor-boat.md",
		issueWith("Moor the boat", 2, "", "First line.\nTie up at the harbour.\n"))
	writeNode(t, root, ".capcom/issues/paint-boat.md", issueWith("Paint the boat", 2, "", ""))
	writeNode(t, root, ".capcom/knowledge/harbour-rules.md",
		noteFile("Harbour rules", "", "The harbour closes at dusk.\n"))
	writeNode(t, root, ".capcom/knowledge/boat-care.md", noteFile("Boat care", "labels: [sea]\n", "Oil the boat.\n"))
}

func TestSearch_EveryWord_FindsIssuesAndNotesWithExcerpts(t *testing.T) {
	root, handle := initStore(t)
	writeSearchStore(t, root)

	got, err := handle.Search(context.Background(), "harbour", store.SearchOptions{})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}

	if len(got.Issues) != 1 || got.Issues[0].Issue.ID != "moor-boat" || !got.IsEveryWordInIssues ||
		!slices.Equal(got.Issues[0].Excerpt, []string{"First line.", "Tie up at the harbour."}) {
		t.Errorf("Search Issues = %+v, every word %v", got.Issues, got.IsEveryWordInIssues)
	}
	if len(got.Notes) != 1 || got.Notes[0].Note.ID != "harbour-rules" || !got.IsEveryWordInNotes ||
		!slices.Equal(got.Notes[0].Excerpt, []string{"", "The harbour closes at dusk."}) {
		t.Errorf("Search Notes = %+v, every word %v", got.Notes, got.IsEveryWordInNotes)
	}
}

func TestSearch_NoFileHoldsEveryWord_FindsTheOnesHoldingSome(t *testing.T) {
	root, handle := initStore(t)
	writeSearchStore(t, root)

	got, err := handle.Search(context.Background(), "paint harbour", store.SearchOptions{})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}

	hits := make([]string, 0, len(got.Issues))
	for _, hit := range got.Issues {
		hits = append(hits, hit.Issue.ID)
	}
	slices.Sort(hits)
	if got.IsEveryWordInIssues || !slices.Equal(hits, []string{"moor-boat", "paint-boat"}) {
		t.Errorf("Search Issues = %v, every word %v; want both boats, some words", hits, got.IsEveryWordInIssues)
	}
}

func TestSearch_NoteLabels_NarrowTheNotesOnly(t *testing.T) {
	root, handle := initStore(t)
	writeSearchStore(t, root)

	got, err := handle.Search(context.Background(), "boat", store.SearchOptions{NoteLabels: []string{"sea"}})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}

	if len(got.Issues) != 2 || len(got.Notes) != 1 || got.Notes[0].Note.ID != "boat-care" {
		t.Errorf("Search = %+v, want both boat Issues and only boat-care", got)
	}
}

func TestSearch_BlankText_FindsNothing(t *testing.T) {
	root, handle := initStore(t)
	writeSearchStore(t, root)

	got, err := handle.Search(context.Background(), "  ", store.SearchOptions{})

	if err != nil || got.Issues != nil || got.Notes != nil {
		t.Errorf("Search(blank) = %+v, %v; want nothing", got, err)
	}
}

func TestListReads_ClosedHandle_FailWithErrClosed(t *testing.T) {
	_, handle := initStore(t)
	if err := handle.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	ctx := context.Background()

	calls := map[string]func() error{
		"Tree": func() error { _, err := handle.Tree(ctx, store.TreeOptions{}); return err },
		"KnowledgeTree": func() error {
			_, err := handle.KnowledgeTree(ctx, store.KnowledgeTreeOptions{})
			return err
		},
		"Ready":      func() error { _, err := handle.Ready(ctx, store.ReadyOptions{}); return err },
		"Next":       func() error { _, _, err := handle.Next(ctx, store.ReadyOptions{}); return err },
		"Deps":       func() error { _, err := handle.Deps(ctx, "any", 0); return err },
		"Dependents": func() error { _, err := handle.Dependents(ctx, "any", 0); return err },
		"Search":     func() error { _, err := handle.Search(ctx, "any", store.SearchOptions{}); return err },
	}
	for name, call := range calls {
		if err := call(); !errors.Is(err, store.ErrClosed) {
			t.Errorf("%s on a closed handle = %v, want ErrClosed", name, err)
		}
	}
}
