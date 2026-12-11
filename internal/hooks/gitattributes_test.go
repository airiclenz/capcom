package hooks_test

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/airiclenz/capcom/internal/hooks"
)

// The .gitattributes lines AppendMergeAttribute adds, without their line endings: the open issues
// root's, then the closed issues root's.
const (
	mergeAttributeLine       = ".capcom/issues/**/*.md merge=capcom-log"
	closedMergeAttributeLine = ".capcom/issues-closed/**/*.md merge=capcom-log"
)

// bothLines is the open and the closed root's merge driver lines, each ended with ending.
func bothLines(ending string) string {
	return mergeAttributeLine + ending + closedMergeAttributeLine + ending
}

func TestAppendMergeAttribute_Content_AppendsEachLineOnce(t *testing.T) {
	cases := []struct {
		name         string
		content      string
		wantAppended string
		wantIsAdded  bool
	}{
		{"empty", "", bothLines("\n"), true},
		{"LF", "* text=auto\n", "* text=auto\n" + bothLines("\n"), true},
		{"CRLF", "* text=auto\r\n*.png binary\r\n", "* text=auto\r\n*.png binary\r\n" + bothLines("\r\n"), true},
		{"no final LF", "* text=auto", "* text=auto\n" + bothLines("\n"), true},
		{"no final CRLF", "* text=auto\r\n*.png binary", "* text=auto\r\n*.png binary\r\n" + bothLines("\r\n"), true},
		{
			"open root's line present with extra spaces",
			"* text=auto\n  .capcom/issues/**/*.md \t merge=capcom-log  \n",
			"* text=auto\n  .capcom/issues/**/*.md \t merge=capcom-log  \n" + closedMergeAttributeLine + "\n",
			true,
		},
		{
			"closed root's line present",
			closedMergeAttributeLine + "\n",
			closedMergeAttributeLine + "\n" + mergeAttributeLine + "\n",
			true,
		},
		{"both present", bothLines("\n"), bothLines("\n"), false},
		{
			"both present without a final line ending",
			mergeAttributeLine + "\n" + closedMergeAttributeLine,
			mergeAttributeLine + "\n" + closedMergeAttributeLine,
			false,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			appended, isAdded := hooks.AppendMergeAttribute([]byte(testCase.content))

			if isAdded != testCase.wantIsAdded || string(appended) != testCase.wantAppended {
				t.Errorf("AppendMergeAttribute = %v, appended %q; want %v, %q",
					isAdded, appended, testCase.wantIsAdded, testCase.wantAppended)
			}
		})
	}
}

func TestAppendClosedMergeAttribute_Content_AppendsOnlyBesideTheOpenRootsLine(t *testing.T) {
	cases := []struct {
		name         string
		content      string
		wantAppended string
		wantIsAdded  bool
	}{
		{"empty", "", "", false},
		{"no merge driver line", "* text=auto\n", "* text=auto\n", false},
		{"open root's line", "* text=auto\n" + mergeAttributeLine + "\n", "* text=auto\n" + bothLines("\n"), true},
		{"open root's line, CRLF", mergeAttributeLine + "\r\n", bothLines("\r\n"), true},
		{"open root's line without a final line ending", mergeAttributeLine, bothLines("\n"), true},
		{
			"open root's line with extra spaces",
			"  .capcom/issues/**/*.md \t merge=capcom-log\n",
			"  .capcom/issues/**/*.md \t merge=capcom-log\n" + closedMergeAttributeLine + "\n",
			true,
		},
		{"both lines", bothLines("\n"), bothLines("\n"), false},
		{"closed root's line alone", closedMergeAttributeLine + "\n", closedMergeAttributeLine + "\n", false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			appended, isAdded := hooks.AppendClosedMergeAttribute([]byte(testCase.content))

			if isAdded != testCase.wantIsAdded || string(appended) != testCase.wantAppended {
				t.Errorf("AppendClosedMergeAttribute = %v, appended %q; want %v, %q",
					isAdded, appended, testCase.wantIsAdded, testCase.wantAppended)
			}
		})
	}
}

func TestAppendMergeAttribute_SpareCapacity_LeavesContentUntouched(t *testing.T) {
	content := make([]byte, 0, 64)
	content = append(content, "* text=auto\n"...)
	spare := content[:cap(content)]
	before := bytes.Clone(spare)

	appended, isAdded := hooks.AppendMergeAttribute(content)

	if !isAdded || !bytes.Equal(spare, before) {
		t.Errorf("AppendMergeAttribute wrote into the caller's array (isAdded %v): %q", isAdded, spare)
	}
	if again, isAddedAgain := hooks.AppendMergeAttribute(appended); isAddedAgain || !bytes.Equal(again, appended) {
		t.Errorf("second AppendMergeAttribute = %v, %q; want false, unchanged", isAddedAgain, again)
	}
}

func TestInstallMergeAttribute_UnusableFile_FailsWithPathAndStaysAsItIs(t *testing.T) {
	for _, unusable := range unusableFiles {
		t.Run(unusable.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, hooks.GitattributesPath)
			unusable.make(t, path)
			wantType, wantSize := entryMode(t, path)

			status, err := hooks.InstallMergeAttribute(root)

			var failure *hooks.Error
			want := hooks.Error{Path: hooks.GitattributesPath, Message: unusable.wantMessage}
			if !errors.As(err, &failure) || *failure != want || status != "" {
				t.Errorf("InstallMergeAttribute = %q, %v; want %+v", status, err, want)
			}
			if gotType, gotSize := entryMode(t, path); gotType != wantType || gotSize != wantSize {
				t.Errorf(".gitattributes entry = %v, %d bytes; want %v, %d bytes untouched", gotType, gotSize, wantType, wantSize)
			}
		})
	}
}

func TestExtendMergeAttribute_File_AddsTheClosedRootsLineOnceAndNeverCreatesTheFile(t *testing.T) {
	cases := []struct {
		name        string
		content     *string
		wantContent string
		wantIsAdded bool
	}{
		{"missing", nil, "", false},
		{"without the open root's line", ptr("* text=auto\n"), "* text=auto\n", false},
		{"with the open root's line", ptr(mergeAttributeLine + "\n"), bothLines("\n"), true},
		{"with both lines", ptr(bothLines("\n")), bothLines("\n"), false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, hooks.GitattributesPath)
			if testCase.content != nil {
				if err := os.WriteFile(path, []byte(*testCase.content), 0o644); err != nil {
					t.Fatalf("WriteFile: %v", err)
				}
			}

			isAdded, err := hooks.ExtendMergeAttribute(root)

			if err != nil || isAdded != testCase.wantIsAdded {
				t.Fatalf("ExtendMergeAttribute = %v, %v; want %v, nil", isAdded, err, testCase.wantIsAdded)
			}
			content, readErr := os.ReadFile(path)
			if testCase.content == nil {
				if !errors.Is(readErr, fs.ErrNotExist) {
					t.Errorf("ExtendMergeAttribute created %s: %v %q", hooks.GitattributesPath, readErr, content)
				}
				return
			}
			if readErr != nil || string(content) != testCase.wantContent {
				t.Errorf("%s = %v %q, want %q", hooks.GitattributesPath, readErr, content, testCase.wantContent)
			}
		})
	}
}

func TestExtendMergeAttribute_UnusableFile_FailsWithPathAndStaysAsItIs(t *testing.T) {
	for _, unusable := range unusableFiles {
		t.Run(unusable.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, hooks.GitattributesPath)
			unusable.make(t, path)
			wantType, wantSize := entryMode(t, path)

			isAdded, err := hooks.ExtendMergeAttribute(root)

			var failure *hooks.Error
			want := hooks.Error{Path: hooks.GitattributesPath, Message: unusable.wantMessage}
			if !errors.As(err, &failure) || *failure != want || isAdded {
				t.Errorf("ExtendMergeAttribute = %v, %v; want %+v", isAdded, err, want)
			}
			if gotType, gotSize := entryMode(t, path); gotType != wantType || gotSize != wantSize {
				t.Errorf(".gitattributes entry = %v, %d bytes; want %v, %d bytes untouched", gotType, gotSize, wantType, wantSize)
			}
		})
	}
}

// ptr returns a pointer to content, so a table case can tell a missing file from an empty one.
func ptr(content string) *string {
	return &content
}

// mergeAttributeInspector is InspectMergeAttribute and InstallMergeAttribute.
var mergeAttributeInspector = inspector{
	name:    "InspectMergeAttribute",
	path:    hooks.GitattributesPath,
	inspect: hooks.InspectMergeAttribute,
	install: hooks.InstallMergeAttribute,
}

func TestInspectMergeAttribute_FreshTree_ReportsAddedAndWritesNothing(t *testing.T) {
	assertInspectFreshTree(t, mergeAttributeInspector)
}

func TestInspectMergeAttribute_AfterInstall_ReportsPresent(t *testing.T) {
	assertInspectAfterInstall(t, mergeAttributeInspector)
}

func TestInspectMergeAttribute_UnusableFile_FailsAsInstallAndStaysAsItIs(t *testing.T) {
	for _, unusable := range unusableFiles {
		t.Run(unusable.name, func(t *testing.T) {
			assertInspectFailsAsInstall(t, mergeAttributeInspector, unusable.make)
		})
	}
}
