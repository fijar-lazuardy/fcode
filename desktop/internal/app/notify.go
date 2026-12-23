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

// shellNotices compares the thread list before and after a shell update:
// a new request for the user, or a turn that ended on its own.
func shellNotices(before, after []state.ThreadSummary) []notice {
	prev := make(map[string]state.ThreadSummary, len(before))
	for _, t := range before {
		prev[t.ID] = t
	}
	var out []notice
	for _, t := range after {
		p, ok := prev[t.ID]
		if !ok {
			continue
		}
		if r := t.PendingRuntimeRequest; r != nil && (p.PendingRuntimeRequest == nil || p.PendingRuntimeRequest.ID != r.ID) {
			kind, body := noticeApproval, "Needs your approval"
			if r.Kind == "user_input" {
				kind, body = noticeQuestion, "The agent asked a question"
			}
			out = append(out, notice{kind, t.ID, t.Title, body})
			continue
		}
		if p.ActiveRunID != nil && t.ActiveRunID == nil {
			switch t.Status {
			case "interrupted", "cancelled", "rolled_back": // the user ended it
			case "failed":
				out = append(out, notice{noticeFailed, t.ID, t.Title, "Turn failed"})
			default:
				out = append(out, notice{noticeFinished, t.ID, t.Title, "Turn finished"})
			}
		}
	}
	return out
}

func pendingCount(threads []state.ThreadSummary) int {
	n := 0
	for _, t := range threads {
		if t.PendingRuntimeRequest != nil {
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
		still := false
		for _, s := range e.shell.Threads {
			if s.ID == a.threadID {
				still = true
				break
			}
		}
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
