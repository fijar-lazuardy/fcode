package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

type envVarForm struct {
	key       string
	replacing string
	hadSecret bool
	name      *ui.Signal[string]
	value     *ui.Signal[string]
	sensitive *ui.Signal[bool]
	err       string
}

type customModelForm struct {
	key  string
	slug *ui.Signal[string]
	name *ui.Signal[string]
	err  string
}

type acpRegistryAgent struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Version      string `json:"version"`
	Description  string `json:"description"`
	Distribution string `json:"distribution"`
}

type acpRegistryBrowser struct {
	e          *Env
	query      *ui.Signal[string]
	loading    bool
	installing string
	agents     []acpRegistryAgent
	searched   bool
	err        string
}

var (
	claudeIdleCompactionOptions = []settingOption{
		{value: "default", label: "Use default"},
		{value: "onReturn", label: "When you return"},
		{value: "beforeCacheExpires", label: "Before the cache expires (beta)"},
		{value: "off", label: "Never"},
	}
	antigravityAuthMethodOptions = []settingOption{
		{value: "oauth-personal", label: "Google account"},
		{value: "oauth-business", label: "Gemini Enterprise"},
		{value: "gemini-api-key", label: "Gemini API key"},
		{value: "agent-platform", label: "Agent Platform (Vertex AI)"},
	}
	acpSourceOptions = []settingOption{
		{value: "registry", label: "ACP Registry"},
		{value: "local", label: "Local command"},
	}
)

func (a *App) providerDriverOptions(e *Env, id, driver string, stops func(string) func() string) {
	get := func() state.Instance { return e.config.Instance(id) }
	text := func(name, title, detail, placeholder string) {
		r := a.providerSetting(e, id, name, title)
		r.detail = stops(detail)
		r.fixed = func(p *state.ManagedPolicy) bool { return p.LocksInstance(driver, "config."+name) }
		r.send = func(patch map[string]any, done func(error)) {
			value := patch[r.key]
			if value == "" {
				value = nil
			}
			a.editInstance(e, id, nil, map[string]any{name: value}, done)
		}
		a.settingText(r, placeholder, 1, func(c *state.Config) string { return c.Instance(id).Setting(name) })
	}
	switch driver {
	case "codex":
		ui.Show(live(a, func() bool { return !managedCodex(get()) }), func() {
			text("shadowHomePath", "Shadow home folder", "Account-specific Codex home that keeps auth.json separate.", "~/.codex-t3/personal")
			text("launchArgs", "Launch arguments", "Additional CLI arguments passed on session start.", "Optional")
		})
	case "claudeAgent":
		text("autoCompactWindow", "Auto-compact after", "Compact after 100,000 to 1,000,000 tokens. Empty uses Claude's default.", "e.g. 300000")
		a.providerConfigChoice(e, id, driver, "idleCompaction", "Compact idle threads", "Overrides the default for idle threads over 200,000 tokens.", claudeIdleCompactionOptions, "default", "default", stops)
		text("launchArgs", "Launch arguments", "Additional CLI arguments passed on session start.", "e.g. --chrome")
	case "antigravity":
		a.providerConfigChoice(e, id, driver, "authMethod", "Sign-in method", "Google accounts use your subscription; API keys and Agent Platform bill usage.", antigravityAuthMethodOptions, "oauth-personal", "", stops)
		a.providerConfigSecret(e, id, driver, "apiKey", "API key", "Gemini or Vertex AI express key. Stored on the server.", "Optional", stops)
		text("gcpProject", "GCP project", "Required for Gemini Enterprise. Agent Platform uses it when no API key is set.", "my-project-id")
		text("gcpLocation", "GCP location", "Region for Gemini Enterprise or Agent Platform.", "us-central1")
		a.providerConfigSwitch(e, id, driver, "showUsageLimits", "Show usage limits", "Uses your Google sign-in outside Google's own app, which may break Google's terms and could get your Antigravity access suspended.", stops)
	case "opencode":
		text("serverUrl", "Server URL", "Leave empty to let the server spawn OpenCode when needed.", "http://127.0.0.1:4096")
		a.providerConfigSecret(e, id, driver, "serverPassword", "Server password", "Stored on the server.", "Optional", stops)
	case "pi":
		text("launchArgs", "Launch arguments", "Additional CLI arguments passed to pi --mode rpc on session start.", "Optional")
	case "acpRegistry":
		a.providerConfigChoice(e, id, driver, "source", "ACP source", "Use an official registry agent or a local command.", acpSourceOptions, "registry", "", stops)
		source := live(a, func() string { return firstNonEmpty(get().Setting("source"), "registry") })
		ui.DynamicOn(source, func(src string) {
			if src != "local" {
				text("agentId", "Registry agent ID", "Agent identifier from the official ACP Registry, for example devin.", "devin")
				text("commandPath", "Executable override", "Optional executable on the server for this registry agent.", "Registry default")
			} else {
				text("commandPath", "Program", "Executable command path on the server.", "Command path")
			}
		})
		text("authMethodId", "Authentication method", "Optional ACP authentication method ID.", "auto")
		a.providerPrepareAcp(e, id, driver, source)
	}
}

func (a *App) providerConfigChoice(e *Env, id, driver, name, title, detail string, options []settingOption, defaultVal, clearVal string, stops func(string) func() string) {
	r := a.providerSetting(e, id, name, title)
	if detail != "" {
		r.detail = stops(detail)
	}
	r.fixed = func(p *state.ManagedPolicy) bool { return p.LocksInstance(driver, "config."+name) }
	current := live(a, func() string { return firstNonEmpty(e.config.Instance(id).Setting(name), defaultVal) })
	label := func() string {
		if i := slices.IndexFunc(options, func(o settingOption) bool { return o.value == current() }); i >= 0 {
			return options[i].label
		}
		return current()
	}
	save := func(v string) {
		var val any = v
		if clearVal != "" && v == clearVal {
			val = nil
		}
		r.send = func(_ map[string]any, done func(error)) {
			a.editInstance(e, id, nil, map[string]any{name: val}, done)
		}
		a.saveSetting(r, nil, nil)
	}
	a.settingRow(r, func() {
		open := a.settingsMenu(r.e, r.key)
		b := a.defaultButton(r.e, r.key, open, a.settingOff(r), func() string { return title + ": " + label() }, func() {
			ui.Text(label).Style(s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
		})
		choicePanel(b, open, 280, ui.Placement{Align: s.End, Offset: 6}, "", live(a, func() []choice {
			var out []choice
			for _, o := range options {
				out = append(out, choice{key: "option-" + name + "-" + o.value, label: o.label, chosen: live(a, func() bool { return current() == o.value }), pick: a.do(func() {
					open.Set(false)
					if current() != o.value {
						save(o.value)
					}
				})})
			}
			return out
		}))
	})
}

// providerConfigSwitch is a config switch that is off unless set.
func (a *App) providerConfigSwitch(e *Env, id, driver, name, title, detail string, stops func(string) func() string) {
	r := a.providerSetting(e, id, name, title)
	r.detail = stops(detail)
	r.fixed = func(p *state.ManagedPolicy) bool { return p.LocksInstance(driver, "config."+name) }
	current := live(a, func() bool { return e.config.Instance(id).Switch(name) })
	a.settingRow(r, func() {
		a.followSwitch(current, func() string { return title }, a.settingOff(r), func(on bool, back func()) {
			var val any
			if on {
				val = true
			}
			r.send = func(_ map[string]any, done func(error)) {
				a.editInstance(e, id, nil, map[string]any{name: val}, done)
			}
			a.saveSetting(r, nil, func(error) { back() })
		})
	})
}

func (a *App) providerConfigSecret(e *Env, id, driver, name, title, detail, placeholder string, stops func(string) func() string) {
	r := a.providerSetting(e, id, name, title)
	r.wide = true
	r.detail = stops(detail)
	r.fixed = func(p *state.ManagedPolicy) bool { return p.LocksInstance(driver, "config."+name) }
	p := &a.settings.providers
	if p.secretDraft == nil {
		p.secretDraft = map[string]*ui.Signal[string]{}
	}
	draftKey := r.id()
	draft := p.secretDraft[draftKey]
	if draft == nil {
		draft = ui.NewSignal("")
		p.secretDraft[draftKey] = draft
	}
	off := a.settingOff(r)
	has := live(a, func() bool { return e.config.Instance(id).HasSecretSetting(name) })
	save := a.do(func() {
		val := strings.TrimSpace(draft.Peek())
		if val == "" {
			return
		}
		r.send = func(_ map[string]any, done func(error)) {
			a.editInstance(e, id, nil, map[string]any{name: val}, done)
		}
		a.saveSetting(r, nil, func(err error) {
			if err == nil {
				draft.Set("")
			}
		})
	})
	clearVal := a.do(func() {
		r.send = func(_ map[string]any, done func(error)) {
			a.editInstance(e, id, nil, map[string]any{name: nil}, done)
		}
		a.saveSetting(r, nil, func(err error) {
			if err == nil {
				draft.Set("")
			}
		})
	})
	a.settingRow(r, func() {
		ui.Show(has, func() {
			ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text("Saved on server").Style(textSmall, s.TextColor(s.Palette.TextMuted), s.Grow(1), s.Basis(100), s.MinWidth(0))
				normalButton("Clear…").Label("Clear " + title + "…").Disabled(off).OnClick(a.do(func() {
					e.lock()
					instance := instanceName(e.config.Instance(id))
					e.unlock()
					a.askDelete("Delete saved secret?", "The “"+title+"” saved for "+instance+" on "+e.Label()+" is deleted. This can't be undone.", "Delete", off, clearVal).
						closeWhen(func() bool { return a.unpaired(e) || !e.config.Instance(id).HasSecretSetting(name) })
				}))
			})
		})
		textField(draft).Password(true).Placeholder(placeholder).OnSubmit(save).Label(title).Disabled(off)
		ui.Show(func() bool { return strings.TrimSpace(draft.Get()) != "" }, func() {
			buttonRow(func() {
				quietButton("Cancel").Label("Cancel: " + title).Disabled(off).OnClick(a.do(func() {
					draft.Set("")
					delete(a.settings.failed, r.id())
				}))
				mainButton("Save").Label("Save: " + title).Disabled(off).OnClick(save)
			})
		})
	})
}

func (a *App) providerPrepareAcp(e *Env, id, driver string, source func() string) {
	r := a.providerSetting(e, id, "prepareAcp", "Prepare agent")
	off := a.settingOff(r)
	agentID := live(a, func() string { return strings.TrimSpace(e.config.Instance(id).Setting("agentId")) })
	busy := live(a, func() bool { return a.settings.providers.acpPrepBusy })
	msg := live(a, func() string { return a.settings.providers.acpPrepMsg })
	failed := live(a, func() string { return a.settings.providers.acpPrepErr })
	key := providerKey(e, id)
	ui.Show(func() bool { return source() != "local" && agentID() != "" }, func() {
		ui.Column().Style(s.Gap(8), s.Padding(4, 16)).Children(func() {
			buttonRow(func() {
				normalButton("Prepare agent").Disabled(func() bool { return off() || busy() }).OnClick(a.do(func() {
					target := ui.Untrack(agentID)
					if target == "" || a.settings.providers.acpPrepBusy {
						return
					}
					p := &a.settings.providers
					p.acpPrepBusy, p.acpPrepMsg, p.acpPrepErr = true, "", ""
					later(a, func(ctx context.Context) (json.RawMessage, error) {
						return e.backend.Call(ctx, "server.prepareAcpRegistryAgent", map[string]any{"agentId": target})
					}, func(raw json.RawMessage, err error) {
						p.acpPrepBusy = false
						if p.open != key {
							return
						}
						if err != nil {
							p.acpPrepErr = "Prepare failed: " + friendly(err)
							return
						}
						var res struct {
							Version      string `json:"version"`
							Distribution string `json:"distribution"`
						}
						_ = json.Unmarshal(raw, &res)
						if res.Version != "" {
							p.acpPrepMsg = fmt.Sprintf("Prepared %s v%s.", target, res.Version)
						} else {
							p.acpPrepMsg = "Prepared " + target + "."
						}
					})
				}))
				ui.Show(busy, func() { ui.Spinner() })
			})
			ui.Show(func() bool { return msg() != "" }, func() {
				ui.Text(msg).Style(textSmall, s.TextColor(s.Palette.TextMuted))
			})
			ui.Show(func() bool { return failed() != "" }, func() {
				ui.Text(failed).Role(ui.RoleAlert).Style(textSmall, s.TextColor(s.Palette.Danger))
			})
		})
	})
}

func (a *App) providerEnvVars(e *Env, id, driver string) {
	key := providerKey(e, id)
	r := a.providerSetting(e, id, "environment", "Environment variables")
	r.fixed = func(p *state.ManagedPolicy) bool { return p.LocksInstance(driver, "environment") }
	off := a.settingOff(r)
	get := func() state.Instance { return e.config.Instance(id) }
	vars := live(a, func() []state.EnvVar { return get().Vars })
	form := live(a, func() *envVarForm {
		if f := a.settings.providers.envForm; f != nil && f.key == key {
			return f
		}
		return nil
	})
	muted := s.Of(textSmall, s.TextColor(s.Palette.TextMuted))

	ui.Column().Style(s.Gap(8)).Children(func() {
		ui.Text("Environment variables").Style(textSmall, s.TextColor(s.Palette.TextMuted))
		ui.For(vars, func(v state.EnvVar) string {
			return fmt.Sprintf("%s\x00%t\x00%t\x00%s", v.Name, v.Sensitive, v.KeptSecret(), v.Value)
		}, func(v state.EnvVar) {
			isSecret := v.Sensitive || v.KeptSecret()
			summary := v.Value
			if isSecret {
				summary = "Secret · saved on server"
			} else if summary == "" {
				summary = "(empty)"
			}
			verb := "Edit"
			if isSecret {
				verb = "Replace"
			}
			ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Column().Style(s.Grow(1), s.Basis(120), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Text(v.Name).Style(s.Font(monoFont), textSmall, s.SingleLine(true))
					ui.Text(summary).Style(muted, s.SingleLine(true))
				})
				ui.Row().Style(s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					normalButton(verb).Label(verb + " " + v.Name).Disabled(off).OnClick(a.do(func() {
						val := v.Value
						if isSecret {
							val = ""
						}
						a.settings.providers.envForm = &envVarForm{
							key:       key,
							replacing: v.Name,
							hadSecret: v.KeptSecret(),
							name:      ui.NewSignal(v.Name),
							value:     ui.NewSignal(val),
							sensitive: ui.NewSignal(isSecret),
						}
					}))
					remove := a.do(func() {
						next := a.instance(e, id).WithoutEnvVar(v.Name)
						r.send = func(_ map[string]any, done func(error)) {
							a.editInstance(e, id, map[string]any{"environment": state.EnvVarsField(next)}, nil, done)
						}
						a.saveSetting(r, nil, nil)
					})
					if !v.KeptSecret() {
						iconButton(iconX, "Remove "+v.Name).Disabled(off).OnClick(remove)
						return
					}
					// A saved secret cannot be read back to add it again.
					iconButton(iconX, "Remove "+v.Name+"…").Disabled(off).OnClick(a.do(func() {
						a.askDelete("Delete saved secret?", "Delete “"+v.Name+"”? Its value saved on "+e.Label()+" is deleted. This can't be undone.", "Delete", off, remove).closeWhen(func() bool {
							return a.unpaired(e) || !slices.ContainsFunc(e.config.Instance(id).Vars, func(o state.EnvVar) bool { return o.Name == v.Name })
						})
					}))
				})
			})
		})
		ui.DynamicOn(form, func(f *envVarForm) {
			if f == nil {
				return
			}
			a.envVarFormView(e, id, r, f, off)
		})
		a.settingNotes(r)
		ui.Show(func() bool { return form() == nil }, func() {
			ui.Row().Children(func() {
				normalButton("Add variable").Disabled(off).OnClick(a.do(func() {
					a.settings.providers.envForm = &envVarForm{
						key:       key,
						name:      ui.NewSignal(""),
						value:     ui.NewSignal(""),
						sensitive: ui.NewSignal(true),
					}
				}))
			})
		})
	})
}

func (a *App) envVarFormView(e *Env, id string, r setting, f *envVarForm, off func() bool) {
	save := a.do(func() {
		name := strings.TrimSpace(f.name.Peek())
		value := f.value.Peek()
		sensitive := f.sensitive.Peek()
		if f.hadSecret && value == "" && !sensitive {
			f.err = "Enter a value when storing as plain text."
			return
		}
		keepValue := f.hadSecret && value == "" && sensitive
		next, err := a.instance(e, id).WithEnvVar(name, value, sensitive, keepValue, f.replacing)
		if err != nil {
			f.err = err.Error()
			return
		}
		f.err = ""
		r.send = func(_ map[string]any, done func(error)) {
			a.editInstance(e, id, map[string]any{"environment": state.EnvVarsField(next)}, nil, done)
		}
		a.saveSetting(r, nil, func(err error) {
			if a.settings.providers.envForm != f {
				return
			}
			if err != nil {
				f.err = "Not saved: " + friendly(err)
				return
			}
			a.settings.providers.envForm = nil
		})
	})
	placeholder := "Value"
	if f.hadSecret {
		placeholder = "Leave blank to keep saved secret"
	}
	failed := live(a, func() string { return f.err })
	ui.Column().Style(s.Gap(8), s.Padding(8), s.Radius(4), s.Background(s.Palette.SurfaceHover)).Children(func() {
		textField(f.name).Placeholder("OPENAI_API_KEY").OnSubmit(save).Label("Variable name").Disabled(off)
		ui.DynamicOn(f.sensitive.Get, func(secret bool) {
			p := "Value"
			if secret {
				p = placeholder
			}
			textField(f.value).Password(secret).Placeholder(p).OnSubmit(save).Label("Variable value").Disabled(off)
		})
		ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
			labelledToggle(f.sensitive, "Store as secret").Disabled(off)
		})
		ui.Show(func() bool { return failed() != "" }, func() {
			ui.Text(failed).Role(ui.RoleAlert).Style(textSmall, s.TextColor(s.Palette.Danger))
		})
		buttonRow(func() {
			quietButton("Cancel").OnClick(a.do(func() { a.settings.providers.envForm = nil }))
			mainButton("Save variable").Disabled(off).OnClick(save)
		})
	})
}

func (a *App) customModelSetting(e *Env, id, driver string) setting {
	r := a.providerSetting(e, id, "customModels", "Custom models")
	r.fixed = func(p *state.ManagedPolicy) bool { return p.LocksInstance(driver, "config.customModels") }
	return r
}

func (a *App) removeCustomModel(e *Env, id, driver, slug string) {
	r := a.customModelSetting(e, id, driver)
	next := a.instance(e, id).RemoveCustomModel(slug)
	r.send = func(_ map[string]any, done func(error)) {
		a.editInstance(e, id, nil, map[string]any{"customModels": next}, done)
	}
	a.saveSetting(r, nil, nil)
}

func (a *App) providerCustomModelEditor(e *Env, id, driver string) {
	key := providerKey(e, id)
	r := a.customModelSetting(e, id, driver)
	off := a.settingOff(r)
	locked := live(a, func() bool { return e.config.Policy.LocksInstance(driver, "config.customModels") })
	form := live(a, func() *customModelForm {
		if f := a.settings.providers.modelForm; f != nil && f.key == key {
			return f
		}
		return nil
	})
	a.settingNotes(r)
	ui.Show(func() bool { return !locked() }, func() {
		ui.DynamicOn(form, func(f *customModelForm) {
			if f == nil {
				ui.Row().Children(func() {
					normalButton("Add custom model").Disabled(off).OnClick(a.do(func() {
						a.settings.providers.modelForm = &customModelForm{
							key:  key,
							slug: ui.NewSignal(""),
							name: ui.NewSignal(""),
						}
					}))
				})
				return
			}
			save := a.do(func() {
				next, err := a.instance(e, id).AddCustomModel(f.slug.Peek(), f.name.Peek())
				if err != nil {
					f.err = err.Error()
					return
				}
				f.err = ""
				r.send = func(_ map[string]any, done func(error)) {
					a.editInstance(e, id, nil, map[string]any{"customModels": next}, done)
				}
				a.saveSetting(r, nil, func(err error) {
					if a.settings.providers.modelForm != f {
						return
					}
					if err != nil {
						f.err = "Not saved: " + friendly(err)
						return
					}
					a.settings.providers.modelForm = nil
				})
			})
			failed := live(a, func() string { return f.err })
			ui.Column().Style(s.Gap(8), s.Padding(8), s.Radius(4), s.Background(s.Palette.SurfaceHover)).Children(func() {
				ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
					textField(f.slug).Placeholder("e.g. gpt-5-custom").OnSubmit(save).Label("Custom model ID").Disabled(off).
						Style(s.Grow(1), s.Basis(140), s.MinWidth(0))
					textField(f.name).Placeholder("Optional display name").OnSubmit(save).Label("Custom model name").Disabled(off).
						Style(s.Grow(1), s.Basis(140), s.MinWidth(0))
				})
				ui.Show(func() bool { return failed() != "" }, func() {
					ui.Text(failed).Role(ui.RoleAlert).Style(textSmall, s.TextColor(s.Palette.Danger))
				})
				buttonRow(func() {
					quietButton("Cancel").Label("Cancel custom model").OnClick(a.do(func() { a.settings.providers.modelForm = nil }))
					mainButton("Add model").Disabled(off).OnClick(save)
				})
			})
		})
	})
}

func (a *App) openAcpBrowser(e *Env) {
	b := &acpRegistryBrowser{e: e, query: ui.NewSignal("")}
	a.settings.providers.acpBrowser = b
	a.searchAcpRegistry(b)
}

func (a *App) searchAcpRegistry(b *acpRegistryBrowser) {
	if b.loading {
		return
	}
	query := strings.TrimSpace(b.query.Peek())
	b.loading, b.err = true, ""
	later(a, func(ctx context.Context) (json.RawMessage, error) {
		return b.e.backend.Call(ctx, "server.searchAcpRegistry", map[string]any{"query": query, "limit": 40})
	}, func(raw json.RawMessage, err error) {
		b.loading, b.searched = false, true
		if a.settings.providers.acpBrowser != b {
			return
		}
		if err != nil {
			b.err = "Registry search failed: " + friendly(err)
			return
		}
		var res struct {
			Agents []acpRegistryAgent `json:"agents"`
		}
		if err := json.Unmarshal(raw, &res); err != nil {
			b.err = "Could not read registry results: " + err.Error()
			return
		}
		b.agents = res.Agents
	})
}

func (a *App) installAcpAgent(b *acpRegistryBrowser, agent acpRegistryAgent) {
	if b.installing != "" {
		return
	}
	e := b.e
	b.installing, b.err = agent.ID, ""
	later(a, func(ctx context.Context) (json.RawMessage, error) {
		return e.backend.Call(ctx, "server.prepareAcpRegistryAgent", map[string]any{"agentId": agent.ID})
	}, func(_ json.RawMessage, err error) {
		if err != nil {
			b.installing = ""
			if a.settings.providers.acpBrowser == b {
				b.err = agent.Name + " was not prepared: " + friendly(err)
			} else {
				a.fail(agent.Name + " was not prepared on " + e.Label() + ": " + friendly(err))
			}
			return
		}
		e.lock()
		id := e.config.NewInstanceID("acpRegistry", agent.ID)
		e.unlock()
		instance := map[string]any{
			"driver":      "acpRegistry",
			"enabled":     true,
			"displayName": agent.Name,
			"config": map[string]any{
				"source":  "registry",
				"agentId": agent.ID,
			},
		}
		a.changeInstance(e, id, map[string]any{"operation": "create", "instance": instance}, func(err error) {
			b.installing = ""
			here := a.page == pageSettings && a.settings.providers.acpBrowser == b
			switch {
			case err == nil && here:
				a.settings.providers.acpBrowser = nil
				a.openProvider(providerKey(e, id))
			case err != nil && here:
				b.err = agent.Name + " was not added: " + friendly(err)
			case err != nil:
				a.fail(agent.Name + " was not added to " + e.Label() + ": " + friendly(err))
			}
		})
	})
}

func (a *App) acpRegistryBrowserView(b *acpRegistryBrowser, off func() bool) {
	loading := live(a, func() bool { return b.loading })
	installing := live(a, func() string { return b.installing })
	busy := func() bool { return off() || installing() != "" }
	searchBusy := func() bool { return loading() || installing() != "" }
	agents := live(a, func() []acpRegistryAgent { return b.agents })
	searched := live(a, func() bool { return b.searched })
	failed := live(a, func() string { return b.err })
	search := a.do(func() { a.searchAcpRegistry(b) })
	muted := s.Of(textSmall, s.TextColor(s.Palette.TextMuted))

	card().Children(func() {
		ui.Column().Style(s.Gap(12), s.Padding(12, 16)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text("ACP Registry").Style(s.FontWeight(600), s.Grow(1), s.Basis(0), s.MinWidth(0))
				iconButton(iconX, "Close ACP registry").OnClick(a.do(func() { a.settings.providers.acpBrowser = nil }))
			})
			ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
				findField(b.query).Placeholder("Search ACP registry").OnSubmit(search).Label("Search ACP registry").Disabled(searchBusy).
					Style(s.Grow(1), s.Basis(140), s.MinWidth(0))
				normalButton("Search").Disabled(searchBusy).OnClick(search)
				ui.Show(loading, func() { ui.Spinner() })
			})
			ui.Show(func() bool { return failed() != "" }, func() {
				ui.Text(failed).Role(ui.RoleAlert).Style(textSmall, s.TextColor(s.Palette.Danger))
			})
			ui.Show(func() bool { return searched() && !loading() && len(agents()) == 0 && failed() == "" }, func() {
				ui.Text("No matching agents.").Style(muted)
			})
		})
		ui.For(agents, func(agent acpRegistryAgent) string { return agent.ID }, func(agent acpRegistryAgent) {
			meta := agent.ID
			if agent.Version != "" {
				meta += " · v" + agent.Version
			}
			if agent.Distribution != "" {
				meta += " · " + agent.Distribution
			}
			divided(func() {
				ui.Row().Style(s.Wrap(true), s.Gap(12), s.GapY(8), s.Padding(8, 16), s.Align(s.Center)).Children(func() {
					ui.Column().Style(s.Grow(1), s.Basis(160), s.MinWidth(0), s.Gap(4)).Children(func() {
						ui.Text(agent.Name).Style(semibold, s.SingleLine(true))
						ui.Text(meta).Style(muted, s.SingleLine(true))
						if agent.Description != "" {
							ui.Text(agent.Description).Style(muted)
						}
					})
					ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
						ui.Show(func() bool { return installing() == agent.ID }, func() { ui.Spinner() })
						normalButton("Add").Label("Add ACP agent " + agent.Name).Disabled(busy).OnClick(a.do(func() {
							a.installAcpAgent(b, agent)
						}))
					})
				})
			})
		})
	})
}
