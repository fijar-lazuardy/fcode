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

// The text styles of the design: a size and its line height, both following
// textScale. Use them rather than style.FontSize, which ignores the settings.
var (
	textBig     = style.Of(textAt(28, 36), semibold)
	textPage    = style.Of(textAt(20, 28), semibold)
	textSection = style.Of(textAt(16, 24), semibold)
	textBody    = textAt(14, 20)
	textControl = textAt(13, 18)
	textSmall   = textAt(12, 16)
	semibold    = style.FontWeight(600)
)

func textAt(size, line float32) style.Attr {
	return style.Of(style.FontSize(scaled(size)), style.LineHeight(line/size))
}

// iconSize sizes an icon: 12 for small arrows and marks, 16 usually, and 20
// for the provider of a thread row.
func iconSize(n float32) style.Attr { return style.FontSize(scaled(n)) }

// tall is a least height that follows textScale, for what may hold two lines,
// wrapped text or a fallback font. high is a height for one line of the text
// above, which grows with it.
func tall(n float32) style.Attr { return style.MinHeight(scaled(n)) }
func high(n float32) style.Attr { return style.Height(scaled(n)) }

// indent is the padding that lines something up under the text after an icon:
// what stands before that text, added up. The sum need not be a named gap.
func indent(parts ...float32) float32 {
	var sum float32
	for _, p := range parts {
		sum += p
	}
	return sum
}

// listGap is between rows stacked in a list.
const listGap = 2

// The parts of a row's indent, so that what stands under an icon's title lines up with it.
const (
	rowPad  = 8
	rowIcon = 16
	rowGap  = 8
)

// codeFont is the font of the file and diff viewers.
func codeFont() editor.Font { return editor.Font{Family: monoFont, Size: 13 * textScale.Peek()} }

// followCodeFont keeps an open viewer at the text size.
func followCodeFont(font *editor.Font, refresh func()) {
	ui.Watch(textScale.Get, func(_, _ float32) {
		*font = codeFont()
		refresh() // a redraw may have set the font before, which shows nothing yet
	})
}

// rowMetrics are the sizes of a sidebar thread row, before textScale.
type rowMetrics struct {
	one, two      float32 // least height with one line and with two
	title, detail float32
	icon, slot    float32
	gap           float32 // beside the icon
	padX          float32
	tiled         bool    // the icon stands on a tile
	scale         float32 // of the thread size, for the small icons and marks
}

func threadMetrics(step int) rowMetrics {
	if step == 0 {
		return rowMetrics{one: 28, two: 40, title: 14, detail: 12, icon: 20, slot: 20, gap: 8, padX: 8, scale: 1}
	}
	k := threadSizes[step].scale
	return rowMetrics{one: 32 * k, two: 48 * k, title: 14 * k, detail: 12 * k, icon: 20 * k, slot: 20 * k, gap: 8 * k, padX: 8 * k, tiled: true, scale: k}
}

// titleText and detailText are textBody and textSmall at the thread size.
func (m rowMetrics) titleText() style.Attr  { return textAt(m.title, m.title*20/14) }
func (m rowMetrics) detailText() style.Attr { return textAt(m.detail, m.detail*16/12) }

// iconText sizes the provider icon of a row, which grows with the thread size.
func (m rowMetrics) iconText(share float32) style.Attr { return style.FontSize(scaled(m.icon * share)) }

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
