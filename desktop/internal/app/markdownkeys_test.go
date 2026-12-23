package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// pressIn presses a key in text, where | is the caret or two of them the
// selection. It returns "" when the key is not taken.
func pressIn(t *testing.T, marked string, key ui.Key, mods ui.Modifiers) string {
	t.Helper()
	parts := strings.Split(marked, "|")
	text := strings.Join(parts, "")
	from := len([]rune(parts[0]))
	to := from
	if len(parts) == 3 {
		to += len([]rune(parts[1]))
	}
	ed, ok := markdownKey(text, from, to, key, mods)
	if !ok {
		return ""
	}
	r := []rune(text)
	out := []rune(string(r[:ed.start]) + ed.text + string(r[ed.end:]))
	if ed.from == ed.to {
		return string(out[:ed.from]) + "|" + string(out[ed.from:])
	}
	return string(out[:ed.from]) + "|" + string(out[ed.from:ed.to]) + "|" + string(out[ed.to:])
}

func TestMarkdownKeys(t *testing.T) {
	const enter, tab, back = ui.KeyEnter, ui.KeyTab, ui.KeyBackspace
	for _, tc := range []struct {
		name, in string
		key      ui.Key
		mods     ui.Modifiers
		want     string
	}{
		{"enter sends prose", "hi|", enter, 0, ""},
		{"enter sends a list", "- a|", enter, 0, ""},
		{"a fence opens a block", "é\n```go|", enter, 0, "é\n```go\n|\n```"},
		{"tildes too", "~~~|", enter, 0, "~~~\n|\n~~~"},
		{"inline code is no fence", "```a```|", enter, 0, ""},
		{"enter goes on in code", "```\né|\n```", enter, 0, "```\né\n|\n```"},
		{"at its indentation", "```\n\tif x {|}\n```", enter, 0, "```\n\tif x {\n\t|}\n```"},
		{"replacing what is selected", "```\n  a|b|c\n```", enter, 0, "```\n  a\n  |c\n```"},
		{"one blank line stays", "```\na\n|\n```", enter, 0, "```\na\n\n|\n```"},
		{"two leave the block", "```\na\n\n|\n```", enter, 0, "```\na\n```\n|"},
		{"closing it if needed", "```\na\n\n|", enter, 0, "```\na\n```\n|"},
		{"a typed fence leaves it", "```\na\n```|", enter, 0, "```\na\n```\n|"},
		{"in place of the one there", "```\na\n```|\n```", enter, 0, "```\na\n```\n|"},
		{"but not of another block", "```\na\n```|\n```\nb\n```", enter, 0, "```\na\n```\n|\n```\nb\n```"},
		{"a longer fence holds a shorter", "````\n```|\n````", enter, 0, "````\n```\n|\n````"},
		{"ctrl+enter is not ours", "```\na|\n```", enter, ui.Ctrl, ""},

		{"tab in code", "```\na|\n```", tab, 0, "```\na  |\n```"},
		{"tab moves lines", "```\n|a\n\nb|\nc\n```", tab, 0, "```\n  |a\n\n  b|\nc\n```"},
		{"shift+tab moves them back", "```\n  a|\n```", tab, ui.Shift, "```\na|\n```"},
		{"backspace opens a block up", "x\n```go\n|a\nb\n```\ny", back, 0, "x\n|a\nb\ny"},
		{"only at its start", "```\na|\n```", back, 0, ""},

		{"bullets go on", "- a|", enter, ui.Shift, "- a\n- |"},
		{"splitting an item", "* a|b", enter, ui.Shift, "* a\n* |b"},
		{"numbers count", "9. a|", enter, ui.Shift, "9. a\n10. |"},
		{"tasks start unchecked", "- [x] a|", enter, ui.Shift, "- [x] a\n- [ ] |"},
		{"quotes go on", "> a|", enter, ui.Shift, "> a\n> |"},
		{"lists in quotes", "> 1) a|", enter, ui.Shift, "> 1) a\n> 2) |"},
		{"an empty item ends the list", "- a\n- |", enter, ui.Shift, "- a\n|"},
		{"a nested one moves out", "1. a\n   - b\n   - |", enter, ui.Shift, "1. a\n   - b\n2. |"},
		{"an empty task", "- [ ] |", enter, ui.Shift, "|"},
		{"an empty quote ends", "> a\n> |", enter, ui.Shift, "> a\n|"},
		{"one level at a time", "> > |", enter, ui.Shift, "> |"},
		{"prose breaks as ever", "a|", enter, ui.Shift, ""},
		{"minus is no list", "-5|", enter, ui.Shift, ""},

		{"tab nests", "- a\n- b|", tab, 0, "- a\n  - b|"},
		{"numbers start over", "1. a\n2. b|", tab, 0, "1. a\n   1. b|"},
		{"or go on", "1. a\n   1. b\n2. c|", tab, 0, "1. a\n   1. b\n   2. c|"},
		{"nothing to nest under", "- a|", tab, 0, ""},
		{"at most one level", "- a\n  - b|", tab, 0, ""},
		{"shift+tab moves out", "1. a\n   1. b|", tab, ui.Shift, "1. a\n2. b|"},
		{"tab leaves prose", "a|", tab, 0, ""},
	} {
		if got := pressIn(t, tc.in, tc.key, tc.mods); got != tc.want {
			t.Errorf("%s: %q gave %q, want %q", tc.name, tc.in, got, tc.want)
		}
	}
}
