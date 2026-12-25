package pdf

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

// makeTestPDF builds a valid two-page PDF:
// page 1 (200×100 pt) has a red rectangle on the left and a blue one on the right;
// page 2 (100×150 pt) has a green rectangle filling the page.
func makeTestPDF() []byte {
	var buf bytes.Buffer
	var offsets []int
	obj := func(body string) {
		offsets = append(offsets, buf.Len())
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", len(offsets), body)
	}
	buf.WriteString("%PDF-1.4\n")
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj("<< /Type /Pages /Kids [3 0 R 5 0 R] /Count 2 >>")
	obj("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 100] /Contents 4 0 R >>")
	stream1 := "1 0 0 rg 0 0 100 100 re f 0 0 1 rg 100 0 100 100 re f"
	obj(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream1), stream1))
	obj("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 150] /Contents 6 0 R >>")
	stream2 := "0 1 0 rg 0 0 100 150 re f"
	obj(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream2), stream2))

	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, off := range offsets {
		fmt.Fprintf(&buf, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xref)
	return buf.Bytes()
}

func TestOpenAndRenderColorsAndPages(t *testing.T) {
	ctx := context.Background()
	var eng Engine
	t.Cleanup(eng.Unload)

	before := rssAnonMB()
	t0 := time.Now()
	doc, err := eng.Open(ctx, makeTestPDF())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	openElapsed := time.Since(t0)
	if doc.PageCount() != 2 {
		t.Fatalf("PageCount = %d, want 2", doc.PageCount())
	}
	p0, p1 := doc.PageSize(0), doc.PageSize(1)
	if p0.Width != 200 || p0.Height != 100 || p1.Width != 100 || p1.Height != 150 {
		t.Fatalf("page sizes = %+v, %+v", p0, p1)
	}

	img0, err := eng.RenderPage(ctx, doc, 0, 200, 100)
	if err != nil {
		t.Fatalf("RenderPage 0: %v", err)
	}
	left := img0.RGBAAt(40, 50)
	right := img0.RGBAAt(160, 50)
	if left.R != 255 || left.G != 0 || left.B != 0 || left.A != 255 {
		t.Errorf("left pixel = %+v, want pure red RGBA(255,0,0,255)", left)
	}
	if right.R != 0 || right.G != 0 || right.B != 255 || right.A != 255 {
		t.Errorf("right pixel = %+v, want pure blue RGBA(0,0,255,255)", right)
	}

	img1, err := eng.RenderPage(ctx, doc, 1, 100, 150)
	if err != nil {
		t.Fatalf("RenderPage 1: %v", err)
	}
	mid := img1.RGBAAt(50, 75)
	if mid.R != 0 || mid.G != 255 || mid.B != 0 || mid.A != 255 {
		t.Errorf("page 2 pixel = %+v, want pure green RGBA(0,255,0,255)", mid)
	}

	loaded := rssAnonMB()
	eng.Release(doc)
	eng.Unload()
	after := rssAnonMB()
	t.Logf("open+compile=%v RssAnon before=%dMB loaded=%dMB after=%dMB", openElapsed.Round(time.Millisecond), before, loaded, after)
}

func TestCorruptPDFReturnsInvalidError(t *testing.T) {
	var eng Engine
	t.Cleanup(eng.Unload)

	for name, data := range map[string][]byte{
		"empty":     nil,
		"truncated": []byte("%PDF-1.7"),
		"garbage":   []byte("not a pdf at all"),
	} {
		if _, err := eng.Open(context.Background(), data); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: got %v, want ErrInvalid", name, err)
		}
	}
}

func TestIdleUnloadReleasesRuntimeAndCanReopen(t *testing.T) {
	ctx := context.Background()
	eng := Engine{IdleTimeout: 40 * time.Millisecond}
	t.Cleanup(eng.Unload)

	doc, err := eng.Open(ctx, makeTestPDF())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if !eng.Loaded() {
		t.Fatal("expected engine to be loaded after Open")
	}
	deadline := time.Now().Add(2 * time.Second)
	for eng.Loaded() && time.Now().Before(deadline) {
		time.Sleep(15 * time.Millisecond)
	}
	if eng.Loaded() {
		t.Fatal("expected engine to unload after IdleTimeout")
	}
	img, err := eng.RenderPage(ctx, doc, 0, 100, 50)
	if err != nil {
		t.Fatalf("RenderPage after idle unload: %v", err)
	}
	if got := img.RGBAAt(20, 25); got.R != 255 || got.B != 0 {
		t.Errorf("pixel after reload = %+v, want red", got)
	}
}

func rssAnonMB() int {
	if runtime.GOOS != "linux" {
		return -1
	}
	b, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return -1
	}
	for line := range strings.SplitSeq(string(b), "\n") {
		if strings.HasPrefix(line, "RssAnon:") {
			var kb int
			_, _ = fmt.Sscanf(line, "RssAnon: %d kB", &kb)
			return kb / 1024
		}
	}
	return -1
}
