package check

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/airiclenz/capcom/internal/issue"
)

// missingAcceptanceWarning is the warning for one open, non-standing issue whose body has no
// Acceptance section: its file relative to the working tree root, its id, and its id again for
// the command that adds the section.
const missingAcceptanceWarning = "%s: issue %s has no ## Acceptance section: add one with " +
	"capcom update %s --body-append <text>"

// acceptanceWarnings returns one warning for every issue of entries that issue.NeedsAcceptanceWarning
// picks, naming its file and the command that adds an Acceptance section, ordered by path. A file
// that does not parse gives none: it is a problem already. entries are the issues the issue check
// parsed, so the warnings cost no second read of the issue tree.
func (c *checker) acceptanceWarnings(entries []parsedIssue) []string {
	var picked []parsedIssue
	for _, entry := range entries {
		if entry.isParsed && issue.NeedsAcceptanceWarning(entry.issue, c.store.Config) {
			picked = append(picked, entry)
		}
	}
	if len(picked) == 0 {
		return nil
	}
	slices.SortFunc(picked, func(a, b parsedIssue) int { return cmp.Compare(a.node.Path, b.node.Path) })
	warnings := make([]string, 0, len(picked))
	for _, entry := range picked {
		id := entry.node.ID
		warnings = append(warnings, fmt.Sprintf(missingAcceptanceWarning, c.store.Relative(entry.node.Path), id, id))
	}
	return warnings
}
