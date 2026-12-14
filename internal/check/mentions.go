package check

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/airiclenz/capcom/internal/issue"
	"github.com/airiclenz/capcom/internal/knowledge"
	"github.com/airiclenz/capcom/internal/nearest"
	"github.com/airiclenz/capcom/internal/nodestore"
	"github.com/airiclenz/capcom/internal/rawfm"
	"github.com/airiclenz/capcom/internal/store"
	"github.com/airiclenz/capcom/internal/tree"
)

// danglingMentionWarning is the warning for one backticked near miss of an item id: the file
// relative to the working tree root, the line, the token and the closest id or Alias.
const danglingMentionWarning = "%s:%d: `%s` names no issue or Note; closest: %s"

// idShape matches a token shaped like an item id: lowercase words of letters and digits joined by
// hyphens, at least two of them, so a single plain word is never taken for an id.
var idShape = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)+$`)

// mentionSource is what MentionWarnings keeps of one issue or Note file it read.
type mentionSource struct {
	// data is the file's raw text.
	data []byte
	// rawAliases are the aliases of a file that does not parse, read from its raw frontmatter
	// (rawfm.Aliases); a parsed file's aliases are on its tree node.
	rawAliases []string
	// isScanned reports that the file parses and its body is scanned for mentions: an open issue,
	// or any Note.
	isScanned bool
}

// mention is one backticked id-shaped token of a body, with the 1-based file line it sits on.
type mention struct {
	line  int
	token string
}

// MentionWarnings returns one warning for every backticked near miss of an item id in the body of
// an open issue or of a Note of the opened store s: an inline code span whose whole text is shaped
// like an id, names no issue (in either root), Note or Alias, and lies within
// nearest.SuggestionDistance edits of one. A candidate equal to the token once the digits are
// removed from both (adr-0076 beside adr-0016) is no near miss, and a span inside a fenced code
// block is not read. Each warning names the file, the line, the token and the closest id or Alias,
// the first by name on a tie; they are ordered by path, then line.
//
// An issue is open when its parsed status is in no closed category, whichever root holds it. A
// file that does not parse is scanned for nothing and gives no warning (it is a problem already),
// but its id and the aliases of its raw frontmatter still count as names. A warning is no Problem:
// Run does not report it. MentionWarnings reads the files as Run does and fails where Run fails,
// when a store file or directory cannot be read.
func MentionWarnings(s *store.Store) ([]string, error) {
	// The checker is used for its reads alone: the problems it records are Run's to report.
	run := checker{store: s}
	sources := map[string]mentionSource{}
	isOpen := func(found issue.Issue) bool {
		category, _ := s.Config.CategoryOf(found.Status)
		return !category.IsClosed()
	}
	issueTree, err := run.loadTree(s.IssueRoots(), "issue",
		readMentionSources(&run, nodestore.IssueReader(s.Config), isOpen, sources), noAliasesLine)
	if err != nil {
		return nil, err
	}
	isNote := func(knowledge.Note) bool { return true }
	noteTree, err := run.loadTree([]string{s.KnowledgeDir()}, "Note",
		readMentionSources(&run, nodestore.NoteReader(), isNote, sources), noAliasesLine)
	if err != nil {
		return nil, err
	}

	every := slices.Concat(issueTree.Nodes(), issueTree.LeftOut(), noteTree.Nodes(), noteTree.LeftOut())
	isName := map[string]bool{}
	for _, node := range every {
		isName[node.ID] = true
		for _, alias := range slices.Concat(node.Aliases, sources[node.Path].rawAliases) {
			isName[alias] = true
		}
	}
	names := make([]string, 0, len(isName))
	for name := range isName {
		names = append(names, name)
	}
	slices.Sort(names)

	scanned := slices.Concat(issueTree.Nodes(), noteTree.Nodes())
	slices.SortFunc(scanned, func(a, b tree.Node) int { return cmp.Compare(s.Relative(a.Path), s.Relative(b.Path)) })
	closest := map[string]string{}
	var warnings []string
	for _, node := range scanned {
		source := sources[node.Path]
		if !source.isScanned {
			continue
		}
		for _, found := range bodyMentions(source.data) {
			if isName[found.token] {
				continue
			}
			near, isScored := closest[found.token]
			if !isScored {
				near = nearMiss(found.token, names)
				closest[found.token] = near
			}
			if near != "" {
				warnings = append(warnings, fmt.Sprintf(danglingMentionWarning, s.Relative(node.Path), found.line, found.token, near))
			}
		}
	}
	return warnings, nil
}

// noAliasesLine is the aliasesLine of MentionWarnings' tree loads: the alias problems those loads
// record are Run's to report, so their lines are never read.
func noAliasesLine(string) int { return 0 }

// readMentionSources returns the alias function of a MentionWarnings tree load: it reads each file
// with reader, records it in sources under its path, scanned when it parses and isScanned holds for
// the node it parses to, and hands the tree the aliases of a parsed file, as Run's own loads do. A
// file that does not parse hands the tree none, as in Run, and keeps the aliases of its raw
// frontmatter in sources instead. loadTree calls it concurrently: the file is read and decoded
// unlocked, and sources is written holding c.mu.
func readMentionSources[T any](
	c *checker,
	reader nodestore.Reader[T],
	isScanned func(T) bool,
	sources map[string]mentionSource,
) tree.AliasFunc {
	return func(path string) ([]string, error) {
		data, isRead, err := c.readFile(path)
		if !isRead {
			return nil, err
		}
		reading := reader.Decode(c.store.Relative(path), data)
		source := mentionSource{data: data}
		if reading.IsParsed() {
			source.isScanned = isScanned(reading.Node)
		} else {
			source.rawAliases = rawfm.Aliases(data)
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		sources[path] = source
		if !reading.IsParsed() {
			return nil, nil
		}
		return reading.Aliases, nil
	}
}

// bodyMentions returns the backticked id-shaped tokens of the body of the issue or Note file data,
// in file order: each inline code span on a body line outside any fenced code block whose whole
// text is shaped like an id (idShape).
func bodyMentions(data []byte) []mention {
	lines := strings.Split(string(data), "\n")
	for index, line := range lines {
		lines[index] = strings.TrimSuffix(line, "\r")
	}
	start := rawfm.BodyStart(lines)
	isCode := rawfm.ClosedCodeLines(lines, start)
	var mentions []mention
	for index := start; index < len(lines); index++ {
		if isCode[index] {
			continue
		}
		for _, span := range codeSpans(lines[index]) {
			if idShape.MatchString(span) {
				mentions = append(mentions, mention{line: index + 1, token: span})
			}
		}
	}
	return mentions
}

// codeSpans returns the text of each inline code span of line, in order: the text between a run of
// backticks and the next run of exactly as many. A run no later run closes is plain text.
func codeSpans(line string) []string {
	var spans []string
	for index := 0; index < len(line); {
		if line[index] != '`' {
			index++
			continue
		}
		length := backtickRun(line, index)
		closer := closingRun(line, index+length, length)
		if closer < 0 {
			index += length
			continue
		}
		spans = append(spans, line[index+length:closer])
		index = closer + length
	}
	return spans
}

// backtickRun returns the length of the run of backticks of line starting at index start.
func backtickRun(line string, start int) int {
	end := start
	for end < len(line) && line[end] == '`' {
		end++
	}
	return end - start
}

// closingRun returns the index of the first run of exactly length backticks of line at or after
// index from, or -1 when there is none.
func closingRun(line string, from int, length int) int {
	for index := from; index < len(line); {
		if line[index] != '`' {
			index++
			continue
		}
		run := backtickRun(line, index)
		if run == length {
			return index
		}
		index += run
	}
	return -1
}

// nearMiss returns the name of names, sorted, closest to token within nearest.SuggestionDistance
// edits, the first on a tie, or "" when none is that close. A name whose length differs from the
// token's by more than that distance is passed over unscored, and so is one equal to the token once
// the digits are removed from both: ids that differ in their numbers alone are distinct items.
func nearMiss(token string, names []string) string {
	tokenLength := utf8.RuneCountInString(token)
	bare := withoutDigits(token)
	best, bestDistance := "", nearest.SuggestionDistance+1
	for _, name := range names {
		lengthGap := utf8.RuneCountInString(name) - tokenLength
		if lengthGap > nearest.SuggestionDistance || -lengthGap > nearest.SuggestionDistance {
			continue
		}
		if withoutDigits(name) == bare {
			continue
		}
		if distance := nearest.EditDistance(token, name); distance < bestDistance {
			best, bestDistance = name, distance
		}
	}
	return best
}

// withoutDigits returns word with its ASCII digits removed.
func withoutDigits(word string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return -1
		}
		return r
	}, word)
}
