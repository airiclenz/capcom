package issue

import "github.com/airiclenz/capcom/internal/config"

// acceptanceHeading is the heading text of the section that says how to tell an issue is done.
const acceptanceHeading = "Acceptance"

// HasAcceptance reports whether body holds an Acceptance section: an ATX heading of any level
// whose text is Acceptance, matched case-insensitively and outside fenced code, exactly as
// Sections finds it, so it agrees with capcom show --section acceptance. An empty body holds none.
func HasAcceptance(body string) bool {
	_, err := Sections(body, []string{acceptanceHeading})
	return err == nil
}

// NeedsAcceptanceWarning reports whether issue is one capcom warns about for having no
// Acceptance section: its status is in no closed category of cfg, it is not standing, and its
// body holds no Acceptance section (HasAcceptance), an empty body included. A status cfg does not
// declare counts as open; Validate reports it. capcom check, create, update and apply all decide
// through it, so none of them restates the test.
func NeedsAcceptanceWarning(issue Issue, cfg config.Config) bool {
	if issue.IsStanding {
		return false
	}
	if category, _ := cfg.CategoryOf(issue.Status); category.IsClosed() {
		return false
	}
	return !HasAcceptance(issue.Body)
}
