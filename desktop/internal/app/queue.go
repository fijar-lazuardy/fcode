package app

import (
	"fmt"
	"slices"
	"strings"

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
func (a *App) queueView(c *ui.Context, e *Env, th *state.Thread) {
	t := c.Theme()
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
	card(c.Key("queue|"+key)).Padding(4, 6, 4, 12).Margin(0, 0, 8, 0).Children(func() {
		ui.Row(c).Wrap().GapX(8).GapY(4).Padding(4, 0).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Gap(8).Grow(1).AlignItems(ui.Center).Children(func() {
				title := fmt.Sprintf("%d queued", len(queued))
				if held {
					ui.Box(c).Size(7, 7).Radius(4).Background(t.Warning)
					title = "Queue paused"
					if heldCount < len(queued) {
						title = fmt.Sprintf("%d queued, %d paused", len(queued), heldCount)
					}
				}
				ui.Text(c, title).FontSize(12).FontWeight(600).TextColor(t.TextMuted).NoWrap()
			})
			if held && ui.Button(c, "Resume").Tooltip("Let queued messages run again").FontSize(12).Padding(3, 10).Disabled(!enabled).Clicked() {
				a.queueCommand(e, "queue.resume", th.ID, nil, "Not resumed: ", nil)
			}
		})
		if len(queued) == 0 {
			return
		}
		ui.Scroll(c).MaxHeight(220).Children(func() {
			for i, q := range queued {
				if edit := a.queueEdits[key]; edit != nil && edit.runID == q.Run.ID {
					a.queueEditRow(c, e, th.ID, key, edit, enabled)
					continue
				}
				a.queueRow(c, e, th, key, queued, i, enabled, heldCount < len(queued))
			}
		})
	})
}

func (a *App) queueRow(c *ui.Context, e *Env, th *state.Thread, key string, queued []state.QueuedMessage, i int, enabled, tagHeld bool) {
	t := c.Theme()
	q := queued[i]
	id := q.Run.ID
	ui.Row(c.Key(id)).Wrap().GapX(8).AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(t.Border).Children(func() {
		ui.Row(c).Gap(8).Grow(1).Basis(140).MinWidth(0).Padding(5, 0).AlignItems(ui.Center).Children(func() {
			if g := q.Message.Context.Guest; g != nil {
				ui.Text(c, g.Name).FontSize(12).TextColor(t.TextMuted).NoWrap()
			}
			ui.Text(c, firstLine(q.Text(), "Attachments")).SingleLine().Grow(1).Basis(0).MinWidth(0)
			if n := len(q.Message.Attachments); n > 0 {
				ui.Row(c).Gap(3).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, iconPaperclip).FontSize(12).TextColor(t.TextMuted)
					ui.Text(c, fmt.Sprint(n)).FontSize(12).TextColor(t.TextMuted)
				})
			}
			switch {
			case q.Run.QueueHeld && tagHeld:
				ui.Text(c, "Paused").FontSize(12).TextColor(t.Warning).NoWrap()
			case q.Run.SteerWhenReadyRunID != nil:
				ui.Text(c, "Sending…").FontSize(12).TextColor(t.TextMuted).NoWrap()
			}
		})
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			button := func(icon *ui.SVG, label string, on bool) bool {
				b := iconButton(c, icon, fmt.Sprintf("%s %d", label, i+1)).Disabled(!on)
				if !on {
					b.Opacity(0.35)
				}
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

func (a *App) queueEditRow(c *ui.Context, e *Env, threadID, key string, edit *queueEdit, enabled bool) {
	t := c.Theme()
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
	ui.Column(c.Key(edit.runID+"|edit")).Gap(6).Padding(8, 6, 8, 0).BorderWidth(1, 0, 0, 0).BorderColor(t.Border).Children(func() {
		ui.TextArea(c, &edit.text).Label("Queued message").Lines(1, 6).AutoFocus().Disabled(edit.saving).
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
			})
		ui.Row(c).Gap(8).Justify(ui.End).AlignItems(ui.Center).Children(func() {
			if edit.saving {
				ui.Spinner(c)
			}
			if ui.Button(c, "Cancel").Disabled(edit.saving).Clicked() {
				closeEdit()
			}
			if ui.PrimaryButton(c, "Save").Disabled(!enabled || edit.saving || strings.TrimSpace(edit.text) == "").Clicked() {
				save(edit.text)
			}
		})
	})
}
