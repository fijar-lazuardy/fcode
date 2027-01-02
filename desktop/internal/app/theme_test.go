package app

import (
	"image/color"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func srgbLuminance(c style.Color) float64 {
	ch := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(c.R) + 0.7152*ch(c.G) + 0.0722*ch(c.B)
}

func contrastRatio(fg, bg style.Color) float64 {
	bg = bg.SRGB()
	fg = fg.SRGB().Over(bg)
	l1, l2 := srgbLuminance(fg), srgbLuminance(bg)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

func TestColorPaletteContrast(t *testing.T) {
	for _, p := range colorPalettes {
		for _, mode := range []struct {
			name   string
			dark   bool
			base   *ui.Theme
			scheme colorScheme
		}{
			{"light", false, ui.LightTheme(), p.light},
			{"dark", true, ui.DarkTheme(), p.dark},
		} {
			t.Run(p.id+"/"+mode.name, func(t *testing.T) {
				s := mode.scheme
				check := func(what string, fg, bg style.Color, minRatio float64) {
					t.Helper()
					if got := contrastRatio(fg, bg); got < minRatio {
						t.Errorf("%s contrast %.2f < %.2f (fg=%+v bg=%+v)", what, got, minRatio, fg.SRGB(), bg.SRGB())
					}
				}
				textFloor := 7.0
				if p.id == defaultPaletteID || (p.id == "dracula" && mode.dark) {
					textFloor = 4.5
				}
				for name, c := range map[string]style.Color{"background": s.background, "sidebar": s.sidebar, "popup": s.popup, "surface": s.surface} {
					check("text/"+name, s.text, c, textFloor)
				}
				for name, c := range map[string]style.Color{"hover": s.surfaceHover, "pressed": s.surfacePressed, "message": s.message} {
					check("text/"+name, s.text, c, 4.5)
				}
				for name, c := range map[string]style.Color{
					"background": s.background, "sidebar": s.sidebar, "popup": s.popup, "surface": s.surface,
					"hover": s.surfaceHover, "pressed": s.surfacePressed, "message": s.message,
				} {
					check("muted/"+name, s.textMuted, c, 4.5)
				}
				for name, c := range map[string]style.Color{"background": s.background, "sidebar": s.sidebar, "popup": s.popup} {
					check("faint/"+name, s.textFaint, c, 4.5)
				}
				check("faint/surface", s.textFaint, s.surface, 4.2)
				for name, c := range map[string]style.Color{"hover": s.surfaceHover, "pressed": s.surfacePressed} {
					check("faint/"+name, s.textFaint, c, 3)
				}
				check("onAccent/accent", s.onAccent, s.accent, 4.5)
				check("background/danger", s.background, s.danger, 4.5)
				for name, c := range map[string]style.Color{"accent": s.accent, "success": s.success, "warning": s.warning, "danger": s.danger} {
					check(name+"/surface", c, s.surface, 3.5)
				}
				for name, c := range map[string]style.Color{"background": s.background, "sidebar": s.sidebar, "popup": s.popup, "surface": s.surface} {
					check("hover/"+name, s.surfaceHover, c, 1.04)
				}
				check("pressed/hover", s.surfacePressed, s.surfaceHover, 1.04)

				if p.id == "high-contrast" {
					check("faint/surface AAA", s.textFaint, s.surface, 7.0)
					check("muted/surface AAA", s.textMuted, s.surface, 7.0)
					check("border/background", s.border, s.background, 2.5)
					check("fieldBorder/surface", s.fieldBorder, s.surface, 3.0)
				}
			})
		}
	}
}

func schemeColours(s colorScheme) map[string]style.Color {
	return map[string]style.Color{
		"background": s.background, "sidebar": s.sidebar, "popup": s.popup,
		"surface": s.surface, "surface-hover": s.surfaceHover, "surface-pressed": s.surfacePressed,
		"message": s.message, "border": s.border, "field-border": s.fieldBorder,
		"text": s.text, "text-muted": s.textMuted, "text-faint": s.textFaint,
		"accent": s.accent, "on-accent": s.onAccent,
		"success": s.success, "warning": s.warning, "danger": s.danger,
	}
}

// TestDesignedColours checks the 51 values the designer gave: Default light,
// Default dark and Dracula dark.
func TestDesignedColours(t *testing.T) {
	defaultLight := map[string]string{
		"background": "#fcfcfc", "sidebar": "#fafafa", "popup": "#ffffff",
		"surface": "#ffffff", "surface-hover": "#f4f4f5", "surface-pressed": "#e4e4e7",
		"message": "#ebebed", "border": "#e4e4e7", "field-border": "#d4d4d8",
		"text": "#18181b", "text-muted": "#62626b", "text-faint": "#71717a",
		"accent": "#1d4ed8", "on-accent": "#ffffff",
		"success": "#059669", "warning": "#b45309", "danger": "#dc2626",
	}
	defaultDark := map[string]string{
		"background": "#000000", "sidebar": "#111111", "popup": "#111111",
		"surface": "#141414", "surface-hover": "#1f1f1f", "surface-pressed": "#2a2a2a",
		"message": "#1e1e1e", "border": "#292929", "field-border": "#383838",
		"text": "#f5f5f5", "text-muted": "#a3a3a3", "text-faint": "#808080",
		"accent": "#2f66f0", "on-accent": "#ffffff",
		"success": "#34d399", "warning": "#fbbf24", "danger": "#f87171",
	}
	draculaDark := map[string]string{
		"background": "#282a36", "sidebar": "#21222c", "popup": "#21222c",
		"surface": "#30323f", "surface-hover": "#343746", "surface-pressed": "#44475a",
		"message": "#484260", "border": "#44475a", "field-border": "#6272a4",
		"text": "#f8f8f2", "text-muted": "#b6b9cf", "text-faint": "#8e94b3",
		"accent": "#bd93f9", "on-accent": "#1e1f29",
		"success": "#50fa7b", "warning": "#ffb86c", "danger": "#ff5555",
	}
	for _, tc := range []struct {
		id   string
		dark bool
		want map[string]string
	}{
		{defaultPaletteID, false, defaultLight},
		{defaultPaletteID, true, defaultDark},
		{"dracula", true, draculaDark},
	} {
		p := paletteByID(tc.id)
		s := p.light
		if tc.dark {
			s = p.dark
		}
		got := schemeColours(s)
		if len(tc.want) != 17 {
			t.Fatalf("%s has %d designed values, want 17", tc.id, len(tc.want))
		}
		for name, wantHex := range tc.want {
			want := style.Hex(wantHex).SRGB()
			if g := got[name].SRGB(); g != want {
				t.Errorf("%s %v %s = %+v, want %+v (%s)", tc.id, tc.dark, name, g, want, wantHex)
			}
		}
	}
}

// TestColourPairsFit keeps the LightDark pairs within MyGo's 224-pair budget.
func TestColourPairsFit(t *testing.T) {
	type key [8]uint8
	pairs := map[key]bool{}
	add := func(l, d style.Color) {
		l, d = l.SRGB(), d.SRGB()
		if l == d {
			return
		}
		pairs[key{l.R, l.G, l.B, l.A, d.R, d.G, d.B, d.A}] = true
	}
	// The five names ui.Theme lacks, for every palette and appearance.
	for _, p := range colorPalettes {
		add(p.light.sidebar, p.dark.sidebar)
		add(p.light.popup, p.dark.popup)
		add(p.light.message, p.dark.message)
		add(p.light.fieldBorder, p.dark.fieldBorder)
		add(p.light.textFaint, p.dark.textFaint)
	}
	// Palette preview swatches in Settings.
	for _, p := range colorPalettes {
		add(p.light.border, p.dark.border)
		add(p.light.background, p.dark.background)
		add(p.light.accent, p.dark.accent)
		add(p.light.text, p.dark.text)
	}
	// Project colors and any other LightDark pairs registered by the package.
	for _, c := range projectColors {
		if l, d, ok := c.Pair(); ok {
			add(l, d)
		}
	}
	if len(pairs) > 150 {
		t.Fatalf("%d distinct LightDark pairs, want at most 150", len(pairs))
	}
}

func TestColorPaletteAppliesAndSurvivesARelaunch(t *testing.T) {
	h := newHarness(t, true, nil)
	if h.a.prefs.Palette != defaultPaletteID {
		t.Fatalf("initial palette %q, want %q", h.a.prefs.Palette, defaultPaletteID)
	}
	wantDefaultBg := paletteByID(defaultPaletteID).light.background.SRGB()
	if got := h.a.refs.window.Theme().Background.SRGB(); got != wantDefaultBg {
		t.Fatalf("initial background %+v, want %+v", got, wantDefaultBg)
	}

	h.openSettings()
	h.click("High Contrast")
	if h.a.prefs.Palette != "high-contrast" {
		t.Fatalf("palette after click %q", h.a.prefs.Palette)
	}
	hc := paletteByID("high-contrast")
	if got := h.a.refs.window.Theme().Background.SRGB(); got != hc.light.background.SRGB() {
		t.Fatalf("background after click %+v, want %+v", got, hc.light.background.SRGB())
	}
	if got := h.a.refs.window.Theme().Resolve(pal.sidebar()).SRGB(); got != hc.light.sidebar.SRGB() {
		t.Fatalf("sidebar after click %+v, want %+v", got, hc.light.sidebar.SRGB())
	}

	// Dark mode follows the same palette.
	h.tt.SetDark(true)
	h.tt.Frame()
	if got := h.a.refs.window.Theme().Background.SRGB(); got != hc.dark.background.SRGB() {
		t.Fatalf("dark background %+v, want %+v", got, hc.dark.background.SRGB())
	}
	if got := h.a.refs.window.Theme().Resolve(pal.popup()).SRGB(); got != hc.dark.popup.SRGB() {
		t.Fatalf("dark popup %+v, want %+v", got, hc.dark.popup.SRGB())
	}
	h.tt.SetDark(false)
	h.tt.Frame()

	// Survives relaunch.
	h.start(nil)
	if h.a.prefs.Palette != "high-contrast" {
		t.Fatalf("palette after relaunch %q", h.a.prefs.Palette)
	}
	if got := h.a.refs.window.Theme().Background.SRGB(); got != hc.light.background.SRGB() {
		t.Fatalf("background after relaunch %+v, want %+v", got, hc.light.background.SRGB())
	}

	// Switching back to Default works cleanly.
	h.openSettings()
	h.click("Default")
	if h.a.prefs.Palette != defaultPaletteID {
		t.Fatalf("palette after reset %q", h.a.prefs.Palette)
	}
	if got := h.a.refs.window.Theme().Background.SRGB(); got != wantDefaultBg {
		t.Fatalf("background after reset %+v, want %+v", got, wantDefaultBg)
	}
}

func TestUnknownPaletteFallsBackToDefault(t *testing.T) {
	h := newHarness(t, true, nil)
	if err := os.WriteFile(h.prefs, []byte(`{"version":1,"theme":"system","palette":"t3-chat"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	h.start(nil)
	if h.a.prefs.Palette != defaultPaletteID {
		t.Fatalf("palette %q, want %q", h.a.prefs.Palette, defaultPaletteID)
	}
}

func TestColorPaletteFromCommandPalette(t *testing.T) {
	h := paletteHarness(t)
	h.search("palette nord")
	if h.a.prefs.Palette != "nord" {
		t.Fatalf("palette %q, want nord", h.a.prefs.Palette)
	}
	nord := paletteByID("nord")
	if got := h.a.refs.window.Theme().Background.SRGB(); got != nord.light.background.SRGB() {
		t.Fatalf("background %+v, want %+v", got, nord.light.background.SRGB())
	}
	// Command palette marks the active palette as "In use".
	h.tt.Key(ui.Cmd, ui.KeyK)
	h.settle()
	var activeDetail string
	for _, e := range h.a.paletteCommands() {
		if e.ID == "palette|nord" {
			activeDetail = e.Detail
		}
	}
	if activeDetail != "In use" {
		t.Fatalf("nord detail %q, want %q", activeDetail, "In use")
	}
	h.tt.Key(0, ui.KeyEscape)
	h.settle()
}

func TestColorPaletteRethemesMermaidDiagram(t *testing.T) {
	h := openThread(t, threadSnap{})
	src := sampleDiagram(t, "flowchart")
	h.thread("t1", threadSnap{items: replyItems(fencedDiagram(src))})
	h.settle()

	before := h.a.diagrams.drawn[strings.TrimSpace(src)]
	if before == nil || before.svg == nil {
		t.Fatal("diagram was not drawn")
	}
	beforeSVG := before.svg

	h.openSettings()
	h.click("High Contrast")
	h.settle()

	after := h.a.diagrams.drawn[strings.TrimSpace(src)]
	if after == nil || after.svg == nil {
		t.Fatal("diagram lost after palette change")
	}
	if after.svg == beforeSVG || after.palette != "high-contrast" {
		t.Fatal("diagram style did not update after palette change")
	}
	hcCard := paletteByID("high-contrast").light.surface.SRGB()
	wantBg := "--pele-bg:#" + hex2(hcCard.R) + hex2(hcCard.G) + hex2(hcCard.B)
	if !strings.Contains(themedDiagramFor(after.raw, paletteByID(after.palette)), wantBg) {
		t.Fatalf("diagram missing %q", wantBg)
	}
}

func hex2(v uint8) string {
	const digits = "0123456789abcdef"
	return string([]byte{digits[v>>4], digits[v&15]})
}

func TestColorPaletteSnapshots(t *testing.T) {
	h := openThread(t, threadSnap{items: []any{
		map[string]any{"id": "u1", "type": "user_message", "text": "Can we make the borders and muted labels easier to read?"},
		map[string]any{"id": "m1", "type": "assistant_message", "text": "Sure — here is a quick check with `contrastRatio(fg, bg)`:\n\n```go\nfunc readable(ratio float64) bool {\n\treturn ratio >= 4.5\n}\n```\n\nSwitch palettes anytime under **Settings → Appearance**."},
	}})
	for _, id := range []string{"high-contrast", "dracula", "nord", "catppuccin", "tokyo-night", "gruvbox", "rose-pine", "solarized"} {
		h.a.setPalette(id)
		h.settle()
		h.snapshot("palette-thread-" + id)
	}
	h.a.setPalette("high-contrast")
	h.openSettings()
	h.snapshot("palette-settings-high-contrast")
	h.a.setPalette("nord")
	h.settle()
	h.snapshot("palette-settings-nord")
}

// A button is grey in the hover color under the pointer, and darker while what
// it opens shows.
func TestOpenButtonIsDarkerThanHovered(t *testing.T) {
	textScale.Set(1) // whatever the test before left
	open := ui.NewSignal(false)
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(lokalTheme(ui.LightTheme(), colorPalettes[0]))
		ui.Row().Children(func() {
			toggleIconButton(iconInfo, "Details", open.Get).OnClick(func() { open.Set(!open.Peek()) })
		})
	}, 200, 100)
	ground := func() style.Color {
		tt.Frame()
		r, _ := tt.Find("Details")
		if r.W != 28 || r.H != 28 {
			t.Fatalf("the button is %v by %v, want 28 by 28", r.W, r.H)
		}
		img := tt.Image()
		scale := float32(img.Bounds().Dx()) / 200
		c := color.NRGBAModel.Convert(img.At(int((r.X+3)*scale), int((r.Y+r.H/2)*scale))).(color.NRGBA)
		return style.RGB(c.R, c.G, c.B)
	}
	scheme := colorPalettes[0].light
	if err := tt.Hover("Details"); err != nil {
		t.Fatal(err)
	}
	if got := ground(); got != scheme.surfaceHover.SRGB() {
		t.Errorf("hovered is %+v, want %+v", got, scheme.surfaceHover)
	}
	if err := tt.Click("Details"); err != nil {
		t.Fatal(err)
	}
	if got := ground(); got != scheme.surfacePressed.SRGB() {
		t.Errorf("open is %+v, want %+v", got, scheme.surfacePressed)
	}
}

func TestFilterDropdownChooses(t *testing.T) {
	options, at := []string{"Open", "Closed"}, ui.NewSignal(0)
	tt := ui.NewTester(func() {
		ui.Row().Children(func() {
			dropdown("State", func() []string { return options }, at.Get, at.Set)
		})
	}, 600, 400)
	if err := tt.Click("State: Open"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.Checked("Open") || tt.Checked("Closed") {
		t.Errorf("the check is not on the chosen option alone: %q", tt.Texts())
	}
	if err := tt.Click("Closed"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("State: Closed"); !ok || at.Peek() != 1 {
		t.Errorf("chose %d, showing %q", at.Peek(), tt.Texts())
	}
}
