package app

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui/editor"
)

// patchLine is a line of a file's patch: its numbers in the old and the new
// file, 0 where it is not.
type patchLine struct {
	old, new int
	text     string
	hunk     int
}

func (l patchLine) marker() string {
	switch {
	case l.old == 0:
		return "+"
	case l.new == 0:
		return "-"
	}
	return " "
}

// patchIndex numbers the lines of a file's patch. A comment counts them as
// the phone does: from 0, over all hunks, their headers left out. The viewer
// counts the lines of each side.
type patchIndex struct {
	lines      []patchLine
	old, new   []int // the line of lines at each line of a side of the viewer
	adds, dels int
}

func indexPatch(p editor.FilePatch) *patchIndex {
	x := &patchIndex{}
	for hunk, h := range p.Hunks {
		o, n := h.OldStart, h.NewStart
		for _, l := range h.Lines {
			if l == "" || l[0] == '\\' {
				continue
			}
			i, text := len(x.lines), strings.TrimSuffix(l[1:], "\r")
			switch l[0] {
			case '-':
				x.lines = append(x.lines, patchLine{old: o, text: text, hunk: hunk})
				x.old = append(x.old, i)
				o, x.dels = o+1, x.dels+1
			case '+':
				x.lines = append(x.lines, patchLine{new: n, text: text, hunk: hunk})
				x.new = append(x.new, i)
				n, x.adds = n+1, x.adds+1
			default:
				x.lines = append(x.lines, patchLine{o, n, text, hunk})
				x.old, x.new = append(x.old, i), append(x.new, i)
				o, n = o+1, n+1
			}
		}
	}
	return x
}

func (x *patchIndex) side(s editor.DiffSide) []int {
	if s == editor.DiffOld {
		return x.old
	}
	return x.new
}

// place is where the viewer shows a line: deleted lines on the old side, the
// others on the new.
func (x *patchIndex) place(i int) (editor.DiffSide, int, bool) {
	if i < 0 || i >= len(x.lines) {
		return 0, 0, false
	}
	side := editor.DiffNew
	if x.lines[i].new == 0 {
		side = editor.DiffOld
	}
	at, ok := slices.BinarySearch(x.side(side), i)
	return side, at, ok
}

// shownRanges are the runs of viewer lines that show the lines start to end.
func (x *patchIndex) shownRanges(start, end int) []editor.DiffLineRange {
	var out []editor.DiffLineRange
	for i := start; i <= end; i++ {
		side, at, ok := x.place(i)
		if !ok {
			continue
		}
		if n := len(out) - 1; n >= 0 && out[n].Side == side && out[n].End == at-1 {
			out[n].End = at
			continue
		}
		out = append(out, editor.DiffLineRange{Side: side, Start: at, End: at})
	}
	return out
}

// excerpt is the piece of diff a comment on the lines start to end keeps,
// written as the phone writes it. Lines of several hunks keep a header each,
// so that the agent does not read them as following each other.
func (x *patchIndex) excerpt(start, end int) string {
	var parts []string
	for lines := x.lines[start : end+1]; len(lines) > 0; {
		n := slices.IndexFunc(lines, func(l patchLine) bool { return l.hunk != lines[0].hunk })
		if n < 0 {
			n = len(lines)
		}
		parts = append(parts, hunkExcerpt(lines[:n]))
		lines = lines[n:]
	}
	return strings.Join(parts, "\n")
}

func hunkExcerpt(lines []patchLine) string {
	var oldAt, oldN, newAt, newN int
	var body []string
	for _, l := range lines {
		if l.old > 0 {
			if oldN == 0 {
				oldAt = l.old
			}
			oldN++
		}
		if l.new > 0 {
			if newN == 0 {
				newAt = l.new
			}
			newN++
		}
		body = append(body, l.marker()+l.text)
	}
	return fmt.Sprintf("@@ -%d,%d +%d,%d @@\n%s", oldAt, oldN, newAt, newN, strings.Join(body, "\n"))
}

// rangeLabel names the lines start to end, as "+12 to +15".
func (x *patchIndex) rangeLabel(start, end int) string {
	number := func(l patchLine) int {
		if l.new > 0 {
			return l.new
		}
		return l.old
	}
	first, last := x.lines[start], x.lines[end]
	mark := strings.TrimSpace(first.marker())
	for _, l := range x.lines[start : end+1] {
		if l.marker() != first.marker() {
			mark = ""
		}
	}
	if number(first) == number(last) {
		return fmt.Sprintf("%s%d", mark, number(first))
	}
	return fmt.Sprintf("%s%d to %s%d", mark, number(first), mark, number(last))
}

// matches reports that the lines a comment was written on are still there.
// Lines that moved or changed are never looked for elsewhere.
func (x *patchIndex) matches(start, end int, excerpt string) bool {
	return x != nil && start >= 0 && end >= start && end < len(x.lines) && x.excerpt(start, end) == excerpt
}
