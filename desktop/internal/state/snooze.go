package state

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

// SnoozePreset is a choice of the snooze menu, set on the server for every
// client: some minutes from now, or a time of a day.
type SnoozePreset struct {
	Kind    string `json:"kind"` // "after" or "at"
	Minutes int    `json:"minutes,omitempty"`
	Day     string `json:"day,omitempty"`  // one of SnoozeDays
	Time    string `json:"time,omitempty"` // 15:04
}

// Limits of the server's list (packages/contracts/src/settings.ts).
const (
	MaxSnoozePresets = 8
	MaxSnoozeMinutes = 30 * 24 * 60
)

var SnoozeDays = []string{"today", "tomorrow", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"}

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
	When   string // as Clock has it, with the day if the label does not say it
	Until  time.Time
}

// SnoozeChoices resolves the presets at now, soonest first and one per minute,
// as resolveSnoozePresets in packages/client-runtime/src/state/threadSettled.ts
// does. A time that has passed today is left out.
func (c *Config) SnoozeChoices(now time.Time) []SnoozeChoice {
	var out []SnoozeChoice
	for _, p := range c.SnoozePresets() {
		if choice, ok := p.At(now); ok {
			out = append(out, choice)
		}
	}
	minute := func(s SnoozeChoice) time.Time { return s.Until.Truncate(time.Minute) }
	slices.SortStableFunc(out, func(x, y SnoozeChoice) int { return minute(x).Compare(minute(y)) })
	return slices.CompactFunc(out, func(x, y SnoozeChoice) bool { return minute(x).Equal(minute(y)) })
}

// SnoozePresets are the server's presets this client knows, durations first,
// each once.
func (c *Config) SnoozePresets() []SnoozePreset {
	var out []SnoozePreset
	if c.snoozePresets == nil {
		out = slices.Clone(defaultSnoozePresets)
	} else {
		for _, raw := range *c.snoozePresets {
			if p, ok := parseSnoozePreset(raw); ok {
				out = append(out, p)
			}
		}
	}
	slices.SortFunc(out, func(x, y SnoozePreset) int {
		return cmp.Or(cmp.Compare(x.Kind, y.Kind), cmp.Compare(x.Minutes, y.Minutes),
			cmp.Compare(slices.Index(SnoozeDays, x.Day), slices.Index(SnoozeDays, y.Day)), cmp.Compare(x.Time, y.Time))
	})
	return slices.Compact(out)
}

func parseSnoozePreset(raw json.RawMessage) (p SnoozePreset, ok bool) {
	if json.Unmarshal(raw, &p) != nil {
		return p, false
	}
	switch p.Kind {
	case "after":
		return SnoozePreset{Kind: p.Kind, Minutes: p.Minutes}, p.Minutes > 0
	case "at":
		_, err := time.Parse("15:04", p.Time)
		return SnoozePreset{Kind: p.Kind, Day: p.Day, Time: p.Time}, err == nil && slices.Contains(SnoozeDays, p.Day)
	}
	return p, false
}

// DefaultSnoozePresets reports the presets every server starts with, in any order.
func (c *Config) DefaultSnoozePresets() bool {
	return c.snoozePresets == nil || slices.Equal(c.SnoozePresets(), (&Config{}).SnoozePresets()) && len(*c.snoozePresets) == len(defaultSnoozePresets)
}

// SnoozePresetsFull reports that the server takes no more presets.
func (c *Config) SnoozePresetsFull() bool {
	return c.snoozePresets != nil && len(*c.snoozePresets) >= MaxSnoozePresets
}

// SnoozePatch is the change of the server's settings that puts next in the
// place of old: nil adds it, or removes old. Presets this client does not know
// stay as they are.
func (c *Config) SnoozePatch(old, next *SnoozePreset) map[string]any {
	list := []any{}
	placed := next == nil
	keep := func(p SnoozePreset, known bool, value any) {
		switch {
		case old == nil || !known || p != *old:
			list = append(list, value)
		case !placed:
			list, placed = append(list, *next), true
		}
	}
	if c.snoozePresets == nil {
		for _, p := range defaultSnoozePresets {
			keep(p, true, p)
		}
	} else {
		for _, raw := range *c.snoozePresets {
			p, known := parseSnoozePreset(raw)
			keep(p, known, raw)
		}
	}
	if !placed {
		list = append(list, *next)
	}
	return map[string]any{"snoozePresets": list}
}

// ResetSnoozePatch brings the default presets back.
func ResetSnoozePatch() map[string]any {
	return map[string]any{"snoozePresets": defaultSnoozePresets}
}

// Name says what a preset means whatever the time is now, as "In 1 hour" or
// "Monday at 09:00".
func (p SnoozePreset) Name() string {
	if p.Kind == "after" {
		return durationLabel(p.Minutes)
	}
	return SnoozeDayName(p.Day) + " at " + timeOfDay(p.Time)
}

func SnoozeDayName(day string) string { return strings.ToUpper(day[:1]) + day[1:] }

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
	choice.When = Clock(choice.Until)
	if !namesDay && choice.Until.YearDay() != now.YearDay() {
		choice.When = choice.Until.Format("Mon ") + Clock(choice.Until)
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
