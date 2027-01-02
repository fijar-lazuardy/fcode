package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

func paletteHarness(t *testing.T) *harness {
	h := openThread(t, threadSnap{})
	h.shell([]state.Project{project, {ID: "p2", Title: "Website", WorkspaceRoot: "/home/u/site"}}, []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "Fix the bug", UpdatedAt: "2026-12-20T00:00:00Z"},
		{ID: "t2", ProjectID: "p2", Title: "Landing page", Branch: ptr("feat/hero"), UpdatedAt: "2026-12-19T00:00:00Z"},
		{ID: "t3", ProjectID: "p1", Title: "Newer work", UpdatedAt: "2026-12-21T00:00:00Z"},
		{ID: "t4", ProjectID: "p1", Title: "Old notes", UpdatedAt: "2026-12-22T00:00:00Z", ArchivedAt: ptr("2026-12-22T00:00:00Z")},
	}, 2)
	return h
}

// search opens the palette with its shortcut, types query and presses Enter.
func (h *harness) search(query string) {
	h.t.Helper()
	h.tt.Key(ui.Cmd, ui.KeyK)
	h.settle()
	if !h.a.commands.Open.Peek() {
		h.t.Fatal("the palette did not open")
	}
	h.tt.Type(query)
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if h.a.commands.Open.Peek() {
		h.t.Fatalf("the palette is still open after %q", query)
	}
}

// Per DECISIONS.md, "New thread" leads the empty command box so Ctrl+K, Enter
// starts a new thread. Recent threads follow under "Recent threads", with the
// latest other thread first and archived threads behind.
func TestPaletteLeadsWithTheLatestOtherThread(t *testing.T) {
	h := paletteHarness(t)
	h.search("")
	if h.a.page != pageNewThread {
		t.Fatalf("empty enter opened page %d, want pageNewThread", h.a.page)
	}
	threads := live(h.a, func() []paletteEntry {
		th, _ := h.a.paletteThreads()
		return th
	})()
	if len(threads) == 0 || threads[0].ID != itemID("thread", envID, "t3") {
		t.Fatalf("first recent thread = %v, want t3", threads)
	}
	if last := threads[len(threads)-1]; last.ID != itemID("thread", envID, "t4") {
		t.Fatalf("archived thread not last: %q", last.ID)
	}
}

// A thread is found by what the user remembers of it: its title, project or
// branch, and also once archived.
func TestPaletteFindsThreads(t *testing.T) {
	for query, want := range map[string]string{"landing": "t2", "hero": "t2", "website landing": "t2", "old notes": "t4"} {
		t.Run(query, func(t *testing.T) {
			h := paletteHarness(t)
			h.search(query)
			if h.a.page != pageThread || h.a.threadID != want {
				t.Fatalf("page %d, thread %q, want %q", h.a.page, h.a.threadID, want)
			}
		})
	}
}

func TestPaletteRunsCommands(t *testing.T) {
	for _, tc := range []struct {
		query string
		ok    func(h *harness) bool
	}{
		{"new thread in website", func(h *harness) bool { return h.a.page == pageNewThread && h.a.projectID == "p2" }},
		{"add project", func(h *harness) bool { return h.a.page == pageAddProject }},
		{"usage", func(h *harness) bool { return h.a.page == pageUsage }},
		{"settings servers", func(h *harness) bool { return h.a.page == pageSettings && h.a.settings.page == "Servers" }},
		{"settings notifications", func(h *harness) bool { return h.a.page == pageSettings && h.a.settings.page == "Notifications" }},
		{"theme dark", func(h *harness) bool { return h.a.prefs.Theme == "dark" && slices.Contains(h.themes, "dark") }},
		{"archive thread", func(h *harness) bool {
			cmd := h.b.lastOfType("thread.archive")
			return cmd != nil && cmd["threadId"] == "t1"
		}},
	} {
		t.Run(tc.query, func(t *testing.T) {
			h := paletteHarness(t)
			h.stale = tc.query == "archive thread" // a new view does not have the Undo toast
			h.search(tc.query)
			if !tc.ok(h) {
				t.Fatalf("not done; page %d, last command %v", h.a.page, h.b.last("dispatch"))
			}
		})
	}
}

// Closing the palette gives the focus back to the message box, which must not
// take it from the title being edited.
func TestPaletteRenameKeepsTheFocus(t *testing.T) {
	h := paletteHarness(t)
	h.stale = true // closing the view made anew ends the edit
	h.search("rename")
	h.tt.Key(ui.Cmd, ui.KeyA)
	h.tt.Type("Better name")
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	cmd := h.b.lastOfType("thread.metadata.update")
	if cmd == nil || cmd["title"] != "Better name" {
		t.Fatalf("sent %v", cmd)
	}
}

// After a jump the user types at once.
func TestPaletteFocusesTheMessageBox(t *testing.T) {
	h := paletteHarness(t)
	h.search("landing")
	h.tt.Type("hello")
	h.settle()
	if got := h.a.drafts[envID+"/t2"].Peek(); got != "hello" {
		t.Fatalf("draft %q", got)
	}
}

// Commands that would do nothing are not offered.
func TestPaletteOffersOnlyWhatApplies(t *testing.T) {
	h := paletteHarness(t)
	has := func(title string) bool {
		return slices.ContainsFunc(live(h.a, h.a.paletteEntries)(), func(e paletteEntry) bool { return strings.HasPrefix(e.Title, title) })
	}
	if has("Stop") || !has("Rename") {
		t.Fatal("an idle open thread should offer Rename and not Stop")
	}
	h.thread("t1", threadSnap{runs: running})
	if !has("Stop") {
		t.Fatal("no Stop while a turn runs")
	}
	h.click("Usage")
	if has("Stop") || has("Rename") || has("Archive thread") {
		t.Fatal("thread commands offered with no thread open")
	}
}

func TestPaletteStaysClosedOverTheDeleteDialog(t *testing.T) {
	h := paletteHarness(t)
	h.a.deleting.Set(true)
	h.settle()
	h.a.run(CmdPalette) // as the menu bar's accelerator does
	if h.a.commands.Open.Peek() {
		t.Fatal("opened over the delete dialog")
	}
}
