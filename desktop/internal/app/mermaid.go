package app

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

const (
	maxDiagrams      = 64  // kept drawn, so that scrolling back shows them at once
	maxDiagramHeight = 560 // in the timeline; the viewer shows the rest
)

// diagram is a Mermaid block drawn, or why it was not.
type diagram struct {
	svg     *ui.SVG // nil until drawn
	raw     string  // SVG before palette styling
	palette string  // id of the palette svg is styled with
	err     error
}

// diagrams keeps what was drawn, by its source.
type diagrams struct {
	engine mermaidEngine
	drawn  map[string]*diagram
	order  []string // oldest first
}

func (a *App) loadDiagram(source string) {
	ds := &a.diagrams
	if ds.drawn[source] != nil {
		return
	}
	if ds.drawn == nil {
		ds.drawn = map[string]*diagram{}
	}
	if len(ds.order) == maxDiagrams {
		delete(ds.drawn, ds.order[0])
		ds.order = ds.order[1:]
	}
	d := &diagram{}
	ds.drawn[source], ds.order = d, append(ds.order, source)
	p := paletteByID(a.prefs.Palette)
	later(a, func(context.Context) (diagram, error) {
		raw, err := ds.engine.render(source)
		if err != nil {
			return diagram{}, err
		}
		svg, err := ui.ParseSVG([]byte(themedDiagramFor(raw, p)))
		return diagram{svg: svg, raw: raw, palette: p.id}, err
	}, func(got diagram, err error) {
		if err == nil && a.prefs.Palette != p.id {
			now := paletteByID(a.prefs.Palette)
			got.palette = now.id
			got.svg, err = ui.ParseSVG([]byte(themedDiagramFor(got.raw, now)))
		}
		*d = got
		d.err = err
	})
}

func (a *App) rethemeDiagrams(p colorPalette) {
	for _, d := range a.diagrams.drawn {
		if d.raw == "" {
			continue
		}
		if svg, err := ui.ParseSVG([]byte(themedDiagramFor(d.raw, p))); err == nil {
			d.svg, d.palette = svg, p.id
		}
	}
	for _, gp := range a.gitPanels {
		if gp.fileView.Preview == nil || gp.fileView.Preview.kind != showsMermaid || gp.fileView.Preview.diagram.raw == "" {
			continue
		}
		if svg, err := ui.ParseSVG([]byte(themedDiagramFor(gp.fileView.Preview.diagram.raw, p))); err == nil {
			gp.fileView.Preview.diagram.svg, gp.fileView.Preview.diagram.palette = svg, p.id
		}
	}
}

// mermaidBlock shows a Mermaid code block as its diagram, and as code while it
// is written, when it cannot be drawn, and when asked to.
func (a *App) mermaidBlock(b *markdown.CodeBlockView) {
	c := ui.Current()
	source := func() string {
		if b.Open() {
			return ""
		}
		return strings.TrimSpace(b.Code())
	}
	ui.Effect(func() {
		if src := source(); src != "" {
			c.After(0, a.do(func() { a.loadDiagram(src) }))
		}
	})
	d := live(a, func() diagram {
		if d := a.diagrams.drawn[source()]; d != nil {
			return *d
		}
		return diagram{}
	})
	asCode := ui.NewSignal(false)
	drawn := func() bool { return d().svg != nil }
	// A match of the find bar has to be in view to be marked.
	found := live(a, func() bool {
		f := &a.find
		return f.open && f.term != "" && strings.Contains(strings.ToLower(b.Code()), f.term)
	})
	ui.Column().Style(s.Background(pal.card), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(themeRadius+2), s.Overflow(s.Clip)).Role(ui.RoleGroup).Label("Mermaid diagram").Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(4), s.Padding(5, 6, 0, 12)).Children(func() {
			ui.Text("mermaid").Style(fontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Shrink(1), s.MinWidth(0)).Unselectable()
			ui.Spacer()
			ui.Show(drawn, func() {
				label := func() string {
					if asCode.Get() {
						return "Show diagram"
					}
					return "Show code"
				}
				ui.ButtonBase().Label(label).Style(s.NoShrink(true), s.Padding(3, 7), s.Radius(5), s.Hover(s.Background(s.Palette.SurfaceHover))).
					Children(func() { ui.Text(label).Style(fontSize(12), s.TextColor(s.Palette.TextMuted)) }).
					OnClick(func() {
						asCode.Set(!asCode.Peek())
						if a.refs.timeline != nil {
							a.refs.timeline.HoldPlace() // or following the end takes the button out of view
						}
					})
			})
			b.CopyButton().Style(s.NoShrink(true))
		})
		ui.Show(func() bool { return drawn() && !asCode.Get() && !found() }, func() {
			ui.DynamicOn(d, a.diagramImage)
		}, func() {
			ui.Show(func() bool { return d().err != nil }, func() {
				ui.Text(func() string {
					if err := d().err; err != nil {
						return "Could not draw the diagram: " + err.Error()
					}
					return ""
				}).Style(fontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(4, 12))
			})
			b.Body()
		})
	})
}

func (a *App) diagramImage(d diagram) {
	if d.svg == nil {
		return
	}
	c := ui.Current()
	w, h := d.svg.Size()
	shownW, _ := fitWithin(w, h, w, maxDiagramHeight)
	ref := func() imageRef {
		return imageRef{env: a.envID, name: "Diagram", diagram: d, dark: c.Theme().Dark}
	}
	ui.Row().Style(s.Justify(s.Center), s.Padding(4, 12, 12)).Children(func() {
		ui.ButtonBase().Label("Open diagram").Style(s.Width(shownW), s.Shrink(1), s.MinWidth(0), s.Cursor(s.CursorPointer)).
			Children(func() {
				ui.Image(d.svg).Style(s.Width(s.Fill), s.Height(s.Auto), s.AspectRatio(w/h))
			}).
			OnClick(a.do(func() { a.viewing.Set(ref()) })).
			ContextMenu(func(m *ui.Menu) { a.pictureMenu(m, a.pictureFile(nil, ref())) })
	})
}

// diagramPicture draws a whole diagram for the viewer, at up to four times its
// size.
func diagramPicture(svg *ui.SVG) imageState {
	w, h := svg.Size()
	pw, ph := fitWithin(w*4, h*4, diagramSide, diagramSide)
	return imageState{src: ui.NewBitmap(svg.Image(max(int(pw), 1), max(int(ph), 1), nil)), w: w, h: h}
}

// diagramStyle gives a diagram the palette's colors, light and dark.
func diagramStyle(p colorPalette) string {
	vars := func(t *ui.Theme, card s.Color) string {
		var b strings.Builder
		bg := t.Resolve(card)
		for _, v := range []struct {
			name  string
			color s.Color
		}{
			{"bg", bg}, {"fg", t.Text}, {"muted", t.TextMuted}, {"accent", t.Accent},
			{"line", t.Text.Alpha(0.6)}, {"border", t.Text.Alpha(0.3)},
			{"surface", t.Text.Alpha(0.06)}, {"surface-alt", t.Text.Alpha(0.12)},
		} {
			c := v.color.Over(bg)
			fmt.Fprintf(&b, "--pele-%s:#%02x%02x%02x;", v.name, c.R, c.G, c.B)
		}
		return b.String()
	}
	// The renderer sizes boxes for the widths of Helvetica's letters, which
	// Arial shares.
	return "<style>:root{--pele-font:Helvetica,Arial,sans-serif;" + vars(lokalTheme(ui.LightTheme(), p), p.light.card) +
		"}@media (prefers-color-scheme:dark){:root{" + vars(lokalTheme(ui.DarkTheme(), p), p.dark.card) + "}}</style>"
}

var (
	svgRoot    = regexp.MustCompile(`^<svg\b[^>]*\sviewBox="([-\d.]+) ([-\d.]+) ([\d.]+) ([\d.]+)"[^>]*>`)
	filledNode = regexp.MustCompile(`(style="[^"]*fill:#([0-9a-fA-F]{6}|[0-9a-fA-F]{3})\b[^"]*"/>(?:<path[^>]*/>)*<text class="pele-label")`)
)

func themedDiagram(svg string) string {
	return themedDiagramFor(svg, paletteByID(activePalette.Peek()))
}

func themedDiagramFor(svg string, p colorPalette) string {
	root := svgRoot.FindStringSubmatch(svg)
	if root == nil {
		return svg
	}
	body := svg[len(root[0]):]
	// MyGo takes a corner radius as an attribute only.
	body = strings.ReplaceAll(body, `style="rx:var(--_r)"`, `rx="4"`)
	// Diagrams color nodes for a white page; in the dark, the text of the theme
	// would not show on them.
	body = filledNode.ReplaceAllStringFunc(body, func(m string) string {
		return m + ` fill="` + textOn(filledNode.FindStringSubmatch(m)[2]) + `"`
	})
	return root[0] + diagramStyle(p) +
		fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="%s" fill="var(--pele-bg)"/>`, root[1], root[2], root[3], root[4]) + body
}

// textOn is black or white, whichever reads better on a hex color.
func textOn(hex string) string {
	if len(hex) == 3 {
		hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]})
	}
	n, _ := strconv.ParseUint(hex, 16, 32)
	if 299*(n>>16)+587*(n>>8&255)+114*(n&255) > 128_000 {
		return "#18181b"
	}
	return "#ffffff"
}
