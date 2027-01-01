package app

import (
	"encoding/json"
	"image/color"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/syntax"
)

// keyword is a word of Go that every viewer colors as a keyword.
const keyword = "package"

// keywordColors are the keyword's light and dark color of Default and Dracula.
var keywordColors = map[string][2]color.RGBA{
	defaultPaletteID: {{0xd3, 0x2a, 0x61, 0xff}, {0xff, 0x67, 0x8d, 0xff}},
	"dracula":        {{0xdf, 0x00, 0x80, 0xff}, {0xff, 0x79, 0xc6, 0xff}},
}

const codeReply = "```go\n" + keyword + "\n```"

// codeViews opens each kind of view that shows code, as the user does. Each
// takes its colors on its own, so a new one belongs here.
var codeViews = map[string]func(t *testing.T) *harness{
	"reply": func(t *testing.T) *harness {
		return openThread(t, threadSnap{items: replyItems(codeReply)})
	},
	"streaming reply": func(t *testing.T) *harness {
		items := replyItems(codeReply)
		reply := items[1].(map[string]any)
		reply["status"], reply["streaming"] = "running", true
		h := openThread(t, threadSnap{})
		h.stale = true // a view made anew reveals the reply from its start
		h.thread("t1", threadSnap{runs: running, items: items})
		h.tt.Advance(time.Second) // for all of it to come in
		return h
	},
	"draft": func(t *testing.T) *harness {
		h := openThread(t, threadSnap{})
		h.a.draft(draftKeyT1).Set("```go\n" + keyword + "\n```")
		h.settle()
		return h
	},
	"file viewer": func(t *testing.T) *harness {
		h := openThread(t, threadSnap{})
		h.stale = true // a view made anew takes the editor's state over
		serveFiles(h, map[string][]byte{"a.go": []byte(keyword + " a\n")})
		h.click("Show changes panel")
		h.click("Files")
		h.click("a.go")
		return h
	},
	"Markdown preview": func(t *testing.T) *harness {
		h, _ := openFiles(t, map[string][]byte{"a.md": []byte(codeReply)}, "a.md")
		return h
	},
	"notebook": func(t *testing.T) *harness {
		h, _ := openFiles(t, map[string][]byte{"a.ipynb": []byte(`{"nbformat": 4, "metadata": {"language_info": {"name": "go"}},
			"cells": [{"cell_type": "code", "source": "` + keyword + `", "outputs": []}]}`)}, "a.ipynb")
		return h
	},
	"changes diff": func(t *testing.T) *harness {
		h := openThread(t, threadSnap{})
		h.b.reply["review.getDiffPreview"] = diffReply("diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1,2 @@\n " + keyword + " a\n+\n")
		h.openDiff("a.go")
		return h
	},
	"pull request diff": func(t *testing.T) *harness {
		h, _, _ := openPRReview(t, func(*http.Request, map[string]any) (int, string) {
			b, _ := json.Marshal(map[string]any{"patch": prReviewPatchPage1, "truncated": false, "nextCursor": nil})
			return http.StatusOK, string(b)
		})
		h.filter("Show", "Changes")
		h.stale = true // an open viewer keeps its comments in the order added, a new one top-down
		h.click("ui/theme.go")
		return h
	},
}

// checkKeyword fails unless the window draws the keyword in the color of the
// code palette, and in no other's.
func checkKeyword(t *testing.T, h *harness, what, palette string) {
	t.Helper()
	for mode, dark := range []bool{false, true} {
		h.tt.SetDark(dark)
		h.tt.Frame()
		h.tt.Frame()
		for id, colors := range keywordColors {
			if got := hasColor(h.tt, colors[mode]); got != (id == palette) {
				t.Errorf("%s, dark %v: keyword of %s drawn %v, want %v", what, dark, id, got, id == palette)
			}
		}
	}
	h.tt.SetDark(false)
	h.tt.Frame()
}

// A view that is not told of a change keeps the colors it was made with.
func TestOpenCodeViewsFollowTheCodeColors(t *testing.T) {
	for name, open := range codeViews {
		t.Run(name, func(t *testing.T) {
			h := open(t)
			app := h.a.refs.window.Theme().Background
			checkKeyword(t, h, "at first", defaultPaletteID)
			for _, id := range []string{"dracula", defaultPaletteID, "dracula"} {
				h.a.setCodePalette(id)
				h.settle()
				checkKeyword(t, h, "after choosing "+id, id)
			}
			if h.a.prefs.Palette != defaultPaletteID || h.a.refs.window.Theme().Background != app {
				t.Errorf("the app's palette changed with the code's")
			}
		})
	}
}

// A reply whose colors change as it comes in keeps what it showed, and goes on
// revealing what is still to come.
func TestStreamingReplyGoesOnAfterItsCodeColorsChange(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.stale = true // words still being revealed
	show := func(text string) {
		items := replyItems(text)
		reply := items[1].(map[string]any)
		reply["status"], reply["streaming"] = "running", true
		h.thread("t1", threadSnap{runs: running, items: items})
	}
	first := codeReply + "\n\nFirst words."
	show(first)
	h.tt.Advance(5 * time.Second)
	h.shows("First words.")
	h.a.setCodePalette("dracula")
	h.settle()
	h.shows("First words.")
	if h.a.replyMD.Reveal != nil {
		t.Error("replies to come are no longer revealed word by word")
	}
	more := strings.Repeat(" More of them.", 40)
	show(first + more)
	if h.tt.HasText("First words." + more) {
		t.Error("the rest came in at once")
	}
	h.tt.Advance(5 * time.Second)
	h.shows("First words." + more)
}

// A view without code is not made anew for the colors, so that it keeps its
// selection, yet code that comes in later has the colors chosen since.
func TestCodeComingInAfterTheColorsChanged(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.stale = true // words still being revealed
	show := func(text string) {
		items := replyItems(text)
		reply := items[1].(map[string]any)
		reply["status"], reply["streaming"] = "running", true
		h.thread("t1", threadSnap{runs: running, items: items})
		h.tt.Advance(5 * time.Second)
	}
	show("Here it is:")
	h.selectText("Here it is:")
	h.a.setCodePalette("dracula")
	h.settle()
	h.tt.SetDark(true)
	h.tt.Frame()
	h.tt.SetDark(false)
	h.settle()
	if h.a.selection.Peek().Text != "Here it is:" {
		t.Errorf("selected %q", h.a.selection.Peek().Text)
	}
	show("Here it is:\n\n" + codeReply)
	checkKeyword(t, h, "code that came in later", "dracula")
}

func TestHasColoredCode(t *testing.T) {
	for text, want := range map[string]bool{
		"plain `code`": false, "```\nx\n```": false, "```mermaid\nflowchart\n```": false,
		codeReply: true, "~~~ go\nx\n~~~": true, "~~~~go\nx\n~~~~": true, "> - ```js title=a\n>   x": true, "```mermaid\nx\n```\n\n````go\nx\n````": true,
	} {
		if got := hasColoredCode(text); got != want {
			t.Errorf("%q: %v, want %v", text, got, want)
		}
	}
}

// MyGo tells only so many light and dark pairs apart in a process, and shows
// the later ones light in the dark.
func TestCodeColorsAfterEveryPaletteWasChosen(t *testing.T) {
	h := codeViews["reply"](t)
	for _, p := range colorPalettes {
		h.a.setCodePalette(p.id)
		h.settle()
	}
	for _, p := range colorPalettes {
		h.a.setCodePalette(p.id)
		h.settle()
		for _, dark := range []bool{false, true} {
			h.tt.SetDark(dark)
			h.tt.Frame()
			h.tt.Frame()
			want := codeThemes[codeLook{p.id, dark}].markdown.Tokens[syntax.TokenKeyword].Color
			if !hasColor(h.tt, color.RGBA{want.R, want.G, want.B, 0xff}) {
				t.Errorf("%s, dark %v: no keyword in %+v", p.id, dark, want)
			}
		}
	}
}

// Every choice of the app's palettes colors every kind of token, in plain
// colors for light and dark.
func TestCodePalettesMatchTheColorPalettes(t *testing.T) {
	if len(codeSchemes) != len(colorPalettes) {
		t.Errorf("%d code palettes for %d color palettes", len(codeSchemes), len(colorPalettes))
	}
	for _, p := range colorPalettes {
		for i, dark := range []bool{false, true} {
			if got := len(strings.Fields(codeSchemes[p.id][i])); got != len(codeKinds) {
				t.Fatalf("%s, dark %v: %d colors, want %d", p.id, dark, got, len(codeKinds))
			}
			theme := codeThemes[codeLook{p.id, dark}]
			for k := syntax.TokenText + 1; int(k) < syntax.TokenKinds; k++ {
				c := theme.markdown.Tokens[k].Color
				if !slices.Contains(codeKinds, k) || !c.IsSet() || c.Themed() || theme.editor.Tokens[k].Color != c {
					t.Errorf("%s, dark %v: token %d has color %+v", p.id, dark, k, c)
				}
			}
		}
	}
}

// Default is how code looked before there was a choice: T3's colors.
func TestDefaultCodeColorsAreT3s(t *testing.T) {
	want := [2]string{
		"#d32a61 #08c0ef #636363 #a631be #693acf #d47628 #d47628 #1ca1c7 #1ca1c7 #199f43 #16a994 #17a5af #737373 #d5512f #18a46c #1a85d4 #d5512f #d32a61 #d5a910 #009fff #199f43 #18a46c #d52c36",
		"#ff678d #08c0ef #636363 #d568ea #9d6afb #ffa359 #ffa359 #68cdf2 #68cdf2 #5ecc71 #61d5c0 #64d1db #737373 #ff855e #60d199 #69b1ff #ff855e #ff678d #ffd452 #009fff #5ecc71 #07c480 #ff2e3f",
	}
	kinds := []syntax.TokenKind{
		syntax.TokenKeyword, syntax.TokenOperator, syntax.TokenPunctuation, syntax.TokenType, syntax.TokenFunction,
		syntax.TokenVariable, syntax.TokenProperty, syntax.TokenConstant, syntax.TokenNumber, syntax.TokenString,
		syntax.TokenEscape, syntax.TokenRegexp, syntax.TokenComment, syntax.TokenTag, syntax.TokenAttribute,
		syntax.TokenMeta, syntax.TokenHeading, syntax.TokenEmphasis, syntax.TokenStrong, syntax.TokenLink,
		syntax.TokenCode, syntax.TokenInserted, syntax.TokenDeleted,
	}
	for i, dark := range []bool{false, true} {
		for n, hex := range strings.Fields(want[i]) {
			if got := codeThemes[codeLook{defaultPaletteID, dark}].markdown.Tokens[kinds[n]].Color; got != style.Hex(hex) {
				t.Errorf("dark %v: token %d is %+v, want %s", dark, kinds[n], got, hex)
			}
		}
	}
}

// The light colors made up for the themes without them have to be readable.
func TestDerivedLightCodeColorsAreReadable(t *testing.T) {
	for _, id := range []string{"dracula", "nord", "tokyo-night"} {
		bg := paletteByID(id).light.background
		for kind, c := range codeThemes[codeLook{id, false}].markdown.Tokens {
			least := 4.5
			switch syntax.TokenKind(kind) {
			case syntax.TokenText:
				continue
			case syntax.TokenComment, syntax.TokenPunctuation:
				least = 3
			}
			if got := contrastRatio(c.Color, bg); got < least {
				t.Errorf("%s: token %d contrast %.2f < %.1f", id, kind, got, least)
			}
		}
	}
}

// codeButtons are the code palettes Settings offers, in order.
func codeButtons(h *harness) (labels, selected []string) {
	for _, n := range h.tt.AccessAll() {
		if label, ok := strings.CutPrefix(n.Name, "Code colors: "); ok && n.Role == ui.RoleButton {
			labels = append(labels, label)
			if n.Selected {
				selected = append(selected, label)
			}
		}
	}
	return labels, selected
}

func TestCodeColorsInSettingsSurviveARelaunch(t *testing.T) {
	h := newHarness(t, true, nil)
	h.openSettings()
	var want []string
	for _, p := range colorPalettes {
		want = append(want, p.label)
	}
	labels, selected := codeButtons(h)
	if !slices.Equal(labels, want) || !slices.Equal(selected, []string{"Default"}) {
		t.Fatalf("offered %q with %q chosen, want %q with Default", labels, selected, want)
	}
	h.click("Code colors: Dracula")
	if _, selected = codeButtons(h); !slices.Equal(selected, []string{"Dracula"}) || h.a.prefs.Palette != defaultPaletteID {
		t.Fatalf("chosen %q, app palette %q", selected, h.a.prefs.Palette)
	}
	h.start(nil)
	if h.a.prefs.CodePalette != "dracula" || activeCodePalette.Peek() != "dracula" || h.a.prefs.Palette != defaultPaletteID {
		t.Fatalf("code colors %q, palette %q after a relaunch", h.a.prefs.CodePalette, h.a.prefs.Palette)
	}
}

func TestUnknownCodeColorsFallBackToDefault(t *testing.T) {
	h := newHarness(t, true, nil)
	for _, prefs := range []string{`{"version":1}`, `{"version":1,"codePalette":"t3-chat"}`} {
		activeCodePalette.Set("nord")
		if err := os.WriteFile(h.prefs, []byte(prefs), 0o600); err != nil {
			t.Fatal(err)
		}
		h.start(nil)
		if h.a.prefs.CodePalette != defaultPaletteID || activeCodePalette.Peek() != defaultPaletteID {
			t.Errorf("%s: code colors %q", prefs, h.a.prefs.CodePalette)
		}
	}
}

func TestCodeColorsFromCommandPalette(t *testing.T) {
	h := paletteHarness(t)
	h.search("code colors nord")
	if h.a.prefs.CodePalette != "nord" || h.a.prefs.Palette != defaultPaletteID {
		t.Fatalf("code colors %q, palette %q", h.a.prefs.CodePalette, h.a.prefs.Palette)
	}
	var offered []string
	for _, c := range h.a.paletteCommands() {
		if id, ok := strings.CutPrefix(c.ID, "code|"); ok {
			offered = append(offered, id)
			if (c.Detail == "In use") != (id == "nord") {
				t.Errorf("%s detail %q", id, c.Detail)
			}
		}
	}
	var want []string
	for _, p := range colorPalettes {
		want = append(want, p.id)
	}
	if !slices.Equal(offered, want) {
		t.Errorf("offered %q, want %q", offered, want)
	}
}

func hasColor(tt *ui.Tester, want color.RGBA) bool {
	img := tt.Image()
	for y := range img.Bounds().Dy() {
		for x := range img.Bounds().Dx() {
			if color.RGBAModel.Convert(img.At(x, y)) == want {
				return true
			}
		}
	}
	return false
}
