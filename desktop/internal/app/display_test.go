package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// size is the room the views are laid out in.
func (h *harness) size() ui.Size { return h.a.refs.window.Size().Peek() }

func (h *harness) wantZoom(percent int) {
	h.t.Helper()
	if got := h.a.refs.window.Zoom(); got != float32(percent)/100 {
		h.t.Errorf("zoom %v, want %d%%", got, percent)
	}
}

func (h *harness) keys(mods ui.Modifiers, key ui.Key) {
	h.tt.Key(mods, key)
	h.settle()
}

func TestZoomKeysWorkWhileWritingAndAreKept(t *testing.T) {
	h := openThread(t, threadSnap{items: []any{reply("m1", 1, "Hello there", false)}})
	h.tt.Type("draft")
	h.keys(ui.Cmd, ui.KeyEqual)
	h.wantZoom(110)
	h.keys(ui.Cmd|ui.Shift, ui.KeyEqual)
	h.wantZoom(125)
	h.keys(ui.Cmd, ui.KeyMinus)
	h.wantZoom(110)
	if got := h.a.draftText(envID + "/t1"); got != "draft" {
		t.Errorf("the keys changed the draft to %q", got)
	}
	if w := h.size().Width; w != 1100/float32(1.1) {
		t.Errorf("laid out %v wide: not the whole view is scaled", w)
	}
	h.start(nil)
	h.settle()
	h.wantZoom(110)
	h.keys(ui.Cmd, ui.Key0)
	h.wantZoom(100)
}

func TestZoomWorksBeforePairing(t *testing.T) {
	h := newHarness(t, false, nil)
	h.keys(ui.Cmd, ui.KeyEqual)
	h.wantZoom(110)
}

// At 200% a small window has too little room for anything, so the zoom gives
// way, says so, and comes back with the room.
func TestZoomLeavesASmallWindowUsable(t *testing.T) {
	h := openThread(t, threadSnap{items: []any{reply("m1", 1, "Hello there", false)}})
	h.stale = true // the toast
	h.a.setZoom(200)
	h.settle()
	h.wantZoom(200)
	h.snapshot("zoom-200")
	h.withinWindow(1100)
	for _, w := range []float32{959.5, 901, 733.3, 600} {
		h.resize(w, 760)
		if got := h.size(); got.Width < minLayoutW-1 || got.Height < minLayoutH-1 {
			t.Errorf("%v wide leaves %v", w, got)
		}
	}
	h.wantZoom(125)
	h.openSettings()
	if !h.tt.HasText("Shown at 125%, as this window is too small for more.") {
		t.Errorf("settings do not say why: %q", h.tt.Texts())
	}
	h.keys(ui.Cmd, ui.KeyEqual)
	if !h.tt.HasText("Make the window larger to zoom in further.") {
		t.Errorf("zooming in did nothing and said nothing: %q", h.tt.Texts())
	}
	h.resize(480, 360)
	h.wantZoom(100)
	h.resize(1100, 760)
	h.wantZoom(200)
	h.resize(600, 760)
	h.keys(ui.Cmd, ui.KeyMinus) // from what is shown, or it would seem dead
	h.wantZoom(110)
}

func TestZoomFromPaletteAndSettingsAgree(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.click("Search")
	h.tt.Type("zoom in")
	h.keys(0, ui.KeyEnter)
	h.wantZoom(110)
	h.openSettings()
	h.resize(1100, 1000) // for the setting to be in view
	h.stale = true       // an open menu
	h.click("Zoom")
	h.click("150%")
	h.stale = false
	h.wantZoom(150)
	h.keys(ui.Cmd, ui.Key0)
	h.wantZoom(100)
	h.keys(ui.Cmd, ui.KeyMinus)
	h.wantZoom(90)
	if !h.tt.HasText("90%") {
		t.Errorf("settings do not follow the keys: %q", h.tt.Texts())
	}
	h.snapshot("settings-display")
	h.keys(ui.Cmd, ui.Key0)
	h.resize(480, 360)
	h.withinWindow(480)
	h.snapshot("settings-display-narrow")
}

func TestTimesFollowTheSystemUntilChosen(t *testing.T) {
	t.Cleanup(func() { state.TwelveHour = false })
	at := time.Date(2026, 12, 1, 15, 4, 0, 0, time.Local)
	task := state.ScheduledTask{Enabled: true, NextRunAt: at.UTC().Format(time.RFC3339)}
	fail := json.RawMessage(fmt.Sprintf(`{"failure":{"message":"Limit","resetAt":%q}}`, task.NextRunAt))
	preset := state.SnoozePreset{Kind: "at", Day: "monday", Time: "15:04"}
	daily := state.TaskSchedule{Type: "fixed_time", TimeOfDay: "15:04"}
	want := func(clock string) {
		t.Helper()
		for _, got := range []string{taskRuns(task), failureText(fail), preset.Name(), daily.Label("", at)} {
			if !strings.Contains(got, " "+clock) {
				t.Errorf("%q has no %s", got, clock)
			}
		}
	}
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, nil, 1)
	want("15:04")
	h.stale = true // a new view starts without the system's region
	h.tt.SetRegion(i18n.Region{Locale: "en-US", HourCycle: 12})
	h.settle()
	want("3:04 PM")
	h.openSettings()
	h.resize(1100, 1000) // for the setting to be in view
	h.click("24-hour")
	want("15:04")
	h.tt.SetRegion(i18n.Region{Locale: "en-GB", HourCycle: 24})
	h.settle()
	h.click("12-hour")
	want("3:04 PM")
	h.start(nil)
	h.settle()
	want("3:04 PM")
}

const longLine = "result := settle(ctx, ledger, customer, amount, currency, rate, note, reference, approvedBy, approvedAt, retries, deadline, theVeryLastArgument)"

func TestWordWrapCoversCodeAndDiffs(t *testing.T) {
	h := repoThread(t)
	h.thread("t1", threadSnap{items: []any{reply("m1", 1, "```go\n"+longLine+"\n```", false)}})
	code := func() float32 {
		t.Helper()
		box, ok := h.tt.Find(longLine)
		if !ok {
			t.Fatalf("no code: %q", h.tt.Texts())
		}
		return box.H
	}
	wrapped := code()
	fd := &parsedFileDiff{}
	gp := h.a.getGitPanel(h.a.env(envID))
	if h.a.diffViewerState(gp, fd); !gp.diffViewer.Wrap || !h.a.fileEditorState(gp).SoftWrap {
		t.Error("diffs or files do not wrap by default")
	}
	h.openSettings()
	h.resize(1100, 1200) // for the setting to be in view
	h.click("Word wrap")
	h.click("Back")
	h.thread("t1", threadSnap{items: []any{reply("m1", 1, "```go\n"+longLine+"\n```", false)}})
	if one := code(); one >= wrapped {
		t.Errorf("the line is %v high unwrapped and %v wrapped", one, wrapped)
	}
	if h.a.diffViewerState(gp, fd); gp.diffViewer.Wrap || h.a.fileEditorState(gp).SoftWrap {
		t.Error("diffs or files still wrap")
	}
}
