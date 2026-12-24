package app

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// undoTime is how long the way back from a thread action is offered.
const undoTime = 8 * time.Second

type threadStep struct {
	typ   string
	extra map[string]any
}

// threadUndo is what a thread action is called once done and what takes it
// back, given the thread as it was before; ok is false for one without. The
// server drops a thread's place in the list as it settles or unpins it, so
// that comes back too (planThreadUndo in packages/client-runtime).
func threadUndo(typ string, before state.ThreadSummary) (done string, steps []threadStep, ok bool) {
	pin := threadStep{"thread.pin", nil}
	if before.PinOrderKey != nil {
		pin.extra = map[string]any{"orderKey": *before.PinOrderKey}
	}
	switch typ {
	case "thread.archive":
		return "Archived", []threadStep{{"thread.unarchive", nil}}, true
	case "thread.snooze":
		return "Snoozed", []threadStep{{"thread.unsnooze", map[string]any{"reason": "user"}}}, true
	case "thread.unpin":
		done, steps = "Unpinned", []threadStep{pin}
	case "thread.settle":
		done, steps = "Settled", []threadStep{{"thread.unsettle", map[string]any{"reason": "user", "restoreUnsettledAt": before.UnsettledAt}}}
		if before.IsPinned() {
			steps = append(steps, pin)
		} else if before.ActiveOrderKey != nil {
			steps = append(steps, threadStep{"thread.active.reorder", map[string]any{"orderKey": *before.ActiveOrderKey}})
		}
	default:
		return "", nil, false
	}
	if before.SnoozedUntil != nil {
		steps = append(steps, threadStep{"thread.snooze", map[string]any{"snoozedUntil": *before.SnoozedUntil}})
	}
	return done, steps, true
}

func undoToastID(e *Env, threadID string) string { return "undo|" + e.ID() + "/" + threadID }

// offerUndo shows that an action is done, with the way back. Archiving the open
// thread closes it, so undoing that opens it again.
func (a *App) offerUndo(e *Env, typ string, before state.ThreadSummary, wasOpen bool) {
	done, steps, ok := threadUndo(typ, before)
	if !ok || a.refs.window == nil {
		return
	}
	a.refs.window.AddToast(ui.Toast{
		ID: undoToastID(e, before.ID), Title: done + " “" + threadTitle(before) + "”", Timeout: undoTime,
		Action: "Undo", OnAction: a.do(func() {
			a.sidebarErr = ""
			if wasOpen {
				a.reopen = itemID("thread", e.ID(), before.ID)
			}
			a.runThreadSteps(e, before.ID, steps)
		}),
	})
}

// openRestored opens the thread an undo brought back once it is listed again,
// unless the user went elsewhere.
func (a *App) openRestored() {
	if a.reopen == "" {
		return
	}
	if a.page != pageNone {
		a.reopen = ""
		return
	}
	parts := strings.SplitN(a.reopen, "|", 3)
	e := a.env(parts[1])
	if e == nil {
		return
	}
	e.lock()
	th, ok := e.summary(parts[2])
	e.unlock()
	if ok && !th.IsArchived() {
		id := a.reopen
		a.reopen = ""
		a.choose(id)
	}
}

// dropUndo takes back the offer once a later action moved the thread on.
func (a *App) dropUndo(e *Env, typ, threadID string) {
	if typ == "thread.metadata.update" || typ == "thread.mark-unread" || a.refs.window == nil {
		return
	}
	a.refs.window.CloseToast(undoToastID(e, threadID))
}

func (a *App) runThreadSteps(e *Env, threadID string, steps []threadStep) {
	if len(steps) == 0 {
		return
	}
	next := steps[0]
	if next.typ == "thread.snooze" {
		// The server refuses a snooze that ended in the meantime.
		if until, err := time.Parse(time.RFC3339, next.extra["snoozedUntil"].(string)); err != nil || !until.After(time.Now()) {
			a.runThreadSteps(e, threadID, steps[1:])
			return
		}
	}
	a.threadCommand(e, next.typ, threadID, next.extra, "", func(err error) {
		if err != nil {
			a.sidebarErr, a.reopen = "Not undone: "+friendly(err), ""
			return
		}
		a.runThreadSteps(e, threadID, steps[1:])
	})
}

// threadReference is what stands for a thread elsewhere: its pull request, or
// a link the server and the mobile app read as the thread
// (packages/shared/src/threadLinks.ts).
func threadReference(e *Env, th state.ThreadSummary) (label, link string) {
	if pr, ok := th.LinkedPullRequest(); ok && pr.URL != "" {
		return "Copy PR Link", pr.URL
	}
	return "Copy Thread Link", "https://app.t3.codes/threads/" + linkSegment(e.ID()) + "/" + linkSegment(th.ID)
}

// linkSegment escapes all but letters, digits, - and _, so that a sentence's
// closing period never reads as part of the id.
func linkSegment(id string) string {
	const hex = "0123456789ABCDEF"
	var out []byte
	for _, c := range []byte(id) {
		if c == '-' || c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' {
			out = append(out, c)
		} else {
			out = append(out, '%', hex[c>>4], hex[c&15])
		}
	}
	return string(out)
}
