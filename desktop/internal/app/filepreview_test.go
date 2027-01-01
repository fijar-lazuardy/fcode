package app

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/rpc"
)

// serveFiles has the server hold files, by path, the way the real one hands
// them out: text up to 1 MB by projects.readFile, bytes by a signed URL.
func serveFiles(h *harness, files map[string][]byte) {
	gone := &rpc.FailError{Message: "No such file"}
	h.b.reply["projects.listEntries"] = func(map[string]any) (any, error) {
		var entries []any
		for path := range files {
			entries = append(entries, map[string]any{"path": path, "kind": "file"})
		}
		return map[string]any{"entries": entries}, nil
	}
	h.b.reply["projects.readFile"] = func(p map[string]any) (any, error) {
		data, ok := files[p["relativePath"].(string)]
		if !ok {
			return nil, gone
		}
		if bytes.IndexByte(data, 0) >= 0 {
			return nil, &rpc.FailError{Message: "binary", Raw: json.RawMessage(`{"failure":"binary_file"}`)}
		}
		text := data[:min(len(data), 1<<20)]
		return map[string]any{"contents": string(text), "byteLength": len(data), "truncated": len(text) < len(data)}, nil
	}
	h.b.reply["filesystem.getMetadata"] = func(p map[string]any) (any, error) {
		data, ok := files[filepath.Base(p["paths"].([]any)[0].(string))]
		if !ok {
			return map[string]any{"entries": []any{nil}}, nil
		}
		return map[string]any{"entries": []any{map[string]any{"kind": "file", "byteLength": len(data)}}}, nil
	}
	h.b.reply["assets.createUrl"] = func(p map[string]any) (any, error) {
		r := p["resource"].(map[string]any)
		if r["_tag"] != "draft-workspace-file" || r["cwd"] != "/home/u/app" || r["disposition"] != "attachment" {
			return nil, fmt.Errorf("resource %v", r)
		}
		if _, ok := files[r["path"].(string)]; !ok {
			return nil, gone
		}
		return map[string]any{"relativeUrl": "/api/assets/tok.sig/" + r["path"].(string)}, nil
	}
	h.a.opts.HTTP = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		data := files[filepath.Base(r.URL.Path)]
		return &http.Response{StatusCode: 200, ContentLength: -1, Body: io.NopCloser(bytes.NewReader(data))}, nil
	})}
}

// openFiles opens a thread's Files view on files, and the file named open.
func openFiles(t *testing.T, files map[string][]byte, open string) (*harness, *gitPanel) {
	h := openThread(t, threadSnap{})
	serveFiles(h, files)
	h.click("Show changes panel")
	h.click("Files")
	h.click(open)
	return h, h.a.getGitPanel(h.a.env(h.a.envID))
}

func (h *harness) shows(texts ...string) {
	h.t.Helper()
	for _, text := range texts {
		if !h.tt.HasText(text) {
			h.t.Errorf("no %q in %q", text, h.tt.Texts())
		}
	}
}

func plotPNG(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := range w {
		for y := range h {
			img.Set(x, y, color.RGBA{uint8(255 * x / w), uint8(255 * y / h), 160, 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

// hugePNG claims w×h pixels in a valid header.
func hugePNG(w, h uint32) []byte {
	data := plotPNG(1, 1)
	binary.BigEndian.PutUint32(data[16:], w)
	binary.BigEndian.PutUint32(data[20:], h)
	binary.BigEndian.PutUint32(data[29:], crc32.ChecksumIEEE(data[12:29]))
	return data
}

const drawing = `<svg xmlns="http://www.w3.org/2000/svg" width="120" height="60"><rect width="120" height="60" fill="#36c"/></svg>`

func notebook(cells ...any) []byte {
	raw, _ := json.Marshal(map[string]any{"nbformat": 4, "metadata": map[string]any{"language_info": map[string]any{"name": "python"}}, "cells": cells})
	return raw
}

func codeCell(source any, outputs ...any) any {
	return map[string]any{"cell_type": "code", "execution_count": 3, "source": source, "outputs": outputs}
}

func sampleNotebook() []byte {
	return notebook(
		map[string]any{"cell_type": "markdown", "source": []string{"# Settlement\n", "Rows by **day**."}},
		codeCell([]string{"import pandas as pd\n", "df.plot()"},
			map[string]any{"output_type": "stream", "text": []string{"10%\r100%\n", "\x1b[31mdone\x1b[0m\n"}},
			map[string]any{"output_type": "display_data", "data": map[string]any{"text/plain": "<Figure>", "image/png": base64.StdEncoding.EncodeToString(plotPNG(320, 160))}},
			map[string]any{"output_type": "execute_result", "execution_count": 3, "data": map[string]any{"text/html": "<script>alert(1)</script>", "text/plain": "a table"}}),
		codeCell("1/0", map[string]any{"output_type": "error", "ename": "ZeroDivisionError", "evalue": "division by zero", "traceback": []string{"\x1b[0;31mZeroDivisionError\x1b[0m: division by zero"}}),
	)
}

func TestImagePreviewIsFittedAndNeverEnlarged(t *testing.T) {
	h, gp := openFiles(t, map[string][]byte{"small.png": plotPNG(40, 20), "wide.png": plotPNG(3000, 300), "logo.svg": []byte(drawing)}, "small.png")
	h.shows("40 × 20 · ")
	if box, ok := h.tt.AccessNamed("Preview of small.png"); !ok || box.Bounds.W != 40 || box.Bounds.H != 20 {
		t.Errorf("small image shown in %+v", box.Bounds)
	}
	h.click("Back to tree")
	if gp.fileView.Preview != nil {
		t.Error("the closed file's picture is still in memory")
	}
	h.click("wide.png")
	h.shows("3000 × 300 · ") // its own size, not the one it was scaled down to
	if w, _ := ui.ImageSize(gp.fileView.Preview.image); w != maxPreviewSide {
		t.Errorf("kept %v pixels across", w)
	}
	h.click("Back to tree")
	h.click("logo.svg")
	h.shows("120 × 60 · ", "View as: Preview")
	h.filter("View as", "Source")
	if gp.fileEditorText != drawing {
		t.Errorf("source %q", gp.fileEditorText)
	}
}

// What cannot be shown says why, over the source where the file is text and
// with a way to get the file where it is not.
func TestFilesThatCannotBePreviewedSayWhy(t *testing.T) {
	long := strings.Repeat("a line of text\n", 1<<20/15+1)
	broken := plotPNG(40, 20)
	files := map[string][]byte{
		"broken.png":   broken[:len(broken)/2],
		"bomb.png":     hugePNG(50_000, 50_000),
		"big.jpg":      bytes.Repeat([]byte{1}, maxImageBytes+1),
		"unknown.bin":  {0, 1, 2},
		"report.pdf":   []byte("%PDF-1.7"),
		"broken.svg":   []byte("<svg"),
		"long.md":      []byte(long),
		"cut.ipynb":    []byte(`{"cells": [`),
		"old.ipynb":    []byte(`{"worksheets": []}`),
		"huge.ipynb":   bytes.Repeat([]byte(" "), maxImageBytes+1),
		"quotes.csv":   []byte("a,b\n1,\"open\n2,3\n"),
		"nothing.csv":  []byte("\n\n"),
		"cut.csv":      []byte("n,text\n" + long),
		"emptyfile.md": {},
	}
	for name, want := range map[string]struct {
		state string
		texts []string
	}{
		"broken.png":   {"card", []string{"Image · ", "could not be read", "Download"}},
		"bomb.png":     {"card", []string{"too many pixels"}},
		"big.jpg":      {"card", []string{"Image · 10.0 MB", "Too large"}},
		"unknown.bin":  {"card", []string{"Binary file · 3 B"}},
		"report.pdf":   {"card", []string{"PDF document · 8 B"}},
		"broken.svg":   {"text", []string{"could not be read"}},
		"long.md":      {"text", []string{"Too long", "truncated"}},
		"cut.ipynb":    {"text", []string{"could not be read"}},
		"old.ipynb":    {"text", []string{"could not be read"}},
		"huge.ipynb":   {"text", []string{"Too large", "truncated"}},
		"quotes.csv":   {"table", []string{"Quotes are out of place at line 2"}},
		"nothing.csv":  {"text", []string{"no rows"}},
		"cut.csv":      {"table", []string{"The file goes on.", "Only the first 20000 of ", "truncated"}},
		"emptyfile.md": {"empty", []string{"empty"}},
	} {
		t.Run(name, func(t *testing.T) {
			h, gp := openFiles(t, files, name)
			if got := ui.Untrack(gp.fileViewState); got != want.state {
				t.Errorf("shows %q, want %q", got, want.state)
			}
			h.shows(want.texts...)
		})
	}
}

func TestGoneFileSaysSo(t *testing.T) {
	for _, name := range []string{"notes.md", "shot.png", "report.pdf"} {
		files := map[string][]byte{"notes.md": []byte("# Hi"), "shot.png": plotPNG(4, 4), "report.pdf": []byte("%PDF")}
		h, gp := openFiles(t, files, name)
		delete(files, name)
		h.click("Refresh")
		if gp.fileView.Err == "" || gp.fileView.Preview != nil || !h.tt.HasText(gp.fileView.Err) {
			t.Errorf("%s: %+v, texts %q", name, gp.fileView, h.tt.Texts())
		}
	}
}

func TestDownloadGoesThroughASignedURL(t *testing.T) {
	files := map[string][]byte{"report.pdf": []byte("%PDF")}
	h, _ := openFiles(t, files, "report.pdf")
	if p := h.b.last("projects.readFile"); p != nil && p["relativePath"] != "t3.json" {
		t.Error("read a PDF as text")
	}
	h.click("Download")
	if got := h.tt.OpenedURLs(); !slices.Equal(got, []string{"http://box:3773/api/assets/tok.sig/report.pdf"}) {
		t.Errorf("opened %q", got)
	}
}

func TestMarkdownPreviewFetchesNothing(t *testing.T) {
	h, _ := openFiles(t, map[string][]byte{"notes.md": []byte("# Plan\n\n![a chart](https://example.com/x.png)\n\nSee [docs](docs/a.md).\n")}, "notes.md")
	h.a.opts.HTTP = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		t.Errorf("fetched %s", r.URL)
		return nil, errors.New("no")
	})}
	h.settle()
	h.shows("Plan", "a chart")
	if h.tt.HasText("# Plan") {
		t.Error("shows the source")
	}
	if h.a.md.LoadImage != nil {
		t.Error("Markdown loads images, which tells their server who reads the file")
	}
}

func TestTableReadsQuotesAndUnevenRows(t *testing.T) {
	p := tablePreview("name,note,\"a, b\"\nx,\"say \"\"hi\"\"\nthere\"\n\ny,1,2,3\n", ',', false)
	if p.kind != showsTable || p.note != "" || !slices.Equal(p.header, []string{"name", "note", "a, b", ""}) {
		t.Fatalf("%+v", p)
	}
	want := [][]string{{"x", `say "hi" there`}, {"y", "1", "2", "3"}}
	for i, r := range p.rows {
		if !slices.Equal(r.cells, want[i]) {
			t.Errorf("row %d: %q", i, r.cells)
		}
	}
	if p := tablePreview("a\tb,c\n1\t2\n", '\t', false); len(p.header) != 2 || p.header[1] != "b,c" {
		t.Errorf("TSV header %q", p.header)
	}
}

func TestTableLimits(t *testing.T) {
	wide := strings.Repeat("x,", 340) + "x\n"
	p := tablePreview(strings.Repeat(wide, 2500), ',', false)
	cells := 0
	for _, r := range p.rows {
		cells += len(r.cells)
	}
	if len(p.header) != maxTableColumns || cells > maxTableCells || !strings.Contains(p.note, "of 2499 rows") || !strings.Contains(p.note, "100 of 341 columns") {
		t.Errorf("%d columns, %d cells, note %q", len(p.header), cells, p.note)
	}
	p = tablePreview("a\n"+strings.Repeat("é", 5000)+"\n", ',', false)
	if got := p.rows[0].cells[0]; got != strings.Repeat("é", maxCellRunes)+"…" {
		t.Errorf("a long cell keeps %d bytes", len(got))
	}
}

// Only the rows in view are made, or a long table would stall the window.
func TestTableMakesOnlyRowsInView(t *testing.T) {
	var b strings.Builder
	for i := range 5000 {
		fmt.Fprintf(&b, "row-%d,%d\n", i, i)
	}
	h, _ := openFiles(t, map[string][]byte{"data.csv": []byte("name,n\n" + b.String())}, "data.csv")
	h.shows("name", "row-0", "5000 rows × 2 columns")
	if h.tt.HasText("row-300") {
		t.Error("made row 300")
	}
}

func TestNotebookShowsCellsAndOutputs(t *testing.T) {
	h, _ := openFiles(t, map[string][]byte{"plot.ipynb": sampleNotebook()}, "plot.ipynb")
	h.resize(1100, 1400)
	h.click("Back to tree") // a resize would lay out anew what loading the plot has to
	h.click("plot.ipynb")
	h.settle() // the plot, decoded once its row showed
	h.shows("Settlement", "3 cells", "In [3]", "import", "100%\ndone", "a table", "Out [3]", "ZeroDivisionError: division by zero")
	for _, bad := range []string{"alert", "10%\r", "\x1b", "<Figure>"} {
		if h.tt.HasText(bad) {
			t.Errorf("shows %q", bad)
		}
	}
	for _, width := range []float32{1100, 480} {
		h.resize(width, 1400)
		box, ok := h.tt.AccessByRole(ui.RoleImage, "Output image")
		b := box.Bounds
		if !ok || b.W > 320 || b.W != 2*b.H {
			t.Fatalf("plot at %v: %+v", width, b)
		}
		for y, drawn := range map[float32]bool{b.Y - 3: false, b.Y + 3: true, b.Y + b.H - 3: true, b.Y + b.H + 3: false} {
			if _, _, blue, _ := h.tt.Image().At(int(b.X+b.W-3), int(y)).RGBA(); (blue>>8 == 160) != drawn {
				t.Errorf("plot at %v in %+v: drawn at %v is %v", width, b, y, !drawn)
			}
		}
	}
}

func TestNotebookLimits(t *testing.T) {
	html := map[string]any{"output_type": "display_data", "data": map[string]any{"text/html": "<b>x</b>", "application/javascript": "x()"}}
	bomb := map[string]any{"output_type": "display_data", "data": map[string]any{"image/png": base64.StdEncoding.EncodeToString(hugePNG(50_000, 50_000))}}
	p := notebookPreview(notebook(codeCell(strings.Repeat("x", 3*maxNotebookText), html, bomb)))
	if n := len(p.cells[0].text); n > maxNotebookText+100 || !strings.Contains(p.cells[0].text, "cut here") {
		t.Errorf("a long cell keeps %d bytes", n)
	}
	if got := p.cells[1].text; got != "Output not shown: application/javascript, text/html" {
		t.Errorf("HTML output: %q", got)
	}
	if got := p.cells[2]; got.data != nil || !strings.Contains(got.text, "too many pixels") {
		t.Errorf("oversized plot: %+v", got)
	}
	outputs := make([]any, 2*maxNotebookRows)
	for i := range outputs {
		outputs[i] = html
	}
	p = notebookPreview(notebook(codeCell("a", outputs...), codeCell("b")))
	if empty := notebookPreview([]byte(`{"cells":[]}`)); empty.kind != showsNotebook || empty.info != "0 cells" {
		t.Errorf("a new notebook: %+v", empty)
	}
	if many := notebookPreview([]byte(`{"cells":[` + strings.Repeat(`{},`, 3*maxNotebookRows) + `{}]}`)); len(many.cells) != maxNotebookRows || many.note != "Only the first 2000 of 6001 cells show." {
		t.Errorf("%d rows, note %q", len(many.cells), many.note)
	}
	if len(p.cells) != maxNotebookRows+1 || !strings.Contains(p.cells[maxNotebookRows].text, "more outputs") || p.note != "Only the first 1 of 2 cells show." {
		t.Errorf("%d rows, note %q", len(p.cells), p.note)
	}
}

// Notebooks with plots are soon larger than what readFile returns.
func TestNotebookLargerThanAReadIsFetchedWhole(t *testing.T) {
	long := bytes.Repeat([]byte(" "), 1<<20)
	h, gp := openFiles(t, map[string][]byte{"plot.ipynb": append(long, sampleNotebook()...)}, "plot.ipynb")
	if gp.fileView.Preview.kind != showsNotebook || !gp.fileView.Truncated {
		t.Fatalf("preview %+v", gp.fileView.Preview)
	}
	h.shows("Settlement")
}

func TestCodeCannotCloseItsFence(t *testing.T) {
	if got := fenced("a\n````\nb\n", "python"); got != "`````python\na\n````\nb\n`````" {
		t.Errorf("%q", got)
	}
}

// The file opened last is the one shown, whichever kind it is and reply lands
// last, and closing one drops what is still on its way.
func TestLastOpenedPreviewWins(t *testing.T) {
	files := map[string][]byte{"a.png": plotPNG(8, 8), "b.csv": []byte("x,y\n1,2\n"), "c.md": []byte("# C")}
	for _, newestFirst := range []bool{false, true} {
		h, gp := openFiles(t, files, "c.md")
		e := h.a.env(h.a.envID)
		h.filter("View as", "Source")
		h.a.loadFileViewer(e, "/home/u/app", "a.png")
		h.a.loadFileViewer(e, "/home/u/app", "b.csv")
		h.deliver(newestFirst)
		if gp.fileView.Path != "b.csv" || gp.fileView.Preview.kind != showsTable || gp.fileView.Loading || gp.previewIdx.Peek() != 0 {
			t.Errorf("newest first %v: %+v", newestFirst, gp.fileView)
		}
		h.a.loadFileViewer(e, "/home/u/app", "a.png")
		h.a.closeFile(gp)
		h.settle()
		if gp.fileView != (openFile{}) {
			t.Errorf("a closed file came back: %+v", gp.fileView)
		}
	}
}

func TestRefreshKeepsPlaceAndChoice(t *testing.T) {
	md := func(last string) []byte { return []byte(strings.Repeat("A paragraph.\n\n", 200) + last) }
	table := func(last string) []byte { return []byte("a,b\n" + strings.Repeat("1,2\n", 500) + last) }
	nb := func(last string) []byte {
		cells := make([]any, 100)
		for i := range cells {
			cells[i] = codeCell("x = 1")
		}
		return notebook(append(cells, codeCell(last))...)
	}
	for name, content := range map[string]func(string) []byte{"a.md": md, "a.csv": table, "a.ipynb": nb} {
		files := map[string][]byte{name: content("old")}
		h, gp := openFiles(t, files, name)
		h.stale = true // the view made anew to compare with would take the scroll position over
		h.click("Back to tree")
		h.click(name)
		h.tt.Wheel(ui.Point{X: 900, Y: 500}, 0, 400, true, 0)
		h.settle()
		at := gp.previewScroll.Y()
		if at == 0 {
			t.Fatalf("%s does not scroll", name)
		}
		files[name] = content("new")
		if err := h.tt.Click("Refresh"); err != nil { // its reply is on the way
			t.Fatal(err)
		}
		if got := ui.Untrack(gp.fileViewState); got == "loading" {
			t.Errorf("%s: went while it was read again", name)
		}
		h.settle()
		if got := gp.previewScroll.Y(); got != at || !strings.Contains(gp.fileView.Contents, "new") {
			t.Errorf("%s: scrolled from %v to %v; new contents %v", name, at, got, strings.Contains(gp.fileView.Contents, "new"))
		}
		h.filter("View as", "Source")
		files[name] = content("newer")
		h.click("Refresh")
		if got := ui.Untrack(gp.fileViewState); got != "text" || !strings.Contains(gp.fileEditorText, "newer") {
			t.Errorf("%s: after the refresh of its source it shows %q", name, got)
		}
	}
}

// Every thread has a panel, but only the one in view may hold a picture.
func TestPreviewOutOfViewLeavesMemory(t *testing.T) {
	h, gp := openFiles(t, map[string][]byte{"logo.svg": []byte(drawing), "shot.png": plotPNG(40, 20)}, "shot.png")
	h.click("Hide changes panel")
	if gp.fileView.Preview != nil {
		t.Fatal("a hidden panel keeps its preview")
	}
	h.click("Show changes panel")
	h.shows("shot.png", "40 × 20 · ")
	h.openSettings()
	if gp.fileView.Preview != nil {
		t.Error("the settings page keeps the thread's preview")
	}
}

func TestImagePreviewReadsWebPAndRotatedPhotos(t *testing.T) {
	webp, _ := base64.StdEncoding.DecodeString("UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA==")
	if p, err := imagePreview(webp); err != nil || p.w != 1 || p.h != 1 {
		t.Errorf("WebP: %+v, %v", p, err)
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 40, 20)), nil); err != nil {
		t.Fatal(err)
	}
	exif := "Exif\x00\x00MM\x00*\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06\x00\x00\x00\x00\x00\x00"
	photo := buf.Bytes()[:2:2]
	photo = append(photo, 0xff, 0xe1, 0, byte(len(exif)+2))
	photo = append(append(photo, exif...), buf.Bytes()[2:]...)
	if p, err := imagePreview(photo); err != nil || p.w != 20 || p.h != 40 {
		t.Errorf("rotated photo: %+v, %v", p, err)
	}
}
