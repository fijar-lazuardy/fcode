package app

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

const longBranch = "feature/disbursement-for-merchants-with-several-settlement-accounts-and-a-long-tail"

var barControls = []string{"Switch branch", "Pull requests", "Issues", "Context window: not reported yet", "Run a script", "Show changes panel", "Thread actions"}

func headerHarness(t *testing.T, title, branch string, threads ...state.ThreadSummary) *harness {
	h := newHarness(t, true, nil)
	h.b.reply["vcs.refreshStatus"] = func(map[string]any) (any, error) {
		return json.RawMessage(fmt.Sprintf(`{"isRepo":true,"refName":%q,"hasWorkingTreeChanges":true,"hasUpstream":true,"aheadCount":2,"workingTree":{"files":[]}}`, branch)), nil
	}
	if len(threads) == 0 {
		threads = []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Row", Status: "running"}}
	}
	h.shell([]state.Project{project}, threads, 1)
	h.click(threads[0].Title)
	h.thread("t1", threadSnap{extra: map[string]any{"thread": map[string]any{"id": "t1", "title": title}}})
	return h
}

// bounds is where a control of the bar is.
func (h *harness) bounds(label string) ui.Rect {
	h.t.Helper()
	info, ok := h.tt.AccessNamed(label)
	if !ok {
		h.t.Fatalf("no %q in %q", label, h.tt.Texts())
	}
	return info.Bounds
}

// The header is the only way to most of these with the mouse, and the gaps are
// what groups them.
func TestThreadHeaderGroups(t *testing.T) {
	for _, tc := range []struct {
		name          string
		width         float32
		title, branch string
		group         float32
	}{
		{"wide", 1100, "Fix the bug", "main", 16},
		{"wide-long", 1100, "T " + longName, longBranch, 16},
		{"narrow", 600, "T " + longName, longBranch, 12},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := headerHarness(t, tc.title, tc.branch)
			h.resize(tc.width, 760)
			h.inOrder(tc.width, append([]string{tc.title}, barControls...)...)
			gaps := []float32{4, 4, tc.group, tc.group, 4, 4}
			for i, want := range gaps {
				from, to := h.bounds(barControls[i]), h.bounds(barControls[i+1])
				if got := to.X - (from.X + from.W); got < want-0.5 || got > want+0.5 {
					t.Errorf("%q to %q is %v, want %v", barControls[i], barControls[i+1], got, want)
				}
			}
			// The page's panel ends in a border and the window's margin, which a
			// folded window has neither of.
			end := tc.width - panelMargin(tc.width) - 8
			if tc.width >= foldBelow {
				end--
			}
			if more := h.bounds("Thread actions"); more.X+more.W < end-0.5 || more.X+more.W > end+0.5 {
				t.Errorf("the bar ends %v from the window's edge", tc.width-more.X-more.W)
			}
			for _, button := range barControls[1:] {
				if b := h.bounds(button); b.W != 28 || b.H != 28 {
					t.Errorf("%q is %v by %v", button, b.W, b.H)
				}
			}
			if b := h.bounds("Switch branch"); b.W > 200 {
				t.Errorf("the branch takes %v", b.W)
			}
			if h.tt.HasText(shortenPath(project.WorkspaceRoot)) {
				t.Error("the folder path is in the bar")
			}
		})
	}
}

// 368 is about what a bar has beside the widest sidebar, before it folds.
func TestThreadHeaderNarrow(t *testing.T) {
	run := "r1"
	t.Run("thread", func(t *testing.T) {
		h := headerHarness(t, "T "+longName, longBranch)
		h.a.sidebarWidth.Set(sidebarMaxW)
		h.resize(368+sidebarMaxW+8+2, 760)
		h.inOrder(h.width, barControls...)
		h.hides(longBranch)
		if dot := h.bounds("Running"); dot.W != 8 {
			t.Errorf("the status is %v wide, want its dot alone", dot.W)
		}
		h.withinWindow(h.width)
		h.snapshot("topbar-narrow-368")
	})
	t.Run("child", func(t *testing.T) {
		h := headerHarness(t, "T "+longName, longBranch,
			state.ThreadSummary{ID: "t0", ProjectID: "p1", Title: "The parent thread", Status: "idle"},
			state.ThreadSummary{ID: "t1", ProjectID: "p1", Title: "Row", Status: "running", ActiveRunID: &run, ActivityRunStatus: ptr("running"),
				Lineage: state.Lineage{ParentThreadID: "t0", RelationshipToParent: "subagent"}})
		h.a.choose(itemID("thread", envID, "t1"))
		h.settle()
		h.a.sidebarWidth.Set(sidebarMaxW)
		h.resize(368+sidebarMaxW+8+2, 760)
		back := "Back to The parent thread"
		stop := ""
		for _, info := range h.tt.AccessAll() {
			if len(info.Name) > 5 && info.Name[:5] == "Stop " {
				stop = info.Name
			}
		}
		h.inOrder(h.width, back, "Switch branch", "Pull requests", "Issues", "Context window: not reported yet", stop, "Run a script", "Show changes panel", "Thread actions")
		h.withinWindow(h.width)
		if title := h.bounds("Row"); title.W < 23 {
			t.Errorf("the title has %v, too little for more than dots", title.W)
		}
		h.snapshot("topbar-narrow-child")
	})
}

// withUsage is a thread whose context is 42% full.
func withUsage(more map[string]any) map[string]any {
	out := map[string]any{"providerTurns": []any{map[string]any{"id": "pt", "status": "completed", "providerThreadId": "x",
		"tokenUsage": map[string]any{"usedTokens": 84000, "maxTokens": 200000, "updatedAt": "2026-12-24T10:00:00Z"}}}}
	maps.Copy(out, more)
	return out
}

func TestThreadHeaderTooltipNamesTheProject(t *testing.T) {
	h := headerHarness(t, "Fix the bug", "improve/circuit-breaker")
	h.thread("t1", threadSnap{extra: withUsage(map[string]any{"thread": map[string]any{"id": "t1", "title": "Fix the bug"}})})
	h.look("topbar-wide")
	if h.tt.HasText("App / Fix the bug") {
		t.Error("the bar names the project")
	}
	for _, width := range []float32{1100, 600} {
		h.resize(width, 760)
		title := h.bounds("Fix the bug")
		h.tt.MoveTo(ui.Point{X: title.X + 4, Y: title.Y + title.H/2})
		h.tt.Advance(time.Second)
		if !h.tt.HasText("App / Fix the bug") {
			t.Errorf("at %v the title's tooltip does not name the project: %q", width, h.tt.Texts())
		}
		h.tt.MoveTo(ui.Point{X: 1, Y: 700})
		h.tt.Advance(time.Second)
	}
}

func TestThreadHeaderStatusKeepsBesideTheTitle(t *testing.T) {
	h := headerHarness(t, "Fix the bug", "main")
	status, ok := h.topStatus("Running")
	if !ok {
		t.Fatal("no status in the top bar")
	}
	name := h.bounds("Fix the bug")
	if gap := status.X - (name.X + name.W); gap > 30 {
		t.Errorf("the status is %v from the title", gap)
	}
}

func TestStatusOfAThread(t *testing.T) {
	ask := &state.PendingRequest{ID: "q1"}
	now := time.Now()
	for _, tc := range []struct {
		status string
		asks   bool
		unread bool
		word   string
		color  any
		dot    bool
	}{
		{"", false, false, "", nil, false},
		{"idle", false, false, "", nil, false},
		{"preparing", false, false, "Running", "accent", true},
		{"queued", false, false, "Running", "accent", true},
		{"starting", false, false, "Running", "accent", true},
		{"running", false, false, "Running", "accent", true},
		{"waiting", false, false, "Running", "accent", true},
		{"waiting", true, false, "Needs you", "warning", true},
		{"running", true, false, "Needs you", "warning", true},
		{"completed", true, false, "Needs you", "warning", true},
		{"completed", false, false, "", nil, false},
		{"completed", false, true, "Done", "success", true},
		{"failed", false, false, "Failed", "danger", true},
		{"interrupted", false, false, "Stopped", "faint", true},
		{"cancelled", false, false, "Stopped", "faint", true},
		{"stopped", false, false, "Stopped", "faint", true},
		{"rolled_back", false, false, "Rolled back", "faint", false},
	} {
		th := state.ThreadSummary{Status: tc.status}
		if tc.asks {
			th.PendingRuntimeRequest = ask
		}
		got := statusOf(th, tc.unread, now)
		want := map[any]any{"accent": statusColors.accent, "warning": statusColors.warning, "success": statusColors.success, "danger": statusColors.danger, "faint": statusColors.faint}[tc.color]
		if got.word != tc.word || want != nil && got.color != want || got.dot != tc.dot {
			t.Errorf("%q asks=%v unread=%v: %q %v dot=%v", tc.status, tc.asks, tc.unread, got.word, got.color, got.dot)
		}
	}
	// A snoozed thread shows its status and time, and an archived one is plain text.
	snoozed := state.ThreadSummary{Status: "idle", SnoozedUntil: ptr(now.Add(2 * time.Hour).Format(time.RFC3339))}
	if got := statusOf(snoozed, false, now); got.word != "Snoozed until "+state.Clock(snoozedTime(t, snoozed).Local()) || got.color != statusColors.faint || !got.dot {
		t.Errorf("snoozed: %+v", got)
	}
	archived := state.ThreadSummary{Status: "idle", ArchivedAt: ptr(now.Add(-time.Hour).Format(time.RFC3339))}
	if got := statusOf(archived, false, now); got.word != "Archived" || got.color != statusColors.faint || got.dot {
		t.Errorf("archived: %+v", got)
	}
}

func snoozedTime(t *testing.T, th state.ThreadSummary) time.Time {
	t.Helper()
	at, err := time.Parse(time.RFC3339, *th.SnoozedUntil)
	if err != nil {
		t.Fatal(err)
	}
	return at
}

var statusColors = struct{ accent, warning, success, danger, faint any }{
	style.Palette.Accent, style.Palette.Warning, style.Palette.Success, style.Palette.Danger, pal.textFaint(),
}

func TestRingColorsAndDot(t *testing.T) {
	for percent, want := range map[int]any{79: statusColors.accent, 80: statusColors.warning, 94: statusColors.warning, 95: statusColors.danger} {
		if got := any(meterColor(percent)); got != want {
			t.Errorf("%d%% is %v", percent, got)
		}
	}
	for _, used := range []int{89, 90} {
		h := openThread(t, threadSnap{model: onClaude, extra: withUsage(map[string]any{"thread": map[string]any{
			"id": "t1", "title": "Fix the bug", "modelSelection": onClaude, "teamBrief": teamPlan(),
		}})})
		h.b.opts.OnConfig(limitsConfig(used))
		h.settle()
		want := "Context window: 42% used"
		if used >= ringDotAt {
			want += ", a usage limit is nearly reached"
		}
		h.bounds(want)
		if used == 90 {
			h.click(want)
			h.shows("Context window", "This thread", "42% used", "Usage limits", "All usage")
			h.shows("Team plan", "Show all")
			h.look("popup-ring")
		}
	}
}

// popups open from the bar by these buttons, and show this.
var barPopups = []struct{ open, shows string }{
	{"Context window: not reported yet", "No context or limits reported yet."},
	{"Switch branch", "This branch is not pushed yet."},
	{"Thread actions", "Copy folder path"},
}

func TestBarPopupsStayInsideAndClose(t *testing.T) {
	for _, tc := range barPopups {
		h := openThread(t, threadSnap{})
		h.b.reply["vcs.refreshStatus"] = gitStatusOf("main")
		h.b.reply["vcs.listRefs"] = func(map[string]any) (any, error) {
			return json.RawMessage(`{"refs":[{"name":"main","current":true},{"name":"feature/code-colours"}]}`), nil
		}
		h.a.loadGitStatus(h.a.env(envID), project.WorkspaceRoot)
		h.settle()
		for _, size := range [][2]float32{{1100, 760}, {520, 320}} {
			h.resize(size[0], size[1])
			for _, way := range []string{"Escape", "outside"} {
				h.click(tc.open)
				if tc.open != "Thread actions" {
					h.shows(tc.shows)
				} else if h.drawnMenu() == nil {
					t.Fatal("no menu")
				}
				h.withinWindow(size[0])
				for _, info := range h.tt.AccessAll() {
					if info.Role == ui.RoleMenu && (info.Bounds.Y < 0 || info.Bounds.Y+info.Bounds.H > size[1]) {
						t.Errorf("the menu spans %v to %v in a window %v high", info.Bounds.Y, info.Bounds.Y+info.Bounds.H, size[1])
					}
				}
				for _, info := range h.tt.AccessAll() {
					if info.Name == tc.shows && info.Bounds.Y+info.Bounds.H > size[1] && tc.open != "Thread actions" {
						t.Errorf("%q is below the window", tc.shows)
					}
				}
				if way == "Escape" {
					h.keys(0, ui.KeyEscape)
				} else {
					h.tt.ClickAt(ui.Point{X: 5, Y: size[1] - 5})
				}
				h.settle()
				if tc.open != "Thread actions" {
					h.hides(tc.shows)
				} else if h.drawnMenu() != nil {
					t.Fatalf("the menu is open after %s", way)
				}
			}
		}
	}
}

func TestBranchPopupSnapshot(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.b.reply["vcs.refreshStatus"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{"isRepo":true,"refName":"improve/circuit-breaker","hasWorkingTreeChanges":false,"hasUpstream":true,"aheadCount":2,"workingTree":{"files":[]}}`), nil
	}
	h.b.reply["vcs.listRefs"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{"refs":[{"name":"improve/circuit-breaker","current":true},{"name":"main"},{"name":"feature/code-colours"}]}`), nil
	}
	h.a.loadGitStatus(h.a.env(envID), project.WorkspaceRoot)
	h.settle()
	h.click("Switch branch")
	h.shows("2 commits to push, none to pull", "main")
	h.look("popup-branch")
}

func TestSyncText(t *testing.T) {
	for want, got := range map[string]string{
		"This branch is not pushed yet.":  syncText(false, 3, 1),
		"2 commits to push, none to pull": syncText(true, 2, 0),
		"1 commit to push, 3 to pull":     syncText(true, 1, 3),
		"None to push, 1 commit to pull":  syncText(true, 0, 1),
		"Nothing to push or pull":         syncText(true, 0, 0),
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestMoreMenu(t *testing.T) {
	status := `{"isRepo":true,"refName":"fix","hasUpstream":true,"aheadOfDefaultCount":1,"sourceControlProvider":{"kind":"github"},"workingTree":{"files":[]}%s}`
	h := openThread(t, threadSnap{})
	reply := func(extra string) {
		h.b.reply["vcs.refreshStatus"] = func(map[string]any) (any, error) {
			return json.RawMessage(fmt.Sprintf(status, extra)), nil
		}
		h.a.getGitPanel(h.a.env(envID)).loading = false
		h.a.loadGitStatus(h.a.env(envID), project.WorkspaceRoot)
		h.settle()
	}
	items := func() []string {
		h.click("Thread actions")
		out := h.drawnMenu()
		h.keys(0, ui.KeyEscape)
		h.settle()
		return out
	}
	reply("")
	got := items()
	want := []string{"Rename", "Copy thread link", "Pin", "Mark as unread", "Settle", "Snooze", "Regenerate title", "Show changes panel", "Copy folder path", "Thread details", "Create PR", "Archive", "Delete…"}
	got = slices.DeleteFunc(got, func(s string) bool { return s == "Group" })
	if !slices.Equal(got, want) {
		t.Errorf("menu %q", got)
	}
	for _, extra := range []string{`,"aheadCount":1`, `,"hasWorkingTreeChanges":true`, `,"pr":{"number":3,"url":"https://x"}`, `,"hasUpstream":false`, `,"sourceControlProvider":null`} {
		reply(extra)
		if slices.Contains(items(), "Create PR") {
			t.Errorf("Create PR with %s", extra)
		}
	}

	h.click("Thread actions")
	h.look("menu-more")
	h.click("Rename")
	if h.a.rename.id == "" {
		t.Fatal("renaming ended as the menu closed")
	}
	h.tt.Key(ui.Cmd, ui.KeyA)
	h.tt.Type("Renamed")
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if cmd := h.b.lastOfType("thread.metadata.update"); cmd["title"] != "Renamed" {
		t.Fatalf("sent %v", cmd)
	}
}

// The agent may have changed the folder, and nothing else says so.
func TestGitStatusIsReadOnceARunEnds(t *testing.T) {
	h := openThread(t, threadSnap{})
	seq := 1
	push := func(active *string, latest string) {
		seq++
		var done *string
		if active == nil && latest != "" {
			done = ptr(time.Now().Format(time.RFC3339))
		}
		h.shell([]state.Project{project}, []state.ThreadSummary{
			{ID: "t1", ProjectID: "p1", Title: "Fix the bug", ActiveRunID: active, LatestRunID: latest, LatestRunCompletedAt: done},
			{ID: "t2", ProjectID: "p1", Title: "Other", ActiveRunID: active, LatestRunID: latest, LatestRunCompletedAt: done},
		}, seq)
	}
	asked := func() int { return h.calls("vcs.refreshStatus") }
	from := asked()
	want := func(n int, when string) {
		t.Helper()
		if got := asked() - from; got != n {
			t.Errorf("%s: asked %d times, want %d", when, got, n)
		}
	}
	push(ptr("r1"), "r1")
	want(0, "while running")
	push(nil, "r1")
	want(1, "as it ended")
	push(nil, "r1")
	want(1, "at a later change")
	push(nil, "r2")
	want(2, "after a run too short to be seen")

	h.click("Show changes panel")
	from = asked()
	diffs := h.calls("review.getDiffPreview")
	push(ptr("r3"), "r3")
	push(nil, "r3")
	want(1, "with the panel open")
	if got := h.calls("review.getDiffPreview") - diffs; got != 1 {
		t.Errorf("the shown diff was read %d times", got)
	}
}

func limitsConfig(used int) json.RawMessage {
	return claudeIs(limits(fmt.Sprintf(`{"id":"five_hour","kind":"session","label":"Session","usedPercent":%d,"resetsAt":%q}`, used, time.Now().Add(108*time.Minute+30*time.Second).UTC().Format(time.RFC3339))))
}

// What the thread's card said of the context and the limits is the ring's.
func TestRingPopupShowsTheModelsLimits(t *testing.T) {
	h := detailsHarness(t)
	h.keys(0, ui.KeyEscape)
	h.settle()
	h.click("Context window: 23% used")
	h.shows("Context window", "23% used", "Session", "Usage limits")
	h.hides("Weekly · Opus") // Haiku does not spend it
}

// prefix is where the bar names the project, if it does.
func (h *harness) topStatus(label string) (ui.Rect, bool) {
	for _, a := range h.tt.AccessAll() {
		if a.Name == label && a.Bounds.W > 0 && a.Bounds.Y < topBarH {
			return a.Bounds, true
		}
	}
	return ui.Rect{}, false
}
