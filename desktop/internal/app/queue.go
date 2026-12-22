package app

import (
	"slices"
	"strings"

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
func (a *App) queueView(e *Env) {
	// PORT: queueView waits for its port to MyGo 1.0.
}

func (a *App) queueRow(e *Env, th *state.Thread, key string, queued []state.QueuedMessage, i int, enabled, tagHeld bool) {
	// PORT: queueRow waits for its port to MyGo 1.0.
}

func (a *App) queueEditRow(e *Env, threadID, key string, edit *queueEdit, enabled bool) {
	// PORT: queueEditRow waits for its port to MyGo 1.0.
}
