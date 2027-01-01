package app

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// maxMaths is how many formulas are kept, besides those of the views there are.
const maxMaths = 512

type mathKey struct {
	tex     string
	display bool
}

// mathDrawn is a formula asked for: without svg while it is typeset, and for
// good when it cannot be. The main thread's.
type mathDrawn struct {
	mathSVG
	id    int
	done  bool
	users int // the views that hold it
	// A colored formula in the color of the text it was last drawn in.
	tintedHex string
	tintedSVG *ui.SVG
}

type maths struct {
	engine mathEngine
	drawn  map[mathKey]*mathDrawn
	order  []mathKey // of drawn, the last asked for last
	ids    int
}

// trim forgets the oldest formulas that no view holds.
func (m *maths) trim() {
	over := len(m.order) - maxMaths
	if over <= 0 {
		return
	}
	m.order = slices.DeleteFunc(m.order, func(k mathKey) bool {
		if over <= 0 || m.drawn[k].users > 0 {
			return false
		}
		over--
		delete(m.drawn, k)
		return true
	})
}

// holdMath typesets those of list it has not been asked for before. The
// formulas stay until they are let go.
func (a *App) holdMath(list []mathKey) (held []*mathDrawn) {
	m := &a.maths
	var keys []mathKey
	var into []*mathDrawn
	if m.drawn == nil {
		m.drawn = map[mathKey]*mathDrawn{}
	}
	for _, k := range list {
		d := m.drawn[k]
		if d == nil {
			m.ids++
			d = &mathDrawn{id: m.ids}
			m.drawn[k], m.order = d, append(m.order, k)
			keys, into = append(keys, k), append(into, d)
		}
		d.users++
		held = append(held, d)
	}
	m.trim()
	if len(keys) == 0 {
		return held
	}
	later(a, func(context.Context) ([]mathSVG, error) {
		out := make([]mathSVG, len(keys))
		for i, k := range keys {
			if got, err := m.engine.render(k.tex, k.display); err == nil {
				out[i] = got
			}
		}
		return out, nil
	}, func(out []mathSVG, _ error) {
		for i, d := range into {
			d.mathSVG, d.done = out[i], true
		}
	})
	return held
}

func (a *App) letMathGo(held []*mathDrawn) {
	for _, d := range held {
		d.users--
	}
	a.maths.trim()
}

// mathMarks counts what may start or end a formula.
func mathMarks(text string) int {
	n := 0
	for _, mark := range []string{"$", `\(`, `\)`, `\[`, `\]`, "```", "~~~"} {
		n += strings.Count(text, mark)
	}
	return n
}

// formulas are the TeX of the Markdown text that is complete: what is still
// being written is not math yet.
func formulas(text string) []mathKey {
	if !strings.Contains(text, "$") && !strings.Contains(text, `\(`) && !strings.Contains(text, `\[`) && !strings.Contains(text, "math") {
		return nil
	}
	doc := parser.New(parser.Default | parser.ExtDollarMath)
	doc.Set(text)
	var out []mathKey
	add := func(tex string, display bool) {
		if tex = strings.TrimSpace(tex); tex != "" && (display || !spansCode(tex)) {
			out = append(out, mathKey{tex, display})
		}
	}
	for i := range doc.Len() {
		switch block := doc.Block(i); {
		case block.Kind == parser.MathBlock && !block.Open:
			add(doc.Lines(i), true)
		case block.Kind == parser.CodeBlock && !block.Open && block.Language() == "math":
			add(doc.Lines(i), true)
		case block.Kind == parser.Paragraph || block.Kind == parser.Heading || block.Kind == parser.TableCell:
			for _, in := range doc.Inlines(i) {
				if in.Kind == parser.Math {
					add(in.Text, false)
				}
			}
		}
	}
	return out
}

// spansCode reports math within text that runs into a code span, as a price
// before `$HOME` does: it stays as written.
func spansCode(tex string) bool { return strings.Contains(tex, "`") }

// withMath makes view, a Markdown view of src, and typesets its formulas. The
// view does not ask again for the math of a paragraph that stays as it is, so
// it is made anew once they are all typeset, and as the find bar comes to
// match one, which then shows as its TeX.
func (a *App) withMath(src func() string, streaming func() bool, view func()) {
	c := ui.Current()
	marks, known := 0, []mathKey(nil)
	list := ui.NewMemoFunc(func() []mathKey {
		// The text of a reply still coming in is only read again for a new mark.
		text, now := src(), 0
		if streaming() {
			if now = mathMarks(text); now == marks {
				return known
			}
		}
		marks, known = now, formulas(text)
		return known
	}, slices.Equal)
	var held []*mathDrawn
	gone := false
	ui.OnCleanup(func() {
		gone = true
		if len(held) > 0 {
			a.post(func() { a.letMathGo(held) })
		}
	})
	ui.Effect(func() {
		keys := list.Get()
		if len(keys) == 0 && len(held) == 0 {
			return // most messages
		}
		c.After(0, a.do(func() {
			if gone {
				return
			}
			last := held
			held = a.holdMath(keys)
			a.letMathGo(last)
		}))
	})
	type shown struct {
		pending     bool
		drawn, find string
	}
	state := live(a, func() (now shown) {
		for _, k := range list.Get() {
			switch d := a.maths.drawn[k]; {
			case d == nil || !d.done:
				now.pending = true
			case d.svg != nil:
				now.drawn += strconv.Itoa(d.id) + " "
			}
			if a.mathFound(k.tex) {
				now.find = a.find.term
			}
		}
		return now
	})
	first, last := true, shown{}
	key := ui.NewMemo(func() shown {
		next, coming := state(), streaming()
		next.pending = next.pending && !first
		// A reply still coming in keeps its view, and its reveal.
		if first || !coming && !next.pending {
			first, last = false, next
		}
		return last
	})
	// A view takes its code colors as it is made. One without code to color
	// stays, for a new one loses the selection and a diagram shown as code.
	var worn codeLook
	turns := 0
	recolored := ui.NewMemo(func() int {
		if now := codeLookOf(c); worn != (codeLook{}) && worn != now && hasColoredCode(src()) {
			turns++
		}
		return turns
	})
	type made struct {
		shown shown
		turn  int
	}
	ui.DynamicOn(func() made { return made{key.Get(), recolored.Get()} }, func(made) {
		look := ui.Untrack(func() codeLook { return codeLookOf(c) })
		a.wearCodeColors(look)
		// Made anew for its colors, a view shows at once what it showed,
		// rather than reveal a reply still coming in from the start.
		if worn != (codeLook{}) && worn != look {
			for _, md := range []*markdown.Options{&a.md, &a.replyMD} {
				was := md.Reveal
				md.Reveal = &markdown.Reveal{Unit: markdown.AtOnce}
				defer func() { md.Reveal = was }()
			}
		}
		worn = look
		view()
	})
}

func neverStreaming() bool { return false }

// markdownView is markdown.View of finished text with its formulas typeset.
func (a *App) markdownView(src func() string, o *markdown.Options, then func(*markdown.ViewElement)) {
	a.withMath(src, neverStreaming, func() {
		v := markdown.View(src, o)
		if then != nil {
			then(v)
		}
	})
}

// mathFound reports a match of the find bar in tex, which has to be in view to
// be marked.
func (a *App) mathFound(tex string) bool {
	f := &a.find
	return f.open && f.term != "" && strings.Contains(strings.ToLower(tex), f.term)
}

// paint draws the formula in r, in the color of the text.
func (d *mathDrawn) paint(p *ui.Painter, r ui.Rect) {
	text := p.Theme().Text
	if !d.colored {
		p.Icon(d.svg, r, text)
		return
	}
	hex := fmt.Sprintf("#%02x%02x%02x", text.R, text.G, text.B)
	svg := d.tintedSVG
	if svg == nil || d.tintedHex != hex {
		var err error
		if svg, err = ui.ParseSVG([]byte(strings.ReplaceAll(d.source, "currentColor", hex))); err != nil {
			svg = d.svg
		}
		d.tintedHex, d.tintedSVG = hex, svg
	}
	p.Image(svg, r, ui.Contain)
}

// inlineMath is math within a line, on its baseline.
func (a *App) inlineMath(tex string, size float32) (markdown.InlineObject, bool) {
	tex = strings.TrimSpace(tex)
	d := a.maths.drawn[mathKey{tex: tex}]
	if d == nil || d.svg == nil || spansCode(tex) || a.mathFound(tex) {
		return markdown.InlineObject{}, false
	}
	return markdown.InlineObject{Width: d.width * size, Height: d.above * size, Depth: d.below * size, Draw: d.paint}, true
}

// mathBlock is display math: typeset once that is done, and its TeX until
// then, or when it cannot be.
func (a *App) mathBlock(tex string) {
	trimmed := strings.TrimSpace(tex)
	drawn := live(a, func() *mathDrawn {
		if d := a.maths.drawn[mathKey{trimmed, true}]; d != nil && d.svg != nil && !a.mathFound(trimmed) {
			return d
		}
		return nil
	})
	ui.Row().Style(s.Align(s.Start), s.Gap(8)).Role(ui.RoleGroup).Label("Math").Children(func() {
		shown := func(d *mathDrawn) {
			if d == nil {
				ui.Column().Style(s.Padding(6, 10), s.Radius(8), s.Background(s.Palette.SurfaceHover), s.Overflow(s.ScrollX)).Children(func() {
					ui.Text(tex).Style(s.Font("monospace"), fontSize(13), s.NoWrap(true))
				})
				return
			}
			// A change of the text size makes the blocks anew.
			size := ui.Untrack(ui.Current().Theme).FontSize
			w, h := d.width*size, (d.above+d.below)*size
			// Spacers center the scroller, which shrinks to scroll a wide one.
			ui.Row().Children(func() {
				ui.Spacer()
				ui.Column().Style(s.Shrink(1), s.MinWidth(0), s.Padding(6, 10), s.Overflow(s.ScrollX)).Children(func() {
					picture := ui.Box().Style(s.Width(w), s.Height(h), s.NoShrink(true), s.Overflow(s.Clip)).Role(ui.RoleImage).Label(trimmed)
					picture.Draw(d.paint).Children(func() {
						// Out of sight, for a selection across the block to copy.
						ui.Text(tex).Style(fontSize(4), s.TextColor(s.Palette.Text.Alpha(0)), s.NoWrap(true))
					})
				})
				ui.Spacer()
			})
		}
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Stretch)).Children(func() { ui.DynamicOn(drawn, shown) })
		ui.ButtonBase().Label("Copy TeX").Style(s.NoShrink(true), s.Padding(3, 7), s.Radius(5), s.Hover(s.Background(s.Palette.SurfaceHover))).
			Children(func() { ui.Text("Copy").Style(fontSize(12), s.TextColor(s.Palette.TextMuted)) }).
			OnClick(func() { copyText(trimmed) })
	})
}

// mathCode is a ```math block: math as $$ is, once its fence is closed.
func (a *App) mathCode(b *markdown.CodeBlockView) {
	ui.Show(b.Open, func() { b.Body() }, func() { ui.DynamicOn(b.Code, a.mathBlock) })
}
