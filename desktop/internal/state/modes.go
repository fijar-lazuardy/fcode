package state

import (
	"slices"
	"strings"
)

// RuntimeModes are the permission modes, strictest first (RUNTIME_MODE_RANK in
// packages/contracts/src/providerPolicy.ts).
var RuntimeModes = []string{Supervised, AutoAcceptEdits, Auto, FullAccess}

const (
	Supervised      = "approval-required"
	AutoAcceptEdits = "auto-accept-edits"
	Auto            = "auto"
	FullAccess      = "full-access"
)

// Modes are what a thread, or one turn of it, runs with.
type Modes struct {
	RuntimeMode     string `json:"runtimeMode"`
	InteractionMode string `json:"interactionMode"`
}

// ManagedPolicy is the part of an administrator's policy that caps permissions
// and locks settings.
type ManagedPolicy struct {
	Organization   string   `json:"organization"`
	LockedSettings []string `json:"lockedSettings"`
	Limits         struct {
		MaxRuntimeMode string         `json:"maxRuntimeMode"`
		Providers      ProviderLimits `json:"providers"`
	} `json:"limits"`
}

// Allows reports whether threads may run in mode. The strictest mode always may.
func (p *ManagedPolicy) Allows(mode string) bool {
	return p == nil || p.Limits.MaxRuntimeMode == "" || mode == Supervised ||
		slices.Index(RuntimeModes, mode) <= slices.Index(RuntimeModes, p.Limits.MaxRuntimeMode)
}

// Locks reports a setting that only the administrator can change, by its path,
// as isManagedSettingPath in packages/contracts/src/managedPolicy.ts does: a
// lock also covers what is inside the setting and what it is inside of.
func (p *ManagedPolicy) Locks(path string) bool {
	return p != nil && slices.ContainsFunc(p.LockedSettings, func(locked string) bool {
		return locked == path || strings.HasPrefix(locked, path+".") || strings.HasPrefix(path, locked+".")
	})
}

// RuntimeModes lists the modes the provider offers, strictest first. One that
// reports none offers all.
func (p Provider) RuntimeModes() []string {
	var out []string
	for _, m := range RuntimeModes {
		if slices.Contains(p.SupportedRuntimeModes, m) {
			out = append(out, m)
		}
	}
	if len(out) == 0 {
		return RuntimeModes
	}
	return out
}

// EffectiveRuntimeMode is the mode a turn really gets: the server runs one the
// provider lacks as Supervised (providerRuntimeMode in RuntimePolicy.ts).
func (p Provider) EffectiveRuntimeMode(mode string) string {
	if len(p.SupportedRuntimeModes) == 0 || slices.Contains(p.SupportedRuntimeModes, mode) {
		return mode
	}
	return Supervised
}

// NewThreadRuntimeMode is the mode a new thread starts in: the user's pick,
// else the project's default, else the server's, lowered to what the provider
// offers and the policy allows.
func (c *Config) NewThreadRuntimeMode(pick, projectID string, p Provider) string {
	mode := FullAccess // DEFAULT_RUNTIME_MODE
	for _, m := range []string{pick, c.ProjectRuntimeModes[projectID], c.DefaultRuntimeMode} {
		if m != "" {
			mode = m
			break
		}
	}
	mode = p.EffectiveRuntimeMode(mode)
	if c.Policy.Allows(mode) {
		return mode
	}
	for _, m := range slices.Backward(p.RuntimeModes()) {
		if c.Policy.Allows(m) {
			return m
		}
	}
	return Supervised
}

// TurnModes are the modes the running turn started with. A later change
// reaches only the next turn. Nil when no turn runs or the server did not say.
func (t *Thread) TurnModes() *Modes {
	active := t.ActiveRun()
	if active == nil || active.ActiveAttemptID == nil {
		return nil
	}
	for _, a := range t.Attempts {
		if a.ID == *active.ActiveAttemptID {
			return a.StartedModes
		}
	}
	return nil
}

// RuntimeModeChangeStopsTurn reports a running turn that a new permission mode
// would end: the server closes sessions that cannot switch in place, without
// asking whether they are busy (thread.runtime-mode.set in Orchestrator.ts).
func (t *Thread) RuntimeModeChangeStopsTurn() bool {
	active := t.ActiveRun()
	if active == nil {
		return false
	}
	s := t.providerSession(active)
	return s == nil || !s.Capabilities.Sessions.RuntimeModeSwitch
}
