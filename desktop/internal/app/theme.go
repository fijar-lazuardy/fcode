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
	card         style.Color // composer, cards, popovers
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
// maximizes text and surface legibility; then come T3's built-in palettes and
// well-known editor schemes.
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
			textMuted:      style.Hex("#62626b"),
			accent:         style.Oklch(0.488, 0.217, 264),
			danger:         style.Hex("#dc2626"),
			warning:        style.Hex("#d97706"),
			success:        style.Hex("#059669"),
			scrollbar:      style.RGBA(0, 0, 0, 0.18),
			sidebar:        style.Hex("#fafafa"),
			sidebarHover:   style.Hex("#f4f4f5"),
			card:           style.Hex("#ffffff"),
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
			card:           style.Hex("#111111"),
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
			card:           style.Hex("#f7f8fb"),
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
			card:           style.Hex("#15151c"),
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
			card:           style.Oklch(0.992, 0.005, 325.6),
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
			card:           style.Oklch(0.258, 0.022, 311.8),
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
			card:           style.Oklch(0.992, 0.003, 158.0),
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
			card:           style.Oklch(0.262, 0.022, 162.5),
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
			card:           style.Oklch(0.994, 0.002, 242.0),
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
			card:           style.Oklch(0.255, 0.025, 249.5),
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
			card:           style.Oklch(0.994, 0.002, 55.0),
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
			card:           style.Oklch(0.260, 0.022, 43.5),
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
			card:           style.Oklch(0.994, 0.003, 303.0),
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
			card:           style.Oklch(0.255, 0.034, 294.8),
			input:          style.Oklch(0.468, 0.064, 296.3),
			subtle:         style.Oklch(0.685, 0.024, 302.0),
		},
	},
	{
		id:    "dracula",
		label: "Dracula",
		light: colorScheme{
			background:     style.Hex("#fffbeb"),
			surface:        style.Hex("#fffdf5"),
			surfaceHover:   style.Hex("#f0ecdb"),
			surfacePressed: style.Hex("#e3dfcc"),
			border:         style.Hex("#dedac8"),
			text:           style.Hex("#1f1f1f"),
			textMuted:      style.Hex("#5a553d"),
			accent:         style.Hex("#644ac9"),
			accentText:     style.Hex("#ffffff"),
			danger:         style.Hex("#c0342a"),
			warning:        style.Hex("#9a4712"),
			success:        style.Hex("#14710a"),
			scrollbar:      style.RGBA(0, 0, 0, 0.22),
			sidebar:        style.Hex("#f3efdd"),
			sidebarHover:   style.Hex("#eae6d3"),
			card:           style.Hex("#fffdf5"),
			input:          style.Hex("#c7c3b0"),
			subtle:         style.Hex("#6c664b"),
		},
		dark: colorScheme{
			background:     style.Hex("#282a36"),
			surface:        style.Hex("#343746"),
			surfaceHover:   style.Hex("#3d4052"),
			surfacePressed: style.Hex("#44475a"),
			border:         style.Hex("#44475a"),
			text:           style.Hex("#f8f8f2"),
			textMuted:      style.Hex("#c3c6da"),
			accent:         style.Hex("#bd93f9"),
			accentText:     style.Hex("#282a36"),
			danger:         style.Hex("#ff6e6e"),
			warning:        style.Hex("#ffb86c"),
			success:        style.Hex("#50fa7b"),
			scrollbar:      style.RGBA(255, 255, 255, 0.22),
			sidebar:        style.Hex("#21222c"),
			sidebarHover:   style.Hex("#2c2e3c"),
			card:           style.Hex("#2f3140"),
			input:          style.Hex("#565a73"),
			subtle:         style.Hex("#939ac0"),
		},
	},
	{
		id:    "nord",
		label: "Nord",
		light: colorScheme{
			background:     style.Hex("#eceff4"),
			surface:        style.Hex("#f8f9fb"),
			surfaceHover:   style.Hex("#e0e5ed"),
			surfacePressed: style.Hex("#d8dee9"),
			border:         style.Hex("#d8dee9"),
			text:           style.Hex("#2e3440"),
			textMuted:      style.Hex("#4c566a"),
			accent:         style.Hex("#4a6a94"),
			accentText:     style.Hex("#ffffff"),
			danger:         style.Hex("#a53e48"),
			warning:        style.Hex("#85601a"),
			success:        style.Hex("#4a6b35"),
			scrollbar:      style.RGBA(0, 0, 0, 0.22),
			sidebar:        style.Hex("#e5e9f0"),
			sidebarHover:   style.Hex("#dce2ec"),
			card:           style.Hex("#f8f9fb"),
			input:          style.Hex("#bcc5d4"),
			subtle:         style.Hex("#5b6579"),
		},
		dark: colorScheme{
			background:     style.Hex("#2e3440"),
			surface:        style.Hex("#3b4252"),
			surfaceHover:   style.Hex("#434c5e"),
			surfacePressed: style.Hex("#4c566a"),
			border:         style.Hex("#434c5e"),
			text:           style.Hex("#eceff4"),
			textMuted:      style.Hex("#cbd2de"),
			accent:         style.Hex("#88c0d0"),
			accentText:     style.Hex("#2e3440"),
			danger:         style.Hex("#e08a92"),
			warning:        style.Hex("#ebcb8b"),
			success:        style.Hex("#a3be8c"),
			scrollbar:      style.RGBA(255, 255, 255, 0.22),
			sidebar:        style.Hex("#292e39"),
			sidebarHover:   style.Hex("#343a47"),
			card:           style.Hex("#353c4a"),
			input:          style.Hex("#4c566a"),
			subtle:         style.Hex("#a3adc0"),
		},
	},
	{
		id:    "catppuccin",
		label: "Catppuccin",
		light: colorScheme{
			background:     style.Hex("#eff1f5"),
			surface:        style.Hex("#ffffff"),
			surfaceHover:   style.Hex("#e6e9ef"),
			surfacePressed: style.Hex("#ccd0da"),
			border:         style.Hex("#ccd0da"),
			text:           style.Hex("#454862"),
			textMuted:      style.Hex("#585b72"),
			accent:         style.Hex("#8839ef"),
			accentText:     style.Hex("#ffffff"),
			danger:         style.Hex("#c00f35"),
			warning:        style.Hex("#a94a08"),
			success:        style.Hex("#2f7a1f"),
			scrollbar:      style.RGBA(0, 0, 0, 0.22),
			sidebar:        style.Hex("#e6e9ef"),
			sidebarHover:   style.Hex("#dce0e8"),
			card:           style.Hex("#f9fafc"),
			input:          style.Hex("#bcc0cc"),
			subtle:         style.Hex("#6c6f85"),
		},
		dark: colorScheme{
			background:     style.Hex("#1e1e2e"),
			surface:        style.Hex("#313244"),
			surfaceHover:   style.Hex("#3b3c52"),
			surfacePressed: style.Hex("#45475a"),
			border:         style.Hex("#36374a"),
			text:           style.Hex("#cdd6f4"),
			textMuted:      style.Hex("#b4bcd8"),
			accent:         style.Hex("#cba6f7"),
			accentText:     style.Hex("#1e1e2e"),
			danger:         style.Hex("#f38ba8"),
			warning:        style.Hex("#fab387"),
			success:        style.Hex("#a6e3a1"),
			scrollbar:      style.RGBA(255, 255, 255, 0.22),
			sidebar:        style.Hex("#181825"),
			sidebarHover:   style.Hex("#26263a"),
			card:           style.Hex("#27273a"),
			input:          style.Hex("#45475a"),
			subtle:         style.Hex("#8f94ad"),
		},
	},
	{
		id:    "tokyo-night",
		label: "Tokyo Night",
		light: colorScheme{
			background:     style.Hex("#e1e2e7"),
			surface:        style.Hex("#eeeff3"),
			surfaceHover:   style.Hex("#d5d7e0"),
			surfacePressed: style.Hex("#c6cada"),
			border:         style.Hex("#c8cbd9"),
			text:           style.Hex("#23336b"),
			textMuted:      style.Hex("#444d73"),
			accent:         style.Hex("#2458b8"),
			accentText:     style.Hex("#ffffff"),
			danger:         style.Hex("#b31d4c"),
			warning:        style.Hex("#7a5a2a"),
			success:        style.Hex("#46602c"),
			scrollbar:      style.RGBA(0, 0, 0, 0.22),
			sidebar:        style.Hex("#d6d8df"),
			sidebarHover:   style.Hex("#cdd0da"),
			card:           style.Hex("#eceef3"),
			input:          style.Hex("#b3b8cc"),
			subtle:         style.Hex("#5a6390"),
		},
		dark: colorScheme{
			background:     style.Hex("#1a1b26"),
			surface:        style.Hex("#24283b"),
			surfaceHover:   style.Hex("#292e42"),
			surfacePressed: style.Hex("#343a55"),
			border:         style.Hex("#2c3147"),
			text:           style.Hex("#c0caf5"),
			textMuted:      style.Hex("#9aa5ce"),
			accent:         style.Hex("#7aa2f7"),
			accentText:     style.Hex("#16161e"),
			danger:         style.Hex("#f7768e"),
			warning:        style.Hex("#e0af68"),
			success:        style.Hex("#9ece6a"),
			scrollbar:      style.RGBA(255, 255, 255, 0.22),
			sidebar:        style.Hex("#16161e"),
			sidebarHover:   style.Hex("#1f2130"),
			card:           style.Hex("#1f2233"),
			input:          style.Hex("#3b4261"),
			subtle:         style.Hex("#7a83ad"),
		},
	},
	{
		id:    "gruvbox",
		label: "Gruvbox",
		light: colorScheme{
			background:     style.Hex("#fbf1c7"),
			surface:        style.Hex("#f9f5d7"),
			surfaceHover:   style.Hex("#ebdbb2"),
			surfacePressed: style.Hex("#d5c4a1"),
			border:         style.Hex("#e0cfa3"),
			text:           style.Hex("#32302f"),
			textMuted:      style.Hex("#5a504a"),
			accent:         style.Hex("#9d3a03"),
			accentText:     style.Hex("#fbf1c7"),
			danger:         style.Hex("#9d0006"),
			warning:        style.Hex("#8a5a0a"),
			success:        style.Hex("#6a6500"),
			scrollbar:      style.RGBA(0, 0, 0, 0.22),
			sidebar:        style.Hex("#f2e5bc"),
			sidebarHover:   style.Hex("#ebdbb2"),
			card:           style.Hex("#f9f5d7"),
			input:          style.Hex("#c9b890"),
			subtle:         style.Hex("#6f635a"),
		},
		dark: colorScheme{
			background:     style.Hex("#282828"),
			surface:        style.Hex("#3c3836"),
			surfaceHover:   style.Hex("#46413e"),
			surfacePressed: style.Hex("#504945"),
			border:         style.Hex("#45403d"),
			text:           style.Hex("#ebdbb2"),
			textMuted:      style.Hex("#c2b59b"),
			accent:         style.Hex("#fabd2f"),
			accentText:     style.Hex("#282828"),
			danger:         style.Hex("#ff6a55"),
			warning:        style.Hex("#fe8019"),
			success:        style.Hex("#b8bb26"),
			scrollbar:      style.RGBA(255, 255, 255, 0.22),
			sidebar:        style.Hex("#1f2122"),
			sidebarHover:   style.Hex("#32302f"),
			card:           style.Hex("#32302f"),
			input:          style.Hex("#504945"),
			subtle:         style.Hex("#a89984"),
		},
	},
	{
		id:    "rose-pine",
		label: "Rosé Pine",
		light: colorScheme{
			background:     style.Hex("#faf4ed"),
			surface:        style.Hex("#fffaf3"),
			surfaceHover:   style.Hex("#f2e9e1"),
			surfacePressed: style.Hex("#dfdad9"),
			border:         style.Hex("#dfdad9"),
			text:           style.Hex("#45406a"),
			textMuted:      style.Hex("#605b7e"),
			accent:         style.Hex("#286983"),
			accentText:     style.Hex("#ffffff"),
			danger:         style.Hex("#a24a63"),
			warning:        style.Hex("#8f5a14"),
			success:        style.Hex("#3a6e76"),
			scrollbar:      style.RGBA(0, 0, 0, 0.22),
			sidebar:        style.Hex("#f2e9e1"),
			sidebarHover:   style.Hex("#ebe1da"),
			card:           style.Hex("#fffaf3"),
			input:          style.Hex("#cbc7ca"),
			subtle:         style.Hex("#6e6a8a"),
		},
		dark: colorScheme{
			background:     style.Hex("#191724"),
			surface:        style.Hex("#26233a"),
			surfaceHover:   style.Hex("#2f2c45"),
			surfacePressed: style.Hex("#403d52"),
			border:         style.Hex("#302d46"),
			text:           style.Hex("#e0def4"),
			textMuted:      style.Hex("#aaa6c4"),
			accent:         style.Hex("#ebbcba"),
			accentText:     style.Hex("#191724"),
			danger:         style.Hex("#eb6f92"),
			warning:        style.Hex("#f6c177"),
			success:        style.Hex("#9ccfd8"),
			scrollbar:      style.RGBA(255, 255, 255, 0.22),
			sidebar:        style.Hex("#13111c"),
			sidebarHover:   style.Hex("#1f1d2e"),
			card:           style.Hex("#1f1d2e"),
			input:          style.Hex("#403d52"),
			subtle:         style.Hex("#908caa"),
		},
	},
	{
		id:    "solarized",
		label: "Solarized",
		light: colorScheme{
			background:     style.Hex("#fdf6e3"),
			surface:        style.Hex("#fffbef"),
			surfaceHover:   style.Hex("#eee8d5"),
			surfacePressed: style.Hex("#ddd6c1"),
			border:         style.Hex("#e4ddc6"),
			text:           style.Hex("#073642"),
			textMuted:      style.Hex("#49626a"),
			accent:         style.Hex("#1b6ca8"),
			accentText:     style.Hex("#ffffff"),
			danger:         style.Hex("#bd2a27"),
			warning:        style.Hex("#876500"),
			success:        style.Hex("#586a00"),
			scrollbar:      style.RGBA(0, 0, 0, 0.22),
			sidebar:        style.Hex("#eee8d5"),
			sidebarHover:   style.Hex("#e6dfca"),
			card:           style.Hex("#fffbef"),
			input:          style.Hex("#cbc4ad"),
			subtle:         style.Hex("#5f747c"),
		},
		dark: colorScheme{
			background:     style.Hex("#002b36"),
			surface:        style.Hex("#073642"),
			surfaceHover:   style.Hex("#0a414f"),
			surfacePressed: style.Hex("#16495a"),
			border:         style.Hex("#10434f"),
			text:           style.Hex("#eee8d5"),
			textMuted:      style.Hex("#aab8b8"),
			accent:         style.Hex("#2aa198"),
			accentText:     style.Hex("#002b36"),
			danger:         style.Hex("#f5716d"),
			warning:        style.Hex("#c99a0c"),
			success:        style.Hex("#93a800"),
			scrollbar:      style.RGBA(255, 255, 255, 0.22),
			sidebar:        style.Hex("#00222b"),
			sidebarHover:   style.Hex("#05313d"),
			card:           style.Hex("#063340"),
			input:          style.Hex("#1f5261"),
			subtle:         style.Hex("#839496"),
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

// tinted washes a surface in the palette's accent, for the selected row and
// the user's bubble. The dark needs more of it to show the same step.
func (p colorPalette) tinted(dark bool, base func(colorScheme) style.Color) style.Color {
	s, t := p.light, float32(0.12)
	if dark {
		s, t = p.dark, 0.2
	}
	return base(s).Mix(s.accent, t)
}

func sidebarSurface(s colorScheme) style.Color { return s.sidebar }

func pageSurface(s colorScheme) style.Color { return s.background }

func tintColor(base func(colorScheme) style.Color) func() style.Color {
	return func() style.Color {
		p := paletteByID(activePalette.Get())
		return style.LightDark(p.tinted(false, base), p.tinted(true, base))
	}
}

// pillColors are a status pill's word and ground, the word drawn toward the
// text color so that it reads on its own tint.
func pillColors(th *ui.Theme, c style.Color) (fg, bg style.Color) {
	c = th.Resolve(c)
	return c.Mix(th.Text, 0.2), c.Alpha(0.14)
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
	sidebarPick:  tintColor(sidebarSurface),
	card:         palColor(func(s colorScheme) style.Color { return s.card }),
	message:      tintColor(pageSurface),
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
			ui.Icon(icon).Style(fontSize(15), style.TextColor(fg))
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
	return ui.Text(text).Style(fontSize(13), style.FontWeight(600), style.TextColor(style.Palette.TextMuted))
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
// It grows with the text it holds.
func fitWindow(w float32) func() style.Length {
	size := ui.Current().Size()
	return func() style.Length { return style.Length(min(w*textScale.Get(), size.Get().Width-8)) }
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
			ui.Icon(icon).Style(fontSize(16), style.TextColor(func() style.Color {
				if active() {
					return style.Palette.Text
				}
				return style.Palette.TextMuted
			}))
		})
}

// roundButton is the composer's send or stop button, filled with fill while it
// can be pressed and quiet otherwise.
func roundButton(icon *ui.SVG, label string, fill, ink style.Color, enabled, busy func() bool) ui.Element {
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
			style.Background(pick(fill, style.Palette.SurfacePressed))).
		Children(func() {
			ui.Show(busy, func() { ui.Spinner() }, func() {
				ui.Icon(icon).Style(fontSize(16), style.TextColor(pick(ink, style.Palette.TextMuted)))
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
