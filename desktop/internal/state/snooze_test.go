package state

import (
	"encoding/json"
	"slices"
	"testing"
	"time"
)

func choices(t *testing.T, c *Config, now string) []string {
	t.Helper()
	at, err := time.Parse("2006-01-02 15:04", now)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, s := range c.SnoozeChoices(at) {
		if !s.Until.After(at) {
			t.Errorf("%s has passed", s.Label)
		}
		out = append(out, s.Label+", "+s.When)
	}
	return out
}

// 2026-12-24 is a Thursday.
func TestDefaultSnoozeChoices(t *testing.T) {
	for now, want := range map[string][]string{
		"2026-12-24 10:00": {"In 1 hour, 11:00", "In 3 hours, 13:00", "This evening, 18:00", "Tomorrow, 09:00", "Next week, Mon 09:00"},
		"2026-12-24 15:00": {"In 1 hour, 16:00", "In 3 hours, 18:00", "Tomorrow, 09:00", "Next week, Mon 09:00"}, // two at 18:00
		"2026-12-24 23:30": {"In 1 hour, Fri 00:30", "In 3 hours, Fri 02:30", "Tomorrow, 09:00", "Next week, Mon 09:00"},
		"2026-12-27 20:00": {"In 1 hour, 21:00", "In 3 hours, 23:00", "Tomorrow, 09:00"}, // Monday is tomorrow
	} {
		if got := choices(t, &Config{}, now); !slices.Equal(got, want) {
			t.Errorf("%s: got %q, want %q", now, got, want)
		}
	}
}

func TestSnoozeChoicesComeFromTheServer(t *testing.T) {
	var c Config
	settings := func(presets string) {
		t.Helper()
		if err := c.Apply(json.RawMessage(`{"type":"settingsUpdated","payload":{"settings":{"snoozePresets":` + presets + `}}}`)); err != nil {
			t.Fatal(err)
		}
	}
	settings(`[{"kind":"at","day":"thursday","time":"08:15"},{"kind":"after","minutes":2880},{"kind":"after","minutes":90},{"kind":"at","day":"sunday","time":"10:00"},{"kind":"at","day":"someday","time":"10:00"}]`)
	want := []string{"In 90 minutes, 11:30", "In 2 days, Sat 10:00", "Sunday, 10:00", "Next Thursday, 08:15"}
	if got := choices(t, &c, "2026-12-24 10:00"); !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	settings(`[]`) // the user removed them all
	if got := choices(t, &c, "2026-12-24 10:00"); len(got) != 0 {
		t.Fatalf("got %q", got)
	}
}
