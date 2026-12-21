package app

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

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
	pickerOpen map[string]bool   // per projectId: the scope picker popover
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

func (a *App) issueTrackersSection(c *ui.Context) {
	sectionLabel(c, "Issue trackers").Margin(16, 0, 0, 0)
	for _, e := range slices.Clone(a.envs) {
		a.issueTrackerEnv(c, e)
	}
}

func (a *App) issueTrackerEnv(c *ui.Context, e *Env) {
	t := c.Theme()
	s := a.getITSettings(e)
	if !s.loaded && !s.loading {
		a.loadIssueTrackers(e)
	}

	e.mu.Lock()
	projects := slices.Clone(e.shell.Projects)
	e.mu.Unlock()

	card(c.Key("it-"+e.ID())).Gap(10).Padding(14, 16).Children(func() {
		ui.Text(c, e.Label()).Bold()
		if s.err != "" {
			ui.Text(c, s.err).Wrap().FontSize(12).TextColor(t.Danger)
		}
		if s.loading && !s.loaded {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Spinner(c)
				ui.Text(c, "Loading…").TextColor(t.TextMuted)
			})
			return
		}
		if len(s.trackers) == 0 {
			ui.Text(c, "This server offers no standalone issue trackers.").FontSize(12).TextColor(t.TextMuted)
			return
		}
		for i := range s.trackers {
			a.issueTrackerCard(c, e, s, s.trackers[i], projects)
		}
	})
}

func (a *App) issueTrackerCard(c *ui.Context, e *Env, s *itSettings, tr issueConn, projects []state.Project) {
	t := c.Theme()
	busy := s.busy[tr.Tracker]
	ui.Column(c.Key("itc-"+tr.Tracker)).Gap(8).Padding(10, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(t.Border).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, iconCircleDot).FontSize(14).TextColor(t.TextMuted)
			ui.Text(c, tr.DisplayName).FontWeight(600).Grow(1)
			if busy {
				ui.Spinner(c)
			}
		})

		connectedAs := ""
		if tr.Account != nil {
			connectedAs = *tr.Account
		}
		if tr.Connected && connectedAs != "" {
			ui.Text(c, "Connected as "+connectedAs).FontSize(12).TextColor(t.Success)
		} else if tr.Connected {
			detail := "The stored credential was refused."
			if tr.Detail != nil && *tr.Detail != "" {
				detail = *tr.Detail
			}
			ui.Text(c, detail).FontSize(12).Wrap().TextColor(t.Danger)
		}

		if tr.Connected {
			if ui.Button(c, "Disconnect").Disabled(busy).Clicked() {
				a.disconnectTracker(e, tr.Tracker)
			}
			a.issueTrackerBindings(c, e, s, tr, projects)
			return
		}

		// Not connected: the credential field + Connect.
		draft := s.tokenDraft[tr.Tracker]
		input := ui.TextInput(c.Key("ittok-"+tr.Tracker), &draft).Label(tr.Credential.Label).
			Placeholder(tr.Credential.Label).Password().Disabled(busy).Grow(1)
		submitted := input.Submitted()
		s.tokenDraft[tr.Tracker] = draft
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if tr.Credential.HelpURL != nil && *tr.Credential.HelpURL != "" {
				if ui.Button(c, "Get a token").Clicked() {
					c.OpenURL(*tr.Credential.HelpURL)
				}
			}
			if ui.PrimaryButton(c, "Connect").Disabled(busy || strings.TrimSpace(draft) == "").Clicked() {
				submitted = true
			}
		})
		if submitted && strings.TrimSpace(draft) != "" {
			a.connectTracker(e, tr.Tracker, strings.TrimSpace(draft))
		}
	})
}

func (a *App) issueTrackerBindings(c *ui.Context, e *Env, s *itSettings, tr issueConn, projects []state.Project) {
	t := c.Theme()
	ui.Text(c, "Projects").FontSize(12).TextColor(t.TextMuted).Padding(6, 0, 0, 0)
	if len(projects) == 0 {
		ui.Text(c, "No projects on this server yet.").FontSize(12).TextColor(t.TextMuted)
		return
	}
	for i := range projects {
		p := projects[i]
		ui.Row(c.Key("itb-" + tr.Tracker + "-" + p.ID)).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, p.Title).Grow(1).NoWrap().Ellipsis("…")
			bound := s.bindings[p.ID]
			boundHere := bound.Tracker == tr.Tracker && bound.Scope != ""
			label := "Not bound"
			if boundHere {
				label = scopeLabel(tr, bound.Scope)
			}
			anchor := ui.Button(c, label).Disabled(s.bindBusy[p.ID])
			if anchor.Clicked() {
				s.pickerOpen[p.ID] = !s.pickerOpen[p.ID]
			}
			a.scopePicker(c, e, s, tr, p.ID, anchor)
			if boundHere {
				if iconButton(c, iconX, "Unbind").Clicked() {
					a.bindProject(e, p.ID, tr.Tracker, "")
				}
			}
		})
	}
}

func (a *App) scopePicker(c *ui.Context, e *Env, s *itSettings, tr issueConn, projectID string, anchor ui.Element) {
	open := s.pickerOpen[projectID]
	if !open {
		return
	}
	p := ui.PopoverBase(c.Key("scope-"+tr.Tracker+"-"+projectID), anchor, &open, func(panel ui.Element) {
		panel.Margin(4, 0, 0, 0).Width(260)
		card(c.Key("scope-card-" + projectID)).Gap(2).Padding(6).Children(func() {
			if len(tr.Scopes) == 0 {
				ui.Text(c, "No "+tr.ScopeNoun+"s are reachable.").FontSize(12).TextColor(c.Theme().TextMuted).Padding(6)
				return
			}
			sc := ui.Scroll(c)
			sc.MaxHeight(280)
			sc.Children(func() {
				for i := range tr.Scopes {
					scope := tr.Scopes[i]
					if menuRow(c, "sc-"+scope.Key, scope.Key+" · "+scope.Name).Clicked() {
						s.pickerOpen[projectID] = false
						a.bindProject(e, projectID, tr.Tracker, scope.Key)
					}
				}
			})
		})
	})
	s.pickerOpen[projectID] = open
	if p.Dismissed() {
		s.pickerOpen[projectID] = false
	}
}

func scopeLabel(tr issueConn, scope string) string {
	for i := range tr.Scopes {
		if tr.Scopes[i].Key == scope {
			return tr.Scopes[i].Key + " · " + tr.Scopes[i].Name
		}
	}
	return scope
}
