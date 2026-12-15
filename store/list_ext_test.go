package store_test

import (
	"context"
	"maps"
	"testing"

	"github.com/airiclenz/capcom/store"
)

// extLines is the ext map writeExtStore gives an Issue, as frontmatter lines.
const extLines = "ext:\n  due: 2026-12-24\n  note: \"\"\n  order: \"0042\"\n"

// wantExt is the map extLines holds.
func wantExt() map[string]string {
	return map[string]string{"due": "2026-12-24", "note": "", "order": "0042"}
}

// writeExtStore writes party → (cake, drinks) and cake and drinks → shop, so a walk from either
// end reaches one Issue twice. shop and party carry the ext map of extLines, cake and drinks none.
func writeExtStore(t *testing.T, root string) {
	t.Helper()
	writeNode(t, root, ".capcom/issues/party.md", issueWith("Party", 2, "deps: [cake, drinks]\n"+extLines, ""))
	writeNode(t, root, ".capcom/issues/cake.md", issueWith("Cake", 2, "deps: [shop]\n", ""))
	writeNode(t, root, ".capcom/issues/drinks.md", issueWith("Drinks", 2, "deps: [shop]\n", ""))
	writeNode(t, root, ".capcom/issues/shop.md", issueWith("Shop", 2, extLines, ""))
}

// extListings are the calls that return IssueSummary values, each flattened to the summaries it
// returns for the store writeExtStore writes, with the ids it must list at least once.
var extListings = []struct {
	name string
	ids  []string
	list func(ctx context.Context, handle *store.Store) ([]store.IssueSummary, error)
}{
	{"tree", []string{"cake", "drinks", "party", "shop"},
		func(ctx context.Context, handle *store.Store) ([]store.IssueSummary, error) {
			nodes, err := handle.Tree(ctx, store.TreeOptions{})
			var listed []store.IssueSummary
			for _, node := range nodes {
				listed = append(listed, node.Issue)
			}
			return listed, err
		}},
	{"ready", []string{"cake", "drinks", "party", "shop"},
		func(ctx context.Context, handle *store.Store) ([]store.IssueSummary, error) {
			items, err := handle.Ready(ctx, store.ReadyOptions{IsNotReadyIncluded: true})
			var listed []store.IssueSummary
			for _, item := range items {
				listed = append(listed, item.Issue)
			}
			return listed, err
		}},
	{"search", []string{"cake", "party"},
		func(ctx context.Context, handle *store.Store) ([]store.IssueSummary, error) {
			found, err := handle.Search(ctx, "party cake", store.SearchOptions{})
			var listed []store.IssueSummary
			for _, hit := range found.Issues {
				listed = append(listed, hit.Issue)
			}
			return listed, err
		}},
	{"deps", []string{"cake", "drinks", "shop"},
		func(ctx context.Context, handle *store.Store) ([]store.IssueSummary, error) {
			return stepIssues(handle.Deps(ctx, "party", 0))
		}},
	{"dependents", []string{"cake", "drinks", "party"},
		func(ctx context.Context, handle *store.Store) ([]store.IssueSummary, error) {
			return stepIssues(handle.Dependents(ctx, "shop", 0))
		}},
}

// stepIssues returns the Issue of each of steps, and err as it is.
func stepIssues(steps []store.DepStep, err error) ([]store.IssueSummary, error) {
	listed := make([]store.IssueSummary, 0, len(steps))
	for _, step := range steps {
		listed = append(listed, step.Issue)
	}
	return listed, err
}

func TestListings_IssuesWithAndWithoutExt_FillTheMap(t *testing.T) {
	root, handle := initStore(t)
	writeExtStore(t, root)
	hasExt := map[string]bool{"party": true, "shop": true}

	for _, tc := range extListings {
		t.Run(tc.name, func(t *testing.T) {
			listed, err := tc.list(context.Background(), handle)

			if err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			seen := map[string]bool{}
			for _, summary := range listed {
				seen[summary.ID] = true
				if hasExt[summary.ID] && !maps.Equal(summary.Ext, wantExt()) {
					t.Errorf("%s Ext = %v, want %v", summary.ID, summary.Ext, wantExt())
				}
				if !hasExt[summary.ID] && summary.Ext != nil {
					t.Errorf("%s Ext = %#v, want nil", summary.ID, summary.Ext)
				}
			}
			for _, id := range tc.ids {
				if !seen[id] {
					t.Errorf("%s does not list %s", tc.name, id)
				}
			}
		})
	}
}

// A walk gives one index entry to every step that reaches its Issue, so a step that repeats
// another is where a shared map would show.
func TestListings_ExtChangedByTheCaller_ChangesNoOtherValue(t *testing.T) {
	root, handle := initStore(t)
	writeExtStore(t, root)

	for _, tc := range extListings {
		t.Run(tc.name, func(t *testing.T) {
			listed, err := tc.list(context.Background(), handle)
			if err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}

			isChanged := false
			for _, summary := range listed {
				if summary.Ext == nil {
					continue
				}
				if !maps.Equal(summary.Ext, wantExt()) {
					t.Errorf("%s Ext = %v after another value's map changed, want %v", summary.ID, summary.Ext, wantExt())
				}
				summary.Ext["due"] = "changed"
				isChanged = true
			}

			if !isChanged {
				t.Fatalf("%s returns no Issue with an ext map", tc.name)
			}
			again, err := tc.list(context.Background(), handle)
			if err != nil {
				t.Fatalf("%s again: %v", tc.name, err)
			}
			for _, summary := range again {
				if summary.Ext != nil && !maps.Equal(summary.Ext, wantExt()) {
					t.Errorf("%s Ext = %v in the next listing, want %v", summary.ID, summary.Ext, wantExt())
				}
			}
		})
	}
}

func TestTree_ExtWritten_IsInTheNextListing(t *testing.T) {
	_, handle := initStore(t)
	mustCreate(t, handle, store.NewIssue{ID: "pay-rent", Title: "Pay the rent", Ext: map[string]string{"due": "2026-12-31"}})
	steps := []struct {
		name   string
		change store.IssueUpdate
		want   map[string]string
	}{
		{"created", store.IssueUpdate{}, map[string]string{"due": "2026-12-31"}},
		{"set", store.IssueUpdate{SetExt: map[string]string{"due": "2027-01-31", "start": "2027-01-01"}},
			map[string]string{"due": "2027-01-31", "start": "2027-01-01"}},
		{"unset one", store.IssueUpdate{UnsetExt: []string{"start"}}, map[string]string{"due": "2027-01-31"}},
		{"unset the last", store.IssueUpdate{UnsetExt: []string{"due"}}, nil},
	}
	for _, step := range steps {
		if len(step.change.SetExt)+len(step.change.UnsetExt) > 0 {
			if _, err := handle.Update(context.Background(), "pay-rent", step.change); err != nil {
				t.Fatalf("%s: Update: %v", step.name, err)
			}
		}

		nodes, err := handle.Tree(context.Background(), store.TreeOptions{})

		if err != nil || len(nodes) != 1 {
			t.Fatalf("%s: Tree = %+v, %v; want one Issue", step.name, nodes, err)
		}
		if got := nodes[0].Issue.Ext; !maps.Equal(got, step.want) || (got == nil) != (step.want == nil) {
			t.Errorf("%s: Ext = %#v, want %#v", step.name, got, step.want)
		}
	}
}
