package state

import (
	"encoding/json"
	"slices"
	"strings"
)

type ModelCapabilities struct {
	OptionDescriptors []OptionDescriptor `json:"optionDescriptors"`
}

// OptionDescriptor is a model's setting: a "select" of choices, as reasoning
// effort, or a "boolean", as fast mode.
type OptionDescriptor struct {
	ID           string          `json:"id"`
	Label        string          `json:"label"`
	Type         string          `json:"type"`
	Options      []OptionChoice  `json:"options"`
	CurrentValue json.RawMessage `json:"currentValue"`
	Role         string          `json:"role"`
}

type OptionChoice struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	IsDefault bool   `json:"isDefault"`
}

// OptionSelection is one chosen setting in ModelSelection.Options.
type OptionSelection struct {
	ID    string `json:"id"`
	Value any    `json:"value"` // string or bool
}

// reasoningOptionIDs from packages/client-runtime/src/state/threadExecution.ts.
var reasoningOptionIDs = []string{"reasoningEffort", "effort", "reasoning", "variant", "reasoning_effort", "thinking_level", "thought_level"}

func (m Model) descriptors() []OptionDescriptor {
	if m.Capabilities == nil {
		return nil
	}
	return m.Capabilities.OptionDescriptors
}

// Reasoning is the model's reasoning-effort select, if it has one.
func (m Model) Reasoning() *OptionDescriptor {
	ds := m.descriptors()
	for i, d := range ds {
		if d.Type == "select" && d.Role == "reasoning" {
			return &ds[i]
		}
	}
	for _, id := range reasoningOptionIDs {
		for i, d := range ds {
			if d.Type == "select" && d.ID == id {
				return &ds[i]
			}
		}
	}
	return nil
}

// Boolean is the model's boolean setting with this id, as "fastMode".
func (m Model) Boolean(id string) *OptionDescriptor {
	ds := m.descriptors()
	for i, d := range ds {
		if d.Type == "boolean" && d.ID == id {
			return &ds[i]
		}
	}
	return nil
}

// SelectOptions returns select options that are neither reasoning nor fast mode,
// such as contextWindow.
func (m Model) SelectOptions() []OptionDescriptor {
	reasoning := m.Reasoning()
	var out []OptionDescriptor
	for _, d := range m.descriptors() {
		if d.Type != "select" {
			continue
		}
		if reasoning != nil && d.ID == reasoning.ID {
			continue
		}
		out = append(out, d)
	}
	return out
}

// Options are all the settings a model has, its reasoning first.
func (m Model) Options() []OptionDescriptor {
	var out []OptionDescriptor
	if d := m.Reasoning(); d != nil {
		out = append(out, *d)
	}
	out = append(out, m.SelectOptions()...)
	for _, d := range m.descriptors() {
		if d.Type == "boolean" {
			out = append(out, d)
		}
	}
	return out
}

// DisplayName is the model's name without its provider's family, as
// "Opus 5.5" for "Claude Opus 5.5".
func (m Model) DisplayName() string {
	if m.ShortName != "" {
		return m.ShortName
	}
	name := strings.TrimSpace(m.Name)
	if name == "" {
		return m.Slug
	}
	if rest, ok := strings.CutPrefix(name, "Claude "); ok {
		return rest
	}
	return name
}

// Default is the choice a select starts on.
func (d OptionDescriptor) Default() string {
	var current string
	if json.Unmarshal(d.CurrentValue, &current) == nil && current != "" {
		return current
	}
	for _, o := range d.Options {
		if o.IsDefault {
			return o.ID
		}
	}
	return ""
}

func (d OptionDescriptor) BoolDefault() bool {
	var current bool
	_ = json.Unmarshal(d.CurrentValue, &current)
	return current
}

// Selections reads Options, in either the canonical [{id, value}] form or
// the legacy {id: value} object.
func (s ModelSelection) Selections() []OptionSelection {
	if len(s.Options) == 0 {
		return nil
	}
	var list []OptionSelection
	if json.Unmarshal(s.Options, &list) == nil {
		return list
	}
	var legacy map[string]any
	if json.Unmarshal(s.Options, &legacy) != nil {
		return nil
	}
	for id, v := range legacy {
		switch v.(type) {
		case string, bool:
			list = append(list, OptionSelection{ID: id, Value: v})
		}
	}
	slices.SortFunc(list, func(x, y OptionSelection) int { return strings.Compare(x.ID, y.ID) })
	return list
}

// Option is the value chosen for id, or nil.
func (s ModelSelection) Option(id string) any {
	for _, o := range s.Selections() {
		if o.ID == id {
			return o.Value
		}
	}
	return nil
}

// WithOption returns s with id set to value.
func (s ModelSelection) WithOption(id string, value any) ModelSelection {
	list := slices.DeleteFunc(s.Selections(), func(o OptionSelection) bool { return o.ID == id })
	list = append(list, OptionSelection{ID: id, Value: value})
	s.Options, _ = json.Marshal(list)
	return s
}

// Effort is the reasoning choice in effect for model m.
func (s ModelSelection) Effort(m Model) string {
	d := m.Reasoning()
	if d == nil {
		return ""
	}
	if v, ok := s.Option(d.ID).(string); ok && v != "" {
		return v
	}
	return d.Default()
}

// Fast reports fast mode in effect for model m.
func (s ModelSelection) Fast(m Model) bool {
	d := m.Boolean("fastMode")
	if d == nil {
		return false
	}
	if v, ok := s.Option(d.ID).(bool); ok {
		return v
	}
	return d.BoolDefault()
}

// Model finds the selection's model among the providers.
func (c *Config) Model(s ModelSelection) (Provider, Model, bool) {
	for _, p := range c.Providers {
		if p.InstanceID != s.InstanceID {
			continue
		}
		for _, m := range p.Models {
			if m.Slug == s.Model {
				return p, m, true
			}
		}
		return p, Model{Slug: s.Model}, false
	}
	return Provider{}, Model{Slug: s.Model}, false
}

// Same reports the same model with the same settings.
func (s ModelSelection) Same(o ModelSelection) bool {
	if s.InstanceID != o.InstanceID || s.Model != o.Model {
		return false
	}
	x, y := s.Selections(), o.Selections()
	if len(x) != len(y) {
		return false
	}
	for _, a := range x {
		if o.Option(a.ID) != a.Value {
			return false
		}
	}
	return true
}
