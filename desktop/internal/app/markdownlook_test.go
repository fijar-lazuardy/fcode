package app

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

const draftKeyT1 = envID + "/t1"

// typing opens a thread and types lines, pressing keys between them.
func typing(t *testing.T) (h *harness, press func(ui.Modifiers, ui.Key), draft func() string) {
	h = openThread(t, threadSnap{})
	h.click("Message")
	return h, func(m ui.Modifiers, k ui.Key) { h.tt.Key(m, k); h.settle() }, func() string { return h.a.draftText(draftKeyT1) }
}

// What is typed is what the agent gets: opening a block, writing in it and
// leaving it never send, and the message goes out as it is on screen.
func TestWritingACodeBlock(t *testing.T) {
	h, press, draft := typing(t)
	h.tt.Type("Fix this:")
	press(ui.Shift, ui.KeyEnter)
	h.tt.Type("```go")
	press(0, ui.KeyEnter)
	h.tt.Type("if x {")
	press(0, ui.KeyEnter)
	press(0, ui.KeyTab)
	h.tt.Type("y()")
	press(0, ui.KeyEnter)
	press(ui.Shift, ui.KeyTab)
	h.tt.Type("}")
	if h.b.last("dispatch") != nil {
		t.Fatalf("sent %v", h.b.last("dispatch"))
	}
	if !h.tt.Focused("Message") {
		t.Fatal("Tab in code moved the focus")
	}
	h.tt.Advance(time.Second)
	h.snapshot("composer-code")
	for range 3 {
		press(0, ui.KeyEnter)
	}
	h.tt.Type("Thanks")
	want := "Fix this:\n```go\nif x {\n  y()\n}\n```\nThanks"
	if draft() != want {
		t.Fatalf("draft %q, want %q", draft(), want)
	}
	press(0, ui.KeyEnter)
	if cmd := h.b.last("dispatch"); cmd == nil || cmd["text"] != want {
		t.Fatalf("sent %v", cmd)
	}
}

func TestListsContinueAndEnterStillSends(t *testing.T) {
	h, press, draft := typing(t)
	h.tt.Type("1. one")
	press(ui.Shift, ui.KeyEnter)
	h.tt.Type("two")
	press(0, ui.KeyTab)
	if want := "1. one\n   1. two"; draft() != want || !h.tt.Focused("Message") {
		t.Fatalf("draft %q, want %q", draft(), want)
	}
	press(ui.Cmd, ui.KeyZ)
	if want := "1. one\n2. two"; draft() != want {
		t.Fatalf("undone to %q, want %q", draft(), want)
	}
	press(0, ui.KeyEnter)
	if cmd := h.b.last("dispatch"); cmd == nil || cmd["text"] != "1. one\n2. two" {
		t.Fatalf("sent %v", cmd)
	}
}

func TestPickingACodeBlocksLanguage(t *testing.T) {
	h, _, draft := typing(t)
	h.a.draft(draftKeyT1).Set("```js title=\"a b\"\nx\n```\n\n```\ny\n```")
	h.settle()
	h.stale = true // an open picker is the view's own, closed in one made anew
	h.click("Code language: Plain text")
	h.tt.Type("rus")
	h.settle()
	h.snapshot("composer-language")
	if h.tt.HasText("Ruby") {
		t.Fatalf("not filtered: %q", h.tt.Texts())
	}
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if want := "```js title=\"a b\"\nx\n```\n\n```rust\ny\n```"; draft() != want || !h.tt.Focused("Message") {
		t.Fatalf("draft %q, want %q; focused %v", draft(), want, h.tt.Focused("Message"))
	}
	h.click("Code language: JavaScript")
	h.click("Plain text")
	if !strings.HasPrefix(draft(), "```text title=\"a b\"\n") {
		t.Fatalf("the title became the language: %q", draft())
	}
	h.stale = false
	h.a.draft(draftKeyT1).Set("")
	h.settle()
	if h.tt.HasText("Rust") {
		t.Fatalf("a button without a block: %q", h.tt.Texts())
	}
}

func TestMenusStayAwayFromCode(t *testing.T) {
	h := mentionThread(t, []map[string]any{{"path": "a.go", "kind": "file"}})
	h.a.draft(draftKeyT1).Set("```sh\n")
	h.settle()
	h.click("Message")
	h.tt.Key(ui.Cmd, ui.KeyEnd)
	h.tt.Type("@a")
	h.settle()
	if h.b.last("projects.searchEntries") != nil || h.tt.HasText("a.go") {
		t.Fatalf("a menu over code: %q", h.tt.Texts())
	}
}

func TestDraftRanges(t *testing.T) {
	text := "# é **b**\n> q `**c**` [l](u)\n- [ ] x\n```go\nvar é int\n```"
	runes := []rune(text)
	bold, muted := map[string]bool{}, map[string]bool{}
	for _, r := range draftRanges(text, markdown.DefaultCodeColors()) {
		if r.Start < 0 || r.End > len(runes) || r.Start > r.End {
			t.Fatalf("range %+v outside %d runes", r, len(runes))
		}
		s := string(runes[r.Start:r.End])
		if r.Weight != 0 {
			bold[s] = true
		}
		if r.Color == pal.textFaint() {
			muted[s] = true
		}
	}
	if !bold["# é **b**"] || !bold["**b**"] || bold["**c**"] {
		t.Errorf("bold %v", bold)
	}
	for _, s := range []string{"# ", "**", "> ", "`", "(u)", "```go", "```"} {
		if !muted[s] {
			t.Errorf("%q is not muted: %v", s, muted)
		}
	}
	if draftRanges(strings.Repeat("a `b`\n", maxStyledDraft), nil) != nil {
		t.Error("a huge draft is styled")
	}
}

// A long draft scrolls in its ten lines; its panels and buttons go with it.
func TestCodeBlockScrolledAwayHidesItsLanguage(t *testing.T) {
	h, _, _ := typing(t)
	h.stale = true // a view made anew is not scrolled
	h.a.draft(draftKeyT1).Set("```go\nx\n```\n" + strings.Repeat("a\n", 30) + "```sh\nls\n```")
	h.settle()
	h.click("Message")
	h.tt.Key(ui.Cmd, ui.KeyHome)
	h.settle()
	if !h.tt.HasExactText("Go") || h.tt.HasExactText("Bash") {
		t.Fatalf("at the start: %q", h.tt.Texts())
	}
	h.tt.Key(ui.Cmd, ui.KeyEnd)
	h.settle()
	h.tt.Advance(100 * time.Millisecond)
	h.snapshot("composer-code-scrolled")
	if h.tt.HasExactText("Go") || !h.tt.HasExactText("Bash") {
		t.Fatalf("at the end: %q", h.tt.Texts())
	}
}

func BenchmarkDraftRanges(b *testing.B) {
	text := strings.Repeat("- some `text` with **bold** in it\n```go\nfunc f() { return \"a\" }\n```\n", 700)
	for b.Loop() {
		draftRanges(text, markdown.DefaultCodeColors())
	}
}
