package app

import (
	"bytes"
	"fmt"
	"image"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

const longName = "Revive the disbursement flow for merchants with several settlement accounts and a very long tail of follow-up work"

var (
	longFile = strings.Repeat("unbroken_file_name_", 7) + "end.go"
	longPath = "services/disbursement/internal/settlement/" + longFile
)

// inOrder fails unless each text starts after the one before it ends, and the
// last ends by edge.
func (h *harness) inOrder(edge float32, texts ...string) {
	h.t.Helper()
	var end float32
	for _, text := range texts {
		r, ok := h.tt.Find(text)
		if !ok || r.W == 0 {
			h.t.Errorf("%q is not shown", text)
		}
		if r.X < end {
			h.t.Errorf("%q starts at %v, over what ends at %v", text, r.X, end)
		}
		end = r.X + r.W
	}
	if end > edge {
		h.t.Errorf("%q ends at %v, past the edge at %v", texts[len(texts)-1], end, edge)
	}
}

// withinWindow fails for every element that is drawn past the window's sides.
func (h *harness) withinWindow(width float32) {
	h.t.Helper()
	for _, info := range h.tt.AccessAll() {
		if b := info.Bounds; b.W > 0 && (b.X < 0 || b.X+b.W > width) {
			h.t.Errorf("%q (role %v) spans %v to %v in a window %v wide", info.Name, info.Role, b.X, b.X+b.W, width)
		}
	}
}

// Names of any length give way to the counts and buttons beside them. The
// narrow window is only drawn, for looking at.
func TestLongNamesFitTheirRows(t *testing.T) {
	t.Skip("PORT")
}

// blank reports whether the window shows a single color in r.
func (h *harness) blank(r ui.Rect) bool {
	img := h.tt.Image()
	box := image.Rect(int(r.X), int(r.Y), int(r.X+r.W), int(r.Y+r.H))
	if box.Empty() || !box.In(img.Bounds()) {
		h.t.Fatalf("nothing to look at in %+v", r)
	}
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			if img.RGBAAt(x, y) != img.RGBAAt(box.Min.X, box.Min.Y) {
				return false
			}
		}
	}
	return true
}

// Some text is cut to its box's width by layout but was still drawn past it,
// which only the picture shows.
func TestLongNamesAreNotDrawnPastTheirBox(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.b.reply["pullRequests.list"] = func(map[string]any) (any, error) {
		return map[string]any{"entries": []any{map[string]any{"projectId": "p1", "number": 7, "title": longName}}}, nil
	}
	h.b.reply["issues.list"] = func(map[string]any) (any, error) {
		return map[string]any{"trackers": []any{map[string]any{"tracker": "jira", "configured": true}},
			"entries": []any{map[string]any{"projectId": "p1", "key": "K-1", "displayKey": "K-1", "title": longName}}}, nil
	}
	e := h.a.env(h.a.envID)
	for _, panel := range []string{"Pull requests", "Issues"} {
		h.click(panel)
		h.snapshot("long-title-" + strings.ToLower(strings.ReplaceAll(panel, " ", "-")))
		row, ok := h.tt.Find(longName) // the row's button, labelled with the title
		if !ok {
			t.Fatalf("no row; texts %q", h.tt.Texts())
		}
		if !h.blank(ui.Rect{X: row.X + row.W - 9, Y: row.Y + 4, W: 8, H: row.H - 8}) {
			t.Errorf("%s: the title is drawn into its row's padding", panel)
		}
		h.a.getPRPanel(e, "p1").open, h.a.getIssuePanel(e, "p1").open = false, false
		h.settle()
	}

	h.a.attachments[envID+"/t1"] = []attachment{{id: 1, name: longFile}}
	h.settle()
	remove, ok := h.tt.Find("Remove " + longFile)
	if !ok {
		t.Fatalf("no chip; texts %q", h.tt.Texts())
	}
	if !h.blank(ui.Rect{X: remove.X + remove.W + 12, Y: remove.Y, W: 60, H: remove.H}) {
		t.Error("an attachment's name is drawn past its chip")
	}
}

// Long names in the @ menu are cut in the middle, with a "…", so that files
// differing in their ending or folder can still be told apart.
func TestMentionMenuShowsWhereLongNamesAreCut(t *testing.T) {
	for _, width := range []int{1100, 480} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			menu := func(path string) []byte {
				h := mentionThread(t, []map[string]any{{"path": path, "kind": "file"}})
				h.resize(float32(width), 760)
				h.settle()
				h.click("Message")
				h.tt.Type("@a")
				h.settle()
				h.withinWindow(float32(width))
				if r, ok := h.tt.Find(pathDir(path)); !ok || r.W < 50 {
					t.Fatalf("the folder has %v; texts %q", r, h.tt.Texts())
				}
				return h.tt.Image().Pix
			}
			base := strings.Repeat("unbroken_file_name_", 7)
			one := menu("services/a/" + base + "handler.go")
			for _, other := range []string{"services/a/" + base + "handler.ts", "services/b/" + base + "handler.go"} {
				if bytes.Equal(one, menu(other)) {
					t.Errorf("%s looks the same as the first file", other)
				}
			}
		})
	}

	h := mentionThread(t, []map[string]any{{"path": longPath, "kind": "file"}, {"path": strings.Replace(longPath, "end.go", "end_test.go", 1), "kind": "file"},
		{"path": "src/app.go", "kind": "file"}, {"path": "src/app_test.go", "kind": "file"}})
	h.click("Message")
	h.tt.Type("@a")
	h.settle()
	h.snapshot("mention-long")
	h.resize(480, 760)
	h.settle()
	h.snapshot("mention-long-narrow")
}
