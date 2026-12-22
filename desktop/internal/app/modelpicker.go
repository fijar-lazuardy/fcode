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

type pickerState struct {
	open     bool
	provider string // instance id shown in the list
	query    string
	search   ui.Element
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
	// PORT: modelButton waits for its port to MyGo 1.0.
}

func shortcutPrefix() string {
	if runtime.GOOS == "darwin" {
		return "⌘"
	}
	return "Ctrl+"
}

// modelPopover is called with e.mu held.
func (a *App) modelPopover(e *Env, anchor ui.Element, current state.ModelSelection) {
	// PORT: modelPopover waits for its port to MyGo 1.0.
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
	return ui.ButtonBase().Key(key).Label(label).
		Style(s.Padding(6, 8), s.Radius(8), s.Gap(8), s.Align(s.Center), s.Hover(s.Background(s.Palette.SurfaceHover)))
}

// textMenuRow is a menuRow that shows only its label.
func textMenuRow(key, label string) ui.Element {
	r := menuRow(key, label)
	r.Children(func() { ui.Text(label).Style(s.SingleLine(true), s.Grow(1)) })
	return r
}

// selectOptionSection renders a select option like contextWindow.
func (a *App) selectOptionSection(e *Env, opt state.OptionDescriptor, current state.ModelSelection) {
	// PORT: selectOptionSection waits for its port to MyGo 1.0.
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
