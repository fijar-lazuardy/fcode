package app

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

func TestFilesGoWithoutAText(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.takeUploads()
	if h.offered("Send") {
		t.Fatal("Send offered for nothing")
	}
	h.picked = []string{writeFile(t, "report.pdf", 3)}
	h.click("Attach files")
	h.click("Send")
	sent := h.b.lastOfType("message.dispatch")
	if sent == nil || sent["text"] != attachmentsOnly || len(sent["attachments"].([]any)) != 1 {
		t.Fatalf("sent %v", sent)
	}
	// What stands in for the text is for the agent.
	items := replyItems("I see.")
	items[0].(map[string]any)["text"] = attachmentsOnly
	items[0].(map[string]any)["attachments"] = []any{map[string]any{"type": "file", "id": "x", "name": "report.pdf", "mimeType": "application/pdf", "sizeBytes": 3}}
	h.thread("t1", threadSnap{items: items})
	h.shows("report.pdf")
	h.hides("User attached")
	h.snapshot("files-only")
}

func TestAThreadOfFilesAloneIsNamedAfterThem(t *testing.T) {
	h := newHarness(t, true, nil)
	h.b.opts.OnConfig([]byte(twoModels))
	h.shell([]state.Project{project}, nil, 1)
	h.takeUploads()
	h.click("New thread")
	h.picked = []string{writeFile(t, "report.pdf", 3)}
	h.click("Attach files")
	h.click("Send")
	launch := h.b.last("orchestration.launchThread")
	if launch["title"] != "report.pdf" || launch["initialMessage"].(map[string]any)["text"] != attachmentsOnly {
		t.Fatalf("launched %v", launch)
	}
}

// holdUploads has uploads wait until the test lets each through.
func (h *harness) holdUploads() (started chan string, let chan struct{}) {
	h.takeUploads()
	for _, p := range h.a.envs[0].shell.Projects { // no icons to load meanwhile
		h.a.projectIcons[projectPictureKey(h.a.envs[0], p)] = &projectPicture{}
	}
	started, let = make(chan string), make(chan struct{})
	h.a.opts.spawn = func(fn func()) { go fn() }
	h.a.opts.HTTP = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		started <- r.URL.Path
		select {
		case <-let:
			return &http.Response{StatusCode: 204, Body: bytesBody(nil)}, nil
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
	})}
	return started, let
}

// background waits for everything started so far to be handed back.
func (h *harness) background() (wait func()) {
	done := make(chan struct{})
	h.a.opts.spawn = func(fn func()) {
		go func() { fn(); close(done) }()
	}
	return func() { <-done; h.settle() }
}

func TestAnUploadShowsHowFarItIsAndCanBeCancelled(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.picked = []string{writeFile(t, "a.pdf", 1), writeFile(t, "b.pdf", 1), writeFile(t, "c.pdf", 1)}
	h.click("Attach files")
	h.write("look")
	started, let := h.holdUploads()
	wait := h.background()
	h.click("Send")
	<-started
	h.settle()
	h.shows("Uploading 1 of 3…")
	let <- struct{}{}
	<-started
	h.settle()
	h.shows("Uploading 2 of 3…")
	h.snapshot("uploading")
	h.resize(480, 360)
	h.snapshot("uploading-small")
	h.resize(1100, 760)
	h.click("Cancel the upload")
	wait()
	h.hides("Uploading", "Not sent")
	if h.b.last("dispatch") != nil || len(h.a.sending) != 0 || h.a.draftText(draftKeyT1) != "look" ||
		!slices.Equal(h.attached(draftKeyT1), []string{"a.pdf", "b.pdf", "c.pdf"}) {
		t.Fatalf("dispatched %v, sending %v, wrote %q, attached %q", h.b.last("dispatch"), h.a.sending, h.a.draftText(draftKeyT1), h.attached(draftKeyT1))
	}

	h.a.opts.spawn = func(fn func()) { fn() }
	h.takeUploads()
	h.click("Send")
	if h.b.lastOfType("message.dispatch")["text"] != "look" || len(h.attached(draftKeyT1)) != 0 {
		t.Fatal("cannot be sent after a cancel")
	}
}

func TestFilesGoWithAnAnswer(t *testing.T) {
	h := openThread(t, asks())
	h.a.draft(draftKeyT1).Set("a message of its own")
	up := h.takeUploads()
	h.click("Redis")
	h.picked = []string{writeFile(t, "schema.sql", 4)}
	h.click("Attach files to this answer") // the first question's
	h.snapshot("question-files")
	h.resize(480, 360)
	h.snapshot("question-files-small")
	h.resize(1100, 760)
	if len(h.attached(draftKeyT1)) != 0 {
		t.Fatal("the file is on the message too")
	}
	up.status = 500
	h.click("Submit")
	h.shows("Not answered: schema.sql could not be uploaded", "schema.sql")
	up.status = 204
	h.click("Submit")
	got := h.b.last("dispatch")
	files, _ := got["attachmentsByQuestionId"].(map[string]any)
	if got["type"] != "runtime-request.respond" || got["requestId"] != "q1" || fmt.Sprint(got["answers"]) != "map[a: b:[Redis]]" ||
		len(files) != 1 || files["a"].([]any)[0].(map[string]any)["name"] != "schema.sql" {
		t.Fatalf("answered %v", got)
	}
	for key := range h.a.attachments {
		if strings.HasPrefix(key, questionFiles) {
			t.Fatalf("%s stays", key)
		}
	}

}
