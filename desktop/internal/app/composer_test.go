package app

import (
	"image/color"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

func TestSendButtonSendsAndStopReplacesIt(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.click("Message")
	h.tt.Type("hello")
	h.click("Send")
	if cmd := h.b.last("dispatch"); cmd == nil || cmd["type"] != "message.dispatch" || cmd["text"] != "hello" {
		t.Fatalf("sent %v", cmd)
	}
	if h.a.draftText(envID+"/t1") != "" {
		t.Fatalf("draft kept %q", h.a.draftText(envID+"/t1"))
	}
	h.thread("t1", threadSnap{runs: running})
	if h.tt.HasText("Send") || !h.tt.HasText("Stop") {
		t.Fatalf("while running: %q", h.tt.Texts())
	}
}

// Someone types while the agent works: the text area must stay the same one,
// or they lose the focus and their place in the text.
func TestTypingGoesOnWhileTheThreadChanges(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.click("Message")
	h.tt.Type("helo")
	h.tt.Key(0, ui.KeyLeft)
	h.thread("t1", threadSnap{runs: []state.Run{{ID: "r1", Ordinal: 1, Status: "running"}}})
	h.tt.Type("l")
	h.settle()
	h.thread("t1", threadSnap{})
	h.tt.Type("!")
	h.settle()
	if got := h.a.draftText(envID + "/t1"); got != "hell!o" || !h.tt.Focused("Message") {
		t.Fatalf("draft %q, focused %v", got, h.tt.Focused("Message"))
	}
}

func TestComposerPopoversCloseOnNavigation(t *testing.T) {
	h := openThread(t, threadSnap{})
	openAll := func() {
		h.a.plusOpen.Set(true)
		h.a.picker.open.Set(true)
		h.a.permissions.Set(true)
		h.a.teamMenu.Set(true)
		h.a.stashOpen.Set(true)
		h.settle()
	}
	wantClosed := func(where string) {
		t.Helper()
		if h.a.plusOpen.Peek() || h.a.picker.open.Peek() || h.a.permissions.Peek() || h.a.teamMenu.Peek() || h.a.stashOpen.Peek() {
			t.Fatalf("%s left composer popovers open: plus=%v picker=%v perm=%v team=%v stash=%v",
				where, h.a.plusOpen.Peek(), h.a.picker.open.Peek(), h.a.permissions.Peek(), h.a.teamMenu.Peek(), h.a.stashOpen.Peek())
		}
	}

	openAll()
	h.a.choose(itemID("new", envID, "p1"))
	h.settle()
	wantClosed("choose(new)")

	openAll()
	h.a.openSettings()
	h.settle()
	wantClosed("openSettings")
}

func TestComposerFocusBorderClearsOnOverlay(t *testing.T) {
	h := repoThread(t)
	h.thread("t1", threadSnap{
		model: &state.ModelSelection{InstanceID: "claude", Model: "opus"},
		extra: map[string]any{"thread": map[string]any{
			"id": "t1", "title": "Fix the bug", "runtimeMode": state.FullAccess,
			"interactionMode": state.BuildMode,
			"modelSelection":  map[string]any{"instanceId": "claude", "model": "opus"},
		}},
	})
	h.resize(1100, 760)
	h.settle()

	msg := h.control("Message").Bounds
	// The composer card has 16px horizontal padding + 1px border around the textarea.
	// Sample the right border so popovers anchored on the left don't cover it.
	sampleBorder := func() color.Color {
		h.tt.Frame()
		img := h.tt.Image()
		y := int(msg.Y + msg.H/2)
		surface := img.At(int(msg.X+msg.W-2), y)
		for x := int(msg.X + msg.W + 1); x <= int(msg.X+msg.W+24) && x < img.Bounds().Max.X; x++ {
			if c := img.At(x, y); c != surface {
				return c
			}
		}
		return nil
	}

	if !h.tt.Focused("Message") {
		t.Fatal("composer did not autofocus")
	}
	focusedColor := sampleBorder()
	if focusedColor == nil {
		t.Fatal("could not sample focused composer border")
	}
	h.tt.Key(ui.Cmd, ui.KeyF)
	h.settle()
	unfocusedColor := sampleBorder()
	if unfocusedColor == nil || unfocusedColor == focusedColor {
		t.Fatalf("composer border did not clear when find bar opened: focused=%v unfocused=%v", focusedColor, unfocusedColor)
	}
	h.tt.Key(0, ui.KeyEscape)
	h.settle()

	cases := []struct {
		name   string
		dimmed bool
		open   func()
		close  func()
	}{
		{"command box", true, func() { h.tt.Key(ui.Cmd, ui.KeyK); h.settle() }, func() { h.tt.Key(0, ui.KeyEscape); h.settle() }},
		{"find bar", false, func() { h.tt.Key(ui.Cmd, ui.KeyF); h.settle() }, func() { h.tt.Key(0, ui.KeyEscape); h.settle() }},
		{"permission picker", false, func() { h.click("Permissions: Full access") }, func() { h.tt.Key(0, ui.KeyEscape); h.settle() }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h.click("Message")
			h.settle()
			if !h.tt.Focused("Message") {
				t.Fatal("composer did not refocus")
			}
			if got := sampleBorder(); got != focusedColor {
				t.Fatalf("composer border did not restore focused color: got=%v want=%v", got, focusedColor)
			}
			tc.open()
			if h.tt.Focused("Message") {
				t.Fatalf("composer kept focus while %s was open", tc.name)
			}
			got := sampleBorder()
			if tc.dimmed {
				r, _, b, _ := got.RGBA()
				if got == focusedColor || int(b>>8)-int(r>>8) > 10 {
					t.Fatalf("composer border stayed focused/blue %v while %s was open", got, tc.name)
				}
			} else if got != unfocusedColor {
				t.Fatalf("composer border got %v while %s was open, want unfocused %v (focused=%v)", got, tc.name, unfocusedColor, focusedColor)
			}
			tc.close()
		})
	}
}
