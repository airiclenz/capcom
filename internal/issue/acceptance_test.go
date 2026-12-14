package issue_test

import (
	"testing"

	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/internal/issue"
)

func TestHasAcceptance_HeadingVariants_FoundAsSectionsFindsThem(t *testing.T) {
	cases := []struct {
		name string
		body string
		want bool
	}{
		{"level-two Acceptance heading", "Something is wrong.\n\n## Acceptance\n\n- it works\n", true},
		{"level-three lower-case heading", "Intro.\n\n### acceptance\n- it works\n", true},
		{"Rules heading instead", "Intro.\n\n## Rules\n\n- it works\n", false},
		{"heading only inside a fence", "Intro.\n\n```\n## Acceptance\n```\n", false},
		{"empty body", "", false},
	}
	for _, current := range cases {
		t.Run(current.name, func(t *testing.T) {
			got := issue.HasAcceptance(current.body)

			if got != current.want {
				t.Errorf("HasAcceptance(%q) = %v, want %v", current.body, got, current.want)
			}
		})
	}
}

func TestNeedsAcceptanceWarning_ByStatusStandingAndBody_WarnsOnlyOpenNonStandingWithout(t *testing.T) {
	const withAcceptance = "Intro.\n\n## Acceptance\n\n- it works\n"
	const withoutAcceptance = "Intro.\n\n## Rules\n\n- it works\n"
	cases := []struct {
		name    string
		subject issue.Issue
		want    bool
	}{
		{"open issue without Acceptance", issue.Issue{Status: "open", Body: withoutAcceptance}, true},
		{"open issue with an empty body", issue.Issue{Status: "open"}, true},
		{"doing issue without Acceptance", issue.Issue{Status: "active", Body: withoutAcceptance}, true},
		{"waiting issue without Acceptance", issue.Issue{Status: "parked", Body: withoutAcceptance}, true},
		{"open issue with Acceptance", issue.Issue{Status: "open", Body: withAcceptance}, false},
		{"standing issue without Acceptance", issue.Issue{Status: "open", IsStanding: true}, false},
		{"done issue without Acceptance", issue.Issue{Status: "done", Body: withoutAcceptance}, false},
		{"dropped issue without Acceptance", issue.Issue{Status: "dropped"}, false},
	}
	for _, current := range cases {
		t.Run(current.name, func(t *testing.T) {
			got := issue.NeedsAcceptanceWarning(current.subject, config.Default())

			if got != current.want {
				t.Errorf("NeedsAcceptanceWarning(%+v) = %v, want %v", current.subject, got, current.want)
			}
		})
	}
}
