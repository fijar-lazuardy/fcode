package app

import (
	"github.com/egoist/mygo/ui"
)

// changesPanel is the thread's right-hand panel: the working tree's changes
// and the project's files. Its content arrives with the next step; this only
// keeps the toggle's shape and gives the panel a place to live.
func (a *App) changesPanel(c *ui.Context, e *Env, cwd string) {
	t := c.Theme()
	ui.Column(c).Fill().Gap(10).Children(func() {
		sectionLabel(c, "Changes")
		ui.Text(c, "Loading…").TextColor(t.TextMuted)
		sectionLabel(c, "Files")
		ui.Text(c, "Loading…").TextColor(t.TextMuted)
	})
}
