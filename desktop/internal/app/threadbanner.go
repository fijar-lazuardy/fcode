package app

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// pageNotice is what a banner under the page's header says; none without a title.
type pageNotice struct {
	title, detail string
	blocking      bool   // an error rather than a warning
	changeModel   bool   // another model may get the user going
	kind, id      string // what a dismissal is for: the next notice of the kind shows again; empty when it cannot be dismissed
}

// threadBanners say why the page's model cannot run, why its last run failed
// and that its allowance runs out.
func (a *App) threadBanners(e *Env, pad s.Attr) {
	for _, get := range []func(*Env) pageNotice{a.providerNotice, a.failureNotice, a.limitNotice} {
		ui.DynamicOn(live(a, func() pageNotice {
			// The connection's banner says enough, and a thread that takes no
			// messages has no model to change or message to send.
			if e.conn.Kind != session.Ready || a.readOnly(e) {
				return pageNotice{}
			}
			return get(e)
		}), func(n pageNotice) {
			if n.title != "" {
				a.noticeBanner(e, n, pad)
			}
		})
	}
}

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
// repeats only a reason that has no row there. Called with e locked.
func (a *App) failureNotice(e *Env) pageNotice {
	th := a.loaded(e)
	sum, _ := e.summary(a.threadID)
	if th == nil || sum.Status != "failed" || slices.ContainsFunc(th.Runs, state.Run.Active) {
		return pageNotice{}
	}
	n := pageNotice{title: "The last run failed", detail: strings.TrimSpace(sum.LastError), blocking: true, kind: "failure/" + e.ID() + "/" + sum.ID, id: failureID(sum)}
	if a.noticesSeen[n.kind] == n.id {
		return pageNotice{}
	}
	if n.detail == "" || failureShown(th, sum) {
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
	// One offer to change the model is enough when the provider's banner has it.
	n.changeModel = len(usableProviders(&e.config, a.pageProjectKey(e))) > 0 && a.providerNotice(e).title == ""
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
	n := pageNotice{title: fmt.Sprintf("%s has %d%% of its %s left", p.Name(), w.Remaining(), limit),
		kind: "limit/" + e.ID() + "/" + p.InstanceID, id: "low " + w.ID + " " + w.ResetsAt}
	if w.UsedPercent >= 100 {
		n.title, n.id = p.Name()+" has used up its "+limit, "out "+w.ID+" "+w.ResetsAt
	}
	if a.noticesSeen[n.kind] == n.id {
		return pageNotice{}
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

// failureShown reports a timeline row with the latest run's error.
func failureShown(th *state.Thread, t state.ThreadSummary) bool {
	return slices.ContainsFunc(th.Visible, func(r state.Row) bool {
		if r.Item.Type != "error" || r.Item.RunID != nil && *r.Item.RunID != t.LatestRunID {
			return false
		}
		var item struct {
			Failure struct {
				Message string `json:"message"`
			} `json:"failure"`
		}
		return json.Unmarshal(r.Item.Raw, &item) == nil && strings.TrimSpace(item.Failure.Message) == strings.TrimSpace(t.LastError)
	})
}

func (a *App) noticeBanner(e *Env, n pageNotice, pad s.Attr) {
	icon, color := iconTriangleAlert, s.Palette.Warning
	if n.blocking {
		icon, color = iconCircleAlert, s.Palette.Danger
	}
	ui.Row().Role(ui.RoleStatus).Label(n.title).Style(s.Gap(10), pad, s.PaddingY(8), s.Shrink(0), s.Align(s.Start), s.Background(s.Palette.Surface),
		s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.Icon(icon).Style(s.FontSize(15), s.TextColor(color), s.Margin(2, 0, 0, 0), s.AlignSelf(s.Start), s.Shrink(0))
		// The button goes below the text where they do not fit side by side.
		ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Wrap(true), s.GapX(10), s.GapY(6), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Basis(260), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Text(n.title).Selectable().Style(s.FontWeight(600))
				if n.detail != "" {
					a.noticeDetail(n.detail)
				}
			})
			if n.changeModel {
				ui.Button("Change model").OnClick(a.do(func() { a.openPicker(e) }))
			}
		})
		if n.id != "" {
			iconButton(iconX, "Dismiss").OnClick(a.do(func() { a.noticesSeen[n.kind] = n.id }))
		}
	})
}

// noticeDetail shows two lines of a message, and all of it on request.
func (a *App) noticeDetail(detail string) {
	look := s.Of(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
	toggle := func(label, open string) {
		ui.ButtonBase().Label(label).Style(s.AlignSelf(s.Start), s.Padding(2, 0)).
			Children(func() { ui.Text(label).Style(s.FontSize(12), s.TextColor(s.Palette.Accent)) }).
			OnClick(a.do(func() { a.bannerOpen = open }))
	}
	ui.Show(live(a, func() bool { return a.bannerOpen == detail }), func() {
		ui.ScrollView().Style(s.MaxHeight(200)).Children(func() { ui.Text(detail).Selectable().Style(look, s.Padding(0, 10, 0, 0)) })
		toggle("Show less", "")
	}, func() {
		cut := ui.Text(detail).Selectable().Style(look, s.MaxLines(2)).Truncated()
		ui.Show(cut.Get, func() { toggle("Show all", detail) })
	})
}
