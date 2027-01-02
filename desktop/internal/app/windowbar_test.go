package app

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

func TestWindowButtons(t *testing.T) {
	h := foldHarness(t)
	for _, page := range []struct {
		name string
		open func()
	}{
		{"thread", func() {}},
		{"settings", h.a.openSettings},
		{"usage", h.a.openUsage},
		{"add project", h.a.openAddProject},
	} {
		h.a.do(page.open)()
		for _, width := range []float32{480, 1100} {
			h.resize(width, 760)
			h.pressed = nil
			// The corner pixel closes the window.
			h.tt.ClickAt(ui.Point{X: width - 0.5, Y: 0.5})
			h.click("Maximize")
			h.click("Minimize")
			if want := []string{"close", "maximize", "minimize"}; !slices.Equal(h.pressed, want) {
				t.Errorf("%s at %v: pressed %q, want %q", page.name, width, h.pressed, want)
			}
		}
	}
	h.a.SetWindowState(true, true)
	h.settle()
	h.shows("Restore")
	h.hides("Maximize")
	h.a.SetWindowState(false, false)
	h.settle()
	h.shows("Maximize")
	h.look("windowbar-inactive")
}

func TestWindowButtonsBeforePairing(t *testing.T) {
	h := newHarness(t, false, nil)
	h.click("Close window")
	if !slices.Equal(h.pressed, []string{"close"}) {
		t.Errorf("pressed %q", h.pressed)
	}
}

// macOS draws its buttons over the top left corner.
func TestBarKeepsClearOfTheSystemsButtons(t *testing.T) {
	h := foldHarness(t)
	h.a.opts.Controls = nil
	h.stale = true // the view made anew has no title bar
	h.resize(1100, 760)
	h.tt.SetTitleBar(ui.TitleBar{Height: topBarH, Left: 70, Bottom: 30})
	h.settle()
	if b := h.bounds("Hide sidebar"); b.X < 70 {
		t.Errorf("the sidebar's button is at %v", b.X)
	}
	title := h.bounds("Switch branch")
	h.keys(ui.Cmd, ui.KeyB)
	if b := h.bounds("Show sidebar"); b.X < 70 {
		t.Errorf("without the sidebar, its button is at %v", b.X)
	}
	if got := h.bounds("Switch branch"); got.Y != title.Y {
		t.Errorf("the bar moved from %v to %v", title.Y, got.Y)
	}
}

func TestSidebarIsPutAway(t *testing.T) {
	h := foldHarness(t)
	h.resize(1100, 760)
	at := h.bounds("Hide sidebar")
	h.click("Hide sidebar")
	h.hides("Other work", "Hide sidebar")
	h.shows("App /")
	if b := h.bounds("Show sidebar"); b != at {
		t.Errorf("the button moved from %+v to %+v", at, b)
	}
	if h.overlay() || h.a.sidebarRoom() != 0 {
		t.Errorf("over the page %v, takes %v", h.overlay(), h.a.sidebarRoom())
	}
	h.look("windowbar-no-sidebar")
	if !loadPrefs(h.prefs).SidebarHidden {
		t.Error("not saved")
	}

	// What only the sidebar shows still opens it, over the page.
	h.a.do(func() { h.a.run(CmdSelectThreads) })()
	h.settle()
	if !h.overlay() {
		t.Fatal("selecting threads does not show them")
	}
	h.click("Hide sidebar")
	if h.overlay() || !h.a.sidebarHidden.Peek() {
		t.Fatal("the button over the page does not close it")
	}

	h.keys(ui.Cmd, ui.KeyB)
	h.shows("Other work")
	h.hides("Show sidebar", "App /")
	if loadPrefs(h.prefs).SidebarHidden {
		t.Error("its return is not saved")
	}

	// A narrow window opens it over the page and leaves the setting alone.
	h.resize(480, 760)
	h.keys(ui.Cmd, ui.KeyB)
	if !h.overlay() || h.a.sidebarHidden.Peek() {
		t.Errorf("narrow: open %v, hidden %v", h.overlay(), h.a.sidebarHidden.Peek())
	}
}

func TestTightBarPutsTabsInTheMenu(t *testing.T) {
	h := headerHarness(t, "Fix the bug", "main", state.ThreadSummary{ID: "t1", ProjectID: "p1", Title: "Row", Status: "running"})
	h.resize(480, 760)
	h.look("windowbar-480")
	h.hides("Pull requests", "Issues")
	for _, tab := range []string{"Pull requests", "Issues"} {
		h.openTab(tab)
		if !h.a.rightPanelOpen[h.a.gitPanelKey(h.a.env(envID))] {
			t.Errorf("%s does not open the panel", tab)
		}
	}
	h.resize(1100, 760)
	h.openMenu("Thread actions")
	if err := h.chooseItem("Issues"); err == nil {
		t.Error("the menu repeats the bar's buttons")
	}
}
