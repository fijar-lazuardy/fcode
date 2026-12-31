package app

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

// The composer edits Markdown as it is written: these keys only save typing
// it, so the agent gets the text the user sees.

// textLine is a line of a draft and the rune offset it starts at.
type textLine struct {
	start int
	text  string
}

func (l textLine) end() int { return l.start + utf8.RuneCountInString(l.text) }

func textLines(text string) []textLine {
	var lines []textLine
	at := 0
	for line := range strings.SplitSeq(text, "\n") {
		l := textLine{at, line}
		lines = append(lines, l)
		at = l.end() + 1
	}
	return lines
}

// lineAt is the index of the line that holds rune offset at.
func lineAt(lines []textLine, at int) int {
	i := len(lines) - 1
	for i > 0 && lines[i].start > at {
		i--
	}
	return i
}

// codeBlock is a fenced block: the lines of its fences, or up to the end of
// the text while nothing closes it.
type codeBlock struct {
	first, last int
	closed      bool
	fence       string // with the spaces before it
	info        string // what follows the fence, its language first
}

// language is the first word of the info string.
func (b codeBlock) language() string {
	word, _, _ := strings.Cut(strings.TrimSpace(b.info), " ")
	return word
}

// code reports whether line i is between the fences.
func (b codeBlock) code(i int) bool { return i > b.first && (i < b.last || i == b.last && !b.closed) }

var openingFence = regexp.MustCompile("^( {0,3}(?:`{3,}|~{3,}))(.*)$")

func (b codeBlock) closedBy(line string) bool {
	fence, line := strings.TrimLeft(b.fence, " "), strings.TrimRight(line, " \t")
	bare := strings.TrimLeft(line, " ")
	return len(line)-len(bare) <= 3 && len(bare) >= len(fence) && strings.Trim(bare, fence[:1]) == ""
}

func codeBlocks(lines []textLine) []codeBlock {
	var blocks []codeBlock
	for i := 0; i < len(lines); i++ {
		m := openingFence.FindStringSubmatch(lines[i].text)
		if m == nil || strings.HasSuffix(m[1], "`") && strings.Contains(m[2], "`") {
			continue
		}
		b := codeBlock{first: i, last: len(lines) - 1, fence: m[1], info: m[2]}
		for j := i + 1; j < len(lines); j++ {
			if b.closedBy(lines[j].text) {
				b.last, b.closed = j, true
				break
			}
		}
		blocks = append(blocks, b)
		i = b.last
	}
	return blocks
}

func blockAt(blocks []codeBlock, line int) (codeBlock, bool) {
	for _, b := range blocks {
		if b.first <= line && line <= b.last {
			return b, true
		}
	}
	return codeBlock{}, false
}

// markdownEdit replaces runes from start to end, then selects from to to.
type markdownEdit struct {
	start, end int
	text       string
	from, to   int
}

// insertion replaces a range and leaves the caret after what it put there.
func insertion(start, end int, text string) markdownEdit {
	at := start + utf8.RuneCountInString(text)
	return markdownEdit{start, end, text, at, at}
}

// markdownKey is the edit a key makes with runes from to to of text selected.
// Without one, the key does what it does in any text.
func markdownKey(text string, from, to int, key ui.Key, mods ui.Modifiers) (markdownEdit, bool) {
	shift := mods == ui.Shift
	if mods != 0 && !shift {
		return markdownEdit{}, false
	}
	switch key {
	case ui.KeyEnter, ui.KeyTab, ui.KeyBackspace:
	default:
		return markdownEdit{}, false
	}
	lines := textLines(text)
	a, z := lineAt(lines, from), lineAt(lines, to)
	blocks := codeBlocks(lines)
	b, inBlock := blockAt(blocks, a)
	switch {
	case inBlock && key == ui.KeyEnter:
		return enterInCode(lines, blocks, b, from, to)
	case inBlock && key == ui.KeyTab:
		if !b.code(a) || !b.code(z) {
			return markdownEdit{}, false
		}
		return indentCode(lines, from, to, shift), true
	case inBlock:
		if shift || from != to || a != b.first+1 || !b.code(a) || from != lines[a].start {
			return markdownEdit{}, false
		}
		return unfence(lines, b), true
	case a != z:
		return markdownEdit{}, false
	case key == ui.KeyEnter && shift:
		return continueItem(lines, a, from, to)
	case key == ui.KeyTab:
		if shift {
			return outdentItem(lines, a, from)
		}
		return nestItem(lines, a, from)
	}
	return markdownEdit{}, false
}

// editMarkdown has a key of the composer make its edit, if it has one there.
func editMarkdown(area *ui.TextAreaElement, text string, k ui.TextKey) bool {
	from, to := area.TextSelection()
	ed, ok := markdownKey(text, from, to, k.Key, k.Mods)
	if ok {
		area.ReplaceText(ed.start, ed.end, ed.text)
		area.SetTextSelection(ed.from, ed.to)
	}
	return ok
}

// inCode reports whether rune offset at is in a code block.
func inCode(text string, at int) bool {
	lines := textLines(text)
	_, ok := blockAt(codeBlocks(lines), lineAt(lines, at))
	return ok
}

func blank(s string) bool { return strings.TrimSpace(s) == "" }

func enterInCode(lines []textLine, blocks []codeBlock, b codeBlock, from, to int) (markdownEdit, bool) {
	a, z := lineAt(lines, from), lineAt(lines, to)
	if !b.code(a) {
		if from != to || from != lines[a].end() {
			return markdownEdit{}, false
		}
		if a == b.first && !b.closed {
			return markdownEdit{from, from, "\n\n" + b.fence, from + 1, from + 1}, true
		}
		// A fence typed right above the one that came with the block takes its place.
		if next, ok := blockAt(blocks, a+1); ok && a == b.last && !next.closed && b.closedBy(lines[a+1].text) {
			return insertion(from, lines[a+1].end(), "\n"), true
		}
		return insertion(from, from, "\n"), true
	}
	if !b.code(z) {
		return markdownEdit{}, false
	}
	last := b.last
	if b.closed {
		last--
	}
	if from == to && from == lines[last].end() && last-b.first >= 3 && blank(lines[last].text) && blank(lines[last-1].text) {
		closing := b.fence
		if b.closed {
			closing = lines[b.last].text
		}
		return insertion(lines[last-2].end(), lines[b.last].end(), "\n"+closing+"\n"), true
	}
	before := string([]rune(lines[a].text)[:from-lines[a].start])
	return insertion(from, to, "\n"+before[:len(before)-len(strings.TrimLeft(before, " \t"))]), true
}

const codeIndent = "  "

// indentCode moves the selected lines of code, or puts an indentation at the caret.
func indentCode(lines []textLine, from, to int, out bool) markdownEdit {
	if from == to && !out {
		return insertion(from, from, codeIndent)
	}
	a, z := lineAt(lines, from), lineAt(lines, max(from, to-1))
	var moved []string
	first, all := 0, 0
	for i, l := range lines[a : z+1] {
		s := l.text
		switch {
		case !out && s != "":
			s = codeIndent + s
		case out && strings.HasPrefix(s, codeIndent):
			s = s[len(codeIndent):]
		case out && s != "" && (s[0] == ' ' || s[0] == '\t'):
			s = s[1:]
		}
		moved = append(moved, s)
		all += len(s) - len(l.text)
		if i == 0 {
			first = all
		}
	}
	start := max(lines[a].start, from+first)
	return markdownEdit{lines[a].start, lines[z].end(), strings.Join(moved, "\n"), start, max(start, to+all)}
}

// unfence turns a block back into plain lines.
func unfence(lines []textLine, b codeBlock) markdownEdit {
	var code []string
	for i := b.first; i <= b.last; i++ {
		if b.code(i) {
			code = append(code, lines[i].text)
		}
	}
	start := lines[b.first].start
	return markdownEdit{start, lines[b.last].end(), strings.Join(code, "\n"), start, start}
}

// listItem is how a line in a list or a quotation starts.
type listItem struct {
	quote  string // the > of the quotations around it
	indent string
	bullet string // -, * or +
	number int
	delim  string // . or ) after a number
	gap    string // the spaces after the bullet or the number
	task   string // [ ] or [x], with the spaces after it
	size   int    // of all that
}

var itemStart = regexp.MustCompile(`^([ \t]*(?:> ?)+)?([ \t]*)(?:([-*+])( +)(\[[ xX]\](?: +|$))?|(\d{1,9})([.)])( +))?`)

func parseItem(line string) listItem {
	m := itemStart.FindStringSubmatch(line)
	it := listItem{quote: m[1], indent: m[2], bullet: m[3], gap: m[4] + m[8], task: m[5], delim: m[7], size: len(m[0])}
	it.number, _ = strconv.Atoi(m[6])
	return it
}

func (it listItem) listed() bool { return it.bullet != "" || it.delim != "" }

func (it listItem) marker() string {
	if it.delim != "" {
		return strconv.Itoa(it.number) + it.delim + it.gap
	}
	return it.bullet + it.gap
}

func (it listItem) String() string { return it.quote + it.indent + it.marker() + it.task }

// next starts the item after it.
func (it listItem) next() listItem {
	if it.delim != "" {
		it.number++
	}
	if it.task != "" {
		it.task = "[ ] "
	}
	return it
}

// continueItem starts the next item or line of a quotation, or leaves an
// empty one by a level.
func continueItem(lines []textLine, i, from, to int) (markdownEdit, bool) {
	l := lines[i]
	it := parseItem(l.text)
	if !it.listed() && it.quote == "" || from-l.start < it.size {
		return markdownEdit{}, false
	}
	if from != to || !blank(l.text[it.size:]) {
		if !it.listed() {
			it.indent = ""
		}
		return insertion(from, to, "\n"+it.next().String()), true
	}
	switch {
	case it.listed() && it.indent != "":
		return insertion(l.start, l.end(), outdented(lines, i).String()), true
	case it.listed():
		return insertion(l.start, l.end(), it.quote), true
	}
	return insertion(l.start, l.end(), it.quote[:strings.LastIndex(it.quote, ">")]), true
}

// itemsAbove yields the items before line i in its list, the nearest first.
func itemsAbove(lines []textLine, i int) func(yield func(listItem) bool) {
	quote := parseItem(lines[i].text).quote
	return func(yield func(listItem) bool) {
		for j := i - 1; j >= 0; j-- {
			it := parseItem(lines[j].text)
			if it.quote != quote || !it.listed() && it.indent == "" && !blank(lines[j].text[it.size:]) {
				return
			}
			if it.listed() && !yield(it) {
				return
			}
		}
	}
}

// outdented is item i one level out: the next one of the item it was under.
func outdented(lines []textLine, i int) listItem {
	it := parseItem(lines[i].text)
	for above := range itemsAbove(lines, i) {
		if len(above.indent) < len(it.indent) {
			out := above.next()
			if out.task != "" && it.task != "" {
				out.task = it.task
			}
			return out
		}
	}
	it.indent = ""
	return it
}

func outdentItem(lines []textLine, i, at int) (markdownEdit, bool) {
	it := parseItem(lines[i].text)
	if !it.listed() || it.indent == "" {
		return markdownEdit{}, false
	}
	return changeItem(lines[i], it, outdented(lines, i), at), true
}

// nestItem puts item i under the one above it.
func nestItem(lines []textLine, i, at int) (markdownEdit, bool) {
	it := parseItem(lines[i].text)
	if !it.listed() {
		return markdownEdit{}, false
	}
	number := 0 // of the last item already nested there
	for above := range itemsAbove(lines, i) {
		switch {
		case len(above.indent) > len(it.indent):
			number = max(number, above.number)
		case len(above.indent) < len(it.indent):
			return markdownEdit{}, false
		default:
			nested := it
			nested.indent += strings.Repeat(" ", len(above.marker()))
			if it.delim != "" {
				nested.number = number + 1
			}
			return changeItem(lines[i], it, nested, at), true
		}
	}
	return markdownEdit{}, false
}

// changeItem gives a line another start, the caret staying on its text.
func changeItem(l textLine, was, is listItem, at int) markdownEdit {
	start := is.String()
	at = max(l.start+len(start), at+len(start)-was.size)
	return markdownEdit{l.start, l.start + was.size, start, at, at}
}
