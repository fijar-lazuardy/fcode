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
			base   *ui.Theme
			scheme colorScheme
		}{
			{"light", ui.LightTheme(), p.light},
			{"dark", ui.DarkTheme(), p.dark},
		} {
			t.Run(p.id+"/"+mode.name, func(t *testing.T) {
				th := lokalTheme(mode.base, p)
				check := func(what string, fg, bg style.Color, minRatio float64) {
					t.Helper()
					if got := contrastRatio(fg, bg); got < minRatio {
						t.Errorf("%s contrast %.2f < %.2f (fg=%+v bg=%+v)", what, got, minRatio, fg.SRGB(), bg.SRGB())
					}
				}
				// The accent's tints, under rows, bubbles and pills.
				pick := p.tinted(th.Dark, sidebarSurface)
				bubble := p.tinted(th.Dark, pageSurface)
				check("text/selected row", th.Text, pick, 4.5)
				check("textMuted/selected row", th.TextMuted, pick, 4.5)
				check("text/message", th.Text, bubble, 4.5)
				for name, c := range map[string]style.Color{"running": style.Palette.Accent, "needs you": style.Palette.Warning, "archived": style.Palette.TextMuted} {
					fg, bg := pillColors(th, c)
					for _, under := range []style.Color{mode.scheme.sidebar, pick} {
						check(name+" pill", fg, bg.Over(under), 3)
					}
				}
				if p.id == defaultPaletteID {
					return // the rest of Default preserves the stock zinc look verbatim
				}

				check("text/background", th.Text, th.Background, 7.0)
				check("text/card", th.Text, mode.scheme.card, 7.0)
				check("text/sidebar", th.Text, mode.scheme.sidebar, 7.0)
				check("textMuted/background", th.TextMuted, th.Background, 4.5)
				check("textMuted/card", th.TextMuted, mode.scheme.card, 4.5)
				check("textMuted/sidebar", th.TextMuted, mode.scheme.sidebar, 4.5)
				check("accentText/accent", th.AccentText, th.Accent, 4.5)

				if p.id == "high-contrast" {
					check("subtle/card", mode.scheme.subtle, mode.scheme.card, 7.0)
					check("textMuted/card AAA", th.TextMuted, mode.scheme.card, 7.0)
					check("border/background", th.Border, th.Background, 2.5)
					check("input/card", mode.scheme.input, mode.scheme.card, 3.0)
				}
			})
		}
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
	if got := h.a.refs.window.Theme().Resolve(pal.card()).SRGB(); got != hc.dark.card.SRGB() {
		t.Fatalf("dark card %+v, want %+v", got, hc.dark.card.SRGB())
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
	hcCard := paletteByID("high-contrast").light.card.SRGB()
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
			filterDropdown("State", func() []string { return options }, at.Get, at.Set)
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
