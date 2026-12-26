package state

import (
	"testing"
	"time"
)

func TestScheduleLabel(t *testing.T) {
	jakarta := time.FixedZone("WIB", 7*3600)
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, jakarta)
	for want, s := range map[string]TaskSchedule{
		"Every minute":        {Type: "interval", EveryMs: 60_000},
		"Every 90 minutes":    {Type: "interval", EveryMs: 5_400_000},
		"Every 2 days":        {Type: "interval", EveryMs: 172_800_000},
		"Every 30 seconds":    {Type: "interval", EveryMs: 30_000},
		"Daily at 09:00":      {Type: "fixed_time", TimeOfDay: "09:00"},
		"Weekdays at 09:00":   {Type: "fixed_time", TimeOfDay: "09:00", Weekdays: []int{5, 4, 3, 2, 1}},
		"Sun, Wed at 09:00":   {Type: "fixed_time", TimeOfDay: "09:00", Weekdays: []int{3, 0}},
		"Once, Dec 25, 07:30": {Type: "once", RunAt: "2026-12-25T00:30:00Z"},
		"On webhook":          {Type: "webhook"},
		"On a schedule this version does not know": {Type: "lunar"},
	} {
		if got := s.Label("Asia/Jakarta", now); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	daily := TaskSchedule{Type: "fixed_time", TimeOfDay: "09:00"}
	if got := daily.Label("Europe/Berlin", now); got != "Daily at 09:00 (Europe/Berlin)" {
		t.Errorf("another zone: %q", got)
	}
}
