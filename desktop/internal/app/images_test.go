package app

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"strings"
	"testing"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func pngBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPasteAttachesClipboardImage(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.click("Message")
	h.tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, pngBytes(t)))))
	h.tt.Key(ui.Cmd, ui.KeyV)
	h.settle()

	atts := h.a.attachments[envID+"/t1"]
	if len(atts) != 1 || atts[0].name != "pasted-1.png" || atts[0].thumb == nil {
		t.Fatalf("attachments %+v", atts)
	}
	if !h.tt.HasText("pasted-1.png") {
		t.Fatalf("no chip: %q", h.tt.Texts())
	}
	h.snapshot("composer-paste")
}

func TestSentImagesShowInChat(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.a.opts.HTTP = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: 200,
			Body:       bytesBody(pngBytes(t)),
			Header:     http.Header{"Content-Type": {"image/png"}},
		}, nil
	})}
	h.b.reply["assets.createUrl"] = func(map[string]any) (any, error) {
		return map[string]any{"relativeUrl": "/api/assets/tok.sig/shot.png", "expiresAt": 1}, nil
	}
	h.thread("t1", threadSnap{items: []any{
		map[string]any{"id": "i1", "type": "user_message", "text": "see this", "attachments": []any{
			map[string]any{"type": "image", "id": "att-1", "name": "shot.png", "mimeType": "image/png", "sizeBytes": 3},
		}},
	}})
	h.settle()

	if res := h.b.last("assets.createUrl"); res == nil ||
		res["resource"].(map[string]any)["attachmentId"] != "att-1" {
		t.Fatalf("asset url not minted: %v", res)
	}
	st := h.a.images[envID+"/att-1"]
	if st == nil || st.err != nil || st.src == nil {
		t.Fatalf("image not loaded: %+v", st)
	}
	if h.tt.HasText("Image unavailable") {
		t.Fatalf("shown as unavailable: %q", h.tt.Texts())
	}
	h.snapshot("thread-image")
}

func TestMarkdownPreviewRendersDraft(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.click("Message")
	h.tt.Type("```go")
	h.tt.Key(ui.Shift, ui.KeyEnter)
	h.tt.Type("answer := 42")
	h.tt.Key(ui.Shift, ui.KeyEnter)
	h.tt.Type("```")
	h.settle()
	if h.tt.HasText("Preview") {
		t.Fatalf("preview shown before toggling: %q", h.tt.Texts())
	}

	h.click("Toggle Markdown preview")
	if !h.a.showPreview || !h.tt.HasText("Preview") || !h.tt.HasText("answer") {
		t.Fatalf("preview not rendered: show=%v texts=%q", h.a.showPreview, h.tt.Texts())
	}
	h.snapshot("composer-preview")

	h.click("Toggle Markdown preview")
	if h.a.showPreview || h.tt.HasText("Preview") {
		t.Fatalf("preview not hidden: %q", h.tt.Texts())
	}
}

// bytesBody wraps bytes as an HTTP response body.
func bytesBody(b []byte) *bodyReader { return &bodyReader{Reader: bytes.NewReader(b)} }

type bodyReader struct{ *bytes.Reader }

func (bodyReader) Close() error { return nil }

// Reading an image from a clipboard without one gives its text: that is not
// an image, and must reach the draft however long it is.
func TestPastedTextReachesTheDraft(t *testing.T) {
	for _, text := range []string{"hello\nworld", strings.Repeat("a line of a long log\n", 5000)} {
		h := openThread(t, threadSnap{})
		h.stale = true // a view made anew is not scrolled
		h.click("Message")
		h.tt.SetClipboard(text)
		h.tt.Key(ui.Cmd, ui.KeyV)
		h.settle()
		if got := h.a.draftText(draftKeyT1); got != text || len(h.a.attachments) != 0 {
			t.Errorf("pasted %d bytes, the draft has %d and %d attachments", len(text), len(got), len(h.a.attachments))
		}
	}
}
