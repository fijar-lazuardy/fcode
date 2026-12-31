package app

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"regexp"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
	"github.com/egoist/mygo/ui"
)

// mathJS is made by scripts/mathjax.sh.
//
//go:embed mathjax.js.gz
var mathJS []byte

// The limits of one formula. Measured: most take 4 to 30 ms, and the largest
// that finish within the time grow the heap by about 60 MB.
const (
	mathTimeout = time.Second
	mathMemory  = 128 << 20
	mathInput   = 4000      // bytes of TeX
	mathOutput  = 1_000_000 // bytes of SVG; more would take long to draw
	// mathIdle is how long the engine, some 20 MB, is kept after a formula.
	mathIdle = 30 * time.Second
)

var (
	errMathLong   = errors.New("the formula is too long")
	errMathBroken = errors.New("the formula cannot be drawn")
	viewBoxAttr   = regexp.MustCompile(`viewBox="([^"]*)"`)
	paintAttr     = regexp.MustCompile(`(?:fill|stroke)="([^"]*)"`)
)

// mathSVG is a typeset formula. Its sizes are in ems of the text around it.
type mathSVG struct {
	svg    *ui.SVG
	source string // the SVG, in currentColor; kept of a colored formula only
	// colored says the formula sets colors of its own, so that it is drawn
	// as a picture rather than as a shape in the color of the text.
	colored             bool
	width, above, below float32
}

// mathEngine turns TeX into SVG, one formula at a time, with a JavaScript
// engine of its own that has no access to files or the network.
type mathEngine struct {
	mu     sync.Mutex
	vm     *goja.Runtime // nil until needed
	fn     goja.Callable
	unload *time.Timer
	uses   int // tells a timer whether the engine was used since
}

func (m *mathEngine) load() error {
	if m.vm != nil {
		return nil
	}
	zr, err := gzip.NewReader(bytes.NewReader(mathJS))
	if err != nil {
		return err
	}
	src, err := io.ReadAll(zr)
	if err != nil {
		return err
	}
	vm := goja.New()
	vm.SetMaxCallStackSize(4096)
	if _, err := vm.RunScript("mathjax.js", string(src)); err != nil {
		return err
	}
	fn, ok := goja.AssertFunction(vm.Get("fcodeMath").ToObject(vm).Get("render"))
	if !ok {
		return errors.New("the typesetter is broken")
	}
	m.vm, m.fn = vm, fn
	return nil
}

func (m *mathEngine) drop() { m.vm, m.fn = nil, nil }

func (m *mathEngine) unloadIdle(uses int) {
	m.mu.Lock()
	idle := m.uses == uses
	if idle {
		m.drop()
	}
	m.mu.Unlock()
	if idle {
		debug.FreeOSMemory()
	}
}

// render may take a while: never on the main thread.
func (m *mathEngine) render(tex string, display bool) (out mathSVG, err error) {
	if len(tex) > mathInput {
		return out, errMathLong
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	defer func() {
		if p := recover(); p != nil {
			m.drop()
			err = fmt.Errorf("the typesetter failed: %v", p)
		}
	}()
	if m.unload != nil {
		m.unload.Stop()
	}
	m.uses++
	defer func() {
		uses := m.uses
		m.unload = time.AfterFunc(mathIdle, func() { m.unloadIdle(uses) })
	}()
	if err := m.load(); err != nil { // outside the guard: the first load is slow
		return out, err
	}
	unguard := guard(m.vm, mathTimeout, mathMemory)
	v, err := m.fn(goja.Undefined(), m.vm.ToValue(tex), m.vm.ToValue(display))
	unguard()
	var thrown *goja.Exception
	switch {
	case errors.As(err, &thrown):
		return out, errMathBroken
	case err != nil:
		m.drop() // it may have stopped halfway through a change
		return out, err
	}
	return parseMath(v.String())
}

func parseMath(source string) (mathSVG, error) {
	out := mathSVG{source: source}
	box := viewBoxAttr.FindStringSubmatch(source)
	// An align with a \tag fills whatever width it is given.
	if len(source) > mathOutput || box == nil || strings.Contains(source, `width="100%"`) {
		return out, errMathBroken
	}
	// MathJax draws in thousandths of an em, with the baseline at y=0.
	var n [4]float32
	fields := strings.Fields(box[1])
	if len(fields) != len(n) {
		return out, errMathBroken
	}
	for i, f := range fields {
		v, err := strconv.ParseFloat(f, 32)
		if err != nil {
			return out, errMathBroken
		}
		n[i] = float32(v) / 1000
	}
	out.width, out.above, out.below = n[2], -n[1], n[1]+n[3]
	if out.width <= 0 || out.above+out.below <= 0 {
		return out, errMathBroken
	}
	svg, err := ui.ParseSVG([]byte(source))
	if err != nil || len(svg.Unsupported()) > 0 {
		return out, errMathBroken
	}
	out.svg = svg
	for _, p := range paintAttr.FindAllStringSubmatch(source, -1) {
		out.colored = out.colored || p[1] != "currentColor" && p[1] != "none"
	}
	if !out.colored {
		out.source = "" // only a colored formula is drawn anew from it
	}
	return out, nil
}
