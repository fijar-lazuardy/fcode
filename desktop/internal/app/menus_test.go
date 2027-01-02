package app

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// menuHarness has a thread in a group, and one to put into it.
func menuHarness(t *testing.T, groups ...*state.ThreadGroup) *harness {
	h := newHarness(t, true, nil)
	h.config(json.RawMessage(walkSettings))
	threads := []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix the bug"}}
	for i, g := range append([]*state.ThreadGroup{billing}, groups...) {
		threads = append(threads, state.ThreadSummary{ID: "g" + string(rune('a'+i)), ProjectID: "p1", Title: "In " + g.Name, Group: g})
	}
	h.shell([]state.Project{project}, threads, 1)
	return h
}

// downTo presses Down until the menu item of that name has the focus.
func (h *harness) downTo(name string) {
	h.t.Helper()
	for range 30 {
		if h.tt.Focused(name) {
			return
		}
		h.keys(0, ui.KeyDown)
	}
	h.t.Fatalf("Down never reaches %q in %q", name, h.drawnMenu())
}

func TestMenuKeys(t *testing.T) {
	h := menuHarness(t)
	if err := h.tt.Focus("Fix the bug"); err != nil {
		t.Fatal(err)
	}
	h.keys(ui.Shift, ui.KeyF10)
	if len(h.drawnMenu()) == 0 {
		t.Fatal("Shift+F10 opens no menu")
	}
	h.downTo("Group")
	h.keys(0, ui.KeyRight)
	if _, ok := h.menuEntry("Billing", true); !ok {
		t.Fatalf("Right opens no submenu: %q", h.drawnMenu())
	}
	h.keys(0, ui.KeyLeft)
	if _, ok := h.menuEntry("Billing", true); ok || !h.tt.Focused("Group") {
		t.Fatalf("Left does not go back: %q", h.drawnMenu())
	}
	h.keys(0, ui.KeyEnter)
	if _, ok := h.menuEntry("Billing", true); !ok {
		t.Fatalf("Enter opens no submenu: %q", h.drawnMenu())
	}
	h.keys(0, ui.KeyEscape)
	h.keys(0, ui.KeyEscape)
	if left := h.drawnMenu(); len(left) > 0 || !h.tt.Focused("Fix the bug") {
		t.Fatalf("Escape leaves %q, row focused %v", left, h.tt.Focused("Fix the bug"))
	}
	h.keys(0, ui.KeyContextMenu)
	h.downTo("Pin")
	h.keys(0, ui.KeyEnter)
	if got := h.b.last("dispatch"); got["type"] != "thread.pin" {
		t.Errorf("Enter sent %v", got)
	}
}

func TestFindGroupOpensTheCommandBox(t *testing.T) {
	var groups []*state.ThreadGroup
	for _, name := range strings.Fields("Ada Bee Cat Dot Elk Fox Gnu Hen Ibis") {
		groups = append(groups, &state.ThreadGroup{ID: name, Name: name, Icon: billing.Icon})
	}
	h := menuHarness(t, groups...)
	h.resize(1100, 1000) // the group rows come before it
	h.menu("Fix the bug", "Group", "Find group…")
	if !h.a.commands.Open.Peek() || h.a.commands.Query.Peek() != "group" || !h.tt.HasText("Ibis") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
}

// inWindow reports whether what shows under that name is wholly in the window.
func (h *harness) inWindow(a ui.AccessInfo) bool {
	b := a.Bounds
	return b.X >= 0 && b.Y >= 0 && b.X+b.W <= h.width+0.5 && b.Y+b.H <= h.height+0.5
}

func TestMenusFitASmallWindow(t *testing.T) {
	h := menuHarness(t)
	h.click("Fix the bug")
	h.thread("t1", threadSnap{})
	h.a.setTextSize(len(textSizes) - 1)
	h.resize(480, 360)
	h.click("Thread actions")
	// The menu is higher than the window: it scrolls to what has the focus.
	// With no room for a submenu beside it, the groups are in the menu.
	for _, name := range []string{"Rename", "Billing", "Delete…"} {
		h.downTo(name)
		if a, _ := h.menuEntry(name, true); !h.inWindow(a) {
			t.Errorf("%q is cut off at %+v", name, a.Bounds)
		}
	}
	if _, ok := h.menuEntry("Group", false); ok {
		t.Errorf("a submenu that cannot fit: %q", h.drawnMenu())
	}
	h.snapshot("menu-small")
	h.keys(0, ui.KeyEscape)
	if left := h.drawnMenu(); len(left) > 0 || !h.tt.Focused("Thread actions") {
		t.Errorf("Escape leaves %q, button focused %v", left, h.tt.Focused("Thread actions"))
	}
}

func TestMenuSnapshots(t *testing.T) {
	h := menuHarness(t)
	h.click("Fix the bug")
	h.thread("t1", threadSnap{})
	h.resize(1100, 760)
	h.rightClick("Fix the bug")
	h.snapshot("menu-thread")
	h.downTo("Snooze")
	h.keys(0, ui.KeyRight)
	h.snapshot("menu-thread-snooze")
	h.keys(0, ui.KeyEscape)
	h.keys(0, ui.KeyEscape)
	m := openModeThread(t, modeSnap{provider: "claude", runtime: state.FullAccess})
	m.click("Permissions: Full access")
	m.snapshot("menu-permission")

	b := branchHarness(t)
	b.snapshot("popup-branch")
}
