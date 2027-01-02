package app

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// quote is a part of an agent's reply that goes with a draft.
type quote struct {
	state.Citation // but for its comment
	id             int
	comment        *ui.Signal[string]
}

func (q quote) citation() state.Citation {
	c := q.Citation
	c.Comment = strings.TrimSpace(q.comment.Peek())
	return c
}

// offerQuote offers to quote the text the user selects in an agent's reply.
func (a *App) offerQuote(e *Env, item *ui.Memo[state.TurnItem], reply ui.Element) {
	messageID := item.Peek().MessageID
	if messageID == "" {
		return
	}
	threadID := firstNonEmpty(item.Peek().ThreadID, a.threadID)
	mine := func() bool { return a.selection.Peek().MessageID == messageID }
	ui.Watch(func() state.Citation {
		if reply.Selecting() {
			return state.Citation{}
		}
		c := selectedQuote(reply.SelectedTexts())
		if c.Text != "" {
			c.EnvironmentID, c.ThreadID, c.MessageID = e.ID(), threadID, messageID
		}
		return c
	}, func(c, _ state.Citation) {
		if c.Text != "" || mine() {
			a.selection.Set(c)
		}
	})
	ui.OnCleanup(func() {
		if mine() {
			a.selection.Set(state.Citation{})
		}
	})
}

// selectedQuote is the text of a selection and what is around it.
func selectedQuote(parts []ui.SelectedText) state.Citation {
	var c state.Citation
	var lines []string
	for _, p := range parts {
		text := []rune(p.Text)
		lines = append(lines, string(text[min(p.Start, len(text)):min(p.End, len(text))]))
	}
	c.Text = strings.TrimSpace(strings.Join(lines, "\n"))
	if c.Text == "" {
		return state.Citation{}
	}
	first, last := []rune(parts[0].Text), []rune(parts[len(parts)-1].Text)
	c.Around(string(first[:min(parts[0].Start, len(first))]), string(last[min(parts[len(parts)-1].End, len(last)):]))
	return c
}

// addQuote puts the selection with the draft and asks for a comment.
func (a *App) addQuote(e *Env, c state.Citation) {
	key := a.draftKey(e)
	a.nextQuote++
	a.quotes[key] = append(slices.Clone(a.quotes[key]), quote{Citation: c, id: a.nextQuote, comment: ui.NewSignal("")})
	a.quoteFocus = a.nextQuote
	a.selection.Set(state.Citation{})
}

func (a *App) dropQuotes(key string, gone []quote) {
	a.quotes[key] = slices.DeleteFunc(slices.Clone(a.quotes[key]), func(q quote) bool {
		return slices.ContainsFunc(gone, func(g quote) bool { return g.id == q.id })
	})
	if len(a.quotes[key]) == 0 {
		delete(a.quotes, key)
	}
}

// withQuotes is the message as the server takes it, its quotes first.
func withQuotes(quotes []quote, text string) string {
	var parts []string
	for _, q := range quotes {
		parts = append(parts, q.citation().Link())
	}
	if text != "" {
		parts = append(parts, text)
	}
	return strings.Join(parts, "\n\n")
}

// quotePill offers the selection as a quote while there is one the open
// thread's composer can take.
func (a *App) quotePill(e *Env) {
	ui.Show(live(a, func() bool { return a.selection.Get().Text != "" && !a.readOnly(e) }), func() {
		// Over the end of the timeline without taking height, so selecting text
		// never shifts the words under the cursor.
		ui.Row().Style(s.Height(0), s.NoShrink(true), s.Justify(s.Center), s.Align(s.End)).Children(func() {
			ui.Row().Style(s.NoShrink(true), s.Wrap(true), s.Gap(8), s.Justify(s.Center), s.Padding(0, 12, 8, 12)).Children(func() {
				ui.Show(func() bool { return a.selection.Get().Fits() }, func() {
					pill("Quote in your message", iconQuote, a.do(func() {
						if c := a.selection.Peek(); c.Text != "" {
							a.addQuote(e, c)
						}
					}))
					ui.Show(live(a, func() bool { th, _ := e.summary(a.threadID); return a.canSideChat(e, th) }), func() {
						pill("Ask in a side chat", iconMessageCircle, a.do(func() {
							if c := a.selection.Peek(); c.Text != "" {
								a.startSideChat(e, a.threadID, c)
							}
						}))
					})
				}, func() {
					floatingNote("Too long to quote. Select less.")
				})
			})
		})
	})
}

// draftQuotes shows the quotes of a draft, each with room for a comment.
func (a *App) draftQuotes(key string) {
	list := live(a, func() []quote { return a.quotes[key] })
	ui.Show(func() bool { return len(list()) > 0 }, func() {
		ui.ScrollView().Style(s.MaxHeight(220)).Children(func() {
			ui.Column().Style(s.Gap(8)).Children(func() {
				ui.For(list, func(q quote) int { return q.id }, func(q quote) {
					ui.Row().Style(s.Gap(8), s.Align(s.Start)).Children(func() {
						ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(4), s.Padding(4, 0, 4, 12), s.BorderColor(s.Palette.Accent), s.BorderWidth(0, 0, 0, 2)).Children(func() {
							ui.Text(q.Text).Style(breakLong(func() string { return q.Text }), textSmall, s.TextColor(s.Palette.TextMuted), s.MaxLines(3))
							in := textField(q.comment).OnSubmit(func() { a.refs.composer.Focus() })
							in.Placeholder("Comment on this (optional)").Label("Comment on the quote")
							in.OnChange(a.autosaveDrafts)
							if a.quoteFocus == q.id {
								a.quoteFocus = 0
								in.AutoFocus()
							}
						})
						iconButton(iconX, "Remove the quote").OnClick(a.do(func() { a.dropQuotes(key, []quote{q}) }))
					})
				})
			})
		})
	})
}

// sentQuotes shows the quotes of a message above its text.
func sentQuotes(quotes func() []state.Citation) {
	places := func() []int {
		out := make([]int, len(quotes()))
		for i := range out {
			out[i] = i
		}
		return out
	}
	ui.For(places, func(i int) int { return i }, func(i int) {
		q := func() state.Citation {
			if all := quotes(); i < len(all) {
				return all[i]
			}
			return state.Citation{}
		}
		ui.Column().Style(s.Gap(4)).Children(func() {
			ui.Text(func() string { return q().Text }).Selectable().Style(breakLong(func() string { return q().Text }), textSmall, s.TextColor(s.Palette.TextMuted), s.MaxLines(6),
				s.Padding(4, 0, 4, 12), s.BorderColor(s.Palette.Accent), s.BorderWidth(0, 0, 0, 2))
			ui.Show(func() bool { return q().Comment != "" }, func() { ui.Text(func() string { return q().Comment }).Selectable() })
		})
	})
}
