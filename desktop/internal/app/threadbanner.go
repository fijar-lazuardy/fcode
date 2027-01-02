package app

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// pageNotice is what the message above the page says; none without a title.
type pageNotice struct {
	title, detail string
	blocking      bool   // an error rather than a warning
	changeModel   bool   // another model may get the user going
	kind, id      string // what a dismissal is for: the next notice of the kind shows again; empty when it cannot be dismissed
}

// shownNotice is the one message that shows: the connection's while it is not
// ready, else the first problem of the thread.
type shownNotice struct {
	pageNotice
	offline bool
	conn    session.Kind
}

// pageNotices shows why the server cannot be reached, why the page's model
// cannot run, why its last run failed or that its allowance runs out. Only one
// shows at a time, the first of these; dismissing it shows the next. thread is
// set on a page that has a message box.
func (a *App) pageNotices(e *Env, thread bool, pad s.Attr) {
	ui.DynamicOn(live(a, func() shownNotice {
		switch {
		case e.conn.Kind == session.Stopped:
			return shownNotice{}
		case e.conn.Kind != session.Ready:
			return shownNotice{offline: true, conn: e.conn.Kind}
		// A thread that takes no messages has no model to change or message to send.
		case !thread || a.readOnly(e):
			return shownNotice{}
		}
		if n := a.providerNotice(e); n.title != "" && !a.dismissed(n) {
			return shownNotice{pageNotice: n}
		}
		// A failure with a row in the chat is said there.
		if n := a.failureNotice(e); n.title != "" && !a.dismissed(n) && a.failureRow(e) == "" {
			return shownNotice{pageNotice: n}
		}
		if n := a.limitNotice(e); n.title != "" && !a.dismissed(n) {
			return shownNotice{pageNotice: n}
		}
		return shownNotice{}
	}), func(n shownNotice) {
		switch {
		case n.offline:
			a.connectionNotice(e, n.conn, pad)
		case n.title != "":
			a.noticeBanner(e, n.pageNotice, pad)
		}
	})
}

func (a *App) dismissed(n pageNotice) bool { return n.id != "" && a.noticesSeen[n.kind] == n.id }

// providerProblem says what keeps p from running, or from running well.
func providerProblem(p state.Provider) pageNotice {
	n := pageNotice{detail: p.Message, blocking: true}
	switch {
	case p.Availability == "unavailable":
		n.title, n.detail = p.Name()+" is not available", firstNonEmpty(p.UnavailableReason, p.Message)
	case !p.Enabled || p.Status == "disabled":
		n.title, n.blocking = p.Name()+" is turned off", false
	case p.Status != "warning" && p.Status != "error", uncheckedProvider(p):
		return pageNotice{}
	case !p.Installed:
		n.title = p.Name() + " is not installed"
	case p.Auth.Status == "unauthenticated":
		n.title = p.Name() + " is signed out"
	case p.Status == "error":
		n.title = p.Name() + " is not working"
	default:
		n.title, n.blocking = p.Name()+" may not work properly", false
	}
	return n
}

// uncheckedProvider reports the placeholder a server that just started sends
// until it has looked at p. It has no status of its own on the wire; a program
// that is really missing is an error or signed out.
func uncheckedProvider(p state.Provider) bool {
	return p.Enabled && !p.Installed && p.Status == "warning" && p.Auth.Status != "unauthenticated"
}

// providerNotice is about the provider the composer will use. Called with e locked.
func (a *App) providerNotice(e *Env) pageNotice {
	if len(e.config.Providers) == 0 {
		return pageNotice{} // the server has not said yet
	}
	sel, ok := a.currentModel(e, a.loaded(e))
	if !ok {
		if a.page == pageNewThread && a.pageProject(e) != nil {
			return noProviderNotice(e.config.ProvidersFor(a.pageProjectKey(e)))
		}
		return pageNotice{}
	}
	project := a.pageProjectKey(e)
	p, known := e.config.Provider(sel.InstanceID)
	on := p.Enabled
	for _, o := range e.config.ProvidersFor(project) {
		if o.InstanceID == sel.InstanceID {
			p = o
		}
	}
	n := providerProblem(p)
	if on && !p.Enabled {
		n.detail = "The server's settings have it off for this project."
	}
	if !known {
		n = pageNotice{title: sel.InstanceID + " is not set up on the server", blocking: true}
	}
	n.changeModel = slices.ContainsFunc(usableProviders(&e.config, project), func(o state.Provider) bool { return o.InstanceID != sel.InstanceID })
	// A warning can be put aside, so that it does not hide what comes after it.
	if !n.blocking {
		n.kind, n.id = "provider/"+e.ID()+"/"+sel.InstanceID, n.title+"\n"+n.detail
	}
	return n
}

// noProviderNotice is for a new thread that finds no model to start with.
func noProviderNotice(providers []state.Provider) pageNotice {
	var why []string
	for _, p := range providers {
		if uncheckedProvider(p) {
			return pageNotice{}
		}
		if n := providerProblem(p); n.title != "" && p.Enabled {
			why = append(why, strings.TrimSuffix(n.title+": "+n.detail, ": "))
		}
	}
	return pageNotice{title: "No provider is ready on the server", detail: strings.Join(why, "\n"), blocking: true}
}

// failureNotice is about the thread's latest run, if it failed. The timeline
// shows most reasons whole, so this gives what they mean for the user and
// repeats only a reason that has no row there: where there is one, its card
// says this and no message shows above the page. Called with e locked.
func (a *App) failureNotice(e *Env) pageNotice {
	th := a.loaded(e)
	sum, _ := e.summary(a.threadID)
	if th == nil || sum.Status != "failed" || slices.ContainsFunc(th.Runs, state.Run.Active) {
		return pageNotice{}
	}
	n := pageNotice{title: "The last run failed", detail: strings.TrimSpace(sum.LastError), blocking: true, kind: "failure/" + e.ID() + "/" + sum.ID, id: failureID(sum)}
	if n.detail == "" || failureRowID(th, sum) != "" {
		n.detail = "Send a message to try again."
		if sum.LastErrorCode != "" {
			n.detail += " Error code: " + sum.LastErrorCode + "."
		}
	}
	switch sum.LastErrorClass {
	case "transport_error":
		n.title += ": no connection to the provider"
	case "permission_error":
		n.title += ": permission denied"
	case "validation_error":
		n.title += ": the request was not accepted"
	}
	if usageLimited(sum) {
		n.title = "The last run stopped: usage limit reached"
		n.detail = ""
		if at, err := time.Parse(time.RFC3339, sum.UsageLimitResetAt); err == nil {
			n.detail = "Resets " + state.DateClock(at.Local()) + "."
			if !at.After(time.Now()) {
				n.detail = "The limit reset " + state.DateClock(at.Local()) + ". Send a message to go on."
			}
		}
	}
	// One offer to change the model is enough when the provider's message has it.
	provider := a.providerNotice(e)
	n.changeModel = len(usableProviders(&e.config, a.pageProjectKey(e))) > 0 && (provider.title == "" || a.dismissed(provider))
	return n
}

// limitWarning is how much of an allowance has to be used before a banner.
const limitWarning = 90

// limitNotice warns that the model's allowance is about to run out, or has.
// Called with e locked.
func (a *App) limitNotice(e *Env) pageNotice {
	sel, p, _ := a.pageModel(e)
	w, ok := p.TightestWindow(sel.Model, time.Now())
	if !ok || w.UsedPercent < limitWarning || !p.Enabled || a.providerNotice(e).blocking {
		return pageNotice{}
	}
	if sum, _ := e.summary(a.threadID); a.page == pageThread && usageLimited(sum) && sum.Status == "failed" {
		return pageNotice{} // the failed run's banner says so
	}
	limit := "usage limit"
	if w.Label != "" { // such as "Session" or "Weekly · Opus"
		limit = strings.ToLower(w.Label[:1]) + strings.ReplaceAll(w.Label[1:], " ·", "") + " limit"
	}
	n := pageNotice{title: fmt.Sprintf("%s has used %d%% of its %s", p.Name(), w.Used(), limit),
		kind: "limit/" + e.ID() + "/" + p.InstanceID, id: "low " + w.ID + " " + w.ResetsAt}
	if w.UsedPercent >= 100 {
		n.title, n.id = p.Name()+" has used up its "+limit, "out "+w.ID+" "+w.ResetsAt
	}
	if at, err := time.Parse(time.RFC3339, w.ResetsAt); err == nil {
		n.detail = "Resets " + state.DateClock(at.Local()) + "."
	}
	n.changeModel = slices.ContainsFunc(usableProviders(&e.config, a.pageProjectKey(e)), func(o state.Provider) bool { return o.InstanceID != p.InstanceID })
	return n
}

func failureID(t state.ThreadSummary) string {
	id := "failed " + t.LatestRunID
	if t.LatestRunCompletedAt != nil {
		id += " " + *t.LatestRunCompletedAt
	}
	return id
}

// usageLimited reports a usage limit. Older servers call ChatGPT's a provider
// error, so its codes (packages/shared/src/usageLimits.ts) count too.
func usageLimited(t state.ThreadSummary) bool {
	switch t.LastErrorCode {
	case "subscription_sharing_usage_limit_exceeded", "subscription_sharing_workplace_individual_usage_limit_exceeded":
		return true
	}
	return t.LastErrorClass == "usage_limit"
}

// failureRow is the id of the timeline's row that tells why the latest run
// failed, "" when none does. Called with e locked.
func (a *App) failureRow(e *Env) string {
	th := a.loaded(e)
	sum, _ := e.summary(a.threadID)
	if th == nil || sum.Status != "failed" {
		return ""
	}
	return failureRowID(th, sum)
}

// failureRowID is the last row with the latest run's error.
func failureRowID(th *state.Thread, t state.ThreadSummary) string {
	// Without an error there is nothing to tell an old row from this failure's.
	if strings.TrimSpace(t.LastError) == "" {
		return ""
	}
	for _, r := range slices.Backward(th.Visible) {
		if r.Item.Type != "error" || r.Item.RunID != nil && *r.Item.RunID != t.LatestRunID {
			continue
		}
		var item struct {
			Failure struct {
				Message string `json:"message"`
			} `json:"failure"`
		}
		if json.Unmarshal(r.Item.Raw, &item) == nil && strings.TrimSpace(item.Failure.Message) == strings.TrimSpace(t.LastError) {
			return r.Item.ID
		}
	}
	return ""
}

// retryableUserMessage returns the last user message's text when the latest
// failed run can be refilled into the composer without losing attachments,
// quotes, or review comments.
func retryableUserMessage(th *state.Thread, sum state.ThreadSummary) (string, bool) {
	if th == nil || sum.Status != "failed" {
		return "", false
	}
	if i := slices.IndexFunc(th.Runs, func(r state.Run) bool { return r.ID == sum.LatestRunID }); i >= 0 {
		msgID := th.Runs[i].UserMessageID
		if msgID != "" {
			if j := slices.IndexFunc(th.Messages, func(m state.UserMessage) bool { return m.ID == msgID }); j >= 0 {
				m := th.Messages[j]
				if len(m.Attachments) > 0 || len(m.Context.Records) > 0 || strings.Contains(m.Text, "t3-citation://") {
					return "", false
				}
				text := strings.TrimSpace(sentText(m.Text))
				return text, text != ""
			}
		}
	}
	for _, r := range slices.Backward(th.Visible) {
		it := r.Item
		if it.Type != "user_message" || (it.CreatedBy != "" && it.CreatedBy != "user") {
			continue
		}
		if len(messageAttachments(it)) > 0 || len(userRecords(it.Raw)) > 0 || strings.Contains(it.Text, "t3-citation://") {
			return "", false
		}
		text := strings.TrimSpace(sentText(it.Text))
		return text, text != ""
	}
	return "", false
}

// errorCard is a failure in the chat, said once: the latest run's also has what
// it means for the user and what may help.
func (a *App) errorCard(e *Env, item *ui.Memo[state.TurnItem]) {
	type cardState struct {
		notice   pageNotice
		retry    string
		canRetry bool
	}
	latest := live(a, func() cardState {
		if a.failureRow(e) != item.Get().ID {
			return cardState{}
		}
		n := a.failureNotice(e)
		if e.conn.Kind != session.Ready || a.readOnly(e) {
			n.changeModel = false
			return cardState{notice: n}
		}
		sum, _ := e.summary(a.threadID)
		retry, ok := retryableUserMessage(a.loaded(e), sum)
		return cardState{notice: n, retry: retry, canRetry: ok}
	})
	text := func() string { return failureText(item.Get().Raw) }
	chatCard().Style(s.BorderColor(s.Palette.Danger)).Children(func() {
		ui.Row().Style(s.Gap(12), s.Align(s.Start)).Children(func() {
			ui.Icon(iconTriangleAlert).Style(iconSize(16), s.TextColor(s.Palette.Danger), s.NoShrink(true))
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(4)).Children(func() {
				ui.Show(func() bool { return latest().notice.title != "" }, func() {
					ui.Text(func() string { return latest().notice.title }).Selectable().Style(semibold)
				})
				ui.Text(text).Selectable().Style(breakLong(text))
				ui.Show(func() bool { return latest().notice.detail != "" }, func() {
					ui.Text(func() string { return latest().notice.detail }).Selectable().Style(textControl, s.TextColor(s.Palette.TextMuted))
				})
			})
		})
		ui.Show(func() bool { return latest().notice.changeModel || latest().canRetry }, func() {
			buttonRow(func() {
				ui.Show(func() bool { return latest().notice.changeModel }, func() {
					normalButton("Change model").OnClick(a.do(func() { a.openPicker(e) }))
				})
				ui.Show(func() bool { return latest().canRetry }, func() {
					normalButton("Try again").OnClick(a.do(func() {
						a.putBack(a.draftKey(e), latest().retry)
					}))
				})
			})
		})
	})
}

func (a *App) noticeBanner(e *Env, n pageNotice, pad s.Attr) {
	icon, color := iconTriangleAlert, s.Palette.Warning
	if n.blocking {
		icon, color = iconCircleAlert, s.Palette.Danger
	}
	var buttons, dismiss func()
	if n.changeModel {
		buttons = func() { normalButton("Change model").OnClick(a.do(func() { a.openPicker(e) })) }
	}
	if n.id != "" {
		dismiss = func() { iconButton(iconX, "Dismiss").OnClick(a.do(func() { a.noticesSeen[n.kind] = n.id })) }
	}
	noticeFrame(n.title, pad,
		func() { ui.Icon(icon).Style(iconSize(16), s.TextColor(color)) },
		func() {
			ui.Text(n.title).Selectable().Style(semibold)
			if n.detail != "" {
				a.noticeDetail(n.detail)
			}
		}, buttons, dismiss)
}

// connectionNotice says how the connection is, with what gets it going again.
func (a *App) connectionNotice(e *Env, kind session.Kind, pad s.Attr) {
	var action string
	switch kind {
	case session.Offline:
		action = "Retry now"
		c := ui.Current()
		var tick, stop func()
		tick = a.do(func() { stop = c.After(time.Second, tick) }) // keep the countdown current
		stop = c.After(time.Second, tick)
		ui.OnCleanup(func() { stop() })
	case session.AuthRequired:
		action = "Pair again"
	case session.VersionMismatch:
		action = "Retry"
	}
	text := live(a, func() string { return connectionText(e) })
	var buttons func()
	if action != "" {
		buttons = func() {
			normalButton(action).OnClick(a.do(func() {
				if kind == session.AuthRequired {
					a.openPair(strings.TrimSuffix(e.cred.HTTPBase, "/"))
					return
				}
				e.backend.Retry()
			}))
		}
	}
	noticeFrame("Connection", pad,
		func() {
			if action == "" {
				ui.Spinner().Style(s.Width(scaled(16)), high(16))
				return
			}
			ui.Icon(iconTriangleAlert).Style(iconSize(16), s.TextColor(s.Palette.Warning))
		},
		func() { ui.Text(text).Label("Connection") }, buttons, nil)
}

// noticeDetail shows two lines of a message, and all of it on request.
func (a *App) noticeDetail(detail string) {
	look := s.Of(textControl, s.TextColor(s.Palette.TextMuted))
	toggle := func(label, open string) {
		linkButton(label).
			Children(func() { ui.Text(label).Style(textSmall, s.TextColor(s.Palette.Accent)) }).
			OnClick(a.do(func() { a.bannerOpen = open }))
	}
	ui.Show(live(a, func() bool { return a.bannerOpen == detail }), func() {
		ui.ScrollView().Style(s.MaxHeight(200)).Children(func() { ui.Text(detail).Selectable().Style(look, s.Padding(0, 8, 0, 0)) })
		toggle("Show less", "")
	}, func() {
		cut := ui.Text(detail).Selectable().Style(look, s.MaxLines(2)).Truncated()
		ui.Show(cut.Get, func() { toggle("Show all", detail) })
	})
}
