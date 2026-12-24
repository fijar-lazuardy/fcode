package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dop251/goja"
	"github.com/egoist/mygo/ui"
)

func sampleDiagram(t *testing.T, name string) string {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("testdata", "mermaid", name+".mmd"))
	if err != nil {
		t.Fatal(err)
	}
	return string(src)
}

func fencedDiagram(src string) string { return "```mermaid\n" + src + "\n```" }

// A new renderer, engine or MyGo may lose a kind of diagram, or draw it with
// parts missing.
func TestEveryKindOfDiagramIsDrawn(t *testing.T) {
	files, _ := filepath.Glob("testdata/mermaid/*.mmd")
	if len(files) < 16 {
		t.Fatalf("only %d samples", len(files))
	}
	var m mermaidEngine
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".mmd")
		out, err := m.render(sampleDiagram(t, name))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		svg, err := ui.ParseSVG([]byte(themedDiagram(out)))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if missing := svg.Unsupported(); len(missing) > 0 {
			t.Errorf("%s: MyGo leaves out %q", name, missing)
		}
		for _, dark := range []bool{false, true} {
			img := svg.WithDark(dark).Image(200, 200, nil)
			colors := map[uint32]bool{}
			for i := 0; i < len(img.Pix); i += 4 {
				colors[uint32(img.Pix[i])<<16|uint32(img.Pix[i+1])<<8|uint32(img.Pix[i+2])] = true
			}
			if len(colors) < 10 {
				t.Errorf("%s, dark %v: only %d colors, so next to nothing is drawn", name, dark, len(colors))
			}
		}
	}
}

func TestReplyShowsItsDiagram(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.thread("t1", threadSnap{items: replyItems("This is how it works:\n\n" + fencedDiagram(sampleDiagram(t, "flowchart")) + "\n\nAsk away.")})
	h.settle()
	h.hides("subgraph client")
	h.snapshot("mermaid")
	h.stale = true // a new view shows the diagram
	h.click("Show code")
	h.settle()
	h.shows("subgraph client", "Show diagram")
	h.snapshot("mermaid-code")
	h.click("Show diagram")
	h.settle()
	h.hides("subgraph client")
	h.click("Open diagram")
	h.settle()
	h.shows("Diagram", "%")
	h.snapshot("mermaid-viewer")
	h.key(0, ui.KeyEscape)
	h.tt.Advance(1e9)
	h.settle()
	if h.a.viewing.Peek() != (imageRef{}) {
		t.Fatal("still open")
	}
	h.resize(480, 360)
	h.snapshot("mermaid-small")
}

func TestHalfWrittenDiagramStaysCode(t *testing.T) {
	h := openThread(t, threadSnap{})
	items := replyItems("```mermaid\nflowchart LR\n  A --> B\n")
	reply := items[1].(map[string]any)
	reply["streaming"], reply["status"] = true, "running"
	h.stale = true // a new view shows all of a reply being written at once
	h.thread("t1", threadSnap{items: items})
	h.tt.Advance(3 * time.Second)
	h.settle()
	h.shows("A --> B")
	if n := len(h.a.diagrams.drawn); n != 0 {
		t.Fatalf("%d drawn before the end", n)
	}
	reply["text"], reply["streaming"], reply["status"] = fencedDiagram("flowchart LR\n  A --> B"), false, "completed"
	h.thread("t1", threadSnap{items: items})
	h.tt.Advance(3 * time.Second)
	h.settle()
	h.hides("A --> B")
	h.shows("Show code")
}

func TestBrokenDiagramShowsItsCodeAndWhy(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.thread("t1", threadSnap{items: replyItems(fencedDiagram("sequenceDiagram\n  Foo bar") + "\n\n" + fencedDiagram("hello there"))})
	h.settle()
	h.snapshot("mermaid-broken")
	h.shows("Foo bar", "hello there", "Could not draw the diagram: Parse error on line 2", "No diagram type detected")
	h.hides("Expecting", "Show code")
}

// The find bar counts matches in the code, so a match hidden by a diagram
// would have it mark another one.
func TestFindShowsTheCodeOfADiagramWithAMatch(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.thread("t1", threadSnap{items: replyItems(fencedDiagram("flowchart LR\n  Alpha --> Beta"))})
	h.settle()
	h.hides("Alpha --> Beta")
	h.stale = true // a new view has another focus
	h.a.openFind()
	h.settle()
	h.a.find.query.Set("alpha")
	h.a.findTerm()
	h.settle()
	h.shows("Alpha --> Beta")
	h.a.closeFind()
	h.settle()
	h.hides("Alpha --> Beta")
}

// Text the theme's white would hide on a color meant for a white page.
func TestTextShowsOnColoredNodesInTheDark(t *testing.T) {
	got := themedDiagram(`<svg viewBox="0 0 9 9"><rect style="fill:#bbf;"/><text class="pele-label" x="0">a</text>`)
	if !strings.Contains(got, `<text class="pele-label" fill="#18181b"`) {
		t.Fatal(got)
	}
}

func TestRunawayDiagramIsStopped(t *testing.T) {
	for script, want := range map[string]error{
		`for (;;) {}`: errDiagramSlow,
		`const a = []; for (;;) a.push("x".repeat(1000) + a.length)`: errDiagramMemory,
	} {
		vm := goja.New()
		limit := 10 * time.Second
		if want == errDiagramSlow {
			limit = 50 * time.Millisecond
		}
		release := guard(vm, limit, 64<<20)
		_, err := vm.RunString(script)
		release()
		var stopped *goja.InterruptedError
		if !errors.As(err, &stopped) || stopped.Value() != want {
			t.Errorf("%s: %v", script, err)
		}
		if _, err := vm.RunString("1"); err != nil {
			t.Errorf("the next diagram is stopped too: %v", err)
		}
	}
}

func bigFlowchart(nodes int) string {
	var b strings.Builder
	b.WriteString("flowchart TD\n")
	for i := 1; i < nodes; i++ {
		fmt.Fprintf(&b, "n%d[Step number %d] -->|goes to| n%d{Choice %d}\n", i*7%nodes/2, i*7%nodes/2, i, i)
	}
	return b.String()
}

func BenchmarkMermaid(b *testing.B) {
	b.Run("load", func(b *testing.B) {
		for b.Loop() {
			var m mermaidEngine
			if err := m.load(); err != nil {
				b.Fatal(err)
			}
		}
	})
	for _, nodes := range []int{10, 450} {
		var m mermaidEngine
		var svg *ui.SVG
		b.Run(fmt.Sprintf("render/%d", nodes), func(b *testing.B) {
			for b.Loop() {
				out, err := m.render(bigFlowchart(nodes))
				if err != nil {
					b.Fatal(err)
				}
				svg, _ = ui.ParseSVG([]byte(themedDiagram(out)))
			}
		})
		b.Run(fmt.Sprintf("draw/%d", nodes), func(b *testing.B) {
			w, h := svg.Size()
			w, h = fitWithin(w*2, h*2, 1500, 2*maxDiagramHeight)
			for b.Loop() {
				svg.Image(int(w), int(h), nil)
			}
		})
	}
}
