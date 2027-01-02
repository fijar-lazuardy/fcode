package app

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// zooms are the sizes to choose from, in percent.
var zooms = []int{75, 90, 100, 110, 125, 150, 175, 200}

// The least room the views are laid out for. Zooming in stops there, so that
// a small window stays usable whatever the zoom.
const (
	minLayoutW = 480
	minLayoutH = 360
)

const (
	clock12 = "12"
	clock24 = "24"
)

// clocks are the values of prefs.Clock by the selector's index.
var clocks = []string{"", clock12, clock24}

func (p prefs) zoom() int {
	if slices.Contains(zooms, p.Zoom) {
		return p.Zoom
	}
	return 100
}

// fitZoom is the zoom, in percent, for a window of w by h unzoomed.
func fitZoom(want int, w, h float32) int {
	if want <= 100 || w <= 0 || h <= 0 {
		return want
	}
	// The half keeps the rounding of w and h, worked out of the zoom, from
	// moving the result back and forth.
	fits := int(min((w+0.5)/minLayoutW, (h+0.5)/minLayoutH) * 100)
	return max(min(want, fits), 100)
}

// zoomFor is what the window c shows when want is chosen, in percent.
func zoomFor(c *ui.Context, want int) int {
	size, z := c.Size().Get(), c.Zoom()
	return fitZoom(want, size.Width*z, size.Height*z)
}

// display applies the settings below to the window, as the view is made.
func (a *App) display(c *ui.Context) {
	ui.Watch(func() int {
		a.rev.Get()
		return zoomFor(c, a.prefs.zoom())
	}, func(percent, _ int) { c.SetZoom(float32(percent) / 100) })
	region := c.Region()
	ui.Watch(func() int { return region.Get().HourCycle }, func(hours, was int) {
		a.systemHours = hours
		a.applyDisplay()
		if was != 0 {
			a.redraw()
		}
	})
}

// applyDisplay passes the settings on to what is not told by a binding. They
// change in Settings, which no thread, diff or file shows beside.
func (a *App) applyDisplay() {
	state.TwelveHour = a.prefs.Clock == clock12 || a.prefs.Clock == "" && a.systemHours == 12
	for _, md := range []*markdown.Options{&a.md, &a.replyMD, &a.previewMD} {
		md.WrapCode = !a.prefs.NoWrap
	}
}

func (a *App) setZoom(percent int) {
	a.prefs.Zoom = percent
	a.savePrefs("The zoom")
}

// stepZoom goes to the next size up or down from the one shown.
func (a *App) stepZoom(by int) {
	c := a.refs.window
	if c == nil {
		return
	}
	shown := zoomFor(c, a.prefs.zoom())
	if by < 0 {
		for _, z := range slices.Backward(zooms) {
			if z < shown {
				a.setZoom(z)
				return
			}
		}
		return
	}
	i := slices.IndexFunc(zooms, func(z int) bool { return z > shown })
	switch {
	case i < 0:
	case zoomFor(c, zooms[i]) == shown:
		a.toast = "Make the window larger to zoom in further."
	default:
		a.setZoom(zooms[i])
	}
}

// runZoom runs cmd if it is about the zoom, which works on every page.
func (a *App) runZoom(cmd Command) bool {
	switch cmd {
	case CmdZoomIn:
		a.stepZoom(1)
	case CmdZoomOut:
		a.stepZoom(-1)
	case CmdZoomReset:
		a.setZoom(100)
	default:
		return false
	}
	return true
}

func (a *App) paletteZoom(cmd func(c Command, title, keywords string) *command.Item) {
	cmd(CmdZoomIn, "Zoom in", "larger bigger text size scale")
	cmd(CmdZoomOut, "Zoom out", "smaller text size scale")
	cmd(CmdZoomReset, "Actual size", "reset zoom 100%")
}

// displaySettings are the rows of Appearance below the theme.
func (a *App) displaySettings() {
	sectionHeading("Size and text", nil)
	settingsCard(func() {
		settingRow("Zoom", live(a, func() string {
			want := a.prefs.zoom()
			if shown := zoomFor(ui.Current(), want); shown < want {
				return fmt.Sprintf("Shown at %d%%, as this window is too small for more.", shown)
			}
			return "Scales the whole window: text, icons and spacing."
		}), a.zoomSelect)
		divided(a.fontSizeSetting)
		divided(a.threadSizeSetting)
		divided(func() {
			clock := ui.NewSignal(slices.Index(clocks, a.prefs.Clock))
			settingRow("Time format", func() string { return "Fields you type a time in follow the system." }, func() {
				joined("Time format", clock, "System", "12-hour", "24-hour").OnChange(a.do(func() {
					a.prefs.Clock = clocks[clock.Peek()]
					a.savePrefs("The time format")
					a.applyDisplay()
				}))
			})
		})
		a.prefSwitch("Word wrap", "Break long lines in code, files and changes instead of scrolling sideways.", !a.prefs.NoWrap, func(on bool) {
			a.prefs.NoWrap = !on
			a.applyDisplay()
		})
		a.prefSwitch("Fold tool activity", "Show what an agent does between two messages as one line that opens to its steps.", a.prefs.FoldWork, func(on bool) {
			a.prefs.FoldWork = on
		})
	})
}

func (a *App) zoomSelect() {
	label := func(percent int) string { return strconv.Itoa(percent) + "%" }
	names := make([]string, len(zooms))
	for i, z := range zooms {
		names[i] = label(z)
	}
	picked := ui.NewSignal(label(a.prefs.zoom()))
	ui.Watch(live(a, func() string { return label(a.prefs.zoom()) }), func(now, _ string) { picked.Set(now) }) // by the keys
	ui.Watch(picked.Get, func(name, _ string) {
		if i := slices.Index(names, name); zooms[i] != a.prefs.zoom() {
			a.do(func() { a.setZoom(zooms[i]) })()
		}
	})
	selectBox(picked, names).Label("Zoom")
}

// stepNames are the names of the sizes in steps.
func stepNames(steps []sizeStep) []string {
	names := make([]string, len(steps))
	for i, s := range steps {
		names[i] = s.name
	}
	return names
}

func (a *App) fontSizeSetting() {
	val := ui.NewSignal(float64(ui.Untrack(a.textStep.Get)))
	ui.Watch(live(a, a.textStep.Peek), func(now, _ int) { val.Set(float64(now)) })
	word := func() string { return textSizes[int(val.Get()+0.5)].name }
	settingRow("Font size", func() string { return "Text only, on top of your desktop's text size." }, func() {
		slider(val, 0, float64(len(textSizes)-1), 1, "Font size", word, a.do(func() {
			a.setTextSize(int(val.Peek() + 0.5))
		}))
	})
}

func (a *App) threadSizeSetting() {
	val := ui.NewSignal(float64(ui.Untrack(threadSize.Get)))
	ui.Watch(live(a, threadSize.Get), func(now, _ int) { val.Set(float64(now)) })
	word := func() string { return threadSizes[int(val.Get()+0.5)].name }
	settingRow("Thread size", func() string { return "How large the threads in the sidebar are." }, func() {
		slider(val, 0, float64(len(threadSizes)-1), 1, "Thread size", word, a.do(func() {
			a.setThreadSize(int(val.Peek() + 0.5))
		}))
	})
}

func (a *App) prefSwitch(title, detail string, value bool, set func(on bool)) {
	divided(func() {
		on := ui.NewSignal(value)
		settingRow(title, func() string { return detail }, func() {
			toggle(on).Label(title).OnChange(a.do(func() {
				set(on.Peek())
				a.savePrefs("Your choice")
			}))
		})
	})
}
