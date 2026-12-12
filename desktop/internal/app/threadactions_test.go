package app

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/rpc"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// menuItems is what the context menu shows, "-" for separators.
func menuItems(t *testing.T, h *harness) []string {
	t.Helper()
	items := h.tt.Menu()
	if items == nil {
		t.Fatalf("no context menu shown")
	}
	return items
}

func ptr(s string) *string { return &s }

// Test 1: right-click a thread row, Rename, and the trimmed title is sent;
// an empty or unchanged title sends nothing.
func TestRenameSendsTheTrimmedTitle(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "Fix the bug"},
	}, 1)
	if err := h.tt.RightClick("Fix the bug"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(menuItems(t, h), "|"); got != "Rename…|Pin|-|Show changes panel|-|Archive" {
		t.Fatalf("menu %q", got)
	}
	if err := h.tt.ChooseMenuItem("Rename…"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !h.a.rename.open || h.a.rename.text != "Fix the bug" {
		t.Fatalf("rename form %+v", h.a.rename)
	}
	// An unchanged title just closes.
	if err := h.tt.Click("Rename"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if h.b.last("dispatch") != nil {
		t.Fatalf("unchanged title sent %v", h.b.last("dispatch"))
	}
	if h.a.rename.open {
		t.Fatal("modal stayed open on an unchanged title")
	}

	// A changed, padded title is trimmed and sent.
	if err := h.tt.RightClick("Fix the bug"); err != nil {
		t.Fatal(err)
	}
	if err := h.tt.ChooseMenuItem("Rename…"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.tt.Type(" Renamed ")
	h.settle()
	if err := h.tt.Click("Rename"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	cmd := h.b.last("dispatch")
	if cmd == nil || cmd["type"] != "thread.metadata.update" || cmd["threadId"] != "t1" || cmd["title"] != "Renamed" || cmd["commandId"] == "" {
		t.Fatalf("dispatch %v", cmd)
	}
	if h.a.rename.open {
		t.Fatal("modal stayed open after success")
	}
}

// Test 2: a failed rename keeps the modal open with the error and the text.
func TestFailedRenameKeepsTheModal(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix"}}, 1)
	if err := h.tt.RightClick("Fix"); err != nil {
		t.Fatal(err)
	}
	if err := h.tt.ChooseMenuItem("Rename…"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.b.reply["dispatch"] = func(map[string]any) (any, error) {
		return nil, &rpc.FailError{Tag: "OrchestrationError", Message: "thread not found"}
	}
	h.tt.Type("New name")
	if err := h.tt.Click("Rename"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !h.a.rename.open || h.a.rename.text != "New name" || !h.tt.HasText("Not renamed: thread not found") {
		t.Fatalf("open %v text %q, texts %q", h.a.rename.open, h.a.rename.text, h.tt.Texts())
	}
}

// Test 3: pinning moves the thread to the top of its project and threadOrder
// (Ctrl+Tab) follows the sidebar.
func TestPinMovesThreadToTheTop(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "Newest", UpdatedAt: "2026-12-01T10:00:00Z"},
		{ID: "t2", ProjectID: "p1", Title: "Older", UpdatedAt: "2026-11-28T10:00:00Z"},
	}, 1)
	// Pin the older thread through the command and the shell echo.
	if err := h.tt.RightClick("Older"); err != nil {
		t.Fatal(err)
	}
	if err := h.tt.ChooseMenuItem("Pin"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	cmd := h.b.last("dispatch")
	if cmd == nil || cmd["type"] != "thread.pin" || cmd["threadId"] != "t2" || cmd["commandId"] == "" {
		t.Fatalf("dispatch %v", cmd)
	}
	h.shell([]state.Project{project}, []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "Newest", UpdatedAt: "2026-12-01T10:00:00Z"},
		{ID: "t2", ProjectID: "p1", Title: "Older", UpdatedAt: "2026-11-28T10:00:00Z", PinnedAt: ptr("2026-12-02T09:00:00Z")},
	}, 2)
	if got := h.a.threadOrder(); len(got) != 2 || !strings.HasSuffix(got[0], "|t2") {
		t.Fatalf("order %v", got)
	}
	// The row shows the pin icon (a pin icon element before the title) and
	// Ctrl+Tab lands on it first.
	h.tt.Key(ui.Ctrl, ui.KeyTab)
	h.settle()
	if h.a.threadID != "t2" {
		t.Fatalf("Ctrl+Tab opened %q", h.a.threadID)
	}
}

// Test 4: a pinned thread's menu says Unpin and sends thread.unpin.
func TestUnpinFromTheMenu(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "Pinned", PinnedAt: ptr("2026-12-02T09:00:00Z")},
	}, 1)
	if err := h.tt.RightClick("Pinned"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(menuItems(t, h), "|"); got != "Rename…|Unpin|-|Show changes panel|-|Archive" {
		t.Fatalf("menu %q", got)
	}
	if err := h.tt.ChooseMenuItem("Unpin"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	cmd := h.b.last("dispatch")
	if cmd == nil || cmd["type"] != "thread.unpin" || cmd["threadId"] != "t1" {
		t.Fatalf("dispatch %v", cmd)
	}
}

// Test 5: Archive is disabled while the thread has a run going.
func TestArchiveDisabledWhileRunning(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "Busy", ActiveRunID: ptr("r1")},
	}, 1)
	if err := h.tt.RightClick("Busy"); err != nil {
		t.Fatal(err)
	}
	items := h.tt.Menu()
	found := false
	for _, it := range items {
		if it == "Archive (stop the turn first)" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no disabled archive item in %q", items)
	}
	if err := h.tt.ChooseMenuItem("Archive (stop the turn first)"); err == nil {
		t.Fatal("chose the disabled archive item")
	}
	if h.b.last("dispatch") != nil {
		t.Fatalf("dispatched %v", h.b.last("dispatch"))
	}
}

// Test 6: archiving the open thread from elsewhere closes the page when the
// shell update drops it.
func TestArchivingTheOpenThreadClosesThePage(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix"}}, 1)
	h.click("Fix")
	h.thread("t1", threadSnap{})
	h.b.push(h.t, state.SubscribeShellRPC, map[string]any{
		"kind": "thread.updated", "sequence": 2, "location": "archive",
		"thread": map[string]any{"id": "t1", "projectId": "p1", "title": "Fix", "status": "idle"},
	})
	h.settle()
	if h.a.page != pageNone || h.a.selected != "" {
		t.Fatalf("page %d selected %q after the thread vanished", h.a.page, h.a.selected)
	}
}

// Test 7: Settings lists archived threads per server; Unarchive sends
// thread.unarchive and removes the row.
func TestArchivedSettingsList(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, nil, 1)
	h.b.reply[state.ArchivedShellRPC] = func(map[string]any) (any, error) {
		return map[string]any{
			"projects": []any{map[string]any{"id": "p1", "title": "App", "workspaceRoot": "/home/u/app"}},
			"threads": []any{map[string]any{
				"id": "t9", "projectId": "p1", "title": "Old thread", "status": "idle",
				"updatedAt": "2026-11-28T10:00:00.000Z", "archivedAt": "2026-12-03T08:00:00.000Z",
			}},
		}, nil
	}
	h.openSettings()
	if !h.tt.HasText("Old thread") || !h.tt.HasText("App") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
	h.click("Unarchive")
	cmd := h.b.last("dispatch")
	if cmd == nil || cmd["type"] != "thread.unarchive" || cmd["threadId"] != "t9" {
		t.Fatalf("dispatch %v", cmd)
	}
	if h.tt.HasText("Old thread") {
		t.Fatal("row stayed after unarchive")
	}
}

// Test 8: a failed archive shows a toast with the server's message.
func TestFailedArchiveShowsAToast(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix"}}, 1)
	h.b.reply["dispatch"] = func(map[string]any) (any, error) {
		return nil, &rpc.FailError{Tag: "OrchestrationError", Message: "thread has running delegated tasks"}
	}
	if err := h.tt.RightClick("Fix"); err != nil {
		t.Fatal(err)
	}
	if err := h.tt.ChooseMenuItem("Archive"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !h.tt.HasText("Couldn't archive: thread has running delegated tasks") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
}

// Test 9: the app-menu commands do nothing without an open thread.
func TestThreadCommandsNeedAnOpenThread(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix"}}, 1)
	h.a.RunCommand(CmdRenameThread)
	h.a.RunCommand(CmdTogglePin)
	h.a.RunCommand(CmdArchiveThread)
	h.settle()
	if h.b.last("dispatch") != nil || h.a.rename.open {
		t.Fatalf("dispatched %v, rename open %v", h.b.last("dispatch"), h.a.rename.open)
	}
	// With a thread open they act on it.
	h.click("Fix")
	h.a.RunCommand(CmdTogglePin)
	h.settle()
	if cmd := h.b.last("dispatch"); cmd == nil || cmd["type"] != "thread.pin" || cmd["threadId"] != "t1" {
		t.Fatalf("dispatch %v", cmd)
	}
}

// The header ⋯ button opens the same menu as the sidebar row.
func TestHeaderMenuButton(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix"}}, 1)
	h.click("Fix")
	if err := h.tt.Click("Thread actions"); err != nil {
		t.Fatalf("no ⋯ button: %v; texts %q", err, h.tt.Texts())
	}
	if got := strings.Join(menuItems(t, h), "|"); got != "Rename…|Pin|-|Show changes panel|-|Archive" {
		t.Fatalf("menu %q", got)
	}
	if err := h.tt.ChooseMenuItem("Archive"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	cmd := h.b.last("dispatch")
	if cmd == nil || cmd["type"] != "thread.archive" || cmd["threadId"] != "t1" {
		t.Fatalf("dispatch %v", cmd)
	}
}

func TestArchivedShellDecodes(t *testing.T) {
	var s state.ArchivedShell
	raw := json.RawMessage(`{"projects":[{"id":"p1","title":"App","workspaceRoot":"/w"}],
		"threads":[{"id":"t1","projectId":"p1","title":"Old","status":"idle","updatedAt":"2026-11-28T10:00:00.000Z","archivedAt":"2026-12-03T08:00:00.000Z"}]}`)
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	if len(s.Threads) != 1 || s.Threads[0].ArchivedAt != "2026-12-03T08:00:00.000Z" || s.Threads[0].ID != "t1" {
		t.Fatalf("%+v", s)
	}
}
