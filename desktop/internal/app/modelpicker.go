package app

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

type pickerState struct {
	open     bool
	provider string // instance id shown in the list
	query    string
	search   ui.Handle
}

type pickerModel struct {
	provider state.Provider
	model    state.Model
}

func (m pickerModel) selection() state.ModelSelection {
	return state.ModelSelection{InstanceID: m.provider.InstanceID, Model: m.model.Slug}
}

func usableProviders(cfg *state.Config) []state.Provider {
	var out []state.Provider
	for _, p := range cfg.Providers {
		if p.Usable() {
			out = append(out, p)
		}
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
				out = append(out, pickerModel{p, m})
			}
		}
	}
	return out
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

// modelButton is called with e.mu held.
func (a *App) modelButton(c *ui.Context, e *Env, th *state.Thread) {
	t := c.Theme()
	current, ok := a.currentModel(e, th)
	if !ok {
		return // no model known yet: nothing honest to show
	}
	p, m, _ := e.config.Model(current)
	b := ui.ButtonBase(c).Label("Model").Padding(5, 8).Radius(8).Gap(6).AlignItems(ui.Center).Shrink(1)
	if b.Hovered() || a.picker.open {
		b.Background(t.SurfacePressed)
	}
	b.Children(func() {
		providerIcon(c, p.Driver, p.Name(), 15)
		ui.Text(c, m.DisplayName()).Bold().SingleLine()
		if d := m.Reasoning(); d != nil {
			ui.Text(c, choiceLabel(d, current.Effort(m))).TextColor(t.TextMuted).SingleLine().MinWidth(12).Shrink(100)
		}
		if current.Fast(m) {
			ui.Icon(c, iconZap).FontSize(13).TextColor(t.TextMuted)
		}
	})
	if b.Clicked() {
		a.picker.open = !a.picker.open
		if a.picker.open {
			a.picker.provider, a.picker.query = current.InstanceID, ""
		}
	}
	a.modelPopover(c, e, b, current)
}

func shortcutPrefix() string {
	if runtime.GOOS == "darwin" {
		return "⌘"
	}
	return "Ctrl+"
}

// modelPopover is called with e.mu held.
func (a *App) modelPopover(c *ui.Context, e *Env, anchor ui.Element, current state.ModelSelection) {
	t := c.Theme()
	providers := usableProviders(&e.config)
	shown := a.picker.provider
	if !slicesContainsProvider(providers, shown) && len(providers) > 0 {
		shown = providers[0].InstanceID
	}
	models := pickerModels(providers, shown, a.picker.query)
	_, cm, known := e.config.Model(current)
	pick := func(m pickerModel) {
		if sel := m.selection(); !sel.Same(state.ModelSelection{InstanceID: current.InstanceID, Model: current.Model}) {
			a.setModel(e, sel)
		}
	}

	ui.PopoverBase(c, anchor, &a.picker.open, func(panel ui.Element) {
		panel.Margin(6, 0, 0, 0).Radius(12).Background(t.Background).Border(1, t.Border).Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, 0.3)).Clip().MaxWidth(fitWindow(c, 720))
		for i := 0; i < len(models) && i < 9; i++ {
			m := models[i]
			c.OnWindowShortcut(ui.Cmd, ui.Key1+ui.Key(i), func() { pick(m) })
		}
		ui.Column(c).Children(func() {
			ui.Row(c).Children(func() {
				ui.Column(c).Gap(4).Padding(8).BorderWidth(0, 1, 0, 0).BorderColor(t.Border).Children(func() {
					for _, p := range providers {
						r := ui.ButtonBase(c.Key("provider-"+p.InstanceID)).Label(p.Name()).Tooltip(p.Name()).Size(36, 36).Radius(8).Center()
						if p.InstanceID == shown && a.picker.query == "" || r.Hovered() {
							r.Background(t.SurfaceHover)
						}
						r.Children(func() { providerIcon(c, p.Driver, p.Name(), 18) })
						if r.Clicked() {
							a.picker.provider, a.picker.query = p.InstanceID, ""
							a.picker.search.Focus()
						}
					}
				})
				ui.Column(c).Width(300).MinWidth(0).Shrink(1).Gap(6).Padding(8).Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(4, 8).BorderWidth(0, 0, 1, 0).BorderColor(t.Accent).Children(func() {
						ui.Icon(c, iconSearch).FontSize(14).TextColor(t.TextMuted)
						ui.TextInputBase(c.Key("model-search"), &a.picker.query).Placeholder("Search models…").Label("Search models").AutoFocus().Bind(&a.picker.search).Grow(1)
					})
					ui.Scroll(c).MaxHeight(320).Children(func() {
						ui.Column(c).Gap(2).Children(func() {
							if len(models) == 0 {
								ui.Text(c, "No models match.").TextColor(t.TextMuted).Padding(8)
							}
							for i, m := range models {
								if a.modelRow(c, m, i, current).Clicked() {
									pick(m)
								}
							}
						})
					})
				})
				ui.Column(c).Width(190).Gap(2).Padding(8).BorderWidth(0, 0, 0, 1).BorderColor(t.Border).Children(func() {
					ui.Row(c).Padding(6, 8).Gap(8).Children(func() {
						ui.Text(c, "Reasoning").TextColor(t.TextMuted)
						ui.Spacer(c)
						ui.Text(c, cm.DisplayName()).TextColor(t.TextMuted).FontSize(12).SingleLine()
					})
					d := cm.Reasoning()
					if !known || d == nil {
						ui.Text(c, "This model has no reasoning levels.").Wrap().TextColor(t.TextMuted).Padding(6, 8)
					} else {
						effort := current.Effort(cm)
						for _, o := range d.Options {
							r := menuRow(c, "effort-"+o.ID, o.Label)
							r.Children(func() {
								ui.Text(c, o.Label).NoWrap()
								ui.Spacer(c)
								if o.IsDefault {
									ui.Text(c, "Default").FontSize(12).TextColor(t.TextMuted)
								}
								if o.ID == effort {
									ui.Icon(c, iconCheck).FontSize(14)
								}
							})
							if r.Clicked() && o.ID != effort {
								a.setModel(e, current.WithOption(d.ID, o.ID))
							}
						}
					}
					// Additional select options like contextWindow
					for _, opt := range cm.SelectOptions() {
						a.selectOptionSection(c, e, opt, current)
					}
				})
			})
			if fd := cm.Boolean("fastMode"); known && fd != nil {
				ui.Row(c).Padding(8).BorderWidth(1, 0, 0, 0).BorderColor(t.Border).Children(func() {
					speed := 0
					if current.Fast(cm) {
						speed = 1
					}
					if segmented(c.Key("speed"), &speed, "Standard", "Fast").Label("Speed").Changed() {
						a.setModel(e, current.WithOption(fd.ID, speed == 1))
					}
				})
			}
		})
	})
}

func slicesContainsProvider(ps []state.Provider, id string) bool {
	for _, p := range ps {
		if p.InstanceID == id {
			return true
		}
	}
	return false
}

// menuRow is an empty row; the caller draws its content.
func menuRow(c *ui.Context, key, label string) ui.Element {
	r := ui.ButtonBase(c.Key(key)).Label(label).Padding(6, 8).Radius(8).Gap(8).AlignItems(ui.Center)
	if r.Hovered() {
		r.Background(c.Theme().SurfaceHover)
	}
	return r
}

// textMenuRow is a menuRow that shows only its label.
func textMenuRow(c *ui.Context, key, label string) ui.Element {
	r := menuRow(c, key, label)
	r.Children(func() { ui.Text(c, label).SingleLine().Grow(1) })
	return r
}

// selectOptionSection renders a select option like contextWindow.
func (a *App) selectOptionSection(c *ui.Context, e *Env, opt state.OptionDescriptor, current state.ModelSelection) {
	t := c.Theme()
	ui.Row(c).Padding(6, 8).Gap(8).Margin(8, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(t.Border).Children(func() {
		ui.Text(c, opt.Label).TextColor(t.TextMuted)
	})
	selected := ""
	if v, ok := current.Option(opt.ID).(string); ok && v != "" {
		selected = v
	} else {
		selected = opt.Default()
	}
	for _, o := range opt.Options {
		r := menuRow(c, opt.ID+"-"+o.ID, o.Label)
		r.Children(func() {
			ui.Text(c, o.Label).NoWrap()
			ui.Spacer(c)
			if o.IsDefault {
				ui.Text(c, "Default").FontSize(12).TextColor(t.TextMuted)
			}
			if o.ID == selected {
				ui.Icon(c, iconCheck).FontSize(14)
			}
		})
		if r.Clicked() && o.ID != selected {
			a.setModel(e, current.WithOption(opt.ID, o.ID))
		}
	}
}

func (a *App) modelRow(c *ui.Context, m pickerModel, i int, current state.ModelSelection) ui.Element {
	t := c.Theme()
	name := firstNonEmpty(m.model.Name, m.model.Slug)
	r := menuRow(c, "model-"+m.provider.InstanceID+"/"+m.model.Slug, name)
	r.Children(func() {
		providerIcon(c, m.provider.Driver, m.provider.Name(), 16)
		ui.Text(c, name).SingleLine().Shrink(1)
		if m.provider.InstanceID == current.InstanceID && m.model.Slug == current.Model {
			ui.Icon(c, iconCheck).FontSize(14).TextColor(t.TextMuted)
		}
		ui.Spacer(c)
		if i < 9 {
			ui.Text(c, fmt.Sprintf("%s%d", shortcutPrefix(), i+1)).FontSize(11).TextColor(t.TextMuted).Padding(1, 6).Radius(4).Border(1, t.Border)
		}
	})
	return r
}
