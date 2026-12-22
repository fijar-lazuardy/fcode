package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// mathBlock renders display math ($$...$$) in a styled monospace block.
func mathBlock(tex string) {
	ui.Column().Style(s.Padding(10, 14), s.Radius(8), s.Background(s.Palette.SurfaceHover)).Children(func() {
		ui.Text(tex).Style(s.Font("monospace"), s.FontSize(13), s.TextColor(s.Palette.Text)).Selectable()
	})
}
