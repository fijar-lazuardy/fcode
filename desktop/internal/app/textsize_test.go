package app

import (
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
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

// slide presses a key on the slider named label, after focusing it by a click.
func (h *harness) slide(label string, key ui.Key) {
	h.t.Helper()
	slider, ok := h.tt.AccessByRole(ui.RoleSlider, label)
	if !ok {
		h.t.Fatalf("no slider %q", label)
	}
	b := slider.Bounds
	h.tt.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
	h.settle()
	h.keys(0, key)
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
		`{"sidebarWidth":1}`:    sidebarMinW,
		`{"sidebarWidth":1e30}`: sidebarMaxW,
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
	h.slide("Font size", ui.KeyEnd)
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
	h.openSettings()
	h.slide("Thread size", ui.KeyHome)
	h.click("Back")
	compact := h.rowHeight("t1")
	h.openSettings()
	h.slide("Thread size", ui.KeyEnd)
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

func TestSidebarWidthFollowsTheWindowUntilDragged(t *testing.T) {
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
	want(260)
	h.resize(1920, 1080)
	want(340)
	h.resize(1350, 900)
	want(300)
	saved(0)

	h.tt.Drag(divider(), ui.Point{X: 420.5, Y: 300})
	h.settle()
	want(420)
	saved(420)
	h.resize(1920, 1080)
	want(420)
	h.resize(700, 760) // too small for it, which forgets nothing
	want(340)
	saved(420)
	h.start(nil)
	h.resize(1920, 1080)
	want(420)

	h.tt.PressButton(divider(), 0, 2)
	h.tt.ReleaseButton(divider(), 0)
	h.settle()
	want(340)
	saved(0)
	h.resize(1100, 760)
	want(260)

	h.resize(1920, 1080)
	h.tt.Drag(divider(), ui.Point{X: 1500, Y: 300}) // no further than a restart keeps
	h.settle()
	want(sidebarMaxW)
	saved(sidebarMaxW)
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

func TestSizeSlidersFitTheSmallestWindow(t *testing.T) {
	h := sizedThread(t)
	h.resize(minLayoutW, 1900)
	h.a.setTextSize(len(textSizes) - 1)
	h.a.openSettings()
	h.a.redraw()
	h.settle()
	for _, name := range []string{"Font size", "Thread size"} {
		slider, ok := h.tt.AccessByRole(ui.RoleSlider, name)
		if !ok {
			t.Fatalf("no slider %q", name)
		}
		b := slider.Bounds
		if b.X < h.a.sidebarRoom() || b.X+b.W > minLayoutW-12 || b.W < 50 {
			t.Errorf("the %s slider is at %v in a window %d wide", name, b, minLayoutW)
		}
	}
	h.snapshot("sizes-settings-smallest-window")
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
				h.inOrder(window.w, "Search", "Filter threads")
				h.click("Fix the bug")
				h.openSettings()
				h.snapshot(name + "-settings")
				h.click("Back")
			}
			if !strings.Contains(strings.Join(h.tt.Texts(), "\n"), longTitle) {
				t.Error("the long title is gone")
			}
		})
	}
}
