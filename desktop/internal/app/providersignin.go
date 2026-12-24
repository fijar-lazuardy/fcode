package app

import (
	"context"
	"encoding/json"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

const subscribeProviderAuthRPC = "provider.auth.subscribe"

// authState is a sign-in the server runs, as this client sees it
// (ProviderAuthState in packages/contracts/src/providerSetup.ts).
type authState struct {
	Phase       string           `json:"phase"`
	FlowID      string           `json:"flowId"`
	URL         string           `json:"authorizationUrl"`
	Message     string           `json:"message"`
	Methods     []authMethod     `json:"methods"`
	Interaction *authInteraction `json:"interaction"`
}

type authMethod struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type authInteraction struct {
	Type            string `json:"type"` // browser, deviceCode, credentials or terminal
	ID              string `json:"id"`
	URL             string `json:"url"`
	UserCode        string `json:"userCode"`
	RequiresConsent bool   `json:"requiresConsent"`
	AcceptsCallback bool   `json:"acceptsCallback"`
	Fields          []struct {
		Name   string `json:"name"`
		Label  string `json:"label"`
		Secret bool   `json:"secret"`
	} `json:"fields"`
}

func (s authState) active() bool {
	return s.Phase == "starting" || s.Phase == "waiting" || s.Phase == "verifying"
}

// providerSignIn follows the sign-in of the provider whose details are open.
type providerSignIn struct {
	e      *Env
	key    string
	id     string
	sub    subscription
	loaded bool // with state, under e's lock
	state  authState

	method *ui.Signal[string]
	busy   bool
	err    string
	drafts map[string]*ui.Signal[string] // by interaction and field
}

func (p *providerSignIn) draft(name string) *ui.Signal[string] {
	if p.drafts[name] == nil {
		p.drafts[name] = ui.NewSignal("")
	}
	return p.drafts[name]
}

// syncProviderSignIn listens to the sign-in of the open provider only.
func (a *App) syncProviderSignIn() {
	f := &a.settings.providers
	var e *Env
	var id string
	if a.page == pageSettings && a.settings.page == providersPage {
		env, instance, _ := strings.Cut(f.open, "/")
		if e, id = a.env(env), instance; e != nil {
			i := a.instance(e, id)
			if !i.Enabled || !i.Status.Installed || !i.Status.Setup.CanAuthenticate {
				e = nil
			}
		}
	}
	if f.signIn != nil {
		if e == f.signIn.e && f.signIn.key == f.open {
			return
		}
		f.signIn.sub.Close()
		f.signIn = nil
	}
	if e == nil {
		return
	}
	p := &providerSignIn{e: e, key: f.open, id: id, method: ui.NewSignal(""), drafts: map[string]*ui.Signal[string]{}}
	f.signIn = p
	p.sub = e.backend.Subscribe(subscribeProviderAuthRPC,
		func() any { return map[string]any{"instanceId": id} },
		func(v json.RawMessage) error {
			var now authState
			if err := json.Unmarshal(v, &now); err != nil {
				return err
			}
			e.mu.Lock()
			p.state, p.loaded = now, true
			e.mu.Unlock()
			e.redraw()
			return nil
		})
}

// signInCall sends a step of the sign-in. How it goes on comes on the subscription.
func (a *App) signInCall(p *providerSignIn, step string, payload map[string]any, done func()) {
	if p.busy {
		return
	}
	p.busy, p.err = true, ""
	payload["instanceId"] = p.id
	later(a, func(ctx context.Context) (json.RawMessage, error) {
		return p.e.backend.Call(ctx, "provider.auth."+step, payload)
	}, func(_ json.RawMessage, err error) {
		p.busy = false
		if err != nil {
			p.err = friendly(err)
		} else if done != nil {
			done()
		}
	})
}

func webURL(url string) bool {
	return strings.HasPrefix(url, "https://") || strings.HasPrefix(url, "http://")
}

func (a *App) providerSignInView(e *Env, id string) {
	key := providerKey(e, id)
	current := live(a, func() *providerSignIn {
		if p := a.settings.providers.signIn; p != nil && p.key == key && p.loaded {
			return p
		}
		return nil
	})
	ui.DynamicOn(current, func(p *providerSignIn) {
		if p == nil {
			return
		}
		small := func(value func() string, color s.Color) {
			ui.Show(func() bool { return value() != "" }, func() {
				ui.Text(value).Style(s.FontSize(12), s.TextColor(color))
			})
		}
		off := live(a, func() bool { return p.busy })
		active := live(a, func() bool { return p.state.active() })
		ui.Column().Style(s.Gap(8), s.Padding(4, 0)).Children(func() {
			ui.Show(active, func() { a.signInSteps(p, off) }, func() { a.signInStart(p, off, key) })
			small(live(a, func() string {
				if p.state.Phase == "failed" {
					return p.state.Message
				}
				return ""
			}), s.Palette.Danger)
			small(live(a, func() string { return p.err }), s.Palette.Danger)
		})
	})
}

func (a *App) signInStart(p *providerSignIn, off func() bool, key string) {
	get := func() state.Instance { return p.e.config.Instance(p.id) }
	signedIn := live(a, func() bool { return get().Status.Auth.Status == "authenticated" })
	name := live(a, func() string { return instanceName(get()) })
	methods := live(a, func() []string {
		out := []string{""}
		for _, m := range p.state.Methods {
			out = append(out, m.ID)
		}
		return out
	})
	ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Show(func() bool { return len(methods()) > 2 }, func() {
			ui.SelectNamed(p.method, methods, func(id string) string {
				return live(a, func() string {
					for _, m := range p.state.Methods {
						if m.ID == id && id != "" {
							return m.Name
						}
					}
					return "Usual way"
				})()
			}).Label("Way to sign in").Disabled(off)
		})
		label := func() string {
			if signedIn() {
				return "Change account"
			}
			return "Sign in"
		}
		ui.Button(label).Label(func() string { return label() + ": " + name() }).Disabled(off).OnClick(a.do(func() {
			payload := map[string]any{}
			if m := p.method.Peek(); m != "" {
				payload["methodId"] = m
			}
			a.signInCall(p, "start", payload, nil)
		}))
		canLeave := live(a, func() bool {
			i := get()
			return i.Status.Auth.Status == "authenticated" && (i.Status.Auth.CanLogout == nil || *i.Status.Auth.CanLogout)
		})
		ui.Show(canLeave, func() {
			ui.Button("Sign out…").Label(func() string { return "Sign out: " + name() }).Disabled(off).
				OnClick(a.do(func() { a.settings.providers.confirm = confirmSignOut + key }))
		})
	})
	stops := live(a, func() bool { return p.e.workingWith(p.id) > 0 })
	ui.Show(stops, func() {
		ui.Text("Signing in stops the threads working with it now.").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	})
	a.providerConfirm(confirmSignOut+key, func() string {
		return "Sign out of " + name() + " on " + p.e.Label() + "? Threads working with this account stop. What they wrote stays."
	}, "Sign out", "Stay signed in", off, func() { a.signInCall(p, "logout", map[string]any{}, nil) })
}

func (a *App) signInSteps(p *providerSignIn, off func() bool) {
	muted := s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	// What is asked changes only along with these.
	type step struct{ phase, flow, typ, id, url string }
	now := live(a, func() step {
		st := step{phase: p.state.Phase, flow: p.state.FlowID, url: p.state.URL}
		if i := p.state.Interaction; i != nil {
			st.typ, st.id, st.url = i.Type, i.ID, firstNonEmpty(i.URL, st.url)
		}
		return st
	})
	ui.DynamicOn(now, func(st step) {
		ask := ui.Untrack(live(a, func() authInteraction {
			if i := p.state.Interaction; i != nil {
				return *i
			}
			return authInteraction{}
		}))
		respond := func(response map[string]any, done func()) {
			a.signInCall(p, "respond", map[string]any{"flowId": st.flow, "interactionId": st.id, "response": response}, done)
		}
		cancel := func() {
			if st.flow != "" {
				ui.Button("Cancel sign-in").Disabled(off).OnClick(a.do(func() { a.signInCall(p, "cancel", map[string]any{"flowId": st.flow}, nil) }))
			}
		}
		field := func(name, label string, secret bool, submit func()) *ui.Signal[string] {
			text := p.draft(st.id + "/" + name)
			ui.Text(label).Style(muted)
			ui.TextInput(text).Password(secret).OnSubmit(submit).Label(label).Disabled(off)
			return text
		}
		if st.typ == "" || st.typ == "terminal" {
			ui.Text(live(a, func() string {
				if st.typ == "terminal" {
					return "This way of signing in needs a terminal, which this app has not. Sign in on " + p.e.Label() + " itself."
				}
				return firstNonEmpty(p.state.Message, "Signing in…")
			}))
			ui.Row().Children(cancel)
			return
		}

		link := webURL(st.url)
		if ask.UserCode != "" {
			ui.Text("Enter this code on the sign-in page:").Style(muted)
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(ask.UserCode).Selectable().Style(s.Font("monospace"), s.FontSize(16), s.FontWeight(600))
				iconButton(iconFile, "Copy code").OnClick(func() { copyText(ask.UserCode) })
			})
		} else if link {
			ui.Text("Finish signing in on the page this opens.").Style(muted)
		}
		if link {
			ui.Row().Style(s.Wrap(true), s.Gap(8)).Children(func() {
				// The server waits for a yes before some pages count.
				agreed := func(then func()) {
					if ask.RequiresConsent {
						respond(map[string]any{"type": "browser", "action": "accept"}, then)
					} else {
						then()
					}
				}
				window := ui.Current()
				ui.PrimaryButton("Open sign-in page").Disabled(off).OnClick(a.do(func() { agreed(func() { window.OpenURL(st.url) }) }))
				ui.Button("Copy link").Disabled(off).OnClick(a.do(func() {
					copyText(st.url)
					agreed(func() {})
				}))
				cancel()
			})
		}
		// The page ends at an address of the server's machine, which this one
		// cannot open; the server takes the address instead.
		if ask.AcceptsCallback {
			var address *ui.Signal[string]
			send := a.do(func() {
				if t := strings.TrimSpace(address.Peek()); t != "" {
					a.signInCall(p, "complete", map[string]any{"flowId": st.flow, "callbackUrl": t}, func() { address.Set("") })
				}
			})
			address = field("address", "If the last page does not load, paste its address here:", false, send)
			ui.Row().Children(func() {
				ui.Button("Continue").Disabled(func() bool { return off() || strings.TrimSpace(address.Get()) == "" }).OnClick(send)
			})
		}
		if len(ask.Fields) > 0 {
			values := map[string]*ui.Signal[string]{}
			send := a.do(func() {
				out := map[string]any{}
				for name, text := range values {
					out[name] = strings.TrimSpace(text.Peek())
				}
				respond(map[string]any{"type": "credentials", "values": out}, func() {
					for _, text := range values {
						text.Set("")
					}
				})
			})
			for _, f := range ask.Fields {
				values[f.Name] = field(f.Name, f.Label, f.Secret, send)
			}
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Button("Continue").Disabled(off).OnClick(send)
				if !link {
					cancel()
				}
			})
		}
	})
}
