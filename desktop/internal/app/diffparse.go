package app

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// diffLine is one line of a parsed unified diff. Old/New are its line numbers
// in the old and new file; one of them is 0 when the line exists on only one
// side. The review comment's `file:line` reference reads these, so they must
// be exact. Kind is ' ', '+', '-', or 'b' for a "\ No newline at end of file"
// marker. Folded hides a context line the viewer keeps behind a bar.
type diffLine struct {
	Text   string
	Old    int
	New    int
	Kind   byte
	Folded bool
}

// foldBar is one "N unmodified lines" bar: Count context lines starting at
// Start in the file's Lines, hidden while the bar is collapsed.
type foldBar struct {
	Start, Count int
}

// parsedFileDiff is one file's section of a unified diff. Change is "", "new",
// "deleted" or "rename". Bars are the file's folded context runs, longest
// first; a viewer collapses them all until the user opens one.
type parsedFileDiff struct {
	OldPath, NewPath string
	Change           string
	Lines            []diffLine
	Bars             []foldBar
}

// ChangeType is the one-letter marker of changeLabel, as the server reports
// a diff file: "M", "A", "D", "R" or "".
func (f parsedFileDiff) ChangeType() string {
	switch f.Change {
	case "new":
		return "new"
	case "deleted":
		return "deleted"
	case "rename":
		return "rename-pure"
	}
	return ""
}

// Path is the name shown for the file: the new path, or the old one when the
// file is gone.
func (f parsedFileDiff) Path() string {
	if f.NewPath != "" {
		return f.NewPath
	}
	return f.OldPath
}

// parseUnifiedDiff splits a unified diff into per-file sections. It accepts
// the forms git prints: rename headers, new and deleted files ("/dev/null"),
// "\ No newline at end of file" markers and any number of hunks. Binary
// patches are skipped, leaving their file with no lines.
func parseUnifiedDiff(diff string) []parsedFileDiff {
	var files []parsedFileDiff

	// Split into sections, one per "diff --git" header; a diff with none is
	// one bare section, the form review.getDiffPreview's patches carry.
	var sections []string
	var cur []string
	for _, line := range strings.Split(diff, "\n") {
		if strings.HasPrefix(line, "diff --git ") {
			if len(cur) > 0 {
				sections = append(sections, strings.Join(cur, "\n"))
			}
			cur = []string{line}
			continue
		}
		cur = append(cur, line)
	}
	if len(cur) > 0 {
		sections = append(sections, strings.Join(cur, "\n"))
	}

	for _, section := range sections {
		files = append(files, parseDiffSection(section))
	}
	return files
}

// parseDiffSection parses one file's section of a diff. It takes the git form
// (a "diff --git" header, rename lines and file headers) and the bare form
// (--- and +++ only, as review.getDiffPreview's patches carry), and stops at
// the first hunk line it can place.
func parseDiffSection(section string) parsedFileDiff {
	lines := strings.Split(section, "\n")
	var f parsedFileDiff
	var oldName, newName string
	var inHunk bool
	var oldL, newL int

	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if line == "" && !inHunk {
			continue // the trailing line Split leaves, or blank header padding
		}
		switch {
		case line == "" || line == "diff --git ":
			// nothing
		case strings.HasPrefix(line, "diff --git "):
			oldName, newName = gitDiffPaths(line)
		case strings.HasPrefix(line, "rename from "):
			oldName = strings.TrimPrefix(line, "rename from ")
		case strings.HasPrefix(line, "rename to "):
			newName = strings.TrimPrefix(line, "rename to ")
		case headerMeta(line):
			// mode, rename scores, blob index, binary marker
		case strings.HasPrefix(line, "--- "):
			// the old-file header. In the git form the path already came
			// from "diff --git" and the rename lines, but "/dev/null" there
			// means the file is new, so the header wins. In the bare form
			// this line carries the path.
			if p := stripAB(strings.TrimPrefix(line, "--- ")); p == "/dev/null" {
				oldName = ""
			} else if oldName == "" {
				oldName = p
			}
		case strings.HasPrefix(line, "+++ "):
			// the new-file header, same story
			if p := stripAB(strings.TrimPrefix(line, "+++ ")); p == "/dev/null" {
				newName = ""
			} else if newName == "" {
				newName = p
			}
		case strings.HasPrefix(line, "@@"):
			oldL, newL = hunkLineStart(line)
			inHunk = true
		case !inHunk:
			// noise before the first hunk
		case strings.HasPrefix(line, `\`):
			// "\ No newline at end of file": keep it out of the line numbers
			// so the comment reference stays exact.
			f.Lines = append(f.Lines, diffLine{Text: line, Kind: 'b'})
		case strings.HasPrefix(line, "+"):
			f.Lines = append(f.Lines, diffLine{Text: line, New: newL, Kind: '+'})
			newL++
		case strings.HasPrefix(line, "-"):
			f.Lines = append(f.Lines, diffLine{Text: line, Old: oldL, Kind: '-'})
			oldL++
		default:
			f.Lines = append(f.Lines, diffLine{Text: line, Old: oldL, New: newL, Kind: ' '})
			oldL, newL = oldL+1, newL+1
		}
	}

	f.OldPath, f.NewPath = oldName, newName
	switch {
	case oldName == "" && newName != "":
		f.Change = "new"
	case newName == "" && oldName != "":
		f.Change = "deleted"
	case oldName != "" && newName != "" && oldName != newName:
		f.Change = "rename"
	}
	return f
}

// gitDiffPaths pulls the a/ and b/ paths out of "diff --git a/path b/path".
// Quoted paths with spaces are left unparsed rather than guessed at.
func gitDiffPaths(line string) (oldPath, newPath string) {
	rest := strings.TrimPrefix(line, "diff --git ")
	if strings.Contains(rest, `"`) {
		return "", ""
	}
	a, b, ok := strings.Cut(rest, " ")
	if !ok {
		return "", ""
	}
	return strings.TrimPrefix(a, "a/"), strings.TrimPrefix(b, "b/")
}

// headerMeta is the metadata a "diff --git" section carries between the
// header and the first hunk: mode changes, rename scores, the blob index and
// the binary marker.
func headerMeta(line string) bool {
	for _, p := range []string{
		"new file mode ", "deleted file mode ", "old mode ", "new mode ",
		"similarity index ", "dissimilarity index ", "index ", "Binary files ",
	} {
		if strings.HasPrefix(line, p) {
			return true
		}
	}
	return false
}

func stripAB(p string) string {
	if p == "/dev/null" {
		return p
	}
	return strings.TrimPrefix(p, "b/")
}

// hunkLineStart reads the old and new start line out of "@@ -a,b +c,d @@".
func hunkLineStart(line string) (oldL, newL int) {
	if i := strings.Index(line, "+"); i >= 0 {
		newL = hunkCount(line[i+1:])
	}
	if i := strings.Index(line, "-"); i >= 0 {
		oldL = hunkCount(line[i+1:])
	}
	return oldL, newL
}

func hunkCount(s string) int {
	if i := strings.IndexAny(s, ", @"); i >= 0 {
		s = s[:i]
	}
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// foldContext hides unchanged runs longer than diffFoldMore lines between
// changes, keeping foldPadding context lines around every change, and records
// each run as a bar on the file. It runs once per load, not per frame. A run
// of diffFoldMore or fewer lines stays visible, so folding can never hide a
// change.
const (
	diffFoldMore = 6
	foldPadding  = 3
)

func foldContext(f *parsedFileDiff) {
	if f == nil {
		return
	}
	n := len(f.Lines)
	start := -1
	closeRun := func(end int) {
		if start < 0 || end-start <= diffFoldMore {
			start = -1
			return
		}
		// Keep foldPadding lines of context on each side of the run, so a
		// folded file still shows what changed around the hole. A run whose
		// middle is that small still folds: the bar replaces the hole.
		lo := start + foldPadding
		hi := end - foldPadding
		if hi-lo <= 1 {
			lo, hi = start, end
		}
		for i := lo; i < hi; i++ {
			f.Lines[i].Folded = true
		}
		f.Bars = append(f.Bars, foldBar{Start: lo, Count: hi - lo})
		start = -1
	}
	for i := 0; i < n; i++ {
		if f.Lines[i].Kind == ' ' {
			if start < 0 {
				start = i
			}
			continue
		}
		closeRun(i)
	}
	closeRun(n)
	slices.SortStableFunc(f.Bars, func(a, b foldBar) int { return b.Count - a.Count })
}

// sortTree lists folders first, then files, each group by name, so src/ never
// sorts below README.md.
func sortTree(entries []fileEntry) {
	slices.SortStableFunc(entries, func(a, b fileEntry) int {
		if a.IsDir() != b.IsDir() {
			if a.IsDir() {
				return -1
			}
			return 1
		}
		if filepath.Base(a.Path) < filepath.Base(b.Path) {
			return -1
		}
		return 1
	})
}

