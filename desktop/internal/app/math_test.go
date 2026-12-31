package app

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestFormulasAreTypeset(t *testing.T) {
	var m mathEngine
	for _, tex := range []string{
		`x^2`, `\frac{a+b}{c_1}`, `\begin{pmatrix} a & b \\ c & d \end{pmatrix}`,
		`\begin{aligned} a &= b \\ c &= d \end{aligned}`, `f(x) = \begin{cases} 1 & x > 0 \\ 0 & \text{else} \end{cases}`,
		`\sum_{i=1}^{n} \int_0^\infty \sqrt[3]{x}\,dx`, `\alpha\beta\Gamma \to \mathbb{R} \mathbb{1}`,
		`\hat{x} + \vec{y} + \boldsymbol{\theta}`, `\braket{a|b} + \cancel{x} + \binom{n}{k}`,
	} {
		got, err := m.render(tex, true)
		if err != nil || got.svg == nil || got.width <= 0 || got.above <= 0 || got.colored {
			t.Errorf("%s: %+v, %v", tex, got, err)
		}
	}
	// A fraction reaches below the baseline.
	if got, err := m.render(`\frac{1}{2}`, false); err != nil || got.below < 0.2 || got.above < 0.5 {
		t.Errorf("fraction: %+v, %v", got, err)
	}
	if got, err := m.render(`\color{red}{x} + y`, false); err != nil || !got.colored {
		t.Errorf("colour: %+v, %v", got, err)
	}
}

// What cannot be drawn stays TeX, and leaves the engine to draw the next.
func TestFormulasThatCannotBeTypeset(t *testing.T) {
	var m mathEngine
	for _, tex := range []string{
		`\frac{`, `\nosuchcommand`, `\href{https://example.com}{x}`, `\require{html}`, `\def\a{\a}\a`,
		`\begin{align} a &= b \tag{1} \end{align}`, strings.Repeat("x", mathInput+1),
	} {
		if got, err := m.render(tex, true); err == nil {
			t.Errorf("%.40s: typeset, %g ems wide", tex, got.width)
		}
	}
	started := time.Now()
	if _, err := m.render(strings.Repeat("x^2+", mathInput/4), true); err == nil {
		t.Error("a formula too slow to draw was drawn")
	} else if took := time.Since(started); took > 5*mathTimeout {
		t.Errorf("stopped only after %v", took)
	}
	if _, err := m.render(`x^2`, false); err != nil {
		t.Errorf("after those: %v", err)
	}
}

func TestOnlyCompleteFormulasAreAskedFor(t *testing.T) {
	text := "Let $x_i$ and \\(y\\) be.\n\n$$a+b$$\n\n\\[ c \\]\n\n```math\nd\n```\n\n" +
		"``` math\ng\n```\n\nIt costs $5 and $10, or `$e$`, $HOME and\n\n```sh\necho $f$\n```\n\n$$\nunfinished"
	var got []string
	for _, k := range formulas(text) {
		if k.display {
			got = append(got, "block "+k.tex)
		} else {
			got = append(got, k.tex)
		}
	}
	want := "x_i|y|block a+b|block c|block d|block g"
	if strings.Join(got, "|") != want {
		t.Errorf("%q", got)
	}
}

const mathReply = "The roots of $ax^2+bx+c=0$ are\n\n$$x = \\frac{-b \\pm \\sqrt{b^2-4ac}}{2a}$$\n\n" +
	"so $\\color{red}{\\Delta} = b^2-4ac$ decides, and $\\nosuch$ stays.\n\n" +
	"```math\n\\begin{pmatrix} a & b \\\\ c & d \\end{pmatrix}\n```\n\nIt costs $5 and $10."

func TestReplyShowsItsMath(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.thread("t1", threadSnap{items: replyItems(mathReply)})
	h.settle()
	h.shows("The roots of ￼ are", "so ￼ decides, and \\nosuch stays.", "It costs $5 and $10.")
	h.hides("ax^2+bx+c=0")
	if !h.drawnBlock(quadratic) || len(h.a.maths.drawn) != 5 {
		t.Fatalf("drawn %v, texts %q", h.a.maths.drawn, h.tt.Texts())
	}
	h.snapshot("math")

	h.stale = true // a new view has no toast
	h.click("Copy TeX")
	if got := h.tt.Clipboard(); got != quadratic {
		t.Errorf("copied %q", got)
	}

	// Selected text copies as its source.
	from, _ := h.tt.Find("The roots of ￼ are")
	to, ok := h.tt.Find("It costs $5 and $10.")
	if !ok {
		t.Fatalf("texts %q", h.tt.Texts())
	}
	h.tt.Drag(ui.Point{X: from.X + 1, Y: from.Y + 2}, ui.Point{X: to.X + to.W - 1, Y: to.Y + to.H/2})
	h.stale = true
	h.settle()
	h.tt.Key(ui.Cmd, ui.KeyC)
	for _, want := range []string{"$ax^2+bx+c=0$", `\frac{-b`, `begin{pmatrix}`} {
		if got := h.tt.Clipboard(); !strings.Contains(got, want) {
			t.Errorf("no %q in %q", want, got)
		}
	}
}

// A match of the find bar has to be in view to be marked.
func TestFindShowsTheTeXOfAMatch(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.thread("t1", threadSnap{items: replyItems(mathReply)})
	h.settle()
	h.shows("so ￼ decides, and \\nosuch stays.")
	h.a.openFind()
	h.settle()
	h.a.find.query.Set("4ac")
	h.a.findTerm()
	h.stale = true
	h.settle()
	if h.drawnBlock(quadratic) || h.tt.HasText("so ￼ decides, and \\nosuch stays.") {
		t.Fatalf("a match stays drawn: %q", h.tt.Texts())
	}
	h.shows("The roots of ￼ are") // no match
	h.a.closeFind()
	h.settle()
	h.shows("so ￼ decides, and \\nosuch stays.")
	if !h.drawnBlock(quadratic) {
		t.Fatal("not drawn again")
	}
}

const quadratic = `x = \frac{-b \pm \sqrt{b^2-4ac}}{2a}`

func (h *harness) drawnBlock(tex string) bool {
	for _, n := range h.tt.AccessAll() {
		if n.Role == ui.RoleImage && n.Name == tex {
			return true
		}
	}
	return false
}

// Wide display math scrolls sideways, and a long one does not widen the
// window.
func TestWideMathInANarrowWindow(t *testing.T) {
	h := openThread(t, threadSnap{})
	wide := strings.Repeat("a_{1}+", 60) + "z"
	h.thread("t1", threadSnap{items: replyItems("Sum:\n\n$$" + wide + "$$\n\nand a tall $\\dfrac{\\dfrac{1}{x}}{\\dfrac{1}{y}}$ one within a line.")})
	h.settle()
	h.resize(600, 500)
	h.settle()
	if !h.drawnBlock(wide) {
		t.Fatalf("not drawn: %q", h.tt.Texts())
	}
	button, ok := h.tt.Find("Copy TeX")
	if !ok || button.X+button.W > 600 {
		t.Fatalf("the copy button is at %v", button)
	}
	h.snapshot("math-wide")
}

// A formula is drawn once it is closed, and no sooner.
func TestMathInAStreamingReply(t *testing.T) {
	h := openThread(t, threadSnap{})
	reply := func(text, status string) {
		items := replyItems(text)
		items[1].(map[string]any)["status"] = status
		items[1].(map[string]any)["streaming"] = status == "running"
		h.stale = true // words still being revealed
		h.thread("t1", threadSnap{items: items})
		h.tt.Advance(5 * time.Second)
		h.settle()
	}
	reply("Then $a+b", "running")
	if len(h.a.maths.drawn) != 0 {
		t.Fatalf("asked for %v", h.a.maths.drawn)
	}
	reply("Then $a+b$", "running")
	reply("Then $a+b$\n\nDone.", "completed")
	h.shows("Then ￼", "Done.")
	if len(h.a.maths.drawn) != 1 {
		t.Fatalf("asked for %v", h.a.maths.drawn)
	}
}

// A formula that was drawn before does not keep the later ones of a reply as
// their TeX.
func TestAReplyThatStartsWithAKnownFormula(t *testing.T) {
	h := openThread(t, threadSnap{})
	show := func(text, status string) {
		items := replyItems(text)
		items[1].(map[string]any)["status"] = status
		items[1].(map[string]any)["streaming"] = status == "running"
		h.stale = true // words still being revealed
		h.thread("t1", threadSnap{items: items})
		h.tt.Advance(5 * time.Second)
		h.settle()
	}
	h.a.holdMath([]mathKey{{tex: "x"}})
	h.settle()
	show("Given $x$", "running")
	show("Given $x$, take $y^2$", "running")
	show("Given $x$, take $y^2$ and go.", "completed")
	h.shows("Given ￼, take ￼ and go.")
}

func TestFormulasInViewAreKept(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.thread("t1", threadSnap{items: replyItems("So $x$ it is.")})
	h.settle()
	m := &h.a.maths
	many := make([]mathKey, maxMaths+20)
	for i := range many {
		many[i] = mathKey{tex: "\\nosuch" + strings.Repeat("a", i+1)}
	}
	held := h.a.holdMath(many)
	h.settle()
	h.shows("So ￼ it is.")
	if len(m.drawn) != len(many)+1 {
		t.Fatalf("%d formulas of views kept", len(m.drawn))
	}
	h.a.letMathGo(held)
	h.settle()
	if len(m.drawn) != maxMaths || len(m.order) != maxMaths || m.drawn[mathKey{tex: "x"}] == nil {
		t.Fatalf("%d formulas kept", len(m.drawn))
	}
	h.shows("So ￼ it is.")
}

// A timer that fired as the engine was taken up again does not unload it.
func TestABusyEngineIsNotUnloaded(t *testing.T) {
	var m mathEngine
	for range 2 {
		if _, err := m.render("x", false); err != nil {
			t.Fatal(err)
		}
	}
	m.unloadIdle(1)
	if m.vm == nil {
		t.Fatal("unloaded while in use")
	}
	m.unloadIdle(2)
	if m.vm != nil {
		t.Fatal("not unloaded")
	}
}
