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
	ui.Column().Style(style.Margin(24, 0, 0, 0)).Children(func() {
		settingsCard(func() {
			for i, n := range noticeSettings {
				on := ui.NewSignal(!slices.Contains(a.prefs.Muted, n.kind))
				row := func() {
					ui.Row().Style(style.Gap(12), style.Padding(12, 0), style.Align(style.Center)).Children(func() {
						ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(4)).Children(func() {
							ui.Text(n.title).Style(textBody)
							ui.Text(n.detail).Style(textSmall, style.TextColor(style.Palette.TextMuted))
						})
						toggle(on).Label("Notify: " + n.title).OnChange(a.do(func() { a.setNotify(n.kind, on.Peek()) }))
					})
				}
				if i > 0 {
					divided(row)
				} else {
					row()
				}
			}
		})
	})
}

func (a *App) setNotify(kind noticeKind, on bool) {
	a.prefs.Muted = slices.DeleteFunc(a.prefs.Muted, func(k noticeKind) bool { return k == kind })
	if !on {
		a.prefs.Muted = append(a.prefs.Muted, kind)
	}
	a.savePrefs("Your choice")
}
