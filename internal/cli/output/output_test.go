package output

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/airiclenz/capcom/internal/elsewhere"
	"github.com/airiclenz/capcom/internal/termsafe"
)

func decodeEnvelope(t *testing.T, stdout string) map[string]any {
	t.Helper()
	var envelope map[string]any
	if err := json.Unmarshal([]byte(stdout), &envelope); err != nil {
		t.Fatalf("stdout is not a JSON envelope: %v\n%s", err, stdout)
	}
	return envelope
}

func TestJSONRenderer_Render_CarriesMatchOnlyWhenSet(t *testing.T) {
	cases := []struct {
		match     string
		wantMatch any
	}{
		{MatchAny, "any"},
		{MatchAll, "all"},
		{"", nil},
	}
	for _, testCase := range cases {
		var stdout bytes.Buffer

		err := NewRenderer(FormatJSON, &stdout, nil).Render(Result{Kind: "search", Match: testCase.match})

		envelope := decodeEnvelope(t, stdout.String())
		if gotMatch, hasMatch := envelope["match"]; err != nil || gotMatch != testCase.wantMatch ||
			hasMatch != (testCase.wantMatch != nil) {
			t.Errorf("Match %q: err = %v envelope = %v, want match %v", testCase.match, err, envelope, testCase.wantMatch)
		}
	}
}

func TestKVRenderer_Render_ClosesEveryRecordWithStatus(t *testing.T) {
	var stdout bytes.Buffer
	result := Result{
		Warnings: []string{"index rebuilt"},
		KV: []KVRecord{
			{Pairs: []KVPair{{Key: "ID", Value: "first-issue"}, {Key: "TITLE", Value: "two\nlines"}}},
			{Pairs: []KVPair{{Key: "ID", Value: "missing-issue"}}, Status: string(CodeNotFound)},
		},
	}

	err := NewRenderer(FormatKV, &stdout, nil).Render(result)

	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	want := "WARNING=index rebuilt\n" +
		"ID=first-issue\nTITLE=two lines\nSTATUS=ok\n" +
		"ID=missing-issue\nSTATUS=not_found\n"
	if stdout.String() != want {
		t.Errorf("output = %q, want %q", stdout.String(), want)
	}
}

func TestTextRenderer_Render_WritesWarningsBeforeResult(t *testing.T) {
	var stdout, stderr bytes.Buffer

	err := NewRenderer(FormatText, &stdout, &stderr).Render(Result{Text: "done\n", Warnings: []string{"a.md:3: bad"}})

	if err != nil || stderr.Len() != 0 {
		t.Fatalf("err = %v stderr = %q", err, stderr.String())
	}
	if want := "warning: a.md:3: bad\ndone\n"; stdout.String() != want {
		t.Errorf("stdout = %q, want %q", stdout.String(), want)
	}
}

func TestTextRenderer_Render_KeepsElsewhereAndFailureAfterResult(t *testing.T) {
	var stdout, stderr bytes.Buffer
	result := Result{
		Text:      "done\n",
		Elsewhere: []elsewhere.Entry{{ID: "login", Branch: "feature", Change: elsewhere.Added}},
		Warnings:  []string{"a.md:3: bad"},
		Failure:   &Error{Code: CodeNotFound, Message: "issue gone not found"},
	}

	err := NewRenderer(FormatText, &stdout, &stderr).Render(result)

	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if want := "warning: a.md:3: bad\ndone\nelsewhere: login: added on feature (unmerged)\n"; stdout.String() != want {
		t.Errorf("stdout = %q, want %q", stdout.String(), want)
	}
	if want := "capcom: issue gone not found\nhint: capcom search <text>\n"; stderr.String() != want {
		t.Errorf("stderr = %q, want %q", stderr.String(), want)
	}
}

func TestTextRenderer_Render_WritesNoticeToStderrAfterResult(t *testing.T) {
	var stdout, stderr bytes.Buffer
	result := Result{
		Text:      "done\n",
		Elsewhere: []elsewhere.Entry{{ID: "login", Branch: "feature", Change: elsewhere.Added}},
		Notice:    "nothing to show",
	}

	err := NewRenderer(FormatText, &stdout, &stderr).Render(result)

	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if want := "done\nelsewhere: login: added on feature (unmerged)\n"; stdout.String() != want {
		t.Errorf("stdout = %q, want %q", stdout.String(), want)
	}
	if want := "nothing to show\n"; stderr.String() != want {
		t.Errorf("stderr = %q, want %q", stderr.String(), want)
	}
}

func TestRender_Notice_OmittedByJSONAndKV(t *testing.T) {
	cases := []struct {
		name   string
		format OutputFormat
		want   string
	}{
		{"json", FormatJSON, `{"schema":1,"kind":"ready","data":[],"elsewhere":[],"warnings":[]}` + "\n"},
		{"kv", FormatKV, ""},
	}
	for _, current := range cases {
		t.Run(current.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			result := Result{Kind: "ready", Data: []string{}, KV: []KVRecord{}, Notice: "nothing to show"}

			err := NewRenderer(current.format, &stdout, &stderr).Render(result)

			if err != nil {
				t.Fatalf("Render: %v", err)
			}
			if stdout.String() != current.want || stderr.Len() != 0 {
				t.Errorf("stdout = %q stderr = %q, want stdout %q", stdout.String(), stderr.String(), current.want)
			}
		})
	}
}

func TestJSONRenderer_RenderError_CarriesLocation(t *testing.T) {
	var stdout bytes.Buffer
	failure := &Error{Code: CodeInvalid, Message: "unknown key", Path: "issue.md", Line: 4}

	err := NewRenderer(FormatJSON, &stdout, nil).RenderError(failure)

	if err != nil {
		t.Fatalf("RenderError: %v", err)
	}
	errorBody := decodeEnvelope(t, stdout.String())["error"].(map[string]any)
	if errorBody["path"] != "issue.md" || errorBody["line"] != float64(4) {
		t.Errorf("error = %v, want path issue.md line 4", errorBody)
	}
}

func TestRenderError_Suggestion_ReportedInEveryFormat(t *testing.T) {
	failure := &Error{Code: CodeInvalid, Message: `unknown command "shwo" for "capcom know"`, Suggestion: "know show"}
	cases := []struct {
		name   string
		format OutputFormat
		want   string
	}{
		{"text", FormatText, "capcom: unknown command \"shwo\" for \"capcom know\"; did you mean know show?\nhint: capcom --help\n"},
		{"kv", FormatKV, "MESSAGE=unknown command \"shwo\" for \"capcom know\"\nSUGGESTION=know show\nHINT=capcom --help\nSTATUS=invalid\n"},
		{"json", FormatJSON, `"suggestion":"know show"`},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			var written bytes.Buffer

			err := NewRenderer(testCase.format, &written, &written).RenderError(failure)

			if err != nil {
				t.Fatalf("RenderError: %v", err)
			}
			got := written.String()
			isMatch := got == testCase.want
			if testCase.format == FormatJSON {
				isMatch = bytes.Contains(written.Bytes(), []byte(testCase.want))
			}
			if !isMatch {
				t.Errorf("output = %q, want %q", got, testCase.want)
			}
		})
	}
}

func TestRenderError_NoSuggestion_OmitsIt(t *testing.T) {
	failure := &Error{Code: CodeInvalid, Message: "bad"}
	cases := []struct {
		name   string
		format OutputFormat
		absent string
	}{
		{"text", FormatText, "did you mean"},
		{"kv", FormatKV, "SUGGESTION="},
		{"json", FormatJSON, `"suggestion"`},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			var written bytes.Buffer

			err := NewRenderer(testCase.format, &written, &written).RenderError(failure)

			if err != nil {
				t.Fatalf("RenderError: %v", err)
			}
			if bytes.Contains(written.Bytes(), []byte(testCase.absent)) {
				t.Errorf("output = %q, want no %q", written.String(), testCase.absent)
			}
		})
	}
}

func TestRenderError_SuggestionsAndValid_ReportedInEveryFormat(t *testing.T) {
	cases := []struct {
		name    string
		failure *Error
		format  OutputFormat
		want    string
	}{
		{
			"text one suggestion",
			&Error{Code: CodeNotFound, Message: `id "logn" not found`, Suggestions: []string{"login"}},
			FormatText,
			"capcom: id \"logn\" not found; did you mean login?\nhint: capcom search <text>\n",
		},
		{
			"text two suggestions",
			&Error{Code: CodeNotFound, Message: `id "logn" not found`, Suggestions: []string{"login", "logout"}},
			FormatText,
			"capcom: id \"logn\" not found; did you mean login or logout?\nhint: capcom search <text>\n",
		},
		{
			"text three suggestions",
			&Error{
				Code:        CodeNotFound,
				Message:     `id "logn" not found`,
				Suggestions: []string{"login", "logout", "log"},
			},
			FormatText,
			"capcom: id \"logn\" not found; did you mean login, logout or log?\nhint: capcom search <text>\n",
		},
		{
			"text valid",
			&Error{Code: CodeInvalid, Message: `unknown type "bgu"`, Valid: []string{"bug", "feature", "task"}},
			FormatText,
			"capcom: unknown type \"bgu\"; use one of: bug, feature, task\nhint: capcom --help\n",
		},
		{
			"kv one suggestion",
			&Error{Code: CodeNotFound, Message: `id "logn" not found`, Suggestions: []string{"login"}},
			FormatKV,
			"MESSAGE=id \"logn\" not found\nSUGGESTIONS=login\nHINT=capcom search <text>\nSTATUS=not_found\n",
		},
		{
			"kv two suggestions",
			&Error{Code: CodeNotFound, Message: `id "logn" not found`, Suggestions: []string{"login", "logout"}},
			FormatKV,
			"MESSAGE=id \"logn\" not found\nSUGGESTIONS=login,logout\nHINT=capcom search <text>\nSTATUS=not_found\n",
		},
		{
			"kv three suggestions",
			&Error{
				Code:        CodeNotFound,
				Message:     `id "logn" not found`,
				Suggestions: []string{"login", "logout", "log"},
			},
			FormatKV,
			"MESSAGE=id \"logn\" not found\nSUGGESTIONS=login,logout,log\nHINT=capcom search <text>\nSTATUS=not_found\n",
		},
		{
			"kv valid",
			&Error{Code: CodeInvalid, Message: `unknown status "opne"`, Valid: []string{"open (open)", "done (closed)"}},
			FormatKV,
			"MESSAGE=unknown status \"opne\"\nVALID=open (open),done (closed)\nHINT=capcom --help\nSTATUS=invalid\n",
		},
		{
			"kv every hint",
			&Error{
				Code:        CodeInvalid,
				Message:     "x",
				Suggestion:  "--status",
				Suggestions: []string{"login"},
				Valid:       []string{"bug"},
			},
			FormatKV,
			"MESSAGE=x\nSUGGESTION=--status\nSUGGESTIONS=login\nVALID=bug\nHINT=capcom --help\nSTATUS=invalid\n",
		},
		{
			"json one suggestion",
			&Error{Code: CodeNotFound, Message: "x", Suggestions: []string{"login"}},
			FormatJSON,
			`"error":{"code":"not_found","message":"x","suggestions":["login"],"hint":"capcom search <text>"}`,
		},
		{
			"json two suggestions",
			&Error{Code: CodeNotFound, Message: "x", Suggestions: []string{"login", "logout"}},
			FormatJSON,
			`"error":{"code":"not_found","message":"x","suggestions":["login","logout"],"hint":"capcom search <text>"}`,
		},
		{
			"json three suggestions",
			&Error{Code: CodeNotFound, Message: "x", Suggestions: []string{"login", "logout", "log"}},
			FormatJSON,
			`"error":{"code":"not_found","message":"x","suggestions":["login","logout","log"],"hint":"capcom search <text>"}`,
		},
		{
			"json valid",
			&Error{Code: CodeInvalid, Message: "x", Valid: []string{"bug", "task"}},
			FormatJSON,
			`"error":{"code":"invalid","message":"x","valid":["bug","task"],"hint":"capcom --help"}`,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			var written bytes.Buffer

			err := NewRenderer(testCase.format, &written, &written).RenderError(testCase.failure)

			if err != nil {
				t.Fatalf("RenderError: %v", err)
			}
			got := written.String()
			isMatch := got == testCase.want
			if testCase.format == FormatJSON {
				isMatch = bytes.Contains(written.Bytes(), []byte(testCase.want))
			}
			if !isMatch {
				t.Errorf("output = %q, want %q", got, testCase.want)
			}
		})
	}
}

func TestRenderError_EmptyHintLists_RenderAsWithout(t *testing.T) {
	cases := []struct {
		name   string
		format OutputFormat
		want   string
	}{
		{"text", FormatText, "capcom: bad\nhint: capcom --help\n"},
		{"kv", FormatKV, "MESSAGE=bad\nHINT=capcom --help\nSTATUS=invalid\n"},
		{
			"json",
			FormatJSON,
			`{"schema":1,"kind":"error","error":{"code":"invalid","message":"bad","hint":"capcom --help"},"elsewhere":[],"warnings":[]}` + "\n",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			failure := &Error{Code: CodeInvalid, Message: "bad", Suggestions: []string{}, Valid: []string{}}
			var written bytes.Buffer

			err := NewRenderer(testCase.format, &written, &written).RenderError(failure)

			if err != nil {
				t.Fatalf("RenderError: %v", err)
			}
			if written.String() != testCase.want {
				t.Errorf("output = %q, want %q", written.String(), testCase.want)
			}
		})
	}
}

// controlInput carries ESC (a screen clear), a lone byte 0x9b, the C1 control U+009B and BEL,
// then the TAB and LF that text output keeps.
const (
	controlInput   = "a\x1b[2Jb\x9bc\u009bd\x07e\tf\ng"
	controlEscaped = `a\x1b[2Jb\x9bc\x9bd\x07e` + "\tf\ng"
)

func TestTextRenderer_ControlCharacters_EscapedInEveryStream(t *testing.T) {
	cases := []struct {
		name       string
		result     Result
		wantStdout string
		wantStderr string
	}{
		{
			name:       "text",
			result:     Result{Text: controlInput + "\n"},
			wantStdout: controlEscaped + "\n",
		},
		{
			name:       "elsewhere entry",
			result:     Result{Elsewhere: []elsewhere.Entry{{ID: "login", Branch: controlInput, Change: elsewhere.Added}}},
			wantStdout: textElsewhereLabel + "login: added on " + controlEscaped + " (unmerged)\n",
		},
		{
			name:       "warning",
			result:     Result{Warnings: []string{controlInput}},
			wantStdout: textWarnLabel + controlEscaped + "\n",
		},
		{
			name:       "notice",
			result:     Result{Notice: controlInput},
			wantStderr: controlEscaped + "\n",
		},
		{
			name:       "failure",
			result:     Result{Failure: &Error{Code: CodeNotFound, Message: controlInput}},
			wantStderr: "capcom: " + controlEscaped + "\nhint: capcom search <text>\n",
		},
	}
	for _, current := range cases {
		t.Run(current.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer

			err := NewRenderer(FormatText, &stdout, &stderr).Render(current.result)

			if err != nil {
				t.Fatalf("Render: %v", err)
			}
			if stdout.String() != current.wantStdout {
				t.Errorf("stdout = %q, want %q", stdout.String(), current.wantStdout)
			}
			if stderr.String() != current.wantStderr {
				t.Errorf("stderr = %q, want %q", stderr.String(), current.wantStderr)
			}
		})
	}

	t.Run("RenderError", func(t *testing.T) {
		var stderr bytes.Buffer

		err := NewRenderer(FormatText, nil, &stderr).RenderError(&Error{Code: CodeInvalid, Message: controlInput})

		if err != nil {
			t.Fatalf("RenderError: %v", err)
		}
		if want := "capcom: " + controlEscaped + "\nhint: capcom --help\n"; stderr.String() != want {
			t.Errorf("stderr = %q, want %q", stderr.String(), want)
		}
	})
}

func TestJSONRenderer_ControlCharacters_PassedVerbatim(t *testing.T) {
	// rawValue is valid UTF-8, so the JSON round trip can carry it unchanged.
	const rawValue = "a\x1b[2Jb\u009bc\x07d\te"
	result := Result{
		Kind:      "issue",
		Data:      map[string]string{"title": rawValue},
		Text:      rawValue,
		Elsewhere: []elsewhere.Entry{{ID: "login", Branch: rawValue, Change: elsewhere.Added, Path: "login.md"}},
		Warnings:  []string{rawValue},
	}
	failure := &Error{Code: CodeInvalid, Message: rawValue}

	t.Run("json result", func(t *testing.T) {
		var stdout bytes.Buffer

		err := NewRenderer(FormatJSON, &stdout, nil).Render(result)

		if err != nil {
			t.Fatalf("Render: %v", err)
		}
		envelope := decodeEnvelope(t, stdout.String())
		if title := envelope["data"].(map[string]any)["title"]; title != rawValue {
			t.Errorf("data.title = %q, want %q", title, rawValue)
		}
		if branch := envelope["elsewhere"].([]any)[0].(map[string]any)["branch"]; branch != rawValue {
			t.Errorf("elsewhere[0].branch = %q, want %q", branch, rawValue)
		}
		if warning := envelope["warnings"].([]any)[0]; warning != rawValue {
			t.Errorf("warnings[0] = %q, want %q", warning, rawValue)
		}
	})

	t.Run("json failure", func(t *testing.T) {
		var stdout bytes.Buffer

		err := NewRenderer(FormatJSON, &stdout, nil).RenderError(failure)

		if err != nil {
			t.Fatalf("RenderError: %v", err)
		}
		if message := decodeEnvelope(t, stdout.String())["error"].(map[string]any)["message"]; message != rawValue {
			t.Errorf("error.message = %q, want %q", message, rawValue)
		}
	})
}

func TestKVRenderer_ControlCharacters_Escaped(t *testing.T) {
	// rawValue has no line break, so its --kv form is exactly termsafe.Escape(rawValue).
	const rawValue = "a\x1b[2Jb\u009bc\x07d\te"
	escapedValue := termsafe.Escape(rawValue)

	t.Run("kv result", func(t *testing.T) {
		var stdout bytes.Buffer
		result := Result{
			KV:       []KVRecord{{Pairs: []KVPair{{Key: "TITLE", Value: rawValue}}}},
			Warnings: []string{rawValue},
		}

		err := NewRenderer(FormatKV, &stdout, nil).Render(result)

		if err != nil {
			t.Fatalf("Render: %v", err)
		}
		want := "WARNING=" + escapedValue + "\nTITLE=" + escapedValue + "\nSTATUS=ok\n"
		if stdout.String() != want {
			t.Errorf("stdout = %q, want %q", stdout.String(), want)
		}
	})

	t.Run("kv failure", func(t *testing.T) {
		var stdout bytes.Buffer

		err := NewRenderer(FormatKV, &stdout, nil).RenderError(&Error{Code: CodeInvalid, Message: rawValue})

		if err != nil {
			t.Fatalf("RenderError: %v", err)
		}
		if want := "MESSAGE=" + escapedValue + "\nHINT=capcom --help\nSTATUS=invalid\n"; stdout.String() != want {
			t.Errorf("stdout = %q, want %q", stdout.String(), want)
		}
	})

	t.Run("line break flattened before escaping", func(t *testing.T) {
		var stdout bytes.Buffer
		result := Result{KV: []KVRecord{{Pairs: []KVPair{{Key: "TITLE", Value: "\x1b[2J \u009b a\r\nb"}}}}}

		err := NewRenderer(FormatKV, &stdout, nil).Render(result)

		if err != nil {
			t.Fatalf("Render: %v", err)
		}
		if want := `TITLE=\x1b[2J \x9b a b` + "\nSTATUS=ok\n"; stdout.String() != want {
			t.Errorf("stdout = %q, want %q", stdout.String(), want)
		}
		if strings.Contains(stdout.String(), "\x1b") {
			t.Errorf("stdout = %q, carries a raw ESC", stdout.String())
		}
	})

	t.Run("failure with an OSC sequence", func(t *testing.T) {
		var stdout bytes.Buffer

		err := NewRenderer(FormatKV, &stdout, nil).RenderError(&Error{Code: CodeInvalid, Message: "\x1b]0;x\x07"})

		if err != nil {
			t.Fatalf("RenderError: %v", err)
		}
		if strings.ContainsAny(stdout.String(), "\x1b\x07") {
			t.Errorf("stdout = %q, carries a raw ESC or BEL", stdout.String())
		}
	})
}

func TestRenderError_Hint_ReportedInEveryFormat(t *testing.T) {
	defaulted := Errorf(CodeNotFound, "gone")
	overridden := &Error{Code: CodeConflict, Message: "stale", Hint: "capcom show login"}
	named := Errorf(CodeInvalid, "bad").WithCommand("capcom update")
	cases := []struct {
		name    string
		failure *Error
		format  OutputFormat
		want    string
	}{
		{"text default", defaulted, FormatText, "capcom: gone\nhint: capcom search <text>\n"},
		{"text override", overridden, FormatText, "capcom: stale\nhint: capcom show login\n"},
		{"text command", named, FormatText, "capcom: bad\nhint: capcom update --help\n"},
		{"kv default", defaulted, FormatKV, "MESSAGE=gone\nHINT=capcom search <text>\nSTATUS=not_found\n"},
		{"kv override", overridden, FormatKV, "MESSAGE=stale\nHINT=capcom show login\nSTATUS=conflict\n"},
		{"kv command", named, FormatKV, "MESSAGE=bad\nHINT=capcom update --help\nSTATUS=invalid\n"},
		{"json default", defaulted, FormatJSON, `"error":{"code":"not_found","message":"gone","hint":"capcom search <text>"}`},
		{"json override", overridden, FormatJSON, `"error":{"code":"conflict","message":"stale","hint":"capcom show login"}`},
		{"json command", named, FormatJSON, `"error":{"code":"invalid","message":"bad","hint":"capcom update --help"}`},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			var written bytes.Buffer

			err := NewRenderer(testCase.format, &written, &written).RenderError(testCase.failure)

			if err != nil {
				t.Fatalf("RenderError: %v", err)
			}
			got := written.String()
			isMatch := got == testCase.want
			if testCase.format == FormatJSON {
				isMatch = bytes.Contains(written.Bytes(), []byte(testCase.want))
			}
			if !isMatch {
				t.Errorf("output = %q, want %q", got, testCase.want)
			}
		})
	}
}
