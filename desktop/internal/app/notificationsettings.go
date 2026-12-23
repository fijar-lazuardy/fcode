package app

import (
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var noticeSettings = []struct {
	kind          noticeKind
	title, detail string
}{
	{noticeFinished, "Turn finished", "An agent is done and waits for your next message."},
	{noticeFailed, "Turn failed", "A turn ended with an error."},
	{noticeApproval, "Approval needed", "An agent wants to do something you have to allow."},
	{noticeQuestion, "Question asked", "An agent needs an answer to go on."},
}

func (a *App) notificationSettings() {
	ui.Text("Notify me about these while the window is in the background.").Style(style.TextColor(style.Palette.TextMuted))
	card().Children(func() {
		for i, n := range noticeSettings {
			on := ui.NewSignal(!slices.Contains(a.prefs.Muted, n.kind))
			row := ui.Row().Style(style.Gap(12), style.Padding(12, 16), style.Align(style.Center))
			if i > 0 {
				row.Style(style.BorderWidth(1, 0, 0, 0), style.BorderColor(style.Palette.Border))
			}
			row.Children(func() {
				ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(2)).Children(func() {
					ui.Text(n.title)
					ui.Text(n.detail).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
				})
				ui.Switch(on, "").Label("Notify: " + n.title).OnChange(a.do(func() { a.setNotify(n.kind, on.Peek()) }))
			})
		}
	})
}

func (a *App) setNotify(kind noticeKind, on bool) {
	a.prefs.Muted = slices.DeleteFunc(a.prefs.Muted, func(k noticeKind) bool { return k == kind })
	if !on {
		a.prefs.Muted = append(a.prefs.Muted, kind)
	}
	a.savePrefs("Your choice")
}
