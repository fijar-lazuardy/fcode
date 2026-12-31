package app

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/rpc"
)

// A workspace may hold anything, so what a preview fetches, decodes and lays
// out is bounded: files by fetchAsset, images by imageDimensions, and text by
// projects.readFile, which stops at 1 MB.
const (
	maxPreviewSide   = 1600     // pixels an open image keeps along its longer side
	maxMarkdownBytes = 64 << 10 // laid out whole, dense Markdown takes some 700 times its size
	maxTableRows     = 20_000
	maxTableColumns  = 100
	maxTableCells    = 200_000
	maxCellRunes     = 200 // of a table's cell; the source has the rest
)

// fileSource says where the viewer's file is: in or beside a workspace, or sent
// with a message.
type fileSource struct {
	cwd      string
	Path     string         // relative to cwd if below it; the name of an attached one
	attached chatAttachment // with an ID if it was sent with a message
}

// resource is the file as an asset to download.
func (src fileSource) resource() map[string]any {
	if src.attached.ID != "" {
		return src.attached.resource()
	}
	return workspaceFile(src.cwd, src.Path)
}

// openFile is the file the panel's viewer shows.
type openFile struct {
	fileSource
	Contents  string // its text; "" when it has none to show
	Truncated bool
	Loading   bool // also while it is read again, what it showed staying
	Err       string
	Preview   *filePreview // nil for plain source
	dropped   bool         // Preview went as the panel left the view
}

type previewKind string

const (
	showsSource   previewKind = "" // only the source, with a note why
	showsImage    previewKind = "image"
	showsMarkdown previewKind = "markdown"
	showsTable    previewKind = "table"
	showsNotebook previewKind = "notebook"
	showsPDF      previewKind = "pdf"
	showsMermaid  previewKind = "mermaid"
	showsCard     previewKind = "card"
)

// filePreview is a file made ready to show, and never changed after.
type filePreview struct {
	kind previewKind
	info string // such as its size
	note string // what went wrong or was left out

	image    ui.ImageSource
	w, h     float32 // the image's own size, which image may be scaled down from
	text     string  // Markdown
	header   []string
	rows     []tableRow
	sheets   []tableSheet
	sheetIdx *ui.Signal[int]
	cells    []notebookRow
	diagram  diagram
	pdf      *pdfPreview
}

type tableRow struct {
	n     int
	cells []string
}

// rasterImages are the extensions DecodeImage reads, but for SVG, a text file.
var rasterImages = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true}

// cardTypes names the files shown as a card without reading them. Other
// binary files get one once the server says they are no text.
var cardTypes = map[string]string{
	".pdf": "PDF document", ".epub": "E-book",
	".doc": "Word document", ".docx": "Word document", ".odt": "Text document",
	".xls": "Spreadsheet", ".xlsx": "Spreadsheet", ".ods": "Spreadsheet",
	".ppt": "Presentation", ".pptx": "Presentation", ".odp": "Presentation",
	".ttf": "Font", ".otf": "Font", ".woff": "Font", ".woff2": "Font",
	".mp3": "Audio", ".wav": "Audio", ".ogg": "Audio", ".flac": "Audio", ".m4a": "Audio", ".aac": "Audio", ".opus": "Audio",
	".mp4": "Video", ".mov": "Video", ".webm": "Video", ".mkv": "Video", ".m4v": "Video", ".avi": "Video",
	".zip": "Archive", ".tar": "Archive", ".gz": "Archive", ".tgz": "Archive", ".xz": "Archive", ".bz2": "Archive", ".7z": "Archive", ".rar": "Archive", ".jar": "Archive",
	".bmp": "Image", ".ico": "Image", ".avif": "Image", ".tif": "Image", ".tiff": "Image", ".heic": "Image", ".icns": "Image",
	".sqlite": "Database", ".sqlite3": "Database",
}

func fileExt(path string) string { return strings.ToLower(filepath.Ext(path)) }

// closeFile leaves the viewer, along with what is still loading for it.
func (a *App) closeFile(gp *gitPanel) {
	gp.fileViewSeq++
	if gp.fileView.Preview != nil {
		gp.fileView.Preview.pdf.close(a)
	}
	gp.fileView = openFile{}
	gp.fileSpot = nil
}

// loadFileViewer reads a file of the server's machine for the viewer.
func (a *App) loadFileViewer(e *Env, cwd, path string) {
	a.loadViewer(e, fileSource{cwd: cwd, Path: path})
}

// loadViewer reads a file for the viewer. It replaces a load still running.
// Reading the open file again keeps what shows until the reply.
func (a *App) loadViewer(e *Env, src fileSource) {
	gp := a.getGitPanel(e)
	gp.fileViewSeq++
	seq := gp.fileViewSeq
	if gp.fileView.fileSource != src {
		if gp.fileView.Preview != nil {
			gp.fileView.Preview.pdf.close(a)
		}
		gp.fileView = openFile{fileSource: src}
		gp.fileSpot = nil
		gp.previewIdx.Set(0)
		gp.previewScroll = ui.NewScrollState()
	}
	gp.fileView.Loading = true
	gp.fileView.dropped = false

	p := paletteByID(a.prefs.Palette)
	later(a, func(ctx context.Context) (openFile, error) {
		return a.readOpenFile(ctx, e, src, p)
	}, func(f openFile, err error) {
		if seq != gp.fileViewSeq {
			if f.Preview != nil {
				f.Preview.pdf.close(a)
			}
			return // another file was opened meanwhile
		}
		if err == nil && f.Preview != nil && f.Preview.kind == showsMermaid && f.Preview.diagram.raw != "" && a.prefs.Palette != p.id {
			now := paletteByID(a.prefs.Palette)
			if svg, parseErr := ui.ParseSVG([]byte(themedDiagramFor(f.Preview.diagram.raw, now))); parseErr == nil {
				f.Preview.diagram.svg, f.Preview.diagram.palette = svg, now.id
			}
		}
		if gp.fileView.Preview != nil && gp.fileView.Preview != f.Preview {
			gp.fileView.Preview.pdf.close(a)
		}
		f.fileSource, f.Err = src, friendly(err)
		switch failureOf(err) {
		case "operation_failed":
			f.Err = "This file can't be read. It may have been moved or deleted."
		case "path_not_file":
			f.Err = "This is a folder, not a file."
		}
		gp.fileView = f
	})
}

// syncPreviews lets go of the previews out of view, so that only the open
// file's is in memory, and has shown read its own again if it lost it.
func (a *App) syncPreviews(e *Env, shown *gitPanel) {
	for _, gp := range a.gitPanels {
		if f := &gp.fileView; gp != shown && f.Preview != nil {
			f.Preview.pdf.close(a)
			f.Preview, f.dropped = nil, true
		}
	}
	if shown != nil && shown.fileView.dropped {
		a.loadViewer(e, shown.fileView.fileSource)
	}
}

// readOpenFile reads a file and makes its preview, off the main thread.
func (a *App) readOpenFile(ctx context.Context, e *Env, src fileSource, p colorPalette) (openFile, error) {
	ext := fileExt(src.Path)
	if rasterImages[ext] {
		data, err := a.fetchAsset(ctx, e, src.resource())
		if errors.Is(err, errAssetTooLarge) {
			return a.fileCard(ctx, e, src, "Too large to show here.")
		}
		if err != nil {
			return openFile{}, err
		}
		p, err := imagePreview(data)
		if err != nil {
			return a.fileCard(ctx, e, src, imageFailure(err))
		}
		return openFile{Preview: p}, nil
	}
	if ext == ".pdf" {
		return a.openPDFPreview(ctx, e, src)
	}
	if ext == ".docx" || ext == ".xlsx" {
		data, err := a.fetchAsset(ctx, e, src.resource())
		if errors.Is(err, errAssetTooLarge) {
			return a.fileCard(ctx, e, src, "Too large to show here.")
		}
		if err != nil {
			return openFile{}, err
		}
		p, err := officePreview(ext, data)
		if err != nil {
			return a.fileCard(ctx, e, src, err.Error())
		}
		return openFile{Preview: p}, nil
	}
	if cardTypes[ext] != "" {
		return a.fileCard(ctx, e, src, "")
	}

	f, err := a.readText(ctx, e, src)
	if isBinaryFile(err) || errors.Is(err, errNotText) {
		return a.fileCard(ctx, e, src, "")
	}
	if errors.Is(err, errAssetTooLarge) {
		return a.fileCard(ctx, e, src, "Too large to show here.")
	}
	if err != nil {
		return openFile{}, err
	}
	if f.Contents == "" {
		return f, nil
	}
	switch ext {
	case ".svg":
		f.Preview = svgPreview(f.Contents, f.Truncated)
	case ".mmd", ".mermaid":
		f.Preview = mermaidFilePreview(&a.diagrams.engine, f.Contents, f.Truncated, p)
	case ".md", ".markdown", ".mdown", ".mkd":
		f.Preview = &filePreview{kind: showsMarkdown, text: f.Contents}
		if len(f.Contents) > maxMarkdownBytes {
			f.Preview = &filePreview{note: "Too long to preview, so this is its source."}
		}
	case ".csv":
		f.Preview = tablePreview(f.Contents, ',', f.Truncated)
	case ".tsv":
		f.Preview = tablePreview(f.Contents, '\t', f.Truncated)
	case ".ipynb":
		data := []byte(f.Contents)
		if f.Truncated { // plots soon make one larger than readFile returns
			data, err = a.fetchAsset(ctx, e, src.resource())
		}
		switch {
		case errors.Is(err, errAssetTooLarge):
			f.Preview = &filePreview{note: "Too large to preview, so this is its source."}
		case err != nil:
			f.Preview = &filePreview{note: "Could not load all of it: " + friendly(err)}
		default:
			f.Preview = notebookPreview(data)
		}
	}
	return f, nil
}

var errNotText = errors.New("the file is not text")

// maxTextBytes is how much of a text file shows, as projects.readFile has it.
const maxTextBytes = 1 << 20

// readText reads a text file, or the start of a long one.
func (a *App) readText(ctx context.Context, e *Env, src fileSource) (openFile, error) {
	if src.attached.ID != "" {
		data, err := a.fetchAsset(ctx, e, src.resource())
		if err != nil {
			return openFile{}, err
		}
		cut := len(data) > maxTextBytes
		if cut {
			end := maxTextBytes
			for end > maxTextBytes-utf8.UTFMax && !utf8.RuneStart(data[end]) {
				end--
			}
			data = data[:end]
		}
		if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
			return openFile{}, errNotText
		}
		return openFile{Contents: string(data), Truncated: cut}, nil
	}
	var res struct {
		Contents  string `json:"contents"`
		Truncated bool   `json:"truncated"`
	}
	raw, err := e.backend.Call(ctx, "projects.readFile", map[string]any{"cwd": src.cwd, "relativePath": src.Path})
	if err == nil {
		err = json.Unmarshal(raw, &res)
	}
	return openFile{Contents: res.Contents, Truncated: res.Truncated}, err
}

// workspaceFile is the asset of any file below cwd. As an attachment the
// server hands out every type of file, and browsers save it, not run it.
func workspaceFile(cwd, path string) map[string]any {
	return map[string]any{"_tag": "draft-workspace-file", "cwd": cwd, "path": path, "disposition": "attachment"}
}

func isBinaryFile(err error) bool { return failureOf(err) == "binary_file" }

// failureOf is the kind of failure a workspace request's error names, or "".
func failureOf(err error) string {
	var fail *rpc.FailError
	var detail struct {
		Failure string `json:"failure"`
	}
	if errors.As(err, &fail) {
		_ = json.Unmarshal(fail.Raw, &detail)
	}
	return detail.Failure
}

// fileCard describes a file there is no preview of.
func (a *App) fileCard(ctx context.Context, e *Env, src fileSource, note string) (openFile, error) {
	path := src.Path
	info := firstNonEmpty(cardTypes[fileExt(path)], "Binary file")
	if rasterImages[fileExt(path)] {
		info = "Image"
	}
	if src.attached.ID != "" {
		info += " · " + byteSize(src.attached.SizeBytes)
		return openFile{Preview: &filePreview{kind: showsCard, info: info, note: note}}, nil
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(src.cwd, path)
	}
	var res struct {
		Entries []*struct {
			ByteLength *int64 `json:"byteLength"`
		} `json:"entries"`
	}
	raw, err := e.backend.Call(ctx, "filesystem.getMetadata", map[string]any{"paths": []string{path}})
	if err == nil && json.Unmarshal(raw, &res) == nil && len(res.Entries) == 1 {
		switch entry := res.Entries[0]; {
		case entry == nil:
			return openFile{}, errors.New("This file is gone, or cannot be read.")
		case entry.ByteLength != nil:
			info += " · " + byteSize(*entry.ByteLength)
		}
	}
	return openFile{Preview: &filePreview{kind: showsCard, info: info, note: note}}, nil
}

func byteSize(n int64) string {
	switch {
	case n < 1<<10:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	case n < 1<<30:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
}

func imagePreview(data []byte) (*filePreview, error) {
	src, w, h, err := decodeWithin(data, maxPreviewSide)
	if err != nil {
		return nil, err
	}
	return &filePreview{kind: showsImage, image: src, w: w, h: h,
		info: fmt.Sprintf("%.0f × %.0f · %s", w, h, byteSize(int64(len(data))))}, nil
}

func imageFailure(err error) string {
	if errors.Is(err, errTooManyPixels) {
		return "It has too many pixels to show here."
	}
	return "This image could not be read."
}

func svgPreview(text string, truncated bool) *filePreview {
	if truncated {
		return &filePreview{note: "Too large to preview, so this is its source."}
	}
	p, err := imagePreview([]byte(text))
	if err != nil {
		return &filePreview{note: "This image could not be read, so this is its source."}
	}
	return p
}

// tablePreview reads CSV or TSV. It takes quotes out of place as text, as
// spreadsheets do, and says so, for one left open swallows the rows after it.
func tablePreview(text string, comma rune, truncated bool) *filePreview {
	read := func(lazy bool, row func([]string) bool) error {
		r := csv.NewReader(strings.NewReader(text))
		r.Comma, r.LazyQuotes, r.FieldsPerRecord, r.ReuseRecord = comma, lazy, -1, true
		for {
			rec, err := r.Read()
			if rec == nil || err != nil || !row(rec) {
				return err
			}
		}
	}
	var notes []string
	var rows []tableRow
	columns, total, cells := 0, 0, 0
	_ = read(true, func(rec []string) bool { // ends with io.EOF: lenient, nothing else fails
		total++
		columns = max(columns, len(rec))
		rec = rec[:min(len(rec), maxTableColumns)]
		if cells += len(rec); len(rows) > maxTableRows || cells > maxTableCells {
			return true
		}
		row := make([]string, len(rec))
		for i, field := range rec {
			row[i] = cellText(field)
		}
		rows = append(rows, tableRow{len(rows), row})
		return true
	})
	if truncated && total > 1 { // its last line is cut short
		total--
		rows = rows[:min(len(rows), total)]
	}
	if len(rows) == 0 {
		return &filePreview{note: "There are no rows in it, so this is its source."}
	}
	var malformed *csv.ParseError
	if !truncated && errors.As(read(false, func([]string) bool { return true }), &malformed) {
		notes = append(notes, fmt.Sprintf("Quotes are out of place at line %d, so rows may be wrong.", malformed.StartLine))
	}
	if len(rows) < total {
		notes = append(notes, fmt.Sprintf("Only the first %d of %d rows show.", len(rows)-1, total-1))
	}
	if columns > maxTableColumns {
		notes = append(notes, fmt.Sprintf("Only the first %d of %d columns show.", maxTableColumns, columns))
	}
	if truncated {
		notes = append(notes, "The file goes on.")
	}
	header := make([]string, min(columns, maxTableColumns))
	copy(header, rows[0].cells)
	return &filePreview{kind: showsTable, header: header, rows: rows[1:], note: strings.Join(notes, " "),
		info: fmt.Sprintf("%d row%s × %d column%s", total-1, plural(total-1), columns, plural(columns))}
}

// cellText is a field on one line, cut to what a cell can show. It is a copy:
// a field is a part of its whole record.
func cellText(field string) string {
	cut := len(field) > maxCellRunes*utf8.UTFMax
	if cut {
		field = field[:maxCellRunes*utf8.UTFMax]
	}
	field = strings.Join(strings.Fields(field), " ")
	if r := []rune(field); cut || len(r) > maxCellRunes {
		return string(r[:min(len(r), maxCellRunes)]) + "…"
	}
	return field
}

// activeSheet returns the selected worksheet, or the preview's own table.
func (p *filePreview) activeSheet() (header []string, rows []tableRow, info, note string) {
	if len(p.sheets) > 0 && p.sheetIdx != nil {
		idx := min(max(p.sheetIdx.Get(), 0), len(p.sheets)-1)
		sh := p.sheets[idx]
		return sh.header, sh.rows, sh.info, sh.note
	}
	return p.header, p.rows, p.info, p.note
}

// columns are the table's columns, as wide as the text at its top.
func (p *filePreview) columns() []ui.TableColumn {
	header, rows, _, _ := p.activeSheet()
	const narrowest, widest, perRune, perTitleRune, padding, sample = 56, 280, 7, 10, 28, 200
	cols := make([]ui.TableColumn, len(header))
	for i, title := range header {
		width := utf8.RuneCountInString(title) * perTitleRune
		for _, r := range rows[:min(len(rows), sample)] {
			if i < len(r.cells) {
				width = max(width, utf8.RuneCountInString(r.cells[i])*perRune)
			}
		}
		cols[i] = ui.TableColumn{ID: fmt.Sprint(i), Title: title, MinWidth: narrowest,
			Width: float32(min(max(width+padding, narrowest), widest)) * textScale.Peek()}
	}
	return cols
}

// fileViewState names what the viewer shows: a previewKind, or a state of its own.
func (gp *gitPanel) fileViewState() string {
	f := &gp.fileView
	switch {
	case f.Err != "":
		return "error"
	case (f.Loading || f.dropped) && f.Contents == "" && f.Preview == nil:
		return "loading"
	case f.Preview != nil && f.Preview.kind != showsSource && (f.Contents == "" || gp.previewIdx.Get() == 0):
		return string(f.Preview.kind)
	case f.Contents == "":
		return "empty"
	}
	return "text"
}

// previewBar has the Preview and Source switch and what is known of the file.
func (a *App) previewBar(gp *gitPanel) {
	shown := func(fn func(f *openFile) bool) func() bool {
		return live(a, func() bool {
			f := &gp.fileView
			return f.Err == "" && f.Preview != nil && f.Preview.kind != showsCard && fn(f)
		})
	}
	text := func(fn func(p *filePreview) string) func() string {
		return live(a, func() string {
			if gp.fileView.Preview == nil {
				return ""
			}
			return fn(gp.fileView.Preview)
		})
	}
	info, note := text(func(p *filePreview) string {
		if len(p.sheets) > 0 {
			_, _, shInfo, _ := p.activeSheet()
			return shInfo
		}
		return p.info
	}), text(func(p *filePreview) string {
		if len(p.sheets) > 0 {
			_, _, _, shNote := p.activeSheet()
			return shNote
		}
		return p.note
	})
	both := shown(func(f *openFile) bool { return f.Preview.kind != showsSource && f.Contents != "" })
	ui.Show(shown(func(f *openFile) bool { return f.Contents != "" || f.Preview.info != "" }), func() {
		ui.Column().Style(s.Gap(6), s.Padding(8, 12), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
			ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.Show(both, func() { segmented(gp.previewIdx, "Preview", "Source") })
				ui.Show(func() bool { return info() != "" }, func() {
					ui.Text(info).Style(fontSize(12), s.TextColor(s.Palette.TextMuted))
				})
			})
			ui.Show(func() bool { return note() != "" }, func() {
				ui.Text(note).Style(fontSize(12), s.TextColor(s.Palette.Warning))
			})
		})
	})
}

// previewBody shows the open file's preview of a kind.
func (a *App) previewBody(e *Env, gp *gitPanel, src fileSource, kind previewKind) {
	path := src.Path
	// By the pointer, so a change elsewhere does not compare a table's rows.
	p := ui.NewMemoFunc(live(a, func() *filePreview {
		if gp.fileView.Preview == nil {
			return &filePreview{}
		}
		return gp.fileView.Preview
	}), func(a, b *filePreview) bool { return a == b })
	fill := func(el ui.Element) ui.Element {
		return el.Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Width(s.Fill))
	}
	switch kind {
	case showsImage:
		fill(ui.Column()).Style(s.Padding(16), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Image(func() ui.ImageSource { return p.Get().image }).Label("Preview of "+filepath.Base(path)).
				Style(s.Width(s.Fill), s.Height(s.Fill), s.Shrink(1), s.MinHeight(0),
					s.MaxWidth(func() s.Length { return s.Length(p.Get().w) }), s.MaxHeight(func() s.Length { return s.Length(p.Get().h) })).
				ContextMenu(func(m *ui.Menu) {
					a.pictureMenu(m, pictureFile{filepath.Base(path), func(ctx context.Context) ([]byte, error) { return a.fetchAsset(ctx, e, src.resource()) }})
				})
		})
	case showsMarkdown:
		fill(ui.ScrollView()).TrackScroll(gp.previewScroll).Children(func() {
			ui.Column().Style(s.Padding(14, 16)).Children(func() {
				a.markdownView(func() string { return p.Get().text }, &a.previewMD, nil)
			})
		})
	case showsTable:
		ui.DynamicOn(p.Get, func(cur *filePreview) {
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
				if len(cur.sheets) > 1 {
					ui.Row().Style(s.Gap(4), s.Padding(6, 12), s.Wrap(true), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
						for i, sh := range cur.sheets {
							idx := i
							active := func() bool { return cur.sheetIdx != nil && cur.sheetIdx.Get() == idx }
							ui.ButtonBase().Label(sh.name).
								Style(s.Padding(3, 8), s.Radius(6), lit(active, s.Palette.SurfacePressed, s.Palette.SurfaceHover)).
								Children(func() {
									ui.Text(sh.name).Style(fontSize(12), s.SingleLine(true), s.TextColor(func() s.Color {
										if active() {
											return s.Palette.Text
										}
										return s.Palette.TextMuted
									}))
								}).
								OnClick(a.do(func() {
									if cur.sheetIdx != nil {
										cur.sheetIdx.Set(idx)
										gp.previewScroll = ui.NewScrollState()
									}
								}))
						}
					})
				}
				ui.DynamicOn(func() string {
					header, _, _, _ := cur.activeSheet()
					idx := 0
					if cur.sheetIdx != nil {
						idx = cur.sheetIdx.Get()
					}
					return fmt.Sprintf("%d:%g:%s", idx, textScale.Get(), strings.Join(header, "\x00"))
				}, func(string) {
					table := ui.Table(func() []tableRow {
						_, rows, _, _ := cur.activeSheet()
						return rows
					}, func(r tableRow) int { return r.n }, ui.Untrack(cur.columns), func(r tableRow, col int) {
						if col < len(r.cells) {
							ui.Text(r.cells[col]).Style(fontSize(12), s.SingleLine(true))
						}
					}).VirtualColumns().RowHeight(28 * textScale.Peek()).Label("Table")
					table.Rows.TrackScroll(gp.previewScroll)
					fill(table.Element)
				})
			})
		})
	case showsPDF:
		ui.DynamicOn(p.Get, func(cur *filePreview) {
			a.pdfPreviewBody(e, gp, src, cur)
		})
	case showsMermaid:
		ui.DynamicOn(p.Get, func(cur *filePreview) {
			a.mermaidPreviewBody(gp, path, cur)
		})
	case showsNotebook:
		fill(ui.List(func() []notebookRow { return p.Get().cells }, func(r notebookRow) int { return r.n }, func(r notebookRow, _ ui.ListRow) {
			a.notebookRow(r)
		}).EstimatedRowHeight(80).TrackScroll(gp.previewScroll))
	case showsCard:
		fill(ui.Column()).Style(s.Padding(16), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			card().Style(s.Gap(8), s.Padding(24), s.Align(s.Center), s.Width(s.Fill), s.MaxWidth(340)).Children(func() {
				icon, color := fileIconFor(path)
				if !color.IsSet() {
					color = s.Palette.TextMuted
				}
				ui.Icon(icon).Style(fontSize(32), s.TextColor(color))
				ui.Text(filepath.Base(path)).Selectable().Style(s.FontWeight(600), s.SingleLine(true), s.MaxWidth(s.Fill))
				ui.Text(func() string { return p.Get().info }).Style(fontSize(12), s.TextColor(s.Palette.TextMuted))
				ui.Show(func() bool { return p.Get().note != "" }, func() {
					ui.Text(func() string { return p.Get().note }).Style(fontSize(12), s.TextColor(s.Palette.Warning), s.TextAlign(s.Center))
				})
				ui.Button("Download").Tooltip("Download in the browser").OnClick(a.do(func() { a.download(e, src.resource()) }))
			})
		})
	}
}

// download has the browser save an AssetResource through a signed URL, which works
// for that file alone and for an hour. The user opens it from there, with the
// checks their system has for downloads.
func (a *App) download(e *Env, resource map[string]any) {
	later(a, func(ctx context.Context) (string, error) {
		return assetURL(ctx, e, resource)
	}, func(url string, err error) {
		if err != nil {
			a.toast = "Could not download: " + friendly(err)
			return
		}
		a.refs.window.OpenURL(url)
	})
}
