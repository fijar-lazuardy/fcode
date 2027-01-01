package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// panelOn reports that the open thread's panel shows view.
func (h *harness) panelOn(view panelView) bool {
	e := h.a.env(h.a.envID)
	return h.a.rightPanelOpen[h.a.gitPanelKey(e)] && h.a.getGitPanel(e).view == view
}

// showPanel opens the panel on view, as the header's buttons do.
func (h *harness) showPanel(view panelView) {
	h.t.Helper()
	if !h.panelOn(view) {
		h.a.do(func() { h.a.togglePanelTab(h.a.env(h.a.envID), view) })()
	}
	h.settle()
}

// filter picks an option of the dropdown filter called name.
func (h *harness) filter(name, option string) {
	h.t.Helper()
	h.pick(name, option)
	h.settle()
}

// pick is filter without the replies to what it asked for.
func (h *harness) pick(name, option string) {
	h.t.Helper()
	h.tt.ClickAt(h.item(func(a ui.AccessInfo) bool { return strings.HasPrefix(a.Name, name+": ") }))
	h.tt.Frame()
	h.tt.ClickAt(h.item(func(a ui.AccessInfo) bool {
		return (a.Role == ui.RoleMenuItem || a.Role == ui.RoleMenuItemCheckBox || a.Role == ui.RoleMenuItemRadio) && a.Name == option
	}))
	h.tt.Frame()
}

// item is the middle of the element that is.
func (h *harness) item(is func(ui.AccessInfo) bool) ui.Point {
	h.t.Helper()
	for _, a := range h.tt.AccessAll() {
		if is(a) {
			return ui.Point{X: a.Bounds.X + a.Bounds.W/2, Y: a.Bounds.Y + a.Bounds.H/2}
		}
	}
	h.t.Fatalf("no such element; texts %q", h.tt.Texts())
	return ui.Point{}
}

func TestHeaderButtonsOpenSwitchAndCloseThePanel(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.click("Pull requests")
	if !h.panelOn(panelPRs) {
		t.Fatal("the pull request button did not open its tab")
	}
	h.click("Issues")
	if !h.panelOn(panelIssues) {
		t.Fatal("the issue button did not switch tabs")
	}
	h.click("Issues")
	if h.a.rightPanelOpen[h.a.gitPanelKey(h.a.env(h.a.envID))] {
		t.Fatal("the button of the shown tab did not close the panel")
	}
	// The panel's own button reopens the tab it had.
	h.click("Show changes panel")
	if !h.panelOn(panelIssues) {
		t.Fatalf("panel reopened on %v", h.a.getGitPanel(h.a.env(h.a.envID)).view)
	}
}

// emptyLists answers that there is a provider and a tracker, with nothing.
func (h *harness) emptyLists() {
	h.b.reply["pullRequests.list"] = func(map[string]any) (any, error) {
		return map[string]any{"providers": []any{map[string]any{"host": "github.com", "kind": "github", "configured": true}}, "entries": []any{}}, nil
	}
	h.b.reply["issues.list"] = func(map[string]any) (any, error) {
		return map[string]any{"trackers": []any{map[string]any{"tracker": "github", "host": "github.com", "configured": true, "status": "ready"}}, "entries": []any{}}, nil
	}
}

func TestPanelTabsLoadOnceAndRefreshThemselves(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.emptyLists()
	want := func(when string, prs, issues int) {
		t.Helper()
		if h.calls("pullRequests.list") != prs || h.calls("issues.list") != issues {
			t.Fatalf("%s: %d pull request and %d issue lists, want %d and %d",
				when, h.calls("pullRequests.list"), h.calls("issues.list"), prs, issues)
		}
	}
	want("closed panel", 0, 0)
	h.showPanel(panelPRs)
	want("first shown", 1, 0)
	h.showPanel(panelIssues)
	h.showPanel(panelPRs)
	want("switched back", 1, 1)
	h.click("Refresh")
	want("refresh on PRs", 2, 1)
	h.showPanel(panelIssues)
	h.click("Refresh")
	want("refresh on Issues", 2, 2)
}

func TestPanelRefreshSpinsOnlyWhileLoading(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.showPanel(panelPRs)
	if h.tt.Animating() {
		t.Fatal("something animates in an idle panel")
	}
	pp := h.a.getPRPanel(h.a.env(h.a.envID), "p1")
	h.a.do(func() { pp.loading = true })()
	h.tt.Frame()
	if !h.tt.Animating() {
		t.Fatal("the refresh does not turn while the tab loads")
	}
	h.a.do(func() { pp.loading = false })()
	h.tt.Frame()
	h.tt.Frame()
	if h.tt.Animating() {
		t.Fatal("the refresh keeps turning")
	}
}

func TestPanelOutputHasNothingToRefresh(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.showPanel(panelOutput)
	sent := len(h.b.sent)
	h.click("Refresh")
	if len(h.b.sent) != sent || !h.tt.HasText("Nothing has run in this thread yet.") {
		t.Fatalf("sent %d, texts %q", len(h.b.sent)-sent, h.tt.Texts())
	}
}

func TestPanelTabsFitTheNarrowestPanel(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.resize(564, 500)
	h.showPanel(panelChanges)
	var end float32
	seen := 0
	for _, a := range h.tt.AccessAll() {
		if a.Role != ui.RoleTab && a.Name != "Refresh" {
			continue
		}
		if a.Bounds.X < end || a.Bounds.X+a.Bounds.W > 564 {
			t.Errorf("%q spans %v to %v after %v", a.Name, a.Bounds.X, a.Bounds.X+a.Bounds.W, end)
		}
		end = a.Bounds.X + a.Bounds.W
		seen++
	}
	if seen != len(panelTabs)+1 {
		t.Fatalf("found %d of the tabs and refresh", seen)
	}
	h.snapshot("panel-narrow-300")
}

func TestPanelEmptyStates(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.emptyLists()
	for view, title := range map[panelView]string{
		panelPRs:    "No pull requests",
		panelIssues: "No issues",
		panelOutput: "Nothing has run in this thread yet.",
	} {
		h.showPanel(view)
		if !h.tt.HasText(title) {
			t.Errorf("%v: texts %q", view, h.tt.Texts())
		}
	}
	h.showPanel(panelPRs)
	h.snapshot("panel-empty")
}

// New issue keeps its place where none can be written, and says why.
func TestNewIssueSaysWhyItIsOff(t *testing.T) {
	h := openThread(t, threadSnap{})
	scopes := []any{}
	h.b.reply["issues.list"] = func(map[string]any) (any, error) {
		return map[string]any{"trackers": []any{map[string]any{"tracker": "github", "host": "github.com", "configured": true, "status": "ready"}}, "scopes": scopes,
			"entries": []any{
				map[string]any{"projectId": "p1", "key": "117", "displayKey": "#117", "title": "Window opens off-screen on second monitor", "author": map[string]any{"name": "Budi"}},
				map[string]any{"projectId": "p1", "key": "114", "displayKey": "#114", "title": "Diff view loses scroll position", "author": map[string]any{"name": "Ana"}},
			}}, nil
	}
	h.showPanel(panelIssues)
	if b, ok := h.widget("New issue"); !ok || !b.Disabled {
		t.Fatalf("with nowhere to file it: %v %v", ok, b.Disabled)
	}
	scopes = []any{map[string]any{"tracker": "github", "scope": "acme/app", "label": "acme/app"}}
	h.click("Refresh")
	if b, _ := h.widget("New issue"); b.Disabled {
		t.Fatal("still off with a place to file it")
	}
	h.resize(1250, 700)
	h.look("panel-issues")
}
