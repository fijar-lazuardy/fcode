package app

import (
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/syntax"
)

// maxStyledDraft is the longest draft styled while it is written, in bytes:
// styling a pasted log at every key would make typing lag.
const maxStyledDraft = 50_000

var (
	codeTint    = style.Palette.Text.Alpha(0.07)
	headingMark = regexp.MustCompile(`^ {0,3}#{1,6} `)
	codeSpan    = regexp.MustCompile("`[^`]+`")
	boldSpan    = regexp.MustCompile(`\*\*[^\s*](?:[^*]*[^\s*])?\*\*`)
	linkSpan    = regexp.MustCompile(`(\[(?:[^\]\\]|\\.)+\])(\([^()\s]+\))`)
)

// draftRanges styles a draft as Markdown, its marks staying in view.
func draftRanges(text string, code *markdown.CodeColors) []ui.TextRange {
	if len(text) > maxStyledDraft {
		return nil
	}
	var out []ui.TextRange
	lines := textLines(text)
	blocks := codeBlocks(lines)
	for i := 0; i < len(lines); i++ {
		if b, ok := blockAt(blocks, i); ok {
			out = append(out, codeRanges(lines, b, code)...)
			i = b.last
			continue
		}
		out = append(out, lineRanges(lines[i])...)
	}
	return out
}

func lineRanges(l textLine) []ui.TextRange {
	var out []ui.TextRange
	text := l.text
	// add styles bytes from to to of the line.
	add := func(from, to int, r ui.TextRange) {
		r.Start = l.start + utf8.RuneCountInString(text[:from])
		r.End = r.Start + utf8.RuneCountInString(text[from:to])
		out = append(out, r)
	}
	muted := ui.TextRange{Color: pal.textFaint()}
	it := parseItem(text)
	switch mark := headingMark.FindString(text); {
	case mark != "":
		add(0, len(text), ui.TextRange{Weight: 600})
		add(0, len(mark), muted)
	case it.quote != "":
		add(0, len(text), ui.TextRange{Color: style.Palette.TextMuted})
		add(0, it.size, muted)
	case it.listed():
		add(0, it.size, ui.TextRange{Color: style.Palette.TextMuted})
	}
	prose := []byte(text) // without the code spans, whose marks are text
	for _, m := range codeSpan.FindAllStringIndex(text, -1) {
		add(m[0], m[1], ui.TextRange{Background: codeTint, Radius: 4})
		add(m[0], m[0]+1, muted)
		add(m[1]-1, m[1], muted)
		for i := m[0]; i < m[1]; i++ {
			prose[i] = ' '
		}
	}
	for _, m := range boldSpan.FindAllIndex(prose, -1) {
		add(m[0], m[1], ui.TextRange{Weight: 600})
		add(m[0], m[0]+2, muted)
		add(m[1]-2, m[1], muted)
	}
	for _, m := range linkSpan.FindAllSubmatchIndex(prose, -1) {
		add(m[2], m[3], ui.TextRange{Color: style.Palette.Accent})
		add(m[4], m[5], muted)
	}
	return out
}

func codeRanges(lines []textLine, b codeBlock, code *markdown.CodeColors) []ui.TextRange {
	fence := func(i int) ui.TextRange {
		return ui.TextRange{Start: lines[i].start, End: lines[i].end(), Color: pal.textFaint()}
	}
	out := []ui.TextRange{fence(b.first)}
	if b.closed {
		out = append(out, fence(b.last))
	}
	lang := syntax.LanguageNamed(b.language())
	if lang == nil || lang.Tokenizer == nil {
		return out
	}
	var state uint64
	var tokens []syntax.Token
	for i := b.first + 1; i <= b.last && b.code(i); i++ {
		l := lines[i]
		tokens, state = lang.Tokenizer.Tokenize(l.text, state, tokens[:0])
		at, from := l.start, 0
		for _, tok := range tokens {
			end := at + utf8.RuneCountInString(l.text[from:tok.End])
			if c := code.Tokens[tok.Kind].Color; c.IsSet() {
				out = append(out, ui.TextRange{Start: at, End: end, Color: c})
			}
			at, from = end, tok.End
		}
	}
	return out
}

// codeLanguage is a language a code block can be set to: what the fence says,
// and what the picker calls it. They are T3's.
type codeLanguage struct{ id, label string }

var codeLanguages = []codeLanguage{
	{"", "Plain text"}, {"asm", "Assembly"}, {"bash", "Bash"}, {"c", "C"}, {"cpp", "C++"}, {"csharp", "C#"},
	{"css", "CSS"}, {"dart", "Dart"}, {"diff", "Diff"}, {"dockerfile", "Dockerfile"}, {"elixir", "Elixir"},
	{"go", "Go"}, {"graphql", "GraphQL"}, {"haskell", "Haskell"}, {"html", "HTML"}, {"java", "Java"},
	{"javascript", "JavaScript"}, {"json", "JSON"}, {"jsx", "JSX"}, {"kotlin", "Kotlin"}, {"lua", "Lua"},
	{"markdown", "Markdown"}, {"php", "PHP"}, {"powershell", "PowerShell"}, {"python", "Python"}, {"r", "R"},
	{"ruby", "Ruby"}, {"rust", "Rust"}, {"scala", "Scala"}, {"scss", "SCSS"}, {"sql", "SQL"},
	{"svelte", "Svelte"}, {"swift", "Swift"}, {"systemverilog", "SystemVerilog"}, {"toml", "TOML"},
	{"tsx", "TSX"}, {"typescript", "TypeScript"}, {"verilog", "Verilog"}, {"vhdl", "VHDL"}, {"vue", "Vue"},
	{"xml", "XML"}, {"yaml", "YAML"}, {"zig", "Zig"},
}

var languageAliases = map[string]string{
	"assembly": "asm", "s": "asm", "cs": "csharp", "c++": "cpp", "js": "javascript", "md": "markdown",
	"plaintext": "", "text": "", "txt": "", "py": "python", "rb": "ruby", "rs": "rust", "sh": "bash",
	"shell": "bash", "sv": "systemverilog", "system-verilog": "systemverilog", "ts": "typescript", "yml": "yaml",
}

// languageNamed is the language a fence names, or one of that name when the
// picker has none.
func languageNamed(name string) codeLanguage {
	id := strings.ToLower(name)
	if alias, ok := languageAliases[id]; ok {
		id = alias
	}
	for _, l := range codeLanguages {
		if l.id == id {
			return l
		}
	}
	return codeLanguage{name, name}
}

func matchingLanguages(query string) []codeLanguage {
	query = strings.TrimSpace(query)
	var out []codeLanguage
	for _, l := range codeLanguages {
		if containsFold(l.label, query) || containsFold(l.id, query) {
			out = append(out, l)
		}
	}
	return out
}

// setLanguage is the edit that names another language on b's fence, keeping
// what else is there.
func setLanguage(lines []textLine, b codeBlock, id string) markdownEdit {
	_, rest, more := strings.Cut(strings.TrimSpace(b.info), " ")
	if more {
		if id == "" {
			id = "text" // or what follows would be read as the language
		}
		id += " " + rest
	}
	l := lines[b.first]
	return insertion(l.start+utf8.RuneCountInString(b.fence), l.end(), id)
}

// codeFrame is the text area with a panel behind each code block, and the
// block's language in the panel's corner.
func (a *App) codeFrame(draft *ui.Signal[string], makeArea func() *ui.TextAreaElement) {
	blocks := ui.NewMemoFunc(func() []codeBlock {
		if len(draft.Get()) > maxStyledDraft {
			return nil
		}
		return codeBlocks(textLines(draft.Get()))
	}, slices.Equal)
	c := ui.Current()
	var area *ui.TextAreaElement
	frame := ui.Column()
	frame.Children(func() {
		area = makeArea()
		area.TextRanges(func() []ui.TextRange { return draftRanges(draft.Get(), codeThemes[codeLookOf(c)].markdown) })
	})
	places := area.TrackLines()
	// top is where line i shows in the frame.
	top := func(i int) float32 {
		l := places.Get()
		return l.Origin.Y + l.Top(min(i, l.Count())) - l.ScrollY
	}
	frame.Draw(func(p *ui.Painter, r ui.Rect) {
		for _, b := range blocks.Get() {
			y, end := max(top(b.first), 0), min(top(b.last+1), r.H)
			if end > y {
				p.Fill(ui.Rect{X: r.X - 6, Y: r.Y + y, W: r.W + 6, H: end - y}, codeTint, 8)
			}
		}
	})
	ui.Effect(func() {
		places.Get()
		blocks.Get()
		frame.Repaint()
	})
	frame.Children(func() {
		indexes := func() []int {
			out := make([]int, len(blocks.Get()))
			for i := range out {
				out[i] = i
			}
			return out
		}
		ui.For(indexes, func(i int) int { return i }, func(i int) {
			var last codeBlock // shown until the button of a block that went goes
			block := func() codeBlock {
				if all := blocks.Get(); i < len(all) {
					last = all[i]
				}
				return last
			}
			shown := func() bool {
				y := top(block().first)
				return y > -4 && y < frame.Bounds().H-12
			}
			ui.Show(shown, func() {
				a.languageButton(func() codeLanguage { return languageNamed(block().language()) }, func(l codeLanguage) {
					ed := setLanguage(textLines(draft.Peek()), blocks.Peek()[i], l.id)
					area.ReplaceText(ed.start, ed.end, ed.text)
				}).Style(style.Position(style.Absolute), style.Right(4), style.Dynamic(func() style.Attr {
					return style.Top(style.Length(top(block().first)))
				}))
			})
		})
	})
}

// languageButton shows a code block's language and offers the others.
func (a *App) languageButton(current func() codeLanguage, pick func(codeLanguage)) ui.Element {
	open, query := ui.NewSignal(false), ui.NewSignal("")
	b := chipButton(func() string { return "Code language: " + current().label }, open.Get).
		Style(style.Gap(4)).
		Children(func() {
			ui.Text(func() string { return current().label }).Style(textSmall, style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.MaxWidth(160))
			ui.Icon(iconChevron).Style(iconSize(12), style.TextColor(style.Palette.TextMuted))
		}).
		OnClick(func() {
			query.Set("")
			open.Set(!open.Peek())
		})
	choose := func(l codeLanguage) {
		open.Set(false)
		if l != current() {
			pick(l)
			a.changed()
		}
		a.refs.composer.Focus()
	}
	framedPopover(b, open, 224, style.Padding(8), ui.Placement{Side: ui.SideTop, Align: style.End, Offset: 4}, func() {
		found := ui.NewMemoFunc(func() []codeLanguage { return matchingLanguages(query.Get()) }, slices.Equal)
		ui.Column().Style(style.Gap(8)).Children(func() {
			findField(query).Placeholder("Search languages").
				OnSubmit(func() {
					if list := found.Peek(); len(list) > 0 {
						choose(list[0])
					}
				}).Label("Search languages").AutoFocus()
			ui.ScrollView().Style(style.MaxHeight(260)).Children(func() {
				ui.Column().Style(style.Gap(listGap)).Children(func() {
					ui.Show(func() bool { return len(found.Get()) == 0 }, func() {
						ui.Text("No matching languages.").Style(style.TextColor(style.Palette.TextMuted), style.Padding(8))
					})
					ui.For(found, func(l codeLanguage) string { return l.id }, func(l codeLanguage) {
						issueCheckRow(l.label, func() bool { return current() == l }).OnClick(func() { choose(l) })
					})
				})
			})
		})
	})
	return b
}

// codeCardBlock renders a fenced code block matching the chat card design:
// language label 12 muted top-left, copy icon button top-right.
func codeCardBlock(b *markdown.CodeBlockView) {
	copied := ui.NewSignal(false)
	var cancel func()
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	label := "Code"
	if b.Language != "" {
		label = "Code, " + b.Language
	}
	ui.Column().Role(ui.RoleGroup).Label(label).
		Style(style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border),
			style.Radius(12), style.Overflow(style.Clip)).
		Children(func() {
			ui.Row().Style(style.Align(style.Center), style.Padding(8, 8, 0, 16), style.Gap(8)).Children(func() {
				ui.Text(b.Language).Style(textSmall, style.TextColor(style.Palette.TextMuted)).Unselectable()
				ui.Spacer()
				ui.Show(copied.Get, func() {
					iconButton(iconCheck, "Copied").Disabled(b.Open)
				}, func() {
					iconButton(iconCopy, "Copy code").Disabled(b.Open).OnClick(func() {
						c := ui.Current()
						c.WriteClipboard(b.Code())
						copied.Set(true)
						if cancel != nil {
							cancel()
						}
						cancel = c.After(2*time.Second, func() { copied.Set(false) })
					})
				})
			})
			b.Body()
		})
}
