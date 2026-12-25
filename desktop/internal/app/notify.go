package app

import (
	"slices"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// noticeKind is what a notice is about, as the settings file names it.
type noticeKind string

const (
	noticeFinished noticeKind = "finished"
	noticeFailed   noticeKind = "failed"
	noticeApproval noticeKind = "approval"
	noticeQuestion noticeKind = "question"
)

// notice is a thread change worth a desktop notification.
type notice struct {
	kind                  noticeKind
	threadID, title, body string
}

func shellDeltaNotices(d state.ShellDelta, shell *state.Shell) []notice {
	if d.Full {
		return shellNotices(d.PrevAll, shell)
	}
	if !d.HasNext {
		return nil
	}
	if n, ok := threadNotice(d.Prev, d.Next, d.HadPrev, shell); ok {
		return []notice{n}
	}
	return nil
}

// shellNotices compares the thread list before and after a shell update:
// a new request for the user, or a turn that ended on its own. Child threads
// report to their parent, so only their requests count, under the listed
// thread the user knows them by.
func shellNotices(before []state.ThreadSummary, shell *state.Shell) []notice {
	prev := make(map[string]state.ThreadSummary, len(before))
	for _, t := range before {
		prev[t.ID] = t
	}
	var out []notice
	for _, t := range shell.Threads {
		p, ok := prev[t.ID]
		if n, emit := threadNotice(p, t, ok, shell); emit {
			out = append(out, n)
		}
	}
	return out
}

func threadNotice(p, t state.ThreadSummary, hadPrev bool, shell *state.Shell) (notice, bool) {
	if !t.IsListed() {
		if t.AsksUser() && !(p.AsksUser() && p.PendingRuntimeRequest.ID == t.PendingRuntimeRequest.ID) {
			return childNotice(t, shell.ListedAncestor(t)), true
		}
		return notice{}, false
	}
	if !hadPrev {
		return notice{}, false
	}
	if r := t.PendingRuntimeRequest; r != nil && (p.PendingRuntimeRequest == nil || p.PendingRuntimeRequest.ID != r.ID) {
		kind, body := noticeApproval, "Needs your approval"
		if r.Kind == "user_input" {
			kind, body = noticeQuestion, "The agent asked a question"
		}
		return notice{kind, t.ID, t.Title, body}, true
	}
	if p.ActiveRunID != nil && t.ActiveRunID == nil {
		switch t.Status {
		case "interrupted", "cancelled", "rolled_back": // the user ended it
		case "failed":
			return notice{noticeFailed, t.ID, t.Title, "Turn failed"}, true
		default:
			return notice{noticeFinished, t.ID, t.Title, "Turn finished"}, true
		}
	}
	return notice{}, false
}

// childNotice opens root, whose page shows the child's request to answer.
func childNotice(t, root state.ThreadSummary) notice {
	kind, body := noticeApproval, "needs your approval"
	if t.PendingRuntimeRequest.Kind == "user_input" {
		kind, body = noticeQuestion, "asked a question"
	}
	return notice{kind, root.ID, root.Title, "“" + childTitle(t) + "” " + body}
}

// pendingCount counts the threads the user finds something to answer on: a
// parent once however many children ask, and a child without a listed parent.
func pendingCount(shell *state.Shell) int {
	n := 0
	for _, t := range shell.Threads {
		if t.IsListed() && t.NeedsUser() || t.AsksUser() && shell.ListedAncestor(t).ID == t.ID {
			n++
		}
	}
	return n
}

// shellChanged runs on the main thread after an env's thread list changed.
func (a *App) shellChanged(envID string, notes []notice) {
	// An open thread the server dropped, as one archived elsewhere, closes.
	if e := a.env(envID); e != nil && a.page == pageThread && a.envID == envID {
		e.lock()
		_, still := e.summary(a.threadID)
		e.unlock()
		if !still {
			a.leavePage()
			a.page, a.selected = pageNone, ""
		}
	}
	if a.opts.SetBadge != nil {
		n := 0
		for _, e := range a.envs {
			e.lock()
			n += e.pending
			e.unlock()
		}
		if n != a.badge {
			a.badge = n
			a.opts.SetBadge(n)
		}
	}
	if a.opts.Notify == nil || (a.opts.Focused != nil && a.opts.Focused()) {
		return
	}
	for _, n := range notes {
		if slices.Contains(a.prefs.Muted, n.kind) {
			continue
		}
		id := itemID("thread", envID, n.threadID)
		a.opts.Notify(n.title, n.body, func() { a.win.Update(func() { a.choose(id) }) })
	}
}
