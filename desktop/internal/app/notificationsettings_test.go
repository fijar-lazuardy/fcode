package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

const (
	finishedNote = "Finishes: Waiting for your next message."
	failedNote   = "Fails: Turn failed."
	approvalNote = "Approves: Needs your approval."
	questionNote = "Asks: Waiting for your answer."
)

var eventBatch int

// allEvents runs four threads and then has one of each event happen at once.
// It returns the notifications shown and the badge count set.
func (h *harness) allEvents() (notes []string, badge int) {
	eventBatch++
	run := fmt.Sprintf("r-%d", eventBatch)
	qApprove := fmt.Sprintf("qa-%d", eventBatch)
	qAsk := fmt.Sprintf("qq-%d", eventBatch)
	thread := func(id, title, status string, runID *string, req *state.PendingRequest) state.ThreadSummary {
		return state.ThreadSummary{ID: id, ProjectID: "p1", Title: title, Status: status, ActiveRunID: runID, PendingRuntimeRequest: req}
	}
	h.shell([]state.Project{project}, []state.ThreadSummary{
		thread("t1", "Finishes", "running", &run, nil), thread("t2", "Fails", "running", &run, nil),
		thread("t3", "Approves", "running", &run, nil), thread("t4", "Asks", "running", &run, nil),
	}, 1)
	h.notifications = nil
	h.notes = nil
	h.shell([]state.Project{project}, []state.ThreadSummary{
		thread("t1", "Finishes", "completed", nil, nil), thread("t2", "Fails", "failed", nil, nil),
		thread("t3", "Approves", "running", &run, &state.PendingRequest{ID: qApprove, Kind: "approval"}),
		thread("t4", "Asks", "running", &run, &state.PendingRequest{ID: qAsk, Kind: "user_input"}),
	}, 2)
	return h.notes, h.badges[len(h.badges)-1]
}

// restart is a relaunch on a backend of its own, as the last app still listens
// on the old one.
func (h *harness) restart() {
	h.b, h.w = &fakeBackend{reply: h.b.reply}, &fakeWin{}
	h.start(nil)
}

func TestEachSwitchSilencesOnlyItsEvent(t *testing.T) {
	all := []string{finishedNote, failedNote, approvalNote, questionNote}
	for label, silenced := range map[string]string{
		"Turn finished": finishedNote, "Turn failed": failedNote, "Approval needed": approvalNote, "Question asked": questionNote,
	} {
		t.Run(label, func(t *testing.T) {
			h := newHarness(t, true, nil)
			h.openSettingsPage("Notifications")
			h.click("Notify: " + label)
			want := without(all, []string{silenced})
			if notes, badge := h.allEvents(); !slices.Equal(notes, want) || badge != 2 {
				t.Fatalf("off: notes %q badge %d", notes, badge)
			}
			h.restart()
			if notes, badge := h.allEvents(); !slices.Equal(notes, want) || badge != 2 {
				t.Fatalf("after a relaunch: notes %q badge %d", notes, badge)
			}
			h.openSettingsPage("Notifications")
			h.click("Notify: " + label)
			if notes, _ := h.allEvents(); !slices.Equal(notes, all) {
				t.Fatalf("on again: notes %q", notes)
			}
		})
	}
}

func TestOlderPrefsKeepTheThemeAndEveryNotification(t *testing.T) {
	h := newHarness(t, true, nil)
	if err := os.WriteFile(h.prefs, []byte(`{"version": 1, "theme": "dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	h.restart()
	if notes, _ := h.allEvents(); len(notes) != 4 {
		t.Fatalf("notes %q", notes)
	}
	h.openSettingsPage("Notifications")
	h.click("Notify: Turn finished")
	h.restart()
	if h.a.prefs.Theme != "dark" {
		t.Fatalf("theme %q after a notification was turned off", h.a.prefs.Theme)
	}
}

// Changes made before background work gets to run must all be saved.
func TestQuickSettingChangesAreAllSaved(t *testing.T) {
	h := newHarness(t, true, nil)
	h.a.opts.spawn = func(func()) {}
	h.openSettings()
	h.click("Dark")
	h.click("Light")
	h.click("Notifications")
	h.click("Notify: Turn finished")
	h.click("Notify: Question asked")
	h.click("Notify: Turn finished")
	h.restart()
	if notes, _ := h.allEvents(); h.a.prefs.Theme != "light" || !slices.Equal(notes, []string{finishedNote, failedNote, approvalNote}) {
		t.Fatalf("theme %q notes %q", h.a.prefs.Theme, notes)
	}
}

func TestUnsavedNotificationChoiceSaysSo(t *testing.T) {
	h := newHarness(t, true, nil)
	blocked := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	good := h.a.opts.PrefsPath
	h.a.opts.PrefsPath = filepath.Join(blocked, "settings.json")
	h.openSettingsPage("Notifications")
	h.click("Notify: Turn finished")
	if h.a.settings.err == "" || !h.tt.HasText(h.a.settings.err) {
		t.Fatalf("texts %q", h.tt.Texts())
	}
	if notes, _ := h.allEvents(); slices.Contains(notes, finishedNote) {
		t.Fatalf("the choice does not apply: %q", notes)
	}
	h.a.opts.PrefsPath = good
	h.click("Notify: Turn failed")
	if h.a.settings.err != "" {
		t.Fatalf("still says %q once saved", h.a.settings.err)
	}
}
