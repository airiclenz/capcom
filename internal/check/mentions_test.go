package check_test

import (
	"reflect"
	"strconv"
	"testing"

	"github.com/airiclenz/capcom/internal/check"
	"github.com/airiclenz/capcom/internal/config"
)

// runMentionWarnings opens the store in root, lists its mention warnings and fails the test on
// error.
func runMentionWarnings(t *testing.T, root string) []string {
	t.Helper()
	warnings, err := check.MentionWarnings(openStore(t, root))
	if err != nil {
		t.Fatalf("MentionWarnings: %v", err)
	}
	return warnings
}

// mentionBody is an issue or Note body that names token in backticks on its third line: file line
// 10 of an issueFile("") issue, whose frontmatter ends on line 7.
func mentionBody(token string) string {
	return "Some text.\n\nSee `" + token + "` for the decision.\n"
}

// desktopNote is the store path of the Note the near misses are near.
const desktopNote = knowledge + "d2-desktop-first.md"

func TestMentionWarnings_NearMissInOpenIssue_WarnsWithLineAndClosest(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{
		desktopNote:            noteFile(""),
		issues + "misspelt.md": issueFile("") + mentionBody("d2-desktop-frst"),
	})

	warnings := runMentionWarnings(t, root)

	want := []string{".capcom/issues/misspelt.md:10: `d2-desktop-frst` names no issue or Note; closest: d2-desktop-first"}
	if !reflect.DeepEqual(warnings, want) {
		t.Errorf("warnings =\n%q\nwant\n%q", warnings, want)
	}
}

func TestMentionWarnings_NearMissesInIssuesAndNotes_WarnsInPathThenLineOrder(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{
		desktopNote:             noteFile(""),
		issues + "fix-login.md": issueFile("") + mentionBody("fix-logn"),
		issues + "zebra.md": issueFile("") +
			"First `d2-desktop-frst` and `fix-logim`.\nThen `d2-dsktop-first`, `d2-desktop-frst` again.\n",
		knowledge + "aside.md": noteFile("") + mentionBody("d2-desktop-firsts"),
	})

	warnings := runMentionWarnings(t, root)

	want := []string{
		".capcom/issues/fix-login.md:10: `fix-logn` names no issue or Note; closest: fix-login",
		".capcom/issues/zebra.md:8: `d2-desktop-frst` names no issue or Note; closest: d2-desktop-first",
		".capcom/issues/zebra.md:8: `fix-logim` names no issue or Note; closest: fix-login",
		".capcom/issues/zebra.md:9: `d2-dsktop-first` names no issue or Note; closest: d2-desktop-first",
		".capcom/issues/zebra.md:9: `d2-desktop-frst` names no issue or Note; closest: d2-desktop-first",
		".capcom/knowledge/aside.md:6: `d2-desktop-firsts` names no issue or Note; closest: d2-desktop-first",
	}
	if !reflect.DeepEqual(warnings, want) {
		t.Errorf("warnings =\n%q\nwant\n%q", warnings, want)
	}
}

func TestMentionWarnings_NoNearMiss_WarnsNothing(t *testing.T) {
	formatSix := "format: " + strconv.Itoa(config.FormatClosedDir-1) + "\n"
	// Every valid name below lies within two edits of the Note d2-desktop-first, so only its
	// being a name keeps it from a warning.
	tests := []struct {
		name  string
		files map[string]string
	}{
		{"a valid id", map[string]string{
			issues + "valid.md": issueFile("") + mentionBody("d2-desktop-first"),
		}},
		{"a valid Alias", map[string]string{
			knowledge + "renamed.md": noteFile("aliases: [d2-desktop-fist]\n"),
			issues + "valid.md":      issueFile("") + mentionBody("d2-desktop-fist"),
		}},
		{"a closed issue's id", map[string]string{
			".capcom/config.yaml":               closedRootConfig,
			issuesClosed + "d2-desktop-firs.md": doneIssueFile(""),
			issues + "valid.md":                 issueFile("") + mentionBody("d2-desktop-firs"),
		}},
		{"an ordinary hyphenated word far from every id", map[string]string{
			issues + "valid.md": issueFile("") + mentionBody("tag-on-version-bump"),
		}},
		{"an id that differs in its digits alone", map[string]string{
			knowledge + "adr-0016.md": noteFile(""),
			issues + "valid.md":       issueFile("") + mentionBody("adr-0076"),
		}},
		{"a single word", map[string]string{
			knowledge + "desktop.md": noteFile(""),
			issues + "valid.md":      issueFile("") + mentionBody("desktp"),
		}},
		{"a span whose whole text is no id", map[string]string{
			issues + "valid.md": issueFile("") + "Run `capcom show d2-desktop-frst` and ``a `d2-desktop-frst` b``.\n",
		}},
		{"a near miss inside a fenced block", map[string]string{
			issues + "valid.md": issueFile("") + "Before.\n\n```\n" + mentionBody("d2-desktop-frst") + "```\n",
		}},
		{"a near miss in a closed issue", map[string]string{
			".capcom/config.yaml":        closedRootConfig,
			issuesClosed + "finished.md": doneIssueFile("") + mentionBody("d2-desktop-frst"),
		}},
		{"a near miss in a done issue under .capcom/issues/ on a format 6 store", map[string]string{
			".capcom/config.yaml":  formatSix,
			issues + "finished.md": doneIssueFile("") + mentionBody("d2-desktop-frst"),
		}},
		{"a near miss in a file that does not parse", map[string]string{
			issues + "broken.md": "no frontmatter at all\n" + mentionBody("d2-desktop-frst"),
		}},
		{"the id of a file that does not parse", map[string]string{
			issues + "d2-desktop-firsts.md": "no frontmatter at all\n",
			issues + "valid.md":             issueFile("") + mentionBody("d2-desktop-firsts"),
		}},
		{"a raw Alias of a file that does not parse", map[string]string{
			issues + "broken.md": "---\naliases: [d2-desktop-frist]\ntitle: [unclosed\n---\n",
			issues + "valid.md":  issueFile("") + mentionBody("d2-desktop-frist"),
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := newRepo(t)
			tt.files[desktopNote] = noteFile("")
			writeFiles(t, root, tt.files)

			warnings := runMentionWarnings(t, root)

			if warnings != nil {
				t.Errorf("warnings = %q, want nil", warnings)
			}
		})
	}
}

func TestRun_NearMiss_ReportsNoProblem(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{
		desktopNote:            noteFile(""),
		issues + "misspelt.md": issueFile("") + mentionBody("d2-desktop-frst"),
	})

	problems := runCheck(t, root)

	if len(problems) != 0 {
		t.Errorf("problems = %v, want none", problems)
	}
}
