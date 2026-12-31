package app

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/transfer"

	"github.com/egoist/mygo/ui"
)

func (h *harness) pictureItem(picture, item string) {
	h.t.Helper()
	if err := h.tt.RightClick(picture); err != nil {
		h.t.Fatal(err)
	}
	if err := h.tt.ChooseMenuItem(item); err != nil {
		h.t.Fatal(err)
	}
	h.settle()
}

func (h *harness) copiedPicture() image.Image {
	h.t.Helper()
	data, err := h.tt.ClipboardData().Read(transfer.PNG)
	if err != nil {
		h.t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		h.t.Fatal(err)
	}
	return img
}

func TestPictureIsCopiedAndSavedWhole(t *testing.T) {
	data := plotPNG(1600, 900) // the timeline keeps a smaller one
	h := imageHarness(t, data)
	h.stale = true // a toast is an event, not state
	h.thread("t1", threadSnap{items: replyItems("![The plot](/w/out/my%20plot.png)")})
	h.settle()
	h.pictureItem("Open The plot", "Copy Image")
	if b := h.copiedPicture().Bounds(); b.Dx() != 1600 || b.Dy() != 900 {
		t.Fatalf("copied %v", b)
	}
	h.shows("Image copied")

	to, offered := filepath.Join(t.TempDir(), "kept.png"), ""
	h.a.opts.SaveFile = func(name string) (string, error) { offered = name; return to, nil }
	h.pictureItem("Open The plot", "Save Image…")
	if got, err := os.ReadFile(to); err != nil || !bytes.Equal(got, data) || offered != "my plot.png" {
		t.Fatalf("saved %d bytes, %v, offered as %q", len(got), err, offered)
	}
	h.shows("Saved as kept.png")

	h.click("Open The plot")
	h.settle()
	h.snapshot("image-viewer-buttons")
	h.tt.SetClipboard("")
	h.click("Copy image")
	h.copiedPicture()
	h.a.opts.SaveFile = func(string) (string, error) { return "", errors.New("no dialog") }
	h.click("Save image…")
	h.shows("Could not save the image: no dialog")
}

func TestSaveThatIsCancelledSaysNothing(t *testing.T) {
	h := imageHarness(t, plotPNG(20, 20))
	h.thread("t1", threadSnap{items: replyItems("![The plot](/w/plot.png)")})
	h.settle()
	h.a.opts.SaveFile = func(string) (string, error) { return "", nil }
	h.pictureItem("Open The plot", "Save Image…")
	if h.tt.HasText("Saved as") || h.tt.HasText("Could not save") {
		t.Fatalf("%q", h.tt.Texts())
	}
}

func TestDiagramIsCopied(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.stale = true
	h.thread("t1", threadSnap{items: replyItems(fencedDiagram(sampleDiagram(t, "flowchart")))})
	h.settle()
	h.pictureItem("Open diagram", "Copy Image")
	if b := h.copiedPicture().Bounds(); b.Dx() < 100 {
		t.Fatalf("copied %v", b)
	}
}

// A phone stores a photo as its sensor lies and says in Exif how to turn it.
func TestCopiedPhotoIsUpright(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 64, 32))
	for y := range 32 {
		for x := range 64 {
			img.Set(x, y, color.White)
			if x < 16 && y < 16 {
				img.Set(x, y, color.Black)
			}
		}
	}
	var plain bytes.Buffer
	if err := jpeg.Encode(&plain, img, nil); err != nil {
		t.Fatal(err)
	}
	for orientation, corner := range map[byte]image.Point{
		1: {0, 0}, 2: {63, 0}, 3: {63, 31}, 4: {0, 31}, 5: {0, 0}, 6: {31, 0}, 7: {31, 63}, 8: {0, 63},
	} {
		exif := append([]byte{0xff, 0xe1, 0, 34}, "Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00"...)
		exif = append(exif, orientation, 0, 0, 0, 0, 0, 0)
		photo := append(append([]byte{0xff, 0xd8}, exif...), plain.Bytes()[2:]...)
		if got := jpegOrientation(photo); got != int(orientation) {
			t.Fatalf("read %d, want %d", got, orientation)
		}
		data, err := toPNG(photo)
		if err != nil {
			t.Fatal(err)
		}
		got, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if want, err := ui.DecodeBitmap(photo); err != nil {
			t.Fatal(err)
		} else if w, h := want.Size(); got.Bounds().Dx() != w || got.Bounds().Dy() != h {
			t.Fatalf("%d: %v, shown as %dx%d", orientation, got.Bounds(), w, h)
		}
		if r, _, _, _ := got.At(corner.X, corner.Y).RGBA(); r > 0x4000 {
			t.Errorf("%d: the dark corner is not at %v", orientation, corner)
		}
	}
	for n := range plain.Len() {
		jpegOrientation(plain.Bytes()[:n]) // a cut file must not panic
	}
}

func TestPictureNames(t *testing.T) {
	data := plotPNG(2, 2)
	for name, want := range map[string]string{
		"a.PNG": "a.PNG", "Tool image 1": "Tool image 1.png", "a/b": "a-b.png", "": "image.png", "v1.2": "v1.2.png", "..x.jpg": "x.jpg",
	} {
		if got := pictureName(name, data); got != want {
			t.Errorf("%q became %q, want %q", name, got, want)
		}
	}
	if got := pictureName("logo", []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="4" height="4"/>`)); got != "logo.svg" {
		t.Errorf("an SVG became %q", got)
	}
}
