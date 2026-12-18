package check_test

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/airiclenz/capcom/internal/check"
	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/internal/diagnose"
	"github.com/airiclenz/capcom/internal/nodefile"
	"github.com/airiclenz/capcom/internal/store"
)

// newRepo creates a git repository holding an empty store in a temp dir and returns its root. It
// isolates git from user and system configuration (ADR 0007), so tests do not call t.Parallel.
func newRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(root))
	if output, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, output)
	}
	if err := os.MkdirAll(filepath.Join(root, ".capcom", "issues"), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	return root
}

// writeFiles writes each file, named by a slash path relative to root, creating its directories.
func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
	}
}

// issueFile is a valid open issue whose frontmatter ends with extra, from line 7 on.
func issueFile(extra string) string {
	return "---\ntitle: Some issue\nstatus: open\ntype: task\npriority: 2\n" +
		"created: 2026-10-11T09:00:00Z\n" + extra + "---\n"
}

// Store paths of the fixtures, relative to the working tree root.
const (
	issues    = ".capcom/issues/"
	knowledge = ".capcom/knowledge/"
)

// runCheck opens the store in root, runs check on it and fails the test on error.
func runCheck(t *testing.T, root string) []check.Problem {
	t.Helper()
	opened, err := store.Open(root)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	problems, err := check.Run(opened)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return problems
}

// locations renders each problem as "path:line:code", and fails the test on an empty message.
func locations(t *testing.T, problems []check.Problem) []string {
	t.Helper()
	result := make([]string, 0, len(problems))
	for _, problem := range problems {
		if problem.Message == "" {
			t.Errorf("problem %+v has no message", problem)
		}
		result = append(result, problem.Path+":"+strconv.Itoa(problem.Line)+":"+string(problem.Code))
	}
	return result
}

func TestRun_CleanStore_ReportsNothing(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{
		issues + "login-flow.md": issueFile(
			"deps: [apogee-kk0.4]\nplan: 2026-10-01 - 00 - login-plan\n",
		),
		issues + "login-flow/session-timeout.md": issueFile("aliases: [apogee-kk0.4]\n"),
		issues + "old-idea.md": "---\ntitle: Old idea\nstatus: dropped\ntype: task\npriority: 2\n" +
			"created: 2026-10-11T09:00:00Z\nclosed: 2026-10-12T09:00:00Z\nreason: shelved\n---\n",
		knowledge + "testing-rules.md":                        "---\ntitle: Testing rules\nrefs: [go.mod, go.mod#module]\n---\n",
		"docs/plans/archived/2026-10-01 - 00 - login-plan.md": "# Login plan\n",
		"go.mod": "module example\n",
	})

	problems := runCheck(t, root)

	if len(problems) != 0 {
		t.Fatalf("problems = %v, want none", problems)
	}
}

func TestRun_OneFixturePerProblemClass_ReportsPathLineAndCode(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		want  string
		// alsoWant are the locations the fixture reports after want, for a class reported once
		// per file.
		alsoWant []string
	}{
		{
			name:  "unknown issue key",
			files: map[string]string{issues + "login-flow.md": issueFile("estimate: 3\n")},
			want:  issues + "login-flow.md:7:" + string(diagnose.Frontmatter),
		},
		{
			name: "undeclared status",
			files: map[string]string{issues + "login-flow.md": strings.Replace(
				issueFile(""), "status: open", "status: wip", 1,
			)},
			want: issues + "login-flow.md:3:" + string(diagnose.Field),
		},
		{
			name: "undeclared type",
			files: map[string]string{issues + "login-flow.md": strings.Replace(
				issueFile(""), "type: task", "type: epic", 1,
			)},
			want: issues + "login-flow.md:4:" + string(diagnose.Field),
		},
		{
			name:  "malformed id",
			files: map[string]string{issues + "Login_Flow.md": issueFile("")},
			want:  issues + "Login_Flow.md:0:" + string(diagnose.InvalidID),
		},
		{
			name:  "orphan directory",
			files: map[string]string{issues + "login-flow/session-timeout.md": issueFile("")},
			want:  issues + "login-flow:0:" + string(diagnose.OrphanDirectory),
		},
		{
			name: "duplicate id",
			files: map[string]string{
				issues + "login-flow.md":                 issueFile(""),
				issues + "login-flow/session-timeout.md": issueFile(""),
				issues + "export-csv.md":                 issueFile(""),
				issues + "export-csv/session-timeout.md": issueFile(""),
			},
			want:     issues + "export-csv/session-timeout.md:0:" + string(diagnose.Duplicate),
			alsoWant: []string{issues + "login-flow/session-timeout.md:0:" + string(diagnose.Duplicate)},
		},
		{
			name: "duplicate alias",
			files: map[string]string{
				issues + "login-flow.md": issueFile("aliases: [apogee-qi3]\n"),
				issues + "export-csv.md": issueFile("aliases: [apogee-qi3]\n"),
			},
			want: issues + "login-flow.md:7:" + string(diagnose.Duplicate),
		},
		{
			name:  "dep resolving to nothing",
			files: map[string]string{issues + "login-flow.md": issueFile("labels: [auth]\ndeps: [no-such-issue]\n")},
			want:  issues + "login-flow.md:8:" + string(diagnose.MissingDep),
		},
		{
			name: "related resolving to nothing",
			files: map[string]string{
				".capcom/config.yaml":    "format: 2\n",
				issues + "login-flow.md": issueFile("labels: [auth]\nrelated: [no-such-issue]\n"),
			},
			want: issues + "login-flow.md:8:" + string(diagnose.MissingRelated),
		},
		{
			name: "related naming the issue itself",
			files: map[string]string{
				".capcom/config.yaml":    "format: 2\n",
				issues + "login-flow.md": issueFile("related: [login-flow]\n"),
			},
			want: issues + "login-flow.md:7:" + string(diagnose.Field),
		},
		{
			name: "related naming the issue itself by its alias",
			files: map[string]string{
				".capcom/config.yaml":    "format: 2\n",
				issues + "login-flow.md": issueFile("aliases: [old-flow]\nrelated: [old-flow]\n"),
			},
			want: issues + "login-flow.md:8:" + string(diagnose.Field),
		},
		{
			name: "closed without closed",
			files: map[string]string{issues + "login-flow.md": strings.Replace(
				issueFile("reason: finished\n"), "status: open", "status: done", 1,
			)},
			want: issues + "login-flow.md:3:" + string(diagnose.Field),
		},
		{
			name:  "plan in no plans dir",
			files: map[string]string{issues + "login-flow.md": issueFile("plan: 2026-10-01 - 00 - nowhere\n")},
			want:  issues + "login-flow.md:7:" + string(diagnose.MissingPlan),
		},
		{
			name:  "note with an unknown key",
			files: map[string]string{knowledge + "testing-rules.md": "---\ntitle: Testing rules\nowner: me\n---\n"},
			want:  knowledge + "testing-rules.md:3:" + string(diagnose.Frontmatter),
		},
		{
			name:  "note without a title",
			files: map[string]string{knowledge + "testing-rules.md": "---\nlabels: [invariant]\n---\n"},
			want:  knowledge + "testing-rules.md:0:" + string(diagnose.Field),
		},
		{
			name:  "broken note ref",
			files: map[string]string{knowledge + "testing-rules.md": "---\ntitle: Testing rules\nrefs:\n  - no/such/file.go\n---\n"},
			want:  knowledge + "testing-rules.md:4:" + string(diagnose.BrokenRef),
		},
		{
			name: "superseded-by resolving to nothing",
			files: map[string]string{
				".capcom/config.yaml":     "format: 3\n",
				knowledge + "old-flow.md": "---\ntitle: Old flow\nlabels: [flow]\nsuperseded-by: [no-such-note]\n---\n",
			},
			want: knowledge + "old-flow.md:4:" + string(diagnose.MissingSupersededBy),
		},
		{
			name: "retired false in a format-2 store",
			files: map[string]string{
				".capcom/config.yaml":     "format: 2\n",
				knowledge + "old-flow.md": "---\ntitle: Old flow\nretired: false\n---\n",
			},
			want: knowledge + "old-flow.md:3:" + string(diagnose.FormatTooOld),
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			root := newRepo(t)
			writeFiles(t, root, testCase.files)

			problems := runCheck(t, root)

			got := locations(t, problems)
			if want := append([]string{testCase.want}, testCase.alsoWant...); !reflect.DeepEqual(got, want) {
				t.Errorf("problems = %v, want %v", problems, want)
			}
		})
	}
}

func TestConfigProblems_UnusableConfig_ReportsTheOneConfigProblem(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{
		".capcom/config.yaml":    "types: [task]\nbogus: 1\n",
		issues + "login-flow.md": issueFile("estimate: 3\n"),
	})
	_, err := store.Open(root)

	problems := check.ConfigProblems(err)

	want := []string{".capcom/config.yaml:2:" + string(diagnose.Config)}
	if got := locations(t, problems); !reflect.DeepEqual(got, want) {
		t.Errorf("problems = %v, want %v", problems, want)
	}
}

func TestConfigProblems_OtherOpenFailure_ReportsNothing(t *testing.T) {
	root := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(root))
	if output, err := exec.Command("git", "init", "-q", root).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, output)
	}
	_, err := store.Open(root)
	if err == nil {
		t.Fatal("Open succeeded without a store")
	}

	if problems := check.ConfigProblems(err); problems != nil {
		t.Errorf("problems = %v, want nil", problems)
	}
}

func TestRun_RetiredSubtree_SkipsRefChecksButStillValidatesFields(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{
		".capcom/config.yaml": "format: 3\n",
		knowledge + "old-flow.md": "---\ntitle: Old flow\nretired: true\n" +
			"superseded-by: [old-flow]\nrefs: [no/such/file.go]\n---\n",
		knowledge + "old-flow/step-one.md": "---\ntitle: Step one\nrefs: [no/such/file.go]\n---\n",
		knowledge + "live-flow.md":         "---\ntitle: Live flow\nrefs: [no/such/file.go]\n---\n",
	})

	problems := runCheck(t, root)

	got := locations(t, problems)
	want := []string{
		knowledge + "live-flow.md:3:" + string(diagnose.BrokenRef),
		knowledge + "old-flow.md:4:" + string(diagnose.Field),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("problems = %v, want %v", problems, want)
	}
}

func TestRun_UnsharedRefs_ReportedEvenWhenTheFileExists(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{
		".capcom/config.yaml": "format: 3\n",
		".gitignore":          "*.log\n",
		"build.log":           "ignored\n",
		"kept.log":            "tracked although ignored\n",
		knowledge + "lock-notes.md": "---\ntitle: Lock notes\nrefs:\n" +
			"  - .git/HEAD\n  - build.log\n  - kept.log\n  - .gitignore\n---\n",
		knowledge + "old-locks.md":          "---\ntitle: Old locks\nretired: true\nrefs: [.git/HEAD]\n---\n",
		knowledge + "old-locks/step-one.md": "---\ntitle: Step one\nrefs: [build.log]\n---\n",
	})
	if output, err := exec.Command("git", "-C", root, "add", "-f", "kept.log").CombinedOutput(); err != nil {
		t.Fatalf("git add: %v\n%s", err, output)
	}

	problems := runCheck(t, root)

	got := locations(t, problems)
	want := []string{
		knowledge + "lock-notes.md:4:" + string(diagnose.UnsharedRef),
		knowledge + "lock-notes.md:5:" + string(diagnose.UnsharedRef),
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("problems = %v, want %v", problems, want)
	}
	if !strings.Contains(problems[0].Message, `ref ".git/HEAD"`) || !strings.Contains(problems[1].Message, `ref "build.log"`) {
		t.Errorf("messages = %q, %q; want each to name its ref", problems[0].Message, problems[1].Message)
	}
}

func TestRun_RelatedNamingAnAlias_ReportsNothing(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{
		".capcom/config.yaml":         "format: 2\n",
		issues + "login-flow.md":      issueFile("related: [apogee-kk0.4]\n"),
		issues + "session-timeout.md": issueFile("aliases: [apogee-kk0.4]\n"),
	})

	problems := runCheck(t, root)

	if len(problems) != 0 {
		t.Fatalf("problems = %v, want none", problems)
	}
}

// standingConfig declares the first store format that holds the standing key, so a standing
// fixture reports no format-too-old problem.
var standingConfig = "format: " + strconv.Itoa(config.FormatStanding) + "\n"

func TestRun_StandingIssueClosedOrDoing_ReportsStandingAtTheStandingLine(t *testing.T) {
	cases := []struct {
		name   string
		status string
		extra  string
		line   int
	}{
		{
			name:   "closed",
			status: "done",
			extra:  "closed: 2026-10-12T09:00:00Z\nreason: finished\nstanding: true\n",
			line:   9,
		},
		{name: "doing", status: "active", extra: "labels: [area]\nstanding: true\n", line: 8},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			root := newRepo(t)
			writeFiles(t, root, map[string]string{
				".capcom/config.yaml": standingConfig,
				issues + "login-flow.md": strings.Replace(
					issueFile(testCase.extra), "status: open", "status: "+testCase.status, 1,
				),
			})

			problems := runCheck(t, root)

			got := locations(t, problems)
			location := issues + "login-flow.md:" + strconv.Itoa(testCase.line) + ":"
			want := []string{location + string(diagnose.Standing)}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("problems = %v, want %v", problems, want)
			}
			quoted := strconv.Quote(testCase.status)
			if !strings.Contains(problems[0].Message, quoted) {
				t.Errorf("message = %q, want it to name the status %s", problems[0].Message, quoted)
			}
		})
	}
}

func TestRun_StandingIssueTodoOrWaiting_ReportsNothing(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{
		".capcom/config.yaml":    standingConfig,
		issues + "login-flow.md": issueFile("standing: true\n"),
		issues + "export-csv.md": strings.Replace(
			issueFile("standing: true\n"), "status: open", "status: parked", 1,
		),
	})

	problems := runCheck(t, root)

	if len(problems) != 0 {
		t.Fatalf("problems = %v, want none", problems)
	}
}

func TestRun_RelatedBelowFormatTwo_ReportsFormatTooOldAtTheRelatedLine(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
	}{
		{name: "no config", files: map[string]string{}},
		{
			name:  "keyless config",
			files: map[string]string{".capcom/config.yaml": "types: [bug, feature, task, chore]\n"},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			root := newRepo(t)
			writeFiles(t, root, testCase.files)
			writeFiles(t, root, map[string]string{
				issues + "login-flow.md":      issueFile("labels: [auth]\nrelated: [session-timeout]\n"),
				issues + "quiet-flow.md":      issueFile("related: []\n"),
				issues + "session-timeout.md": issueFile(""),
			})

			problems := runCheck(t, root)

			var got []string
			for _, problem := range problems {
				got = append(got, string(problem.Code)+" "+problem.String())
			}
			const advice = ": ask the user before raising it for everyone: capcom upgrade --format 2"
			want := []string{
				string(diagnose.FormatTooOld) + " " + issues +
					"login-flow.md:8: related needs store format 2, but the store declares format 1" + advice,
				string(diagnose.FormatTooOld) + " " + issues +
					"quiet-flow.md:7: related needs store format 2, but the store declares format 1" + advice,
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("problems = %q\nwant %q", got, want)
			}
		})
	}
}

func TestRun_SupersessionKeysWithoutConfig_ReportFormatTooOldAtEachKey(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{
		knowledge + "old-flow.md":  "---\ntitle: Old flow\nretired: true\nsuperseded-by: [new-flow]\n---\n",
		knowledge + "new-flow.md":  "---\ntitle: New flow\n---\n",
		knowledge + "live-flow.md": "---\ntitle: Live flow\nsuperseded-by: []\n---\n",
		knowledge + "kept-flow.md": "---\ntitle: Kept flow\nretired: false\n---\n",
	})

	problems := runCheck(t, root)

	var got []string
	for _, problem := range problems {
		got = append(got, string(problem.Code)+" "+problem.String())
	}
	const advice = ": ask the user before raising it for everyone: capcom upgrade --format 3"
	want := []string{
		string(diagnose.FormatTooOld) + " " + knowledge +
			"kept-flow.md:3: retired needs store format 3, but the store declares format 1" + advice,
		string(diagnose.FormatTooOld) + " " + knowledge +
			"live-flow.md:3: superseded-by needs store format 3, but the store declares format 1" + advice,
		string(diagnose.FormatTooOld) + " " + knowledge +
			"old-flow.md:3: retired needs store format 3, but the store declares format 1" + advice,
		string(diagnose.FormatTooOld) + " " + knowledge +
			"old-flow.md:4: superseded-by needs store format 3, but the store declares format 1" + advice,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("problems = %q\nwant %q", got, want)
	}
}

func TestRun_SupersededByNamingAnAlias_ReportsNothing(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{
		".capcom/config.yaml":     "format: 3\n",
		knowledge + "old-flow.md": "---\ntitle: Old flow\nretired: true\nsuperseded-by: [adr-0010]\n---\n",
		knowledge + "new-flow.md": "---\ntitle: New flow\naliases: [adr-0010]\n---\n",
	})

	problems := runCheck(t, root)

	if len(problems) != 0 {
		t.Fatalf("problems = %v, want none", problems)
	}
}

func TestRun_SupersededByNamingOnlyAnIDPrefix_ReportsMissingSupersededBy(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{
		".capcom/config.yaml":     "format: 3\n",
		knowledge + "old-flow.md": "---\ntitle: Old flow\nsuperseded-by:\n  - new\n---\n",
		knowledge + "new-flow.md": "---\ntitle: New flow\n---\n",
	})

	problems := runCheck(t, root)

	got := locations(t, problems)
	want := []string{knowledge + "old-flow.md:4:" + string(diagnose.MissingSupersededBy)}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("problems = %v, want %v", problems, want)
	}
}

func TestRun_SupersededByResolvingToNothing_NamesNoNote(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{
		".capcom/config.yaml":     "format: 3\n",
		knowledge + "old-flow.md": "---\ntitle: Old flow\nsuperseded-by: [no-such-note]\n---\n",
	})

	problems := runCheck(t, root)

	var got []string
	for _, problem := range problems {
		got = append(got, problem.String())
	}
	want := []string{knowledge + `old-flow.md:3: superseded-by "no-such-note" names no Note by id or ` +
		"by an alias only one Note has"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("problems = %q\nwant %q", got, want)
	}
}

func TestRun_SupersededByNamingALeftOutNote_ReportsNoMissingSupersededBy(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{
		".capcom/config.yaml": "format: 3\n",
		knowledge + "old-flow.md": "---\ntitle: Old flow\nretired: true\n" +
			"superseded-by: [new-flow, step-one, legacy-step]\n---\n",
		knowledge + "new-flow.md":          "---\ntitle: New flow\n---\n",
		knowledge + "new-flow/step-one.md": "---\ntitle: Step one\naliases: [legacy-step]\n---\n",
		knowledge + "zz-other.md":          "---\ntitle: Other\n---\n",
		knowledge + "zz-other/new-flow.md": "---\ntitle: New flow too\n---\n",
	})

	problems := runCheck(t, root)

	got := locations(t, problems)
	want := []string{
		knowledge + "new-flow:0:" + string(diagnose.OrphanDirectory),
		knowledge + "new-flow.md:0:" + string(diagnose.Duplicate),
		knowledge + "zz-other/new-flow.md:0:" + string(diagnose.Duplicate),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("problems = %v, want %v", problems, want)
	}
}

func TestRun_DuplicateIDAndAlias_NameBothFilesRelativeToTheWorktree(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{
		issues + "export-csv.md":                 issueFile("aliases: [apogee-qi3]\n"),
		issues + "login-flow.md":                 issueFile("aliases: [apogee-qi3]\n"),
		issues + "export-csv/session-timeout.md": issueFile(""),
		issues + "login-flow/session-timeout.md": issueFile(""),
	})

	problems := runCheck(t, root)

	var got []string
	for _, problem := range problems {
		got = append(got, problem.String())
	}
	want := []string{
		issues + `export-csv/session-timeout.md: duplicate id "session-timeout": also the id of ` +
			issues + "login-flow/session-timeout.md; both are left out",
		issues + `login-flow.md:7: duplicate alias "apogee-qi3": also an alias of ` + issues + "export-csv.md",
		issues + `login-flow/session-timeout.md: duplicate id "session-timeout": also the id of ` +
			issues + "export-csv/session-timeout.md; both are left out",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("problems = %q\nwant %q", got, want)
	}
	for _, line := range got {
		if strings.Contains(line, root) {
			t.Errorf("problem %q names an absolute path", line)
		}
	}
}

func TestRun_DroppedDuplicateIDFiles_AliasClashAndParseFailureReported(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{
		issues + "export-csv.md":                 issueFile("aliases: [apogee-qi3]\n"),
		issues + "login-flow.md":                 issueFile(""),
		issues + "export-csv/session-timeout.md": issueFile(""),
		issues + "login-flow/session-timeout.md": issueFile("aliases: [apogee-qi3]\n"),
		issues + "session-timeout.md":            issueFile("estimate: 3\n"),
	})

	problems := runCheck(t, root)

	var got []string
	for _, problem := range problems {
		got = append(got, string(problem.Code)+" "+problem.String())
	}
	firstTwin := issues + "export-csv/session-timeout.md"
	repeatedID := string(diagnose.Duplicate) + " " + issues
	want := []string{
		repeatedID + `export-csv/session-timeout.md: duplicate id "session-timeout": also the id of ` +
			issues + "login-flow/session-timeout.md and 1 more; all are left out",
		repeatedID + `login-flow/session-timeout.md: duplicate id "session-timeout": also the id of ` +
			firstTwin + " and 1 more; all are left out",
		string(diagnose.Duplicate) + " " + issues + `login-flow/session-timeout.md:7: duplicate alias "apogee-qi3": ` +
			"also an alias of " + issues + "export-csv.md",
		repeatedID + `session-timeout.md: duplicate id "session-timeout": also the id of ` + firstTwin +
			" and 1 more; all are left out",
		string(diagnose.Frontmatter) + " " + issues + `session-timeout.md:7: unknown key "estimate"; an issue has ` +
			"title, status, type, priority, labels, deps, related, plan, standing, aliases, created, closed, " +
			"reason and ext",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("problems = %q\nwant %q", got, want)
	}
}

func TestRun_DirectoryProblems_WordedAsTheIndexWarnsThem(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{
		issues + "Bad_Name.md":              issueFile(""),
		issues + "Bad_Name/child-issue.md":  issueFile(""),
		issues + "orphan-dir/lost-issue.md": issueFile(""),
	})

	problems := runCheck(t, root)

	var got []string
	for _, problem := range problems {
		got = append(got, string(problem.Code)+" "+problem.String())
	}
	want := []string{
		string(diagnose.OrphanDirectory) + " " + issues +
			"Bad_Name: directory left out: its node file Bad_Name.md has an invalid id",
		string(diagnose.InvalidID) + " " + issues + `Bad_Name.md: invalid id "Bad_Name": ` +
			`upper-case letter "B"; ids are lower-case`,
		string(diagnose.OrphanDirectory) + " " + issues +
			"orphan-dir: directory without its node file: no orphan-dir.md beside it; left out",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("problems = %q\nwant %q", got, want)
	}
}

func TestRun_RepeatedAliases_WordedByTheSharedAliasCheck(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{
		issues + "login-flow.md": issueFile("aliases: [login-flow, old-name, old-name]\n"),
	})

	problems := runCheck(t, root)

	var got []string
	for _, problem := range problems {
		got = append(got, string(problem.Code)+" "+problem.String())
	}
	want := []string{
		string(diagnose.Duplicate) + " " + issues + `login-flow.md:7: alias "login-flow" repeats the issue's own id`,
		string(diagnose.Duplicate) + " " + issues + `login-flow.md:7: alias "old-name" is listed twice`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("problems = %q\nwant %q", got, want)
	}
}

// makeSymlink creates link pointing at target, skipping the test on Windows and as root.
func makeSymlink(t *testing.T, target, link string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("symlink tests do not run on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("symlink tests do not run as root")
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatalf("Symlink(%s): %v", link, err)
	}
}

// The index pins the same fixture's warnings in TestRefresh_FileProblems_PinKindsAndWording.
func TestRun_FileProblems_PinCodesAndWording(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{
		issues + "unknown-key.md":         issueFile("estimate: 3\n"),
		issues + "bad-status.md":          strings.Replace(issueFile(""), "status: open", "status: wip", 1),
		issues + "bad-alias.md":           issueFile("aliases: [Bad_Alias]\n"),
		issues + "own-alias.md":           issueFile("aliases: [own-alias]\n"),
		issues + "top-issue.md":           issueFile(""),
		issues + "top-issue/dup-issue.md": issueFile(""),
		issues + "dup-issue.md":           issueFile(""),
		"outside.md":                      issueFile(""),
	})
	link := filepath.Join(root, filepath.FromSlash(issues+"link-issue.md"))
	makeSymlink(t, filepath.Join(root, "outside.md"), link)

	problems := runCheck(t, root)

	var got []string
	for _, problem := range problems {
		got = append(got, string(problem.Code)+" "+problem.String())
	}
	want := []string{
		string(diagnose.InvalidAlias) + " " + issues + `bad-alias.md:7: invalid alias "Bad_Alias": ` +
			"must use only a-z, 0-9, dots and hyphens",
		string(diagnose.Field) + " " + issues + `bad-status.md:3: status "wip" is not declared in config; ` +
			"use one of [open active parked done dropped]",
		string(diagnose.Duplicate) + " " + issues + `dup-issue.md: duplicate id "dup-issue": also the id of ` +
			issues + "top-issue/dup-issue.md; both are left out",
		string(diagnose.NotRegular) + " " + issues + "link-issue.md: not a regular file",
		string(diagnose.Duplicate) + " " + issues + `own-alias.md:7: alias "own-alias" repeats the issue's own id`,
		string(diagnose.Duplicate) + " " + issues + `top-issue/dup-issue.md: duplicate id "dup-issue": also the id of ` +
			issues + "dup-issue.md; both are left out",
		string(diagnose.Frontmatter) + " " + issues + `unknown-key.md:7: unknown key "estimate"; an issue has ` +
			"title, status, type, priority, labels, deps, related, plan, standing, aliases, created, closed, " +
			"reason and ext",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("problems = %q\nwant %q", got, want)
	}
}

func TestRun_ThreeCycle_ReportedExactlyOnce(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{
		issues + "alpha-task.md": issueFile("deps: [beta-task]\n"),
		issues + "beta-task.md":  issueFile("deps: [gamma-task]\n"),
		issues + "gamma-task.md": issueFile("deps: [alpha-task]\n"),
	})

	problems := runCheck(t, root)

	want := []check.Problem{{
		Path:    issues + "alpha-task.md",
		Line:    7,
		Code:    diagnose.Cycle,
		Message: "dependency cycle: alpha-task -> beta-task -> gamma-task -> alpha-task",
	}}
	if !reflect.DeepEqual(problems, want) {
		t.Errorf("problems = %v, want %v", problems, want)
	}
}

func TestRun_ManyProblems_AllReportedInOneRunInPathOrder(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{
		issues + "Bad_Name.md":                   issueFile(""),
		issues + "orphan-dir/child-node.md":      issueFile(""),
		issues + "login-flow.md":                 issueFile("estimate: 3\n"),
		issues + "export-csv.md":                 strings.Replace(issueFile("deps: [nothing-here]\n"), "type: task", "type: epic", 1),
		knowledge + "testing-rules.md":           "---\nrefs: [missing.go]\n---\n",
		knowledge + "testing-rules/cli-tests.md": "---\ntitle: CLI tests\nbogus: x\n---\n",
	})

	problems := runCheck(t, root)

	want := []string{
		issues + "Bad_Name.md:0:" + string(diagnose.InvalidID),
		issues + "export-csv.md:4:" + string(diagnose.Field),
		issues + "export-csv.md:7:" + string(diagnose.MissingDep),
		issues + "login-flow.md:7:" + string(diagnose.Frontmatter),
		issues + "orphan-dir:0:" + string(diagnose.OrphanDirectory),
		knowledge + "testing-rules.md:0:" + string(diagnose.Field),
		knowledge + "testing-rules.md:2:" + string(diagnose.BrokenRef),
		knowledge + "testing-rules/cli-tests.md:3:" + string(diagnose.Frontmatter),
	}
	if got := locations(t, problems); !reflect.DeepEqual(got, want) {
		t.Errorf("problems = %v\nwant %v", got, want)
	}
}

// logConflict is a Log body as a merge of two concurrent `capcom log` calls leaves it, from line 8
// on below an issueFile(""): its markers are at lines 13, 15 and 17.
const logConflict = "\nThe body.\n\n## Log\n\n" +
	"<<<<<<< HEAD\n- 2026-10-11 alice: reproduced it.\n=======\n" +
	"- 2026-10-11 bob: found the cause.\n>>>>>>> other-branch\n"

func TestRun_ConflictMarkers_ReportedAtEachMarkerLine(t *testing.T) {
	conflictAt := func(path string, lines ...int) []string {
		result := make([]string, 0, len(lines))
		for _, line := range lines {
			result = append(result, path+":"+strconv.Itoa(line)+":"+string(diagnose.Conflict))
		}
		return result
	}
	cases := []struct {
		name  string
		files map[string]string
		want  []string
	}{
		{
			name:  "markers in the Log",
			files: map[string]string{issues + "login-flow.md": issueFile("") + logConflict},
			want:  conflictAt(issues+"login-flow.md", 13, 15, 17),
		},
		{
			name: "markers in the Log with CRLF line endings",
			files: map[string]string{issues + "login-flow.md": strings.ReplaceAll(
				issueFile("")+logConflict, "\n", "\r\n",
			)},
			want: conflictAt(issues+"login-flow.md", 13, 15, 17),
		},
		{
			name: "diff3 markers with the base section",
			files: map[string]string{issues + "login-flow.md": issueFile("") +
				"\n<<<<<<< HEAD\n- mine\n||||||| base\n=======\n- theirs\n>>>>>>> other-branch\n"},
			want: conflictAt(issues+"login-flow.md", 9, 11, 12, 14),
		},
		{
			name:  "markers in a Note body",
			files: map[string]string{knowledge + "testing-rules.md": "---\ntitle: Testing rules\n---\n" + logConflict},
			want:  conflictAt(knowledge+"testing-rules.md", 9, 11, 13),
		},
		{
			name:  "a setext heading underline alone",
			files: map[string]string{issues + "login-flow.md": issueFile("") + "\nA heading\n=======\n\nText.\n"},
			want:  []string{},
		},
		{
			name: "markers inside a backtick code fence",
			files: map[string]string{issues + "login-flow.md": issueFile("") +
				"\n```text\n<<<<<<< HEAD\n=======\n>>>>>>> other-branch\n```\n"},
			want: []string{},
		},
		{
			name: "markers inside a tilde code fence",
			files: map[string]string{issues + "login-flow.md": issueFile("") +
				"\n~~~~\n<<<<<<< HEAD\n```\n=======\n>>>>>>> other-branch\n~~~~\n"},
			want: []string{},
		},
		{
			name: "markers below a code fence no later line closes",
			files: map[string]string{issues + "login-flow.md": issueFile("") +
				"\n```\ntext\n" + logConflict},
			want: conflictAt(issues+"login-flow.md", 16, 18, 20),
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			root := newRepo(t)
			writeFiles(t, root, testCase.files)

			problems := runCheck(t, root)

			if got := locations(t, problems); !reflect.DeepEqual(got, testCase.want) {
				t.Errorf("problems = %v\nwant %v", problems, testCase.want)
			}
		})
	}
}

func TestRun_ConflictMarker_MessageQuotesTheMarkerAndSaysHowToResolve(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{issues + "login-flow.md": issueFile("") + logConflict})

	problems := runCheck(t, root)

	want := check.Problem{
		Path:    issues + "login-flow.md",
		Line:    13,
		Code:    diagnose.Conflict,
		Message: `git conflict marker "<<<<<<< HEAD"; resolve the conflict and delete the markers`,
	}
	if len(problems) == 0 || !reflect.DeepEqual(problems[0], want) {
		t.Errorf("problems = %+v; want the first to be %+v", problems, want)
	}
}

func TestRun_ConflictMarkersInFrontmatter_ReportedOnceWithoutAFrontmatterProblem(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{
		issues + "login-flow.md": "---\ntitle: Some issue\n<<<<<<< HEAD\nstatus: done\n=======\n" +
			"status: active\n>>>>>>> other-branch\ntype: task\ncreated: 2026-10-11T09:00:00Z\n---\n",
	})

	problems := runCheck(t, root)

	conflict := func(line int, marker string) check.Problem {
		return check.Problem{
			Path:    issues + "login-flow.md",
			Line:    line,
			Code:    diagnose.Conflict,
			Message: "git conflict marker " + strconv.Quote(marker) + "; resolve the conflict and delete the markers",
		}
	}
	want := []check.Problem{
		conflict(3, "<<<<<<< HEAD"),
		conflict(5, "======="),
		conflict(7, ">>>>>>> other-branch"),
	}
	if !reflect.DeepEqual(problems, want) {
		t.Errorf("problems = %+v\nwant %+v", problems, want)
	}
}

// fifoCheckTimeout bounds a check run over a named pipe: a run that opens the pipe blocks for good.
const fifoCheckTimeout = 30 * time.Second

func TestRun_NamedPipeIssueFile_ReportedNotRegularWithoutBlocking(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{issues + "login-flow.md": issueFile("")})
	makeFIFO(t, filepath.Join(root, filepath.FromSlash(issues+"stuck-issue.md")))
	done := make(chan []check.Problem, 1)

	go func() {
		opened, err := store.Open(root)
		if err != nil {
			t.Errorf("Open: %v", err)
			done <- nil
			return
		}
		problems, err := check.Run(opened)
		if err != nil {
			t.Errorf("Run: %v", err)
		}
		done <- problems
	}()

	select {
	case problems := <-done:
		want := []string{issues + "stuck-issue.md:0:" + string(diagnose.NotRegular)}
		if got := locations(t, problems); !reflect.DeepEqual(got, want) {
			t.Errorf("problems = %v, want %v", problems, want)
		}
	case <-time.After(fifoCheckTimeout):
		t.Fatal("Run blocked on the named pipe")
	}
}

// noteFile is a valid Note whose frontmatter ends with extra, from line 3 on.
func noteFile(extra string) string {
	return "---\ntitle: Some note\n" + extra + "---\n"
}

// The Note-tree twin of TestRun_FileProblems_PinCodesAndWording; the index pins the same
// fixture's warnings in TestNotes_FileProblems_PinKindsAndWording.
func TestRun_NoteFileProblems_PinCodesAndWording(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{
		knowledge + "unknown-key.md":       noteFile("owner: me\n"),
		knowledge + "bad-ref.md":           noteFile("refs: [\"#Symbol\"]\n"),
		knowledge + "bad-alias.md":         noteFile("aliases: [Bad_Alias]\n"),
		knowledge + "own-alias.md":         noteFile("aliases: [own-alias]\n"),
		knowledge + "top-note.md":          noteFile(""),
		knowledge + "top-note/dup-note.md": noteFile(""),
		knowledge + "dup-note.md":          noteFile(""),
		"outside.md":                       noteFile(""),
	})
	link := filepath.Join(root, filepath.FromSlash(knowledge+"link-note.md"))
	makeSymlink(t, filepath.Join(root, "outside.md"), link)

	problems := runCheck(t, root)

	var got []string
	for _, problem := range problems {
		got = append(got, string(problem.Code)+" "+problem.String())
	}
	want := []string{
		string(diagnose.InvalidAlias) + " " + knowledge + `bad-alias.md:3: invalid alias "Bad_Alias": ` +
			"must use only a-z, 0-9, dots and hyphens",
		string(diagnose.Field) + " " + knowledge + `bad-ref.md:3: ref "#Symbol" names no path; ` +
			"write path or path#symbol",
		string(diagnose.Duplicate) + " " + knowledge + `dup-note.md: duplicate id "dup-note": also the id of ` +
			knowledge + "top-note/dup-note.md; both are left out",
		string(diagnose.NotRegular) + " " + knowledge + "link-note.md: not a regular file",
		string(diagnose.Duplicate) + " " + knowledge + `own-alias.md:3: alias "own-alias" repeats the Note's own id`,
		string(diagnose.Duplicate) + " " + knowledge + `top-note/dup-note.md: duplicate id "dup-note": also the id of ` +
			knowledge + "dup-note.md; both are left out",
		string(diagnose.Frontmatter) + " " + knowledge + `unknown-key.md:3: unknown key "owner"; a Note has ` +
			"title, labels, refs, retired, superseded-by and aliases",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("problems = %q\nwant %q", got, want)
	}
}

// codeConstants returns the value of every check code, keyed by its diagnose.Kind's name: every Kind
// the diagnose package's non-test source files declare, but RepeatedAlias, which check reports as
// Duplicate (see kindCode).
func codeConstants(t *testing.T) map[string]string {
	t.Helper()
	kinds := stringConstants(t, filepath.Join("..", "diagnose", "*.go"))
	delete(kinds, "RepeatedAlias")
	return kinds
}

// stringConstants returns the value of every constant declared in the non-test source files
// pattern matches, keyed by the constant's name. Every such constant must be a string literal.
func stringConstants(t *testing.T, pattern string) map[string]string {
	t.Helper()
	sources, err := filepath.Glob(pattern)
	if err != nil {
		t.Fatalf("Glob: %v", err)
	}
	constants := map[string]string{}
	for _, source := range sources {
		if strings.HasSuffix(source, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), source, nil, 0)
		if err != nil {
			t.Fatalf("ParseFile: %v", err)
		}
		for _, declaration := range file.Decls {
			general, isGeneral := declaration.(*ast.GenDecl)
			if !isGeneral || general.Tok != token.CONST {
				continue
			}
			for _, spec := range general.Specs {
				for i, name := range spec.(*ast.ValueSpec).Names {
					constants[name.Name] = constantValue(t, name.Name, spec.(*ast.ValueSpec).Values[i])
				}
			}
		}
	}
	return constants
}

// constantValue returns the string value of the constant name declared as value, a string literal.
func constantValue(t *testing.T, name string, value ast.Expr) string {
	t.Helper()
	literal, isLiteral := value.(*ast.BasicLit)
	if !isLiteral {
		t.Fatalf("%s is not a string literal", name)
	}
	unquoted, err := strconv.Unquote(literal.Value)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return unquoted
}

// The codes are part of check --json and prime --json: a code added, renamed or removed changes
// what a script reading them sees, so the whole set is pinned here. Every code is a diagnose.Kind.
func TestCodes_ClosedSet_PinsEveryCodeString(t *testing.T) {
	want := map[string]string{
		"Config":              "config",
		"InvalidID":           "invalid-id",
		"InvalidAlias":        "invalid-alias",
		"Duplicate":           "duplicate",
		"OrphanDirectory":     "orphan-directory",
		"NotRegular":          "not-regular",
		"Frontmatter":         "frontmatter",
		"Conflict":            "conflict",
		"Field":               "field",
		"MissingDep":          "missing-dep",
		"MissingRelated":      "missing-related",
		"MissingSupersededBy": "missing-superseded-by",
		"FormatTooOld":        "format-too-old",
		"Cycle":               "cycle",
		"MissingPlan":         "missing-plan",
		"Standing":            "standing",
		"BrokenRef":           "broken-ref",
		"UnsharedRef":         "unshared-ref",
		"AgentsBlock":         "agents-block",
		"AgentsGuide":         "agents-guide",
	}

	declared := codeConstants(t)

	if !reflect.DeepEqual(declared, want) {
		t.Errorf("declared codes = %v\nwant exactly %v", declared, want)
	}
}

func TestRun_ManyFilesLoadedInParallel_SameProblemsInPathOrderEveryRun(t *testing.T) {
	root := newRepo(t)
	files := map[string]string{}
	for i := range 60 {
		files[issues+"issue-"+strconv.Itoa(i)+".md"] = issueFile("")
	}
	for i := range 30 {
		files[knowledge+"note-"+strconv.Itoa(i)+".md"] = noteFile("")
	}
	files[issues+"issue-17.md"] = issueFile("estimate: 3\n")
	files[issues+"issue-31.md"] = "---\ntitle: Some issue\n<<<<<<< HEAD\nstatus: done\n=======\n" +
		"status: active\n>>>>>>> other-branch\ntype: task\ncreated: 2026-10-11T09:00:00Z\n---\n"
	files[issues+"issue-48.md"] = issueFile("deps: [nothing-here]\n")
	files[knowledge+"note-12.md"] = "---\ntitle: A Note\nbogus: x\n---\n"
	writeFiles(t, root, files)
	want := []string{
		issues + "issue-17.md:7:" + string(diagnose.Frontmatter),
		issues + "issue-31.md:3:" + string(diagnose.Conflict),
		issues + "issue-31.md:5:" + string(diagnose.Conflict),
		issues + "issue-31.md:7:" + string(diagnose.Conflict),
		issues + "issue-48.md:7:" + string(diagnose.MissingDep),
		knowledge + "note-12.md:3:" + string(diagnose.Frontmatter),
	}

	first := runCheck(t, root)
	if got := locations(t, first); !reflect.DeepEqual(got, want) {
		t.Fatalf("problems = %v\nwant %v", got, want)
	}
	for run := range 5 {
		if got := runCheck(t, root); !reflect.DeepEqual(got, first) {
			t.Fatalf("run %d: problems = %+v\nwant the first run's %+v", run, got, first)
		}
	}
}

// issuesClosed is the store path of the closed issues' directory, relative to the working tree root.
const issuesClosed = ".capcom/issues-closed/"

// closedRootConfig is the config of a store at the format that keeps closed issues apart.
var closedRootConfig = "format: " + strconv.Itoa(config.FormatClosedDir) + "\n"

// doneIssueFile is a valid issue in the done category whose frontmatter ends with extra.
func doneIssueFile(extra string) string {
	return "---\ntitle: Some issue\nstatus: done\ntype: task\npriority: 2\n" +
		"created: 2026-10-11T09:00:00Z\nclosed: 2026-10-12T09:00:00Z\nreason: finished\n" + extra + "---\n"
}

// openStore opens the store in root and fails the test on error.
func openStore(t *testing.T, root string) *store.Store {
	t.Helper()
	opened, err := store.Open(root)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return opened
}

// assertFile fails the test unless the slash path below root exists exactly when isPresent says.
func assertFile(t *testing.T, root string, name string, isPresent bool) {
	t.Helper()
	_, err := os.Stat(filepath.Join(root, filepath.FromSlash(name)))
	if exists := err == nil; exists != isPresent {
		t.Errorf("%s exists = %v, want %v", name, exists, isPresent)
	}
}

func TestRun_ClosedRootInUse_SameIDInBothRoots_ReportsBothFiles(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{
		".capcom/config.yaml":         closedRootConfig,
		issues + "dup-issue.md":       issueFile(""),
		issuesClosed + "dup-issue.md": doneIssueFile(""),
	})

	problems := runCheck(t, root)

	want := []string{issuesClosed + "dup-issue.md:0:duplicate", issues + "dup-issue.md:0:duplicate"}
	if got := locations(t, problems); !reflect.DeepEqual(got, want) {
		t.Errorf("problems = %v, want %v", got, want)
	}
}

func TestRun_ClosedRootInUse_MisplacedIssues_MovesNothing(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{
		".capcom/config.yaml":        closedRootConfig,
		issues + "shipped.md":        doneIssueFile(""),
		issuesClosed + "reopened.md": issueFile(""),
	})

	if problems := runCheck(t, root); len(problems) != 0 {
		t.Errorf("problems = %v, want none", problems)
	}
	assertFile(t, root, issues+"shipped.md", true)
	assertFile(t, root, issuesClosed+"reopened.md", true)
}

func TestHeal_MisplacedIssues_MovesEachToTheRootItBelongsIn(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{
		".capcom/config.yaml":        closedRootConfig,
		issues + "epic.md":           issueFile(""),
		issues + "epic/shipped.md":   doneIssueFile("deps: [no-such-issue]\n"),
		issuesClosed + "reopened.md": issueFile(""),
		issuesClosed + "old-task.md": doneIssueFile(""),
		knowledge + "guide.md":       "---\ntitle: Guide\nrefs: [.capcom/issues/epic/shipped.md]\n---\n",
	})
	opened := openStore(t, root)

	moves, err := check.Heal(opened)

	if err != nil {
		t.Fatalf("Heal: %v", err)
	}
	var got []string
	for _, moved := range moves {
		got = append(got, moved.ID+" -> "+moved.Path)
	}
	want := []string{"reopened -> " + issues + "reopened.md", "shipped -> " + issuesClosed + "epic/shipped.md"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("moves = %q, want %q", got, want)
	}
	assertFile(t, root, issues+"epic", false)
	assertFile(t, root, issuesClosed+"reopened.md", false)
	assertFile(t, root, issuesClosed+"old-task.md", true)
	wantProblems := []string{issuesClosed + "epic/shipped.md:9:missing-dep"}
	if problems := locations(t, runCheck(t, root)); !reflect.DeepEqual(problems, wantProblems) {
		t.Errorf("problems after Heal = %v, want %v: the dep named at the moved file, the Note ref followed", problems, wantProblems)
	}
}

// linkFile gives the file from, below root, the second name to, as a move, in two roots or in one,
// does before it removes the old name, skipping the test where the file system has no hard links.
func linkFile(t *testing.T, root string, from string, to string) {
	t.Helper()
	target := filepath.Join(root, filepath.FromSlash(to))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.Link(filepath.Join(root, filepath.FromSlash(from)), target); err != nil {
		t.Skipf("no hard links here: %v", err)
	}
}

func TestHealAndRun_MoveStoppedAfterItsLink_MovesNothingAndReportsBothNames(t *testing.T) {
	tests := []struct {
		name    string
		content string
		from    string
		to      string
	}{
		{"a close", issueFile(""), issues + "task.md", issuesClosed + "task.md"},
		{"a reopen", doneIssueFile(""), issuesClosed + "task.md", issues + "task.md"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := newRepo(t)
			writeFiles(t, root, map[string]string{".capcom/config.yaml": closedRootConfig, test.from: test.content})
			linkFile(t, root, test.from, test.to)

			moves, err := check.Heal(openStore(t, root))
			problems := runCheck(t, root)

			if err != nil || len(moves) != 0 {
				t.Errorf("Heal = %+v, %v; want no move: the pair is the user's to settle", moves, err)
			}
			want := []string{issuesClosed + "task.md:0:duplicate", issues + "task.md:0:duplicate"}
			if got := locations(t, problems); !reflect.DeepEqual(got, want) {
				t.Fatalf("problems = %v, want %v", got, want)
			}
			for _, problem := range problems {
				if !strings.Contains(problem.Message, "the same file as") ||
					strings.Contains(problem.Message, "left out") {
					t.Errorf("message = %q, want it to name the second name and leave nothing out", problem.Message)
				}
			}
			assertFile(t, root, test.from, true)
			assertFile(t, root, test.to, true)
		})
	}
}

func TestRun_MoveStoppedAfterItsLinkInOneRoot_TellsToRemoveTheNameNotAtTheIssuesOwnPath(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{issues + "epic.md": issueFile(""), issues + "task.md": issueFile("")})
	linkFile(t, root, issues+"task.md", issues+"epic/task.md")

	problems := runCheck(t, root)

	want := []string{issues + "epic/task.md:0:duplicate", issues + "task.md:0:duplicate"}
	if got := locations(t, problems); !reflect.DeepEqual(got, want) {
		t.Fatalf("problems = %v, want %v", got, want)
	}
	for i, other := range []string{issues + "task.md", issues + "epic/task.md"} {
		wantMessage := `duplicate id "task": the same file as ` + other + ", under a second name, " +
			"as a move stopped after its link leaves it; remove the name that is not at the issue's own path"
		if problems[i].Message != wantMessage {
			t.Errorf("message = %q, want %q", problems[i].Message, wantMessage)
		}
	}
}

func TestHeal_NothingToMove_MovesNothing(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
	}{
		{"same id in both roots", map[string]string{
			".capcom/config.yaml":         closedRootConfig,
			issues + "dup-issue.md":       doneIssueFile(""),
			issuesClosed + "dup-issue.md": issueFile(""),
		}},
		{"below the closed-root format", map[string]string{
			issues + "shipped.md": doneIssueFile(""),
		}},
		{"every issue in its root", map[string]string{
			".capcom/config.yaml":       closedRootConfig,
			issues + "open-task.md":     issueFile(""),
			issuesClosed + "shipped.md": doneIssueFile(""),
		}},
		// The cases below are the issues Heal's doc promises to leave alone, each in the root it would
		// leave if Heal moved it.
		{"an issue that does not parse", map[string]string{
			".capcom/config.yaml":   closedRootConfig,
			issuesClosed + "bad.md": badYAMLIssue,
		}},
		{"an issue whose status the config does not declare", map[string]string{
			".capcom/config.yaml": closedRootConfig,
			issuesClosed + "wip-task.md": strings.Replace(
				issueFile(""), "status: open", "status: wip", 1,
			),
		}},
		{"an issue below a directory without its node file", map[string]string{
			".capcom/config.yaml":      closedRootConfig,
			issues + "epic/shipped.md": doneIssueFile(""),
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := newRepo(t)
			writeFiles(t, root, test.files)

			moves, err := check.Heal(openStore(t, root))

			if err != nil || len(moves) != 0 {
				t.Errorf("Heal = %+v, %v; want no move", moves, err)
			}
			for name := range test.files {
				assertFile(t, root, name, true)
			}
		})
	}
}

func TestHeal_LaterMoveFails_ReturnsEarlierMovesWithTheError(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{
		".capcom/config.yaml": closedRootConfig,
		issues + "a-task.md":  doneIssueFile(""),
		issues + "b-task.md":  doneIssueFile(""),
	})
	// A directory, not a node file, holds b-task's place in the closed root, so its move collides
	// where a regular file there would be a repeated id Heal leaves alone.
	if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(issuesClosed+"b-task.md")), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}

	moves, err := check.Heal(openStore(t, root))

	if err == nil {
		t.Fatal("Heal error = nil, want the failure of b-task's move")
	}
	if !strings.Contains(err.Error(), issuesClosed+"b-task.md") {
		t.Errorf("Heal error = %q, want it to name %s", err, issuesClosed+"b-task.md")
	}
	var got []string
	for _, moved := range moves {
		got = append(got, moved.ID+" -> "+moved.Path)
	}
	want := []string{"a-task -> " + issuesClosed + "a-task.md"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("moves = %q, want %q: the move made before the failure", got, want)
	}
	assertFile(t, root, issues+"a-task.md", false)
	assertFile(t, root, issuesClosed+"a-task.md", true)
	assertFile(t, root, issues+"b-task.md", true)
}

// badYAMLIssue is an issue file whose frontmatter is invalid YAML.
const badYAMLIssue = "---\ntitle: [unclosed\nstatus: open\n---\n"

// retryingRead returns a read for check.SetReadRegularFile that removes the file at the slash path
// gone, relative to the working tree root, on its first read, so the load finds it gone and starts
// over, and reads every other file as check does; a failed removal is the read's error. It is safe
// to call concurrently.
func retryingRead(gone string, read func(path string) ([]byte, error)) func(path string) ([]byte, error) {
	var removal sync.Once
	return func(path string) ([]byte, error) {
		if strings.HasSuffix(filepath.ToSlash(path), gone) {
			var removeErr error
			removal.Do(func() { removeErr = os.Remove(path) })
			if removeErr != nil {
				return nil, removeErr
			}
		}
		return read(path)
	}
}

func TestRun_LoadRetried_ReportsEachProblemOnce(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{
		".capcom/config.yaml": closedRootConfig,
		issues + "bad.md":     badYAMLIssue,
		issues + "gone.md":    issueFile(""),
	})
	check.SetReadRegularFile(t, retryingRead(issues+"gone.md", nodefile.ReadRegularFile))

	problems := runCheck(t, root)

	want := []string{issues + "bad.md:2:frontmatter"}
	if got := locations(t, problems); !reflect.DeepEqual(got, want) {
		t.Errorf("problems = %v, want %v", got, want)
	}
}

func TestRun_FileMovedDuringARetriedLoad_ReportsItsProblemAtTheNewPathOnly(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{
		".capcom/config.yaml": closedRootConfig,
		issues + "bad.md":     badYAMLIssue,
		issues + "gone.md":    issueFile(""),
	})
	moved := filepath.Join(root, filepath.FromSlash(issuesClosed+"bad.md"))
	if err := os.MkdirAll(filepath.Dir(moved), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	// Reads bad.md, then moves it to the closed root, as another session's close would after the
	// read: the first pass records its problem at the old path, which the second pass no longer finds.
	movingRead := func(path string) ([]byte, error) {
		data, err := nodefile.ReadRegularFile(path)
		if err == nil && strings.HasSuffix(filepath.ToSlash(path), issues+"bad.md") {
			if renameErr := os.Rename(path, moved); renameErr != nil {
				return nil, renameErr
			}
		}
		return data, err
	}
	check.SetReadRegularFile(t, retryingRead(issues+"gone.md", movingRead))

	problems := runCheck(t, root)

	want := []string{issuesClosed + "bad.md:2:frontmatter"}
	if got := locations(t, problems); !reflect.DeepEqual(got, want) {
		t.Errorf("problems = %v, want %v", got, want)
	}
}

func TestRunWithWarnings_LoadsRetried_CountEachIssueAndNoteFileOnce(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{
		".capcom/config.yaml":  closedRootConfig,
		issues + "bad.md":      badYAMLIssue,
		issues + "gone.md":     issueFile(""),
		issues + "ok.md":       issueFile(""),
		knowledge + "bad.md":   "---\ntitle: [\n---\n",
		knowledge + "gone.md":  "---\ntitle: Gone\n---\n",
		knowledge + "rules.md": "---\ntitle: Rules\n---\n",
	})
	read := retryingRead(knowledge+"gone.md", nodefile.ReadRegularFile)
	check.SetReadRegularFile(t, retryingRead(issues+"gone.md", read))

	result, err := check.RunWithWarnings(openStore(t, root))
	if err != nil {
		t.Fatalf("RunWithWarnings: %v", err)
	}

	if result.IssueFiles != 2 || result.NoteFiles != 2 {
		t.Errorf("IssueFiles, NoteFiles = %d, %d, want 2, 2", result.IssueFiles, result.NoteFiles)
	}
}

func TestRun_IssueFileUnreadable_FailsNamingTheFile(t *testing.T) {
	root := newRepo(t)
	writeFiles(t, root, map[string]string{
		".capcom/config.yaml": closedRootConfig,
		issues + "denied.md":  issueFile(""),
		issues + "fine.md":    issueFile(""),
	})
	check.SetReadRegularFile(t, func(path string) ([]byte, error) {
		if strings.HasSuffix(filepath.ToSlash(path), issues+"denied.md") {
			return nil, &fs.PathError{Op: "open", Path: path, Err: fs.ErrPermission}
		}
		return nodefile.ReadRegularFile(path)
	})

	problems, err := check.Run(openStore(t, root))

	if err == nil {
		t.Fatalf("Run: no error, problems %v", problems)
	}
	if want := issues + "denied.md: "; !strings.HasPrefix(err.Error(), want) {
		t.Errorf("Run error = %q, want it to start with %q", err, want)
	}
	if !errors.Is(err, fs.ErrPermission) {
		t.Errorf("Run error = %v, want it to wrap fs.ErrPermission", err)
	}
	if len(problems) != 0 {
		t.Errorf("problems = %v, want none", problems)
	}
}
