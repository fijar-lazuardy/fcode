// Package pdf renders PDF pages using a trimmed PDFium WebAssembly build run
// under wazero. It keeps one runtime lazily loaded and unloads it after being
// idle so PDF memory returns to the OS.
package pdf

import (
	"bytes"
	"compress/gzip"
	"context"
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
	"github.com/tetratelabs/wazero/imports/emscripten"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

// pdfiumWasm is written by desktop/scripts/pdfium.
//
//go:embed pdfium.wasm.gz
var pdfiumWasm []byte

const (
	// memoryLimitPages caps WebAssembly linear memory at 128 MiB (2048 × 64 KiB).
	memoryLimitPages = 2048
	// idleTimeout is how long the runtime stays loaded after the last PDF call.
	idleTimeout = 30 * time.Second
	// callTimeout bounds one open or page render so malformed PDFs cannot hang.
	callTimeout = 15 * time.Second

	// MaxRenderPixels bounds one rendered page bitmap (~48 MiB RGBA).
	MaxRenderPixels = 4096 * 3072

	fpdfErrPassword = 4
	fpdfErrSecurity = 5

	formatBGRA             = 4
	renderAnnot            = 0x01
	renderReverseByteOrder = 0x10
)

var (
	ErrPassword = errors.New("this PDF requires a password")
	ErrSecurity = errors.New("this PDF uses unsupported security")
	ErrInvalid  = errors.New("this PDF could not be read")
	ErrTimeout  = errors.New("this PDF took too long to draw")
	ErrSize     = errors.New("invalid PDF page size")
)

// PageSize is a page's dimensions in PDF points (1/72 inch).
type PageSize struct {
	Width  float64
	Height float64
}

// Document holds a validated PDF's bytes and page sizes. Rendering goes
// through the Engine, which can unload and re-open transparently after idling.
type Document struct {
	id    uint64
	data  []byte
	pages []PageSize
}

func (d *Document) PageCount() int {
	if d == nil {
		return 0
	}
	return len(d.pages)
}

func (d *Document) PageSize(index int) PageSize {
	if d == nil || index < 0 || index >= len(d.pages) {
		return PageSize{}
	}
	return d.pages[index]
}

var nextDocID atomic.Uint64

// Engine manages a single lazy PDFium WebAssembly runtime. Zero value is ready.
type Engine struct {
	IdleTimeout time.Duration // defaults to idleTimeout when <= 0

	mu      sync.Mutex
	runtime wazero.Runtime
	mod     api.Module
	fns     map[string]api.Function
	unload  *time.Timer

	// active caches the last opened PDF handle inside mod so rendering adjacent
	// pages does not copy and re-parse the file each time.
	activeID  uint64
	activeDoc uint64
	activeBuf uint64
}

// Open validates data as a PDF and returns its page sizes.
func (e *Engine) Open(ctx context.Context, data []byte) (*Document, error) {
	if len(data) == 0 {
		return nil, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	e.mu.Lock()
	defer e.mu.Unlock()
	e.resetIdleTimer()

	if err := e.load(ctx); err != nil {
		return nil, err
	}
	doc := &Document{id: nextDocID.Add(1), data: data}
	if err := e.ensureOpen(ctx, doc); err != nil {
		if ctx.Err() != nil {
			e.drop()
			return nil, ErrTimeout
		}
		return nil, err
	}
	count, err := e.call(ctx, "FPDF_GetPageCount", e.activeDoc)
	if err != nil {
		e.drop()
		if ctx.Err() != nil {
			return nil, ErrTimeout
		}
		return nil, err
	}
	n := int(int32(count))
	if n <= 0 {
		e.closeActive(ctx)
		return nil, ErrInvalid
	}
	sizeBuf, err := e.call(ctx, "malloc", 16)
	if err != nil || sizeBuf == 0 {
		e.drop()
		return nil, ErrInvalid
	}
	defer func() {
		_, _ = e.call(context.Background(), "free", sizeBuf)
	}()

	pages := make([]PageSize, n)
	for i := range n {
		ok, err := e.call(ctx, "FPDF_GetPageSizeByIndex", e.activeDoc, uint64(i), sizeBuf, sizeBuf+8)
		if err != nil {
			e.drop()
			if ctx.Err() != nil {
				return nil, ErrTimeout
			}
			return nil, err
		}
		if int32(ok) == 0 {
			e.closeActive(ctx)
			return nil, ErrInvalid
		}
		raw, okRead := e.mod.Memory().Read(uint32(sizeBuf), 16)
		if !okRead {
			e.drop()
			return nil, ErrInvalid
		}
		w := float64fromLE(raw[:8])
		h := float64fromLE(raw[8:16])
		if !(w > 0 && w <= 14400) || !(h > 0 && h <= 14400) {
			w, h = 612, 792
		}
		pages[i] = PageSize{Width: w, Height: h}
	}
	doc.pages = pages
	return doc, nil
}

// RenderPage renders page index into an opaque RGBA image of width×height pixels.
func (e *Engine) RenderPage(ctx context.Context, doc *Document, index, width, height int) (*image.RGBA, error) {
	if doc == nil || index < 0 || index >= len(doc.pages) {
		return nil, ErrInvalid
	}
	if width <= 0 || height <= 0 || width > MaxRenderPixels || height > MaxRenderPixels || int64(width) > MaxRenderPixels/int64(height) {
		return nil, ErrSize
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()

	e.mu.Lock()
	defer e.mu.Unlock()
	e.resetIdleTimer()

	if err := e.load(ctx); err != nil {
		return nil, err
	}
	if err := e.ensureOpen(ctx, doc); err != nil {
		if ctx.Err() != nil {
			e.drop()
			return nil, ErrTimeout
		}
		return nil, err
	}
	pg, err := e.call(ctx, "FPDF_LoadPage", e.activeDoc, uint64(index))
	if err != nil {
		e.drop()
		if ctx.Err() != nil {
			return nil, ErrTimeout
		}
		return nil, err
	}
	if pg == 0 {
		return nil, ErrInvalid
	}
	defer func() {
		_, _ = e.call(context.Background(), "FPDF_ClosePage", pg)
	}()

	stride := width * 4
	byteLen := uint64(stride) * uint64(height)
	bufPtr, err := e.call(ctx, "malloc", byteLen)
	if err != nil || bufPtr == 0 {
		e.drop()
		if ctx.Err() != nil {
			return nil, ErrTimeout
		}
		return nil, errors.New("not enough memory to draw this PDF page")
	}
	defer func() {
		_, _ = e.call(context.Background(), "free", bufPtr)
	}()

	bm, err := e.call(ctx, "FPDFBitmap_CreateEx", uint64(width), uint64(height), formatBGRA, bufPtr, uint64(stride))
	if err != nil || bm == 0 {
		e.drop()
		if ctx.Err() != nil {
			return nil, ErrTimeout
		}
		return nil, ErrInvalid
	}
	defer func() {
		_, _ = e.call(context.Background(), "FPDFBitmap_Destroy", bm)
	}()

	// White opaque background so transparent PDF pages remain legible in dark UI.
	if _, err := e.call(ctx, "FPDFBitmap_FillRect", bm, 0, 0, uint64(width), uint64(height), 0xffffffff); err != nil {
		e.drop()
		return nil, err
	}
	if _, err := e.call(ctx, "FPDF_RenderPageBitmap", bm, pg, 0, 0, uint64(width), uint64(height), 0, renderAnnot|renderReverseByteOrder); err != nil {
		e.drop()
		if ctx.Err() != nil {
			return nil, ErrTimeout
		}
		return nil, err
	}

	raw, ok := e.mod.Memory().Read(uint32(bufPtr), uint32(byteLen))
	if !ok {
		e.drop()
		return nil, ErrInvalid
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	copy(img.Pix, raw)
	return img, nil
}

// Release closes doc's cached PDFium handle if it is the active document, while
// leaving the runtime warm until the idle timer expires.
func (e *Engine) Release(doc *Document) {
	if doc == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.activeID == doc.id {
		e.closeActive(context.Background())
	}
}

// Unload immediately closes the WebAssembly runtime and returns freed memory to
// the OS.
func (e *Engine) Unload() {
	e.mu.Lock()
	if e.unload != nil {
		e.unload.Stop()
		e.unload = nil
	}
	e.drop()
	e.mu.Unlock()
	debug.FreeOSMemory()
}

// Loaded reports whether the WebAssembly runtime is currently initialized.
func (e *Engine) Loaded() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.mod != nil
}

func (e *Engine) resetIdleTimer() {
	d := e.IdleTimeout
	if d <= 0 {
		d = idleTimeout
	}
	if e.unload != nil {
		e.unload.Stop()
	}
	e.unload = time.AfterFunc(d, e.Unload)
}

func (e *Engine) load(ctx context.Context) error {
	if e.mod != nil {
		return nil
	}
	zr, err := gzip.NewReader(bytes.NewReader(pdfiumWasm))
	if err != nil {
		return err
	}
	wasm, err := io.ReadAll(zr)
	_ = zr.Close()
	if err != nil {
		return err
	}

	cfg := wazero.NewRuntimeConfig().
		WithCoreFeatures(api.CoreFeaturesV2 | experimental.CoreFeaturesExceptionHandling).
		WithMemoryLimitPages(memoryLimitPages).
		WithCloseOnContextDone(true)
	r := wazero.NewRuntimeWithConfig(ctx, cfg)
	if _, err := wasi_snapshot_preview1.Instantiate(ctx, r); err != nil {
		_ = r.Close(context.Background())
		return err
	}
	cm, err := r.CompileModule(ctx, wasm)
	wasm = nil
	if err != nil {
		_ = r.Close(context.Background())
		return err
	}
	hb := r.NewHostModuleBuilder("env")
	ex, err := emscripten.NewFunctionExporterForModule(cm)
	if err != nil {
		_ = r.Close(context.Background())
		return err
	}
	ex.ExportFunctions(hb)
	for _, f := range cm.ImportedFunctions() {
		modName, fnName, _ := f.Import()
		if modName == "env" && !strings.HasPrefix(fnName, "invoke_") && fnName != "emscripten_notify_memory_growth" {
			results := len(f.ResultTypes())
			hb.NewFunctionBuilder().WithGoModuleFunction(api.GoModuleFunc(func(_ context.Context, _ api.Module, stack []uint64) {
				for i := range results {
					stack[i] = 0
				}
			}), f.ParamTypes(), f.ResultTypes()).Export(fnName)
		}
	}
	if _, err := hb.Instantiate(ctx); err != nil {
		_ = r.Close(context.Background())
		return err
	}
	mod, err := r.InstantiateModule(ctx, cm, wazero.NewModuleConfig().WithStartFunctions("_initialize").WithName(""))
	if err != nil {
		_ = r.Close(context.Background())
		return err
	}
	fns := map[string]api.Function{}
	for _, name := range []string{
		"malloc", "free",
		"FPDF_InitLibrary", "FPDF_LoadMemDocument", "FPDF_CloseDocument",
		"FPDF_GetLastError", "FPDF_GetPageCount", "FPDF_GetPageSizeByIndex",
		"FPDF_LoadPage", "FPDF_ClosePage", "FPDF_RenderPageBitmap",
		"FPDFBitmap_CreateEx", "FPDFBitmap_FillRect", "FPDFBitmap_Destroy",
	} {
		fn := mod.ExportedFunction(name)
		if fn == nil {
			_ = r.Close(context.Background())
			return fmt.Errorf("pdfium export %s is missing", name)
		}
		fns[name] = fn
	}
	e.runtime, e.mod, e.fns = r, mod, fns
	if _, err := e.call(ctx, "FPDF_InitLibrary"); err != nil {
		e.drop()
		return err
	}
	return nil
}

func (e *Engine) ensureOpen(ctx context.Context, doc *Document) error {
	if e.activeID == doc.id && e.activeDoc != 0 {
		return nil
	}
	e.closeActive(ctx)
	ptr, err := e.call(ctx, "malloc", uint64(len(doc.data)))
	if err != nil || ptr == 0 {
		return errors.New("not enough memory to open this PDF")
	}
	if !e.mod.Memory().Write(uint32(ptr), doc.data) {
		_, _ = e.call(context.Background(), "free", ptr)
		return errors.New("not enough memory to open this PDF")
	}
	handle, err := e.call(ctx, "FPDF_LoadMemDocument", ptr, uint64(len(doc.data)), 0)
	if err != nil {
		_, _ = e.call(context.Background(), "free", ptr)
		return err
	}
	if handle == 0 {
		code, _ := e.call(context.Background(), "FPDF_GetLastError")
		_, _ = e.call(context.Background(), "free", ptr)
		switch code {
		case fpdfErrPassword:
			return ErrPassword
		case fpdfErrSecurity:
			return ErrSecurity
		default:
			return ErrInvalid
		}
	}
	e.activeID, e.activeDoc, e.activeBuf = doc.id, handle, ptr
	return nil
}

func (e *Engine) closeActive(ctx context.Context) {
	if e.mod == nil {
		e.activeID, e.activeDoc, e.activeBuf = 0, 0, 0
		return
	}
	if e.activeDoc != 0 {
		_, _ = e.call(ctx, "FPDF_CloseDocument", e.activeDoc)
	}
	if e.activeBuf != 0 {
		_, _ = e.call(ctx, "free", e.activeBuf)
	}
	e.activeID, e.activeDoc, e.activeBuf = 0, 0, 0
}

func (e *Engine) drop() {
	if e.runtime != nil {
		_ = e.runtime.Close(context.Background())
	}
	e.runtime, e.mod, e.fns = nil, nil, nil
	e.activeID, e.activeDoc, e.activeBuf = 0, 0, 0
}

func (e *Engine) call(ctx context.Context, name string, args ...uint64) (uint64, error) {
	fn := e.fns[name]
	if fn == nil {
		return 0, fmt.Errorf("pdfium export %s is missing", name)
	}
	res, err := fn.Call(ctx, args...)
	if err != nil {
		return 0, err
	}
	if len(res) > 0 {
		return res[0], nil
	}
	return 0, nil
}

func float64fromLE(b []byte) float64 {
	bits := binary.LittleEndian.Uint64(b)
	return float64FromBits(bits)
}

func float64FromBits(b uint64) float64 { return api.DecodeF64(b) }
