package app

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestJoinedFallsBackToDropdown(t *testing.T) {
	textScale.Set(1) // whatever the test before left
	width := ui.NewSignal[float32](400)
	picked := ui.NewSignal(0)
	changes := 0
	for name, frame := range map[string]func(control func()){
		"column": func(control func()) {
			ui.Column().Style(style.Width(func() float32 { return width.Get() })).Children(control)
		},
		"wrapping row": func(control func()) {
			ui.Row().Style(style.Width(func() float32 { return width.Get() }), style.Wrap(true), style.Gap(8)).Children(func() {
				ui.Text("Breakdown")
				control()
			})
		},
	} {
		width.Set(400)
		picked.Set(0)
		changes = 0
		tt := ui.NewTester(func() {
			ui.Current().SetTheme(lokalTheme(ui.LightTheme(), colorPalettes[0]))
			frame(func() {
				joined("Breakdown by", picked, "Model", "Project", "Thread", "Hour").OnChange(func() { changes++ })
			})
		}, 600, 400)
		frames := func() {
			for range 4 {
				tt.Frame()
			}
		}
		shows := func(wide bool, at float32) {
			t.Helper()
			_, segment := tt.AccessNamed("Hour")
			_, drop := tt.AccessNamed("Breakdown by: Model")
			if segment != wide || drop == wide {
				t.Errorf("%s at %v: segments %v, dropdown %v", name, at, segment, drop)
			}
		}
		frames()
		shows(true, 400)
		if err := tt.Focus("Model"); err != nil {
			t.Fatal(err)
		}
		frames()
		width.Set(160)
		frames()
		shows(false, 160)
		if !tt.Focused("Breakdown by: Model") {
			t.Errorf("%s: the focus left the chooser as it became a dropdown", name)
		}
		frames()
		shows(false, 160) // and stays one
		width.Set(400)
		frames()
		shows(true, 400)
		if !tt.Focused("Model") {
			t.Errorf("%s: the focus left the chooser as it became joined again", name)
		}
		width.Set(160)
		frames()
		if err := tt.Click("Breakdown by: Model"); err != nil {
			t.Fatal(err)
		}
		frames()
		if err := tt.Click("Thread"); err != nil {
			t.Fatal(err)
		}
		frames()
		if picked.Peek() != 2 || changes != 1 {
			t.Errorf("%s: picked %d with %d changes, want 2 with 1", name, picked.Peek(), changes)
		}
		tt.Close()
	}
}

// controlsView draws build under the app's theme.
func controlsView(t *testing.T, w, h int, build func()) *ui.Tester {
	t.Helper()
	tt := ui.NewTester(func() {
		theme := func(base *ui.Theme) *ui.Theme {
			base.FontSize = 14
			base.FontSize *= textScale.Get()
			return lokalTheme(base, colorPalettes[0])
		}
		ui.Current().SetThemes(theme(ui.LightTheme()), theme(ui.DarkTheme()))
		ui.Column().Style(style.Padding(16), style.Gap(16), style.Align(style.Start), style.Grow(1),
			style.Background(style.Palette.Background), style.TextColor(style.Palette.Text)).Children(build)
	}, float32(w), float32(h))
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Frame()
	return tt
}

func TestControlSizes(t *testing.T) {
	defer textScale.Set(1)
	name, on := ui.NewSignal(""), ui.NewSignal(false)
	for _, step := range textSizes {
		textScale.Set(step.scale)
		tt := controlsView(t, 600, 400, func() {
			normalButton("Normal")
			iconButton(iconCopy, "Copy")
			dropdown("Day", func() []string { return []string{"Monday"} }, func() int { return 0 }, func(int) {})
			textField(name).Label("Name")
			toggle(on).Label("Fast")
		})
		for label, want := range map[string][2]float32{"Normal": {0, 28}, "Copy": {28, 28}, "Day: Monday": {0, 28}, "Name": {0, 32}, "Fast": {32, 20}} {
			got, ok := tt.Find(label)
			wrong := !ok || abs32(got.H-want[1]*step.scale) > 0.5 || want[0] != 0 && abs32(got.W-want[0]*step.scale) > 0.5
			if wrong {
				t.Errorf("%s: %q is %vx%v, want %vx%v times %v", step.name, label, got.W, got.H, want[0], want[1], step.scale)
			}
		}
	}
}

func abs32(v float32) float32 { return max(v, -v) }

func TestFocusIsSeen(t *testing.T) {
	textScale.Set(1)
	tt := controlsView(t, 300, 200, func() { normalButton("First") })
	r, _ := tt.Find("First")
	beside := func() color.Color { return tt.Image().At(int(r.X-3), int(r.Y+r.H/2)) }
	before := beside()
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if !tt.Focused("First") {
		t.Fatal("Tab does not focus the button")
	}
	if beside() == before {
		t.Errorf("nothing shows 2 outside the focused button: %v", before)
	}
}

// gallery saves what build draws, dark and light, with the states that only
// one control at a time can be in (hover, pressed, focus) pasted into the
// cells named for them.
func gallery(t *testing.T, file string, w, h int, build func(), states map[string][]string) {
	t.Helper()
	for suffix, dark := range map[string]bool{"": false, "-dark": true} {
		tt := controlsView(t, w, h, build)
		tt.SetDark(dark)
		tt.Frame()
		tt.Frame()
		out := image.NewRGBA(tt.Image().Bounds())
		draw.Draw(out, out.Bounds(), tt.Image(), image.Point{}, draw.Src)
		scale := float32(out.Bounds().Dx()) / float32(w)
		for state, labels := range states {
			for _, label := range labels {
				r, ok := tt.Find(label)
				if !ok {
					t.Fatalf("no %q", label)
				}
				middle := ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
				switch state {
				case "hover":
					tt.MoveTo(middle)
				case "pressed":
					tt.MoveTo(middle)
					tt.Press(middle, 0)
				case "focus":
					if err := tt.Focus(label); err != nil {
						t.Fatal(err)
					}
					tt.Key(0, ui.KeyTab)
					tt.Key(ui.Shift, ui.KeyTab)
				}
				tt.Frame()
				cell := image.Rect(int((r.X-6)*scale), int((r.Y-6)*scale), int((r.X+r.W+6)*scale), int((r.Y+r.H+6)*scale))
				draw.Draw(out, cell, tt.Image(), cell.Min, draw.Src)
				if state == "pressed" {
					tt.MoveTo(ui.Point{})
					tt.Release(ui.Point{})
				}
				tt.MoveTo(ui.Point{})
				tt.Frame()
			}
		}
		_ = os.MkdirAll(filepath.Join("testdata", "out"), 0o755)
		f, err := os.Create(filepath.Join("testdata", "out", file+suffix+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, out); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
}

func TestComponentSnapshots(t *testing.T) {
	textScale.Set(1)
	states := []string{"Normal", "Hover", "Pressed", "Focus", "Disabled", "Busy"}
	kinds := []struct {
		name string
		make func(string, ...buttonOption) ui.Element
	}{
		{"Main", mainButton[string]}, {"Normal", normalButton[string]}, {"Quiet", quietButton[string]},
		{"Delete", deleteButton[string]}, {"Final", finalDeleteButton[string]},
	}
	cells := map[string][]string{}
	for _, state := range []string{"hover", "pressed", "focus"} {
		for _, k := range kinds {
			cells[state] = append(cells[state], k.name+" "+state)
		}
		cells[state] = append(cells[state], "Copy "+state)
	}
	yes := func() bool { return true }
	cell := func(build func()) { ui.Box().Style(style.Width(110)).Children(build) }
	line := func(name string, build func(state string)) {
		ui.Row().Style(style.Gap(16), style.Align(style.Center)).Children(func() {
			ui.Text(name).Style(textSmall, style.Width(70))
			for _, state := range states {
				cell(func() { build(strings.ToLower(state)) })
			}
		})
	}
	gallery(t, "components-buttons", 860, 420, func() {
		line("", func(state string) { ui.Text(state).Style(textSmall) })
		for _, k := range kinds {
			line(k.name, func(state string) {
				var options []buttonOption
				if state == "busy" {
					options = append(options, busyWhile(yes))
				}
				k.make(k.name, options...).Label(k.name + " " + state).Disabled(func() bool { return state == "disabled" })
			})
		}
		line("Icon", func(state string) {
			if state != "busy" {
				iconButton(iconCopy, "Copy "+state).Disabled(func() bool { return state == "disabled" })
			}
		})
		line("Link", func(state string) {
			if state == "normal" {
				linkButton("Show all").Children(func() { ui.Text("Show all").Style(textSmall, style.TextColor(style.Palette.Accent)) })
			}
		})
		buttonRow(func() { quietButton("Cancel"); normalButton("Later"); mainButton("Save", withIcon(iconCopy)) }).Style(style.Width(400))
	}, cells)

	empty, text, bad, query, on, off := ui.NewSignal(""), ui.NewSignal("release/next"), ui.NewSignal("two words"), ui.NewSignal("set"), ui.NewSignal(true), ui.NewSignal(false)
	picked, chosen := ui.NewSignal(0), ui.NewSignal("minutes")
	amount, clock := ui.NewSignal(5.0), ui.NewSignal(time.Date(2026, 1, 2, 9, 30, 0, 0, time.UTC))
	gallery(t, "components-fields", 420, 760, func() {
		wide := style.Width(300)
		textField(empty).Placeholder("Empty").Label("Empty").Style(wide)
		textField(text).Label("Focused").Style(wide)
		fieldProblem(textField(bad).Label("Problem").Style(wide), func() string { return "A branch name has no spaces." })
		textField(text).Label("Disabled").Style(wide).Disabled(true)
		findField(query).Label("Find").Style(wide)
		searchField(query).Label("Search").Style(wide)
		areaField(text).Label("Message").Style(wide)
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			numberField(amount, 1, 60, 1).Label("Amount")
			selectBox(chosen, []string{"minutes", "hours"}).Label("Unit")
			timeField(clock).Label("Time")
		})
		dateField(clock).Label("Date")
		dropdown("Theme", func() []string { return []string{"System"} }, func() int { return 0 }, func(int) {})
		joined("Time format", picked, "System", "12-hour", "24-hour")
		ui.Row().Style(style.Gap(16)).Children(func() {
			toggle(on).Label("On")
			toggle(off).Label("Off")
			toggle(on).Label("Disabled on").Disabled(true)
			labelledToggle(on, "Start now")
		})
		ui.Column().Style(style.Width(380)).Children(func() {
			settingRow("Send with Enter", func() string { return "Shift+Enter starts a new line." }, func() { toggle(on).Label("Send with Enter") })
		})
	}, map[string][]string{"focus": {"Focused"}})
}

// Every button small enough to hold only an icon says what it does on hover.
func TestEveryIconButtonHasATooltip(t *testing.T) {
	textScale.Set(1)
	for name, open := range map[string]func(*harness){
		"thread":   func(*harness) {},
		"changes":  func(h *harness) { h.click("Show changes panel") },
		"usage":    func(h *harness) { h.click("Usage") },
		"settings": func(h *harness) { h.openSettings() },
		"search": func(h *harness) {
			h.click("Show changes panel")
			if err := h.tt.Focus("Filter changed files"); err != nil {
				h.t.Fatal(err)
			}
			h.tt.Type("a")
			h.settle()
			if _, ok := h.tt.AccessNamed("Clear"); !ok {
				h.t.Fatal("no Clear button in the search field")
			}
		},
	} {
		h := repoThread(t)
		open(h)
		for _, a := range h.tt.AccessAll() {
			b := a.Bounds
			if a.Role != ui.RoleButton || a.Disabled || b.W <= 0 || b.W > 32 || b.H > 32 {
				continue
			}
			shown := len(h.tt.Texts())
			h.tt.MoveTo(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
			h.tt.Advance(2 * time.Second)
			if len(h.tt.Texts()) <= shown {
				t.Errorf("%s: %q has no tooltip", name, a.Name)
			}
			h.tt.MoveTo(ui.Point{})
			h.tt.Advance(2 * time.Second)
		}
	}
}

// A tooltip looks like the other popups, so that its edge shows over the
// sidebar and cards in every palette.
func TestTooltipsLookLikePopups(t *testing.T) {
	h := openThread(t, threadSnap{})
	defer activePalette.Set(defaultPaletteID)
	for _, p := range colorPalettes {
		h.a.setPalette(p.id)
		h.a.changed()
		for _, dark := range []bool{false, true} {
			h.tt.SetDark(dark)
			h.settle()
			scheme := p.light
			if dark {
				scheme = p.dark
			}
			button := h.bounds("Show changes panel")
			h.tt.MoveTo(ui.Point{X: button.X + button.W/2, Y: button.Y + button.H/2})
			h.tt.Advance(2 * time.Second)
			h.tt.Advance(time.Second)
			tip, ok := h.tt.AccessByRole(ui.RoleTooltip, "")
			if !ok {
				t.Fatalf("%s dark %v: no tooltip", p.id, dark)
			}
			img := h.tt.Image()
			scale := float32(img.Bounds().Dx()) / h.width
			at := func(x, y float32) style.Color {
				r, g, b, _ := img.At(int(x*scale), int(y*scale)).RGBA()
				return style.RGB(uint8(r>>8), uint8(g>>8), uint8(b>>8))
			}
			b := tip.Bounds
			for name, c := range map[string][2]style.Color{
				// Just inside the edge, which may fall between two pixels.
				"border": {at(b.X+0.5, b.Y+b.H/2), scheme.border},
				"fill":   {at(b.X+3, b.Y+b.H/2), scheme.popup},
			} {
				got, want := c[0].SRGB(), c[1].SRGB()
				far := func(a, b uint8) bool { return int(a)-int(b) > 2 || int(b)-int(a) > 2 }
				if far(got.R, want.R) || far(got.G, want.G) || far(got.B, want.B) {
					t.Errorf("%s dark %v: %s is %v, want %v", p.id, dark, name, got, want)
				}
			}
			if p.id == defaultPaletteID && !dark {
				h.snapshot("tooltip")
			}
			// The tip goes before the next settle, which a new view has none of.
			h.tt.MoveTo(ui.Point{})
			h.tt.Advance(2 * time.Second)
		}
	}
}

// pixelAt is what the window shows at x, y.
func pixelAt(tt *ui.Tester, w, x, y float32) style.Color {
	img := tt.Image()
	scale := float32(img.Bounds().Dx()) / w
	r, g, b, _ := img.At(int(x*scale), int(y*scale)).RGBA()
	return style.RGB(uint8(r>>8), uint8(g>>8), uint8(b>>8))
}

func sameColor(x, y style.Color) bool {
	a, b := x.SRGB(), y.SRGB()
	far := func(a, b uint8) bool { return int(a)-int(b) > 2 || int(b)-int(a) > 2 }
	return !far(a.R, b.R) && !far(a.G, b.G) && !far(a.B, b.B)
}

// The chosen row of a menu stays grey as chosen under the pointer, shows the
// keyboard's place with a ring, and holds one thing at its right.
func TestTheChosenMenuRowStaysPressed(t *testing.T) {
	textScale.Set(1)
	light := colorPalettes[0].light
	tt := controlsView(t, 400, 300, func() {
		menuButton(normalButton("Open"), style.Start, nil, func(m *menu) {
			m.item(nil, "First")
			m.item(nil, "Second").chosen(true).keys(ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyB})
		})
	})
	if err := tt.Click("Open"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	row, ok := tt.AccessNamed("Second")
	if !ok {
		t.Fatal("no menu")
	}
	if tt.HasText(keysText(ui.KeyShortcut{Mods: ui.Cmd, Key: ui.KeyB})) || row.KeyShortcuts == "" {
		t.Errorf("the shortcut shows beside the check, or is not in the row's data: %+v", row)
	}
	b := row.Bounds
	left := func() style.Color { return pixelAt(tt, 400, b.X+0.5, b.Y+b.H/2) }
	fill := func() style.Color { return pixelAt(tt, 400, b.X+4, b.Y+b.H/2) }
	tt.MoveTo(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
	tt.Advance(time.Second)
	if got := fill(); !sameColor(got, light.surfacePressed) {
		t.Errorf("under the pointer: %v, want %v", got, light.surfacePressed)
	}
	if got := left(); sameColor(got, light.accent) {
		t.Error("a ring shows for the pointer")
	}
	tt.MoveTo(ui.Point{X: 390, Y: 290})
	tt.Key(0, ui.KeyUp)
	tt.Key(0, ui.KeyDown)
	tt.Advance(time.Second)
	if !tt.Focused("Second") {
		t.Fatal("the keyboard is not on the chosen row")
	}
	if got := left(); !sameColor(got, light.accent) {
		t.Errorf("the keyboard's place does not show: %v", got)
	}
	if got := fill(); !sameColor(got, light.surfacePressed) {
		t.Errorf("with the keyboard: %v, want %v", got, light.surfacePressed)
	}
}

func TestBareButtonsShowPressedAndAnOpenChooserStaysSo(t *testing.T) {
	textScale.Set(1)
	light := colorPalettes[0].light
	picked := ui.NewSignal("minutes")
	tt := controlsView(t, 400, 300, func() {
		plainIconButton("Plain")
		linkButton("Link").Children(func() { ui.Text("Show all the rest") })
		selectBox(picked, []string{"minutes", "hours"}).Label("Unit")
	})
	for _, name := range []string{"Plain", "Link"} {
		b, ok := tt.Find(name)
		if !ok {
			t.Fatalf("no %s", name)
		}
		// In the padding above what the button holds.
		at := ui.Point{X: b.X + b.W/2, Y: b.Y + 2}
		tt.MoveTo(at)
		tt.PressButton(at, 0, 1)
		tt.Advance(time.Second)
		if got := pixelAt(tt, 400, at.X, at.Y); !sameColor(got, light.surfacePressed) {
			t.Errorf("%s pressed: %v, want %v", name, got, light.surfacePressed)
		}
		tt.ReleaseButton(at, 0)
		tt.MoveTo(ui.Point{X: 390, Y: 290})
		tt.Advance(time.Second)
	}
	b, ok := tt.Find("Unit")
	if !ok {
		t.Fatal("no chooser")
	}
	if err := tt.Click("Unit"); err != nil {
		t.Fatal(err)
	}
	tt.MoveTo(ui.Point{X: 390, Y: 290})
	tt.Advance(time.Second)
	if got := pixelAt(tt, 400, b.X+4, b.Y+b.H/2); !sameColor(got, light.surfacePressed) {
		t.Errorf("open chooser: %v, want %v", got, light.surfacePressed)
	}
}

// The chosen option of a list stays grey with the keyboard on it, and a ring
// says the keyboard is there, as in the menus. Clear shows that it is pressed.
func TestAChosenOptionAndClearShowWhereTheyStand(t *testing.T) {
	textScale.Set(1)
	light := colorPalettes[0].light
	picked, query := ui.NewSignal("minutes"), ui.NewSignal("abc")
	tt := controlsView(t, 400, 300, func() {
		selectBox(picked, []string{"minutes", "hours"}).Label("Unit")
		searchField(query).Label("Find")
	})
	clearAt, ok := tt.Find("Clear")
	if !ok {
		t.Fatal("no Clear")
	}
	at := ui.Point{X: clearAt.X + 1, Y: clearAt.Y + clearAt.H/2}
	tt.MoveTo(at)
	tt.PressButton(at, 0, 1)
	tt.Advance(time.Second)
	if got := pixelAt(tt, 400, at.X, at.Y); !sameColor(got, light.surfacePressed) {
		t.Errorf("Clear pressed: %v, want %v", got, light.surfacePressed)
	}
	tt.MoveTo(ui.Point{X: 390, Y: 290})
	tt.ReleaseButton(ui.Point{X: 390, Y: 290}, 0)

	if err := tt.Focus("Unit"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Advance(time.Second)
	var b ui.Rect
	for _, info := range tt.AccessAll() {
		if info.Focused && info.Name == "minutes" {
			b = info.Bounds
		}
	}
	if b.W == 0 {
		t.Fatal("the chosen option has no focus")
	}
	if got := pixelAt(tt, 400, b.X+4, b.Y+b.H/2); !sameColor(got, light.surfacePressed) {
		t.Errorf("chosen with the keyboard on it: %v, want %v", got, light.surfacePressed)
	}
	if got := pixelAt(tt, 400, b.X+1, b.Y+b.H/2); sameColor(got, light.surfacePressed) {
		t.Errorf("no ring on the chosen option")
	}
}
