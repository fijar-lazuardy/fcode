package app

import (
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// colorScheme holds one appearance (light or dark) of a colorPalette: both the
// ui.Theme tokens and the extra desktop surfaces that ui.Theme has no field for.
type colorScheme struct {
	background     style.Color
	surface        style.Color
	surfaceHover   style.Color
	surfacePressed style.Color
	border         style.Color
	text           style.Color
	textMuted      style.Color
	accent         style.Color
	accentText     style.Color // optional override; zero lets WithAccent choose
	danger         style.Color
	warning        style.Color
	success        style.Color
	scrollbar      style.Color
	inverse        style.Color
	inverseText    style.Color

	sidebar      style.Color // sidebar background
	sidebarHover style.Color
	sidebarPick  style.Color // the selected sidebar row
	card         style.Color // composer, cards, popovers
	message      style.Color // the user's message bubble
	input        style.Color // field and composer borders
	subtle       style.Color // third-level text: hints, timestamps
}

type colorPalette struct {
	id          string
	label       string
	light, dark colorScheme
}

const defaultPaletteID = "default"

// colorPalettes lists the desktop color palettes in Settings and Command
// Palette order. Default preserves the stock fcode zinc look; High Contrast
// maximizes text and surface legibility; the rest match T3's built-in palettes.
var colorPalettes = []colorPalette{
	{
		id:    defaultPaletteID,
		label: "Default",
		light: colorScheme{
			background:     style.Hex("#fcfcfc"),
			surface:        style.Hex("#ffffff"),
			surfaceHover:   style.Hex("#f4f4f5"),
			surfacePressed: style.Hex("#e4e4e7"),
			border:         style.Hex("#e4e4e7"),
			text:           style.Hex("#18181b"),
			textMuted:      style.Hex("#71717a"),
			accent:         style.Oklch(0.488, 0.217, 264),
			danger:         style.Hex("#dc2626"),
			warning:        style.Hex("#d97706"),
			success:        style.Hex("#059669"),
			scrollbar:      style.RGBA(0, 0, 0, 0.18),
			sidebar:        style.Hex("#fafafa"),
			sidebarHover:   style.Hex("#f4f4f5"),
			sidebarPick:    style.Hex("#ffffff"),
			card:           style.Hex("#ffffff"),
			message:        style.Hex("#ebebed"),
			input:          style.Hex("#d4d4d8"),
			subtle:         style.Hex("#a1a1aa"),
		},
		dark: colorScheme{
			background:     style.Hex("#000000"),
			surface:        style.Hex("#141414"),
			surfaceHover:   style.Hex("#1f1f1f"),
			surfacePressed: style.Hex("#262626"),
			border:         style.RGBA(255, 255, 255, 0.08),
			text:           style.Hex("#f5f5f5"),
			textMuted:      style.Hex("#a3a3a3"),
			accent:         style.Oklch(0.571, 0.21, 264),
			danger:         style.Hex("#f87171"),
			warning:        style.Hex("#fbbf24"),
			success:        style.Hex("#34d399"),
			scrollbar:      style.RGBA(255, 255, 255, 0.2),
			inverse:        style.Hex("#262626"),
			inverseText:    style.Hex("#f5f5f5"),
			sidebar:        style.Hex("#111111"),
			sidebarHover:   style.RGBA(255, 255, 255, 0.04),
			sidebarPick:    style.RGBA(255, 255, 255, 0.07),
			card:           style.Hex("#111111"),
			message:        style.Hex("#1e1e1e"),
			input:          style.RGBA(255, 255, 255, 0.11),
			subtle:         style.Hex("#737373"),
		},
	},
	{
		id:    "high-contrast",
		label: "High Contrast",
		light: colorScheme{
			background:     style.Hex("#ffffff"),
			surface:        style.Hex("#f3f4f8"),
			surfaceHover:   style.Hex("#e4e7ef"),
			surfacePressed: style.Hex("#d3d8e4"),
			border:         style.Hex("#8890a4"),
			text:           style.Hex("#09090b"),
			textMuted:      style.Hex("#3d4250"),
			accent:         style.Hex("#1d4ed8"),
			accentText:     style.Hex("#ffffff"),
			danger:         style.Hex("#b91c1c"),
			warning:        style.Hex("#b45309"),
			success:        style.Hex("#047857"),
			scrollbar:      style.RGBA(0, 0, 0, 0.38),
			inverse:        style.Hex("#111318"),
			inverseText:    style.Hex("#ffffff"),
			sidebar:        style.Hex("#edf0f5"),
			sidebarHover:   style.Hex("#dfe4ee"),
			sidebarPick:    style.Hex("#ffffff"),
			card:           style.Hex("#f7f8fb"),
			message:        style.Hex("#e2e7f2"),
			input:          style.Hex("#5c6478"),
			subtle:         style.Hex("#4e5566"),
		},
		dark: colorScheme{
			background:     style.Hex("#09090b"),
			surface:        style.Hex("#1c1c24"),
			surfaceHover:   style.Hex("#282834"),
			surfacePressed: style.Hex("#333342"),
			border:         style.Hex("#5a5a70"),
			text:           style.Hex("#ffffff"),
			textMuted:      style.Hex("#d4d4de"),
			accent:         style.Hex("#5ea2ff"),
			accentText:     style.Hex("#09090b"),
			danger:         style.Hex("#ff6b6b"),
			warning:        style.Hex("#fcd34d"),
			success:        style.Hex("#4ade80"),
			scrollbar:      style.RGBA(255, 255, 255, 0.42),
			inverse:        style.Hex("#f4f4f8"),
			inverseText:    style.Hex("#09090b"),
			sidebar:        style.Hex("#121218"),
			sidebarHover:   style.Hex("#20202b"),
			sidebarPick:    style.Hex("#2a2a38"),
			card:           style.Hex("#15151c"),
			message:        style.Hex("#242432"),
			input:          style.Hex("#787892"),
			subtle:         style.Hex("#a8a8ba"),
		},
	},
	{
		id:    "t3-chat",
		label: "T3 Chat",
		light: colorScheme{
			background:     style.Oklch(0.982, 0.010, 325.7),
			surface:        style.Oklch(0.972, 0.013, 321.9),
			surfaceHover:   style.Oklch(0.885, 0.042, 337.2),
			surfacePressed: style.Oklch(0.845, 0.056, 336.6),
			border:         style.Oklch(0.857, 0.083, 328.9),
			text:           style.Oklch(0.326, 0.116, 325.0),
			textMuted:      style.Oklch(0.450, 0.145, 345.0),
			accent:         style.Oklch(0.550, 0.215, 0.6),
			accentText:     style.Hex("#ffffff"),
			danger:         style.Oklch(0.459, 0.170, 3.8),
			warning:        style.Oklch(0.546, 0.143, 48.9),
			success:        style.Hex("#059669"),
			scrollbar:      style.Oklch(0.740, 0.065, 336.6),
			sidebar:        style.Oklch(0.929, 0.031, 322.6),
			sidebarHover:   style.Oklch(0.958, 0.018, 325.0),
			sidebarPick:    style.Oklch(0.988, 0.005, 325.6),
			card:           style.Oklch(0.992, 0.005, 325.6),
			message:        style.Oklch(0.920, 0.038, 332.6),
			input:          style.Oklch(0.785, 0.070, 336.6),
			subtle:         style.Oklch(0.515, 0.095, 325.0),
		},
		dark: colorScheme{
			background:     style.Oklch(0.215, 0.020, 307.5),
			surface:        style.Oklch(0.295, 0.026, 310.0),
			surfaceHover:   style.Oklch(0.355, 0.042, 308.5),
			surfacePressed: style.Oklch(0.405, 0.050, 308.5),
			border:         style.Oklch(0.380, 0.036, 314.0),
			text:           style.Oklch(0.981, 0.004, 301.4),
			textMuted:      style.Oklch(0.840, 0.035, 330.0),
			accent:         style.Oklch(0.680, 0.205, 358.0),
			accentText:     style.Oklch(0.180, 0.025, 320.0),
			danger:         style.Oklch(0.720, 0.180, 18.0),
			warning:        style.Oklch(0.837, 0.164, 84.4),
			success:        style.Hex("#34d399"),
			scrollbar:      style.Oklch(0.500, 0.035, 325.0),
			inverse:        style.Oklch(0.350, 0.035, 310.0),
			inverseText:    style.Oklch(0.981, 0.004, 301.4),
			sidebar:        style.Oklch(0.180, 0.019, 322.2),
			sidebarHover:   style.Oklch(0.245, 0.026, 322.0),
			sidebarPick:    style.Oklch(0.295, 0.034, 322.0),
			card:           style.Oklch(0.258, 0.022, 311.8),
			message:        style.Oklch(0.315, 0.032, 310.0),
			input:          style.Oklch(0.435, 0.042, 330.0),
			subtle:         style.Oklch(0.710, 0.032, 318.0),
		},
	},
	{
		id:    "grove",
		label: "Grove",
		light: colorScheme{
			background:     style.Oklch(0.972, 0.005, 157.2),
			surface:        style.Oklch(0.988, 0.004, 158.0),
			surfaceHover:   style.Oklch(0.909, 0.022, 164.6),
			surfacePressed: style.Oklch(0.865, 0.028, 165.0),
			border:         style.Oklch(0.840, 0.018, 167.3),
			text:           style.Oklch(0.222, 0.035, 329.0),
			textMuted:      style.Oklch(0.455, 0.020, 165.0),
			accent:         style.Oklch(0.500, 0.115, 158.1),
			accentText:     style.Hex("#ffffff"),
			danger:         style.Oklch(0.509, 0.209, 28.5),
			warning:        style.Oklch(0.545, 0.155, 45.4),
			success:        style.Oklch(0.480, 0.130, 155.0),
			scrollbar:      style.Oklch(0.745, 0.012, 165.0),
			sidebar:        style.Oklch(0.936, 0.015, 163.6),
			sidebarHover:   style.Oklch(0.887, 0.027, 165.0),
			sidebarPick:    style.Oklch(0.988, 0.004, 158.0),
			card:           style.Oklch(0.992, 0.003, 158.0),
			message:        style.Oklch(0.891, 0.026, 164.9),
			input:          style.Oklch(0.785, 0.022, 168.2),
			subtle:         style.Oklch(0.520, 0.018, 165.0),
		},
		dark: colorScheme{
			background:     style.Oklch(0.205, 0.018, 162.8),
			surface:        style.Oklch(0.305, 0.028, 160.5),
			surfaceHover:   style.Oklch(0.370, 0.042, 159.5),
			surfacePressed: style.Oklch(0.420, 0.050, 159.0),
			border:         style.Oklch(0.420, 0.040, 161.0),
			text:           style.Oklch(0.985, 0.006, 160.0),
			textMuted:      style.Oklch(0.770, 0.020, 165.0),
			accent:         style.Oklch(0.760, 0.133, 157.3),
			accentText:     style.Oklch(0.180, 0.025, 162.0),
			danger:         style.Oklch(0.704, 0.188, 22.2),
			warning:        style.Oklch(0.829, 0.171, 81.0),
			success:        style.Oklch(0.796, 0.133, 157.3),
			scrollbar:      style.Oklch(0.580, 0.015, 165.0),
			inverse:        style.Oklch(0.360, 0.030, 161.0),
			inverseText:    style.Oklch(0.985, 0.006, 160.0),
			sidebar:        style.Oklch(0.248, 0.024, 161.5),
			sidebarHover:   style.Oklch(0.315, 0.036, 160.0),
			sidebarPick:    style.Oklch(0.365, 0.048, 159.0),
			card:           style.Oklch(0.262, 0.022, 162.5),
			message:        style.Oklch(0.345, 0.045, 159.5),
			input:          style.Oklch(0.480, 0.048, 160.9),
			subtle:         style.Oklch(0.690, 0.018, 168.0),
		},
	},
	{
		id:    "ocean",
		label: "Ocean",
		light: colorScheme{
			background:     style.Oklch(0.974, 0.003, 241.6),
			surface:        style.Oklch(0.990, 0.002, 242.0),
			surfaceHover:   style.Oklch(0.913, 0.019, 241.8),
			surfacePressed: style.Oklch(0.865, 0.025, 242.0),
			border:         style.Oklch(0.840, 0.018, 252.4),
			text:           style.Oklch(0.222, 0.035, 260.0),
			textMuted:      style.Oklch(0.455, 0.025, 250.0),
			accent:         style.Oklch(0.510, 0.125, 247.0),
			accentText:     style.Hex("#ffffff"),
			danger:         style.Oklch(0.509, 0.209, 28.5),
			warning:        style.Oklch(0.547, 0.156, 45.4),
			success:        style.Hex("#059669"),
			scrollbar:      style.Oklch(0.745, 0.012, 250.0),
			sidebar:        style.Oklch(0.939, 0.012, 241.7),
			sidebarHover:   style.Oklch(0.891, 0.025, 241.9),
			sidebarPick:    style.Oklch(0.990, 0.002, 242.0),
			card:           style.Oklch(0.994, 0.002, 242.0),
			message:        style.Oklch(0.895, 0.023, 241.9),
			input:          style.Oklch(0.785, 0.024, 252.6),
			subtle:         style.Oklch(0.520, 0.022, 250.0),
		},
		dark: colorScheme{
			background:     style.Oklch(0.200, 0.022, 250.6),
			surface:        style.Oklch(0.295, 0.032, 246.0),
			surfaceHover:   style.Oklch(0.360, 0.044, 244.5),
			surfacePressed: style.Oklch(0.410, 0.052, 243.8),
			border:         style.Oklch(0.410, 0.038, 245.4),
			text:           style.Oklch(0.985, 0.006, 250.0),
			textMuted:      style.Oklch(0.765, 0.022, 250.0),
			accent:         style.Oklch(0.745, 0.118, 241.5),
			accentText:     style.Oklch(0.180, 0.025, 250.0),
			danger:         style.Oklch(0.702, 0.189, 22.2),
			warning:        style.Oklch(0.829, 0.171, 81.0),
			success:        style.Hex("#34d399"),
			scrollbar:      style.Oklch(0.575, 0.018, 255.0),
			inverse:        style.Oklch(0.350, 0.034, 246.0),
			inverseText:    style.Oklch(0.985, 0.006, 250.0),
			sidebar:        style.Oklch(0.242, 0.027, 248.0),
			sidebarHover:   style.Oklch(0.308, 0.038, 245.5),
			sidebarPick:    style.Oklch(0.360, 0.048, 244.0),
			card:           style.Oklch(0.255, 0.025, 249.5),
			message:        style.Oklch(0.340, 0.046, 244.5),
			input:          style.Oklch(0.475, 0.044, 244.8),
			subtle:         style.Oklch(0.685, 0.020, 255.0),
		},
	},
	{
		id:    "ember",
		label: "Ember",
		light: colorScheme{
			background:     style.Oklch(0.977, 0.003, 60.7),
			surface:        style.Oklch(0.992, 0.002, 55.0),
			surfaceHover:   style.Oklch(0.917, 0.018, 49.6),
			surfacePressed: style.Oklch(0.870, 0.025, 48.5),
			border:         style.Oklch(0.842, 0.018, 39.4),
			text:           style.Oklch(0.222, 0.030, 35.0),
			textMuted:      style.Oklch(0.455, 0.022, 40.0),
			accent:         style.Oklch(0.525, 0.135, 44.7),
			accentText:     style.Hex("#ffffff"),
			danger:         style.Oklch(0.509, 0.209, 28.5),
			warning:        style.Oklch(0.549, 0.156, 45.4),
			success:        style.Hex("#059669"),
			scrollbar:      style.Oklch(0.745, 0.012, 42.0),
			sidebar:        style.Oklch(0.942, 0.012, 50.8),
			sidebarHover:   style.Oklch(0.895, 0.024, 49.1),
			sidebarPick:    style.Oklch(0.992, 0.002, 55.0),
			card:           style.Oklch(0.994, 0.002, 55.0),
			message:        style.Oklch(0.899, 0.023, 49.2),
			input:          style.Oklch(0.785, 0.022, 38.7),
			subtle:         style.Oklch(0.520, 0.020, 40.0),
		},
		dark: colorScheme{
			background:     style.Oklch(0.205, 0.018, 42.0),
			surface:        style.Oklch(0.300, 0.030, 48.0),
			surfaceHover:   style.Oklch(0.365, 0.044, 49.5),
			surfacePressed: style.Oklch(0.415, 0.052, 50.2),
			border:         style.Oklch(0.415, 0.038, 48.8),
			text:           style.Oklch(0.985, 0.006, 55.0),
			textMuted:      style.Oklch(0.770, 0.020, 48.0),
			accent:         style.Oklch(0.755, 0.128, 52.1),
			accentText:     style.Oklch(0.180, 0.025, 42.0),
			danger:         style.Oklch(0.702, 0.189, 22.2),
			warning:        style.Oklch(0.829, 0.171, 81.0),
			success:        style.Hex("#34d399"),
			scrollbar:      style.Oklch(0.580, 0.016, 42.0),
			inverse:        style.Oklch(0.355, 0.032, 48.0),
			inverseText:    style.Oklch(0.985, 0.006, 55.0),
			sidebar:        style.Oklch(0.246, 0.024, 45.0),
			sidebarHover:   style.Oklch(0.312, 0.036, 48.5),
			sidebarPick:    style.Oklch(0.365, 0.048, 50.0),
			card:           style.Oklch(0.260, 0.022, 43.5),
			message:        style.Oklch(0.345, 0.048, 50.0),
			input:          style.Oklch(0.480, 0.044, 49.4),
			subtle:         style.Oklch(0.690, 0.018, 42.0),
		},
	},
	{
		id:    "iris",
		label: "Iris",
		light: colorScheme{
			background:     style.Oklch(0.977, 0.004, 303.2),
			surface:        style.Oklch(0.992, 0.003, 303.0),
			surfaceHover:   style.Oklch(0.915, 0.023, 300.0),
			surfacePressed: style.Oklch(0.868, 0.030, 299.5),
			border:         style.Oklch(0.842, 0.022, 303.9),
			text:           style.Oklch(0.222, 0.035, 305.0),
			textMuted:      style.Oklch(0.455, 0.028, 305.0),
			accent:         style.Oklch(0.505, 0.160, 294.2),
			accentText:     style.Hex("#ffffff"),
			danger:         style.Oklch(0.509, 0.209, 28.5),
			warning:        style.Oklch(0.549, 0.156, 45.4),
			success:        style.Hex("#059669"),
			scrollbar:      style.Oklch(0.745, 0.014, 305.0),
			sidebar:        style.Oklch(0.941, 0.015, 300.5),
			sidebarHover:   style.Oklch(0.893, 0.030, 299.7),
			sidebarPick:    style.Oklch(0.992, 0.003, 303.0),
			card:           style.Oklch(0.994, 0.003, 303.0),
			message:        style.Oklch(0.897, 0.029, 299.8),
			input:          style.Oklch(0.785, 0.028, 303.7),
			subtle:         style.Oklch(0.520, 0.025, 305.0),
		},
		dark: colorScheme{
			background:     style.Oklch(0.200, 0.028, 293.7),
			surface:        style.Oklch(0.292, 0.044, 294.2),
			surfaceHover:   style.Oklch(0.352, 0.060, 294.2),
			surfacePressed: style.Oklch(0.402, 0.070, 294.2),
			border:         style.Oklch(0.405, 0.056, 295.9),
			text:           style.Oklch(0.985, 0.006, 300.0),
			textMuted:      style.Oklch(0.765, 0.026, 300.0),
			accent:         style.Oklch(0.720, 0.155, 293.9),
			accentText:     style.Oklch(0.170, 0.028, 294.0),
			danger:         style.Oklch(0.702, 0.189, 22.2),
			warning:        style.Oklch(0.829, 0.171, 81.0),
			success:        style.Hex("#34d399"),
			scrollbar:      style.Oklch(0.575, 0.022, 302.0),
			inverse:        style.Oklch(0.345, 0.048, 294.2),
			inverseText:    style.Oklch(0.985, 0.006, 300.0),
			sidebar:        style.Oklch(0.242, 0.038, 294.1),
			sidebarHover:   style.Oklch(0.305, 0.052, 294.2),
			sidebarPick:    style.Oklch(0.355, 0.066, 294.2),
			card:           style.Oklch(0.255, 0.034, 294.8),
			message:        style.Oklch(0.338, 0.062, 294.2),
			input:          style.Oklch(0.468, 0.064, 296.3),
			subtle:         style.Oklch(0.685, 0.024, 302.0),
		},
	},
}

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

// pal holds the desktop tokens that ui.Theme has no field for. Each field is a
// reactive ColorValue that follows both light/dark mode and the chosen palette.
var pal = struct {
	sidebar      func() style.Color
	sidebarHover func() style.Color
	sidebarPick  func() style.Color
	card         func() style.Color
	message      func() style.Color
	input        func() style.Color
	subtle       func() style.Color
}{
	sidebar:      palColor(func(s colorScheme) style.Color { return s.sidebar }),
	sidebarHover: palColor(func(s colorScheme) style.Color { return s.sidebarHover }),
	sidebarPick:  palColor(func(s colorScheme) style.Color { return s.sidebarPick }),
	card:         palColor(func(s colorScheme) style.Color { return s.card }),
	message:      palColor(func(s colorScheme) style.Color { return s.message }),
	input:        palColor(func(s colorScheme) style.Color { return s.input }),
	subtle:       palColor(func(s colorScheme) style.Color { return s.subtle }),
}

const themeRadius = 8

// fcodeTheme turns the system's light or dark theme into the chosen palette's
// look, keeping the desktop's text scale.
func fcodeTheme(base *ui.Theme, p colorPalette) *ui.Theme {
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
	t.TextMuted = s.textMuted
	t.Danger = s.danger
	t.Warning = s.warning
	t.Success = s.success
	t.Scrollbar = s.scrollbar
	if s.inverse.IsSet() {
		t.Inverse, t.InverseText = s.inverse, s.inverseText
	}
	t = *t.WithAccent(s.accent)
	if s.accentText.IsSet() {
		t.AccentText = s.accentText
	}
	t.Radius = themeRadius
	t.ScrollbarWidth = 6
	return &t
}

// ghostRow is a full-width sidebar action: icon and label, a background only
// on hover or while active, which it follows.
func ghostRow[V ui.StringValue](icon *ui.SVG, label V, active func() bool) ui.Element {
	fg := func() style.Color {
		if active() {
			return style.Palette.Text
		}
		return style.Palette.TextMuted
	}
	return ui.ButtonBase().Label(label).
		Style(style.Padding(6, 10), style.Radius(themeRadius), style.Gap(8), style.Align(style.Center), style.Justify(style.Start), lit(active, pal.sidebarPick, pal.sidebarHover)).
		Children(func() {
			ui.Icon(icon).Style(style.FontSize(15), style.TextColor(fg))
			ui.Text(label).Style(style.TextColor(fg))
		})
}

// caret colors the caret of the text fields inside an element. A popover does
// not inherit it from the window, so those with fields set it again.
var caret = style.CaretColor(style.Palette.Accent)

// never is ghostRow's active for a row that is never lit.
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
		return style.Hover(style.Background(resolveColor(hover)))
	})
}

// card is a raised box: composer, approval and settings groups.
func card() ui.Element {
	return ui.Column().Style(style.Radius(12), style.Background(pal.card), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Shadow(style.BoxShadow{Y: 1, Blur: 2, Color: style.RGBA(0, 0, 0, 0.05)}))
}

// sectionLabel heads a group of settings, below a page title.
func sectionLabel(text string) ui.Element {
	return ui.Text(text).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(style.Palette.TextMuted))
}

// contentWidth is T3's reading width for the timeline and the composer.
const contentWidth = 780

// centered holds a column at most contentWidth wide in the middle of the page.
func centered(children func()) ui.Element {
	return ui.Row().Style(style.Justify(style.Center)).Children(func() {
		ui.Column().Style(style.Grow(1), style.MinWidth(0), style.MaxWidth(contentWidth)).Children(children)
	})
}

// fitWindow is the width of a popover meant to be w wide: a window too narrow
// for it gets one between the margins of 4 that MyGo keeps around popovers.
func fitWindow(w float32) func() style.Length {
	size := ui.Current().Size()
	return func() style.Length { return style.Length(min(w, size.Get().Width-8)) }
}

// segmented is ui.Segmented on a zinc track, so the white chosen segment
// stands out from it as T3's tabs do. Segments that do not fit go on a next line.
func segmented(selected *ui.Signal[int], labels ...string) *ui.ChoiceElement {
	s := ui.Segmented(selected, labels...)
	s.Style(style.Wrap(true), style.Shrink(1), style.Dynamic(func() style.Attr {
		if ui.Current().Theme().Dark {
			return style.Attr{}
		}
		return style.Background(style.Palette.SurfaceHover)
	}))
	for i := range labels {
		s.Choice(i).Style(style.Padding(4, 8))
	}
	return s
}

// iconButton is a quiet square button showing only an icon.
func iconButton[V ui.StringValue](icon *ui.SVG, label V) ui.Element {
	return toggleIconButton(icon, label, never)
}

// toggleIconButton is a quiet icon button that stays lit while active.
func toggleIconButton[V ui.StringValue](icon *ui.SVG, label V, active func() bool) ui.Element {
	return ui.ButtonBase().Label(label).Tooltip(label).
		Style(style.Padding(6), style.Radius(8), lit(active, style.Palette.SurfacePressed, style.Palette.SurfacePressed)).
		Children(func() {
			ui.Icon(icon).Style(style.FontSize(16), style.TextColor(func() style.Color {
				if active() {
					return style.Palette.Text
				}
				return style.Palette.TextMuted
			}))
		})
}

// roundButton is the composer's send or stop button.
func roundButton(icon *ui.SVG, label string, enabled, busy func() bool) ui.Element {
	pick := func(on, off style.Color) func() style.Color {
		return func() style.Color {
			if enabled() {
				return on
			}
			return off
		}
	}
	return ui.ButtonBase().Label(label).Tooltip(label).Disabled(func() bool { return !enabled() }).
		Style(style.Width(32), style.Height(32), style.Radius(999), style.Align(style.Center), style.Justify(style.Center),
			style.Background(pick(style.Palette.Text, style.Palette.SurfacePressed))).
		Children(func() {
			ui.Show(busy, func() { ui.Spinner() }, func() {
				ui.Icon(icon).Style(style.FontSize(16), style.TextColor(pick(style.Palette.Background, style.Palette.TextMuted)))
			})
		})
}

// keepFocus gives the focus back to one of els once busy ends, as disabling
// takes it away. Call what it returns before busy begins.
func keepFocus(busy func() bool, els ...ui.Element) func() {
	held := -1
	ui.Watch(busy, func(on, _ bool) {
		if !on && held >= 0 {
			els[held].Focus()
			held = -1
		}
	})
	return func() {
		held = slices.IndexFunc(els, ui.Element.Focused)
	}
}

// dangerButton is the button that goes through with what cannot be undone.
func dangerButton(label string) ui.Element {
	red, hover, pressed := style.Hex("#dc2626"), style.Hex("#b91c1c"), style.Hex("#991b1b")
	return ui.Button(label).Style(style.TextColor(style.Hex("#ffffff")), style.Background(red), style.BorderColor(red),
		style.Hover(style.Background(hover)), style.Pressed(style.Background(pressed)))
}
