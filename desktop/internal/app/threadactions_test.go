package app

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	style "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/rpc"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

func ptr(s string) *string { return &s }

var isoMillis = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z$`)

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
		{[]string{"Regenerate title"}, map[string]any{"type": "thread.metadata.update", "regenerateTitle": true}},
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
	if !h.tt.HasText("“Newer” and its messages are removed for good. Your code stays as it is.") {
		t.Fatalf("no dialog: %q", h.tt.Texts())
	}
	h.click("Cancel")
	if len(h.b.sent) != before {
		t.Fatal("deleted without confirming")
	}
	h.menu("Newer", "Delete…")
	h.click("Delete thread")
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
	h.rightClick("Done")
	items := h.menuItems()
	if !slices.Contains(items, "Reopen") || !slices.Contains(items, "Unsnooze") || slices.Contains(items, "Settle") {
		t.Fatalf("menu %q", items)
	}
	_ = h.chooseItem("Reopen")
	if cmd := h.b.last("dispatch"); cmd["type"] != "thread.unsettle" || cmd["reason"] != "user" {
		t.Fatalf("reopen sent %v", cmd)
	}

	if h.tt.HasText("Shelved") {
		t.Fatal("archived thread listed before Show archived")
	}
	h.showArchived()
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
	if !h.tt.HasText("Done") {
		t.Fatalf("no Done marker: %q", h.tt.Texts())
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
	if h.tt.HasText("Done") {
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
	h.showArchived()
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
	h.click("Delete thread")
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

// The button that deletes for good must not look like any other main button. It
// fades under the pointer and more while pressed, and stays readable.
func TestTheDeleteButtonIsRed(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.a.confirmDelete = []string{itemID("thread", envID, "t1")}
	h.a.deleting.Set(true)
	h.settle()
	h.tt.Advance(time.Second)
	h.snapshot("delete-thread")
	button, ok := h.tt.AccessNamed("Delete thread")
	if !ok {
		t.Fatal("no Delete button")
	}
	at := button.Bounds
	spot := ui.Point{X: at.X + 6, Y: at.Y + at.H/2}
	fill := func() style.Color {
		h.tt.Advance(time.Second)
		img := h.tt.Image()
		scale := float32(img.Bounds().Dx()) / h.width
		r, g, b, _ := img.At(int(spot.X*scale), int(spot.Y*scale)).RGBA()
		return style.RGB(uint8(r>>8), uint8(g>>8), uint8(b>>8))
	}
	p := paletteByID(defaultPaletteID)
	for _, mode := range []struct {
		name   string
		dark   bool
		scheme colorScheme
	}{{"light", false, p.light}, {"dark", true, p.dark}} {
		h.tt.SetDark(mode.dark)
		check := func(state string, opacity float32) {
			t.Helper()
			got, want := fill().SRGB(), mode.scheme.danger.Alpha(opacity).Over(mode.scheme.popup).SRGB()
			far := func(a, b uint8) bool { return int(a)-int(b) > 2 || int(b)-int(a) > 2 }
			if far(got.R, want.R) || far(got.G, want.G) || far(got.B, want.B) {
				t.Errorf("%s %s: fill %v, want %v", mode.name, state, got, want)
			}
			// The label is semibold, which 3 to 1 is enough for.
			if c := contrastRatio(mode.scheme.background, got); c < 3 {
				t.Errorf("%s %s: label contrast %.2f", mode.name, state, c)
			}
		}
		// The label is drawn in the background color.
		label := func(state string) {
			t.Helper()
			img, want := h.tt.Image(), mode.scheme.background.SRGB()
			scale := float32(img.Bounds().Dx()) / h.width
			near := func(a uint32, b uint8) bool { d := int(a>>8) - int(b); return d > -12 && d < 12 }
			for y := int(at.Y * scale); y < int((at.Y+at.H)*scale); y++ {
				for x := int((at.X + 8) * scale); x < int((at.X+at.W-8)*scale); x++ {
					if r, g, b, _ := img.At(x, y).RGBA(); near(r, want.R) && near(g, want.G) && near(b, want.B) {
						return
					}
				}
			}
			t.Errorf("%s %s: no label in the background color", mode.name, state)
		}
		h.tt.MoveTo(ui.Point{X: 2, Y: 2})
		check("at rest", 1)
		label("at rest")
		h.tt.MoveTo(spot)
		check("under the pointer", 0.85)
		label("under the pointer")
		h.tt.PressButton(spot, 0, 1)
		check("pressed", 0.70)
		label("pressed")
		// Let go elsewhere, which chooses nothing.
		h.tt.MoveTo(ui.Point{X: 2, Y: 2})
		h.tt.ReleaseButton(ui.Point{X: 2, Y: 2}, 0)
	}
}

// The question about one thread names it and says what goes with it, which
// includes its worktree where the server is set to delete that.
func TestDeletingOneThreadSaysWhatGoes(t *testing.T) {
	const rules = `{"type":"snapshot","config":{"providers":[],"settings":{"storageCleanup":{"worktreeOnDelete":%v}}}}`
	for _, deletes := range []bool{false, true} {
		for _, worktree := range []*string{nil, ptr("/work/tree")} {
			h := newHarness(t, true, nil)
			h.b.opts.OnConfig(json.RawMessage(fmt.Sprintf(rules, deletes)))
			h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Gone", WorktreePath: worktree}}, 1)
			h.menu("Gone", "Delete…")
			h.shows("Delete this thread?", "Delete thread")
			said := strings.Join(h.tt.Texts(), "\n")
			tree := deletes && worktree != nil
			if !strings.Contains(said, "“Gone” and its messages are removed for good.") ||
				strings.Contains(said, "deletes the thread's worktree") != tree || strings.Contains(said, "Your code stays as it is.") == tree {
				t.Errorf("deletes %v, worktree %v: %q", deletes, worktree != nil, said)
			}
		}
	}
}

// A question is answered at most once, and closes unanswered when what it is
// about goes or the page does.
func TestADeleteQuestionActsOnceOrNotAtAll(t *testing.T) {
	one := state.ThreadSummary{ID: "t1", ProjectID: "p1", Title: "One", UpdatedAt: "2026-11-28T10:00:00.000Z"}
	two := state.ThreadSummary{ID: "t2", ProjectID: "p1", Title: "Two", UpdatedAt: "2026-11-28T10:00:00.000Z"}
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{one, two}, 1)
	sent := func() (n int) {
		for _, c := range h.b.sent {
			if c.payload["type"] == "thread.delete" {
				n++
			}
		}
		return n
	}

	h.menu("One", "Delete…")
	h.a.do(h.a.answerDelete)()
	h.a.do(h.a.answerDelete)()
	h.settle()
	if sent() != 1 {
		t.Fatalf("deleted %d times: %q", sent(), h.b.sent)
	}
	// A list that emptied while the question showed deletes nothing.
	h.a.confirmDelete = nil
	h.a.deleting.Set(true)
	h.a.do(h.a.answerDelete)()

	ran := 0
	h.a.do(func() { h.a.askDelete("Delete it?", "It goes.", "Delete", nil, func() { ran++ }) })()
	h.a.do(h.a.answerAsk)()
	h.a.do(h.a.answerAsk)()
	if ran != 1 {
		t.Fatalf("answered %d times", ran)
	}

	// Leaving the page.
	h.menu("Two", "Delete…")
	h.a.do(func() { h.a.askDelete("Delete it?", "It goes.", "Delete", nil, func() { ran++ }) })()
	h.a.do(func() { h.a.choose(itemID("thread", envID, "t1")) })()
	h.settle()
	h.a.do(h.a.answerAsk)()
	h.a.do(h.a.answerDelete)()
	if h.a.asking.open.Peek() || h.a.deleting.Peek() || ran != 1 || sent() != 1 {
		t.Fatalf("left the page: asking %v, deleting %v, ran %d, sent %d", h.a.asking.open.Peek(), h.a.deleting.Peek(), ran, sent())
	}

	// Another client deletes the thread.
	h.menu("Two", "Delete…")
	h.shell([]state.Project{project}, []state.ThreadSummary{one}, 2)
	h.settle()
	if h.a.deleting.Peek() {
		t.Fatalf("still asking about a thread that is gone: %q", h.tt.Texts())
	}
	if sent() != 1 {
		t.Fatalf("deleted a thread that was gone: %q", h.b.sent)
	}
}

// The same for the question about a task that another client deletes.
func TestAQuestionClosesWhenItsSubjectGoes(t *testing.T) {
	h := openTasks(t, scheduled("a", "Triage", nil), scheduled("b", "Other", nil))
	h.click("Delete…")
	h.tasks()
	if h.a.asking.open.Peek() || h.b.last("scheduledTasks.delete") != nil {
		t.Fatalf("still asking: %q", h.tt.Texts())
	}
}
