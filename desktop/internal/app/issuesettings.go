package app

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// Issue-tracker connect & bind UI for the Settings page. Standalone trackers
// (Jira, Linear) are reached with their own credential, stored server-side, and
// a project opts in by binding one of the tracker's scopes. This is client-only:
// the server's issue service is authoritative.

type issueScope struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

type issueConnCredential struct {
	Label   string  `json:"label"`
	HelpURL *string `json:"helpUrl"`
}

type issueConn struct {
	Tracker     string              `json:"tracker"`
	DisplayName string              `json:"displayName"`
	Host        string              `json:"host"`
	ScopeNoun   string              `json:"scopeNoun"`
	Credential  issueConnCredential `json:"credential"`
	Connected   bool                `json:"connected"`
	Account     *string             `json:"account"`
	Detail      *string             `json:"detail"`
	Scopes      []issueScope        `json:"scopes"`
}

type issueBinding struct {
	Tracker string `json:"tracker"`
	Scope   string `json:"scope"`
}

type issueConnList struct {
	Trackers []issueConn             `json:"trackers"`
	Bindings map[string]issueBinding `json:"bindings"`
}

// itSettings is the per-environment issue-tracker settings state.
type itSettings struct {
	loading    bool
	loaded     bool
	err        string
	trackers   []issueConn
	bindings   map[string]issueBinding
	tokenDraft map[string]string // per tracker: the connect field
	busy       map[string]bool   // per tracker: a connect/disconnect is in flight
	bindBusy   map[string]bool   // per projectId: a bind is in flight
	pickerOpen map[string]bool   // per "tracker/projectId": the scope picker popover
}

func (a *App) getITSettings(e *Env) *itSettings {
	if a.issueTrackerUI == nil {
		a.issueTrackerUI = map[string]*itSettings{}
	}
	s := a.issueTrackerUI[e.ID()]
	if s == nil {
		s = &itSettings{
			bindings:   map[string]issueBinding{},
			tokenDraft: map[string]string{},
			busy:       map[string]bool{},
			bindBusy:   map[string]bool{},
			pickerOpen: map[string]bool{},
		}
		a.issueTrackerUI[e.ID()] = s
	}
	return s
}

func (a *App) loadIssueTrackers(e *Env) {
	s := a.getITSettings(e)
	if s.loading {
		return
	}
	s.loading = true
	s.err = ""
	later(a, func(ctx context.Context) (issueConnList, error) {
		var res issueConnList
		raw, err := e.backend.Call(ctx, "issueTrackers.list", map[string]any{})
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		return res, err
	}, func(res issueConnList, err error) {
		s.loading = false
		s.loaded = true
		if err != nil {
			s.err = friendly(err)
			return
		}
		s.trackers = res.Trackers
		if res.Bindings != nil {
			s.bindings = res.Bindings
		} else {
			s.bindings = map[string]issueBinding{}
		}
	})
}

func (a *App) connectTracker(e *Env, tracker, token string) {
	s := a.getITSettings(e)
	s.busy[tracker] = true
	s.err = ""
	later(a, func(ctx context.Context) (struct{}, error) {
		_, err := e.backend.Call(ctx, "issueTrackers.connect", map[string]any{
			"tracker": tracker,
			"token":   token,
		})
		return struct{}{}, err
	}, func(_ struct{}, err error) {
		s.busy[tracker] = false
		if err != nil {
			s.err = friendly(err)
			return
		}
		s.tokenDraft[tracker] = ""
		s.loaded = false
		a.loadIssueTrackers(e)
	})
}

func (a *App) disconnectTracker(e *Env, tracker string) {
	s := a.getITSettings(e)
	s.busy[tracker] = true
	s.err = ""
	later(a, func(ctx context.Context) (struct{}, error) {
		_, err := e.backend.Call(ctx, "issueTrackers.connect", map[string]any{
			"tracker": tracker,
			"token":   nil,
		})
		return struct{}{}, err
	}, func(_ struct{}, err error) {
		s.busy[tracker] = false
		if err != nil {
			s.err = friendly(err)
			return
		}
		s.loaded = false
		a.loadIssueTrackers(e)
	})
}

// bindProject binds a project to a tracker scope, or unbinds it when scope is "".
func (a *App) bindProject(e *Env, projectID, tracker, scope string) {
	s := a.getITSettings(e)
	s.bindBusy[projectID] = true
	s.err = ""
	var binding any
	if scope != "" {
		binding = map[string]any{"tracker": tracker, "scope": scope}
	}
	later(a, func(ctx context.Context) (struct{}, error) {
		_, err := e.backend.Call(ctx, "issueTrackers.bindProject", map[string]any{
			"projectId": projectID,
			"binding":   binding,
		})
		return struct{}{}, err
	}, func(_ struct{}, err error) {
		s.bindBusy[projectID] = false
		if err != nil {
			s.err = friendly(err)
			return
		}
		s.loaded = false
		a.loadIssueTrackers(e)
	})
}

func (a *App) issueTrackerSettings() {
	sectionLabel("Issue trackers")
	for _, e := range slices.Clone(a.envs) {
		a.issueTrackerEnv(e)
	}
}

func (a *App) issueTrackerEnv(e *Env) {
	s := a.getITSettings(e)
	if !s.loaded && !s.loading {
		a.loadIssueTrackers(e)
	}

	e.lock()
	projects := slices.Clone(e.shell.Projects)
	e.unlock()

	// TODO(mygo 1.0): card no longer takes a context: give the key to the element it makes with .Key
	card().Style(style.Gap(10), style.Padding(14, 16)).Children(func() {
		ui.Text(e.Label()).Style(style.FontWeight(style.Bold))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if s.err != "" {
			ui.Text(s.err).Style(style.FontSize(12), style.TextColor(style.Palette.Danger))
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if s.loading && !s.loaded {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Spinner()
				ui.Text("Loading…").Style(style.TextColor(style.Palette.TextMuted))
			})
			return
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if len(s.trackers) == 0 {
			ui.Text("This server offers no standalone issue trackers.").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			return
		}
		for i := range s.trackers {
			a.issueTrackerCard(e, s, s.trackers[i], projects)
		}
	})
}

func (a *App) issueTrackerCard(e *Env, s *itSettings, tr issueConn, projects []state.Project) {
	// PORT: issueTrackerCard waits for its port to MyGo 1.0.
}

func (a *App) issueTrackerBindings(e *Env, s *itSettings, tr issueConn, projects []state.Project) {
	ui.Text("Projects").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted), style.Padding(6, 0, 0, 0))
	if len(projects) == 0 {
		ui.Text("No projects on this server yet.").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		return
	}
	for i := range projects {
		p := projects[i]
		ui.Row().Key("itb-"+tr.Tracker+"-"+p.ID).Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Text(p.Title).Style(style.Grow(1), style.SingleLine(true))
			bound := s.bindings[p.ID]
			boundHere := bound.Tracker == tr.Tracker && bound.Scope != ""
			label := "Not bound"
			if boundHere {
				label = scopeLabel(tr, bound.Scope)
			}
			anchor := ui.Button(label).Disabled(s.bindBusy[p.ID])
			// TODO(mygo 1.0): this handler changes s.pickerOpen[key], which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			anchor.OnClick(func() {
				key := tr.Tracker + "/" + p.ID
				s.pickerOpen[key] = !s.pickerOpen[key]
			})
			a.scopePicker(e, s, tr, p.ID, anchor)
			if boundHere {
				iconButton(iconX, "Unbind").OnClick(func() {
					a.bindProject(e, p.ID, tr.Tracker, "")
				})
			}
		})
	}
}

func (a *App) scopePicker(e *Env, s *itSettings, tr issueConn, projectID string, anchor ui.Element) {
	// PORT: scopePicker waits for its port to MyGo 1.0.
}

func scopeLabel(tr issueConn, scope string) string {
	for i := range tr.Scopes {
		if tr.Scopes[i].Key == scope {
			return tr.Scopes[i].Key + " · " + tr.Scopes[i].Name
		}
	}
	return scope
}
