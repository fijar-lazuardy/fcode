package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

type permissionMode struct {
	label, description string
	icon               *ui.SVG
}

var permissionModes = map[string]permissionMode{
	state.Supervised:      {"Supervised", "Ask before commands and file changes.", iconLock},
	state.AutoAcceptEdits: {"Auto-accept edits", "Approve edits, ask before other actions.", iconPencil},
	state.Auto:            {"Auto", "The provider approves routine actions and asks about others.", iconShieldCheck},
	state.FullAccess:      {"Full access", "Run commands and edits without asking.", iconShieldOff},
}

// permission describes mode, by its own name when this client is too old to know it.
func permission(mode string) permissionMode {
	if m, ok := permissionModes[mode]; ok {
		return m
	}
	return permissionMode{label: mode, icon: iconLock}
}

// modeChange is a thread's mode on its way to the server. Until the thread's
// stream has it the composer keeps showing the mode in force: a stricter one
// shown early would be a promise nobody keeps yet.
type modeChange struct {
	acked    bool
	sequence int           // the stream has the change from here on
	waiting  []func(error) // messages held until the server answers
}

// changeMode sends one mode command; the controls stay off until it is through.
func (a *App) changeMode(e *Env, threadID, typ, field, value, failed string) {
	key := e.ID() + "/" + threadID
	ch := &modeChange{}
	a.modeChanges[key] = ch
	a.sendErr = ""
	cmd := map[string]any{"type": typ, "commandId": session.NewID(), "threadId": threadID, field: value}
	later(a, func(ctx context.Context) (json.RawMessage, error) {
		return e.backend.Dispatch(ctx, cmd)
	}, func(raw json.RawMessage, err error) {
		if err != nil {
			delete(a.modeChanges, key)
			if a.page == pageThread && a.draftKey(e) == key {
				a.sendErr = failed + friendly(err)
			} else {
				a.toast = failed + friendly(err)
			}
			err = errors.New("the thread's mode did not change. " + friendly(err))
		} else {
			var res struct {
				Sequence int `json:"sequence"`
			}
			_ = json.Unmarshal(raw, &res)
			ch.acked, ch.sequence = true, res.Sequence
		}
		for _, fn := range ch.waiting {
			fn(err)
		}
	})
}

// afterModeChange runs fn once the server has answered the thread's mode
// change, or right away without one. Each request is handled on its own there,
// so a message sent alongside the change could start under the old mode.
func (a *App) afterModeChange(key string, fn func(error)) {
	if ch := a.modeChanges[key]; ch != nil && !ch.acked {
		ch.waiting = append(ch.waiting, fn)
		return
	}
	fn(nil)
}

// changingMode reports a mode change the open thread does not show yet.
// Called with e.mu held.
func (a *App) changingMode(e *Env, th *state.Thread) bool {
	key := a.draftKey(e)
	ch := a.modeChanges[key]
	if ch != nil && ch.acked && th != nil && th.Sequence >= ch.sequence {
		delete(a.modeChanges, key)
		return false
	}
	return ch != nil
}

// currentModes are the modes in force on the open thread, or those a new
// thread will start in, with the provider they apply to. ok is false while the
// server has not said. Called with e.mu held.
func (a *App) currentModes(e *Env, th *state.Thread) (modes state.Modes, p state.Provider, ok bool) {
	if a.page == pageNewThread {
		model, _ := a.currentModel(e, nil)
		p, _ = e.config.Provider(model.InstanceID)
		modes.RuntimeMode = e.config.NewThreadRuntimeMode(a.modes[a.draftKey(e)].RuntimeMode, a.projectID, p)
		modes.InteractionMode = state.BuildMode
		if a.modes[a.draftKey(e)].InteractionMode == state.PlanMode && p.OffersPlanMode() {
			modes.InteractionMode = state.PlanMode
		}
		return modes, p, true
	}
	if th == nil || !th.HasSnapshot || th.Info.RuntimeMode == "" {
		return modes, p, false
	}
	// The server's model, not one just picked: its provider enforces the mode.
	var model state.ModelSelection
	_ = json.Unmarshal(th.Info.ModelSelection, &model)
	p, _ = e.config.Provider(model.InstanceID)
	return state.Modes{RuntimeMode: p.EffectiveRuntimeMode(th.Info.RuntimeMode), InteractionMode: th.Info.InteractionMode}, p, true
}

// setPermission is called with e.mu held.
func (a *App) setPermission(e *Env, th *state.Thread, mode string) {
	if a.page == pageNewThread {
		key := a.draftKey(e)
		pick := a.modes[key]
		pick.RuntimeMode = mode
		a.modes[key] = pick
		return
	}
	if mode != th.Info.RuntimeMode {
		a.changeMode(e, th.ID, "thread.runtime-mode.set", "runtimeMode", mode, "Permissions not changed: ")
	}
}

// permissionButton shows the mode in force and opens the menu that changes it.
// Called with e.mu held.
func (a *App) permissionButton(e *Env, th *state.Thread) {
	modes, p, ok := a.currentModes(e, th)
	if !ok {
		return
	}
	current := permission(modes.RuntimeMode)
	busy := a.changingMode(e, th)
	fg := s.Palette.TextMuted
	if modes.RuntimeMode == state.FullAccess {
		fg = s.Palette.Warning
	}
	enabled := e.conn.Kind == session.Ready && !busy && !a.sending
	label := "Permissions: " + current.label
	b := ui.ButtonBase().Label(label).Tooltip(label).Expanded(a.permissions).Disabled(!enabled).
		Style(s.Padding(5, 8), s.Radius(8), s.Gap(6), s.Align(s.Center))
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if b.Hovered() || a.permissions {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(s.Palette.SurfacePressed)
	}
	b.Children(func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if busy {
			ui.Spinner().Style(s.Width(14), s.Height(14))
		} else {
			ui.Icon(current.icon).Style(s.FontSize(15), s.TextColor(fg))
		}
		ui.Text(current.label).Style(s.TextColor(fg), s.NoWrap(true))
	})
	// TODO(mygo 1.0): this handler changes a.permissions, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	b.OnClick(func() {
		a.permissions = !a.permissions
	})
	if !enabled {
		a.permissions = false
	}
	a.permissionMenu(e, th, b, modes.RuntimeMode, p)
}

// permissionMenu is called with e.mu held.
func (a *App) permissionMenu(e *Env, th *state.Thread, anchor ui.Element, current string, p state.Provider) {
	stops := th != nil && th.RuntimeModeChangeStopsTurn()
	// TODO(mygo 1.0): ui.PopoverBase takes a signal in 1.0, not a pointer: keep a.permissions in a *ui.Signal and pass it
	ui.PopoverBase(anchor, &a.permissions, func(panel ui.Element) {
		// TODO(mygo 1.0): .Clip is an attribute now: put s.Overflow(s.Clip) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Margin is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
		panel.Margin(6, 0, 0, 0).Width(320).Padding(8).Radius(12).Background(s.Palette.Background).Border(1, s.Palette.Border).Shadow(0, 12, 32, 0, s.RGBA(0, 0, 0, 0.3)).Clip()
		ui.Column().Style(s.Gap(2)).Children(func() {
			for _, mode := range p.RuntimeModes() {
				m, denied := permission(mode), !e.config.Policy.Allows(mode)
				off := denied || stops
				description := m.description
				if denied {
					description = policyLimit(e.config.Policy)
				}
				fg := s.Palette.TextMuted
				if mode == state.FullAccess {
					fg = s.Palette.Warning
				}
				r := menuRow("permission-"+mode, m.label).Description(description).Disabled(off)
				r.Children(func() {
					ui.Icon(m.icon).Style(s.FontSize(16), s.TextColor(fg))
					ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
						ui.Text(m.label)
						ui.Text(description).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					})
					if mode == current {
						ui.Icon(iconCheck).Style(s.FontSize(14))
					}
				})
				// TODO(mygo 1.0): this handler changes a.permissions, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				r.OnClick(func() {
					a.permissions = false
					a.setPermission(e, th, mode)
				})
			}
			note := "Applies from the next turn, to queued messages too."
			switch {
			case stops:
				note = "Changing this now would end the running turn. Wait for it, or stop it first."
			case th == nil:
				note = "Applies to this thread only."
			}
			ui.Text(note).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(8, 8, 4, 8), s.Margin(4, 0, 0, 0), s.BorderColor(s.Palette.Border), s.BorderWidth(1, 0, 0, 0))
		})
	})
}

func policyLimit(p *state.ManagedPolicy) string {
	return p.Organization + " limits threads to " + permission(p.Limits.MaxRuntimeMode).label + "."
}

// modeNote says where the modes the composer shows are not what runs right
// now. Called with e.mu held.
func (a *App) modeNote(e *Env, th *state.Thread) {
	if th == nil {
		return
	}
	modes, p, ok := a.currentModes(e, th)
	if !ok {
		return
	}
	note := ""
	if turn := th.TurnModes(); turn != nil {
		if was := p.EffectiveRuntimeMode(turn.RuntimeMode); was != modes.RuntimeMode {
			note = "The running turn keeps " + permission(was).label + ". " + permission(modes.RuntimeMode).label + " starts with the next turn. "
		}
		switch {
		case turn.InteractionMode == modes.InteractionMode:
		case turn.InteractionMode == state.PlanMode:
			note += "The running turn stays in plan mode."
		default:
			note += "The running turn is not in plan mode. The next one is."
		}
	}
	// The server checks the mode it stores, not the one the provider falls back to.
	if !e.config.Policy.Allows(th.Info.RuntimeMode) {
		note = policyLimit(e.config.Policy) + " Change this thread's permissions to continue."
	}
	if note != "" {
		ui.Text(strings.TrimSpace(note)).Style(s.FontSize(12), s.TextColor(s.Palette.Warning))
	}
}
