package app

import (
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
	text     string
	saving   bool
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
	text := strings.TrimSpace(edit.text)
	if text == "" || text == strings.TrimSpace(edit.original) {
		return
	}
	if draft := strings.TrimSpace(a.drafts[key]); draft != "" {
		text = draft + "\n\n" + text
	}
	a.drafts[key] = text
	a.sendErr = "That message left the queue before your edit was saved. Your text is in the composer."
}

// queueView lists the messages waiting for this thread, in delivery order.
// It runs before the composer is drawn, which may take over an edit.
// Called with e.mu held.
func (a *App) queueView(e *Env, th *state.Thread) {
	key := a.draftKey(e)
	queued, held := th.QueuedMessages(), th.QueueHeld()
	a.rescueQueueEdit(key, queued)
	if len(queued) == 0 && !held {
		return
	}
	enabled := e.conn.Kind == session.Ready && !a.queueBusy[key] && !a.changingMode(e, th)
	heldCount := 0
	for _, q := range queued {
		if q.Run.QueueHeld {
			heldCount++
		}
	}
	// TODO(mygo 1.0): card no longer takes a context: give the key to the element it makes with .Key
	card().Style(s.Padding(4, 6, 4, 12), s.Margin(0, 0, 8, 0)).Children(func() {
		ui.Row().Style(s.Wrap(true), s.GapX(8), s.GapY(4), s.Padding(4, 0), s.Align(s.Center)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Grow(1), s.Align(s.Center)).Children(func() {
				title := fmt.Sprintf("%d queued", len(queued))
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if held {
					ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Background(s.Palette.Warning))
					title = "Queue paused"
					if heldCount < len(queued) {
						title = fmt.Sprintf("%d queued, %d paused", len(queued), heldCount)
					}
				}
				ui.Text(title).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
			})
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if held && ui.Button("Resume").Tooltip("Let queued messages run again").Style(s.FontSize(12), s.Padding(3, 10)).Disabled(!enabled).Clicked() {
				a.queueCommand(e, "queue.resume", th.ID, nil, "Not resumed: ", nil)
			}
		})
		if len(queued) == 0 {
			return
		}
		ui.ScrollView().Style(s.MaxHeight(220)).Children(func() {
			for i, q := range queued {
				if edit := a.queueEdits[key]; edit != nil && edit.runID == q.Run.ID {
					a.queueEditRow(e, th.ID, key, edit, enabled)
					continue
				}
				a.queueRow(e, th, key, queued, i, enabled, heldCount < len(queued))
			}
		})
	})
}

func (a *App) queueRow(e *Env, th *state.Thread, key string, queued []state.QueuedMessage, i int, enabled, tagHeld bool) {
	q := queued[i]
	id := q.Run.ID
	ui.Row().Key(id).Style(s.Wrap(true), s.GapX(8), s.Align(s.Center), s.BorderColor(s.Palette.Border), s.BorderWidth(1, 0, 0, 0)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Grow(1), s.Basis(140), s.MinWidth(0), s.Padding(5, 0), s.Align(s.Center)).Children(func() {
			if g := q.Message.Context.Guest; g != nil {
				ui.Text(g.Name).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
			}
			ui.Text(firstLine(q.Text(), "Attachments")).Style(s.SingleLine(true), s.Grow(1), s.Basis(0), s.MinWidth(0))
			if n := len(q.Message.Attachments); n > 0 {
				ui.Row().Style(s.Gap(3), s.Align(s.Center)).Children(func() {
					ui.Icon(iconPaperclip).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					ui.Text(fmt.Sprint(n)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				})
			}
			switch {
			case q.Run.QueueHeld && tagHeld:
				ui.Text("Paused").Style(s.FontSize(12), s.TextColor(s.Palette.Warning), s.NoWrap(true))
			case q.Run.SteerWhenReadyRunID != nil:
				ui.Text("Sending…").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
			}
		})
		ui.Row().Style(s.Align(s.Center)).Children(func() {
			button := func(icon *ui.SVG, label string, on bool) bool {
				b := iconButton(icon, fmt.Sprintf("%s %d", label, i+1)).Disabled(!on)
				if !on {
					// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
					b.Style(ui.LiveOpacity(0.35))
				}
				// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
				return b.Clicked()
			}
			active := th.ActiveRun()
			switch {
			case active == nil:
				if button(iconArrowUp, "Send now: message", enabled) {
					a.queueCommand(e, "queued-run.start", th.ID, map[string]any{"runId": id}, "Not sent: ", nil)
				}
			case !a.stopping[active.ID] && th.CanSteer(q):
				if button(iconArrowUp, "Send into the running turn: message", enabled) {
					a.queueCommand(e, "queued-message.promote-to-steer", th.ID,
						map[string]any{"queuedRunId": id, "targetRunId": active.ID}, "Not sent: ", nil)
				}
			}
			move := func(before any) {
				a.queueCommand(e, "queued-run.reorder", th.ID, map[string]any{"runId": id, "beforeRunId": before}, "Not moved: ", nil)
			}
			if len(queued) > 1 {
				if button(iconChevronUp, "Move up message", enabled && i > 0) {
					move(queued[i-1].Run.ID)
				}
				if button(iconChevron, "Move down message", enabled && i < len(queued)-1) {
					if i+2 < len(queued) {
						move(queued[i+2].Run.ID)
					} else {
						move(nil)
					}
				}
			}
			// The server keeps a guest's words as they are. One edit at a time, so
			// opening another cannot drop the first.
			if q.Message.Context.Guest == nil && button(iconPencil, "Edit message", enabled && a.queueEdits[key] == nil) {
				a.queueEdits[key] = &queueEdit{runID: id, original: q.Message.Text, text: q.Message.Text}
			}
			if button(iconX, "Remove message", enabled) {
				a.queueCommand(e, "queued-run.cancel", th.ID, map[string]any{"runId": id}, "Not removed: ", nil)
			}
		})
	})
}

func (a *App) queueEditRow(e *Env, threadID, key string, edit *queueEdit, enabled bool) {
	closeEdit := func() {
		delete(a.queueEdits, key)
		a.composerFocus.Focus()
	}
	save := func(text string) {
		if text = strings.TrimSpace(text); text == "" || !enabled || edit.saving {
			return
		}
		if text == strings.TrimSpace(edit.original) {
			closeEdit()
			return
		}
		edit.text, edit.saving = text, true
		a.queueCommand(e, "queued-run.edit", threadID, map[string]any{"runId": edit.runID, "text": text}, "Not saved: ", func(err error) {
			edit.saving = false
			if err == nil {
				delete(a.queueEdits, key)
				if a.draftKey(e) == key {
					a.composerFocus.Focus()
				}
			}
		})
	}
	ui.Column().Key(edit.runID+"|edit").Style(s.Gap(6), s.Padding(8, 6, 8, 0), s.BorderColor(s.Palette.Border), s.BorderWidth(1, 0, 0, 0)).Children(func() {
		// TODO(mygo 1.0): ui.TextArea takes a signal in 1.0, not a pointer: keep edit.text in a *ui.Signal and pass it
		ui.TextArea(&edit.text).Lines(1, 6).
			OnTextKey(func(k ui.TextKey) bool {
				switch {
				case k.Key == ui.KeyEnter && k.Mods == 0:
					save(k.Text())
				case k.Key == ui.KeyEscape && k.Mods == 0 && !edit.saving:
					closeEdit()
				default:
					return false
				}
				return true
			}).Label("Queued message").AutoFocus().Disabled(edit.saving)

		ui.Row().Style(s.Gap(8), s.Justify(s.End), s.Align(s.Center)).Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if edit.saving {
				ui.Spinner()
			}
			ui.Button("Cancel").Disabled(edit.saving).OnClick(func() {
				closeEdit()
			})
			ui.PrimaryButton("Save").Disabled(!enabled || edit.saving || strings.TrimSpace(edit.text) == "").OnClick(func() {
				save(edit.text)
			})
		})
	})
}
