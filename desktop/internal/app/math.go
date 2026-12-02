package app

import (
	"github.com/egoist/mygo/ui"
)

// mathBlock renders display math ($$...$$) in a styled monospace block.
func mathBlock(c *ui.Context, tex string) {
	t := c.Theme()
	ui.Column(c).Padding(10, 14).Radius(8).Background(t.SurfaceHover).Children(func() {
		ui.Text(c, tex).Font("monospace").FontSize(13).Wrap().TextColor(t.Text).Selectable()
	})
}
