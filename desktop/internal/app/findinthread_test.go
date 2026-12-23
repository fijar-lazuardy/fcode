package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// find opens the bar with its shortcut and types query.
func (h *harness) find(query string) {
	h.t.Helper()
	h.tt.Key(ui.Cmd, ui.KeyF)
	h.settle()
	if !h.a.find.open || !h.tt.Focused("Find") {
		h.t.Fatal("the find bar did not open with the focus")
	}
	h.tt.Type(query)
	h.settle()
}

func (h *harness) key(mods ui.Modifiers, key ui.Key) {
	h.tt.Key(mods, key)
	h.settle()
	h.tt.Advance(time.Second)
}

func (h *harness) wantCount(want string) {
	h.t.Helper()
	if !h.tt.HasExactText(want) {
		h.t.Fatalf("no %q in %q", want, h.tt.Texts())
	}
}

// wantInView fails unless text is wholly inside the timeline.
func (h *harness) wantInView(text string) {
	h.t.Helper()
	view := h.a.refs.timeline.Bounds()
	box, ok := h.tt.Find(text)
	if !ok || box.H == 0 || box.Y < view.Y || box.Y+box.H > view.Y+view.H {
		h.t.Fatalf("%q at %+v is not in the timeline %+v", text, box, view)
	}
}

// Only what the messages show counts: not their markup, nor the work between
// them, whose rows show a part of their text at most.
func TestFindCountsWhatMessagesShow(t *testing.T) {
	h := openThread(t, threadSnap{items: []any{
		map[string]any{"id": "u1", "type": "user_message", "text": "Where is the Parser?"},
		workItemJSON("c1", "command_execution", "completed", 1, map[string]any{"input": "grep parser", "exitCode": 0}),
		reply("m1", 2, "The par**ser** is in [here](https://example.com/parser), as `parser.go`.", false),
	}})
	h.find("parser")
	h.wantCount("1 of 3")
	h.tt.Type("x")
	h.settle()
	h.wantCount("No matches")
}

func TestFindWrapsAroundTheMatches(t *testing.T) {
	h := openThread(t, threadSnap{items: []any{reply("m1", 0, "ant ant", false), reply("m2", 1, "bee", false), reply("m3", 2, "ant", false)}})
	h.find("ant")
	h.wantCount("1 of 3")
	for _, step := range []struct {
		do   func()
		want string
	}{
		{func() { h.key(0, ui.KeyEnter) }, "2 of 3"},
		{func() { h.click("Next match") }, "3 of 3"},
		{func() { h.click("Next match") }, "1 of 3"},
		{func() { h.click("Previous match") }, "3 of 3"},
		{func() { _ = h.tt.Focus("Find"); h.key(ui.Shift, ui.KeyEnter) }, "2 of 3"},
	} {
		step.do()
		h.wantCount(step.want)
	}
}

// The timeline makes only the rows near its view, so a match far away has to
// be scrolled to by its row, and then inside a row taller than the view.
func TestFindScrollsToTheMatch(t *testing.T) {
	h := longThread(t)
	items := replies(80)
	items[3] = reply("m3", 3, "needle one", false)
	items[40] = reply("m40", 40, strings.Repeat("Filler\n\n", 60)+"needle two"+strings.Repeat("\n\nFiller", 60), false)
	h.thread("t1", threadSnap{items: items})
	h.find("needle")
	h.tt.Advance(time.Second)
	h.wantCount("2 of 2") // nothing below the view, so the nearest above
	h.wantInView("needle two")
	h.key(0, ui.KeyEnter)
	h.wantInView("needle one")
	h.key(ui.Shift, ui.KeyEnter)
	h.wantInView("needle two")
}

// Scrolling away and back must not have the match pull the view to itself.
func TestFindLeavesTheReaderAlone(t *testing.T) {
	h := longThread(t)
	h.find("Reply 40.")
	h.a.refs.timeline.ScrollTo(70, style.Start)
	h.settle()
	h.a.refs.timeline.ScrollTo(41, style.Start)
	h.tt.Advance(time.Second)
	first, _ := h.a.refs.timeline.Visible()
	if first != 41 {
		t.Fatalf("the view went to row %d", first)
	}
}

// A reply being written neither renumbers the match nor scrolls it away, even
// with the timeline at its end, which it follows otherwise.
func TestFindKeepsTheMatchWhileAReplyStreams(t *testing.T) {
	for _, rows := range []int{3, 80} { // short of the view, and past it
		t.Run(fmt.Sprint(rows), func(t *testing.T) {
			h := longThread(t)
			h.thread("t1", threadSnap{items: append(replies(rows), reply("s", 100, "Start", true))})
			h.tt.Advance(time.Second)
			target := fmt.Sprintf("Reply %d.", rows-1)
			h.find(target)
			h.tt.Advance(time.Second)
			before, _ := h.tt.Find(target)
			text := "Start"
			for i := range 30 {
				// On in its line, where the first words add no height yet.
				text += strings.Repeat(" more", 40) + " " + target
				h.update(2+i, reply("s", 100, text, true))
				h.tt.Advance(time.Second)
			}
			h.wantCount("1 of 31")
			after, _ := h.tt.Find(target)
			// Rows short of the view stand at its bottom until they fill it.
			if rows == 80 && after != before {
				t.Fatalf("the match went from %+v to %+v", before, after)
			}
			h.wantInView(target)
		})
	}
}

// Matches that come in above are counted before the current one.
func TestFindFollowsItsMatchAsItemsCome(t *testing.T) {
	h := openThread(t, threadSnap{items: []any{reply("m1", 1, "ant", false), reply("m2", 2, "ant", false)}})
	h.find("ant")
	h.key(0, ui.KeyEnter)
	h.wantCount("2 of 2")
	h.thread("t1", threadSnap{items: []any{reply("m0", 0, "ant ant", false), reply("m1", 1, "ant", false), reply("m2", 2, "ant", false)}})
	h.wantCount("4 of 4")
}

func TestFindGivesTheFocusBack(t *testing.T) {
	h := openThread(t, threadSnap{items: []any{reply("m1", 0, "ant", false)}})
	for name, leave := range map[string]func(){
		"Escape": func() { h.key(0, ui.KeyEscape) },
		"button": func() { h.click("Close find") },
	} {
		h.find("ant")
		leave()
		if h.a.find.open || !h.tt.Focused("Message") {
			t.Fatalf("%s: open %v, message box focused %v", name, h.a.find.open, h.tt.Focused("Message"))
		}
	}
}

// The shortcut while open is for looking for something else at once.
func TestFindShortcutSelectsTheOldTerm(t *testing.T) {
	h := openThread(t, threadSnap{items: []any{reply("m1", 0, "ant bee", false)}})
	h.find("ant")
	_ = h.tt.Focus("Message")
	h.find("bee")
	if got := h.a.find.query.Peek(); got != "bee" {
		t.Fatalf("looks for %q", got)
	}
}

func TestLeavingTheThreadClosesFind(t *testing.T) {
	h := longThread(t)
	h.find("reply")
	h.click("Other")
	if h.a.find.open || h.tt.HasText("of 80") {
		t.Fatal("still open in another thread")
	}
	h.click("Long one")
	if h.a.find.open {
		t.Fatal("open again")
	}
	h.click("Settings")
	h.key(ui.Cmd, ui.KeyF)
	if h.a.find.open {
		t.Fatal("opened with no thread to look in")
	}
}

// Closing the palette gives the focus back, which must not take it from the
// field, whether that is new or was there.
func TestPaletteOpensFind(t *testing.T) {
	h := paletteHarness(t)
	h.stale = true // closing the view made anew moves the focus
	for range 2 {
		h.search("find in thread")
		if !h.a.find.open || !h.tt.Focused("Find") {
			t.Fatalf("open %v, focused %v", h.a.find.open, h.tt.Focused("Find"))
		}
	}
}

// In a narrow window the changes panel covers the timeline: whichever of the
// two was asked for last shows.
func TestFindAndTheNarrowChangesPanel(t *testing.T) {
	h := repoThread(t)
	h.stale = true // a view made anew takes the panel for the one opened last
	h.thread("t1", threadSnap{items: []any{reply("m1", 0, "Hello there", false)}})
	h.resize(480, 760)
	h.click("Show changes panel")
	h.find("hello")
	h.wantCount("1 of 1")
	h.wantInView("Hello there")
	h.key(0, ui.KeyEscape)
	if !h.tt.HasText("Working tree") {
		t.Fatalf("the panel did not come back: %q", h.tt.Texts())
	}
	h.click("Hide changes panel")
	h.find("hello")
	h.click("Show changes panel")
	if h.a.find.open || !h.tt.HasText("Working tree") {
		t.Fatalf("find is over the panel: %q", h.tt.Texts())
	}
}

// The nth match counted has to be the nth marked, in all that Markdown shows.
func TestFindCountsAsTheHighlightDoes(t *testing.T) {
	src := strings.Join([]string{
		"# x heading", "a **x** and `x` and [x](https://x.x) ![x](x.png) List<x> x  \nx\nx", "1. x\n2. x\n   - [ ] x", "> x\n> > x", "> [!NOTE]\n> x note",
		"| x | b |\n|---|---|\n| x | x |", "```x\nx x\nx\n```", "    x indented", "$$\nx^2\n$$", "inline $x$ X", "<div>x</div>", "---", "![x](x.png)", "x *unclosed x",
	}, "\n\n")
	a := New(Options{})
	for _, streaming := range []bool{false, true} {
		for _, term := range []string{"x", "note", "x x", "un", "list<x"} {
			marks := &ui.TextHighlight{Terms: func() []string { return []string{term} }}
			tt := ui.NewTester(func() {
				markdown.Stream(src, func() bool { return !streaming }, &a.md).HighlightText(marks)
			}, 600, 2000)
			tt.Advance(5 * time.Second)
			got := strings.Count(strings.ToLower(plainMarkdown(src, streaming, a.md.Extensions)), term)
			if want := marks.Count(); got != want || want == 0 {
				t.Errorf("%q, streaming %v: counted %d, marked %d", term, streaming, got, want)
			}
			tt.Close()
		}
	}
}
