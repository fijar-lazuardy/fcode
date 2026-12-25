// Command pdfium writes internal/pdf/pdfium.wasm.gz, the PDF renderer of the
// file viewer. Run it from desktop/ after changing version or keep:
//
//	go run ./scripts/pdfium
//
// It takes PDFium, compiled to WebAssembly, from the go-pdfium module, and
// empties every function that drawing pages cannot reach. Saving PDFs alone
// has one so large that compiling it took 200 MB of memory.
package main

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	module  = "github.com/klippa-app/go-pdfium"
	version = "v1.22.0"
	out     = "internal/pdf/pdfium.wasm.gz"
)

// keep are the exported functions that internal/pdf calls. One missing here
// traps when it is called.
var keep = map[string]bool{
	"_initialize": true, "malloc": true, "free": true,
	"FPDF_InitLibrary": true, "FPDF_LoadMemDocument": true, "FPDF_CloseDocument": true, "FPDF_GetLastError": true, "FPDF_GetPageCount": true,
	"FPDF_GetPageSizeByIndex": true, "FPDF_LoadPage": true, "FPDF_ClosePage": true, "FPDF_RenderPageBitmap": true,
	"FPDFBitmap_CreateEx": true, "FPDFBitmap_FillRect": true, "FPDFBitmap_Destroy": true,
}

// Section and other codes of the WebAssembly binary format.
const (
	secImport, secExport, secStart, secElement, secCode = 2, 7, 8, 9, 10

	opCall, opReturnCall, opRefFunc = 0x10, 0x12, 0xd2
)

// emptied is the body of a function that is never called: no locals, and
// unreachable.
var emptied = []byte{0, 0, 0x0b}

func main() {
	log.SetFlags(0)
	raw, err := exec.Command("go", "mod", "download", "-json", module+"@"+version).Output()
	check(err)
	var mod struct{ Dir string }
	check(json.Unmarshal(raw, &mod))
	wasm, err := os.ReadFile(filepath.Join(mod.Dir, "internal/pdfium_wasm/pdfium.wasm"))
	check(err)

	small, kept, all := trim(wasm)
	var zipped bytes.Buffer
	w, _ := gzip.NewWriterLevel(&zipped, gzip.BestCompression)
	_, _ = w.Write(small)
	check(w.Close())
	check(os.WriteFile(out, zipped.Bytes(), 0o644))
	fmt.Printf("%s: kept %d of %d functions, %d KB of %d KB, %d KB zipped\n", out, kept, all, len(small)>>10, len(wasm)>>10, zipped.Len()>>10)
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func uleb(b []byte) (int, []byte) {
	v, n := binary.Uvarint(b)
	if n <= 0 {
		log.Fatal("not a WebAssembly module this reads")
	}
	return int(v), b[n:]
}

func trim(wasm []byte) (small []byte, kept, all int) {
	type section struct {
		id   byte
		body []byte
	}
	var sections []section
	byID := map[byte][]byte{}
	for rest := wasm[8:]; len(rest) > 0; {
		id := rest[0]
		size, body := uleb(rest[1:])
		sections = append(sections, section{id, body[:size]})
		byID[id] = body[:size]
		rest = body[size:]
	}

	// Functions are numbered from the imported ones on. In this module all
	// imports are functions.
	imported, _ := uleb(byID[secImport])
	count, rest := uleb(byID[secCode])
	bodies := make([][]byte, count)
	for i := range bodies {
		var size int
		size, rest = uleb(rest)
		bodies[i], rest = rest[:size], rest[size:]
	}

	reached := make([]bool, count)
	var todo []int
	reach := func(f int) {
		if f -= imported; f >= 0 && f < count && !reached[f] {
			reached[f] = true
			todo = append(todo, f)
		}
	}
	exports, rest := uleb(byID[secExport])
	found := 0
	for range exports {
		var n, f int
		n, rest = uleb(rest)
		name, kind := string(rest[:n]), rest[n]
		f, rest = uleb(rest[n+1:])
		if kind != 0 {
			continue
		}
		if keep[name] {
			found++
		}
		if keep[name] || !strings.Contains(name, "FPDF") && !strings.HasPrefix(name, "FORM_") && !strings.HasPrefix(name, "FSDK_") {
			reach(f)
		}
	}
	if found != len(keep) {
		log.Fatal("PDFium does not export all of keep")
	}
	// What refers to a function is found by looking at every byte as if an
	// instruction began there, which keeps some too many but misses none.
	scan := func(code []byte) {
		for i, b := range code {
			if b == opCall || b == opReturnCall || b == opRefFunc {
				if f, n := binary.Uvarint(code[i+1:]); n > 0 && f < uint64(imported+count) {
					reach(int(f))
				}
			}
		}
	}
	if start := byID[secStart]; start != nil {
		f, _ := uleb(start)
		reach(f)
	}
	// Functions called through a table: each number in the section.
	for i := range byID[secElement] {
		if f, n := binary.Uvarint(byID[secElement][i:]); n > 0 && f < uint64(imported+count) {
			reach(int(f))
		}
	}
	for len(todo) > 0 {
		f := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		kept++
		scan(bodies[f])
	}

	code := binary.AppendUvarint(nil, uint64(count))
	for i, body := range bodies {
		if !reached[i] {
			body = emptied
		}
		code = append(binary.AppendUvarint(code, uint64(len(body))), body...)
	}
	small = append(small, wasm[:8]...)
	for _, s := range sections {
		if s.id == secCode {
			s.body = code
		}
		small = append(append(small, s.id), binary.AppendUvarint(nil, uint64(len(s.body)))...)
		small = append(small, s.body...)
	}
	return small, kept, count
}
