package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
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
	const git = `{"isRepo":true,"refName":"main","hasWorkingTreeChanges":true,"workingTree":{"insertions":21,"deletions":12,"files":[{"path":"%s","insertions":21,"deletions":12}]}}`
	thread := func(t *testing.T, items ...any) *harness { return openThread(t, threadSnap{items: items}) }
	panel := func(t *testing.T) (*harness, *gitPanel) {
		h := thread(t)
		h.b.reply["vcs.refreshStatus"] = func(map[string]any) (any, error) {
			return json.RawMessage(fmt.Sprintf(git, longPath)), nil
		}
		h.b.reply["projects.listEntries"] = func(map[string]any) (any, error) {
			return map[string]any{"entries": []any{
				map[string]any{"path": "dir_" + longFile, "kind": "directory"}, map[string]any{"path": longFile, "kind": "file"},
			}}, nil
		}
		h.click("Show changes panel")
		return h, h.a.getGitPanel(h.a.env(h.a.envID))
	}
	for _, tc := range []struct {
		name  string
		build func(t *testing.T) *harness
		lines [][]string // each left to right; empty for scenes only drawn
	}{
		{"project", func(t *testing.T) *harness {
			h := newHarness(t, true, nil)
			h.shell([]state.Project{{ID: "p1", Title: longName}}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix"}}, 1)
			return h
		}, [][]string{{longName, "New thread"}}},
		{"file-change", func(t *testing.T) *harness {
			return thread(t, map[string]any{"id": "f1", "type": "file_change", "status": "running", "fileName": longPath, "additions": 21, "deletions": 12})
		}, [][]string{{"Edited files: " + longPath, "+21", "-12", "· running"}}},
		{"attachment", func(t *testing.T) *harness {
			h := thread(t)
			h.a.attachments[envID+"/t1"] = []attachment{{id: 1, name: longFile}}
			return h
		}, [][]string{{longFile, "Remove " + longFile}}},
		{"changes", func(t *testing.T) *harness {
			h, _ := panel(t)
			return h
		}, [][]string{{longFile, "+21", "-12", "Comment on " + longFile}}},
		{"diff", func(t *testing.T) *harness {
			h, gp := panel(t)
			gp.source, gp.sourceIdx, gp.selectedFile = "thread", 1, longPath
			gp.turnDiffText = fmt.Sprintf("diff --git a/%[1]s b/%[1]s\n--- a/%[1]s\n+++ b/%[1]s\n@@ -1 +1 @@\n-old\n+new\n", longPath)
			h.a.parseThreadDiffFiles(gp)
			return h
		}, [][]string{{longPath, "Comment on " + longPath}}},
		{"files", func(t *testing.T) *harness {
			h, _ := panel(t)
			h.click("Files")
			return h
		}, [][]string{{"dir_" + longFile}, {longFile}}},
		{"file-view", func(t *testing.T) *harness {
			h, gp := panel(t)
			h.click("Files")
			gp.fileView.Path, gp.fileView.Contents, gp.fileView.Truncated = longPath, "package x\n", true
			return h
		}, [][]string{{longPath, "truncated"}}},
		{"issue-settings", func(t *testing.T) *harness {
			h := newHarness(t, true, nil)
			h.b.reply["issueTrackers.list"] = func(map[string]any) (any, error) {
				return json.RawMessage(`{"trackers":[{"tracker":"jira","displayName":"Jira","scopeNoun":"project","connected":true,"credential":{"label":"API token"},"scopes":[]}]}`), nil
			}
			h.shell([]state.Project{{ID: "p1", Title: longName}}, nil, 1)
			h.openSettingsPage("Source control & issues")
			return h
		}, [][]string{{longName, "Not bound"}}},
		{"devices", func(t *testing.T) *harness {
			h := newHarness(t, true, nil)
			h.openSettingsPage("Paired devices")
			h.b.push(t, subscribeAuthAccessRPC, map[string]any{"version": 1, "revision": 1, "type": "snapshot", "payload": map[string]any{
				"pairingLinks": []any{}, "clientSessions": []any{device("s2", longFile, false, false)},
			}})
			h.settle()
			return h
		}, [][]string{{longFile, "Revoke"}}},
		{"check", func(t *testing.T) *harness {
			h := thread(t)
			pp := h.a.getPRPanel(h.a.env(h.a.envID), "p1")
			pp.open, pp.selected = true, &prListEntry{ProjectID: "p1", Number: 1}
			pp.detail = &prDetail{Number: 1, Title: "x", State: "open", HeadBranch: longFile, BaseBranch: "main",
				Checks: []prCheck{{Name: longFile, Status: "success", Required: true, URL: ptr("https://example.com")}}}
			pp.activity = &prActivity{Comments: []prComment{{ID: "c", Body: "Rename this", Path: ptr(longPath), Kind: "review-comment"}}}
			return h
		}, [][]string{{longFile, "required", "Open check"}}},
		{"mention", func(t *testing.T) *harness {
			h := mentionThread(t, []map[string]any{{"path": longPath, "kind": "file"}, {"path": longName + "/a.go", "kind": "file"}})
			h.click("Message")
			h.tt.Type("@a")
			h.settle()
			return h
		}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := tc.build(t)
			h.settle()
			h.snapshot("long-" + tc.name)
			for _, line := range tc.lines {
				edge := float32(1100)
				if tc.name == "project" {
					edge = h.a.sidebarWidth
				}
				h.inOrder(edge, line...)
			}
			h.tt.SetSize(480, 760)
			h.settle()
			h.snapshot("long-" + tc.name + "-narrow")
		})
	}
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
				h.tt.SetSize(width, 760)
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
	h.tt.SetSize(480, 760)
	h.settle()
	h.snapshot("mention-long-narrow")
}
