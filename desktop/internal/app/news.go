package app

import (
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// lastSeen is when the user last looked at a thread that has news, else zero.
func lastSeen(th state.ThreadSummary) time.Time {
	if !th.IsUnread() || th.LastVisitedAt == nil {
		return time.Time{}
	}
	at, _ := time.Parse(time.RFC3339, *th.LastVisitedAt)
	return at
}

// firstNew is the id of the first row of the open thread that finished since
// the user last looked, "" for none. It stays the same until the page is left.
func (a *App) firstNew(e *Env) func() string {
	found := ""
	return ui.NewMemo(live(a, func() string {
		th := a.loaded(e)
		if found != "" || a.newSince.IsZero() || th == nil {
			return found
		}
		// From the end, as what is new is there.
		for i := len(th.Visible) - 1; i >= 0; i-- {
			r := th.Visible[i]
			if r.Item.CompletedAt == nil || r.Item.Type == "user_message" || r.Item.Type == "checkpoint" {
				continue
			}
			if at, err := time.Parse(time.RFC3339, *r.Item.CompletedAt); err != nil || !at.After(a.newSince) {
				break
			}
			found = r.SourceItemID
		}
		return found
	})).Get
}

// newsLine goes above the first new row. made turns true once the row is
// within reach of the view.
func newsLine(made *ui.Signal[bool]) {
	ui.AfterFrame(func() {
		if !made.Peek() {
			made.Set(true)
		}
	})
	ui.Row().Style(style.Gap(10), style.Align(style.Center), style.Margin(0, 0, 12, 0)).Children(func() {
		line := func() { ui.Column().Style(style.Grow(1), style.Height(1), style.Background(style.Palette.Accent)) }
		line()
		ui.Text("New since your last visit").Style(style.FontSize(11), style.FontWeight(600), style.TextColor(style.Palette.Accent), style.NoWrap(true))
		line()
	})
}

// pill is a button that floats over the timeline.
func pill(label string, icon *ui.SVG, onClick func()) {
	ui.ButtonBase().Label(label).Style(style.Padding(5, 12, 5, 10), style.Gap(6), style.Radius(999), style.Align(style.Center), style.Background(pal.card), style.BorderWidth(1), style.BorderColor(style.Palette.Border),
		style.Shadow(style.BoxShadow{Y: 2, Blur: 6, Color: style.RGBA(0, 0, 0, 0.08)})).
		Children(func() {
			ui.Icon(icon).Style(style.FontSize(14), style.TextColor(style.Palette.TextMuted))
			ui.Text(label).Style(style.FontSize(12))
		}).
		OnClick(onClick)
}
