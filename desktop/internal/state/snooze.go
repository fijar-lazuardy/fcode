package state

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// SnoozePreset is a choice of the snooze menu, set on the server for every
// client: some minutes from now, or a time of a day.
type SnoozePreset struct {
	Kind    string `json:"kind"` // "after" or "at"
	Minutes int    `json:"minutes"`
	Day     string `json:"day"`  // "today", "tomorrow" or a weekday
	Time    string `json:"time"` // 15:04
}

// defaultSnoozePresets is DEFAULT_SNOOZE_PRESETS in packages/contracts, for a
// server that does not send its own.
var defaultSnoozePresets = []SnoozePreset{
	{Kind: "after", Minutes: 60},
	{Kind: "after", Minutes: 180},
	{Kind: "at", Day: "today", Time: "18:00"},
	{Kind: "at", Day: "tomorrow", Time: "09:00"},
	{Kind: "at", Day: "monday", Time: "09:00"},
}

// SnoozeChoice is a preset as it is at some moment.
type SnoozeChoice struct {
	Preset SnoozePreset
	Label  string // "In 1 hour", "Tomorrow"
	When   string // "15:04", with the day if the label does not say it
	Until  time.Time
}

// SnoozeChoices resolves the presets at now, soonest first and one per minute,
// as resolveSnoozePresets in packages/client-runtime/src/state/threadSettled.ts
// does. A time that has passed today is left out.
func (c *Config) SnoozeChoices(now time.Time) []SnoozeChoice {
	presets := defaultSnoozePresets
	if c.snoozePresets != nil {
		presets = *c.snoozePresets
	}
	var out []SnoozeChoice
	for _, p := range presets {
		if choice, ok := p.At(now); ok {
			out = append(out, choice)
		}
	}
	minute := func(s SnoozeChoice) time.Time { return s.Until.Truncate(time.Minute) }
	slices.SortStableFunc(out, func(x, y SnoozeChoice) int { return minute(x).Compare(minute(y)) })
	return slices.CompactFunc(out, func(x, y SnoozeChoice) bool { return minute(x).Equal(minute(y)) })
}

// At resolves a preset at now. ok is false when its time has passed.
func (p SnoozePreset) At(now time.Time) (choice SnoozeChoice, ok bool) {
	choice.Preset = p
	namesDay := true
	if p.Kind == "after" {
		choice.Until = now.Add(time.Duration(p.Minutes) * time.Minute)
		choice.Label = durationLabel(p.Minutes)
		namesDay = false
	} else {
		at, err := time.Parse("15:04", p.Time)
		days, known := p.daysAhead(now)
		if err != nil || !known {
			return choice, false
		}
		y, m, d := now.Date()
		choice.Until = time.Date(y, m, d+days, at.Hour(), at.Minute(), 0, 0, now.Location())
		weekday := choice.Until.Weekday().String()
		switch {
		case days == 0 && at.Hour() < 12:
			choice.Label = "This morning"
		case days == 0 && at.Hour() < 17:
			choice.Label = "This afternoon"
		case days == 0:
			choice.Label = "This evening"
		case days == 1:
			choice.Label = "Tomorrow"
		case p.Day == "monday":
			choice.Label, namesDay = "Next week", false
		case days == 7:
			choice.Label = "Next " + weekday
		default:
			choice.Label = weekday
		}
	}
	choice.When = choice.Until.Format("15:04")
	if !namesDay && choice.Until.YearDay() != now.YearDay() {
		choice.When = choice.Until.Format("Mon 15:04")
	}
	return choice, choice.Until.After(now)
}

func (p SnoozePreset) daysAhead(now time.Time) (days int, known bool) {
	switch p.Day {
	case "today":
		return 0, true
	case "tomorrow":
		return 1, true
	}
	for days := 1; days <= 7; days++ {
		if strings.EqualFold(p.Day, ((now.Weekday() + time.Weekday(days)) % 7).String()) {
			return days, true
		}
	}
	return 0, false
}

// durationLabel uses the largest unit that divides minutes evenly.
func durationLabel(minutes int) string {
	n, unit := minutes, "minute"
	switch {
	case minutes%(24*60) == 0:
		n, unit = minutes/(24*60), "day"
	case minutes%60 == 0:
		n, unit = minutes/60, "hour"
	}
	if n != 1 {
		unit += "s"
	}
	return fmt.Sprintf("In %d %s", n, unit)
}
