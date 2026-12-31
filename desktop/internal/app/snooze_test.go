package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

func snoozedUntil(t *testing.T, h *harness) time.Time {
	t.Helper()
	cmd := h.b.lastOfType("thread.snooze")
	if cmd == nil {
		t.Fatal("not snoozed")
	}
	at, err := time.Parse(time.RFC3339, cmd["snoozedUntil"].(string))
	if err != nil {
		t.Fatal(err)
	}
	return at
}

func TestSnoozeUntilAPickedTime(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Later"}}, 1)
	h.stale = true // a new view does not have the Undo toast
	h.menu("Later", "Snooze", "Pick a Time…")
	h.snapshot("snooze")

	now := time.Now()
	h.a.snoozing.date.Set(now.AddDate(0, 0, -1))
	h.click("Snooze")
	if h.b.lastOfType("thread.snooze") != nil || !h.tt.HasText("Choose a time in the future.") {
		t.Fatalf("a passed time was taken; texts %q", h.tt.Texts())
	}

	want := time.Date(now.Year(), now.Month(), now.Day()+3, 7, 45, 0, 0, time.Local)
	h.a.snoozing.date.Set(want)
	h.a.snoozing.clock.Set(want)
	h.click("Snooze")
	if got := snoozedUntil(t, h); !got.Equal(want) {
		t.Fatalf("until %v, want %v", got.Local(), want)
	}
	if h.a.snoozing.open.Peek() {
		t.Fatal("the dialog is still open")
	}
}

// A palette left open for a while still snoozes for the whole hour.
func TestPaletteSnoozesFromTheMomentItIsChosen(t *testing.T) {
	h := paletteHarness(t)
	h.stale = true
	shown, _ := state.SnoozePreset{Kind: "after", Minutes: 60}.At(time.Now().Add(-2 * time.Hour))
	h.a.snoozeAs(h.a.envs[0], "t1", shown)
	h.settle()
	if left := time.Until(snoozedUntil(t, h)); left < 59*time.Minute {
		t.Fatalf("snoozed for %v", left)
	}
}

func TestPaletteSnoozes(t *testing.T) {
	h := paletteHarness(t)
	h.stale = true
	h.search("snooze tomorrow")
	if got := snoozedUntil(t, h).Local(); got.Hour() != 9 || got.YearDay() == time.Now().YearDay() {
		t.Fatalf("until %v", got)
	}
	h.tt.Key(ui.Cmd, ui.KeyK)
	h.settle()
	h.tt.Type("snooze pick")
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if !h.a.snoozing.open.Peek() {
		t.Fatal("no dialog")
	}
}

// snoozeHour is the menu's first choice, which has the time in its label.
func snoozeHour() string {
	c, _ := state.SnoozePreset{Kind: "after", Minutes: 60}.At(time.Now())
	return c.Label + ", " + c.When
}
