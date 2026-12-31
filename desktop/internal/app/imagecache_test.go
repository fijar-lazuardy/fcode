package app

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"testing"
)

// pictureServer answers every asset with a picture of side pixels square, or
// with 404 while it is down.
type pictureServer struct {
	png     []byte
	down    bool
	fetched int
}

func newPictureServer(t testing.TB, side int) *pictureServer {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, side, side))); err != nil {
		t.Fatal(err)
	}
	return &pictureServer{png: buf.Bytes()}
}

func (p *pictureServer) serve(a *App, f *fakeBackend) {
	a.opts.HTTP = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		p.fetched++
		status := http.StatusOK
		if p.down {
			status = http.StatusNotFound
		}
		return &http.Response{StatusCode: status, Status: http.StatusText(status), Body: bytesBody(p.png), Header: http.Header{}}, nil
	})}
	f.reply["assets.createUrl"] = func(map[string]any) (any, error) {
		return map[string]any{"relativeUrl": "/a/tok/shot.png"}, nil
	}
}

func TestImageCacheKeepsWhatIsShown(t *testing.T) {
	h := openThread(t, threadSnap{})
	server := newPictureServer(t, shownPixels)
	server.serve(h.a, h.b)
	e := h.a.envs[0]
	ref := func(i int) imageRef { return imageRef{env: envID, id: fmt.Sprint("att-", i)} }
	// About 2 MB each, so twice the budget.
	const count = 2 * maxImageCacheBytes / (shownPixels * shownPixels * 4)
	var held []*cachedImage
	for i := range count {
		held = append(held, h.a.holdImage(e, ref(i)))
		h.settle()
	}
	if len(h.a.images) != count || h.a.imageCache.total <= maxImageCacheBytes {
		t.Fatalf("shown pictures dropped: %d of %d, %d bytes", len(h.a.images), count, h.a.imageCache.total)
	}
	for _, st := range held {
		h.a.letImageGo(st)
	}
	if h.a.imageCache.total > maxImageCacheBytes || len(h.a.images) != len(h.a.imageCache.order) {
		t.Fatalf("kept %d bytes in %d pictures", h.a.imageCache.total, len(h.a.images))
	}
	if h.a.images[ref(0).key()] != nil || h.a.images[ref(count-1).key()] == nil {
		t.Fatal("the oldest should go first")
	}
	before := server.fetched
	again := h.a.holdImage(e, ref(0))
	h.settle()
	if again.src == nil || server.fetched != before+1 {
		t.Fatalf("scrolling back did not load it again: %+v", again)
	}
}

func TestFailedImageIsTriedAgain(t *testing.T) {
	h := openThread(t, threadSnap{})
	server := newPictureServer(t, 4)
	server.serve(h.a, h.b)
	server.down = true
	e, r := h.a.envs[0], imageRef{env: envID, id: "att-1"}
	st := h.a.holdImage(e, r)
	h.settle()
	if st.err == nil || h.a.images[r.key()] != st {
		t.Fatalf("a shown failure should stay: %+v", st)
	}
	h.a.letImageGo(st)
	if h.a.images[r.key()] != nil {
		t.Fatal("kept a failure nothing shows")
	}
	server.down = false
	st = h.a.holdImage(e, r)
	h.settle()
	if st.err != nil || st.src == nil {
		t.Fatalf("not tried again: %+v", st)
	}
}

func TestTimelineImagesAreHeldWhileShown(t *testing.T) {
	h := openThread(t, threadSnap{})
	newPictureServer(t, 4).serve(h.a, h.b)
	h.thread("t1", threadSnap{items: []any{
		map[string]any{"id": "i1", "type": "user_message", "text": "see this", "attachments": []any{
			map[string]any{"type": "image", "id": "att-1", "name": "shot.png", "mimeType": "image/png", "sizeBytes": 3},
		}},
	}})
	h.settle()
	st := h.a.images[envID+"/att-1"]
	if st == nil || st.users == 0 || st.src == nil {
		t.Fatalf("a shown picture is not held: %+v", st)
	}
	h.thread("t1", threadSnap{})
	h.settle()
	if st.users != 0 {
		t.Fatalf("still held by %d views", st.users)
	}
}
