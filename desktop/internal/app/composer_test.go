package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

func writeFile(t *testing.T, name string, size int) string {
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, make([]byte, size), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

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

func TestImagesUploadWithTheMessage(t *testing.T) {
	h := openThread(t, threadSnap{})
	persisted := map[string]any{"type": "image", "id": "att-1", "name": "shot.png", "mimeType": "image/png", "sizeBytes": 3}
	fail := errors.New("disk full")
	h.b.reply["assets.persistChatAttachments"] = func(p map[string]any) (any, error) {
		if fail != nil {
			return nil, fail
		}
		return map[string]any{"attachments": []any{persisted}}, nil
	}
	h.picked = []string{writeFile(t, "shot.png", 3)}
	h.click("Attach images")
	h.snapshot("composer-attachment")
	if !h.tt.HasText("shot.png") {
		t.Fatalf("no chip: %q", h.tt.Texts())
	}

	h.click("Message")
	h.tt.Type("look")
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if h.b.last("dispatch") != nil || !h.tt.HasText("shot.png") || h.a.draftText(envID+"/t1") != "look" {
		t.Fatalf("failed upload: dispatched %v, texts %q", h.b.last("dispatch"), h.tt.Texts())
	}

	fail = nil
	h.click("Send")
	up := h.b.last("assets.persistChatAttachments")
	atts, _ := up["attachments"].([]any)
	if len(atts) != 1 || atts[0].(map[string]any)["dataUrl"] != "data:image/png;base64,AAAA" || up["threadId"] != "t1" {
		t.Fatalf("uploaded %v", up)
	}
	cmd := h.b.last("dispatch")
	sent, _ := cmd["attachments"].([]any)
	if len(sent) != 1 || sent[0].(map[string]any)["id"] != "att-1" || cmd["messageId"] != up["messageId"] {
		t.Fatalf("dispatched %v", cmd)
	}
	if h.tt.HasText("shot.png") {
		t.Fatal("chip kept after sending")
	}
}

func TestNewThreadUploadsUnderItsOwnID(t *testing.T) {
	h := newHarness(t, true, nil)
	h.b.opts.OnConfig(json.RawMessage(twoModels))
	h.shell([]state.Project{project}, nil, 1)
	h.b.reply["assets.persistChatAttachments"] = func(map[string]any) (any, error) {
		return map[string]any{"attachments": []any{map[string]any{"id": "a"}}}, nil
	}
	h.b.reply["orchestration.launchThread"] = func(p map[string]any) (any, error) {
		return map[string]any{"threadId": p["threadId"]}, nil
	}
	h.click("New thread")
	h.picked = []string{writeFile(t, "a.webp", 1)}
	h.click("Attach images")
	h.click("Message")
	h.tt.Type("hi")
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	up, launch := h.b.last("assets.persistChatAttachments"), h.b.last("orchestration.launchThread")
	if up == nil || launch == nil || up["threadId"] != launch["threadId"] {
		t.Fatalf("upload %v launch %v", up, launch)
	}
	if msg := launch["initialMessage"].(map[string]any); len(msg["attachments"].([]any)) != 1 || msg["messageId"] != up["messageId"] {
		t.Fatalf("initial message %v", msg)
	}
}

func TestPickerRejectsWhatTheServerWouldNot(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.picked = []string{writeFile(t, "notes.txt", 1)}
	h.click("Attach images")
	if !strings.Contains(h.a.sendErr, "not a PNG") || len(h.a.attachments) != 0 {
		t.Fatalf("err %q atts %v", h.a.sendErr, h.a.attachments)
	}
	h.picked = []string{writeFile(t, "big.png", maxImageBytes+1)}
	h.click("Attach images")
	if !strings.Contains(h.a.sendErr, "over 10 MB") {
		t.Fatalf("err %q", h.a.sendErr)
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
