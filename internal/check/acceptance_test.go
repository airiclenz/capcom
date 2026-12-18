package check_test

import (
	"reflect"
	"strconv"
	"testing"

	"github.com/airiclenz/capcom/internal/check"
	"github.com/airiclenz/capcom/internal/config"
)

// runCheckWithWarnings opens the store in root, runs check on it with its warnings and fails the
// test on error.
func runCheckWithWarnings(t *testing.T, root string) ([]check.Problem, []string) {
	t.Helper()
	result, err := check.RunWithWarnings(openStore(t, root))
	if err != nil {
		t.Fatalf("RunWithWarnings: %v", err)
	}
	return result.Problems, result.Warnings
}

const (
	// acceptanceBody is an issue body with an Acceptance section.
	acceptanceBody = "Something is wrong.\n\n## Acceptance\n\n- it works\n"
	// rulesBody is an issue body with a Rules section in place of an Acceptance section.
	rulesBody = "Something is wrong.\n\n## Rules\n\n- it works\n"
)

func TestRunWithWarnings_IssuesWithoutAcceptance_WarnsForOpenNonStandingOnesInPathOrder(t *testing.T) {
	root := newRepo(t)
	// The last format before closed issues moved apart: standing is allowed and the closed issue
	// still sits under .capcom/issues/.
	writeFiles(t, root, map[string]string{
		".capcom/config.yaml":                "format: " + strconv.Itoa(config.FormatClosedDir-1) + "\n",
		issues + "with-acceptance.md":        issueFile("") + acceptanceBody,
		issues + "rules-instead.md":          issueFile("") + rulesBody,
		issues + "empty-body.md":             issueFile(""),
		issues + "grouping.md":               issueFile("standing: true\n") + rulesBody,
		issues + "finished.md":               doneIssueFile("") + rulesBody,
		issues + "grouping/child-without.md": issueFile(""),
	})

	problems, warnings := runCheckWithWarnings(t, root)

	if len(problems) != 0 {
		t.Fatalf("problems = %v, want none", problems)
	}
	want := []string{
		".capcom/issues/empty-body.md: issue empty-body has no ## Acceptance section: " +
			"add one with capcom update empty-body --body-append <text>",
		".capcom/issues/grouping/child-without.md: issue child-without has no ## Acceptance section: " +
			"add one with capcom update child-without --body-append <text>",
		".capcom/issues/rules-instead.md: issue rules-instead has no ## Acceptance section: " +
			"add one with capcom update rules-instead --body-append <text>",
	}
	if !reflect.DeepEqual(warnings, want) {
		t.Errorf("warnings =\n%q\nwant\n%q", warnings, want)
	}
}

func TestRunWithWarnings_EveryIssueHasAcceptance_WarnsNothing(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{
		issues + "with-acceptance.md": issueFile("") + acceptanceBody,
	})

	_, warnings := runCheckWithWarnings(t, root)

	if warnings != nil {
		t.Errorf("warnings = %q, want nil", warnings)
	}
}

func TestRunWithWarnings_UnparsedIssue_GivesAProblemAndNoWarning(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{
		issues + "broken.md": "no frontmatter at all\n",
	})

	problems, warnings := runCheckWithWarnings(t, root)

	if len(problems) == 0 {
		t.Errorf("problems = none, want the parse problem")
	}
	if warnings != nil {
		t.Errorf("warnings = %q, want nil", warnings)
	}
}

func TestRun_IssueWithoutAcceptance_ReportsNoProblem(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{
		issues + "rules-instead.md": issueFile("") + rulesBody,
	})

	problems := runCheck(t, root)

	if len(problems) != 0 {
		t.Errorf("problems = %v, want none", problems)
	}
}
