package app

import (
	"context"
	"encoding/json"

	"runtime"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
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
func (a *App) modelButton(e *Env, th *state.Thread) {
	current, ok := a.currentModel(e, th)
	if !ok {
		return // no model known yet: nothing honest to show
	}
	p, m, _ := e.config.Model(current)
	b := ui.ButtonBase().Label("Model").Style(s.Padding(5, 8), s.Radius(8), s.Gap(6), s.Align(s.Center), s.Shrink(1))
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if b.Hovered() || a.picker.open {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(s.Palette.SurfacePressed)
	}
	b.Children(func() {
		providerIcon(p.Driver, p.Name(), 15)
		ui.Text(m.DisplayName()).Style(s.FontWeight(s.Bold), s.SingleLine(true))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if d := m.Reasoning(); d != nil {
			ui.Text(choiceLabel(d, current.Effort(m))).Style(s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.MinWidth(12), s.Shrink(100))
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if current.Fast(m) {
			ui.Icon(iconZap).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		}
	})
	// TODO(mygo 1.0): this handler changes a.picker.open, a.picker.provider, a.picker.query, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	b.OnClick(func() {
		a.picker.open = !a.picker.open
		if a.picker.open {
			a.picker.provider, a.picker.query = current.InstanceID, ""
		}
	})
	a.modelPopover(e, b, current)
}

func shortcutPrefix() string {
	if runtime.GOOS == "darwin" {
		return "⌘"
	}
	return "Ctrl+"
}

// modelPopover is called with e.mu held.
func (a *App) modelPopover(e *Env, anchor ui.Element, current state.ModelSelection) {
	c := ui.Current()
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

	// TODO(mygo 1.0): ui.PopoverBase takes a signal in 1.0, not a pointer: keep a.picker.open in a *ui.Signal and pass it
	ui.PopoverBase(anchor, &a.picker.open, func(panel ui.Element) {
		// TODO(mygo 1.0): .MaxWidth is an attribute now: put s.MaxWidth(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Clip is an attribute now: put s.Overflow(s.Clip) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Margin is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
		panel.Margin(6, 0, 0, 0).Radius(12).Background(s.Palette.Background).Border(1, s.Palette.Border).Shadow(0, 12, 32, 0, s.RGBA(0, 0, 0, 0.3)).Clip().MaxWidth(fitWindow(720))
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for i := 0; i < len(models) && i < 9; i++ {
			m := models[i]
			// TODO(mygo 1.0): c.OnWindowShortcut is gone: ui.Shortcut(mods, key, fn), for as long as the component is shown
			c.OnWindowShortcut(ui.Cmd, ui.Key1+ui.Key(i), func() { pick(m) })
		}
		ui.Column().Children(func() {
			ui.Row().Children(func() {
				ui.Column().Style(s.Gap(4), s.Padding(8), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 1, 0, 0)).Children(func() {
					// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					for _, p := range providers {
						r := ui.ButtonBase().Key("provider-"+p.InstanceID).Label(p.Name()).Tooltip(p.Name()).Style(s.Width(36), s.Height(36), s.Radius(8), s.Align(s.Center), s.Justify(s.Center))
						// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
						if p.InstanceID == shown && a.picker.query == "" || r.Hovered() {
							// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
							r.Background(s.Palette.SurfaceHover)
						}
						r.Children(func() { providerIcon(p.Driver, p.Name(), 18) })
						// TODO(mygo 1.0): this handler changes a.picker.provider, a.picker.query, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
						r.OnClick(func() {
							a.picker.provider, a.picker.query = p.InstanceID, ""
							a.picker.search.Focus()
						})
					}
				})
				ui.Column().Style(s.Width(300), s.MinWidth(0), s.Shrink(1), s.Gap(6), s.Padding(8)).Children(func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(4, 8), s.BorderColor(s.Palette.Accent), s.BorderWidth(0, 0, 1, 0)).Children(func() {
						ui.Icon(iconSearch).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
						// TODO(mygo 1.0): ui.TextInputBase takes a signal in 1.0, not a pointer: keep a.picker.query in a *ui.Signal and pass it
						// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
						ui.TextInputBase(&a.picker.query).Placeholder("Search models…").Key("model-search").Label("Search models").AutoFocus().Bind(&a.picker.search).Style(s.Grow(1))
					})
					ui.ScrollView().Style(s.MaxHeight(320)).Children(func() {
						ui.Column().Style(s.Gap(2)).Children(func() {
							// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
							if len(models) == 0 {
								ui.Text("No models match.").Style(s.TextColor(s.Palette.TextMuted), s.Padding(8))
							}
							for i, m := range models {
								a.modelRow(m, i, current).OnClick(func() {
									pick(m)
								})
							}
						})
					})
				})
				ui.Column().Style(s.Width(190), s.Gap(2), s.Padding(8), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 0, 1)).Children(func() {
					ui.Row().Style(s.Padding(6, 8), s.Gap(8)).Children(func() {
						ui.Text("Reasoning").Style(s.TextColor(s.Palette.TextMuted))
						ui.Spacer()
						ui.Text(cm.DisplayName()).Style(s.TextColor(s.Palette.TextMuted), s.FontSize(12), s.SingleLine(true))
					})
					d := cm.Reasoning()
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if !known || d == nil {
						ui.Text("This model has no reasoning levels.").Style(s.TextColor(s.Palette.TextMuted), s.Padding(6, 8))
					} else {
						effort := current.Effort(cm)
						for _, o := range d.Options {
							r := menuRow("effort-"+o.ID, o.Label)
							r.Children(func() {
								ui.Text(o.Label).Style(s.NoWrap(true))
								ui.Spacer()
								if o.IsDefault {
									ui.Text("Default").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
								}
								if o.ID == effort {
									ui.Icon(iconCheck).Style(s.FontSize(14))
								}
							})
							// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
							if r.Clicked() && o.ID != effort {
								a.setModel(e, current.WithOption(d.ID, o.ID))
							}
						}
					}
					// Additional select options like contextWindow
					for _, opt := range cm.SelectOptions() {
						a.selectOptionSection(e, opt, current)
					}
				})
			})
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if fd := cm.Boolean("fastMode"); known && fd != nil {
				ui.Row().Style(s.Padding(8), s.BorderColor(s.Palette.Border), s.BorderWidth(1, 0, 0, 0)).Children(func() {
					speed := 0
					if current.Fast(cm) {
						speed = 1
					}
					// TODO(mygo 1.0): segmented no longer takes a context: give the key to the element it makes with .Key
					// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
					if segmented(&speed, "Standard", "Fast").Label("Speed").Changed() {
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
func menuRow(key, label string) ui.Element {
	r := ui.ButtonBase().Key(key).Label(label).Style(s.Padding(6, 8), s.Radius(8), s.Gap(8), s.Align(s.Center))
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if r.Hovered() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		r.Background(s.Palette.SurfaceHover)
	}
	return r
}

// textMenuRow is a menuRow that shows only its label.
func textMenuRow(key, label string) ui.Element {
	r := menuRow(key, label)
	r.Children(func() { ui.Text(label).Style(s.SingleLine(true), s.Grow(1)) })
	return r
}

// selectOptionSection renders a select option like contextWindow.
func (a *App) selectOptionSection(e *Env, opt state.OptionDescriptor, current state.ModelSelection) {
	ui.Row().Style(s.Padding(6, 8), s.Gap(8), s.Margin(8, 0, 0, 0), s.BorderColor(s.Palette.Border), s.BorderWidth(1, 0, 0, 0)).Children(func() {
		ui.Text(opt.Label).Style(s.TextColor(s.Palette.TextMuted))
	})
	selected := ""
	if v, ok := current.Option(opt.ID).(string); ok && v != "" {
		selected = v
	} else {
		selected = opt.Default()
	}
	for _, o := range opt.Options {
		r := menuRow(opt.ID+"-"+o.ID, o.Label)
		r.Children(func() {
			ui.Text(o.Label).Style(s.NoWrap(true))
			ui.Spacer()
			if o.IsDefault {
				ui.Text("Default").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			}
			if o.ID == selected {
				ui.Icon(iconCheck).Style(s.FontSize(14))
			}
		})
		// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
		if r.Clicked() && o.ID != selected {
			a.setModel(e, current.WithOption(opt.ID, o.ID))
		}
	}
}

func (a *App) modelRow(m pickerModel, i int, current state.ModelSelection) ui.Element {
	name := firstNonEmpty(m.model.Name, m.model.Slug)
	r := menuRow("model-"+m.provider.InstanceID+"/"+m.model.Slug, name)
	r.Children(func() {
		providerIcon(m.provider.Driver, m.provider.Name(), 16)
		ui.Text(name).Style(s.SingleLine(true), s.Shrink(1))
		if m.provider.InstanceID == current.InstanceID && m.model.Slug == current.Model {
			ui.Icon(iconCheck).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
		}
		ui.Spacer()
		if i < 9 {
			ui.Textf("%s%d", shortcutPrefix(), i+1).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Padding(1, 6), s.Radius(4), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
		}
	})
	return r
}
