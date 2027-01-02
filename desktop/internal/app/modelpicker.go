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

	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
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
			a.fail("Favorite models not changed: " + friendly(err))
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

func (a *App) modelButton(e *Env, narrow func() bool) {
	// While no model is known there is nothing honest to show.
	ui.Show(live(a, func() bool { _, ok := a.currentModel(e, a.loaded(e)); return ok }), func() {
		effort := live(a, func() string {
			sel, _, m := a.pageModel(e)
			if d := m.Reasoning(); d != nil {
				return choiceLabel(d, sel.Effort(m))
			}
			return ""
		})
		fast := live(a, func() bool { sel, _, m := a.pageModel(e); return sel.Fast(m) })
		tip := live(a, func() string {
			_, _, m := a.pageModel(e)
			out := m.DisplayName()
			if ef := effort(); ef != "" {
				out += " · " + ef
			}
			if fast() {
				out += " · Fast"
			}
			return out
		})
		b := chipButton("Model", a.picker.open.Get).Tooltip(tip).
			Style(s.Shrink(1), s.MinWidth(0), s.Gap(4)).
			Children(func() {
				ui.DynamicOn(live(a, func() pickerProvider {
					_, p, _ := a.pageModel(e)
					return pickerProvider{p.InstanceID, p.Driver, p.Name()}
				}), func(p pickerProvider) { providerIcon(p.driver, p.name, 16) })
				ui.Text(live(a, func() string { _, _, m := a.pageModel(e); return m.DisplayName() })).
					Style(textControl, semibold, s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
				ui.Show(func() bool { return !narrow() && effort() != "" }, func() {
					ui.Text(effort).Style(textControl, s.TextColor(s.Palette.TextMuted), s.NoWrap(true), s.NoShrink(true))
				})
				ui.Show(func() bool { return !narrow() && fast() }, func() {
					ui.Icon(iconZap).Style(iconSize(16), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				})
				ui.Icon(iconChevron).Style(iconSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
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

type pickerSection struct {
	key    string
	label  string
	models []pickerModel
}

func (a *App) modelPopover(e *Env, anchor ui.Element) {
	framedPopover(anchor, a.picker.open, 340, s.Padding(4), ui.Placement{Align: s.End, Offset: 6}, func() {
		// list builds the Favourites + per-provider sections, or filtered matches.
		list := func() ([]pickerSection, []pickerModel, int) {
			usable := usableProviders(&e.config, a.pageProjectKey(e))
			query := strings.TrimSpace(a.picker.query.Get())
			var sections []pickerSection
			var flat []pickerModel
			older := 0
			add := func(key, label string, items []pickerModel) {
				if len(items) == 0 {
					return
				}
				for i := range items {
					items[i].index = len(flat)
					flat = append(flat, items[i])
				}
				sections = append(sections, pickerSection{key: key, label: label, models: items})
			}
			if query != "" {
				for _, p := range usable {
					add(p.InstanceID, p.Name(), pickerModels([]state.Provider{p}, p.InstanceID, query))
				}
				return sections, flat, 0
			}
			favs := favoriteModels(usable, e.config.Favorites)
			add(favoritesTab, "Favourites", favs)
			for _, p := range usable {
				all, n := olderLast(pickerModels([]state.Provider{p}, p.InstanceID, ""), e.config.Favorites)
				older += n
				if !a.picker.older && n > 0 {
					all = all[:len(all)-n]
				}
				all = slices.DeleteFunc(all, func(m pickerModel) bool {
					return slices.Contains(e.config.Favorites, state.ModelFavorite{Provider: m.provider.instance, Model: m.slug})
				})
				add(p.InstanceID, p.Name(), all)
			}
			return sections, flat, older
		}
		sections := ui.NewMemoFunc(live(a, func() []pickerSection { sc, _, _ := list(); return sc }), func(x, y []pickerSection) bool {
			return slices.EqualFunc(x, y, func(a, b pickerSection) bool {
				return a.key == b.key && a.label == b.label && slices.Equal(a.models, b.models)
			})
		})
		models := ui.NewMemoFunc(live(a, func() []pickerModel { _, m, _ := list(); return m }), slices.Equal)
		older := live(a, func() int { _, _, n := list(); return n })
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

		ui.Column().Style(s.Gap(4)).Children(func() {
			ui.Column().Style(s.Padding(4, 4, 0, 4)).Children(func() {
				searchField(a.picker.query).Placeholder("Search models").Label("Search models").AutoFocus()
			})
			ui.ScrollView().Style(s.MaxHeight(320)).Children(func() {
				ui.Column().Style(s.Gap(listGap), s.Padding(4, 0)).Children(func() {
					ui.Show(func() bool { return len(models.Get()) == 0 }, func() {
						ui.Text("No models match.").Style(textSmall, s.TextColor(s.Palette.TextMuted), s.Padding(8))
					})
					ui.For(sections, func(sc pickerSection) string { return sc.key }, func(sc pickerSection) {
						ui.Column().Style(s.Gap(listGap)).Children(func() {
							ui.Text(sc.label).Style(textSmall, s.TextColor(pal.textFaint), s.Padding(8, 8, 4, 8))
							ui.For(func() []pickerModel { return sc.models }, func(m pickerModel) string { return sc.key + "/" + m.provider.instance + "/" + m.slug }, func(m pickerModel) {
								ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
									modelRow(m, func() bool { return current() == [2]string{m.provider.instance, m.slug} }).
										Style(s.Grow(1), s.MinWidth(0)).
										OnClick(a.do(func() { pick(m) }))
									a.favoriteButton(e, m)
								})
							})
						})
					})
					ui.Show(func() bool { return older() > 0 }, func() {
						label := live(a, func() string {
							if a.picker.older {
								return "Show less"
							}
							return "Show more"
						})
						listRow(label).
							Style(s.TextColor(s.Palette.TextMuted)).
							Children(func() { ui.Text(label).Style(textSmall) }).
							OnClick(a.do(func() { a.picker.older = !a.picker.older }))
					})
				})
			})
			hasBottom := live(a, func() bool {
				_, _, m := a.pageModel(e)
				return m.Reasoning() != nil || len(m.SelectOptions()) > 0 || m.Boolean(fastMode) != nil
			})
			ui.Show(hasBottom, func() {
				ui.Column().Style(s.Gap(8), s.Padding(8, 8, 4, 8), s.BorderColor(s.Palette.Border), s.BorderWidth(1, 0, 0, 0)).Children(func() {
					a.modelOptions(e)
					ui.Show(live(a, func() bool { _, _, m := a.pageModel(e); return m.Boolean(fastMode) != nil }), func() {
						ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
							ui.Text("Speed").Style(textControl, s.Grow(1))
							a.speedPicker(e)
						})
					})
				})
			})
		})
	})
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
	plainIconButton(label).
		Children(func() {
			ui.Show(starred, func() {
				ui.Icon(iconStarFilled).Style(iconSize(16), s.TextColor(s.Palette.Warning))
			}, func() {
				ui.Icon(iconStar).Style(iconSize(16), s.TextColor(pal.textFaint))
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
	joined("Speed", speed, "Standard", "Fast").OnChange(a.do(func() { a.setOption(e, fastMode, speed.Peek() == 1) }))
}

// setOption picks a setting of the model in use.
func (a *App) setOption(e *Env, id string, value any) {
	e.lock()
	sel, _ := a.currentModel(e, a.loaded(e))
	e.unlock()
	a.setModel(e, sel.WithOption(id, value))
}

// modelOptions renders dropdowns for the model's reasoning level and any other
// select options.
func (a *App) modelOptions(e *Env) {
	ui.DynamicOn(live(a, func() string {
		if _, _, m := a.pageModel(e); m.Reasoning() != nil {
			return m.Reasoning().ID
		}
		return ""
	}), func(id string) {
		if id != "" {
			a.optionDropdown(e, id, "Thinking")
		}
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
		a.optionDropdown(e, o.id, o.label)
	})
}

func (a *App) optionDropdown(e *Env, id, label string) {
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
	options := live(a, func() []string {
		d, _ := setting()
		out := make([]string, len(d.Options))
		for i, o := range d.Options {
			out[i] = o.Label
		}
		return out
	})
	chosen := live(a, func() int {
		d, c := setting()
		return max(0, slices.IndexFunc(d.Options, func(o state.OptionChoice) bool { return o.ID == c }))
	})
	ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Text(label).Style(textControl, s.Grow(1))
		dropdown(label, options, chosen, a.doIndex(func(i int) {
			e.lock()
			d, c := setting()
			e.unlock()
			if i >= 0 && i < len(d.Options) && d.Options[i].ID != c {
				a.setOption(e, id, d.Options[i].ID)
			}
		}))
	})
}

func (a *App) doIndex(fn func(int)) func(int) {
	return func(i int) {
		a.do(func() { fn(i) })()
	}
}

func modelRow(m pickerModel, current func() bool) ui.Element {
	return listRow(m.name, current).Key("model-" + m.provider.instance + "/" + m.slug).Children(func() {
		providerIcon(m.provider.driver, m.provider.name, 16)
		ui.Text(m.name).Style(textControl, s.SingleLine(true), s.Grow(1), s.MinWidth(0), s.Shrink(1))
		if m.index < 9 {
			ui.Text(fmt.Sprintf("%s%d", shortcutPrefix(), m.index+1)).Style(s.Font(monoFont), textSmall, s.TextColor(pal.textFaint), s.NoWrap(true))
		}
		checkMark(current)
	})
}
