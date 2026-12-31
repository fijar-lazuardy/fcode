package app

import (
	"math"
	"net/http"
	"testing"

	"github.com/egoist/mygo/ui"
)

func imageHarness(t *testing.T, data []byte) *harness {
	h := openThread(t, threadSnap{})
	h.a.opts.HTTP = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: bytesBody(data), Header: http.Header{"Content-Type": {"image/png"}}}, nil
	})}
	h.b.reply["assets.createUrl"] = func(map[string]any) (any, error) {
		return map[string]any{"relativeUrl": "/api/assets/tok.sig/shot.png", "expiresAt": 1}, nil
	}
	return h
}

// assetRequests counts the files asked for, besides the projects' icons.
func (h *harness) assetRequests() int {
	n := 0
	for _, s := range h.b.sent {
		if s.tag == "assets.createUrl" && asMap(s.payload["resource"])["_tag"] != "project-favicon" {
			n++
		}
	}
	return n
}

func TestAgentsPictureOpensInTheViewer(t *testing.T) {
	h := imageHarness(t, plotPNG(1600, 900))
	h.thread("t1", threadSnap{items: replyItems("Look:\n\n![The plot](/w/out/my%20plot.png)\n\nDone.")})
	h.settle()
	res := asMap(h.b.last("assets.createUrl")["resource"])
	if res["_tag"] != "media-file" || res["path"] != "/w/out/my plot.png" || res["threadId"] != "t1" {
		t.Fatalf("asked for %v", res)
	}
	h.snapshot("agent-image")
	h.click("Open The plot")
	h.settle()
	h.stale = true // a new view starts fitted
	h.shows("67%") // fitted into the window
	h.snapshot("image-viewer")
	h.key(0, ui.KeyEqual)
	h.shows("83%")
	h.click("Zoom out")
	h.shows("67%")
	h.click("Zoom out")
	h.shows("67%") // all of it shows; smaller is of no use
	h.tt.ClickCount(ui.Point{X: 550, Y: 380}, 1)
	h.tt.ClickCount(ui.Point{X: 550, Y: 380}, 2)
	h.settle()
	h.shows("100%")
	h.key(0, ui.Key0)
	h.shows("67%")
	h.key(0, ui.KeyEscape)
	h.tt.Advance(1e9)
	h.settle()
	h.hides("67%")
	if h.a.viewing.Peek() != (imageRef{}) {
		t.Fatal("still open")
	}
}

// Fetching a picture from the web by itself would tell its site who reads the
// thread.
func TestPicturesOnTheWebAreNotFetched(t *testing.T) {
	h := imageHarness(t, plotPNG(10, 10))
	h.thread("t1", threadSnap{items: replyItems("![Badge](https://example.com/badge.png)")})
	if h.assetRequests() != 0 {
		t.Fatal("fetched")
	}
	h.click("Open Badge")
	if got := h.tt.OpenedURLs(); len(got) != 1 || got[0] != "https://example.com/badge.png" {
		t.Fatalf("opened %q", got)
	}
}

func TestZoomKeepsThePointUnderThePointer(t *testing.T) {
	v := view{zoom: 0.5}.zoomAt(4, 100, -50, 0.5)
	// The part 200 right of the middle at full size was under the pointer.
	if v.zoom != 2 || math.Abs(float64(v.x+200*2-100)) > 0.01 || math.Abs(float64(v.y-100*2+50)) > 0.01 {
		t.Fatalf("%+v", v)
	}
	if got := v.zoomAt(100, 0, 0, 0.5).zoom; got != maxZoom {
		t.Fatalf("zoomed to %v", got)
	}
	if got := (view{2, 9999, 9999}).within(400, 100, 500, 500); got != (view{2, 150, 0}) {
		t.Fatalf("dragged to %+v", got)
	}
}
