package app

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// giant is the longest word a message can hold. Laid out as words are, it
// takes about 20 seconds each time.
var giant = strings.Repeat("aGVsbG8gd29ybGQ", maxMessageChars/15)

// quick fails if fn takes seconds: far above what it needs, even on a slow
// machine, and far below a freeze.
func (h *harness) quick(what string, fn func()) {
	h.t.Helper()
	start := time.Now()
	fn()
	took := time.Since(start)
	h.t.Logf("%s: %v", what, took)
	if took > 8*time.Second {
		h.t.Errorf("%s took %v", what, took)
	}
}

func TestAGiantWordDoesNotFreezeTheMessageBox(t *testing.T) {
	h := draftHarness(t)
	h.click("Message")
	h.tt.SetClipboard("See " + giant[:maxMessageChars-4])
	h.quick("paste", func() { h.tt.Key(ui.Cmd, ui.KeyV); h.settle() })
	h.quick("key", func() { h.tt.Key(0, ui.KeyBackspace); h.settle() })
	h.snapshot("giant-word")
	if n := len(h.a.draftText(draftKeyT1)); n != maxMessageChars-1 {
		t.Fatalf("%d characters in the box", n)
	}
	h.quick("relaunch with it", h.relaunch)
	h.quick("stash", func() { h.a.stashHere(); h.settle() })
	h.quick("list", func() { h.a.stashHere(); h.settle() })
	h.quick("bring back", func() { h.a.unstash(h.a.stashed()[0]); h.settle() })
	h.a.showPreview = true
	h.quick("preview", h.settle)
}

func TestAGiantWordDoesNotFreezeAThread(t *testing.T) {
	for name, text := range map[string]string{"plain": giant, "code": "`" + giant + "`", "fence": "```\n" + giant + "\n```"} {
		t.Run(name, func(t *testing.T) {
			items := replyItems(text)
			items[0].(map[string]any)["text"] = text
			items = append(items,
				workItemJSON("c1", "command_execution", "completed", 5, map[string]any{"input": "echo " + giant, "output": giant}),
				map[string]any{"id": "p1", "type": "proposed_plan", "threadId": "t1", "markdown": "# Plan\n" + text, "status": "completed"})
			h := openThread(t, threadSnap{})
			h.quick("open", func() { h.thread("t1", threadSnap{items: items}) })
		})
	}
}

func TestQueuedGiantWordDoesNotFreezeTheThread(t *testing.T) {
	snap := queueSnap(activeRun, queuedRun("qa", 1, false))
	snap.extra["messages"] = []any{map[string]any{"id": "m-qa", "role": "user", "text": giant}}
	h := openThread(t, threadSnap{})
	h.quick("open", func() { h.thread("t1", snap) })
	h.quick("edit", func() { h.click("Edit message 1") })
	if edit := h.a.queueEdits[draftKeyT1]; edit == nil || edit.text.Peek() != giant {
		t.Fatal("not editing it")
	}
}

// Ordinary text must keep its words whole.
func TestOnlyGiantWordsBreakAnywhere(t *testing.T) {
	for text, want := range map[string]bool{
		strings.Repeat("word ", 9000):    false,
		strings.Repeat("これは長い文です。", 900): false,
		"a\n" + giant[:longWord]:         false,
		"a\n" + giant[:longWord+1]:       true,
	} {
		if hasLongWord(text) != want {
			t.Errorf("%.20q: %v", text, !want)
		}
	}
}

func TestAPasteNoMessageCanHoldBecomesAFile(t *testing.T) {
	h := draftHarness(t)
	h.write("Why does this fail?")
	log := strings.Repeat("line of a log\n", 20_000)
	h.stale = true // its toast
	for range 2 {
		h.tt.SetClipboard(log)
		h.quick("paste", func() { h.tt.Key(ui.Cmd, ui.KeyV); h.settle() })
	}
	h.snapshot("long-paste")
	if got := h.attached(draftKeyT1); len(got) != 2 || got[0] != "pasted-text.txt" || got[1] != "pasted-text-2.txt" || h.a.draftText(draftKeyT1) != "Why does this fail?" {
		t.Fatalf("attached %q, wrote %.40q", got, h.a.draftText(draftKeyT1))
	}
	h.click("Remove pasted-text-2.txt")
	h.relaunch()
	up := h.takeUploads()
	h.click("Send")
	if len(up.bodies) != 1 || up.bodies[0] != log {
		t.Fatalf("uploaded %d files", len(up.bodies))
	}
}
