// Package hooks edits the files capcom init hooks capcom into. The agent-settings files run capcom
// prime: the Claude Code settings and the Codex hooks file, which share one hooks shape. Merge is
// the pure JSON edit; Install reads, merges and writes one Target in a working tree. Only the hooks
// member is ever rewritten: every other member keeps its key order and its value its bytes. The
// .gitattributes file hands issue files to the capcom-log merge driver: AppendMergeAttribute is the
// pure line edit, InstallMergeAttribute reads, appends and writes it in a working tree. The project
// apogee config, .apogee/config.yaml, gains a reaction running capcom prime: MergeApogee is the
// YAML edit, made on lines so every other byte is kept, and InstallApogee reads, merges and writes
// it in a working tree. The GitHub Copilot hooks file, .github/hooks/capcom.json, gains a
// sessionStart hook running capcom prime --additional-context: MergeCopilot is the JSON edit, which
// adds a missing version member and keeps every other member as Merge does, and InstallCopilot
// reads, merges and writes it in a working tree. The OMP (oh-my-pi) extension,
// .omp/extensions/capcom.ts, is a module of capcom's own that runs capcom prime: InstallOMP writes
// it whole, and MergeOMP keeps a file that already runs it and refuses any other. The pi extension,
// .pi/extensions/capcom.ts, is another such module, and InstallPi and MergePi treat it the same way.
// Each installer has an inspect variant, Inspect, InspectMergeAttribute, InspectApogee,
// InspectCopilot, InspectOMP and InspectPi, which reads and merges as the installer does and reports
// the same Status without writing anything.
package hooks

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"slices"

	"github.com/airiclenz/capcom/internal/nodefile"
)

// PrimeCommand is the command the Claude Code and Codex hooks, the apogee reaction and the OMP
// and pi extensions run; the GitHub Copilot hook runs it with --additional-context, as
// CopilotPrimeCommand.
const PrimeCommand = "capcom prime"

// Keys and layout of the settings files capcom writes.
const (
	settingsHooksKey  = "hooks"
	hookTypeCommand   = "command"
	settingsIndent    = "  "
	settingsSeparator = ","
)

// Status is what Install, InstallMergeAttribute, InstallApogee, InstallCopilot, InstallOMP or
// InstallPi did to its file, or what its inspect variant finds the installer would do.
type Status string

// Status values of the installers.
const (
	// Added means the file was written, or from an inspect variant would be: at least one settings
	// event gained the capcom prime group, or the .gitattributes line, the apogee reaction or the
	// Copilot sessionStart hook was added, or the OMP or pi extension was written.
	Added Status = "added"
	// Present means every settings event already ran capcom prime, or the .gitattributes line, the
	// apogee reaction, the Copilot sessionStart hook or an OMP or pi extension running it was already
	// there; the file was left as it is, and an inspect variant finds the installer would leave it so.
	Present Status = "present"
)

// Error is a file that cannot be read, a .gitattributes that cannot be replaced, a settings file
// that is not shaped as Claude Code and Codex read it, an apogee config MergeApogee cannot edit,
// a Copilot hooks file MergeCopilot refuses, an OMP extension MergeOMP refuses, or a pi
// extension MergePi refuses.
// Path is the file relative to the working tree root, slash-separated; Line is the 1-based line of
// a JSON or YAML syntax error or of the YAML node at fault, or 0 when no single line is to blame.
type Error struct {
	Path    string
	Line    int
	Message string
}

// Error renders "path:line: message", or "path: message" when the line is unknown.
func (e *Error) Error() string {
	if e.Line > 0 {
		return fmt.Sprintf("%s:%d: %s", e.Path, e.Line, e.Message)
	}
	return fmt.Sprintf("%s: %s", e.Path, e.Message)
}

// settingsHook is one hook of a hook group.
type settingsHook struct {
	Type    string `json:"type"`
	Command string `json:"command"`
}

// hookGroup is one entry of a hook event: a matcher and the hooks it runs.
type hookGroup struct {
	Matcher string         `json:"matcher,omitempty"`
	Hooks   []settingsHook `json:"hooks"`
}

// hookEvent is a hook event and the group capcom adds to it.
type hookEvent struct {
	name  string
	group hookGroup
}

// Target is a settings file the capcom prime hooks are merged into. Path is relative to the
// working tree root, slash-separated.
type Target struct {
	Path   string
	events []hookEvent
}

// Claude is the Claude Code settings file. Its hooks run capcom prime at every session start,
// including a resume, a /clear and the restart after compaction, and at the moment before
// compaction.
var Claude = Target{Path: ".claude/settings.json", events: []hookEvent{
	{name: "SessionStart", group: hookGroup{
		Matcher: "startup|resume|clear|compact",
		Hooks:   []settingsHook{{Type: hookTypeCommand, Command: PrimeCommand}},
	}},
	{name: "PreCompact", group: hookGroup{
		Hooks: []settingsHook{{Type: hookTypeCommand, Command: PrimeCommand}},
	}},
}}

// Codex is the Codex hooks file. Its hooks run capcom prime at every session start, including a
// resume and a /clear, and at the moment before a manual or automatic compaction.
var Codex = Target{Path: ".codex/hooks.json", events: []hookEvent{
	{name: "SessionStart", group: hookGroup{
		Matcher: "startup|resume|clear",
		Hooks:   []settingsHook{{Type: hookTypeCommand, Command: PrimeCommand}},
	}},
	{name: "PreCompact", group: hookGroup{
		Matcher: "manual|auto",
		Hooks:   []settingsHook{{Type: hookTypeCommand, Command: PrimeCommand}},
	}},
}}

// jsonMember is one member of a JSON object, its value kept byte for byte.
type jsonMember struct {
	key   string
	value json.RawMessage
}

// Snippet returns the settings that make target's agent run capcom prime, as a JSON object holding
// only the hooks member, indented two spaces and ending in a line break.
func Snippet(target Target) []byte {
	var hooks []jsonMember
	for _, event := range target.events {
		hooks = append(hooks, jsonMember{event.name, jsonArray([]json.RawMessage{encodeJSON(event.group)})})
	}
	return indentJSON(encodeObject([]jsonMember{{settingsHooksKey, encodeObject(hooks)}}))
}

// Install merges the capcom prime hooks into target's file in the working tree at worktreeRoot,
// creating the file and its directory when missing, and reports whether it wrote the file. The file
// is read through nodefile.ReadRegularFile, so a symlink is never followed and a named pipe never
// blocks. An existing file keeps its permission bits: it is replaced through
// nodefile.ReplaceFileVerbatim, never through nodefile.WriteFileAtomic, which would reset the mode.
// A file that is not a regular file, is larger than 1 MiB, cannot be read or replaced, or that
// Merge refuses fails as *Error naming target.Path and leaves the file untouched; a failed write of
// a new file returns nodefile.WriteFileAtomic's error as is.
func Install(worktreeRoot string, target Target) (Status, error) {
	return installFile(worktreeRoot, target.Path, mergeTarget(target))
}

// Inspect reports what Install would do to target's file in the working tree at worktreeRoot and
// writes nothing: Added when Install would write the file, Present when it would leave it as it
// is. It reads and merges the file as Install does, so it fails with the same *Error on a file
// Install cannot read or Merge refuses; a write failure only Install can meet.
func Inspect(worktreeRoot string, target Target) (Status, error) {
	status, _, err := planFile(worktreeRoot, target.Path, mergeTarget(target))
	return status, err
}

// mergeTarget is Merge for target as a mergeFunc.
func mergeTarget(target Target) mergeFunc {
	return func(content []byte) ([]byte, Status, error) {
		merged, isAdded, err := Merge(content, target)
		if err != nil {
			return nil, "", err
		}
		return merged, statusOf(isAdded), nil
	}
}

// statusOf is Added when an edit added to the file, otherwise Present.
func statusOf(isAdded bool) Status {
	if isAdded {
		return Added
	}
	return Present
}

// mergeFunc is the pure edit of an installer: the merged content of a file and its Status, from
// the file's content, empty for a missing file. On Present, merged is content unchanged.
type mergeFunc func(content []byte) (merged []byte, status Status, err error)

// pendingWrite is the write an installer would make: content to the file at path, shown as
// displayPath, which isMissing when it does not exist yet.
type pendingWrite struct {
	path        string
	displayPath string
	content     []byte
	isMissing   bool
}

// planFile reads the file at displayPath, relative to worktreeRoot and slash-separated, through
// readWorktreeFile and merges its content with merge, writing nothing. It returns the Status and
// the write that would make it so; a read or merge failure returns no Status.
func planFile(worktreeRoot, displayPath string, merge mergeFunc) (Status, pendingWrite, error) {
	path := filepath.Join(worktreeRoot, filepath.FromSlash(displayPath))
	content, isMissing, err := readWorktreeFile(path, displayPath)
	if err != nil {
		return "", pendingWrite{}, err
	}
	merged, status, err := merge(content)
	if err != nil {
		return "", pendingWrite{}, err
	}
	return status, pendingWrite{path: path, displayPath: displayPath, content: merged, isMissing: isMissing}, nil
}

// installFile plans the file at displayPath as planFile does and, when the plan is Added, writes
// it through writeWorktreeFile. It is the read, merge and write every installer shares.
func installFile(worktreeRoot, displayPath string, merge mergeFunc) (Status, error) {
	status, pending, err := planFile(worktreeRoot, displayPath, merge)
	if err != nil || status == Present {
		return status, err
	}
	if err := writeWorktreeFile(pending.path, pending.displayPath, pending.content, pending.isMissing); err != nil {
		return "", err
	}
	return Added, nil
}

// readWorktreeFile reads the file at path, shown as displayPath, through nodefile.ReadRegularFile.
// A missing file is no error: it reports isMissing with no content. Every other failure is an
// *Error naming displayPath; a file that is not a regular file or is larger than 1 MiB says so in
// the guard's own words.
func readWorktreeFile(path, displayPath string) (content []byte, isMissing bool, err error) {
	content, err = nodefile.ReadRegularFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, true, nil
	}
	if err == nil {
		return content, false, nil
	}
	for _, refusal := range []error{nodefile.ErrNotRegular, nodefile.ErrTooLarge} {
		if errors.Is(err, refusal) {
			return nil, false, &Error{Path: displayPath, Message: refusal.Error()}
		}
	}
	return nil, false, &Error{Path: displayPath, Message: err.Error()}
}

// writeWorktreeFile writes content to the file at path, shown as displayPath, that readWorktreeFile
// read. A missing file is created, with its directory, through nodefile.WriteFileAtomic, whose error
// is returned as is: a new file has no bytes, mode or line ending to keep. An existing file is
// replaced through nodefile.ReplaceFileVerbatim, never nodefile.WriteFileAtomic, which would reset
// its mode; a failed replace is an *Error naming displayPath.
func writeWorktreeFile(path, displayPath string, content []byte, isMissing bool) error {
	if isMissing {
		return nodefile.WriteFileAtomic(path, bytes.NewReader(content))
	}
	if err := nodefile.ReplaceFileVerbatim(path, bytes.NewReader(content)); err != nil {
		return &Error{Path: displayPath, Message: err.Error()}
	}
	return nil
}

// Merge adds the capcom prime hook group to each event of target in the settings content, which may
// be empty or null for a missing file. An event that already runs capcom prime is left as it is;
// isAdded reports whether any event changed, and when it is false merged is content unchanged, so a
// second merge changes nothing. The merged file keeps every member other than hooks in key order
// with its value's bytes, re-indented two spaces. It fails as *Error naming target.Path on content
// that is not a JSON object, or whose hooks are not an object of arrays; a syntax error carries
// its line.
func Merge(content []byte, target Target) (merged []byte, isAdded bool, err error) {
	settings, err := decodeObject(content)
	if err != nil {
		return nil, false, settingsFailure(target.Path, content, "", err)
	}
	position := slices.IndexFunc(settings, func(member jsonMember) bool { return member.key == settingsHooksKey })
	var hooks []jsonMember
	if position >= 0 {
		if hooks, err = decodeObject(settings[position].value); err != nil {
			return nil, false, settingsFailure(target.Path, nil, settingsHooksKey, err)
		}
	}

	for _, event := range target.events {
		isEventAdded, err := addHookGroup(target.Path, &hooks, event)
		if err != nil {
			return nil, false, err
		}
		isAdded = isAdded || isEventAdded
	}
	if !isAdded {
		return content, false, nil
	}
	if position >= 0 {
		settings[position].value = encodeObject(hooks)
	} else {
		settings = append(settings, jsonMember{settingsHooksKey, encodeObject(hooks)})
	}
	return indentJSON(encodeObject(settings)), true, nil
}

// addHookGroup appends event's group to the event's array in hooks, read from the settings file at
// path, unless one of its groups already runs capcom prime. Existing groups are kept byte for byte.
func addHookGroup(path string, hooks *[]jsonMember, event hookEvent) (bool, error) {
	position := slices.IndexFunc(*hooks, func(member jsonMember) bool { return member.key == event.name })
	var groups []json.RawMessage
	if position >= 0 {
		if err := json.Unmarshal((*hooks)[position].value, &groups); err != nil {
			return false, &Error{
				Path:    path,
				Message: settingsHooksKey + "." + event.name + " must be an array of hook groups",
			}
		}
	}
	for _, raw := range groups {
		var group hookGroup
		if json.Unmarshal(raw, &group) != nil {
			continue // a group of another shape is not capcom's
		}
		if slices.ContainsFunc(group.Hooks, func(hook settingsHook) bool { return hook.Command == PrimeCommand }) {
			return false, nil
		}
	}

	merged := jsonArray(append(groups, encodeJSON(event.group)))
	if position >= 0 {
		(*hooks)[position].value = merged
	} else {
		*hooks = append(*hooks, jsonMember{event.name, merged})
	}
	return true, nil
}

// errNotObject reports JSON that is not an object.
var errNotObject = errors.New("must be a JSON object")

// decodeObject reads the members of the JSON object content in file order, their values byte for
// byte. Empty content, or null, is an object without members.
func decodeObject(content []byte) ([]jsonMember, error) {
	if trimmed := bytes.TrimSpace(content); len(trimmed) == 0 || string(trimmed) == "null" {
		return nil, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(content))
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return nil, cmp.Or(err, errNotObject)
	}
	var members []jsonMember
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, err
		}
		members = append(members, jsonMember{token.(string), value}) // an object key is a string
	}
	if _, err := decoder.Token(); err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("unexpected data after the JSON object")
	}
	return members, nil
}

// settingsFailure types a settings file that cannot be read as an object: an *Error at path, at
// the line of a syntax error in content. member names the member at fault, if any.
func settingsFailure(path string, content []byte, member string, err error) *Error {
	failure := &Error{Path: path, Message: "invalid settings: " + err.Error()}
	if member != "" {
		failure.Message = member + " " + err.Error()
	}
	var syntax *json.SyntaxError
	if errors.As(err, &syntax) && content != nil {
		failure.Line = 1 + bytes.Count(content[:min(int(syntax.Offset), len(content))], []byte("\n"))
	}
	return failure
}

// encodeObject writes members as a compact JSON object, values verbatim.
func encodeObject(members []jsonMember) json.RawMessage {
	var object bytes.Buffer
	object.WriteString("{")
	for i, member := range members {
		if i > 0 {
			object.WriteString(settingsSeparator)
		}
		object.Write(encodeJSON(member.key))
		object.WriteString(":")
		object.Write(member.value)
	}
	object.WriteString("}")
	return object.Bytes()
}

// jsonArray writes values as a compact JSON array, each verbatim.
func jsonArray(values []json.RawMessage) json.RawMessage {
	array := []byte("[")
	for i, value := range values {
		if i > 0 {
			array = append(array, settingsSeparator...)
		}
		array = append(array, value...)
	}
	return append(array, ']')
}

// encodeJSON encodes value without escaping <, > and &, which settings commands use.
func encodeJSON(value any) json.RawMessage {
	var encoded bytes.Buffer
	encoder := json.NewEncoder(&encoded)
	encoder.SetEscapeHTML(false)
	// The values encoded here are strings and hook groups, which always encode.
	_ = encoder.Encode(value)
	return bytes.TrimSuffix(encoded.Bytes(), []byte("\n"))
}

// indentJSON lays out valid compact or indented JSON two spaces per level, ending in a line break;
// the bytes inside strings and numbers are kept.
func indentJSON(compact json.RawMessage) []byte {
	var indented bytes.Buffer
	// compact is built from valid JSON values, so it always indents.
	_ = json.Indent(&indented, compact, "", settingsIndent)
	indented.WriteString("\n")
	return indented.Bytes()
}
