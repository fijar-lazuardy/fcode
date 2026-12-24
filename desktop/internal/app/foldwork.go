package app

import (
	"bytes"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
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
		// Most calls show nothing by themselves; the names spare decoding them.
		return !bytes.Contains(it.Raw, []byte(`"htmlRender"`)) && !bytes.Contains(it.Raw, []byte(`"sentMessage"`)) || shownByTool(it) == toolShown{}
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
		item   state.TurnItem
		failed bool
	}
	known := map[string]outcome{} // so an update decodes one item, not all
	head := ui.NewMemo(func() workHead {
		all, failed := items.Get(), 0
		for _, it := range all {
			o, ok := known[it.ID]
			if !ok || !sameItem(o.item, it) {
				o = outcome{it, newWorkRow(it).failed}
				known[it.ID] = o
			}
			if o.failed {
				failed++
			}
		}
		h := workHead{label: fmt.Sprintf("%d steps", len(all))}
		if failed > 0 {
			h.status = fmt.Sprintf("%d failed", failed)
		}
		if len(all) > 0 {
			if now := newWorkRow(all[len(all)-1]); now.running {
				h.running = true
				h.label += " · " + now.label
			}
		}
		return h
	})
	key := a.workKey(id)
	opened := live(a, func() bool { return a.openWork[key] != nil })
	ui.ButtonBase().Label(func() string { return head.Get().label }).Expanded(opened).
		Style(style.Padding(2, 4), style.Radius(4), style.Gap(6), style.Align(style.Center), style.Justify(style.Start), style.Hover(style.Background(style.Palette.SurfaceHover))).
		Children(func() {
			ui.DynamicOn(head.Get, func(h workHead) { workLine("", h, style.MaxLines(1)) })
			ui.Icon(iconChevron).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted),
				style.Rotate(func() float32 { return chevronRotation(!opened()) }))
		}).
		OnClick(a.do(func() {
			if a.openWork[key] != nil {
				delete(a.openWork, key)
			} else {
				a.openWork[key] = &openWork{}
			}
			a.refs.timeline.HoldPlace()
		}))
}

func isFold(id string) bool { return strings.HasPrefix(id, foldPrefix) }
