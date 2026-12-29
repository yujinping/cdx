package syntax

import (
	"strconv"
	"strings"

	"github.com/vivaui/viva/components"
)

// Diff is the desktop's reading of a unified git diff. Viva's diff component
// compares two texts, so the raw git diff is folded back into a left/right pair
// here (hunk headers dropped, context kept on both sides) along with the facts
// the UI shows next to it: rename source, binary flag, and +/- line counts.
type Diff struct {
	Language    string
	Left        string
	Right       string
	Added       int
	Removed     int
	Binary      bool
	RenamedFrom string
	NewFile     bool
	DeletedFile bool
	Hunks       int
}

// ParseGitDiff folds a unified diff into Diff. It accepts any subset of hunks
// and ignores index/mode headers it does not need.
func ParseGitDiff(raw string) Diff {
	var d Diff
	var left, right []string
	normalized := strings.TrimSuffix(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	for _, line := range strings.Split(normalized, "\n") {
		switch {
		case strings.HasPrefix(line, "diff --git "):
			// new file of the diff: nothing else to read from this line
		case strings.HasPrefix(line, "similarity index"), strings.HasPrefix(line, "index "),
			strings.HasPrefix(line, "old mode"), strings.HasPrefix(line, "new mode"):
		case strings.HasPrefix(line, "new file mode"):
			d.NewFile = true
		case strings.HasPrefix(line, "deleted file mode"):
			d.DeletedFile = true
		case strings.HasPrefix(line, "rename from "):
			d.RenamedFrom = strings.TrimSpace(strings.TrimPrefix(line, "rename from "))
		case strings.HasPrefix(line, "rename to "):
		case strings.HasPrefix(line, "Binary files ") || strings.HasPrefix(line, "GIT binary patch"):
			d.Binary = true
		case strings.HasPrefix(line, "@@"):
			d.Hunks++
		case strings.HasPrefix(line, "--- "), strings.HasPrefix(line, "+++ "):
		case strings.HasPrefix(line, "+"):
			right = append(right, line[1:])
			d.Added++
		case strings.HasPrefix(line, "-"):
			left = append(left, line[1:])
			d.Removed++
		case strings.HasPrefix(line, "\\ No newline"):
		default:
			// context line: present on both sides (also the empty trailing line)
			text := line
			if strings.HasPrefix(text, " ") {
				text = text[1:]
			}
			left = append(left, text)
			right = append(right, text)
		}
	}
	d.Left = strings.Join(left, "\n")
	d.Right = strings.Join(right, "\n")
	return d
}

// Result converts a parsed diff into Viva's code diff result for the given file
// path. Binary diffs return an empty result with Added/Removed still counted.
func (d Diff) Result(path string) components.CodeDiffResult {
	lang := LanguageForPath(path)
	res := components.DiffCodeLines(d.Left, d.Right)
	_ = lang
	return res
}

// HunkHeader is the parsed "@@ -a,b +c,d @@" line the UI shows as a separator.
type HunkHeader struct {
	OldStart, OldLines int
	NewStart, NewLines int
}

// ParseHunkHeader parses a unified diff hunk header.
func ParseHunkHeader(line string) (HunkHeader, bool) {
	if !strings.HasPrefix(line, "@@") {
		return HunkHeader{}, false
	}
	fields := strings.Fields(line)
	if len(fields) < 3 {
		return HunkHeader{}, false
	}
	old, ok1 := parseRange(fields[1], '-')
	newRange, ok2 := parseRange(fields[2], '+')
	if !ok1 || !ok2 {
		return HunkHeader{}, false
	}
	return HunkHeader{OldStart: old[0], OldLines: old[1], NewStart: newRange[0], NewLines: newRange[1]}, true
}

func parseRange(s string, sign byte) ([2]int, bool) {
	if len(s) == 0 || s[0] != sign {
		return [2]int{}, false
	}
	s = s[1:]
	parts := strings.SplitN(s, ",", 2)
	start, err := strconv.Atoi(parts[0])
	if err != nil {
		return [2]int{}, false
	}
	lines := 1
	if len(parts) == 2 {
		lines, err = strconv.Atoi(parts[1])
		if err != nil {
			return [2]int{}, false
		}
	}
	return [2]int{start, lines}, true
}

// DiffRowsFor renders a diff for one file, preferring the parsed git text and
// falling back to a two-text comparison (used when the server sends old/new
// contents instead of a unified diff).
func DiffRowsFor(path, rawDiff, oldText, newText string) components.CodeDiffResult {
	if strings.TrimSpace(rawDiff) != "" {
		return ParseGitDiff(rawDiff).Result(path)
	}
	return components.DiffCodeLines(oldText, newText)
}
