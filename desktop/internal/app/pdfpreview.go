package app

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/pdf"
)

const (
	maxPDFPagesCache = 6
	maxPDFRenderSide = 2048
	pdfBaseWidth     = 960.0
	minPDFZoom       = float32(0.5)
	maxPDFZoom       = float32(2.5)
)

type pdfPageImage struct {
	src    *ui.Bitmap
	pw, ph int
	err    string
}

type pdfPageItem struct {
	index int
	w, h  float64
}

// pdfPreview holds the open PDF's metadata, rendered page cache, and UI state.
type pdfPreview struct {
	doc   *pdf.Document
	pages []pdfPageItem

	page *ui.Signal[int]
	zoom *ui.Signal[float32]
	ver  *ui.Signal[int]

	cache   map[int]pdfPageImage
	order   []int // oldest first
	loading map[int]int
	gone    bool
}

func (a *App) openPDFPreview(ctx context.Context, e *Env, cwd, path string) (openFile, error) {
	data, err := a.fetchAsset(ctx, e, workspaceFile(cwd, path))
	if errors.Is(err, errAssetTooLarge) {
		return a.fileCard(ctx, e, cwd, path, "Too large to show here.")
	}
	if err != nil {
		return openFile{}, err
	}
	doc, err := a.pdfs.Open(ctx, data)
	if errors.Is(err, pdf.ErrPassword) {
		return a.fileCard(ctx, e, cwd, path, "This PDF requires a password.")
	}
	if err != nil {
		return a.fileCard(ctx, e, cwd, path, "This PDF could not be read.")
	}
	n := doc.PageCount()
	pages := make([]pdfPageItem, n)
	for i := range n {
		sz := doc.PageSize(i)
		pages[i] = pdfPageItem{index: i, w: sz.Width, h: sz.Height}
	}
	// Render page 0 immediately so corrupt streams fall back to a card and the
	// first paint shows the page without a flicker.
	pw, ph := pdfRenderSize(pages[0], 1)
	img0, err := a.pdfs.RenderPage(ctx, doc, 0, pw, ph)
	if err != nil {
		a.pdfs.Release(doc)
		return a.fileCard(ctx, e, cwd, path, "This PDF could not be read.")
	}
	pv := &pdfPreview{
		doc:     doc,
		pages:   pages,
		page:    ui.NewSignal(0),
		zoom:    ui.NewSignal(float32(1)),
		ver:     ui.NewSignal(0),
		cache:   map[int]pdfPageImage{0: {src: ui.NewBitmap(img0), pw: pw, ph: ph}},
		order:   []int{0},
		loading: map[int]int{},
	}
	info := fmt.Sprintf("%d page%s · %s", n, plural(n), byteSize(int64(len(data))))
	return openFile{Preview: &filePreview{kind: showsPDF, info: info, pdf: pv}}, nil
}

func pdfRenderSize(p pdfPageItem, zoom float32) (int, int) {
	w, h := p.w, p.h
	if w <= 0 || h <= 0 {
		w, h = 612, 792
	}
	k := (pdfBaseWidth * float64(zoom)) / w
	pw := int(math.Round(w * k))
	ph := int(math.Round(h * k))
	if most := max(pw, ph); most > maxPDFRenderSide {
		down := float64(maxPDFRenderSide) / float64(most)
		pw = int(math.Round(float64(pw) * down))
		ph = int(math.Round(float64(ph) * down))
	}
	return max(pw, 1), max(ph, 1)
}

func (pv *pdfPreview) close(a *App) {
	if pv == nil || pv.gone {
		return
	}
	pv.gone = true
	clear(pv.cache)
	pv.order = nil
	clear(pv.loading)
	a.pdfs.Release(pv.doc)
}

func (pv *pdfPreview) store(index int, img pdfPageImage) {
	if pv.cache == nil {
		pv.cache = map[int]pdfPageImage{}
	}
	pv.order = slices.DeleteFunc(pv.order, func(i int) bool { return i == index })
	for len(pv.order) >= maxPDFPagesCache {
		delete(pv.cache, pv.order[0])
		pv.order = pv.order[1:]
	}
	pv.cache[index] = img
	pv.order = append(pv.order, index)
}

func (pv *pdfPreview) ensurePage(a *App, index int, zoom float32) {
	if pv.gone || index < 0 || index >= len(pv.pages) {
		return
	}
	pw, ph := pdfRenderSize(pv.pages[index], zoom)
	if cur, ok := pv.cache[index]; ok && cur.pw >= pw && cur.err == "" {
		return
	}
	if want, busy := pv.loading[index]; busy && want >= pw {
		return
	}
	pv.loading[index] = pw
	later(a, func(ctx context.Context) (pdfPageImage, error) {
		img, err := a.pdfs.RenderPage(ctx, pv.doc, index, pw, ph)
		if err != nil {
			return pdfPageImage{}, err
		}
		return pdfPageImage{src: ui.NewBitmap(img), pw: pw, ph: ph}, nil
	}, func(got pdfPageImage, err error) {
		if pv.gone {
			return
		}
		if pv.loading[index] == pw {
			delete(pv.loading, index)
		}
		if err != nil {
			got.err = "Could not draw this page."
		}
		// Keep a sharper cached bitmap if a coarser render finished later.
		if prev, ok := pv.cache[index]; ok && prev.err == "" && got.err == "" && prev.pw > got.pw {
			return
		}
		pv.store(index, got)
		pv.ver.Set(pv.ver.Peek() + 1)
	})
}

func (a *App) pdfPreviewBody(e *Env, gp *gitPanel, cwd, path string, p *filePreview) {
	pv := p.pdf
	if pv == nil || len(pv.pages) == 0 {
		return
	}
	n := len(pv.pages)
	var list *ui.ListElement[pdfPageItem, int]
	stepPage := func(delta int) {
		next := min(max(pv.page.Peek()+delta, 0), n-1)
		if next == pv.page.Peek() {
			return
		}
		pv.page.Set(next)
		if list != nil && pv.zoom.Peek() <= 1 {
			list.ScrollTo(next, s.Start)
		}
	}
	setZoom := func(z float32) {
		z = float32(math.Round(float64(min(max(z, minPDFZoom), maxPDFZoom))*100)) / 100
		pv.zoom.Set(z)
		pv.ensurePage(a, pv.page.Peek(), z)
	}

	ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		ui.Row().Style(s.Gap(6), s.Padding(6, 12), s.Align(s.Center), s.Wrap(true), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
			if n > 1 {
				ui.ButtonBase().Label("Previous page").Tooltip("Previous page").Disabled(func() bool { return pv.page.Get() <= 0 }).
					Style(s.Width(scaled(26)), s.Height(scaled(26)), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Hover(s.Background(s.Palette.SurfaceHover))).
					Children(func() { ui.Text("‹").Style(fontSize(16)) }).
					OnClick(a.do(func() { stepPage(-1) }))
				ui.Text(func() string { return fmt.Sprintf("%d / %d", pv.page.Get()+1, n) }).Style(fontSize(12), s.TextColor(s.Palette.TextMuted), s.MinWidth(38), s.TextAlign(s.Center))
				ui.ButtonBase().Label("Next page").Tooltip("Next page").Disabled(func() bool { return pv.page.Get() >= n-1 }).
					Style(s.Width(scaled(26)), s.Height(scaled(26)), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Hover(s.Background(s.Palette.SurfaceHover))).
					Children(func() { ui.Text("›").Style(fontSize(16)) }).
					OnClick(a.do(func() { stepPage(1) }))
			}
			ui.ButtonBase().Label("Zoom out").Tooltip("Zoom out").Disabled(func() bool { return pv.zoom.Get() <= minPDFZoom }).
				Style(s.Width(scaled(26)), s.Height(scaled(26)), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Hover(s.Background(s.Palette.SurfaceHover))).
				Children(func() { ui.Text("−").Style(fontSize(15)) }).
				OnClick(a.do(func() { setZoom(pv.zoom.Peek() - 0.25) }))
			ui.ButtonBase().Label("Reset zoom").Tooltip("Fit page").
				Style(s.Padding(3, 6), s.Radius(6), s.Hover(s.Background(s.Palette.SurfaceHover))).
				Children(func() {
					ui.Text(func() string { return fmt.Sprintf("%d%%", int(math.Round(float64(pv.zoom.Get())*100))) }).Style(fontSize(12), s.MinWidth(38), s.TextAlign(s.Center))
				}).
				OnClick(a.do(func() { setZoom(1) }))
			ui.ButtonBase().Label("Zoom in").Tooltip("Zoom in").Disabled(func() bool { return pv.zoom.Get() >= maxPDFZoom }).
				Style(s.Width(scaled(26)), s.Height(scaled(26)), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Hover(s.Background(s.Palette.SurfaceHover))).
				Children(func() { ui.Text("+").Style(fontSize(15)) }).
				OnClick(a.do(func() { setZoom(pv.zoom.Peek() + 0.25) }))
			ui.Spacer()
			ui.Button("Download").Tooltip("Download in the browser").OnClick(a.do(func() { a.download(e, workspaceFile(cwd, path)) }))
		})

		ui.Show(func() bool { return pv.zoom.Get() > 1 }, func() {
			// Zoomed mode shows the active page with 2D panning so text stays crisp.
			ui.ScrollView().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Width(s.Fill), s.Overflow(s.ScrollBoth)).Children(func() {
				ui.Column().Style(s.Padding(12), s.Align(s.Center)).Children(func() {
					ui.DynamicOn(pv.page.Get, func(idx int) {
						if idx >= 0 && idx < len(pv.pages) {
							a.pdfPageView(pv, pv.pages[idx], path, true)
						}
					})
				})
			})
		}, func() {
			l := ui.List(pv.pages, func(item pdfPageItem) int { return item.index }, func(item pdfPageItem, _ ui.ListRow) {
				ui.Column().Style(s.Padding(8, 12), s.Width(s.Fill), s.Align(s.Center)).Children(func() {
					a.pdfPageView(pv, item, path, false)
				})
			}).EstimatedRowHeight(420)
			list = l
			l.TrackScroll(gp.previewScroll).Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Width(s.Fill))
		})
	})
}

func (a *App) pdfPageView(pv *pdfPreview, item pdfPageItem, path string, zoomed bool) {
	c := ui.Current()
	c.After(0, a.do(func() { pv.ensurePage(a, item.index, pv.zoom.Peek()) }))
	entry := func() pdfPageImage {
		pv.ver.Get()
		return pv.cache[item.index]
	}
	aspect := float32(item.w / max(item.h, 1))
	if aspect <= 0 {
		aspect = 612.0 / 792.0
	}
	box := ui.Column().Role(ui.RoleGroup).Label(fmt.Sprintf("Page %d of %s", item.index+1, filepath.Base(path))).
		Style(s.Background(s.Hex("#ffffff")), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(2), s.Overflow(s.Clip), s.AspectRatio(aspect), s.Align(s.Center), s.Justify(s.Center))
	if zoomed {
		box.Style(s.Width(func() s.Length { return s.Length(float32(max(item.w, 1)) * 1.1 * pv.zoom.Get()) }))
	} else {
		box.Style(s.Width(s.Fill), s.MaxWidth(func() s.Length { return s.Length(float32(max(item.w, 1)) * 1.25 * pv.zoom.Get()) }))
	}
	box.Children(func() {
		ui.Show(func() bool { return entry().src != nil }, func() {
			ui.Image(func() ui.ImageSource { return entry().src }).Label(fmt.Sprintf("Page %d", item.index+1)).
				Style(s.Width(s.Fill), s.Height(s.Fill))
		}, func() {
			ui.Show(func() bool { return entry().err != "" }, func() {
				ui.Text(func() string { return entry().err }).Style(fontSize(12), s.TextColor(s.Palette.Danger), s.Padding(12))
			}, func() {
				ui.Spinner()
			})
		})
	})
}
