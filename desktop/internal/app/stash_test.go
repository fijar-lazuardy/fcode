package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestStashMovesAMessageBetweenThreads(t *testing.T) {
	h := draftHarness(t)
	h.stale = true // a new view does not have the toast
	img := filepath.Join(t.TempDir(), "shot.png")
	if err := os.WriteFile(img, pngBytes(t), 0o600); err != nil {
		t.Fatal(err)
	}
	h.picked = []string{img}
	h.click("Attach files")
	h.write("Try the other way")
	h.key(ui.Cmd, ui.KeyS)
	if !h.a.draftEmpty(draftKeyT1) || len(h.a.stashed()) != 1 {
		t.Fatalf("draft %q, stashed %q", h.a.draftText(draftKeyT1), h.a.stashed())
	}

	h.relaunch() // it outlives the app, its image too
	h.stale = true
	h.click("New thread")
	h.write("First this.")
	h.click("Stashed messages (1)")
	h.shows("Stash this message", "Try the other way", "1 image")
	h.snapshot("stash")
	h.click("Bring back Try the other way")
	key := envID + "/new/p1"
	if got := h.a.draftText(key); got != "First this.\n\nTry the other way" || len(h.a.attachments[key]) != 1 {
		t.Fatalf("brought back %q with %d images", got, len(h.a.attachments[key]))
	}
	if len(h.a.stashed()) != 0 {
		t.Fatal("still stashed")
	}
	h.relaunch()
	if len(h.a.stashed()) != 0 {
		t.Fatal("stashed again after a restart")
	}
}

func TestStashShortcutListsWhenNothingIsWritten(t *testing.T) {
	h := draftHarness(t)
	h.stale = true
	h.key(ui.Cmd, ui.KeyS)
	h.shows("Nothing is stashed.")
	h.tt.Advance(5e9) // the toast is over the message box
	h.settle()
	h.write("one")
	h.key(ui.Cmd, ui.KeyS)
	h.write("two")
	h.key(ui.Cmd, ui.KeyS)
	if got := h.a.stashed(); len(got) != 2 || h.a.draftText(got[0]) != "two" {
		t.Fatalf("stashed %q", got)
	}
	h.key(ui.Cmd, ui.KeyS)
	h.shows("one", "two")
	h.click("Delete two…")
	if len(h.a.stashed()) != 2 {
		t.Fatal("deleted without asking")
	}
	h.click("Delete")
	h.click("Bring back one")
	if h.a.draftText(draftKeyT1) != "one" || len(h.a.stashed()) != 0 {
		t.Fatalf("draft %q, stashed %q", h.a.draftText(draftKeyT1), h.a.stashed())
	}
}

// Files alone can be stashed, and the list goes by the drafts' keys.
func TestStashedFilesWithoutTextOutliveTheApp(t *testing.T) {
	h := draftHarness(t)
	h.stale = true
	file := filepath.Join(t.TempDir(), "table.csv")
	if err := os.WriteFile(file, []byte("a,b"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.picked = []string{file}
	h.click("Attach files")
	h.key(ui.Cmd, ui.KeyS)
	h.relaunch()
	h.stale = true
	h.click("Stashed messages (1)")
	h.click("Bring back 1 file")
	if atts := h.a.attachments[draftKeyT1]; len(atts) != 1 || atts[0].name != "table.csv" {
		t.Fatalf("brought back %v", atts)
	}
}
