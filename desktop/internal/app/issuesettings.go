package app

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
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
	tokenDraft map[string]*ui.Signal[string] // per tracker: the connect field, see token
	busy       map[string]bool               // per tracker: a connect/disconnect is in flight
	bindBusy   map[string]bool               // per projectId: a bind is in flight
	pickerOpen map[string]*ui.Signal[bool]   // per "tracker/projectId": the scope picker popover, see picker
}

func (s *itSettings) token(tracker string) *ui.Signal[string] {
	if s.tokenDraft[tracker] == nil {
		s.tokenDraft[tracker] = ui.NewSignal("")
	}
	return s.tokenDraft[tracker]
}

func (s *itSettings) picker(tracker, projectID string) *ui.Signal[bool] {
	key := tracker + "/" + projectID
	if s.pickerOpen[key] == nil {
		s.pickerOpen[key] = ui.NewSignal(false)
	}
	return s.pickerOpen[key]
}

func (a *App) getITSettings(e *Env) *itSettings {
	if a.issueTrackerUI == nil {
		a.issueTrackerUI = map[string]*itSettings{}
	}
	s := a.issueTrackerUI[e.ID()]
	if s == nil {
		s = &itSettings{
			bindings:   map[string]issueBinding{},
			tokenDraft: map[string]*ui.Signal[string]{},
			busy:       map[string]bool{},
			bindBusy:   map[string]bool{},
			pickerOpen: map[string]*ui.Signal[bool]{},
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
		s.token(tracker).Set("")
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

// issueTrackerPage is the settings page that shows the trackers.
const issueTrackerPage = "Source control and issues"

// loadShownTrackers loads the trackers of every environment that lacks them
// while their page shows, whether it was just opened or the environment is new.
func (a *App) loadShownTrackers() {
	if a.page != pageSettings || a.settings.page != issueTrackerPage {
		return
	}
	for _, e := range a.envs {
		if s := a.getITSettings(e); !s.loaded && !s.loading {
			a.loadIssueTrackers(e)
		}
	}
}

func (a *App) issueTrackerSettings() {
	ui.For(live(a, func() []*Env { return slices.Clone(a.envs) }), func(e *Env) *Env { return e }, a.issueTrackerEnv)
}

func (a *App) issueTrackerEnv(e *Env) {
	const (
		loading = iota
		none
		ready
	)
	s := a.getITSettings(e)
	serverHeading(e, nil)
	ui.Show(live(a, func() bool { return s.err != "" }), func() {
		ui.Text(live(a, func() string { return s.err })).Style(textSmall, style.TextColor(style.Palette.Danger), style.Margin(0, 0, 8, 0))
	})
	ui.DynamicOn(live(a, func() int {
		switch {
		case s.loading && !s.loaded:
			return loading
		case len(s.trackers) == 0:
			return none
		}
		return ready
	}), func(phase int) {
		switch phase {
		case loading:
			settingsCard(func() {
				ui.Row().Style(style.Gap(8), style.Padding(12, 0), style.Align(style.Center)).Children(func() {
					ui.Spinner()
					ui.Text("Loading…").Style(textControl, style.TextColor(style.Palette.TextMuted))
				})
			})
		case none:
			settingsCard(func() {
				ui.Text("This server offers no standalone issue trackers.").Style(textControl, style.TextColor(style.Palette.TextMuted), style.Padding(12, 0))
			})
		case ready:
			ui.Column().Style(style.Gap(12)).Children(func() {
				ui.For(live(a, func() []issueConn { return s.trackers }), func(tr issueConn) string { return tr.Tracker },
					func(tr issueConn) { a.issueTrackerCard(e, s, tr) })
			})
		}
	})
}

func (a *App) issueTrackerCard(e *Env, s *itSettings, tr issueConn) {
	busy := live(a, func() bool { return s.busy[tr.Tracker] })
	settingsCard(func() {
		ui.Row().Style(style.Wrap(true), style.GapX(16), style.GapY(8), style.Padding(12, 0), style.Align(style.Center)).Children(func() {
			ui.Column().Style(style.Grow(1), style.Basis(140), style.MinWidth(0), style.Gap(4)).Children(func() {
				ui.Text(tr.DisplayName).Style(textBody, semibold)
				if tr.Connected {
					if tr.Account != nil && *tr.Account != "" {
						ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							ui.Box().Style(style.Width(8), style.Height(8), style.Radius(999), style.NoShrink(true), style.Background(style.Palette.Success))
							ui.Text("Connected as "+*tr.Account).Style(textSmall, style.TextColor(style.Palette.TextMuted))
						})
					} else {
						detail := "The stored credential was refused."
						if tr.Detail != nil && *tr.Detail != "" {
							detail = *tr.Detail
						}
						ui.Text(detail).Style(textSmall, style.TextColor(style.Palette.Danger))
					}
				} else {
					ui.Text("Paste a "+strings.ToLower(tr.Credential.Label)+" to connect.").Style(textSmall, style.TextColor(style.Palette.TextMuted))
				}
			})
			ui.Show(busy, func() { ui.Spinner() })
			if tr.Connected {
				normalButton("Disconnect…").Disabled(busy).OnClick(a.do(func() {
					a.askDelete("Disconnect "+tr.DisplayName+"?", "The "+tr.DisplayName+" credential saved on "+e.Label()+" is deleted, and projects linked to this account lose that link. This can't be undone.",
						"Disconnect", busy, func() { a.disconnectTracker(e, tr.Tracker) }).closeWhen(func() bool {
						return a.unpaired(e) || s.loaded && !slices.ContainsFunc(s.trackers, func(o issueConn) bool { return o.Tracker == tr.Tracker && o.Connected })
					})
				}))
			}
		})
		if tr.Connected {
			a.issueTrackerBindings(e, s, tr)
			return
		}
		token := s.token(tr.Tracker)
		connect := a.do(func() {
			if draft := strings.TrimSpace(token.Peek()); draft != "" {
				a.connectTracker(e, tr.Tracker, draft)
			}
		})
		ui.Row().Style(style.Wrap(true), style.Gap(8), style.Padding(0, 0, 12, 0), style.Align(style.Center)).Children(func() {
			textField(token).Placeholder(tr.Credential.Label).Password(true).OnSubmit(connect).
				Label(tr.Credential.Label).Disabled(busy).Style(style.Grow(1), style.Basis(160), style.MinWidth(0))
			if tr.Credential.HelpURL != nil && *tr.Credential.HelpURL != "" {
				normalButton("Get a token").OnClick(func() { ui.Current().OpenURL(*tr.Credential.HelpURL) })
			}
			mainButton("Connect").
				Disabled(func() bool { return busy() || strings.TrimSpace(token.Get()) == "" }).
				OnClick(connect)
		})
	})
}

func (a *App) issueTrackerBindings(e *Env, s *itSettings, tr issueConn) {
	type project struct{ id, title string }
	projects := live(a, func() []project {
		out := make([]project, len(e.shell.Projects))
		for i, p := range e.shell.Projects {
			out[i] = project{p.ID, p.Title}
		}
		return out
	})
	ui.Show(func() bool { return len(projects()) == 0 }, func() {
		divided(func() {
			ui.Text("No projects on this server yet.").Style(textSmall, style.TextColor(style.Palette.TextMuted), style.Padding(12, 0))
		})
	})
	ui.For(projects, func(p project) string { return p.id }, func(p project) {
		scope := live(a, func() string {
			if b := s.bindings[p.id]; b.Tracker == tr.Tracker {
				return b.Scope
			}
			return ""
		})
		open := s.picker(tr.Tracker, p.id)
		divided(func() {
			ui.Row().Style(style.Wrap(true), style.GapX(16), style.GapY(8), style.Padding(12, 0), style.Align(style.Center)).Children(func() {
				ui.Column().Style(style.Grow(1), style.Basis(140), style.MinWidth(0), style.Gap(4)).Children(func() {
					ui.Text(p.title).Style(textBody, style.SingleLine(true))
					ui.Text("The "+tr.DisplayName+" "+tr.ScopeNoun+" its issues come from.").Style(textSmall, style.TextColor(style.Palette.TextMuted))
				})
				ui.Row().Style(style.Gap(4), style.Align(style.Center), style.Shrink(0)).Children(func() {
					anchor := chooserButton(func() string {
						if sc := scope(); sc != "" {
							return scopeLabel(tr, sc)
						}
						return "Not bound"
					}, open.Get).Disabled(live(a, func() bool { return s.bindBusy[p.id] })).
						Style(style.Width(scaled(settingsDropdownWidth)), style.MaxWidth(style.Percent(100))).
						Children(func() {
							ui.Text(func() string {
								if sc := scope(); sc != "" {
									return scopeLabel(tr, sc)
								}
								return "Not bound"
							}).Style(textControl, style.SingleLine(true), style.Grow(1), style.MinWidth(0))
							dropdownArrow()
						}).
						OnClick(func() { open.Set(!open.Peek()) })
					a.scopePicker(e, tr, p.id, anchor, open)
					ui.Show(func() bool { return scope() != "" }, func() {
						iconButton(iconX, "Unbind").OnClick(a.do(func() { a.bindProject(e, p.id, tr.Tracker, "") }))
					})
				})
			})
		})
	})
}

func (a *App) scopePicker(e *Env, tr issueConn, projectID string, anchor ui.Element, open *ui.Signal[bool]) {
	choicePanel(anchor, open, 260, ui.Placement{Align: style.End, Offset: 4}, "No "+tr.ScopeNoun+"s are reachable.", func() []choice {
		var out []choice
		for _, scope := range tr.Scopes {
			out = append(out, choice{key: "sc-" + scope.Key, label: scope.Key + " · " + scope.Name, pick: a.do(func() {
				open.Set(false)
				a.bindProject(e, projectID, tr.Tracker, scope.Key)
			})})
		}
		return out
	})
}

func scopeLabel(tr issueConn, scope string) string {
	for i := range tr.Scopes {
		if tr.Scopes[i].Key == scope {
			return tr.Scopes[i].Key + " · " + tr.Scopes[i].Name
		}
	}
	return scope
}
