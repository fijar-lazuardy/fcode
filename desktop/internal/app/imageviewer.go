package app

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"path"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// shownPixels is the longer side a picture is kept at for the timeline: twice
// its size there. The viewer fetches it whole and lets go of it after.
const shownPixels = 720

// imageRef names a picture on a server: one sent with a message, a file of a
// thread, or an image block inside a tool result.
type imageRef struct {
	env, thread    string
	id, name, mime string  // an attachment
	path           string  // a file, absolute or from the thread's folder
	toolItem       string  // a dynamic_tool item id
	toolIndex      int     // image index inside that tool output
	diagram        diagram // which is on no server
	dark           bool    // the diagram's colors
}

func attachmentRef(e *Env, at chatAttachment) imageRef {
	return imageRef{env: e.ID(), id: at.ID, name: at.Name, mime: at.MimeType}
}

func (r imageRef) key() string {
	if r.toolItem != "" {
		return fmt.Sprintf("%s/%s/tool/%s/%d", r.env, r.thread, r.toolItem, r.toolIndex)
	}
	if r.path != "" {
		return r.env + "/" + r.thread + "/" + r.path
	}
	return r.env + "/" + r.id
}

func (r imageRef) title() string {
	if r.toolItem != "" && r.name == "" {
		return fmt.Sprintf("Tool image %d", r.toolIndex+1)
	}
	return firstNonEmpty(r.name, path.Base(r.path))
}

func (r imageRef) resource() map[string]any {
	if r.toolItem != "" {
		return map[string]any{"_tag": "tool-output-image", "threadId": r.thread, "itemId": r.toolItem, "index": r.toolIndex}
	}
	if r.path != "" {
		return map[string]any{"_tag": "media-file", "threadId": r.thread, "path": r.path}
	}
	return map[string]any{"_tag": "attachment", "attachmentId": r.id, "fileName": r.name, "mimeType": r.mime, "disposition": "inline"}
}

// imagesOnly returns the pictures of a paragraph that holds nothing else.
func imagesOnly(d *parser.Document, i int) []parser.Inline {
	if d.Block(i).Kind != parser.Paragraph {
		return nil
	}
	var out []parser.Inline
	all := d.Inlines(i)
	for j := 0; j < len(all); j = max(all[j].Next, j+1) {
		switch n := all[j]; {
		case n.Kind == parser.Image && !n.Pending && n.Dest != "":
			n.Text = inlineText(all[j+1 : max(n.Next, j+1)])
			out = append(out, n)
		case n.Kind == parser.SoftBreak, n.Kind == parser.LineBreak, n.Kind == parser.Text && strings.TrimSpace(n.Text) == "":
		default:
			return nil
		}
	}
	return out
}

func inlineText(list []parser.Inline) string {
	var b strings.Builder
	for _, n := range list {
		b.WriteString(n.Text)
	}
	return b.String()
}

// replyImages makes the pictures of an agent's reply, which the view leaves as
// their descriptions.
func (a *App) replyImages(d *parser.Document, i int) bool {
	images := imagesOnly(d, i)
	e := a.env(a.envID)
	if len(images) == 0 || e == nil {
		return false
	}
	threadID := a.threadID
	ui.Row().Style(s.Wrap(true), s.Gap(8)).Children(func() {
		for _, n := range images {
			if u, err := url.Parse(n.Dest); err == nil && (u.Scheme == "http" || u.Scheme == "https" || u.Scheme == "data") {
				remoteImage(n)
				continue
			}
			file := strings.TrimPrefix(n.Dest, "file://")
			if p, err := url.PathUnescape(file); err == nil {
				file = p
			}
			a.picture(e, imageRef{env: e.ID(), thread: threadID, path: file, name: n.Text})
		}
	})
	return true
}

// remoteImage stands for a picture elsewhere on the web. It is not fetched by
// itself: that would tell its site who reads the thread, and when.
func remoteImage(n parser.Inline) {
	label := firstNonEmpty(n.Text, "Image")
	tileButton("Open " + label).Tooltip(n.Dest).
		Children(func() {
			ui.Icon(iconImage).Style(iconSize(16), s.TextColor(s.Palette.TextMuted))
			ui.Text(label).Style(s.SingleLine(true), s.MaxWidth(300))
			ui.Text("Opens in your browser").Style(textSmall, s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
		}).
		OnClick(func() {
			if strings.HasPrefix(n.Dest, "http") {
				ui.Current().OpenURL(n.Dest)
			}
		})
}

// loadPicture fetches a picture for st, which holdImage already placed in
// a.images with users >= 1.
func (a *App) loadPicture(e *Env, r imageRef, st *cachedImage) {
	later(a, func(ctx context.Context) (imageState, error) {
		return a.fetchPicture(ctx, e, r, shownPixels)
	}, func(got imageState, err error) {
		st.imageState, st.done = got, true
		st.err = err
		st.bytes = pictureBytes(got.src)
		a.imageCache.total += st.bytes
		a.trimImages()
	})
}

// fetchPicture fetches a picture, decoded to at most side pixels along its
// longer side.
func (a *App) fetchPicture(ctx context.Context, e *Env, r imageRef, side int) (imageState, error) {
	if r.diagram.svg != nil {
		return diagramPicture(r.diagram.svg.WithDark(r.dark)), nil
	}
	data, err := a.fetchAsset(ctx, e, r.resource())
	if err != nil {
		return imageState{}, err
	}
	// Decoding takes several times what it leaves; a few at once is enough.
	select {
	case a.decoding <- struct{}{}:
		defer func() { <-a.decoding }()
	case <-ctx.Done():
		return imageState{}, ctx.Err()
	}
	src, w, h, err := decodeWithin(data, side)
	return imageState{src: src, w: w, h: h}, err
}

// picture shows an image in the timeline: the picture once it loads, a spinner
// while it is fetched, or a quiet note if it could not be shown. A click opens
// the viewer.
func (a *App) picture(e *Env, r imageRef) {
	st := live(a, func() imageState {
		if st := a.images[r.key()]; st != nil {
			return st.imageState
		}
		return imageState{}
	})
	// Only what scrolls into view is worth fetching.
	var held *cachedImage
	gone := false
	ui.OnCleanup(func() {
		gone = true
		if held != nil {
			st := held
			a.post(func() { a.letImageGo(st) })
		}
	})
	ui.Current().After(0, a.do(func() {
		if !gone && held == nil {
			held = a.holdImage(e, r)
		}
	}))
	ui.Show(func() bool { return st().src != nil }, func() {
		now := ui.Untrack(st)
		w, h := fitWithin(now.w, now.h, 360, 320)
		open := pictureButton("Open " + r.title()).Style(s.Radius(12)).
			Children(func() {
				ui.Image(func() ui.ImageSource { return st().src }).Style(s.Width(w), s.Height(h), s.Radius(12), s.Overflow(s.Clip))
			}).
			OnClick(a.do(func() { a.viewing.Set(r) }))
		a.pictureContext(open, func() pictureFile { return a.pictureFile(e, r) })
	}, func() {
		ui.Row().Style(s.Width(200), tall(120), s.Radius(12), s.Background(s.Palette.SurfaceHover), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
			ui.Show(func() bool { return st().err != nil }, func() {
				ui.Icon(iconImage).Style(iconSize(16), s.TextColor(s.Palette.TextMuted))
				ui.Text("Image unavailable").Style(textSmall, s.TextColor(s.Palette.TextMuted))
			}, func() { ui.Spinner() })
		})
	})
}

// fitWithin scales a size down to fit within max, keeping its aspect.
func fitWithin(w, h, maxW, maxH float32) (float32, float32) {
	if w <= 0 || h <= 0 {
		return maxW, maxH
	}
	k := min(1, maxW/w, maxH/h)
	return w * k, h * k
}

// view is how the viewer shows a picture: how large, and how far its middle is
// from the window's.
type view struct{ zoom, x, y float32 }

const maxZoom = 8

// zoomAt zooms by a factor around a point given from the window's middle, which
// keeps showing the same part. fit is the zoom that shows all of it.
func (v view) zoomAt(factor, atX, atY, fit float32) view {
	zoom := min(max(v.zoom*factor, min(fit, 1)), maxZoom)
	k := zoom / v.zoom
	return view{zoom, atX - (atX-v.x)*k, atY - (atY-v.y)*k}
}

// within keeps the picture from being dragged out of the window; along a side
// that fits, it stays in the middle.
func (v view) within(w, h, winW, winH float32) view {
	slack := func(size, win float32) float32 { return max(0, (size*v.zoom-win)/2) }
	sx, sy := slack(w, winW), slack(h, winH)
	v.x, v.y = min(max(v.x, -sx), sx), min(max(v.y, -sy), sy)
	return v
}

func (a *App) imageViewer() {
	open := ui.NewSignal(false)
	ui.Watch(a.viewing.Get, func(r, _ imageRef) { open.Set(r != imageRef{}) })
	ui.Watch(open.Get, func(on, _ bool) {
		if !on {
			a.viewing.Set(imageRef{})
		}
	})
	lightboxDialog(open, viewerBackdrop, func() string { return a.viewing.Peek().title() }, func(panel ui.Element, closeIt func()) {
		r := a.viewing.Peek()
		if e := a.env(r.env); e != nil {
			a.viewerContent(e, r, panel, closeIt)
		}
	})
}

func (a *App) viewerContent(e *Env, r imageRef, panel ui.Element, closeIt func()) {
	var small imageState // until the whole of it is here
	if st := a.images[r.key()]; st != nil {
		small = st.imageState
	}
	shown, failed := ui.NewSignal(small), ui.NewSignal("")
	gone := false
	ui.OnCleanup(func() { gone = true })
	later(a, func(ctx context.Context) (imageState, error) { return a.fetchPicture(ctx, e, r, maxViewerSide) }, func(st imageState, err error) {
		switch {
		case gone:
		case err != nil:
			failed.Set("Could not load the picture: " + friendly(err))
		default:
			shown.Set(st)
		}
	})

	size := ui.Current().Size()
	canvas := ui.NewSignal(ui.Size{})
	area := func() ui.Size {
		if stg := canvas.Get(); stg.Width > 0 && stg.Height > 0 {
			return stg
		}
		return size.Get()
	}
	fit := func() float32 {
		st, win := shown.Get(), area()
		w, _ := fitWithin(st.w, st.h, win.Width-32, win.Height-32)
		if st.w <= 0 {
			return 1
		}
		return w / st.w
	}
	at := ui.NewSignal(view{}) // the zero view follows the window's size
	now := func() view {
		if v := at.Get(); v.zoom > 0 {
			st, win := shown.Get(), area()
			return v.within(st.w, st.h, win.Width, win.Height)
		}
		return view{zoom: fit()}
	}
	zoom := func(factor, x, y float32) { at.Set(ui.Untrack(now).zoomAt(factor, x, y, ui.Untrack(fit))) }
	bind := func(mods ui.Modifiers, key ui.Key, fn func()) { ui.Shortcut(mods, key, fn) }
	in, out, whole := func() { zoom(1.25, 0, 0) }, func() { zoom(0.8, 0, 0) }, func() { at.Set(view{}) }
	bind(0, ui.KeyEqual, in)
	bind(ui.Shift, ui.KeyEqual, in)
	bind(0, ui.KeyMinus, out)
	bind(0, ui.Key0, whole)

	panel.Style(s.Direction(s.Vertical), s.Width(func() float32 { return size.Get().Width }), s.Height(func() float32 { return size.Get().Height }), s.Overflow(s.Clip))
	narrow := func() bool { return size.Get().Width < 560 }
	pct := func() string { return fmt.Sprintf("%d%%", int(math.Round(float64(now().zoom)*100))) }
	ui.Row().Style(popupLook, s.Overflow(s.Clip), s.NoShrink(true), s.Margin(12, 12, 0, 12),
		s.Gap(8), s.Padding(8, 8, 8, 16), s.Align(s.Center)).Children(func() {
		ui.Text(r.title()).Style(textBody, semibold, s.SingleLine(true), s.Grow(1), s.MinWidth(0))
		ui.Show(func() bool { return !narrow() }, func() {
			textIconButton("−", "Zoom out").OnClick(out)
		})
		zoomOpen := ui.NewSignal(false)
		zoomBtn := chooserButton(func() string { return "Zoom: " + pct() }, zoomOpen.Get).
			Tooltip("Zoom options").
			Children(func() {
				ui.Text(pct).Style(textControl, s.NoWrap(true))
				dropdownArrow()
			})
		menuButton(zoomBtn, s.End, zoomOpen, func(m *menu) {
			m.item(nil, "Zoom in").onClick(in)
			m.item(nil, "Zoom out").onClick(out)
			m.item(nil, "Fit to window").onClick(whole)
			m.item(nil, "Actual size (100%)").onClick(func() { zoom(1/ui.Untrack(now).zoom, 0, 0) })
		})
		ui.Show(func() bool { return !narrow() }, func() {
			textIconButton("+", "Zoom in").OnClick(in)
		})
		ui.Show(narrow, func() {
			iconButton(iconCopy, "Copy image").OnClick(a.do(func() { a.copyPicture(a.pictureFile(e, r)) }))
			iconButton(iconDownload, "Save image…").OnClick(a.do(func() { a.savePicture(a.pictureFile(e, r)) }))
		}, func() {
			quietButton("Copy").Label("Copy image").OnClick(a.do(func() { a.copyPicture(a.pictureFile(e, r)) }))
			quietButton("Save…").Label("Save image…").OnClick(a.do(func() { a.savePicture(a.pictureFile(e, r)) }))
		})
		iconButton(iconX, "Close").OnClick(closeIt)
	})

	var from view
	var press ui.Point
	dragging := false
	stage := ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Position(s.Relative), s.Overflow(s.Clip))
	stgSize := stage.Size()
	ui.Watch(stgSize.Get, func(next, _ ui.Size) { canvas.Set(next) })
	middle := func(x, y float32) (float32, float32) { b := stage.Bounds(); return x - b.W/2, y - b.H/2 }
	stage.OnPointer(func(ev ui.PointerEvent) {
		if ev.Button != 0 {
			return
		}
		switch ev.Kind {
		case ui.PointerPress:
			from, press, dragging = ui.Untrack(now), ev.Window, ev.Clicks < 2
			if ev.Clicks == 2 {
				if x, y := middle(ev.X, ev.Y); from.zoom < 1 || ui.Untrack(fit) >= 1 && from.zoom < 2 {
					to := float32(1)
					if from.zoom >= 1 {
						to = 2
					}
					zoom(to/from.zoom, x, y)
				} else {
					whole()
				}
			}
		case ui.PointerMove:
			if dragging {
				at.Set(view{from.zoom, from.x + ev.Window.X - press.X, from.y + ev.Window.Y - press.Y})
			}
		default:
			dragging = false
		}
	}).OnScroll(func(ev ui.ScrollEvent) bool {
		x, y := middle(ev.X, ev.Y)
		zoom(float32(math.Exp(float64(-ev.DY)/240)), x, y)
		return true
	})
	a.pictureContext(stage, func() pictureFile { return a.pictureFile(e, r) })
	stage.Children(func() {
		ui.Show(func() bool { return shown.Get().src != nil }, func() {
			box := func(of func(v view, st imageState, w, h float32) float32) func() float32 {
				return func() float32 {
					win := area()
					return of(now(), shown.Get(), win.Width, win.Height)
				}
			}
			ui.Image(func() ui.ImageSource { return shown.Get().src }).Style(s.Position(s.Absolute),
				s.Width(box(func(v view, st imageState, _, _ float32) float32 { return st.w * v.zoom })),
				s.Height(box(func(v view, st imageState, _, _ float32) float32 { return st.h * v.zoom })),
				s.Left(box(func(v view, st imageState, w, _ float32) float32 { return (w-st.w*v.zoom)/2 + v.x })),
				s.Top(box(func(v view, st imageState, _, h float32) float32 { return (h-st.h*v.zoom)/2 + v.y })))
			if r.diagram.svg != nil {
				a.diagramOnScreen(r, shown, now)
			}
		}, func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Show(func() bool { return failed.Get() == "" }, func() { ui.Spinner() }, func() { ui.Text(failed.Get).Style(s.TextColor(onViewer)) })
			})
		})
	})
}

// maxViewerSide is the longer side the viewer decodes at most, so that one
// picture stays within some 60 MB of memory.
const maxViewerSide = 4096

func textIconButton(text, label string) ui.Element {
	return plainIconButton(label).Children(func() { ui.Text(text).Style(textBody) })
}
