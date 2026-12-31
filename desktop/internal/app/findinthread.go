package app

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// findState is the bar that finds text in the messages of the open thread.
type findState struct {
	open  bool
	at    place // the page it was opened on; it closes with it
	query *ui.Signal[string]
	term  string // what is looked for, lowercased
	from  string // item a new term is looked for from, down

	// The current match is the nth of an item, so that it stays the same one
	// as items come and go around it. total, index and row follow from it.
	item  string // "" while there is none
	nth   int
	total int
	index int
	row   int

	texts map[string]messageText // by item id, while open
}

// messageText is what a message shows of its Markdown, lowercased.
type messageText struct {
	source    string
	streaming bool
	shown     string
}

func (a *App) openFind() {
	if a.page != pageThread {
		return
	}
	f := &a.find
	if f.open {
		a.refs.find.SetTextSelection(0, len([]rune(f.query.Peek())))
		a.refs.find.Focus()
		return
	}
	f.open, f.at, f.texts = true, a.place(), map[string]messageText{}
	f.query.Set("")
	if list := a.refs.timeline; list != nil && list.Valid() {
		first, _ := list.Visible()
		f.from = live(a, func() string {
			if th := a.loaded(f.at.env); th != nil {
				if rows := a.timelineRows(th); first < len(rows) {
					return th.Visible[rows[first].first].Item.ID
				}
			}
			return ""
		})()
	}
}

func (a *App) closeFind() {
	a.find = findState{query: a.find.query}
	a.replyMD.Reveal = nil
}

// closeFindBar closes it from within its page.
func (a *App) closeFindBar() {
	a.closeFind()
	a.refs.composer.Focus()
}

// foundRow is a row of the timeline with n matches.
type foundRow struct {
	item   string
	row, n int
}

func (a *App) foundRows() []foundRow {
	f, e := &a.find, a.env(a.envID)
	if f.term == "" || e == nil {
		return nil
	}
	e.lock()
	defer e.unlock()
	th := a.loaded(e)
	if th == nil {
		return nil
	}
	var rows []foundRow
	listed := a.timelineRows(th)
	for i, r := range th.Visible {
		if n := strings.Count(a.shownText(r.Item), f.term); n > 0 {
			rows = append(rows, foundRow{r.Item.ID, rowAt(listed, i), n})
		}
	}
	return rows
}

func (a *App) shownText(it state.TurnItem) string {
	if it.Type != "user_message" && it.Type != "assistant_message" {
		return ""
	}
	source := it.Text
	if it.Type == "user_message" {
		_, source = state.SentComments(source, userRecords(it.Raw))
		_, source = state.Citations(sentText(source)) // its quotes are not searched
	}
	t, ok := a.find.texts[it.ID]
	if !ok || t.source != source || t.streaming != it.Streaming {
		t = messageText{source, it.Streaming, strings.ToLower(plainMarkdown(source, it.Streaming, a.md.Extensions))}
		a.find.texts[it.ID] = t
	}
	return t.shown
}

// plainMarkdown is the text src shows, as ui.TextHighlight searches it: a
// match counted here and not there would mark another one as the current.
func plainMarkdown(src string, streaming bool, ext parser.Extensions) string {
	doc := parser.New(ext)
	doc.SetStreaming(streaming)
	doc.Set(src)
	var b strings.Builder
	for i := range doc.Len() {
		switch block := doc.Block(i); block.Kind {
		case parser.Paragraph, parser.Heading, parser.TableCell:
			in := doc.Inlines(i)
			for k := 0; k < len(in); k++ {
				switch in[k].Kind {
				case parser.LineBreak:
					b.WriteByte('\n')
				case parser.Image:
					b.WriteString("[" + parser.PlainText(in[k+1:in[k].Next]) + "]")
					k = in[k].Next - 1
				default:
					b.WriteString(parser.PlainText(in[k : k+1]))
				}
			}
		case parser.CodeBlock, parser.HTMLBlock, parser.MathBlock:
			b.WriteString(doc.Lines(i))
		case parser.Quote:
			if block.Alert != parser.NoAlert {
				b.WriteString(block.Alert.String())
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// syncFind closes the bar once its thread is left, and else brings the count
// up to date with the thread.
func (a *App) syncFind() {
	f := &a.find
	if !f.open {
		return
	}
	if f.at != a.place() {
		a.closeFind()
		return
	}
	item := f.item
	f.item, f.total, f.index = "", 0, -1
	for _, r := range a.foundRows() {
		if r.item == item {
			f.item, f.nth, f.row = item, min(f.nth, r.n-1), r.row
			f.index = f.total + f.nth
		}
		f.total += r.n
	}
	a.replyMD.Reveal = nil
	if f.item != "" && a.refs.timeline != nil {
		// A timeline at its end would follow a reply away from the match. The
		// hold is for one layout, so the reply has to grow in that one too.
		a.replyMD.Reveal = &markdown.Reveal{Unit: markdown.AtOnce}
		a.refs.timeline.HoldPlace()
	}
}

// findTerm looks for what the field has now, from where the user was on.
func (a *App) findTerm() {
	f := &a.find
	f.term, f.item = strings.ToLower(f.query.Peek()), ""
	a.pickMatch(func(rows []foundRow) (int, int) {
		from := live(a, func() int {
			if th := a.loaded(f.at.env); th != nil {
				return rowAt(a.timelineRows(th), slices.IndexFunc(th.Visible, func(r state.Row) bool { return r.Item.ID == f.from }))
			}
			return -1
		})()
		if i := slices.IndexFunc(rows, func(r foundRow) bool { return r.row >= from }); i >= 0 {
			return i, 0
		}
		last := len(rows) - 1
		return last, rows[last].n - 1
	})
}

// stepFind goes to the next or previous match, wrapping at the ends.
func (a *App) stepFind(by int) {
	f := &a.find
	if f.item == "" {
		a.findTerm()
	} else {
		a.pickMatch(func(rows []foundRow) (int, int) {
			i, nth := slices.IndexFunc(rows, func(r foundRow) bool { return r.item == f.item }), f.nth+by
			if i < 0 {
				return 0, 0
			}
			switch {
			case nth >= rows[i].n:
				i, nth = (i+1)%len(rows), 0
			case nth < 0:
				i = (i - 1 + len(rows)) % len(rows)
				nth = rows[i].n - 1
			}
			return i, nth
		})
	}
	if f.item != "" {
		f.from = f.item
	}
}

// pickMatch makes the match pick returns, the nth of rows[i], the current one
// and shows it. pick is not asked when nothing matches.
func (a *App) pickMatch(pick func(rows []foundRow) (i, nth int)) {
	rows := a.foundRows()
	if len(rows) == 0 {
		return
	}
	i, nth := pick(rows)
	a.find.item, a.find.nth = rows[i].item, nth
	if a.refs.timeline != nil {
		// Only rows near the view are made. Once this one is, its highlight
		// scrolls on to the words.
		a.refs.timeline.ScrollTo(rows[i].row, 0)
	}
}

// found marks the matches in the message of item id.
func (a *App) found(id string) *ui.TextHighlight {
	return &ui.TextHighlight{
		Terms: live(a, func() []string { return []string{a.find.term} }),
		Current: live(a, func() int {
			if a.find.item == id {
				return a.find.nth
			}
			return -1
		}),
	}
}

// findRow is the current match's row, which the timeline keeps made: made
// again as the user scrolls back to it, it would scroll to the match.
func (a *App) findRow() []int {
	if a.find.item == "" {
		return nil
	}
	return []int{a.find.row}
}

func (a *App) findBar() {
	ui.Show(live(a, func() bool { return a.find.open }), func() {
		none := live(a, func() bool { return a.find.total == 0 })
		bar := ui.Row().Role(ui.RoleToolbar).Label("Find in thread").
			Style(style.Wrap(true), style.GapX(8), style.GapY(4), style.Align(style.Center), style.Justify(style.End), style.Padding(6, 12), style.NoShrink(true),
				style.BorderColor(style.Palette.Border), style.BorderWidth(0, 0, 1, 0))
		bar.Children(func() {
			field := ui.TextInput(a.find.query)
			field.Placeholder("Find in thread").Search().
				OnChange(a.do(a.findTerm)).
				OnTextKey(func(k ui.TextKey) bool {
					if k.Key != ui.KeyEnter || k.Mods&^ui.Shift != 0 {
						return false
					}
					by := 1
					if k.Mods == ui.Shift {
						by = -1
					}
					a.do(func() { a.stepFind(by) })()
					return true
				}).
				Label("Find").AutoFocus().Style(style.Grow(1), style.MinWidth(120), style.MaxWidth(360))
			a.refs.find = field
			ui.Row().Style(style.Gap(2), style.Align(style.Center)).Children(func() {
				ui.Text(live(a, func() string {
					switch f := &a.find; {
					case f.term == "":
						return ""
					case f.total == 0:
						return "No matches"
					default:
						return fmt.Sprintf("%d of %d", f.index+1, f.total)
					}
				})).Role(ui.RoleStatus).Style(fontSize(12), style.TextColor(style.Palette.TextMuted), style.NoWrap(true), style.MinWidth(76))
				iconButton(iconChevronUp, "Previous match").Disabled(none).OnClick(a.do(func() { a.stepFind(-1) }))
				iconButton(iconChevron, "Next match").Disabled(none).OnClick(a.do(func() { a.stepFind(1) }))
				iconButton(iconX, "Close find").OnClick(a.do(a.closeFindBar))
			})
		})
		bar.OnKey(func(k ui.KeyEvent) bool {
			if k.Key != ui.KeyEscape || k.Mods != 0 {
				return false
			}
			a.do(a.closeFindBar)()
			return true
		})
	})
}
