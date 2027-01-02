package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

func unreadFailed(th state.ThreadSummary) state.ThreadSummary {
	th.Status = "failed"
	th.LatestRunCompletedAt, th.LastVisitedAt = ptr("2026-12-02T09:00:00Z"), ptr("2026-12-01T09:00:00Z")
	return th
}

func TestArchivedThreadSaysArchivedWhateverItsLastRun(t *testing.T) {
	gone := ptr("2026-12-03T09:00:00Z")
	for _, status := range []string{"idle", "completed", "failed", "interrupted", "cancelled", "stopped", "rolled_back"} {
		for _, unread := range []bool{false, true} {
			th := state.ThreadSummary{Status: status, ArchivedAt: gone}
			if got := statusOf(th, unread, time.Now()).word; got != wordArchived {
				t.Errorf("%s unread=%v: %q", status, unread, got)
			}
		}
	}
	// A run and a question still come first.
	running := state.ThreadSummary{Status: "running", ArchivedAt: gone}
	if got := statusOf(running, false, time.Now()).word; got != wordRunning {
		t.Errorf("running: %q", got)
	}
	running.ChildNeedsUser = true
	if got := statusOf(running, false, time.Now()).word; got != wordNeedsYou {
		t.Errorf("asking: %q", got)
	}
}

// A collapsed heading tells a hidden failure apart from a reply to read.
func TestCollapsedHeadingsSayFailed(t *testing.T) {
	check := func(t *testing.T, h *harness) {
		t.Helper()
		if !h.tt.HasText(wordFailed) || h.tt.HasText(wordDone) {
			t.Fatalf("texts %q", h.tt.Texts())
		}
	}
	t.Run("project", func(t *testing.T) {
		h := newHarness(t, true, nil)
		projects, threads := manyProjects(h)
		threads[0].ActiveRunID = nil
		threads[3] = unreadFailed(threads[3])
		h.shell(projects, threads, 2)
		h.click("App")
		check(t, h)
	})
	t.Run("thread group", func(t *testing.T) {
		h := newHarness(t, true, nil)
		h.shell([]state.Project{project}, []state.ThreadSummary{
			unreadFailed(state.ThreadSummary{ID: "t1", ProjectID: "p1", Title: "Invoices", Group: billing}),
		}, 1)
		h.config(json.RawMessage(groupsConfig))
		h.click("Group Billing")
		h.hides("Invoices")
		check(t, h)
	})
	t.Run("settled", func(t *testing.T) {
		h := newHarness(t, true, nil)
		h.shell([]state.Project{project}, []state.ThreadSummary{
			unreadFailed(state.ThreadSummary{ID: "t1", ProjectID: "p1", Title: "Old task", SettledAt: ptr("2026-12-02T10:00:00Z")}),
		}, 1)
		h.hides("Old task")
		check(t, h)
	})
}

// A run that the server reports by status alone is shown as running everywhere.
func TestRunningByStatusAloneIsShownAsRunning(t *testing.T) {
	queued := state.ThreadSummary{ID: "t1", ProjectID: "p1", Title: "Queued work", Status: "queued", ProviderInstanceID: "claude", Group: billing}
	t.Run("filter", func(t *testing.T) {
		h := newHarness(t, true, nil)
		h.shell([]state.Project{project}, []state.ThreadSummary{queued}, 1)
		chooseFilter(h, "Running")
		h.wantOrder("thread|env-1|t1")
		if got := h.a.env(envID).workingWith("claude"); got != 1 {
			t.Fatalf("working with it: %d", got)
		}
	})
	t.Run("project", func(t *testing.T) {
		h := newHarness(t, true, nil)
		h.shell([]state.Project{project}, []state.ThreadSummary{queued}, 1)
		h.click("App")
		h.hides("Queued work")
		h.shows(wordRunning)
	})
	t.Run("thread group", func(t *testing.T) {
		h := newHarness(t, true, nil)
		h.shell([]state.Project{project}, []state.ThreadSummary{queued}, 1)
		h.config(json.RawMessage(groupsConfig))
		h.click("Group Billing")
		h.hides("Queued work")
		h.shows(wordRunning)
	})
}

func TestRolledBackChildSaysSo(t *testing.T) {
	st := stateOfChild(childOf("t1", "c1", "Helper", "rolled_back", nil), "")
	if got := childStates[st].word; got != wordRolledBack {
		t.Fatalf("word %q", got)
	}
	rows := []childRow{{state: st}, {state: stateOfChild(childOf("t1", "c2", "Other", "interrupted", nil), "")}}
	if got := childSummary(rows); got != "2 child threads · 1 stopped, 1 rolled back" {
		t.Fatalf("summary %q", got)
	}
}

func TestWorkStatusWords(t *testing.T) {
	for status, want := range map[string]string{
		"interrupted": wordStopped, "cancelled": wordStopped, "stopped": wordStopped,
		"failed": wordFailed, "running": wordRunning,
	} {
		if got := workStatusWord(status); got != want {
			t.Errorf("%s: %q, want %q", status, got, want)
		}
	}
}

// Tooltips and toasts look like the other popups.
func TestTooltipsUseThePopupColors(t *testing.T) {
	for _, p := range colorPalettes {
		for _, mode := range []struct {
			base   *ui.Theme
			scheme colorScheme
		}{{ui.LightTheme(), p.light}, {ui.DarkTheme(), p.dark}} {
			theme := lokalTheme(mode.base, p)
			if theme.Inverse != mode.scheme.popup || theme.InverseText != mode.scheme.text {
				t.Errorf("%s dark=%v: %v on %v", p.id, mode.base.Dark, theme.InverseText, theme.Inverse)
			}
		}
	}
}

// A thread row's status follows the thread size, as the text beside it does.
func TestRowStatusFollowsTheThreadSize(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "Sleeper", PinnedAt: ptr("2026-12-01T10:00:00Z"), Branch: ptr("main"), Status: "failed"},
	}, 1)
	height := func(text string) float32 {
		t.Helper()
		r, ok := h.tt.Find(text)
		if !ok {
			t.Fatalf("no %q in %q", text, h.tt.Texts())
		}
		return r.H
	}
	t.Cleanup(func() { h.a.setThreadSize(defaultSizeStep) })
	var word, branch []float32
	for _, step := range []int{defaultSizeStep, len(threadSizes) - 1} {
		h.a.setThreadSize(step)
		h.settle()
		word, branch = append(word, height(wordFailed)), append(branch, height("main"))
	}
	if word[1] <= word[0] || word[1] != branch[1] {
		t.Fatalf("status word %v high, the branch beside it %v", word, branch)
	}
}

func TestRunningScriptsAreNamedInTheSharedWord(t *testing.T) {
	h := scriptsHarness(t, nil)
	h.terminal("script-test", true)
	h.terminal("script-dev", false)
	h.press("Run a script (one is running)")
	h.settle()
	h.click("Show output")
	if !h.tt.HasText("Test") || !h.tt.HasText(wordRunning) {
		t.Fatalf("texts %q", h.tt.Texts())
	}
}
