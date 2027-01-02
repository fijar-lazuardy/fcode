package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// foldHarness has a thread open with a branch, beside a second thread.
func foldHarness(t *testing.T) *harness {
	h := newHarness(t, true, nil)
	h.b.reply["vcs.refreshStatus"] = commitStatus(map[string]any{"refName": "main"})
	h.shell([]state.Project{project}, []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "Fix the bug", UpdatedAt: hoursAgo(1)},
		{ID: "t2", ProjectID: "p1", Title: "Other work", UpdatedAt: hoursAgo(2)},
	}, 1)
	h.click("Fix the bug")
	h.thread("t1", threadSnap{})
	return h
}

// overlay reports whether the folded sidebar shows over the page.
func (h *harness) overlay() bool {
	_, ok := h.tt.AccessByRole(ui.RoleDialog, "Sidebar")
	return ok
}

func TestSidebarFolds(t *testing.T) {
	t.Run("the page is not made anew", func(t *testing.T) {
		h := foldHarness(t)
		h.resize(1100, 760)
		h.click("Message")
		h.tt.Type("helo world")
		for range 7 {
			h.tt.Key(0, ui.KeyLeft)
		}
		list := h.a.refs.timeline
		for i, width := range []float32{foldBelow - 1, foldBelow} {
			h.resize(width, 760)
			if _, shown := h.tt.AccessNamed("Show sidebar"); shown != (width < foldBelow) {
				t.Errorf("at %v the button shows: %v", width, shown)
			}
			if got := h.a.sidebarRoom(); (got == 0) != (width < foldBelow) {
				t.Errorf("at %v the sidebar takes %v", width, got)
			}
			if !h.tt.Focused("Message") {
				t.Fatalf("at %v the message box lost the focus", width)
			}
			h.tt.Type([]string{"l", "!"}[i])
		}
		if got := h.a.draftText(envID + "/t1"); got != "hell!o world" {
			t.Errorf("the draft or its caret changed: %q", got)
		}
		if h.a.refs.timeline != list {
			t.Error("the page was made anew")
		}
	})

	t.Run("opening and closing", func(t *testing.T) {
		h := foldHarness(t)
		h.resize(480, 760)
		if h.overlay() || h.tt.HasText("Other work") {
			t.Fatalf("the sidebar shows: %q", h.tt.Texts())
		}
		h.click("Show sidebar")
		h.look("fold-open-480")
		if !h.overlay() || !h.tt.Focused("Fix the bug") {
			t.Fatalf("open %v, the open thread's row focused %v", h.overlay(), h.tt.Focused("Fix the bug"))
		}
		h.keys(0, ui.KeyEscape)
		if h.overlay() || !h.tt.Focused("Show sidebar") {
			t.Fatalf("Escape: open %v, button focused %v", h.overlay(), h.tt.Focused("Show sidebar"))
		}
		h.click("Show sidebar")
		h.tt.ClickAt(ui.Point{X: 470, Y: 400})
		h.settle()
		if h.overlay() || !h.tt.Focused("Show sidebar") {
			t.Fatalf("a press outside: open %v, button focused %v", h.overlay(), h.tt.Focused("Show sidebar"))
		}
		h.click("Show sidebar")
		clickWith(h, ui.Cmd, "Other work")
		if !h.overlay() {
			t.Fatal("selecting closed the sidebar")
		}
		// Escape ends the selection first.
		h.keys(0, ui.KeyEscape)
		if !h.overlay() || len(h.a.picks.ids) != 0 {
			t.Fatalf("open %v with %q selected", h.overlay(), h.a.picks.ids)
		}
		// A menu closes before the sidebar does.
		h.rightClick("Other work")
		h.keys(0, ui.KeyEscape)
		if !h.overlay() || h.drawnMenu() != nil {
			t.Fatalf("open %v with menu %q", h.overlay(), h.drawnMenu())
		}
		h.click("Other work")
		if h.overlay() || h.a.threadID != "t2" {
			t.Fatalf("choosing a thread: open %v on %q", h.overlay(), h.a.threadID)
		}
		h.click("Show sidebar")
		h.resize(900, 760)
		if h.overlay() || h.a.sidebarOpen.Peek() {
			t.Fatal("the sidebar stays over a wide window")
		}
		h.resize(480, 760)
		if h.overlay() {
			t.Fatal("the sidebar came back by itself")
		}
	})

	t.Run("shortcuts", func(t *testing.T) {
		h := foldHarness(t)
		h.resize(480, 760)
		h.click("Show sidebar")
		h.keys(ui.Cmd, ui.KeyK)
		if !h.a.commands.Open.Peek() {
			t.Fatal("no command box over the sidebar")
		}
		h.keys(0, ui.KeyEscape)
		if !h.overlay() {
			t.Fatal("Escape closed both")
		}
		h.keys(ui.Cmd, ui.KeyN)
		if h.overlay() || h.a.page != pageNewThread || !h.tt.Focused("Message") {
			t.Fatalf("new thread: open %v, page %d, box focused %v", h.overlay(), h.a.page, h.tt.Focused("Message"))
		}
	})

	t.Run("rename", func(t *testing.T) {
		h := foldHarness(t)
		h.resize(480, 760)
		h.openMenu("Thread actions")
		if err := h.chooseItem("Rename"); err != nil {
			t.Fatal(err)
		}
		if !h.overlay() || !h.tt.Focused("Thread title") {
			t.Fatalf("open %v, field focused %v: %q", h.overlay(), h.tt.Focused("Thread title"), h.tt.Texts())
		}
		h.tt.Type("Renamed")
		h.keys(0, ui.KeyEscape)
		if !h.overlay() || h.a.rename.id != "" {
			t.Fatalf("Escape ends the rename first: open %v, renaming %q", h.overlay(), h.a.rename.id)
		}
		h.keys(0, ui.KeyEscape)
		if h.overlay() {
			t.Fatal("open after the second Escape")
		}
	})

	t.Run("what shows only in the sidebar", func(t *testing.T) {
		for name, do := range map[string]func(a *App){
			"select": func(a *App) { a.run(CmdSelectThreads) },
			"filter": func(a *App) { a.setFilter(threadFilters[0]) },
		} {
			h := foldHarness(t)
			h.resize(480, 760)
			h.a.do(func() { do(h.a) })()
			h.settle()
			if !h.overlay() {
				t.Errorf("%s did not open the sidebar", name)
			}
		}
	})

	t.Run("errors", func(t *testing.T) {
		h := foldHarness(t)
		h.stale = true // short messages are the window's own
		h.resize(480, 760)
		h.a.do(func() { h.a.sidebarErr = "Not archived: no." })()
		h.settle()
		h.settle()
		if !h.tt.HasText("Not archived: no.") {
			t.Fatalf("not said: %q", h.tt.Texts())
		}
		h = foldHarness(t)
		h.resize(1100, 760)
		h.a.do(func() { h.a.sidebarErr = "Not archived: no." })()
		h.settle()
		h.settle()
		if n := strings.Count(strings.Join(h.tt.Texts(), "\n"), "Not archived: no."); n != 1 {
			t.Fatalf("said %d times beside the sidebar: %q", n, h.tt.Texts())
		}
	})

	t.Run("every page opens it", func(t *testing.T) {
		h := foldHarness(t)
		h.resize(480, 760)
		for name, open := range map[string]func(){
			"empty":            func() { h.a.leavePage(); h.a.page, h.a.selected = pageNone, "" },
			"add project":      h.a.openAddProject,
			"usage":            h.a.openUsage,
			"settings":         h.a.openSettings,
			"project settings": func() { h.a.openProjectSettings(h.a.env(envID), "p1") },
			"new thread":       func() { h.a.choose(itemID("new", envID, "p1")) },
			"thread":           func() { h.a.choose(itemID("thread", envID, "t1")) },
		} {
			h.a.do(open)()
			h.settle()
			button, ok := h.tt.AccessNamed("Show sidebar")
			if !ok || button.Bounds.W == 0 || button.Bounds.Y > topBarH || button.Bounds.X > 24 {
				t.Errorf("%s: no button at the top left: %+v", name, button.Bounds)
				continue
			}
			h.click("Show sidebar")
			if !h.overlay() {
				t.Errorf("%s: it does not open", name)
			}
			h.keys(0, ui.KeyEscape)
		}
	})
}

func TestThreadRows(t *testing.T) {
	defer threadSize.Set(defaultSizeStep)
	defer textScale.Set(1)
	const long = "Revive the disbursement flow for merchants with several settlement accounts"
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: long, UpdatedAt: time.Now().Add(-49 * time.Hour).UTC().Format(time.RFC3339)},
		{ID: "t2", ProjectID: "p1", Title: "B " + long, Branch: ptr("feature/a-long-branch-name"), UpdatedAt: hoursAgo(3)},
	}, 1)
	for step, heights := range [][2]float32{{28, 40}, {32, 48}, {35.2, 52.8}, {39.04, 58.56}} {
		for _, text := range []int{0, defaultSizeStep, len(textSizes) - 1} {
			h.a.setThreadSize(step)
			h.a.setTextSize(text)
			h.a.sidebarWidth.Set(sidebarMinW)
			h.settle()
			k := textSizes[text].scale
			name := fmt.Sprintf("%s threads, %s text", threadSizes[step].name, textSizes[text].name)
			for i, id := range []string{"t1", "t2"} {
				row := h.a.refs.threads[itemID("thread", envID, id)].Bounds()
				if want := heights[i] * k; row.H < want-1 || row.H > want+1 {
					t.Errorf("%s: row %d is %v high, want %v", name, i+1, row.H, want)
				}
			}
			row := h.a.refs.threads[itemID("thread", envID, "t1")].Bounds()
			age, ok := h.tt.Find("2d")
			if !ok || age.W == 0 || age.X+age.W > row.X+row.W || age.Y < row.Y || age.Y+age.H > row.Y+row.H {
				t.Errorf("%s: the age at %+v is not inside the row at %+v", name, age, row)
			}
		}
	}
}

func TestThreadGroupsOrderAndFolding(t *testing.T) {
	h := newHarness(t, true, nil)
	run := "r1"
	h.shell([]state.Project{project}, []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "Open one", UpdatedAt: hoursAgo(1)},
		{ID: "t2", ProjectID: "p1", Title: "At work", ActiveRunID: &run, Status: "running", UpdatedAt: hoursAgo(5)},
		{ID: "t3", ProjectID: "p1", Title: "Put away", SettledAt: ptr(hoursAgo(1)), Status: "failed", UpdatedAt: hoursAgo(1), Branch: ptr("old/branch")},
		{ID: "t4", ProjectID: "p1", Title: "Pinned one", PinnedAt: ptr(hoursAgo(1)), UpdatedAt: hoursAgo(9)},
	}, 1)
	// The user's folding is kept while the app runs.
	order := func(want ...string) {
		t.Helper()
		var at []float32
		for _, text := range want {
			r, ok := h.tt.Find(text)
			if !ok {
				t.Fatalf("%q is not shown: %q", text, h.tt.Texts())
			}
			at = append(at, r.Y)
		}
		if !slices.IsSorted(at) {
			t.Fatalf("%q are at %v", want, at)
		}
	}
	order("Pinned", "Pinned one", "App", "Working", "At work", "Open one", "Settled")
	if h.tt.HasText("Put away") {
		t.Fatal("Settled starts open")
	}
	h.click("Settled")
	order("Settled", "Put away")
	// A settled thread says no status, though its run failed.
	if h.tt.HasText("Failed") {
		t.Fatalf("a settled row says its status: %q", h.tt.Texts())
	}
	h.click("Working")
	if h.tt.HasText("At work") {
		t.Fatal("Working did not fold")
	}
	h.snapshot("sidebar-groups")
	h.click("Working")
	h.click("Settled")
	order("Working", "At work", "Open one", "Settled")
	if h.tt.HasText("Put away") {
		t.Fatal("Settled did not fold")
	}

	// No group without a thread.
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Open one"}}, 2)
	for _, heading := range []string{"Working", "Settled", "Pinned"} {
		if h.tt.HasText(heading) {
			t.Errorf("an empty %s shows", heading)
		}
	}
}

// barNames are the buttons of the top bar, by the start of their names.
func (h *harness) barNames() map[string]ui.Rect {
	bar := topBarH * textScale.Peek()
	page := h.a.sidebarRoom()
	out := map[string]ui.Rect{}
	for _, a := range h.tt.AccessAll() {
		b := a.Bounds
		if (a.Role == ui.RoleButton || a.Role == ui.RoleMenuButton) && b.W > 0 && b.X >= page && b.Y >= 0 && b.Y+b.H <= bar+10 {
			out[a.Name] = b
		}
	}
	return out
}

func TestTopBarFitsEveryWidth(t *testing.T) {
	defer textScale.Set(1)
	run := "r1"
	threads := []state.ThreadSummary{
		{ID: "t0", ProjectID: "p1", Title: "The parent thread", Status: "idle"},
		{ID: "t1", ProjectID: "p1", Title: "Row", Status: "running", ActiveRunID: &run, ActivityRunStatus: ptr("running"),
			WorktreePath: ptr("/home/u/worktrees/settlement"), Lineage: state.Lineage{ParentThreadID: "t0", RelationshipToParent: "subagent"}},
		{ID: "t2", ProjectID: "p1", Title: "T " + longName, Status: "running", WorktreePath: ptr("/home/u/worktrees/settlement")},
	}
	buttons := []string{"Minimize", "Maximize", "Close window", "Switch branch", "Context window", "Run a script", "changes panel", "Thread actions"}
	for _, thread := range []struct {
		id    string
		extra []string
	}{{"t1", []string{"Back to ", "Stop "}}, {"t2", nil}} {
		h := headerHarness(t, "T "+longName, longBranch, threads...)
		h.a.do(func() { h.a.choose(itemID("thread", envID, thread.id)) })()
		h.thread(thread.id, threadSnap{extra: map[string]any{"thread": map[string]any{"id": thread.id, "title": "T " + longName}}})
		h.a.loadGitStatus(h.a.env(envID), "/home/u/worktrees/settlement")
		h.settle()
		for _, text := range []int{0, len(textSizes) - 1} {
			h.a.setTextSize(text)
			for _, panel := range []bool{false, true} {
				h.a.do(func() { h.a.rightPanelOpen[h.a.gitPanelKey(h.a.env(envID))] = panel })()
				for _, width := range []float32{480, 520, 559, 560, 600, 719, 720, 800, 900, 925, 1100, 1240} {
					// The widest sidebar leaves the narrowest bar beside it.
					h.a.sidebarWidth.Set(sidebarMaxW)
					h.resize(width, 760)
					name := fmt.Sprintf("%s at %v, %s text, panel %v", thread.id, width, textSizes[text].name, panel)
					got := h.barNames()
					var rects []ui.Rect
					var names []string
					for n, r := range got {
						if r.X+r.W > width || r.X < 0 {
							t.Errorf("%s: %q reaches outside, at %+v", name, n, r)
						}
						rects, names = append(rects, r), append(names, n)
					}
					wanted := append(slices.Clone(buttons), thread.extra...)
					if !h.a.barTight() {
						wanted = append(wanted, "Pull requests", "Issues")
					}
					for _, want := range wanted {
						if !slices.ContainsFunc(names, func(n string) bool { return strings.Contains(n, want) }) {
							t.Errorf("%s: no %q among %q", name, want, names)
						}
					}
					if width < foldBelow && got["Show sidebar"].W == 0 {
						t.Errorf("%s: no way to the sidebar", name)
					}
					for i := range rects {
						for j := i + 1; j < len(rects); j++ {
							x, y := rects[i], rects[j]
							if x.X < y.X+y.W-0.5 && y.X < x.X+x.W-0.5 && x.Y < y.Y+y.H-0.5 && y.Y < x.Y+x.H-0.5 {
								t.Errorf("%s: %q and %q overlap: %+v %+v", name, names[i], names[j], x, y)
							}
						}
					}
					if width == 480 && text != 0 && !panel {
						h.snapshot("topbar-480-largest-" + thread.id)
					}
				}
			}
		}
	}
}

// What wants a look in the bar says so: changes, a limit and another folder.
func TestTopBarAttention(t *testing.T) {
	h := headerHarness(t, "Improve code syntax highlighting", "improve/circuit-breaker-and-timeouts",
		state.ThreadSummary{ID: "t1", ProjectID: "p1", Title: "Row", Status: "running", WorktreePath: ptr("/home/u/worktrees/settlement")})
	h.thread("t1", threadSnap{model: onClaude, extra: withUsage(map[string]any{"thread": map[string]any{"id": "t1", "title": "Improve code syntax highlighting", "modelSelection": onClaude}})})
	h.b.opts.OnConfig(limitsConfig(92))
	h.a.loadGitStatus(h.a.env(envID), "/home/u/worktrees/settlement")
	h.resize(1240, 800)
	h.shows("Working in worktrees/settlement")
	h.bounds("Context window: 42% used, a usage limit is nearly reached")
	h.look("topbar-attention")
	h.resize(480, 760)
	if icon := h.bounds("Working in worktrees/settlement"); icon.W > 22 {
		t.Errorf("narrow, the warning takes %v", icon.W)
	}
	h.look("topbar-attention-narrow")
	// In its project's own folder, or one in it, there is nothing to say.
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Row", WorktreePath: ptr(project.WorkspaceRoot + "/desktop")}}, 2)
	h.resize(1240, 800)
	if _, ok := h.tt.AccessNamed("Working in app/desktop"); ok {
		t.Error("a folder inside the project is warned of")
	}
}
