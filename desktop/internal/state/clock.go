package state

import "time"

// TwelveHour writes times of day as 3:04 PM instead of 15:04. Like time.Local
// it holds for the whole client. Main thread only, where texts are made.
var TwelveHour bool

// Clock is t's time of day, as the user reads times.
func Clock(t time.Time) string {
	if TwelveHour {
		return t.Format("3:04 PM")
	}
	return t.Format("15:04")
}

// DateClock is t's day and time.
func DateClock(t time.Time) string { return t.Format("Jan 2, ") + Clock(t) }

// Hour is t's hour, for where minutes are always zero and room is short.
func Hour(t time.Time) string {
	if TwelveHour {
		return t.Format("3 PM")
	}
	return t.Format("15:00")
}

// timeOfDay is a time the server keeps as "15:04".
func timeOfDay(at string) string {
	t, err := time.Parse("15:04", at)
	if err != nil {
		return at
	}
	return Clock(t)
}
