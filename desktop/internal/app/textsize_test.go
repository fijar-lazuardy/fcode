package app

import (
	"cmp"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

const longTitle = "Make the sidebar easy to read in a full-screen window"

func sizedThread(t *testing.T) *harness {
	h := newHarness(t, true, nil)
	branch := "feat/a-rather-long-branch-name"
	h.shell([]state.Project{project}, []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: longTitle, Status: "idle", Branch: &branch, UpdatedAt: "2026-01-01T00:00:00Z"},
		{ID: "t2", ProjectID: "p1", Title: "Fix the bug", Status: "idle", UpdatedAt: "2026-01-01T00:00:00Z", PinnedAt: &branch},
	}, 1)
	h.click("Fix the bug")
	h.thread("t2", threadSnap{items: []any{
		state.TurnItem{ID: "i1", Type: "user_message", Text: "Why does it crash?"},
		reply("m1", 2, "## Because\n\nIt reads a **nil** map with `m[k]`.\n\n```go\nvar m map[string]int\nm[\"a\"] = 1\n```", false),
	}})
	return h
}

// textHeight is how high what shows text is.
func (h *harness) textHeight(text string) float32 {
	h.t.Helper()
	box, ok := h.tt.Find(text)
	if !ok {
		h.t.Fatalf("no %q in %q", text, h.tt.Texts())
	}
	return box.H
}

func (h *harness) rowHeight(id string) float32 {
	return h.a.refs.threads[itemID("thread", envID, id)].Bounds().H
}

// choose picks option in the chooser named label.
func (h *harness) choose(label, option string) {
	h.t.Helper()
	h.click(label)
	h.settle()
	h.click(option)
	h.settle()
}

func TestSizeSettingsRoundTripAndIgnoreBadValues(t *testing.T) {
	path := t.TempDir() + "/settings.json"
	want := prefs{TextSize: "larger", ThreadSize: "compact", SidebarWidth: 312}
	if err := writePrefs(path, want); err != nil {
		t.Fatal(err)
	}
	if got := loadPrefs(path); got.TextSize != "larger" || got.ThreadSize != "compact" || got.SidebarWidth != 312 {
		t.Errorf("read back %+v", got)
	}
	for data, width := range map[string]float32{
		`{}`: 0,
		`{"textSize":"huge","threadSize":"tiny","sidebarWidth":-5}`: 0,
		`{"textSize":2,"threadSize":true,"sidebarWidth":"wide"}`:    0,
		`{"sidebarWidth":1}`:    1, // kept, and clamped where it is shown
		`{"sidebarWidth":1e30}`: 1e30,
	} {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := loadPrefs(path); got.TextSize != "" || got.ThreadSize != "" || got.SidebarWidth != width {
			t.Errorf("%s: read %+v", data, got)
		}
	}
}

func TestFontSizeScalesTheWholeViewAndIsKept(t *testing.T) {
	h := sizedThread(t)
	// Fixed sizes, markdown and code, and a row of the sidebar.
	texts := []string{"Why does it crash?", "Because", "var m map[string]int\nm[\"a\"] = 1", "Settings"}
	measure := func() (out []float32) {
		t.Helper()
		for _, s := range texts {
			out = append(out, h.textHeight(s))
		}
		return append(out, h.rowHeight("t1"))
	}
	before := measure()
	h.openSettings()
	label := h.textHeight("Time format")
	h.resize(1100, 1200)
	fontSlider, ok := h.tt.AccessByRole(ui.RoleSlider, "Font size")
	if !ok {
		t.Fatalf("no Font size slider in %q", h.tt.Texts())
	}
	h.tt.ClickAt(ui.Point{X: fontSlider.Bounds.X + fontSlider.Bounds.W/2, Y: fontSlider.Bounds.Y + fontSlider.Bounds.H/2})
	h.keys(0, ui.KeyEnd)
	if h.a.prefs.TextSize != "largest" || !h.tt.HasText("Largest") {
		t.Fatalf("size %q: %q", h.a.prefs.TextSize, h.tt.Texts())
	}
	if now := h.textHeight("Time format"); now <= label {
		t.Errorf("settings text stayed %v high, was %v", now, label)
	}
	h.click("Back")
	h.thread("t2", threadSnap{items: []any{
		state.TurnItem{ID: "i1", Type: "user_message", Text: "Why does it crash?"},
		reply("m1", 2, "## Because\n\nIt reads a **nil** map with `m[k]`.\n\n```go\nvar m map[string]int\nm[\"a\"] = 1\n```", false),
	}})
	for i, now := range measure() {
		if now <= before[i] {
			t.Errorf("%d stayed %v high, was %v", i, now, before[i])
		}
	}
	h.start(nil)
	h.settle()
	if h.a.textStep.Peek() != len(textSizes)-1 || math.Abs(float64(textScale.Peek())-1.35) > 0.001 {
		t.Errorf("after a restart step %d, scale %v", h.a.textStep.Peek(), textScale.Peek())
	}
}

func TestTextSizeFromTheCommandPalette(t *testing.T) {
	h := sizedThread(t)
	run := func(query, want string) {
		t.Helper()
		h.click("Search")
		h.tt.Type(query)
		h.keys(0, ui.KeyEnter)
		if got := h.a.prefs.TextSize; got != want {
			t.Fatalf("%s: size %q, want %q", query, got, want)
		}
	}
	before := h.rowHeight("t1")
	run("larger text", "large")
	if now := h.rowHeight("t1"); now <= before {
		t.Errorf("row stayed %v high", now)
	}
	run("smaller text", "")
	run("smaller text", "small")
	run("default text size", "")
}

func TestThreadSizeScalesTheRowsAlone(t *testing.T) {
	h := sizedThread(t)
	def, header := h.rowHeight("t1"), h.textHeight("Usage")
	focusSlider := func(name string) {
		t.Helper()
		h.resize(1100, 1200)
		s, ok := h.tt.AccessByRole(ui.RoleSlider, name)
		if !ok {
			t.Fatalf("no %s slider in %q", name, h.tt.Texts())
		}
		h.tt.ClickAt(ui.Point{X: s.Bounds.X + s.Bounds.W/2, Y: s.Bounds.Y + s.Bounds.H/2})
	}
	h.openSettings()
	focusSlider("Thread size")
	h.keys(0, ui.KeyHome)
	h.click("Back")
	compact := h.rowHeight("t1")
	h.openSettings()
	focusSlider("Thread size")
	h.keys(0, ui.KeyEnd)
	h.click("Back")
	large := h.rowHeight("t1")
	if !(compact < def && def < large) {
		t.Errorf("rows are %v compact, %v by default and %v large", compact, def, large)
	}
	if now := h.textHeight("Usage"); now != header {
		t.Errorf("other rows went from %v to %v", header, now)
	}
	// Rows stay apart.
	if a, b := h.a.refs.threads[itemID("thread", envID, "t2")].Bounds(), h.a.refs.threads[itemID("thread", envID, "t1")].Bounds(); a.Y+a.H > b.Y {
		t.Errorf("rows overlap: %+v %+v", a, b)
	}
	h.start(nil)
	h.settle()
	if threadSize.Peek() != len(threadSizes)-1 {
		t.Errorf("after a restart step %d", threadSize.Peek())
	}
}

func TestSidebarWidthKeepsWhatItIsDraggedTo(t *testing.T) {
	h := sizedThread(t)
	want := func(w float32) {
		t.Helper()
		if got := h.a.sidebarRoom(); got != w {
			t.Fatalf("sidebar %v wide, want %v", got, w)
		}
	}
	saved := func(w float32) {
		t.Helper()
		if got := loadPrefs(h.prefs).SidebarWidth; got != w {
			t.Fatalf("saved %v, want %v", got, w)
		}
	}
	divider := func() ui.Point { return ui.Point{X: h.a.sidebarRoom() + 0.5, Y: 300} }
	want(sidebarW)
	h.resize(1920, 1080)
	want(sidebarW)
	saved(0)

	h.tt.Drag(divider(), ui.Point{X: 320.5, Y: 300})
	h.settle()
	want(320)
	saved(320)
	h.resize(700, 760) // folded, which forgets nothing
	want(0)
	saved(320)
	h.start(nil)
	h.resize(1920, 1080)
	want(320)

	h.tt.PressButton(divider(), 0, 2)
	h.tt.ReleaseButton(divider(), 0)
	h.settle()
	want(sidebarW)
	saved(0)

	h.tt.Drag(divider(), ui.Point{X: 1500, Y: 300})
	h.settle()
	want(sidebarMaxW)
	saved(sidebarMaxW)
	h.tt.Drag(divider(), ui.Point{X: 10, Y: 300})
	h.settle()
	want(sidebarMinW)
	saved(sidebarMinW)
}

// A width saved before the limits changed is shown within them and left in the
// file, also when another setting is saved.
func TestSidebarWidthOutsideTheLimitsIsNotWrittenBack(t *testing.T) {
	for saved, shown := range map[float32]float32{40: sidebarMinW, 800: sidebarMaxW} {
		h := sizedThread(t)
		h.a.prefs.SidebarWidth = saved
		h.a.savePrefs("The test")
		h.start(nil)
		h.resize(1100, 760)
		if got := h.a.sidebarRoom(); got != shown {
			t.Errorf("%v saved shows %v, want %v", saved, got, shown)
		}
		h.a.setTextSize(2)
		h.settle()
		if got := loadPrefs(h.prefs).SidebarWidth; got != saved {
			t.Errorf("%v saved became %v", saved, got)
		}
	}
}

// It mounts the viewers alone: the harness shows the app twice to compare, and
// an editor's state draws only in the view that was made last.
func TestOpenFilesAndDiffsFollowTheFontSize(t *testing.T) {
	defer textScale.Set(1)
	patches, err := editor.ParsePatch(twoFileDiff)
	if err != nil {
		t.Fatal(err)
	}
	for name, view := range map[string]func(){
		"file": func() {
			st := &editor.State{ReadOnly: true, Font: codeFont(), Buffer: editor.NewBuffer("package main\n\nfunc main() {}\n")}
			editor.View(st).Style(style.Width(style.Fill), style.Height(style.Fill))
			followCodeFont(&st.Font, st.Refresh)
		},
		"diff": func() {
			st := &editor.DiffState{Layout: editor.DiffUnified, Font: codeFont()}
			st.SetPatch(patches[0])
			editor.DiffView(st).Style(style.Width(style.Fill), style.Height(style.Fill))
			followCodeFont(&st.Font, st.Refresh)
		},
	} {
		textScale.Set(1)
		tt := ui.NewTester(view, 600, 400)
		dark := func() (n int) {
			tt.Frame()
			img := tt.Image()
			for y := range img.Bounds().Dy() {
				for x := range img.Bounds().Dx() {
					if r, _, _, _ := img.At(x, y).RGBA(); r < 0x8000 {
						n++
					}
				}
			}
			return n
		}
		before := dark()
		textScale.Set(1.8)
		if after := dark(); after*2 < before*3 {
			t.Errorf("the %s has %d dark pixels at the usual size, %d at a larger one", name, before, after)
		}
	}
}

func TestSizeControlsFitTheSmallestWindow(t *testing.T) {
	h := sizedThread(t)
	h.resize(minLayoutW, 2400)
	h.a.setTextSize(len(textSizes) - 1)
	h.a.openSettings()
	h.a.redraw()
	h.settle()
	fits := func(name string, a ui.AccessInfo, ok bool) {
		t.Helper()
		if !ok {
			t.Fatalf("no %q in %q", name, h.tt.Texts())
		}
		if b := a.Bounds; b.X < h.a.sidebarRoom() || b.X+b.W > minLayoutW-12 {
			t.Errorf("%q is at %v in a window %d wide", name, b, minLayoutW)
		}
	}
	fontSlider, ok := h.tt.AccessByRole(ui.RoleSlider, "Font size")
	fits("Font size", fontSlider, ok)
	threadSlider, ok := h.tt.AccessByRole(ui.RoleSlider, "Thread size")
	fits("Thread size", threadSlider, ok)
	h.snapshot("sizes-settings-smallest-window")
}

// textFits reports every text that reaches above or below the button, row or
// field it stands in.
func (h *harness) textFits(at string) {
	h.t.Helper()
	var controls []ui.AccessInfo
	for _, a := range h.tt.AccessAll() {
		switch a.Role {
		case ui.RoleButton, ui.RoleMenuButton, ui.RoleRow, ui.RoleListItem, ui.RoleTab, ui.RoleSwitch:
			if a.Bounds.H > 0 {
				controls = append(controls, a)
			}
		}
	}
	checked := 0
	for _, text := range h.tt.Texts() {
		box, ok := h.tt.Find(text)
		if !ok || box.H <= 0 {
			continue
		}
		// The smallest control around the middle of the text is the one it is in.
		mid := box.Center()
		var in *ui.AccessInfo
		for i, c := range controls {
			b := c.Bounds // what shows: a list's rows also run on behind the message box
			if mid.X >= b.X && mid.X <= b.X+b.W && mid.Y >= b.Y && mid.Y <= b.Y+b.H && (in == nil || b.W*b.H < in.UnclippedBounds.W*in.UnclippedBounds.H) {
				in = &controls[i]
			}
		}
		if in == nil {
			continue
		}
		checked++
		// A control named as the words it shows is found in their place: it
		// still has to be a line of the smallest text high.
		if line := 16 * textScale.Peek(); box.H < line-0.5 {
			h.t.Errorf("%s: %q is %v high, under a line of %v", at, text, box.H, line)
		}
		if b := in.UnclippedBounds; box.Y < b.Y-0.5 || box.Y+box.H > b.Y+b.H+0.5 {
			h.t.Errorf("%s: %q at %v reaches out of %q at %v", at, text, box, in.Name, b)
		}
	}
	if checked == 0 {
		h.t.Errorf("%s: no text was checked", at)
	}
}

// Nothing is cut off at any font size, also on top of a larger desktop scale.
func TestTextIsNotClipped(t *testing.T) {
	for _, size := range []struct {
		name         string
		text, thread int
		desktop      float32
	}{
		{"small", 0, 0, 1},
		{"default", defaultSizeStep, defaultSizeStep, 1},
		{"largest", len(textSizes) - 1, len(threadSizes) - 1, 1},
		{"largest on a large desktop", len(textSizes) - 1, len(threadSizes) - 1, 1.5},
		{"largest, compact", len(textSizes) - 1, 0, 1.5},
	} {
		t.Run(size.name, func(t *testing.T) {
			h := richThread(t)
			h.tt.SetPreferences(ui.Preferences{TextScale: size.desktop})
			h.a.setTextSize(size.text)
			h.a.setThreadSize(size.thread)
			h.a.redraw()
			h.resize(1920, 2400)
			h.textFits("the thread")
			// What a row holds stays in it, and the rows stay apart.
			var rows []ui.Rect
			for _, r := range h.a.refs.threads {
				rows = append(rows, r.Bounds())
			}
			slices.SortFunc(rows, func(a, b ui.Rect) int { return cmp.Compare(a.Y, b.Y) })
			for i := 1; i < len(rows); i++ {
				if rows[i-1].Y+rows[i-1].H > rows[i].Y+0.5 {
					t.Errorf("rows overlap: %+v %+v", rows[i-1], rows[i])
				}
			}
			branch, row := h.rect("feat/new-look"), h.a.refs.threads[itemID("thread", envID, "t1")].Bounds()
			if branch.Y < row.Y || branch.Y+branch.H > row.Y+row.H {
				t.Errorf("the branch at %v reaches out of its row at %v", branch, row)
			}
			h.openSettings()
			h.textFits("Settings")
		})
	}
}

// Rows must keep their room at every size; the pictures are for looking at.
func TestSizesSnapshots(t *testing.T) {
	for _, size := range []struct {
		name         string
		text, thread int
	}{{"small-compact", 0, 0}, {"default", 1, 1}, {"largest-large", len(textSizes) - 1, len(threadSizes) - 1}} {
		t.Run(size.name, func(t *testing.T) {
			h := sizedThread(t)
			h.a.setTextSize(size.text)
			h.a.setThreadSize(size.thread)
			h.a.redraw()
			h.settle()
			for _, window := range []struct {
				name string
				w, h float32
			}{{"wide", 1920, 1080}, {"narrow", 600, 760}} {
				h.resize(window.w, window.h)
				h.tt.MoveTo(ui.Point{X: window.w - 2, Y: 2}) // or a tooltip shows
				h.tt.Advance(time.Second)                    // the timeline glides back to its end
				name := "sizes-" + size.name + "-" + window.name
				h.snapshot(name)
				h.openSidebar()
				h.inOrder(window.w, "Search", "Filter threads")
				h.click("Fix the bug")
				h.openSettings()
				h.snapshot(name + "-settings")
				h.openSidebar()
				h.click("Back")
			}
			h.openSidebar()
			if !strings.Contains(strings.Join(h.tt.Texts(), "\n"), longTitle) {
				t.Error("the long title is gone")
			}
		})
	}
}
