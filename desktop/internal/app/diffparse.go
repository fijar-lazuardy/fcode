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
// marker.
type diffLine struct {
	Text string
	Old  int
	New  int
	Kind byte
}

// parsedFileDiff is one file's section of a unified diff. Change is "", "new",
// "deleted" or "rename". Unchanged-run folding is the diff viewer's job
// (editor.DiffView collapses runs past its context lines).
type parsedFileDiff struct {
	OldPath, NewPath string
	Change           string
	Lines            []diffLine
	// RawDiff is the file's section of the unified diff, verbatim, for the
	// diff viewer (editor.ParsePatch).
	RawDiffText string
}

// RawDiff returns the file's verbatim diff section.
func (f parsedFileDiff) RawDiff() string { return f.RawDiffText }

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
		f := parseDiffSection(section)
		f.RawDiffText = section
		files = append(files, f)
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
		case strings.HasPrefix(line, "@@"):
			oldL, newL = hunkLineStart(line)
			inHunk = true
		case inHunk:
			// A changed line may read like a header, as a deleted "-- x" does.
			f.Lines, oldL, newL = appendHunkLine(f.Lines, line, oldL, newL)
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

// appendHunkLine adds a line of a hunk, and returns the numbers of the next.
func appendHunkLine(lines []diffLine, line string, oldL, newL int) ([]diffLine, int, int) {
	switch line[0] {
	case '\\':
		// "\ No newline at end of file": keep it out of the line numbers
		// so the comment reference stays exact.
		return append(lines, diffLine{Text: line, Kind: 'b'}), oldL, newL
	case '+':
		return append(lines, diffLine{Text: line, New: newL, Kind: '+'}), oldL, newL + 1
	case '-':
		return append(lines, diffLine{Text: line, Old: oldL, Kind: '-'}), oldL + 1, newL
	}
	return append(lines, diffLine{Text: line, Old: oldL, New: newL, Kind: ' '}), oldL + 1, newL + 1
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
