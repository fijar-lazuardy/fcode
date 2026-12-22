package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// draftHarness has thread t1 open and saves drafts to disk.
func draftHarness(t *testing.T) *harness {
	h := newHarness(t, true, nil)
	h.drafts = filepath.Join(t.TempDir(), "drafts")
	h.relaunch()
	return h
}

// relaunch starts the app again as after a crash: nothing is saved on the way
// out. Quitting is h.a.Stop() before it.
func (h *harness) relaunch() {
	h.b = &fakeBackend{reply: h.b.reply}
	h.w = &fakeWin{}
	h.start(nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix the bug"}}, 1)
	h.a.choose(itemID("thread", envID, "t1"))
	h.settle()
	h.thread("t1", threadSnap{})
}

func (h *harness) write(text string) {
	h.t.Helper()
	h.click("Message")
	h.tt.Type(text)
	h.settle()
}

func draftFiles(t *testing.T, h *harness) []string {
	t.Helper()
	entries, err := os.ReadDir(h.drafts)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestDraftSurvivesACrashAndCanBeSent(t *testing.T) {
	h := draftHarness(t)
	h.b.reply["assets.persistChatAttachments"] = func(map[string]any) (any, error) {
		return map[string]any{"attachments": []any{map[string]any{"id": "att-1"}}}, nil
	}
	h.write("look at this")
	img := filepath.Join(t.TempDir(), "shot.png")
	if err := os.WriteFile(img, pngBytes(t), 0o600); err != nil {
		t.Fatal(err)
	}
	h.picked = []string{img}
	h.click("Attach images")

	h.relaunch()
	atts := h.a.attachments[envID+"/t1"]
	if h.a.draftText(envID+"/t1") != "look at this" || len(atts) != 1 || atts[0].thumb == nil || !h.tt.HasText("shot.png") {
		t.Fatalf("restored %q, %d images, texts %q", h.a.draftText(envID+"/t1"), len(atts), h.tt.Texts())
	}

	h.click("Send")
	up := h.b.last("assets.persistChatAttachments")
	sent, _ := up["attachments"].([]any)
	if len(sent) != 1 || sent[0].(map[string]any)["sizeBytes"] != float64(len(pngBytes(t))) {
		t.Fatalf("uploaded %v", up)
	}
	if files := draftFiles(t, h); len(files) != 1 {
		t.Fatalf("the sent image stays on disk: %q", files)
	}
	h.relaunch()
	if d := h.a.draftText(envID + "/t1"); d != "" || len(h.a.attachments) != 0 {
		t.Fatalf("a sent message came back: %q, %d images", d, len(h.a.attachments))
	}
}

func TestQuittingSavesWhatAutosaveHasNotYet(t *testing.T) {
	h := draftHarness(t)
	h.a.opts.after = func(time.Duration, func()) {}
	h.write("half a thou")
	h.a.Stop()
	h.relaunch()
	if d := h.a.draftText(envID + "/t1"); d != "half a thou" {
		t.Fatalf("draft %q", d)
	}
}

// Until the server takes a message, the draft on disk is the only copy that
// outlives the app.
func TestDraftStaysOnDiskUntilTheServerHasTheMessage(t *testing.T) {
	h := draftHarness(t)
	h.write("hello")
	h.b.reply["dispatch"] = func(map[string]any) (any, error) { return nil, errors.New("gone") }
	var send func()
	h.a.opts.spawn = func(fn func()) {
		if send == nil {
			send = fn
			return
		}
		fn()
	}
	h.click("Send")
	if d, err := readDrafts(h.drafts); err != nil || !h.a.sending || d[envID+"/t1"].Text != "hello" {
		t.Fatalf("sending %v, on disk %v, %v", h.a.sending, d, err)
	}
	send()
	h.settle()
	h.relaunch()
	if d := h.a.draftText(envID + "/t1"); d != "hello" {
		t.Fatalf("draft after a failed send %q", d)
	}
}

func TestDraftsGoWithTheirThreadOrServer(t *testing.T) {
	for name, remove := range map[string]func(h *harness){
		"thread": func(h *harness) { h.a.threadAction(h.a.envs[0], "thread.delete", "t1", nil) },
		"server": func(h *harness) { h.a.removeEnv(envID) },
	} {
		t.Run(name, func(t *testing.T) {
			h := draftHarness(t)
			h.write("secret")
			remove(h)
			h.settle()
			raw, err := os.ReadFile(filepath.Join(h.drafts, draftsFile))
			if err != nil || strings.Contains(string(raw), "secret") {
				t.Fatalf("left on disk: %s, %v", raw, err)
			}
		})
	}
}

func TestUnreadableOrUnsavedDraftsAreReported(t *testing.T) {
	h := draftHarness(t)
	h.stale = true // a toast is the window's, not something the view draws
	h.write("hello")
	if err := os.WriteFile(filepath.Join(h.drafts, draftsFile), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.relaunch()
	if !h.tt.HasText("could not be read") {
		t.Fatalf("texts %q", h.tt.Texts())
	}

	h.drafts = filepath.Join(writeFile(t, "a-file", 1), "drafts")
	h.relaunch()
	h.write("hello")
	if !h.tt.HasText("not being saved") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
}
