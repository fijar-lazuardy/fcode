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
	// PORT: permissionButton waits for its port to MyGo 1.0.
}

// permissionMenu is called with e.mu held.
func (a *App) permissionMenu(e *Env, th *state.Thread, anchor ui.Element, current string, p state.Provider) {
	// PORT: permissionMenu waits for its port to MyGo 1.0.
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
