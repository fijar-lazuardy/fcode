package state

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

// ScheduledTask is a prompt the server runs by itself
// (packages/contracts/src/scheduledTask.ts).
type ScheduledTask struct {
	ID              string       `json:"id"`
	Title           string       `json:"title"`
	Prompt          string       `json:"prompt"`
	Enabled         bool         `json:"enabled"`
	Schedule        TaskSchedule `json:"schedule"`
	ProjectID       string       `json:"projectId"`
	ThreadID        string       `json:"threadId"` // empty while runs start their own
	NextRunAt       string       `json:"nextRunAt"`
	LastRunAt       string       `json:"lastRunAt"`
	LastRunStatus   string       `json:"lastRunStatus"` // never, running, succeeded or failed
	LastRunError    string       `json:"lastRunError"`
	BlockedByPolicy string       `json:"blockedByPolicy"`
}

type TaskSchedule struct {
	Type      string `json:"type"` // interval, fixed_time, once or webhook
	EveryMs   int64  `json:"everyMs"`
	TimeOfDay string `json:"timeOfDay"`
	Weekdays  []int  `json:"weekdays"` // 0 is Sunday; empty is every day
	RunAt     string `json:"runAt"`
}

// ScheduledTasks reads the server's list and its time zone. A task this
// client cannot read is left out rather than losing the rest.
func ScheduledTasks(raw json.RawMessage) (tasks []ScheduledTask, timeZone string, err error) {
	var list struct {
		Tasks    []json.RawMessage `json:"tasks"`
		TimeZone string            `json:"timeZone"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, "", fmt.Errorf("scheduled tasks: %w", err)
	}
	for _, raw := range list.Tasks {
		var t ScheduledTask
		if json.Unmarshal(raw, &t) == nil && t.ID != "" {
			tasks = append(tasks, t)
		}
	}
	return tasks, list.TimeZone, nil
}

// Label says when a task runs. Fixed times are in the server's time zone,
// which is named when its clock differs from the one here.
func (s TaskSchedule) Label(serverZone string, now time.Time) string {
	switch s.Type {
	case "webhook":
		return "On webhook"
	case "once":
		at, err := time.Parse(time.RFC3339, s.RunAt)
		if err != nil {
			return "Once"
		}
		return "Once, " + at.In(now.Location()).Format("Jan 2, 15:04")
	case "interval":
		return "Every " + everyLabel(time.Duration(s.EveryMs)*time.Millisecond)
	case "fixed_time":
		at := " at " + s.TimeOfDay + zoneNote(serverZone, now)
		days := slices.Clone(s.Weekdays)
		slices.Sort(days)
		days = slices.Compact(days)
		switch {
		case len(days) == 0 || len(days) == 7:
			return "Daily" + at
		case slices.Equal(days, []int{1, 2, 3, 4, 5}):
			return "Weekdays" + at
		}
		var names []string
		for _, d := range days {
			if d >= 0 && d <= 6 {
				names = append(names, time.Weekday(d).String()[:3])
			}
		}
		return strings.Join(names, ", ") + at
	}
	return "On a schedule this version does not know"
}

func everyLabel(d time.Duration) string {
	unit := func(n time.Duration, one string) string {
		if n == 1 {
			return one
		}
		return fmt.Sprintf("%d %ss", n, one)
	}
	switch {
	case d >= 24*time.Hour && d%(24*time.Hour) == 0:
		return unit(d/(24*time.Hour), "day")
	case d >= time.Hour && d%time.Hour == 0:
		return unit(d/time.Hour, "hour")
	case d >= time.Minute && d%time.Minute == 0:
		return unit(d/time.Minute, "minute")
	}
	return unit(d.Round(time.Second)/time.Second, "second")
}

func zoneNote(zone string, now time.Time) string {
	if zone == "" {
		return ""
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return " (" + zone + ")"
	}
	_, there := now.In(loc).Zone()
	if _, here := now.Zone(); here == there {
		return ""
	}
	return " (" + zone + ")"
}
