package app

import (
	"errors"
	"fmt"
	"math"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	// diagramSide is the longer side a whole diagram is drawn at for the viewer.
	diagramSide = 2048
	// maxPartPixels is the most a part of one is drawn at, some 64 MB: more
	// than any but the largest screens have.
	maxPartPixels = 4096 * 4096
)

// diagramPart is a part of a diagram, in its own size, and the pixels that
// show it on screen. The zero one is none.
type diagramPart struct {
	x, y, w, h float32
	pw, ph     int
}

type drawnPart struct {
	diagramPart
	src ui.ImageSource
}

// draw draws a part of the diagram as sharp as its pixels allow. It takes some
// 20 ms, so never on the main thread.
func (d diagram) draw(p diagramPart, dark bool) (*ui.Bitmap, error) {
	text := themedDiagramFor(d.raw, paletteByID(d.palette))
	root := svgRoot.FindStringSubmatchIndex(text)
	if root == nil {
		return nil, errors.New("the diagram has no size")
	}
	number := func(i int) float32 {
		n, _ := strconv.ParseFloat(text[root[2*i]:root[2*i+1]], 32)
		return float32(n)
	}
	w, h := d.svg.Size()
	kx, ky := number(3)/w, number(4)/h
	svg, err := ui.ParseSVG([]byte(text[:root[2]] +
		fmt.Sprintf("%f %f %f %f", number(1)+p.x*kx, number(2)+p.y*ky, p.w*kx, p.h*ky) + text[root[9]:]))
	if err != nil {
		return nil, err
	}
	return ui.NewBitmap(svg.WithDark(dark).Image(p.pw, p.ph, nil)), nil
}

// diagramOnScreen shows the part of a diagram that is on screen over its whole
// picture, which is too coarse to zoom in on. It is drawn anew after each move;
// until then, the picture below shows.
func (a *App) diagramOnScreen(r imageRef, shown *ui.Signal[imageState], now func() view) {
	c := ui.Current()
	size, scale := c.Size(), c.Scale()
	place := func(v view) (left, top float32) {
		st, win := shown.Get(), size.Get()
		return (win.Width-st.w*v.zoom)/2 + v.x, (win.Height-st.h*v.zoom)/2 + v.y
	}
	onScreen := func() diagramPart {
		st, v, win, k := shown.Get(), now(), size.Get(), scale.Get()*c.Zoom()
		whole, ok := st.src.(*ui.Bitmap)
		if !ok {
			return diagramPart{}
		}
		if w, _ := whole.Size(); float32(w) >= st.w*v.zoom*k {
			return diagramPart{} // sharp enough as it is
		}
		// Whole pixels of the screen, or they would be blended.
		along := func(start, length, win float32) (from, size float32, pixels int) {
			p0, p1 := math.Round(float64(max(start, 0)*k)), math.Round(float64(min(start+length*v.zoom, win)*k))
			return (float32(p0)/k - start) / v.zoom, float32(p1-p0) / k / v.zoom, int(p1 - p0)
		}
		left, top := place(v)
		var p diagramPart
		p.x, p.w, p.pw = along(left, st.w, win.Width)
		p.y, p.h, p.ph = along(top, st.h, win.Height)
		if p.pw <= 0 || p.ph <= 0 {
			return diagramPart{}
		}
		if n := p.pw * p.ph; n > maxPartPixels {
			less := math.Sqrt(maxPartPixels / float64(n))
			p.pw, p.ph = int(float64(p.pw)*less), int(float64(p.ph)*less)
		}
		return p
	}

	drawn := ui.NewSignal(drawnPart{})
	drawing, gone := false, false
	ui.OnCleanup(func() { gone = true })
	var draw func()
	draw = func() {
		p := ui.Untrack(onScreen)
		if gone || drawing || p == drawn.Peek().diagramPart {
			return
		}
		if p == (diagramPart{}) {
			drawn.Set(drawnPart{})
			return
		}
		drawing = true
		a.opts.spawn(func() {
			bm, err := r.diagram.draw(p, r.dark)
			a.win.Update(func() {
				drawing = false
				if gone || err != nil {
					return
				}
				drawn.Set(drawnPart{p, bm})
				draw() // where the user moved on to meanwhile
			})
		})
	}
	ui.Watch(onScreen, func(_, _ diagramPart) { draw() })
	at := func(of func(p diagramPart, v view, left, top float32) float32) func() float32 {
		return func() float32 {
			v := now()
			left, top := place(v)
			return of(drawn.Get().diagramPart, v, left, top)
		}
	}
	ui.Show(func() bool { return drawn.Get().src != nil }, func() {
		ui.Image(func() ui.ImageSource { return drawn.Get().src }).Style(s.Position(s.Absolute),
			s.Width(at(func(p diagramPart, v view, _, _ float32) float32 { return p.w * v.zoom })),
			s.Height(at(func(p diagramPart, v view, _, _ float32) float32 { return p.h * v.zoom })),
			s.Left(at(func(p diagramPart, v view, left, _ float32) float32 { return left + p.x*v.zoom })),
			s.Top(at(func(p diagramPart, v view, _, top float32) float32 { return top + p.y*v.zoom })))
	})
}
