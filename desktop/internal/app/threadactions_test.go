package app

import (
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/rpc"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

func ptr(s string) *string { return &s }

var isoMillis = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z$`)

func (h *harness) menu(row string, path ...string) {
	h.t.Helper()
	if err := h.tt.RightClick(row); err != nil {
		h.t.Fatalf("right-click %q: %v", row, err)
	}
	h.settle()
	if err := h.tt.ChooseMenuItem(path...); err != nil {
		h.t.Fatalf("menu %v on %q: %v; items %q", path, row, err, h.tt.Menu())
	}
	h.settle()
}

func TestThreadMenuSendsLifecycleCommands(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "Newer", UpdatedAt: "2026-11-28T10:00:00Z"},
		{ID: "t2", ProjectID: "p1", Title: "Older pinned", UpdatedAt: "2026-11-27T10:00:00Z", PinnedAt: ptr("2026-11-27T11:00:00Z")},
	}, 1)

	// Pinned threads come first, even when older.
	if ids := h.a.threadOrder(); len(ids) != 2 || ids[0] != itemID("thread", envID, "t2") {
		t.Fatalf("order %v", ids)
	}

	h.stale = true // a new view does not have the Undo toasts
	cases := []struct {
		path []string
		want map[string]any
	}{
		{[]string{"Pin"}, map[string]any{"type": "thread.pin"}},
		{[]string{"Archive"}, map[string]any{"type": "thread.archive"}},
		{[]string{"Settle"}, map[string]any{"type": "thread.settle"}},
		{[]string{"Regenerate Title"}, map[string]any{"type": "thread.metadata.update", "regenerateTitle": true}},
		{[]string{"Snooze", snoozeHour()}, map[string]any{"type": "thread.snooze"}},
	}
	for _, tc := range cases {
		h.menu("Newer", tc.path...)
		cmd := h.b.last("dispatch")
		if cmd == nil || cmd["threadId"] != "t1" {
			t.Fatalf("%v sent %v", tc.path, cmd)
		}
		for k, v := range tc.want {
			if cmd[k] != v {
				t.Fatalf("%v sent %v, want %s=%v", tc.path, cmd, k, v)
			}
		}
	}
	if until, _ := h.b.last("dispatch")["snoozedUntil"].(string); !isoMillis.MatchString(until) {
		t.Fatalf("snoozedUntil %q", until)
	}
	h.menu("Older pinned", "Unpin")
	if cmd := h.b.last("dispatch"); cmd["type"] != "thread.unpin" || cmd["threadId"] != "t2" {
		t.Fatalf("unpin sent %v", cmd)
	}

	// Rename: Enter sends the trimmed title.
	h.menu("Newer", "Rename")
	if !h.tt.Focused("Thread title") {
		t.Fatal("rename field not focused")
	}
	h.tt.Key(ui.Cmd, ui.KeyA)
	h.tt.Type("  Better name ")
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if cmd := h.b.last("dispatch"); cmd["type"] != "thread.metadata.update" || cmd["title"] != "Better name" {
		t.Fatalf("rename sent %v", cmd)
	}

	// Delete asks first; Cancel sends nothing.
	before := len(h.b.sent)
	h.menu("Newer", "Delete…")
	if !h.tt.HasText("Delete “Newer”? This can't be undone.") {
		t.Fatalf("no dialog: %q", h.tt.Texts())
	}
	h.click("Cancel")
	if len(h.b.sent) != before {
		t.Fatal("deleted without confirming")
	}
	h.menu("Newer", "Delete…")
	h.click("Delete")
	if cmd := h.b.last("dispatch"); cmd["type"] != "thread.delete" || cmd["threadId"] != "t1" {
		t.Fatalf("delete sent %v", cmd)
	}
}

func TestSettledAndArchivedThreadsOfferTheWayBack(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "Done", UpdatedAt: "2026-11-28T10:00:00Z", SettledAt: ptr("2026-11-28T11:00:00Z"),
			SnoozedUntil: ptr("2999-01-01T00:00:00Z")},
		{ID: "t2", ProjectID: "p1", Title: "Shelved", UpdatedAt: "2026-11-27T10:00:00Z", ArchivedAt: ptr("2026-11-27T11:00:00Z")},
	}, 1)
	// Settled threads live in a collapsed group; expand it to reach "Done".
	if h.tt.HasText("Done") {
		t.Fatal("settled thread shown before expanding the Settled group")
	}
	h.click("Settled")
	if err := h.tt.RightClick("Done"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	items := h.tt.Menu()
	if !slices.Contains(items, "Reopen") || !slices.Contains(items, "Unsnooze") || slices.Contains(items, "Settle") {
		t.Fatalf("menu %q", items)
	}
	_ = h.tt.ChooseMenuItem("Reopen")
	h.settle()
	if cmd := h.b.last("dispatch"); cmd["type"] != "thread.unsettle" || cmd["reason"] != "user" {
		t.Fatalf("reopen sent %v", cmd)
	}

	if h.tt.HasText("Shelved") {
		t.Fatal("archived thread listed before Show archived")
	}
	h.click("Show archived")
	h.menu("Shelved", "Unarchive")
	if cmd := h.b.last("dispatch"); cmd["type"] != "thread.unarchive" || cmd["threadId"] != "t2" {
		t.Fatalf("unarchive sent %v", cmd)
	}
}

func TestOpeningAnUnreadThreadMarksItVisited(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "Fresh reply", Status: "completed", UpdatedAt: "2026-11-28T10:00:00.000Z",
			LatestRunCompletedAt: ptr("2026-11-28T09:59:00.000Z"), LastVisitedAt: ptr("2026-11-27T10:00:00.000Z")},
		{ID: "t2", ProjectID: "p1", Title: "Seen", Status: "completed", UpdatedAt: "2026-11-26T10:00:00.000Z",
			LatestRunCompletedAt: ptr("2026-11-26T09:00:00.000Z"), LastVisitedAt: ptr("2026-11-26T10:00:00.000Z")},
	}, 1)
	if !h.tt.HasText("Unread") {
		t.Fatalf("no unread marker: %q", h.tt.Texts())
	}
	h.click("Fresh reply")
	v := h.b.lastOfType("thread.visit")
	// visitedAt is the server's updatedAt, not this machine's clock.
	if v == nil || v["threadId"] != "t1" || v["opened"] != true || v["visitedAt"] != "2026-11-28T10:00:00.000Z" {
		t.Fatalf("visit %v", v)
	}
	// Opening a read thread still counts as an open, for search ranking.
	h.click("Seen")
	if v := h.b.lastOfType("thread.visit"); v["threadId"] != "t2" || v["opened"] != true {
		t.Fatalf("visit after switching: %v", v)
	}
}

// Pin, rename and archive move updatedAt on the server; they must not make a read thread unread.
func TestActionsOnAReadThreadKeepItRead(t *testing.T) {
	h := newHarness(t, true, nil)
	read := state.ThreadSummary{ID: "t1", ProjectID: "p1", Title: "Read", Status: "completed", UpdatedAt: "2026-11-28T10:00:00.000Z",
		LatestRunCompletedAt: ptr("2026-11-28T09:00:00.000Z"), LastVisitedAt: ptr("2026-11-28T10:00:00.000Z")}
	h.shell([]state.Project{project}, []state.ThreadSummary{read}, 1)
	h.menu("Read", "Pin")
	read.UpdatedAt, read.PinnedAt = "2026-11-28T12:00:00.000Z", ptr("2026-11-28T12:00:00.000Z")
	h.b.push(t, state.SubscribeShellRPC, map[string]any{"kind": "thread.updated", "sequence": 2, "location": "active", "thread": read})
	h.settle()
	if h.tt.HasText("Unread") {
		t.Fatal("pinning a read thread marked it unread")
	}
}

// A rename whose thread is archived mid-edit ends, and does not come back with Show archived.
func TestRenameEndsWhenItsThreadLeaves(t *testing.T) {
	h := newHarness(t, true, nil)
	th := state.ThreadSummary{ID: "t1", ProjectID: "p1", Title: "Doomed", UpdatedAt: "2026-11-28T10:00:00.000Z"}
	h.shell([]state.Project{project}, []state.ThreadSummary{th}, 1)
	h.menu("Doomed", "Rename")
	th.ArchivedAt = ptr("2026-11-28T11:00:00.000Z")
	h.b.push(t, state.SubscribeShellRPC, map[string]any{"kind": "thread.updated", "sequence": 2, "location": "archived", "thread": th})
	h.settle()
	h.click("Show archived")
	if h.a.rename.id != "" || h.tt.Focused("Thread title") {
		t.Fatalf("rename still open: %+v", h.a.rename)
	}
}

// Deleting the open thread leaves its page.
func TestDeletingTheOpenThreadLeavesIt(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Gone", UpdatedAt: "2026-11-28T10:00:00.000Z"}}, 1)
	h.click("Gone")
	h.menu("Gone", "Delete…")
	h.click("Delete")
	if h.a.page == pageThread || h.a.threadID != "" {
		t.Fatalf("still on page %d thread %q", h.a.page, h.a.threadID)
	}
}

// A sidebar error clears as soon as the next thread action succeeds, so a
// stale failure can't outlive the action that caused it.
func TestSidebarErrorClearsOnTheNextAction(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix the bug"}}, 1)
	h.b.reply["dispatch"] = func(map[string]any) (any, error) {
		return nil, &rpc.FailError{Tag: "OrchestrationError", Message: "thread is archived"}
	}
	h.menu("Fix the bug", "Pin")
	if !h.tt.HasText("thread is archived") {
		t.Fatalf("no sidebar error shown: %q", h.tt.Texts())
	}
	delete(h.b.reply, "dispatch")
	h.stale = true // a new view does not have the Undo toast
	h.menu("Fix the bug", "Settle")
	if h.tt.HasText("thread is archived") {
		t.Fatalf("error outlived the next action: %q", h.tt.Texts())
	}
}

// The button that deletes for good must not look like any other main button.
func TestTheDeleteButtonIsRed(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.a.confirmDelete = []string{itemID("thread", envID, "t1")}
	h.a.deleting.Set(true)
	h.settle()
	h.tt.Advance(time.Second)
	h.snapshot("delete-thread")
	button, ok := h.tt.AccessNamed("Delete")
	if !ok {
		t.Fatal("no Delete button")
	}
	at, img := button.Bounds, h.tt.Image()
	scale := float32(img.Bounds().Dx()) / h.width
	r, g, b, _ := img.At(int((at.X+6)*scale), int((at.Y+at.H/2)*scale)).RGBA()
	if r < 2*g || r < 2*b {
		t.Fatalf("it is %d %d %d", r>>8, g>>8, b>>8)
	}
}
