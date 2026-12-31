package app

import (
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type sizeStep struct {
	id, name string // id is what settings.json holds; "" is the default
	scale    float32
}

var textSizes = []sizeStep{{"small", "Small", 0.9}, {"", "Default", 1}, {"large", "Large", 1.1}, {"larger", "Larger", 1.2}, {"largest", "Largest", 1.35}}

var threadSizes = []sizeStep{{"compact", "Compact", 1}, {"", "Default", 1}, {"roomy", "Roomy", 1.1}, {"large", "Large", 1.22}}

const defaultSizeStep = 1 // in both lists

// sizeIndex is the step a setting names, the default for one it does not know.
func sizeIndex(steps []sizeStep, id string) int {
	if i := slices.IndexFunc(steps, func(s sizeStep) bool { return s.id == id }); i >= 0 {
		return i
	}
	return defaultSizeStep
}

var (
	// textScale is how much larger than usual fixed sizes show: the Font size
	// setting times the desktop's text scale, which the theme's own size has.
	textScale = ui.NewSignal[float32](1)
	// threadSize is the index of the thread rows' step in threadSizes.
	threadSize = ui.NewSignal(defaultSizeStep)
)

// scaled is a length that holds text, following textScale.
func scaled(n float32) func() float32 { return func() float32 { return n * textScale.Get() } }

// fontSize sizes text and icons. Use it rather than style.FontSize, which
// ignores the text size settings.
func fontSize(n float32) style.Attr { return style.FontSize(scaled(n)) }

// codeFont is the font of the file and diff viewers.
func codeFont() editor.Font { return editor.Font{Size: 13 * textScale.Peek()} }

// followCodeFont keeps an open viewer at the text size.
func followCodeFont(font *editor.Font, refresh func()) {
	ui.Watch(textScale.Get, func(_, _ float32) {
		*font = codeFont()
		refresh() // a redraw may have set the font before, which shows nothing yet
	})
}

// rowMetrics are the sizes of a sidebar thread row, before textScale.
type rowMetrics struct {
	title, detail, pill float32
	icon, slot          float32
	gap, line           float32 // beside the icon, and between lines
	padY, padX          float32
	tiled               bool // the icon stands on a tile
}

func threadMetrics(step int) rowMetrics {
	if step == 0 {
		return rowMetrics{title: 14, detail: 10, pill: 11, icon: 14, slot: 18, gap: 8, line: 2, padY: 5, padX: 9}
	}
	k := threadSizes[step].scale
	return rowMetrics{title: 15 * k, detail: 12 * k, pill: 12 * k, icon: 16 * k, slot: 28 * k, gap: 9 * k, line: 3 * k, padY: 7 * k, padX: 9 * k, tiled: true}
}

// followTextScale keeps textScale at the chosen size on top of the desktop's.
func (a *App) followTextScale(c *ui.Context) {
	ui.Watch(func() float32 {
		desktop := float32(c.Preferences().TextScale)
		if desktop <= 0 {
			desktop = 1
		}
		return textSizes[a.textStep.Get()].scale * desktop
	}, func(scale, _ float32) { textScale.Set(scale) })
}

func (a *App) setTextSize(step int) {
	a.prefs.TextSize = textSizes[max(0, min(step, len(textSizes)-1))].id
	a.textStep.Set(sizeIndex(textSizes, a.prefs.TextSize))
	a.savePrefs("The font size")
}

func (a *App) setThreadSize(step int) {
	a.prefs.ThreadSize = threadSizes[max(0, min(step, len(threadSizes)-1))].id
	threadSize.Set(sizeIndex(threadSizes, a.prefs.ThreadSize))
	a.savePrefs("The thread size")
}

// sizeRow is a setting of steps, from a small A to a large one.
func (a *App) sizeRow(title, detail string, steps []sizeStep, current func() int, set func(int)) {
	step := ui.NewSignal(float64(current()))
	ui.Watch(live(a, current), func(now, _ int) { step.Set(float64(now)) }) // from the command palette
	ui.Watch(step.Get, func(v, _ float64) {
		if int(v) != current() {
			a.do(func() { set(int(v)) })()
		}
	})
	prefRow(title, func() string { return detail }, func() {
		ui.Row().Style(style.Wrap(true), style.Gap(8), style.Align(style.Center), style.MinWidth(0), style.Shrink(1)).Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.MinWidth(0), style.Shrink(1)).Children(func() {
				ui.Text("A").Style(fontSize(11), style.TextColor(style.Palette.TextMuted))
				ui.StepSlider(step, 0, float64(len(steps)-1), 1).Label(title).Style(style.Width(140), style.MinWidth(60), style.Shrink(1))
				ui.Text("A").Style(fontSize(18), style.TextColor(style.Palette.TextMuted))
			})
			ui.Text(live(a, func() string { return steps[current()].name })).Style(style.MinWidth(scaled(56)))
		})
	})
}
