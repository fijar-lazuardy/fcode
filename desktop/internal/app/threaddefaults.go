package app

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

const newThreadsPage = "New threads"

// Keys of the server's settings (ServerSettings in packages/contracts/src/settings.ts).
const (
	defaultModelKey = "defaultModelSelection"
	defaultModeKey  = "defaultRuntimeMode"
)

func (a *App) newThreadSettings() {
	ui.Text("What new threads start with on each server. You can still choose something else for a single thread.").
		Style(style.TextColor(style.Palette.TextMuted))
	a.eachEnv(a.envThreadDefaults)
	ui.Text("Projects with their own default permissions keep using those.").
		Style(fontSize(12), style.TextColor(style.Palette.TextMuted))
}

func (a *App) envThreadDefaults(e *Env) {
	card().Style(style.Gap(14), style.Padding(14, 16)).Children(func() {
		ui.Text(e.Label()).Style(style.FontWeight(style.Bold))
		ui.Show(live(a, func() bool { return e.conn.Kind == session.Ready }), func() {
			a.defaultModel(e)
			a.defaultPermissions(e)
		}, func() {
			ui.Text(live(a, func() string {
				return connectionStatus(e.conn) + " · These settings are on the server. They show once it is connected."
			})).Style(style.TextColor(style.Palette.TextMuted))
		})
	})
}

// modelSetting is a model the server keeps for some purpose.
type modelSetting struct {
	key, label string
	selected   func(c *state.Config) *state.ModelSelection
	offers     func(p state.Provider) bool
	automatic  string // what no choice means; empty offers none
	// automaticName is what no choice is called, "Automatic" when empty.
	automaticName string
	gone          string // what happens while the model is unavailable
	// noAutomatic withdraws the no-choice row for now; nil never does.
	noAutomatic func() bool
	hidden      func(instance, model string) bool // models not to list; nil for none
	off         func() bool
	save        func(value any)
}

func (m modelSetting) noChoice() string { return firstNonEmpty(m.automaticName, "Automatic") }

type shownModel struct {
	usable                         bool
	instance, driver, name, detail string
}

func (a *App) shownModel(e *Env, m modelSetting) func() shownModel {
	return live(a, func() shownModel {
		sel := m.selected(&e.config)
		if sel == nil {
			return shownModel{usable: true, name: m.noChoice(), detail: m.automatic}
		}
		p, model, ok := e.config.Model(*sel)
		out := shownModel{usable: ok && p.Usable(), instance: sel.InstanceID, driver: p.Driver, name: model.DisplayName(), detail: firstNonEmpty(p.Name(), sel.InstanceID)}
		if !out.usable {
			out.detail += " · Unavailable now" + m.gone + ". Choose another model."
		} else if d := model.Reasoning(); d != nil {
			out.detail += " · " + d.Label + ": " + choiceLabel(d, sel.Effort(model))
		}
		return out
	})
}

func (a *App) defaultModel(e *Env) {
	m := modelSetting{
		key: defaultModelKey, label: "Default model", off: never,
		selected:  func(c *state.Config) *state.ModelSelection { return c.DefaultModel },
		offers:    func(state.Provider) bool { return true },
		automatic: "The first available provider's own default.",
		gone:      ", but new threads still use it",
		save:      func(value any) { a.setThreadDefault(e, defaultModelKey, value, "model") },
	}
	shown := a.shownModel(e, m)
	detail := func() string { return shown().detail }
	detailColor := func() style.Color {
		if shown().usable {
			return style.Palette.TextMuted
		}
		return style.Palette.Warning
	}
	defaultRow("Model", detail, detailColor, func() { a.modelSettingButton(e, m, shown) })
}

func (a *App) modelSettingButton(e *Env, m modelSetting, shown func() shownModel) {
	open := a.settingsMenu(e, m.key)
	b := a.defaultButton(e, m.key, open, m.off, func() string { return m.label + ": " + shown().name }, func() {
		ui.DynamicOn(func() pickerProvider {
			m := shown()
			return pickerProvider{m.instance, m.driver, firstNonEmpty(m.instance, m.name)}
		}, func(p pickerProvider) {
			if p.instance == "" {
				ui.Icon(iconSparkles).Style(fontSize(15), style.TextColor(style.Palette.TextMuted))
				return
			}
			providerIcon(p.driver, p.name, 15)
		})
		ui.Text(func() string { return shown().name }).Style(style.SingleLine(true), style.MinWidth(0), style.Shrink(1))
	})
	a.modelSettingMenu(e, m, b, open)
}

func (a *App) modelSettingMenu(e *Env, setting modelSetting, anchor ui.Element, open *ui.Signal[bool]) {
	query := a.settings.modelQuery
	models := ui.NewMemoFunc(live(a, func() []pickerModel {
		var out []pickerModel
		for _, p := range usableProviders(&e.config, "") {
			if !setting.offers(p) {
				continue
			}
			out = append(out, pickerModels([]state.Provider{p}, p.InstanceID, query.Get())...)
		}
		if setting.hidden != nil {
			out = slices.DeleteFunc(out, func(m pickerModel) bool { return setting.hidden(m.provider.instance, m.slug) })
		}
		return out
	}), slices.Equal)
	current := live(a, func() [2]string {
		if sel := setting.selected(&e.config); sel != nil {
			return [2]string{sel.InstanceID, sel.Model}
		}
		return [2]string{}
	})
	pick := func(id [2]string, value any) func() {
		return a.do(func() {
			open.Set(false)
			// The same model again keeps the settings the server has for it.
			if current() != id {
				setting.save(value)
			}
		})
	}
	width := fitWindow(320)
	ui.PopoverBase(anchor, open, func(panel ui.Element) {
		panel.Style(panelLook, style.Width(width))
		ui.Column().Style(style.Gap(6), style.Padding(8)).Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Padding(4, 8), style.BorderColor(style.Palette.Accent), style.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Icon(iconSearch).Style(fontSize(14), style.TextColor(style.Palette.TextMuted))
				ui.TextInputBase(query).Placeholder("Search models…").Label("Search models").AutoFocus().Style(caret, style.Grow(1))
			})
			ui.ScrollView().Style(style.MaxHeight(320)).Children(func() {
				ui.Column().Style(style.Gap(2)).Children(func() {
					ui.Show(func() bool { return query.Get() == "" }, func() {
						if setting.automatic == "" || setting.noAutomatic != nil && setting.noAutomatic() {
							return
						}
						defaultModelRow("", setting.noChoice(), "", func() { ui.Icon(iconSparkles).Style(fontSize(16), style.TextColor(style.Palette.TextMuted)) },
							func() bool { return current() == [2]string{} }).OnClick(pick([2]string{}, nil))
					}, func() {
						ui.Show(func() bool { return len(models.Get()) == 0 }, func() {
							ui.Text("No models match.").Style(style.TextColor(style.Palette.TextMuted), style.Padding(8))
						})
					})
					ui.For(models, func(m pickerModel) string { return m.provider.instance + "/" + m.slug }, func(m pickerModel) {
						id := [2]string{m.provider.instance, m.slug}
						defaultModelRow(id[0]+"/"+id[1], m.name, m.provider.name, func() { providerIcon(m.provider.driver, m.provider.name, 16) }, func() bool { return current() == id }).
							OnClick(pick(id, state.ModelSelection{InstanceID: id[0], Model: id[1]}))
					})
				})
			})
		})
	}, ui.Placement{Align: style.End, Offset: 6})
}

func defaultModelRow(key, name, provider string, icon func(), chosen func() bool) ui.Element {
	return menuRow("default-model-"+key, name).Description(provider).Children(func() {
		icon()
		ui.Text(name).Style(style.SingleLine(true), style.MinWidth(0), style.Shrink(1))
		ui.Spacer()
		if provider != "" {
			ui.Text(provider).Style(fontSize(12), style.TextColor(style.Palette.TextMuted), style.NoWrap(true))
		}
		ui.Show(chosen, func() { ui.Icon(iconCheck).Style(fontSize(14)) })
	})
}

func (a *App) defaultPermissions(e *Env) {
	mode := live(a, func() string { return e.config.NewThreadRuntimeMode("", "", state.Provider{}) })
	open := a.settingsMenu(e, defaultModeKey)
	muted := func() style.Color { return style.Palette.TextMuted }
	defaultRow("Permissions", func() string { return permission(mode()).description }, muted, func() {
		fg := style.TextColor(func() style.Color { return permissionColor(mode()) })
		b := a.defaultButton(e, defaultModeKey, open, never, func() string { return "Default permissions: " + permission(mode()).label }, func() {
			ui.Icon(func() *ui.SVG { return permission(mode()).icon }).Style(fontSize(15), fg)
			ui.Text(func() string { return permission(mode()).label }).Style(style.SingleLine(true), style.MinWidth(0), style.Shrink(1))
		})
		width := fitWindow(320)
		ui.PopoverBase(b, open, func(panel ui.Element) {
			panel.Style(panelLook, style.Width(width))
			ui.Column().Style(style.Gap(2), style.Padding(8)).Children(func() {
				for _, m := range state.RuntimeModes {
					a.permissionRow(e, m, never, func() bool { return mode() == m }).OnClick(a.do(func() {
						open.Set(false)
						if mode() != m {
							a.setThreadDefault(e, defaultModeKey, m, "permissions")
						}
					}))
				}
			})
		}, ui.Placement{Align: style.End, Offset: 6})
	})
}

func defaultRow(title string, detail func() string, detailColor func() style.Color, control func()) {
	ui.Row().Style(style.Wrap(true), style.Gap(12), style.GapY(6), style.Align(style.Center)).Children(func() {
		ui.Column().Style(style.Grow(1), style.Basis(160), style.MinWidth(0), style.Gap(2)).Children(func() {
			ui.Text(title)
			ui.Text(detail).Style(fontSize(12), style.TextColor(detailColor))
		})
		control()
	})
}

// defaultButton shows the server's value and opens the menu that changes it.
// It stays off while a pick is on its way, so that picks reach the server in
// the order they were made.
func (a *App) defaultButton(e *Env, key string, open *ui.Signal[bool], off func() bool, label func() string, value func()) ui.Element {
	saving := live(a, func() bool { return e.saving[key] })
	return ui.ButtonBase().Label(label).Disabled(func() bool { return saving() || off() }).
		Style(style.Padding(6, 10), style.Radius(8), style.Gap(6), style.Align(style.Center), style.MinWidth(0), style.MaxWidth(280), style.Shrink(1),
			style.BorderWidth(1), style.BorderColor(style.Palette.Border), lit(open.Get, style.Palette.SurfacePressed, style.Palette.SurfaceHover)).
		Children(func() {
			value()
			ui.Show(saving, func() {
				ui.Spinner().Style(style.Width(14), style.Height(14))
			}, func() {
				ui.Icon(iconChevron).Style(fontSize(14), style.TextColor(style.Palette.TextMuted))
			})
		}).
		OnClick(a.do(func() {
			a.settings.modelQuery.Set("")
			open.Set(!open.Peek())
		}))
}

// settingsMenu says whether the menu for a setting of e is open.
func (a *App) settingsMenu(e *Env, key string) *ui.Signal[bool] {
	key = e.ID() + "/" + key
	if a.settings.menus[key] == nil {
		a.settings.menus[key] = ui.NewSignal(false)
	}
	return a.settings.menus[key]
}

func (a *App) setThreadDefault(e *Env, key string, value any, what string) {
	a.settings.err = ""
	a.changeSettings(e, key, map[string]any{key: value}, func(err error) {
		if err == nil {
			return
		}
		failed := "Default " + what + " for " + e.Label() + " not changed: " + friendly(err)
		if a.page == pageSettings && a.settings.page == newThreadsPage {
			a.settings.err = failed
		} else {
			a.toast = failed
		}
	})
}

// changeSettings sends a change of the server's settings (ServerSettingsPatch
// in packages/contracts/src/settings.ts). Pages show what the config has, so a
// failure leaves nothing to undo. While a change of key is on its way,
// another one is not sent.
func (a *App) changeSettings(e *Env, key string, patch map[string]any, done func(error)) {
	a.updateSettings(e, key, map[string]any{"patch": patch}, done)
}

func (a *App) updateSettings(e *Env, key string, payload map[string]any, done func(error)) {
	if e.saving[key] {
		return
	}
	e.saving[key] = true
	e.lock()
	seq := e.config.SettingsSeq
	e.unlock()
	later(a, func(ctx context.Context) (json.RawMessage, error) {
		return e.backend.Call(ctx, "server.updateSettings", payload)
	}, func(raw json.RawMessage, err error) {
		delete(e.saving, key)
		if err == nil {
			// The stream may bring this only later.
			e.lock()
			e.config.ApplySettings(raw, seq)
			e.unlock()
		}
		done(err)
	})
}
