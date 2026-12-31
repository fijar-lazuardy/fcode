package app

import (
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// maxMermaidFileBytes matches the renderer's own 50,000-character limit.
const maxMermaidFileBytes = 50_000

func mermaidFilePreview(engine *mermaidEngine, contents string, truncated bool, p colorPalette) *filePreview {
	if truncated || len(contents) > maxMermaidFileBytes {
		return &filePreview{note: "Too long to preview, so this is its source."}
	}
	src := strings.TrimSpace(contents)
	if src == "" {
		return nil
	}
	raw, err := engine.render(src)
	if err != nil {
		return &filePreview{note: "Could not draw the diagram: " + err.Error()}
	}
	text := themedDiagramFor(raw, p)
	svg, err := ui.ParseSVG([]byte(text))
	if err != nil {
		return &filePreview{note: "Could not draw the diagram: " + err.Error()}
	}
	return &filePreview{kind: showsMermaid, diagram: diagram{svg: svg, raw: raw, text: text}, info: "Mermaid diagram"}
}

func (a *App) mermaidPreviewBody(gp *gitPanel, path string, p *filePreview) {
	d := p.diagram
	if d.svg == nil {
		return
	}
	c := ui.Current()
	w, h := d.svg.Size()
	name := filepath.Base(path)
	ref := func() imageRef {
		return imageRef{env: a.envID, name: name, diagram: d, dark: c.Theme().Dark}
	}
	open := a.do(func() { a.viewing.Set(ref()) })
	ui.ScrollView().TrackScroll(gp.previewScroll).Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
		ui.Column().Style(s.Padding(12, 16), s.Gap(10), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
			ui.ButtonBase().Label("Open "+name).Tooltip("Open larger to zoom and pan").
				Style(s.Width(s.Fill), s.MaxWidth(w), s.Shrink(1), s.MinWidth(0), s.Cursor(s.CursorPointer), s.Background(pal.card), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(themeRadius+2), s.Padding(12)).
				Children(func() {
					ui.Image(d.svg).Style(s.Width(s.Fill), s.Height(s.Auto), s.AspectRatio(w/max(h, 1)))
				}).
				OnClick(open).
				ContextMenu(func(m *ui.Menu) { a.pictureMenu(m, a.pictureFile(nil, ref())) })
			ui.Button("Open larger").Tooltip("Zoom and pan the diagram").OnClick(open)
		})
	})
}
