package app

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

type pickerState struct {
	open     *ui.Signal[bool]
	provider string // instance id shown in the list, or favoritesTab
	query    *ui.Signal[string]
	older    bool // the provider's older models are shown too
}

// favoritesTab stands for the starred models in place of a provider. It is not
// a valid instance id.
const favoritesTab = "*favorites"

type pickerProvider struct{ instance, driver, name string }

type pickerModel struct {
	provider   pickerProvider
	slug, name string
	legacy     bool // an older model that is not starred
	index      int
}

// usableProviders are those the threads of a project can run on, or of the
// whole server for "", with the models to choose from.
func usableProviders(cfg *state.Config, projectID string) []state.Provider {
	out := slices.DeleteFunc(cfg.ProvidersFor(projectID), func(p state.Provider) bool { return !p.Usable() })
	for i := range out {
		out[i].Models = cfg.OfferedModels(out[i])
	}
	return out
}

// pickerModels lists the shown provider's models, or every provider's
// models matching the search.
func pickerModels(providers []state.Provider, shown, query string) []pickerModel {
	query = strings.ToLower(strings.TrimSpace(query))
	var out []pickerModel
	for _, p := range providers {
		if query == "" && p.InstanceID != shown {
			continue
		}
		for _, m := range p.Models {
			if query == "" || strings.Contains(strings.ToLower(m.Name+" "+m.Slug+" "+p.Name()), query) {
				out = append(out, pickerModel{pickerProvider{p.InstanceID, p.Driver, p.Name()}, m.Slug, firstNonEmpty(m.Name, m.Slug), m.IsLegacy, len(out)})
			}
		}
	}
	return out
}

// favoriteModels lists the starred models of providers, in the picker's order.
func favoriteModels(providers []state.Provider, favorites []state.ModelFavorite) []pickerModel {
	var out []pickerModel
	for _, p := range providers {
		for _, m := range pickerModels([]state.Provider{p}, p.InstanceID, "") {
			if slices.Contains(favorites, state.ModelFavorite{Provider: p.InstanceID, Model: m.slug}) {
				m.index = len(out)
				out = append(out, m)
			}
		}
	}
	return out
}

// olderLast moves the older models behind the others, starred ones aside, and
// counts them.
func olderLast(models []pickerModel, favorites []state.ModelFavorite) ([]pickerModel, int) {
	var now, older []pickerModel
	for _, m := range models {
		m.legacy = m.legacy && !slices.Contains(favorites, state.ModelFavorite{Provider: m.provider.instance, Model: m.slug})
		if m.legacy {
			older = append(older, m)
		} else {
			now = append(now, m)
		}
	}
	if len(now) == 0 {
		return models, 0 // nothing to fold them behind
	}
	out := append(now, older...)
	for i := range out {
		out[i].index = i
	}
	return out, len(older)
}

// setFavorite stars a model or takes its star away. The server applies the
// change of this one model, so that it does not undo another client's.
func (a *App) setFavorite(e *Env, m state.ModelFavorite, on bool) {
	change := map[string]any{"provider": m.Provider, "model": m.Model, "favorite": on}
	later(a, func(ctx context.Context) (json.RawMessage, error) {
		return e.backend.Call(ctx, "server.updateSettings", map[string]any{"patch": map[string]any{"setModelFavorites": []any{change}}})
	}, func(_ json.RawMessage, err error) {
		if err != nil {
			a.toast = "Favorite models not changed: " + friendly(err)
		}
	})
}

func choiceLabel(d *state.OptionDescriptor, id string) string {
	for _, o := range d.Options {
		if o.ID == id {
			return o.Label
		}
	}
	return id
}

// setModel picks the composer's model, and the thread's on the server.
func (a *App) setModel(e *Env, sel state.ModelSelection) {
	key := a.draftKey(e)
	a.models[key] = sel
	if a.page != pageThread {
		return
	}
	a.modelSeqs[key] = 0
	id := session.NewID()
	a.modelCommands[key] = id
	cmd := map[string]any{"type": "thread.model-selection.set", "commandId": id, "threadId": a.threadID, "modelSelection": sel}
	later(a, func(ctx context.Context) (json.RawMessage, error) {
		return e.backend.Dispatch(ctx, cmd)
	}, func(raw json.RawMessage, err error) {
		if err != nil {
			a.sendErr = "Model not changed: " + friendly(err)
		}
		if a.modelCommands[key] != id {
			return // a newer pick is on its way
		}
		if err != nil {
			delete(a.models, key)
			return
		}
		var res struct {
			Sequence int `json:"sequence"`
		}
		_ = json.Unmarshal(raw, &res)
		a.modelSeqs[key] = res.Sequence
	})
}

// panelLook is that of the composer's menus.
var panelLook = s.Of(s.Radius(12), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
	s.Shadow(s.BoxShadow{Y: 12, Blur: 32, Color: s.RGBA(0, 0, 0, 0.3)}), s.Overflow(s.Clip))

// pageModel is currentModel with its provider and model. Called with e.mu held.
func (a *App) pageModel(e *Env) (state.ModelSelection, state.Provider, state.Model) {
	sel, _ := a.currentModel(e, a.loaded(e))
	p, m, _ := e.config.Model(sel)
	return sel, p, m
}

// openPicker opens the model picker at the starred models, or at the provider
// in use while there are none.
func (a *App) openPicker(e *Env) {
	e.lock()
	a.picker.provider = a.composerInstance(e)
	if len(favoriteModels(usableProviders(&e.config, a.pageProjectKey(e)), e.config.Favorites)) > 0 {
		a.picker.provider = favoritesTab
	}
	_, _, m := a.pageModel(e)
	a.picker.older = m.IsLegacy // or the model in use would be out of sight
	e.unlock()
	a.picker.query.Set("")
	a.picker.open.Set(true)
}

func (a *App) modelButton(e *Env) {
	// While no model is known there is nothing honest to show.
	ui.Show(live(a, func() bool { _, ok := a.currentModel(e, a.loaded(e)); return ok }), func() {
		b := ui.ButtonBase().Label("Model").
			Style(s.Padding(5, 8), s.Radius(8), s.Gap(6), s.Align(s.Center), s.Shrink(1), lit(a.picker.open.Get, s.Palette.SurfacePressed, s.Palette.SurfacePressed)).
			Children(func() {
				ui.DynamicOn(live(a, func() pickerProvider {
					_, p, _ := a.pageModel(e)
					return pickerProvider{p.InstanceID, p.Driver, p.Name()}
				}), func(p pickerProvider) { providerIcon(p.driver, p.name, 15) })
				ui.Text(live(a, func() string { _, _, m := a.pageModel(e); return m.DisplayName() })).Style(s.FontWeight(s.Bold), s.SingleLine(true))
				effort := live(a, func() string {
					sel, _, m := a.pageModel(e)
					if d := m.Reasoning(); d != nil {
						return choiceLabel(d, sel.Effort(m))
					}
					return ""
				})
				ui.Show(func() bool { return effort() != "" }, func() {
					ui.Text(effort).Style(s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.MinWidth(12), s.Shrink(100))
				})
				ui.Show(live(a, func() bool { sel, _, m := a.pageModel(e); return sel.Fast(m) }), func() {
					ui.Icon(iconZap).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
				})
			}).
			OnClick(a.do(func() {
				if a.picker.open.Peek() {
					a.picker.open.Set(false)
					return
				}
				a.openPicker(e)
			}))
		a.modelPopover(e, b)
	})
}

func shortcutPrefix() string {
	if runtime.GOOS == "darwin" {
		return "⌘"
	}
	return "Ctrl+"
}

func (a *App) modelPopover(e *Env, anchor ui.Element) {
	width := fitWindow(720)
	ui.PopoverBase(anchor, a.picker.open, func(panel ui.Element) {
		providers := live(a, func() []pickerProvider {
			var out []pickerProvider
			for _, p := range usableProviders(&e.config, a.pageProjectKey(e)) {
				out = append(out, pickerProvider{p.InstanceID, p.Driver, p.Name()})
			}
			return out
		})
		shown := live(a, func() string {
			list := providers()
			if a.picker.provider != favoritesTab && len(list) > 0 && !slices.ContainsFunc(list, func(p pickerProvider) bool { return p.instance == a.picker.provider }) {
				return list[0].instance
			}
			return a.picker.provider
		})
		// list is what the picker offers, and how many older models it could add.
		list := func() ([]pickerModel, int) {
			usable, query := usableProviders(&e.config, a.pageProjectKey(e)), strings.TrimSpace(a.picker.query.Get())
			switch {
			case query != "":
				return pickerModels(usable, "", query), 0
			case shown() == favoritesTab:
				return favoriteModels(usable, e.config.Favorites), 0
			}
			all, older := olderLast(pickerModels(usable, shown(), ""), e.config.Favorites)
			if !a.picker.older {
				all = all[:len(all)-older]
			}
			return all, older
		}
		models := ui.NewMemoFunc(live(a, func() []pickerModel { m, _ := list(); return m }), slices.Equal)
		older := live(a, func() int { _, n := list(); return n })
		current := live(a, func() [2]string {
			sel, _ := a.currentModel(e, a.loaded(e))
			return [2]string{sel.InstanceID, sel.Model}
		})
		pick := func(m pickerModel) {
			if current() != [2]string{m.provider.instance, m.slug} {
				a.setModel(e, state.ModelSelection{InstanceID: m.provider.instance, Model: m.slug})
			}
		}
		for i := range 9 {
			ui.Shortcut(ui.Cmd, ui.Key1+ui.Key(i), a.do(func() {
				if list := models.Peek(); i < len(list) {
					pick(list[i])
				}
			}))
		}

		panel.Style(panelLook, s.MaxWidth(width))
		ui.Column().Children(func() {
			ui.Row().Style(s.Align(s.Stretch)).Children(func() {
				var search ui.Element
				ui.Column().Style(s.Gap(4), s.Padding(8), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 1, 0, 0)).Children(func() {
					tab := func(id, name string, icon func()) {
						on := func() bool { return shown() == id && a.picker.query.Get() == "" }
						ui.ButtonBase().Label(name).Tooltip(name).
							Style(s.Width(36), s.Height(36), s.Radius(8), s.Align(s.Center), s.Justify(s.Center), lit(on, s.Palette.SurfaceHover, s.Palette.SurfaceHover)).
							Children(icon).
							OnClick(a.do(func() {
								a.picker.provider = id
								a.picker.query.Set("")
								search.Focus()
							}))
					}
					tab(favoritesTab, "Favorites", func() { ui.Icon(iconStar).Style(s.FontSize(17), s.TextColor(s.Palette.TextMuted)) })
					ui.For(providers, func(p pickerProvider) string { return p.instance }, func(p pickerProvider) {
						tab(p.instance, p.name, func() { providerIcon(p.driver, p.name, 18) })
					})
				})
				ui.Column().Style(s.Width(300), s.MinWidth(0), s.Shrink(1), s.Gap(6), s.Padding(8)).Children(func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(4, 8), s.BorderColor(s.Palette.Accent), s.BorderWidth(0, 0, 1, 0)).Children(func() {
						ui.Icon(iconSearch).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
						search = ui.TextInputBase(a.picker.query).Placeholder("Search models…").Label("Search models").AutoFocus().Style(caret, s.Grow(1))
					})
					ui.ScrollView().Style(s.MaxHeight(320)).Children(func() {
						ui.Column().Style(s.Gap(2)).Children(func() {
							ui.Show(func() bool { return len(models.Get()) == 0 }, func() {
								ui.Text(func() string {
									if shown() == favoritesTab && a.picker.query.Get() == "" {
										return "No favorites yet. Star a model to keep it here."
									}
									return "No models match."
								}).Style(s.TextColor(s.Palette.TextMuted), s.Padding(8))
							})
							ui.For(models, func(m pickerModel) string { return m.provider.instance + "/" + m.slug }, func(m pickerModel) {
								ui.Row().Style(s.Gap(2), s.Align(s.Center)).Children(func() {
									modelRow(m, func() bool { return current() == [2]string{m.provider.instance, m.slug} }).
										Style(s.Grow(1), s.MinWidth(0)).
										OnClick(a.do(func() { pick(m) }))
									a.favoriteButton(e, m)
								})
							})
							ui.Show(func() bool { return older() > 0 }, func() {
								label := live(a, func() string {
									if a.picker.older {
										return "Show less"
									}
									return "Show more"
								})
								ui.ButtonBase().Label(label).
									Style(s.Padding(6, 8), s.Radius(8), s.TextColor(s.Palette.TextMuted), s.Hover(s.Background(s.Palette.SurfaceHover))).
									Children(func() { ui.Text(label).Style(s.FontSize(12)) }).
									OnClick(a.do(func() { a.picker.older = !a.picker.older }))
							})
						})
					})
				})
				ui.Column().Style(s.Width(190), s.Gap(2), s.Padding(8), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 0, 1)).Children(func() { a.modelOptions(e) })
			})
			ui.Show(live(a, func() bool { _, _, m := a.pageModel(e); return m.Boolean(fastMode) != nil }), func() {
				ui.Row().Style(s.Padding(8), s.BorderColor(s.Palette.Border), s.BorderWidth(1, 0, 0, 0)).Children(func() { a.speedPicker(e) })
			})
		})
	}, ui.Placement{Align: s.End, Offset: 6})
}

func (a *App) favoriteButton(e *Env, m pickerModel) {
	id := state.ModelFavorite{Provider: m.provider.instance, Model: m.slug}
	starred := live(a, func() bool { return slices.Contains(e.config.Favorites, id) })
	label := func() string {
		if starred() {
			return "Remove " + m.name + " from favorites"
		}
		return "Add " + m.name + " to favorites"
	}
	ui.ButtonBase().Label(label).Tooltip(label).
		Style(s.Padding(6), s.Radius(8), s.Hover(s.Background(s.Palette.SurfaceHover))).
		Children(func() {
			ui.Show(starred, func() {
				ui.Icon(iconStarFilled).Style(s.FontSize(14), s.TextColor(s.Palette.Warning))
			}, func() {
				ui.Icon(iconStar).Style(s.FontSize(14), s.TextColor(pal.subtle))
			})
		}).
		OnClick(a.do(func() { a.setFavorite(e, id, !starred()) }))
}

// fastMode is the id of the setting that trades cost for speed.
const fastMode = "fastMode"

func (a *App) speedPicker(e *Env) {
	speed := ui.NewSignal(0)
	ui.Watch(live(a, func() bool { sel, _, m := a.pageModel(e); return sel.Fast(m) }), func(fast, _ bool) {
		if fast {
			speed.Set(1)
		} else {
			speed.Set(0)
		}
	})
	segmented(speed, "Standard", "Fast").Label("Speed").OnChange(a.do(func() { a.setOption(e, fastMode, speed.Peek() == 1) }))
}

// setOption picks a setting of the model in use.
func (a *App) setOption(e *Env, id string, value any) {
	e.lock()
	sel, _ := a.currentModel(e, a.loaded(e))
	e.unlock()
	a.setModel(e, sel.WithOption(id, value))
}

// modelOptions lists the settings of the model in use: its reasoning, then
// other selects like contextWindow.
func (a *App) modelOptions(e *Env) {
	ui.Row().Style(s.Padding(6, 8), s.Gap(8)).Children(func() {
		ui.Text("Reasoning").Style(s.TextColor(s.Palette.TextMuted))
		ui.Spacer()
		ui.Text(live(a, func() string { _, _, m := a.pageModel(e); return m.DisplayName() })).
			Style(s.TextColor(s.Palette.TextMuted), s.FontSize(12), s.SingleLine(true))
	})
	ui.DynamicOn(live(a, func() string {
		if _, _, m := a.pageModel(e); m.Reasoning() != nil {
			return m.Reasoning().ID
		}
		return ""
	}), func(id string) {
		if id == "" {
			ui.Text("This model has no reasoning levels.").Style(s.TextColor(s.Palette.TextMuted), s.Padding(6, 8))
			return
		}
		a.optionRows(e, id)
	})
	type section struct{ id, label string }
	ui.For(live(a, func() []section {
		_, _, m := a.pageModel(e)
		var out []section
		for _, d := range m.SelectOptions() {
			out = append(out, section{d.ID, d.Label})
		}
		return out
	}), func(o section) string { return o.id }, func(o section) {
		ui.Column().Style(s.Gap(2)).Children(func() {
			ui.Row().Style(s.Padding(6, 8), s.Gap(8), s.Margin(8, 0, 0, 0), s.BorderColor(s.Palette.Border), s.BorderWidth(1, 0, 0, 0)).Children(func() {
				ui.Text(o.label).Style(s.TextColor(s.Palette.TextMuted))
			})
			a.optionRows(e, o.id)
		})
	})
}

// optionRows lists the choices of the current model's select setting id.
func (a *App) optionRows(e *Env, id string) {
	// setting is the setting's descriptor and the choice in effect.
	setting := func() (d state.OptionDescriptor, chosen string) {
		sel, _, m := a.pageModel(e)
		all := m.SelectOptions()
		if r := m.Reasoning(); r != nil {
			all = append(all, *r)
		}
		if i := slices.IndexFunc(all, func(d state.OptionDescriptor) bool { return d.ID == id }); i >= 0 {
			d = all[i]
		}
		chosen, _ = sel.Option(id).(string)
		return d, firstNonEmpty(chosen, d.Default())
	}
	chosen := live(a, func() string { _, c := setting(); return c })
	ui.For(live(a, func() []state.OptionChoice { d, _ := setting(); return slices.Clone(d.Options) }),
		func(o state.OptionChoice) string { return o.ID },
		func(o state.OptionChoice) {
			menuRow(id+"-"+o.ID, o.Label).Children(func() {
				ui.Text(o.Label).Style(s.NoWrap(true))
				ui.Spacer()
				if o.IsDefault {
					ui.Text("Default").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				}
				ui.Show(func() bool { return chosen() == o.ID }, func() { ui.Icon(iconCheck).Style(s.FontSize(14)) })
			}).OnClick(a.do(func() {
				if chosen() != o.ID {
					a.setOption(e, id, o.ID)
				}
			}))
		})
}

// menuRow is an empty row; the caller draws its content.
func menuRow(key, label string) ui.Element {
	return ui.ButtonBase().Key(key).Label(label).
		Style(s.Padding(6, 8), s.Radius(8), s.Gap(8), s.Align(s.Center), s.Hover(s.Background(s.Palette.SurfaceHover)))
}

// textMenuRow is a menuRow that shows only its label.
func textMenuRow(key, label string) ui.Element {
	r := menuRow(key, label)
	r.Children(func() { ui.Text(label).Style(s.SingleLine(true), s.Grow(1)) })
	return r
}

func modelRow(m pickerModel, current func() bool) ui.Element {
	return menuRow("model-"+m.provider.instance+"/"+m.slug, m.name).Children(func() {
		providerIcon(m.provider.driver, m.provider.name, 16)
		ui.Text(m.name).Style(s.SingleLine(true), s.Shrink(1))
		ui.Show(current, func() { ui.Icon(iconCheck).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted)) })
		ui.Spacer()
		if m.index < 9 {
			ui.Text(fmt.Sprintf("%s%d", shortcutPrefix(), m.index+1)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Padding(1, 6), s.Radius(4), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
		}
	})
}
