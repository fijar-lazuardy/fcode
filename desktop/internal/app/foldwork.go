package app

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// timelineRow is a row of the timeline's list: an item of the thread, or the
// line that stands for n items in a row, from first on.
type timelineRow struct {
	id    string // the item's, or foldPrefix and the first item's
	first int    // in Thread.Visible
	n     int    // 0 for an item
}

const foldPrefix = "fold/"

// timelineRows lists what the timeline shows. Without folding, that is
// Thread.Visible one to one.
func (a *App) timelineRows(th *state.Thread) []timelineRow {
	rows := make([]timelineRow, 0, len(th.Visible))
	for i := 0; i < len(th.Visible); {
		n := 0
		for a.prefs.FoldWork && i+n < len(th.Visible) && foldable(th.Visible[i+n].Item) {
			n++
		}
		if n > 1 {
			id := foldPrefix + th.Visible[i].SourceItemID
			rows = append(rows, timelineRow{id, i, n})
			if a.openWork[a.workKey(id)] == nil {
				i += n
				continue
			}
		}
		for end := i + max(n, 1); i < end; i++ {
			rows = append(rows, timelineRow{th.Visible[i].SourceItemID, i, 0})
		}
	}
	return rows
}

// rowAt is the row that shows the ith of Thread.Visible: its own, or the line
// it is folded into.
func rowAt(rows []timelineRow, i int) int {
	return sort.Search(len(rows), func(k int) bool { return rows[k].first > i }) - 1
}

func (a *App) workKey(id string) string { return a.envID + "/" + a.threadID + "/" + id }

// foldable reports work on the way to an answer, as opposed to what the agent
// says, shows or asks.
func foldable(it state.TurnItem) bool {
	switch it.Type {
	case "reasoning", "command_execution", "file_change", "file_search", "web_search", "todo_list", "subagent", "approval_request":
		return true
	case "dynamic_tool":
		return it.Shown == state.ToolShown{}
	}
	return false
}

// foldedWork is the line that stands for several items.
func (a *App) foldedWork(e *Env, id string, rows *ui.Memo[[]timelineRow]) {
	var last []state.TurnItem // shown until a line that lost its items goes
	items := ui.NewMemoFunc(live(a, func() []state.TurnItem {
		th := a.loaded(e)
		i := slices.IndexFunc(rows.Get(), func(r timelineRow) bool { return r.id == id })
		if th == nil || i < 0 {
			return last
		}
		r := rows.Get()[i]
		if r.first+r.n > len(th.Visible) {
			return last
		}
		last = make([]state.TurnItem, r.n)
		for k := range last {
			last[k] = th.Visible[r.first+k].Item
		}
		return last
	}), func(x, y []state.TurnItem) bool { return slices.EqualFunc(x, y, sameItem) })

	type outcome struct {
		item    state.TurnItem
		failed  bool
		running bool
		label   string
	}
	type foldHead struct {
		title   string // "Worked for 2m 10s", "Working", or ""
		steps   string // "8 steps"
		current string // active step while running
		failed  string // "1 Failed" when any step failed
		running bool
	}
	known := map[string]outcome{} // so an update decodes one item, not all
	head := ui.NewMemo(func() foldHead {
		all, failed := items.Get(), 0
		var active *outcome
		for _, it := range all {
			o, ok := known[it.ID]
			if !ok || !sameItem(o.item, it) {
				row := newWorkRow(it)
				o = outcome{it, row.failed, row.running, row.label}
				known[it.ID] = o
			}
			if o.failed {
				failed++
			}
			if o.running {
				c := o
				active = &c
			}
		}
		h := foldHead{steps: fmt.Sprintf("%d steps", len(all))}
		if failed > 0 {
			h.failed = fmt.Sprintf("%d %s", failed, wordFailed)
		}
		if active != nil {
			h.running = true
			h.title = "Working"
			h.current = active.label
		} else if d := workedDuration(all); d > 0 {
			h.title = "Worked for " + shortDuration(d)
		}
		return h
	})
	key := a.workKey(id)
	opened := live(a, func() bool { return a.openWork[key] != nil })
	rowLabel := func() string {
		h := head.Get()
		parts := []string{}
		if h.title != "" {
			parts = append(parts, h.title)
		}
		parts = append(parts, h.steps)
		if h.current != "" {
			parts = append(parts, h.current)
		}
		return strings.Join(parts, " · ")
	}
	listRow(rowLabel).Expanded(opened).
		Style(tall(32), style.Padding(0, 4), style.Gap(8)).
		Children(func() {
			ui.Icon(iconChevron).Style(iconSize(12), style.TextColor(style.Palette.TextMuted), style.NoShrink(true),
				style.Rotate(func() float32 { return chevronRotation(!opened()) }))
			ui.DynamicOn(head.Get, func(h foldHead) {
				if h.title != "" {
					ui.Text(h.title).Style(textControl, style.TextColor(style.Palette.TextMuted), style.NoWrap(true))
				}
				steps := h.steps
				if h.current != "" {
					steps += " · " + h.current
				}
				ui.Text(steps).Style(textSmall, style.TextColor(pal.textFaint), style.Shrink(1), style.MinWidth(0), style.MaxLines(1))
				if h.failed != "" {
					ui.Text(h.failed).Style(textSmall, style.TextColor(style.Palette.Danger), style.NoWrap(true))
				}
			})
		}).
		OnClick(a.do(func() {
			if a.openWork[key] != nil {
				delete(a.openWork, key)
			} else {
				a.openWork[key] = &openWork{}
			}
			a.openWorkRev++
			a.refs.timeline.HoldPlace()
		}))
}

func workedDuration(items []state.TurnItem) time.Duration {
	var start, end time.Time
	for _, it := range items {
		var ts struct {
			StartedAt   string `json:"startedAt"`
			CreatedAt   string `json:"createdAt"`
			CompletedAt string `json:"completedAt"`
		}
		_ = json.Unmarshal(it.Raw, &ts)
		for _, raw := range []string{ts.StartedAt, ts.CreatedAt} {
			if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
				if start.IsZero() || t.Before(start) {
					start = t
				}
				break
			}
		}
		finished := ts.CompletedAt
		if finished == "" && it.CompletedAt != nil {
			finished = *it.CompletedAt
		}
		if t, err := time.Parse(time.RFC3339Nano, finished); err == nil {
			if end.IsZero() || t.After(end) {
				end = t
			}
		}
	}
	if start.IsZero() || end.IsZero() || !end.After(start) {
		return 0
	}
	return end.Sub(start)
}

func shortDuration(d time.Duration) string {
	secs := int(d.Round(time.Second).Seconds())
	if secs < 1 {
		return ""
	}
	if secs < 60 {
		return fmt.Sprintf("%ds", secs)
	}
	m, s := secs/60, secs%60
	if m < 60 {
		if s == 0 {
			return fmt.Sprintf("%dm", m)
		}
		return fmt.Sprintf("%dm %ds", m, s)
	}
	h, m := m/60, m%60
	if m == 0 {
		return fmt.Sprintf("%dh", h)
	}
	return fmt.Sprintf("%dh %dm", h, m)
}

func isFold(id string) bool { return strings.HasPrefix(id, foldPrefix) }
