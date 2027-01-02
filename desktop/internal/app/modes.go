package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

type permissionMode struct {
	label, description string
	icon               *ui.SVG
}

var permissionModes = map[string]permissionMode{
	state.Supervised:      {"Supervised", "Asks before commands and file changes.", iconMessage},
	state.AutoAcceptEdits: {"Edit files", "Edits files, asks before anything else.", iconPencil},
	state.Auto:            {"Auto", "The provider allows routine actions.", iconSparkles},
	state.FullAccess:      {"Full access", "Never asks.", iconShield},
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
func (a *App) changeMode(e *Env, threadID, typ, field string, value any, failed string) {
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
				a.fail(failed + friendly(err))
			}
			err = errors.New("the thread's settings did not change. " + friendly(err))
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
	ch := a.modeChanges[a.draftKey(e)]
	return ch != nil && !(ch.acked && th != nil && th.Sequence >= ch.sequence)
}

// modesOffered reports whether the user can change the modes now. Called with
// e.mu held.
func (a *App) modesOffered(e *Env) bool {
	return e.conn.Kind == session.Ready && !a.changingMode(e, a.loaded(e)) && !a.isSending(a.draftKey(e))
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
	p, _ = e.config.Provider(th.Info.ParsedModel.InstanceID)
	return state.Modes{RuntimeMode: p.EffectiveRuntimeMode(th.Info.RuntimeMode), InteractionMode: th.Info.InteractionMode}, p, true
}

func (a *App) setPermission(e *Env, mode string) {
	if a.page == pageNewThread {
		key := a.draftKey(e)
		pick := a.modes[key]
		pick.RuntimeMode = mode
		a.modes[key] = pick
		return
	}
	e.lock()
	th := a.loaded(e)
	changes := th != nil && mode != th.Info.RuntimeMode
	e.unlock()
	if changes {
		a.changeMode(e, a.threadID, "thread.runtime-mode.set", "runtimeMode", mode, "Permissions not changed: ")
	}
}

// permissionButton shows the mode in force and opens the menu that changes it.
func (a *App) permissionButton(e *Env, narrow func() bool) {
	mode := live(a, func() string { modes, _, _ := a.currentModes(e, a.loaded(e)); return modes.RuntimeMode })
	ui.Show(live(a, func() bool { _, _, ok := a.currentModes(e, a.loaded(e)); return ok }), func() {
		fg := s.TextColor(func() s.Color { return permissionColor(mode()) })
		label := func() string { return "Permissions: " + permission(mode()).label }
		b := chipButton(label, a.permissions.Get).Tooltip(label).
			Disabled(live(a, func() bool { return !a.modesOffered(e) })).
			Style(s.NoShrink(true), s.Dynamic(func() s.Attr {
				if narrow() {
					return s.Of(s.Width(scaled(28)), s.Padding(0))
				}
				return s.Of(s.Padding(0, 8), s.Gap(4))
			})).
			Children(func() {
				ui.Show(live(a, func() bool { return a.changingMode(e, a.loaded(e)) }), func() {
					ui.Spinner().Style(s.Width(scaled(16)), high(16))
				}, func() {
					ui.Icon(func() *ui.SVG { return permission(mode()).icon }).Style(iconSize(16), fg)
				})
				ui.Show(func() bool { return !narrow() }, func() {
					ui.Text(func() string { return permission(mode()).label }).Style(textControl, fg, s.NoWrap(true))
					ui.Icon(iconChevron).Style(iconSize(12), s.TextColor(s.Palette.TextMuted))
				})
			}).
			OnClick(a.do(func() { a.permissions.Set(!a.permissions.Peek()) }))
		a.permissionMenu(e, b, mode)
	})
}

// permissionColor uses normal grey text for all modes, including Full access.
func permissionColor(string) s.Color {
	return s.Palette.TextMuted
}

func (a *App) permissionMenu(e *Env, anchor ui.Element, current func() string) {
	stops := live(a, func() bool { th := a.loaded(e); return th != nil && th.RuntimeModeChangeStopsTurn() })
	framedPopover(anchor, a.permissions, 300, s.Padding(4), ui.Placement{Offset: 6}, func() {
		ui.Column().Style(s.Gap(listGap)).Children(func() {
			ui.For(live(a, func() []string {
				_, p, _ := a.currentModes(e, a.loaded(e))
				return slices.Clone(p.RuntimeModes())
			}), func(mode string) string { return mode }, func(mode string) {
				a.permissionRow(e, mode, stops, func() bool { return current() == mode }).
					OnClick(a.do(func() {
						a.permissions.Set(false)
						a.setPermission(e, mode)
					}))
			})
			ui.Text(live(a, func() string {
				switch {
				case stops():
					return "Changing this now would end the running turn. Wait for it, or stop it first."
				case a.loaded(e) == nil:
					return "Only for this thread"
				}
				return "Applies from the next turn"
			})).Style(textSmall, s.TextColor(pal.textFaint), s.Padding(8, 8, 4, 8), s.Margin(4, 0, 0, 0), s.BorderColor(s.Palette.Border), s.BorderWidth(1, 0, 0, 0))
		})
	})
}

// permissionRow offers mode in a menu, off where the server's policy or off
// rules it out; the caller adds what a pick does.
func (a *App) permissionRow(e *Env, mode string, off, chosen func() bool) ui.Element {
	m := permission(mode)
	denied := live(a, func() bool { return !e.config.Policy.Allows(mode) })
	description := live(a, func() string {
		if denied() {
			return policyLimit(e.config.Policy)
		}
		return m.description
	})
	return listRow(m.label, chosen).Key("permission-"+mode).Description(description).Disabled(func() bool { return denied() || off() }).
		Style(tall(48), s.Padding(8, 8)).
		Children(func() {
			ui.Icon(m.icon).Style(iconSize(16), s.TextColor(s.Palette.TextMuted))
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
				ui.Text(m.label).Style(textControl, semibold)
				ui.Text(description).Style(textSmall, s.TextColor(s.Palette.TextMuted))
			})
			checkMark(chosen)
		})
}

func policyLimit(p *state.ManagedPolicy) string {
	return p.Organization + " limits threads to " + permission(p.Limits.MaxRuntimeMode).label + "."
}

// modeNote says where the modes the composer shows are not what runs right
// now. Called with e.mu held.
func (a *App) modeNote(e *Env) string {
	th := a.loaded(e)
	if th == nil {
		return ""
	}
	modes, p, ok := a.currentModes(e, th)
	if !ok {
		return ""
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
	return strings.TrimSpace(note)
}
