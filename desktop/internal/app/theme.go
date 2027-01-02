package app

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// colorScheme holds one appearance (light or dark) of a colorPalette: both the
// ui.Theme tokens and the extra desktop surfaces that ui.Theme has no field for.
type colorScheme struct {
	background     style.Color
	sidebar        style.Color
	popup          style.Color
	surface        style.Color
	surfaceHover   style.Color
	surfacePressed style.Color
	message        style.Color
	border         style.Color
	fieldBorder    style.Color
	text           style.Color
	textMuted      style.Color
	textFaint      style.Color
	accent         style.Color
	onAccent       style.Color
	success        style.Color
	warning        style.Color
	danger         style.Color
	scrollbar      style.Color
}

type colorPalette struct {
	id          string
	label       string
	light, dark colorScheme
}

const defaultPaletteID = "default"

// colorPalettes lists the desktop color palettes in Settings and Command
// Palette order. Default and Dracula follow the designer's token set; the
// others derive theirs from the previous values by the documented rule.
var colorPalettes = []colorPalette{
	{
		id:    "default",
		label: "Default",
		light: colorScheme{
			background:     style.Hex("#fcfcfc"),
			sidebar:        style.Hex("#fafafa"),
			popup:          style.Hex("#ffffff"),
			surface:        style.Hex("#ffffff"),
			surfaceHover:   style.Hex("#f4f4f5"),
			surfacePressed: style.Hex("#e4e4e7"),
			message:        style.Hex("#ebebed"),
			border:         style.Hex("#e4e4e7"),
			fieldBorder:    style.Hex("#d4d4d8"),
			text:           style.Hex("#18181b"),
			textMuted:      style.Hex("#62626b"),
			textFaint:      style.Hex("#71717a"),
			accent:         style.Hex("#1d4ed8"),
			onAccent:       style.Hex("#ffffff"),
			success:        style.Hex("#059669"),
			warning:        style.Hex("#b45309"),
			danger:         style.Hex("#dc2626"),
			scrollbar:      style.RGBA(0, 0, 0, 0.18),
		},
		dark: colorScheme{
			background:     style.Hex("#000000"),
			sidebar:        style.Hex("#111111"),
			popup:          style.Hex("#111111"),
			surface:        style.Hex("#141414"),
			surfaceHover:   style.Hex("#1f1f1f"),
			surfacePressed: style.Hex("#2a2a2a"),
			message:        style.Hex("#1e1e1e"),
			border:         style.Hex("#292929"),
			fieldBorder:    style.Hex("#383838"),
			text:           style.Hex("#f5f5f5"),
			textMuted:      style.Hex("#a3a3a3"),
			textFaint:      style.Hex("#808080"),
			accent:         style.Hex("#2f66f0"),
			onAccent:       style.Hex("#ffffff"),
			success:        style.Hex("#34d399"),
			warning:        style.Hex("#fbbf24"),
			danger:         style.Hex("#f87171"),
			scrollbar:      style.RGBA(255, 255, 255, 0.2),
		},
	},
	{
		id:    "high-contrast",
		label: "High Contrast",
		light: colorScheme{
			background:     style.Hex("#ffffff"),
			sidebar:        style.Hex("#edf0f5"),
			popup:          style.Hex("#f7f8fb"),
			surface:        style.Hex("#f7f8fb"),
			surfaceHover:   style.Hex("#dfe4ee"),
			surfacePressed: style.Hex("#d3d8e4"),
			message:        style.Hex("#e4eafa"),
			border:         style.Hex("#8890a4"),
			fieldBorder:    style.Hex("#5c6478"),
			text:           style.Hex("#09090b"),
			textMuted:      style.Hex("#3d4250"),
			textFaint:      style.Hex("#4e5566"),
			accent:         style.Hex("#1d4ed8"),
			onAccent:       style.Hex("#ffffff"),
			success:        style.Hex("#047857"),
			warning:        style.Hex("#b45309"),
			danger:         style.Hex("#b91c1c"),
			scrollbar:      style.RGBA(0, 0, 0, 0.38),
		},
		dark: colorScheme{
			background:     style.Hex("#09090b"),
			sidebar:        style.Hex("#121218"),
			popup:          style.Hex("#121218"),
			surface:        style.Hex("#15151c"),
			surfaceHover:   style.Hex("#282834"),
			surfacePressed: style.Hex("#333342"),
			message:        style.Hex("#1a283c"),
			border:         style.Hex("#5a5a70"),
			fieldBorder:    style.Hex("#787892"),
			text:           style.Hex("#ffffff"),
			textMuted:      style.Hex("#d4d4de"),
			textFaint:      style.Hex("#a8a8ba"),
			accent:         style.Hex("#5ea2ff"),
			onAccent:       style.Hex("#09090b"),
			success:        style.Hex("#4ade80"),
			warning:        style.Hex("#fcd34d"),
			danger:         style.Hex("#ff6b6b"),
			scrollbar:      style.RGBA(255, 255, 255, 0.42),
		},
	},
	{
		id:    "dracula",
		label: "Dracula",
		light: colorScheme{
			background:     style.Hex("#fffbeb"),
			sidebar:        style.Hex("#f3efdd"),
			popup:          style.Hex("#fffdf5"),
			surface:        style.Hex("#fffdf5"),
			surfaceHover:   style.Hex("#eae6d3"),
			surfacePressed: style.Hex("#e3dfcc"),
			message:        style.Hex("#ece6e7"),
			border:         style.Hex("#dedac8"),
			fieldBorder:    style.Hex("#c7c3b0"),
			text:           style.Hex("#1f1f1f"),
			textMuted:      style.Hex("#5a553d"),
			textFaint:      style.Hex("#6c664b"),
			accent:         style.Hex("#644ac9"),
			onAccent:       style.Hex("#ffffff"),
			success:        style.Hex("#14710a"),
			warning:        style.Hex("#9a4712"),
			danger:         style.Hex("#c0342a"),
			scrollbar:      style.RGBA(0, 0, 0, 0.22),
		},
		dark: colorScheme{
			background:     style.Hex("#282a36"),
			sidebar:        style.Hex("#21222c"),
			popup:          style.Hex("#21222c"),
			surface:        style.Hex("#30323f"),
			surfaceHover:   style.Hex("#343746"),
			surfacePressed: style.Hex("#44475a"),
			message:        style.Hex("#484260"),
			border:         style.Hex("#44475a"),
			fieldBorder:    style.Hex("#6272a4"),
			text:           style.Hex("#f8f8f2"),
			textMuted:      style.Hex("#b6b9cf"),
			textFaint:      style.Hex("#8e94b3"),
			accent:         style.Hex("#bd93f9"),
			onAccent:       style.Hex("#1e1f29"),
			success:        style.Hex("#50fa7b"),
			warning:        style.Hex("#ffb86c"),
			danger:         style.Hex("#ff5555"),
			scrollbar:      style.RGBA(255, 255, 255, 0.22),
		},
	},
	{
		id:    "nord",
		label: "Nord",
		light: colorScheme{
			background:     style.Hex("#eceff4"),
			sidebar:        style.Hex("#e5e9f0"),
			popup:          style.Hex("#f8f9fb"),
			surface:        style.Hex("#f8f9fb"),
			surfaceHover:   style.Hex("#dce2ec"),
			surfacePressed: style.Hex("#d7dde8"),
			message:        style.Hex("#d9dfe8"),
			border:         style.Hex("#d8dee9"),
			fieldBorder:    style.Hex("#bcc5d4"),
			text:           style.Hex("#2e3440"),
			textMuted:      style.Hex("#4c566a"),
			textFaint:      style.Hex("#5b6579"),
			accent:         style.Hex("#4a6a94"),
			onAccent:       style.Hex("#ffffff"),
			success:        style.Hex("#4a6b35"),
			warning:        style.Hex("#85601a"),
			danger:         style.Hex("#a53e48"),
			scrollbar:      style.RGBA(0, 0, 0, 0.22),
		},
		dark: colorScheme{
			background:     style.Hex("#2e3440"),
			sidebar:        style.Hex("#292e39"),
			popup:          style.Hex("#292e39"),
			surface:        style.Hex("#353c4a"),
			surfaceHover:   style.Hex("#3b4252"),
			surfacePressed: style.Hex("#4c566a"),
			message:        style.Hex("#40505d"),
			border:         style.Hex("#434c5e"),
			fieldBorder:    style.Hex("#4c566a"),
			text:           style.Hex("#eceff4"),
			textMuted:      style.Hex("#cbd2de"),
			textFaint:      style.Hex("#a3adc0"),
			accent:         style.Hex("#88c0d0"),
			onAccent:       style.Hex("#2e3440"),
			success:        style.Hex("#a3be8c"),
			warning:        style.Hex("#ebcb8b"),
			danger:         style.Hex("#e08a92"),
			scrollbar:      style.RGBA(255, 255, 255, 0.22),
		},
	},
	{
		id:    "catppuccin",
		label: "Catppuccin",
		light: colorScheme{
			background:     style.Hex("#eff1f5"),
			sidebar:        style.Hex("#e6e9ef"),
			popup:          style.Hex("#f9fafc"),
			surface:        style.Hex("#f9fafc"),
			surfaceHover:   style.Hex("#dce0e8"),
			surfacePressed: style.Hex("#d1d5de"),
			message:        style.Hex("#e3dbf4"),
			border:         style.Hex("#ccd0da"),
			fieldBorder:    style.Hex("#bcc0cc"),
			text:           style.Hex("#454862"),
			textMuted:      style.Hex("#585b72"),
			textFaint:      style.Hex("#65687e"),
			accent:         style.Hex("#8839ef"),
			onAccent:       style.Hex("#ffffff"),
			success:        style.Hex("#2f7a1f"),
			warning:        style.Hex("#a94a08"),
			danger:         style.Hex("#c00f35"),
			scrollbar:      style.RGBA(0, 0, 0, 0.22),
		},
		dark: colorScheme{
			background:     style.Hex("#1e1e2e"),
			sidebar:        style.Hex("#181825"),
			popup:          style.Hex("#181825"),
			surface:        style.Hex("#27273a"),
			surfaceHover:   style.Hex("#313244"),
			surfacePressed: style.Hex("#45475a"),
			message:        style.Hex("#413956"),
			border:         style.Hex("#36374a"),
			fieldBorder:    style.Hex("#45475a"),
			text:           style.Hex("#cdd6f4"),
			textMuted:      style.Hex("#b4bcd8"),
			textFaint:      style.Hex("#8f94ad"),
			accent:         style.Hex("#cba6f7"),
			onAccent:       style.Hex("#1e1e2e"),
			success:        style.Hex("#a6e3a1"),
			warning:        style.Hex("#fab387"),
			danger:         style.Hex("#f38ba8"),
			scrollbar:      style.RGBA(255, 255, 255, 0.22),
		},
	},
	{
		id:    "tokyo-night",
		label: "Tokyo Night",
		light: colorScheme{
			background:     style.Hex("#e1e2e7"),
			sidebar:        style.Hex("#d6d8df"),
			popup:          style.Hex("#eceef3"),
			surface:        style.Hex("#eceef3"),
			surfaceHover:   style.Hex("#cdd0da"),
			surfacePressed: style.Hex("#c6cada"),
			message:        style.Hex("#cad1e1"),
			border:         style.Hex("#c8cbd9"),
			fieldBorder:    style.Hex("#b3b8cc"),
			text:           style.Hex("#23336b"),
			textMuted:      style.Hex("#444d73"),
			textFaint:      style.Hex("#525c8b"),
			accent:         style.Hex("#2458b8"),
			onAccent:       style.Hex("#ffffff"),
			success:        style.Hex("#46602c"),
			warning:        style.Hex("#7a5a2a"),
			danger:         style.Hex("#b31d4c"),
			scrollbar:      style.RGBA(0, 0, 0, 0.22),
		},
		dark: colorScheme{
			background:     style.Hex("#1a1b26"),
			sidebar:        style.Hex("#16161e"),
			popup:          style.Hex("#16161e"),
			surface:        style.Hex("#1f2233"),
			surfaceHover:   style.Hex("#24283b"),
			surfacePressed: style.Hex("#343a55"),
			message:        style.Hex("#2d3650"),
			border:         style.Hex("#2c3147"),
			fieldBorder:    style.Hex("#3b4261"),
			text:           style.Hex("#c0caf5"),
			textMuted:      style.Hex("#9aa5ce"),
			textFaint:      style.Hex("#7a83ad"),
			accent:         style.Hex("#7aa2f7"),
			onAccent:       style.Hex("#16161e"),
			success:        style.Hex("#9ece6a"),
			warning:        style.Hex("#e0af68"),
			danger:         style.Hex("#f7768e"),
			scrollbar:      style.RGBA(255, 255, 255, 0.22),
		},
	},
	{
		id:    "gruvbox",
		label: "Gruvbox",
		light: colorScheme{
			background:     style.Hex("#fbf1c7"),
			sidebar:        style.Hex("#f2e5bc"),
			popup:          style.Hex("#f9f5d7"),
			surface:        style.Hex("#f9f5d7"),
			surfaceHover:   style.Hex("#ebdbb2"),
			surfacePressed: style.Hex("#d5c4a1"),
			message:        style.Hex("#f0dbaf"),
			border:         style.Hex("#e0cfa3"),
			fieldBorder:    style.Hex("#c9b890"),
			text:           style.Hex("#32302f"),
			textMuted:      style.Hex("#5a504a"),
			textFaint:      style.Hex("#6f635a"),
			accent:         style.Hex("#9d3a03"),
			onAccent:       style.Hex("#fbf1c7"),
			success:        style.Hex("#6a6500"),
			warning:        style.Hex("#8a5a0a"),
			danger:         style.Hex("#9d0006"),
			scrollbar:      style.RGBA(0, 0, 0, 0.22),
		},
		dark: colorScheme{
			background:     style.Hex("#282828"),
			sidebar:        style.Hex("#1f2122"),
			popup:          style.Hex("#1f2122"),
			surface:        style.Hex("#32302f"),
			surfaceHover:   style.Hex("#3c3836"),
			surfacePressed: style.Hex("#4d4643"),
			message:        style.Hex("#524629"),
			border:         style.Hex("#45403d"),
			fieldBorder:    style.Hex("#504945"),
			text:           style.Hex("#ebdbb2"),
			textMuted:      style.Hex("#c2b59b"),
			textFaint:      style.Hex("#a89984"),
			accent:         style.Hex("#fabd2f"),
			onAccent:       style.Hex("#282828"),
			success:        style.Hex("#b8bb26"),
			warning:        style.Hex("#fe8019"),
			danger:         style.Hex("#ff6a55"),
			scrollbar:      style.RGBA(255, 255, 255, 0.22),
		},
	},
	{
		id:    "rose-pine",
		label: "Rosé Pine",
		light: colorScheme{
			background:     style.Hex("#faf4ed"),
			sidebar:        style.Hex("#f2e9e1"),
			popup:          style.Hex("#fffaf3"),
			surface:        style.Hex("#fffaf3"),
			surfaceHover:   style.Hex("#ebe1da"),
			surfacePressed: style.Hex("#dfdad9"),
			message:        style.Hex("#e1e3e0"),
			border:         style.Hex("#dfdad9"),
			fieldBorder:    style.Hex("#cbc7ca"),
			text:           style.Hex("#45406a"),
			textMuted:      style.Hex("#605b7e"),
			textFaint:      style.Hex("#6b6687"),
			accent:         style.Hex("#286983"),
			onAccent:       style.Hex("#ffffff"),
			success:        style.Hex("#3a6e76"),
			warning:        style.Hex("#8f5a14"),
			danger:         style.Hex("#a24a63"),
			scrollbar:      style.RGBA(0, 0, 0, 0.22),
		},
		dark: colorScheme{
			background:     style.Hex("#191724"),
			sidebar:        style.Hex("#13111c"),
			popup:          style.Hex("#13111c"),
			surface:        style.Hex("#1f1d2e"),
			surfaceHover:   style.Hex("#26233a"),
			surfacePressed: style.Hex("#3f3c51"),
			message:        style.Hex("#433842"),
			border:         style.Hex("#302d46"),
			fieldBorder:    style.Hex("#403d52"),
			text:           style.Hex("#e0def4"),
			textMuted:      style.Hex("#aaa6c4"),
			textFaint:      style.Hex("#908caa"),
			accent:         style.Hex("#ebbcba"),
			onAccent:       style.Hex("#191724"),
			success:        style.Hex("#9ccfd8"),
			warning:        style.Hex("#f6c177"),
			danger:         style.Hex("#eb6f92"),
			scrollbar:      style.RGBA(255, 255, 255, 0.22),
		},
	},
	{
		id:    "solarized",
		label: "Solarized",
		light: colorScheme{
			background:     style.Hex("#fdf6e3"),
			sidebar:        style.Hex("#eee8d5"),
			popup:          style.Hex("#fffbef"),
			surface:        style.Hex("#fffbef"),
			surfaceHover:   style.Hex("#e6dfca"),
			surfacePressed: style.Hex("#ded7c2"),
			message:        style.Hex("#e2e5dc"),
			border:         style.Hex("#e4ddc6"),
			fieldBorder:    style.Hex("#cbc4ad"),
			text:           style.Hex("#073642"),
			textMuted:      style.Hex("#49626a"),
			textFaint:      style.Hex("#546c75"),
			accent:         style.Hex("#1b6ca8"),
			onAccent:       style.Hex("#ffffff"),
			success:        style.Hex("#586a00"),
			warning:        style.Hex("#876500"),
			danger:         style.Hex("#bd2a27"),
			scrollbar:      style.RGBA(0, 0, 0, 0.22),
		},
		dark: colorScheme{
			background:     style.Hex("#002b36"),
			sidebar:        style.Hex("#00222b"),
			popup:          style.Hex("#00222b"),
			surface:        style.Hex("#063340"),
			surfaceHover:   style.Hex("#0a414f"),
			surfacePressed: style.Hex("#16495a"),
			message:        style.Hex("#08434a"),
			border:         style.Hex("#10434f"),
			fieldBorder:    style.Hex("#1f5261"),
			text:           style.Hex("#eee8d5"),
			textMuted:      style.Hex("#aab8b8"),
			textFaint:      style.Hex("#839496"),
			accent:         style.Hex("#2aa198"),
			onAccent:       style.Hex("#002b36"),
			success:        style.Hex("#93a800"),
			warning:        style.Hex("#c99a0c"),
			danger:         style.Hex("#f5716d"),
			scrollbar:      style.RGBA(255, 255, 255, 0.22),
		},
	},
}

// popupShadow is the shadow every menu, dialog and other popup shares.
var popupShadow = style.BoxShadow{X: 0, Y: 12, Blur: 32, Color: style.RGBA(0, 0, 0, 0.35)}

// dimmer darkens the window behind a dialog.
var dimmer = style.RGBA(0, 0, 0, 0.4)

// viewerBackdrop and onViewer are the image viewer's dark ground and text on it.
var viewerBackdrop = style.RGBA(0, 0, 0, 0.86)
var onViewer = style.RGBA(255, 255, 255, 1)

func paletteByID(id string) colorPalette {
	for _, p := range colorPalettes {
		if p.id == id {
			return p
		}
	}
	return colorPalettes[0]
}

func normalizePaletteID(id string) string {
	return paletteByID(id).id
}

// activePalette is the id of the desktop palette in use; pal.* reads it so
// every surface updates immediately without rebuilding the view.
var activePalette = ui.NewSignal(defaultPaletteID)

func palColor(pick func(colorScheme) style.Color) func() style.Color {
	return func() style.Color {
		p := paletteByID(activePalette.Get())
		return style.LightDark(pick(p.light), pick(p.dark))
	}
}

// pal holds the five colour names ui.Theme has no field for. Each field is a
// reactive ColorValue that follows both light/dark mode and the chosen palette.
var pal = struct {
	sidebar     func() style.Color
	popup       func() style.Color
	message     func() style.Color
	fieldBorder func() style.Color
	textFaint   func() style.Color
}{
	sidebar:     palColor(func(s colorScheme) style.Color { return s.sidebar }),
	popup:       palColor(func(s colorScheme) style.Color { return s.popup }),
	message:     palColor(func(s colorScheme) style.Color { return s.message }),
	fieldBorder: palColor(func(s colorScheme) style.Color { return s.fieldBorder }),
	textFaint:   palColor(func(s colorScheme) style.Color { return s.textFaint }),
}

const themeRadius = 8

// lokalTheme turns the system's light or dark theme into the chosen palette's
// look, keeping the desktop's text scale.
func lokalTheme(base *ui.Theme, p colorPalette) *ui.Theme {
	t := *base
	s := p.light
	if base.Dark {
		s = p.dark
	}
	t.Background = s.background
	t.Surface = s.surface
	t.SurfaceHover = s.surfaceHover
	t.SurfacePressed = s.surfacePressed
	t.Border = s.border
	t.Text = s.text
	// Menus highlight as rows hover, not in the accent.
	t.MenuHighlight, t.MenuHighlightText = s.surfaceHover, s.text
	// MyGo fills its tooltips and toasts with these, and every popup looks alike.
	t.Inverse, t.InverseText = s.popup, s.text
	t.TextMuted = s.textMuted
	t.Danger = s.danger
	t.Warning = s.warning
	t.Success = s.success
	t.Scrollbar = s.scrollbar
	t = *t.WithAccent(s.accent)
	t.AccentText = s.onAccent
	// The keyboard focus is an accent line of 2, 2 away from the control.
	t.Focus, t.FocusRingWidth, t.FocusRingOffset = s.accent, 2, 2
	t.DisabledOpacity = 0.4
	t.Font = uiFont
	t.Radius = themeRadius
	t.ScrollbarWidth = 6
	return &t
}

// tooltipLook gives MyGo's tooltips the look of the other popups. MyGo takes
// only values that stay, so an effect sets it anew as the palette or the text
// size changes.
func tooltipLook() style.Attr {
	return style.Of(style.FontSize(12*textScale.Get()), style.LineHeight(16.0/12), style.Radius(8), style.Background(pal.popup()),
		style.TextColor(style.Palette.Text), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Shadow(popupShadow))
}

// caret colors the caret of the text fields inside an element. A popover does
// not inherit it from the window, so those with fields set it again.
var caret = style.CaretColor(style.Palette.Accent)

// never is the active of what is never lit.
func never() bool { return false }

func resolveColor[V style.Color | func() style.Color](v V) style.Color {
	switch x := any(v).(type) {
	case style.Color:
		return x
	case func() style.Color:
		return x()
	}
	return style.Color{}
}

// hoverBg paints an element's background while hovered using a reactive color.
// style.Hover requires a constant color, so style.Dynamic re-applies it when
// the active palette changes.
func hoverBg(c func() style.Color) style.Attr {
	return style.Dynamic(func() style.Attr {
		return style.Hover(style.Background(c()))
	})
}

// lit paints an element's background while on holds, else while hovered.
func lit[A, H style.Color | func() style.Color](on func() bool, active A, hover H) style.Attr {
	return style.Dynamic(func() style.Attr {
		if on() {
			return style.Background(resolveColor(active))
		}
		return style.Of(style.Hover(style.Background(resolveColor(hover))), style.Pressed(style.Background(style.Palette.SurfacePressed)))
	})
}

// card is a surface box: cards in the chat, settings groups and the message box.
func card() ui.Element {
	return ui.Column().Style(style.Radius(12), style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border))
}

// popupCard is a card inside a popover or dialog.
func popupCard() ui.Element {
	return ui.Column().Style(style.Radius(12), style.Background(pal.popup), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Shadow(popupShadow))
}

// sectionLabel heads a group of settings, below a page title.
func sectionLabel(text string) ui.Element {
	return ui.Text(text).Style(textControl, style.FontWeight(600), style.TextColor(style.Palette.TextMuted))
}

// contentWidth is the reading width for the timeline and the composer.
const contentWidth = 720

// centered holds a column at most contentWidth wide in the middle of the page.
func centered(children func()) ui.Element {
	return ui.Row().Style(style.Justify(style.Center)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.MaxWidth(contentWidth)).Children(children)
	})
}

// fitWindow is the width of a popover meant to be w wide: a window too narrow
// for it gets one between the margins of 4 that MyGo keeps around popovers.
// It grows with the text it holds.
func fitWindow(w float32) func() style.Length {
	size := ui.Current().Size()
	return func() style.Length { return style.Length(min(w*textScale.Get(), size.Get().Width-8)) }
}
