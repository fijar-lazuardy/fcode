package app

import (
	"regexp"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/syntax"
)

// codeKinds are the kinds of token a code palette colors, in the order of the
// colors in codeSchemes.
var codeKinds = []syntax.TokenKind{
	syntax.TokenKeyword,
	syntax.TokenOperator,
	syntax.TokenPunctuation,
	syntax.TokenType,
	syntax.TokenFunction,
	syntax.TokenVariable,
	syntax.TokenProperty,
	syntax.TokenConstant,
	syntax.TokenNumber,
	syntax.TokenString,
	syntax.TokenEscape,
	syntax.TokenRegexp,
	syntax.TokenComment,
	syntax.TokenTag,
	syntax.TokenAttribute,
	syntax.TokenMeta,
	syntax.TokenHeading,
	syntax.TokenEmphasis,
	syntax.TokenStrong,
	syntax.TokenLink,
	syntax.TokenCode,
	syntax.TokenInserted,
	syntax.TokenDeleted,
	syntax.TokenInvalid,
}

// codeSchemes are the light and dark code colors of each of colorPalettes, from
// the themes of @pierre/highlights; Dracula, Nord and Tokyo Night have no light
// theme, so theirs are darkened from the dark one. Default is T3's, as the
// mobile app colors code, but for invalid tokens, which keep MyGo's.
var codeSchemes = map[string][2]string{
	defaultPaletteID: {
		"#d32a61 #08c0ef #636363 #a631be #693acf #d47628 #d47628 #1ca1c7 #1ca1c7 #199f43 #16a994 #17a5af #737373 #d5512f #18a46c #1a85d4 #d5512f #d32a61 #d5a910 #009fff #199f43 #18a46c #d52c36 #d1242f",
		"#ff678d #08c0ef #636363 #d568ea #9d6afb #ffa359 #ffa359 #68cdf2 #68cdf2 #5ecc71 #61d5c0 #64d1db #737373 #ff855e #60d199 #69b1ff #ff855e #ff678d #ffd452 #009fff #5ecc71 #07c480 #ff2e3f #f85149",
	},
	"high-contrast": {
		"#a0111f #a0111f #a0111f #702c00 #622cbc #010409 #010409 #023b95 #023b95 #032563 #a0111f #032563 #59636e #024c1a #023b95 #a0111f #023b95 #010409 #010409 #023b95 #023b95 #024c1a #6e011a #6e011a",
		"#ff9492 #ff9492 #ff9492 #ffb757 #dbb7ff #ffffff #ffffff #91cbff #91cbff #addcff #ff9492 #addcff #9198a1 #72f088 #91cbff #ff9492 #91cbff #ffffff #ffffff #91cbff #91cbff #72f088 #ffb1af #ffb1af",
	},
	"dracula": {
		"#df0080 #df0080 #ff43af #037e98 #048725 #1f1f1f #037e98 #8f48f5 #8f48f5 #707a05 #df0080 #e90000 #6272a4 #df0080 #037e98 #6272a4 #8f48f5 #707a05 #b35d00 #037e98 #048725 #048725 #e90000 #e90000",
		"#ff79c6 #ff79c6 #ff79c6 #8be9fd #50fa7b #f8f8f2 #8be9fd #bd93f9 #bd93f9 #f1fa8c #ff79c6 #ff5555 #6272a4 #ff79c6 #8be9fd #6272a4 #bd93f9 #f1fa8c #ffb86c #8be9fd #50fa7b #50fa7b #ff5555 #ff5555",
	},
	"nord": {
		"#496f95 #496f95 #748aaf #457473 #357587 #2e3440 #357587 #2e3440 #8c5d83 #597442 #8d6618 #597442 #4c566a #496f95 #457473 #4d6e96 #357587 #2e3440 #2e3440 #597442 #597442 #597442 #b54954 #b54954",
		"#81a1c1 #81a1c1 #eceff4 #8fbcbb #88c0d0 #d8dee9 #88c0d0 #d8dee9 #b48ead #a3be8c #ebcb8b #a3be8c #4c566a #81a1c1 #8fbcbb #5e81ac #88c0d0 #d8dee9 #d8dee9 #a3be8c #a3be8c #a3be8c #bf616a #bf616a",
	},
	"catppuccin": {
		"#8839ef #04a5e5 #7c7f93 #df8e1d #1e66f5 #4c4f69 #1e66f5 #fe640b #fe640b #40a02b #ea76cb #fe640b #7c7f93 #1e66f5 #fe640b #ea76cb #4c4f69 #e64553 #e64553 #1e66f5 #40a02b #40a02b #d20f39 #d20f39",
		"#cba6f7 #89dceb #9399b2 #f9e2af #89b4fa #cdd6f4 #89b4fa #fab387 #fab387 #a6e3a1 #f5c2e7 #fab387 #9399b2 #89b4fa #fab387 #f5c2e7 #cdd6f4 #eba0ac #eba0ac #89b4fa #a6e3a1 #a6e3a1 #f38ba8 #f38ba8",
	},
	"tokyo-night": {
		"#7837ef #006c98 #0089c1 #086f80 #0e56ed #3857df #3857df #ae4100 #ae4100 #4b6e24 #7837ef #4b6e24 #51597d #c80c2f #7837ef #1e7063 #ae4100 #c80c2f #c80c2f #1e7063 #4b6e24 #4b6e24 #c80c2f #c80c2f",
		"#bb9af7 #89ddff #89ddff #0db9d7 #7aa2f7 #c0caf5 #c0caf5 #ff9e64 #ff9e64 #9ece6a #bb9af7 #9ece6a #51597d #f7768e #bb9af7 #73daca #ff9e64 #f7768e #f7768e #73daca #9ece6a #9ece6a #f7768e #f7768e",
	},
	"gruvbox": {
		"#9d0006 #427b58 #3c3836 #b57613 #79740e #282828 #282828 #b57613 #8f3e71 #79740e #5d544e #af3a02 #7c6f64 #427b58 #0b6678 #9d0006 #79740e #0b6678 #0b6678 #8f3e71 #066578 #79740e #9d0006 #9d0006",
		"#fb4833 #8ec07c #d5c4a1 #fabd2e #b8bb25 #ebdbb2 #ebdbb2 #fabd2e #d3869b #b8bb25 #c6b697 #fe7f18 #a89984 #8ec07c #83a598 #fb4833 #b8bb25 #83a598 #83a598 #d3869b #83a598 #b8bb26 #fb4934 #fb4934",
	},
	"rose-pine": {
		"#286983 #797593 #797593 #56949f #d7827e #575279 #56949f #ea9d34 #ea9d34 #ea9d34 #286983 #907aa9 #9893a5 #56949f #907aa9 #ea9d34 #b4637a #907aa9 #56949f #286983 #ea9d34 #56949f #797593 #797593",
		"#31748f #908caa #908caa #9ccfd8 #ebbcba #e0def4 #9ccfd8 #f6c177 #f6c177 #f6c177 #31748f #c4a7e7 #6e6a86 #9ccfd8 #c4a7e7 #f6c177 #eb6f92 #c4a7e7 #9ccfd8 #31748f #f6c177 #9ccfd8 #908caa #908caa",
	},
	"solarized": {
		"#859900 #859900 #657b83 #cb4b16 #268bd2 #268bd2 #657b83 #268bd2 #d33682 #2aa198 #cb4b16 #dc322f #93a1a1 #268bd2 #93a1a1 #b58900 #268bd2 #d33682 #d33682 #657b83 #2aa198 #859900 #dc322f #dc322f",
		"#859900 #859900 #839496 #cb4b16 #268bd2 #268bd2 #839496 #268bd2 #d33682 #2aa198 #cb4b16 #dc322f #586e75 #268bd2 #93a1a1 #b58900 #268bd2 #d33682 #d33682 #839496 #2aa198 #859900 #dc322f #dc322f",
	},
}

// codeLook is what code colors follow: the chosen code palette and whether the
// window is dark.
type codeLook struct {
	palette string
	dark    bool
}

type codeTheme struct {
	markdown *markdown.CodeColors
	editor   *editor.Theme
}

// activeCodePalette is the id of the code palette in use.
var activeCodePalette = ui.NewSignal(defaultPaletteID)

// codeThemes holds every look there is. The colors are plain ones rather than
// style.LightDark pairs, of which MyGo tells only 224 apart in a process.
var codeThemes = func() map[codeLook]codeTheme {
	out := map[codeLook]codeTheme{}
	for _, p := range colorPalettes {
		for i, dark := range []bool{false, true} {
			cc := markdown.DefaultCodeColors()
			th := &editor.Theme{}
			for k, hex := range strings.Fields(codeSchemes[p.id][i]) {
				cc.Tokens[codeKinds[k]].Color = style.Hex(hex)
			}
			for k, t := range cc.Tokens {
				th.Tokens[k] = editor.TokenStyle{Color: t.Color, Bold: t.Bold, Italic: t.Italic}
			}
			out[codeLook{p.id, dark}] = codeTheme{cc, th}
		}
	}
	return out
}()

// codeLookOf is the look of code in c, read so that what asks follows it.
func codeLookOf(c *ui.Context) codeLook {
	return codeLook{activeCodePalette.Get(), c.Theme().Dark}
}

// wearCodeColors sets the colors of the Markdown views made from here on. A view
// takes them as it is made, so one already made has to be made anew.
func (a *App) wearCodeColors(look codeLook) {
	for _, md := range []*markdown.Options{&a.md, &a.replyMD, &a.previewMD} {
		md.Theme.CodeColors = codeThemes[look].markdown
	}
}

var fenceOpening = regexp.MustCompile("(?:```|~~~)[ \\t]*([^\\s`~]+)")

// hasColoredCode reports whether Markdown may have code in a language that is
// colored. It takes too much for code rather than too little.
func hasColoredCode(text string) bool {
	return slices.ContainsFunc(fenceOpening.FindAllStringSubmatch(text, -1), func(m []string) bool {
		return syntax.LanguageNamed(m[1]) != nil
	})
}

// followCodeColors keeps an open viewer in the code colors.
func followCodeColors(theme **editor.Theme, refresh func()) {
	c := ui.Current()
	ui.Watch(func() *editor.Theme { return codeThemes[codeLookOf(c)].editor }, func(now, _ *editor.Theme) {
		*theme = now
		refresh()
	})
}
