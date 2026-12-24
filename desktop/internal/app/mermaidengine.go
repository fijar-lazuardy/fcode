package app

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"runtime/debug"
	"runtime/metrics"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
)

// mermaidJS is made by scripts/mermaid.sh.
//
//go:embed mermaid.js.gz
var mermaidJS []byte

// The limits of one diagram. The renderer itself refuses a source over 50,000
// characters.
const (
	mermaidTimeout = 5 * time.Second
	mermaidMemory  = 256 << 20
	mermaidOutput  = 500_000 // bytes of SVG; more would take long to draw
	// mermaidIdle is how long the engine, some 13 MB, is kept after a diagram.
	mermaidIdle = 30 * time.Second
)

var (
	errDiagramSlow   = errors.New("it takes too long to draw")
	errDiagramMemory = errors.New("it takes too much memory to draw")
)

// mermaidEngine turns Mermaid into SVG, one diagram at a time. The JavaScript
// it runs has no access to files or the network.
type mermaidEngine struct {
	mu     sync.Mutex
	vm     *goja.Runtime // nil until needed
	fn     goja.Callable
	unload *time.Timer
}

func (m *mermaidEngine) load() error {
	if m.vm != nil {
		return nil
	}
	zr, err := gzip.NewReader(bytes.NewReader(mermaidJS))
	if err != nil {
		return err
	}
	src, err := io.ReadAll(zr)
	if err != nil {
		return err
	}
	vm := goja.New()
	vm.SetMaxCallStackSize(4096)
	if _, err := vm.RunScript("mermaid.js", string(src)); err != nil {
		return err
	}
	fn, ok := goja.AssertFunction(vm.Get("pele").ToObject(vm).Get("render"))
	if !ok {
		return errors.New("the renderer is broken")
	}
	m.vm, m.fn = vm, fn
	return nil
}

func (m *mermaidEngine) drop() { m.vm, m.fn = nil, nil }

// unloadIdle forgets the engine and has the system get back what drawing took,
// some 40 MB, which Go by itself would keep for minutes.
func (m *mermaidEngine) unloadIdle() {
	m.mu.Lock()
	m.drop()
	m.mu.Unlock()
	debug.FreeOSMemory()
}

// render may take a while: never on the main thread.
func (m *mermaidEngine) render(source string) (svg string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	defer func() {
		if p := recover(); p != nil {
			m.drop()
			err = fmt.Errorf("the renderer failed: %v", p)
		}
	}()
	if m.unload != nil {
		m.unload.Stop()
	}
	m.unload = time.AfterFunc(mermaidIdle, m.unloadIdle)
	if err := m.load(); err != nil {
		return "", err
	}
	unguard := guard(m.vm, mermaidTimeout, mermaidMemory)
	v, err := m.fn(goja.Undefined(), m.vm.ToValue(source), m.vm.ToValue(map[string]any{
		"links": false, "images": false, "autoDirection": false, "fontSize": 14, "outputLimit": mermaidOutput,
	}))
	unguard()
	var thrown *goja.Exception
	var stopped *goja.InterruptedError
	switch {
	case errors.As(err, &stopped):
		m.drop() // it may have stopped halfway through a change
		reason, _ := stopped.Value().(error)
		return "", reason
	case errors.As(err, &thrown):
		if o, ok := thrown.Value().(*goja.Object); ok {
			// Below its first line are the parser's names for what it expected.
			return "", errors.New(strings.TrimRight(firstLine(o.Get("message").String()), ":."))
		}
		return "", errors.New(thrown.Value().String())
	case err != nil:
		m.drop()
		return "", err
	}
	return v.ToObject(m.vm).Get("svg").String(), nil
}

// guard stops what vm runs once it takes too long or the app's memory grew by
// too much. Call what it returns when it is done.
func guard(vm *goja.Runtime, limit time.Duration, memory uint64) func() {
	heap := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(heap)
	most := heap[0].Value.Uint64() + memory
	done, left := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(left)
		late := time.NewTimer(limit)
		defer late.Stop()
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-late.C:
				vm.Interrupt(errDiagramSlow)
				return
			case <-tick.C:
				if metrics.Read(heap); heap[0].Value.Uint64() > most {
					vm.Interrupt(errDiagramMemory)
					return
				}
			}
		}
	}()
	return func() {
		close(done)
		<-left
		vm.ClearInterrupt()
	}
}
