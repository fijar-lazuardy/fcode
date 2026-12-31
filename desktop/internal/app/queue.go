package app

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// queueEdit is a queued message the user is rewriting.
type queueEdit struct {
	runID    string
	original string
	text     *ui.Signal[string]
	saving   bool

	// The message's comments are not part of the text shown: their links go
	// back on when it is saved. Its other links and records stay as they are.
	comments []state.ReviewComment
	removed  []string          // the ids of those the user took out
	records  []json.RawMessage // all of the message's
}

// kept are the comments the message keeps.
func (q *queueEdit) kept() []state.ReviewComment {
	return slices.DeleteFunc(slices.Clone(q.comments), func(c state.ReviewComment) bool { return slices.Contains(q.removed, c.ContextID) })
}

// saved is the message as saving the edit writes it: its text, and its
// context where comments came off it, nil to leave that as it is.
func (q *queueEdit) saved(text string) (string, map[string]any) {
	full := withComments(q.kept(), text)
	if len(q.removed) == 0 {
		return full, nil
	}
	records := []json.RawMessage{}
	for _, raw := range q.records {
		if c, ok := state.ReviewCommentOf(raw); !ok || !slices.Contains(q.removed, c.ContextID) {
			records = append(records, raw)
		}
	}
	// An empty list, unlike no context at all, takes the old records away.
	return full, map[string]any{"version": 1, "records": records}
}

func newQueueEdit(m state.UserMessage) *queueEdit {
	sent := sentText(m.Text)
	comments := state.LinkedComments(sent, m.Context.Records)
	text := state.UnlinkComments(sent, comments)
	return &queueEdit{original: text, text: ui.NewSignal(text), comments: comments, records: slices.Clone(m.Context.Records)}
}

// queueCommand sends one queue command at a time per thread, so that a second
// click never acts on an order the first is about to change.
func (a *App) queueCommand(e *Env, typ, threadID string, extra map[string]any, failed string, done func(error)) {
	key := a.draftKey(e)
	a.queueBusy[key] = true
	a.sendErr = ""
	a.threadCommand(e, typ, threadID, extra, failed, func(err error) {
		delete(a.queueBusy, key)
		if done != nil {
			done(err)
		}
	})
}

// rescueQueueEdit moves an edit whose message left the queue into the
// composer, since there is nothing left to save it to. A save on its way
// settles first: it may still have made it.
func (a *App) rescueQueueEdit(key string, queued []state.QueuedMessage) {
	edit := a.queueEdits[key]
	if edit == nil || edit.saving || slices.ContainsFunc(queued, func(q state.QueuedMessage) bool { return q.Run.ID == edit.runID }) {
		return
	}
	delete(a.queueEdits, key)
	text := strings.TrimSpace(edit.text.Peek())
	if len(edit.removed) == 0 && (text == "" || text == strings.TrimSpace(edit.original)) {
		return
	}
	// Its other records do not come along, so what linked to them reads as text.
	text = state.PlainContextLinks(text, edit.records)
	// The comments the message had come along, as the draft's own now.
	for _, c := range edit.kept() {
		if _, ok := a.comment(key, c.ContextID); !ok {
			a.comments[key] = append(a.comments[key], newDiffComment(c))
		}
	}
	if had := strings.TrimSpace(a.draftText(key)); had != "" {
		text = had + "\n\n" + text
	}
	a.putBack(key, text)
	a.sendErr = "That message left the queue before your edit was saved. Your text is in the composer."
}

// queueView lists the messages waiting for this thread, in delivery order.
func (a *App) queueView(e *Env) {
	if a.page != pageThread {
		return
	}
	key := a.draftKey(e)
	queue := func() []state.QueuedMessage {
		if th := a.loaded(e); th != nil {
			return th.QueuedMessages()
		}
		return nil
	}
	ids := live(a, func() []string {
		var ids []string
		for _, q := range queue() {
			ids = append(ids, q.Run.ID)
		}
		return ids
	})
	held := live(a, func() bool { th := a.loaded(e); return th != nil && th.QueueHeld() })
	heldCount := func() int {
		n := 0
		for _, q := range queue() {
			if q.Run.QueueHeld {
				n++
			}
		}
		return n
	}
	enabled := live(a, func() bool {
		return e.conn.Kind == session.Ready && !a.queueBusy[key] && !a.changingMode(e, a.loaded(e))
	})
	ui.Show(func() bool { return held() || len(ids()) > 0 }, func() {
		card().Style(s.Padding(4, 6, 4, 12), s.Margin(0, 0, 8, 0)).Children(func() {
			ui.Row().Style(s.Wrap(true), s.GapX(8), s.GapY(4), s.Padding(4, 0), s.Align(s.Center)).Children(func() {
				ui.Row().Style(s.Gap(8), s.Grow(1), s.Align(s.Center)).Children(func() {
					ui.Show(held, func() {
						ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Background(s.Palette.Warning))
					})
					ui.Text(live(a, func() string {
						n, paused := len(queue()), heldCount()
						switch {
						case !held():
							return fmt.Sprintf("%d queued", n)
						case paused < n:
							return fmt.Sprintf("%d queued, %d paused", n, paused)
						}
						return "Queue paused"
					})).Style(fontSize(12), s.FontWeight(600), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
				})
				ui.Show(held, func() {
					ui.Button("Resume").Tooltip("Let queued messages run again").Disabled(func() bool { return !enabled() }).
						Style(fontSize(12), s.Padding(3, 10)).
						OnClick(a.do(func() { a.queueCommand(e, "queue.resume", a.threadID, nil, "Not resumed: ", nil) }))
				})
			})
			ui.Show(func() bool { return len(ids()) > 0 }, func() {
				ui.ScrollView().Style(s.MaxHeight(220)).Children(func() {
					ui.For(ids, func(id string) string { return id }, func(id string) {
						ui.DynamicOn(live(a, func() *queueEdit {
							if edit := a.queueEdits[key]; edit != nil && edit.runID == id {
								return edit
							}
							return nil
						}), func(edit *queueEdit) {
							if edit != nil {
								a.queueEditRow(e, key, edit, enabled)
								return
							}
							a.queueRow(e, key, id, queue, enabled, func() bool { return heldCount() < len(queue()) })
						})
					})
				})
			})
		})
	})
}

// queueRow shows the message of run id. queue and tagHeld read the thread, so
// they are called with e.mu held.
func (a *App) queueRow(e *Env, key, id string, queue func() []state.QueuedMessage, enabled, tagHeld func() bool) {
	find := func(list []state.QueuedMessage) int {
		return slices.IndexFunc(list, func(q state.QueuedMessage) bool { return q.Run.ID == id })
	}
	// message is empty once the message left the queue.
	message := func() (q state.QueuedMessage) {
		if list := queue(); find(list) >= 0 {
			q = list[find(list)]
		}
		return q
	}
	small := s.Of(fontSize(12), s.NoWrap(true))
	ui.Row().Style(s.Wrap(true), s.GapX(8), s.Align(s.Center), s.BorderColor(s.Palette.Border), s.BorderWidth(1, 0, 0, 0)).Children(func() {
		guest := live(a, func() string {
			if g := message().Message.Context.Guest; g != nil {
				return g.Name
			}
			return ""
		})
		isGuest := live(a, func() bool { return message().Message.Context.Guest != nil })
		ui.Row().Style(s.Gap(8), s.Grow(1), s.Basis(140), s.MinWidth(0), s.Padding(5, 0), s.Align(s.Center)).Children(func() {
			ui.Show(isGuest, func() { ui.Text(guest).Style(small, s.TextColor(s.Palette.TextMuted)) })
			ui.Text(live(a, func() string {
				comments, body := state.SentComments(sentText(message().Text()), message().Message.Context.Records)
				quotes, text := state.Citations(body)
				if text == "" && len(comments) > 0 {
					text = firstNonEmpty(comments[0].Text, commentPlace(comments[0]))
				}
				if text == "" && len(quotes) > 0 {
					text = firstNonEmpty(quotes[0].Comment, quotes[0].Text)
				}
				return firstLine(text, "Attachments")
			})).
				Style(s.SingleLine(true), s.Grow(1), s.Basis(0), s.MinWidth(0))
			files := live(a, func() int { return len(message().Message.Attachments) })
			ui.Show(func() bool { return files() > 0 }, func() {
				ui.Row().Style(s.Gap(3), s.Align(s.Center)).Children(func() {
					ui.Icon(iconPaperclip).Style(fontSize(12), s.TextColor(s.Palette.TextMuted))
					ui.Text(func() string { return fmt.Sprint(files()) }).Style(fontSize(12), s.TextColor(s.Palette.TextMuted))
				})
			})
			ui.DynamicOn(live(a, func() string {
				switch q := message(); {
				case q.Run.QueueHeld && tagHeld():
					return "Paused"
				case q.Run.SteerWhenReadyRunID != nil:
					return "Sending…"
				}
				return ""
			}), func(tag string) {
				switch tag {
				case "Paused":
					ui.Text(tag).Style(small, s.TextColor(s.Palette.Warning))
				case "Sending…":
					ui.Text(tag).Style(small, s.TextColor(s.Palette.TextMuted))
				}
			})
		})
		ui.Row().Style(s.Align(s.Center)).Children(func() {
			at := live(a, func() int { return find(queue()) })
			last := live(a, func() int { return len(queue()) - 1 })
			button := func(icon *ui.SVG, label string, on func() bool, click func()) {
				iconButton(icon, func() string { return fmt.Sprintf("%s %d", label, at()+1) }).
					Disabled(func() bool { return !on() }).
					Style(s.Dynamic(func() s.Attr {
						if on() {
							return s.Attr{}
						}
						return s.Opacity(0.35)
					})).
					OnClick(a.do(click))
			}
			activeRun := live(a, func() string {
				if th := a.loaded(e); th != nil && th.ActiveRun() != nil {
					return th.ActiveRun().ID
				}
				return ""
			})
			ui.Show(func() bool { return activeRun() == "" }, func() {
				button(iconArrowUp, "Send now: message", enabled, func() {
					a.queueCommand(e, "queued-run.start", a.threadID, map[string]any{"runId": id}, "Not sent: ", nil)
				})
			})
			ui.Show(live(a, func() bool {
				run := activeRun()
				return run != "" && !a.stopping[run] && a.loaded(e).CanSteer(message())
			}), func() {
				button(iconArrowUp, "Send into the running turn: message", enabled, func() {
					a.queueCommand(e, "queued-message.promote-to-steer", a.threadID,
						map[string]any{"queuedRunId": id, "targetRunId": activeRun()}, "Not sent: ", nil)
				})
			})
			// move puts the message before the one now at place before, or last.
			move := func(before int) {
				e.lock()
				list := queue()
				e.unlock()
				var beforeID any
				if before < len(list) {
					beforeID = list[before].Run.ID
				}
				a.queueCommand(e, "queued-run.reorder", a.threadID, map[string]any{"runId": id, "beforeRunId": beforeID}, "Not moved: ", nil)
			}
			ui.Show(func() bool { return last() > 0 }, func() {
				button(iconChevronUp, "Move up message", func() bool { return enabled() && at() > 0 }, func() { move(at() - 1) })
				button(iconChevron, "Move down message", func() bool { return enabled() && at() < last() }, func() { move(at() + 2) })
			})
			// The server keeps a guest's words as they are. One edit at a time, so
			// opening another cannot drop the first.
			editing := live(a, func() bool { return a.queueEdits[key] != nil })
			ui.Show(func() bool { return !isGuest() }, func() {
				button(iconPencil, "Edit message", func() bool { return enabled() && !editing() }, func() {
					e.lock()
					edit := newQueueEdit(message().Message)
					e.unlock()
					edit.runID = id
					a.queueEdits[key] = edit
				})
			})
			button(iconX, "Remove message", enabled, func() {
				a.queueCommand(e, "queued-run.cancel", a.threadID, map[string]any{"runId": id}, "Not removed: ", nil)
			})
		})
	})
}

func (a *App) queueEditRow(e *Env, key string, edit *queueEdit, enabled func() bool) {
	saving := live(a, func() bool { return edit.saving })
	closeEdit := func() {
		delete(a.queueEdits, key)
		a.refs.composer.Focus()
	}
	save := func() {
		text := strings.TrimSpace(edit.text.Peek())
		full, context := edit.saved(text)
		if full == "" || !enabled() || edit.saving || tooLong(full) != "" {
			return
		}
		if text == strings.TrimSpace(edit.original) && len(edit.removed) == 0 {
			closeEdit()
			return
		}
		edit.text.Set(text)
		edit.saving = true
		command := map[string]any{"runId": edit.runID, "text": full}
		if context != nil {
			command["context"] = context
		}
		a.queueCommand(e, "queued-run.edit", a.threadID, command, "Not saved: ", func(err error) {
			edit.saving = false
			if err == nil {
				delete(a.queueEdits, key)
				if a.draftKey(e) == key {
					a.refs.composer.Focus()
				}
			}
		})
	}
	// removed changes with a.changed, so bindings read it through live.
	full := live(a, func() string {
		text, _ := edit.saved(strings.TrimSpace(edit.text.Get()))
		return text
	})
	over := func() string { return tooLong(full()) }
	kept := live(a, func() []string { return commentIDs(edit.kept()) })
	ui.Column().Style(s.Gap(6), s.Padding(8, 6, 8, 0), s.BorderColor(s.Palette.Border), s.BorderWidth(1, 0, 0, 0)).Children(func() {
		ui.TextArea(edit.text).Lines(1, 6).
			OnTextKey(func(k ui.TextKey) bool {
				switch {
				case k.Key == ui.KeyEnter && k.Mods == 0:
					save()
				case k.Key == ui.KeyEscape && k.Mods == 0 && !edit.saving:
					closeEdit()
				default:
					return false
				}
				a.changed()
				return true
			}).Label("Queued message").AutoFocus().Disabled(saving).Style(breakLong(edit.text.Get))
		ui.For(kept, func(id string) string { return id }, func(id string) {
			i := slices.IndexFunc(edit.comments, func(c state.ReviewComment) bool { return c.ContextID == id })
			if i < 0 {
				return
			}
			c := edit.comments[i]
			place := commentPlace(c)
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Icon(iconMessageCircle).Style(fontSize(11), s.TextColor(s.Palette.TextMuted))
				ui.Text(place).Style(fontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.MinWidth(0))
				ui.Text(firstLine(c.Text)).Style(fontSize(12), s.SingleLine(true), s.Grow(1), s.Basis(0), s.MinWidth(0))
				iconButton(iconX, "Remove the comment on "+place).Disabled(saving).
					OnClick(a.do(func() { edit.removed = append(edit.removed, id) }))
			})
		})
		ui.Show(func() bool { return over() != "" }, func() { ui.Text(over).Style(fontSize(12), s.TextColor(s.Palette.Danger)) })
		ui.Row().Style(s.Gap(8), s.Justify(s.End), s.Align(s.Center)).Children(func() {
			ui.Show(saving, func() { ui.Spinner() })
			ui.Button("Cancel").Disabled(saving).OnClick(a.do(closeEdit))
			ui.PrimaryButton("Save").
				Disabled(func() bool { return !enabled() || saving() || full() == "" || over() != "" }).
				OnClick(a.do(save))
		})
	})
}
