package app

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// uploads is a server's upload endpoint.
type uploads struct {
	status int
	url    string
	bodies []string // of those it took
}

func (h *harness) takeUploads() *uploads {
	up := &uploads{status: 204}
	n := 0
	h.b.reply["attachments.createUploadUrl"] = func(map[string]any) (any, error) {
		n++
		return map[string]any{"attachmentId": "pending-" + string(rune('0'+n)), "relativeUrl": "/api/attachments/upload/tok", "expiresAt": 1}, nil
	}
	h.a.opts.HTTP = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(r.Body)
		if err != nil || int64(len(body)) != r.ContentLength {
			h.t.Errorf("body of %d bytes, said %d: %v", len(body), r.ContentLength, err)
		}
		if up.status == 204 {
			up.url = r.URL.String()
			up.bodies = append(up.bodies, string(body))
		} else {
			n = 0
		}
		return &http.Response{StatusCode: up.status, Status: http.StatusText(up.status), Body: bytesBody([]byte("Failed to persist upload."))}, nil
	})}
	return up
}

func writeFile(t *testing.T, name string, size int) string {
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, make([]byte, size), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestImagesUploadWithTheMessage(t *testing.T) {
	h := openThread(t, threadSnap{})
	up := h.takeUploads()
	up.status = 500
	h.picked = []string{writeFile(t, "shot.png", 3)}
	h.click("Attach files")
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

	up.status = 204
	h.click("Send")
	if len(up.bodies) != 1 || up.bodies[0] != "\x00\x00\x00" || up.url != "http://box:3773/api/attachments/upload/tok" {
		t.Fatalf("uploaded %+v", up)
	}
	sent, _ := h.b.last("dispatch")["attachments"].([]any)
	want := map[string]any{"type": "image", "id": "pending-1", "name": "shot.png", "mimeType": "image/png", "sizeBytes": 3.0}
	if len(sent) != 1 || !reflect.DeepEqual(sent[0], want) {
		t.Fatalf("dispatched %v", sent)
	}
	if h.tt.HasText("shot.png") {
		t.Fatal("chip kept after sending")
	}
}

func TestNewThreadStartsWithItsFiles(t *testing.T) {
	h := newHarness(t, true, nil)
	h.b.opts.OnConfig(json.RawMessage(twoModels))
	h.shell([]state.Project{project}, nil, 1)
	h.takeUploads()
	h.b.reply["orchestration.launchThread"] = func(p map[string]any) (any, error) {
		return map[string]any{"threadId": p["threadId"]}, nil
	}
	h.click("New thread")
	h.picked = []string{writeFile(t, "a.webp", 1), writeFile(t, "report.pdf", 2)}
	h.click("Attach files")
	h.click("Message")
	h.tt.Type("hi")
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	launch := h.b.last("orchestration.launchThread")
	if launch == nil || launch["threadId"] == nil {
		t.Fatalf("launch %v", launch)
	}
	atts := launch["initialMessage"].(map[string]any)["attachments"].([]any)
	if len(atts) != 2 || atts[0].(map[string]any)["type"] != "image" || atts[1].(map[string]any)["type"] != "file" || atts[1].(map[string]any)["mimeType"] != "application/pdf" {
		t.Fatalf("attachments %v", atts)
	}
}

func TestRefusedFilesAreNamedWithTheReason(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "src")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	locked := writeFile(t, "locked.txt", 1)
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	big := writeFile(t, "big.zip", 1)
	if err := os.Truncate(big, maxFileBytes+1); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		folder:                                   "src is a folder",
		locked:                                   "locked.txt could not be read: permission denied",
		filepath.Join(t.TempDir(), "gone.md"):    "gone.md could not be read: no such file",
		big:                                      "big.zip is over 50 MB",
		writeFile(t, "big.png", maxImageBytes+1): "big.png is over 10 MB",
		writeFile(t, "none.txt", 0):              "none.txt is empty",
	} {
		h := openThread(t, threadSnap{})
		h.tt.DropFiles(h.overMessage(), path)
		h.settle()
		if !h.tt.HasText("Not attached: "+want) || len(h.a.attachments) != 0 {
			t.Errorf("said %q, want %q", h.a.sendErr, want)
		}
	}
}

func TestOnlyAsManyFilesAsAMessageTakes(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.stale = true // so many chips scroll
	for range maxAttachments + 2 {
		h.picked = append(h.picked, writeFile(t, "n.txt", 1))
	}
	h.click("Attach files")
	if n := len(h.a.attachments[draftKeyT1]); n != maxAttachments || !h.tt.HasText("Not attached: 2 files over the 100 a message takes") {
		t.Fatalf("attached %d, said %q", n, h.a.sendErr)
	}
	// What the stash brings back can still go over.
	h.write("look")
	h.a.attachments[draftKeyT1] = append(h.a.attachments[draftKeyT1], attachment{id: 1000, name: "x.txt", size: 1})
	h.settle()
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if h.b.last("dispatch") != nil || !h.tt.HasText("Remove 1 to send it") {
		t.Fatalf("sent %v, texts %q", h.b.last("dispatch"), h.tt.Texts())
	}
}

// overMessage is where the message box shows.
func (h *harness) overMessage() ui.Point {
	h.t.Helper()
	r, ok := h.tt.Find("Message")
	if !ok {
		h.t.Fatalf("no message box: %q", h.tt.Texts())
	}
	return r.Center()
}

func (h *harness) attached(key string) []string {
	var names []string
	for _, at := range h.a.attachments[key] {
		names = append(names, at.name)
	}
	return names
}

func TestDroppedImageGoesWithTheMessage(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.takeUploads()
	if !h.tt.DropFiles(h.overMessage(), writeFile(t, "shot.png", 3)) {
		t.Fatal("the composer did not take the file")
	}
	h.settle()
	if !h.tt.HasText("shot.png") {
		t.Fatalf("no chip: %q", h.tt.Texts())
	}
	h.click("Message")
	h.tt.Type("look")
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	sent, _ := h.b.last("dispatch")["attachments"].([]any)
	if len(sent) != 1 || sent[0].(map[string]any)["id"] != "pending-1" {
		t.Fatalf("dispatched %v", h.b.last("dispatch"))
	}
}

// The user must not have to pick the good files out again, and has to learn
// which ones the agent will not see.
func TestMixedFilesKeepTheGoodAndNameTheRest(t *testing.T) {
	dir := t.TempDir()
	files := []string{dir, writeFile(t, "b.png", 1), writeFile(t, "big.png", maxImageBytes+1), writeFile(t, "a.log", 1)}
	many := append(slices.Clone(files), writeFile(t, "c.txt", 0), writeFile(t, "d.txt", 0), writeFile(t, "e.txt", 0))
	folder := filepath.Base(dir) + " is a folder"
	for name, add := range map[string]func(*harness, []string){
		"dropped": func(h *harness, files []string) { h.tt.DropFiles(h.overMessage(), files...); h.settle() },
		"picked":  func(h *harness, files []string) { h.picked = files; h.click("Attach files") },
	} {
		t.Run(name, func(t *testing.T) {
			for _, c := range []struct {
				files []string
				err   string
			}{
				{files, "Not attached: " + folder + "; big.png is over 10 MB, the most for an image"},
				{many, "Not attached: " + folder + "; big.png is over 10 MB, the most for an image; c.txt is empty; and 2 more"},
			} {
				h := openThread(t, threadSnap{})
				add(h, c.files)
				if got := h.attached(draftKeyT1); !slices.Equal(got, []string{"b.png", "a.log"}) {
					t.Errorf("attached %q", got)
				}
				if !h.tt.HasText(c.err) {
					t.Errorf("said %q, want %q", h.a.sendErr, c.err)
				}
				if got := h.a.draftText(draftKeyT1); got != "" {
					t.Errorf("wrote %q in the draft", got)
				}
			}
		})
	}
}

func TestDropStaysWithTheDraftItWasMadeOn(t *testing.T) {
	h := newHarness(t, true, nil)
	h.b.opts.OnConfig(json.RawMessage(twoModels))
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix the bug"}}, 1)
	h.click("New thread")
	h.tt.DropFiles(h.overMessage(), writeFile(t, "shot.png", 1))
	// The image is loaded, but the app hears of it only once it settles.
	if err := h.tt.Click("Fix the bug"); err != nil {
		t.Fatal(err)
	}
	if len(h.a.attachments) != 0 {
		t.Fatal("attached before the thread changed")
	}
	h.settle()
	if h.a.page != pageThread || h.tt.HasText("shot.png") {
		t.Fatalf("page %v shows %q", h.a.page, h.tt.Texts())
	}
	h.click("New thread")
	if !h.tt.HasText("shot.png") {
		t.Fatalf("the new thread's draft lost the image: %q", h.tt.Texts())
	}
}

func TestComposerShowsItTakesFiles(t *testing.T) {
	h := openThread(t, threadSnap{})
	look := func() []byte { h.tt.Frame(); return h.tt.Image().Pix }
	plain := look()
	if !h.tt.DragFiles(h.overMessage()) || bytes.Equal(look(), plain) {
		t.Fatal("no mark while files are over the composer")
	}
	h.snapshot("composer-files-over")
	h.tt.DragFilesOut()
	if !bytes.Equal(look(), plain) {
		t.Fatal("the mark stayed after the files left")
	}
	h.tt.DropFiles(h.overMessage(), writeFile(t, "shot.png", 1))
	h.settle()
	dropped := look()
	h.tt.DragFiles(h.overMessage())
	h.tt.DragFilesOut()
	if !bytes.Equal(look(), dropped) {
		t.Fatal("the mark stayed after the drop")
	}
}

func TestFilesDropAnywhereOnTheWindow(t *testing.T) {
	h := openThread(t, threadSnap{})
	sidebar := ui.Point{X: 20, Y: 400}
	if !h.tt.DragFiles(sidebar) {
		t.Fatal("the sidebar does not take files")
	}
	h.tt.Frame()
	if !h.tt.HasText("Drop to attach") {
		t.Fatalf("no sign of where they go: %q", h.tt.Texts())
	}
	h.tt.DropFiles(sidebar, writeFile(t, "trace.log", 2048))
	h.settle()
	if h.tt.HasText("Drop to attach") || !h.tt.HasText("trace.log") || !h.tt.HasText("2 KB") {
		t.Fatalf("after the drop: %q", h.tt.Texts())
	}
	h.click("Remove trace.log")
	if len(h.a.attachments) != 0 || h.tt.HasText("trace.log") {
		t.Fatal("the file cannot be removed")
	}
}

func TestDropWithoutAMessageBoxSaysWhatToDo(t *testing.T) {
	h := newHarness(t, true, nil)
	h.stale = true // a new view does not have the toast
	h.shell([]state.Project{project}, nil, 1)
	h.tt.DropFiles(ui.Point{X: 600, Y: 400}, writeFile(t, "a.txt", 1))
	h.settle()
	if !h.tt.HasText("Open a thread") || len(h.a.attachments) != 0 {
		t.Fatalf("texts %q", h.tt.Texts())
	}
}

func TestPastedFilesAttachInPlaceOfTheirPaths(t *testing.T) {
	h := openThread(t, threadSnap{})
	files, err := transfer.FileData(writeFile(t, "a.pdf", 1), writeFile(t, "b.csv", 1))
	if err != nil {
		t.Fatal(err)
	}
	h.click("Message")
	h.tt.SetClipboardData(files)
	h.tt.Key(ui.Cmd, ui.KeyV)
	h.settle()
	if got := h.attached(draftKeyT1); !slices.Equal(got, []string{"a.pdf", "b.csv"}) || h.a.draftText(draftKeyT1) != "" {
		t.Fatalf("attached %q, said %q, wrote %q", got, h.a.sendErr, h.a.draftText(draftKeyT1))
	}
}

// The user may move or change the file before the message goes, even days later.
func TestAttachedFileOutlivesTheOriginal(t *testing.T) {
	h := draftHarness(t)
	h.write("read this")
	path := writeFile(t, "notes.txt", 5)
	h.picked = []string{path}
	h.click("Attach files")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	h.key(ui.Cmd, ui.KeyS)
	h.relaunch()
	h.stale = true
	h.click("Stashed messages (1)")
	h.shows("1 file")
	h.click("Bring back read this")
	h.shows("notes.txt", "5 B")
	up := h.takeUploads()
	h.click("Send")
	if len(up.bodies) != 1 || up.bodies[0] != string(make([]byte, 5)) {
		t.Fatalf("uploaded %q, said %q", up.bodies, h.a.sendErr)
	}
	if files := draftFiles(t, h); len(files) != 1 {
		t.Fatalf("the sent file stays on disk: %q", files)
	}
}

// A file gone before its copy was made must not cost the user their drafts.
func TestAVanishedFileDoesNotStopDraftsFromBeingSaved(t *testing.T) {
	h := draftHarness(t)
	h.stale = true // a new view does not have the toast
	h.a.opts.after = func(time.Duration, func()) {}
	h.write("keep me")
	path := writeFile(t, "gone.txt", 1)
	h.picked = []string{path}
	h.click("Attach files")
	os.Remove(path)
	h.a.Stop()
	h.relaunch()
	if got := h.a.draftText(draftKeyT1); got != "keep me" {
		t.Fatalf("draft %q", got)
	}
}

func TestChangedFileIsNotSentAsIfItWereTheOneAttached(t *testing.T) {
	h := openThread(t, threadSnap{})
	up := h.takeUploads()
	path := writeFile(t, "a.txt", 1)
	h.picked = []string{path}
	h.click("Attach files")
	if err := os.WriteFile(path, []byte("more"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.write("look")
	h.click("Send")
	if len(up.bodies) != 0 || h.b.last("dispatch") != nil || !h.tt.HasText("a.txt has changed since") || h.a.draftText(draftKeyT1) != "look" {
		t.Fatalf("uploaded %q, texts %q", up.bodies, h.tt.Texts())
	}
}

func TestSentFilesCanBeDownloaded(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.b.reply["assets.createUrl"] = func(map[string]any) (any, error) {
		return map[string]any{"relativeUrl": "/api/assets/tok.sig/report.pdf", "expiresAt": 1}, nil
	}
	h.thread("t1", threadSnap{items: []any{
		map[string]any{"id": "i1", "type": "user_message", "text": "Summarize these", "attachments": []any{
			map[string]any{"type": "file", "id": "att-1", "name": "report.pdf", "mimeType": "application/pdf", "sizeBytes": 3 << 20},
			map[string]any{"type": "file", "id": "att-2", "name": longFile + ".log", "mimeType": "text/plain", "sizeBytes": 900},
		}},
	}})
	h.shows("report.pdf", "3.0 MB", "900 B")
	h.picked = []string{writeFile(t, "settlement-2026.csv", 48<<10), writeFile(t, "trace.log", 700)}
	h.click("Attach files")
	h.snapshot("files")
	h.tt.DragFiles(h.overMessage())
	h.tt.Frame()
	h.snapshot("files-dragged")
	h.tt.DragFilesOut()
	h.resize(480, 360)
	h.snapshot("files-small")
	h.resize(1100, 760)
	h.click("Download report.pdf")
	res, _ := h.b.last("assets.createUrl")["resource"].(map[string]any)
	if res["attachmentId"] != "att-1" || res["disposition"] != "attachment" {
		t.Fatalf("asked for %v", res)
	}
	if got := h.tt.OpenedURLs(); !slices.Equal(got, []string{"http://box:3773/api/assets/tok.sig/report.pdf"}) {
		t.Fatalf("opened %q", got)
	}
}

func TestTooLongMessageStaysInTheBox(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.stale = true // a view made anew is not scrolled
	h.click("Message")
	text := strings.Repeat("😀", maxMessageChars/2) // two UTF-16 units each
	h.a.draft(draftKeyT1).Set(text)
	h.settle()
	if h.tt.HasText("over the limit") {
		t.Fatal("the longest message is refused")
	}
	text += strings.Repeat("a", 1234)
	h.a.draft(draftKeyT1).Set(text)
	h.settle()
	h.shows("This message is 1,234 characters over the limit of 120,000. Shorten or split it to send it.")
	h.snapshot("message-too-long")
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if h.b.last("dispatch") != nil || h.a.draftText(draftKeyT1) != text {
		t.Fatal("it was sent, or the draft is lost")
	}
}

func TestQuotesCountTowardsTheLength(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.stale = true
	h.a.draft(draftKeyT1).Set(strings.Repeat("abcd ", maxMessageChars/5-20) + "end")
	comment := ui.NewSignal("")
	h.a.quotes[draftKeyT1] = []quote{{Citation: state.Citation{EnvironmentID: envID, ThreadID: "t1", MessageID: "m1", Text: "x"}, id: 1, comment: comment}}
	h.settle()
	h.shows("over the limit of 120,000")
}
