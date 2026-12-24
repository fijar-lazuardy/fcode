package state

import (
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// ProviderSetup is what the server can do to get a provider going.
type ProviderSetup struct {
	CanAuthenticate  bool   `json:"canAuthenticate"` // it runs a sign-in a client can follow
	DocumentationURL string `json:"documentationUrl"`
}

// ProviderLimits is what an administrator's policy says about providers.
type ProviderLimits struct {
	AllowedDrivers       []string            `json:"allowedDrivers"` // empty allows all
	LockedInstanceFields map[string][]string `json:"lockedInstanceFields"`
}

// AllowsDriver reports whether providers of the driver may run.
func (p *ManagedPolicy) AllowsDriver(driver string) bool {
	return p == nil || len(p.Limits.Providers.AllowedDrivers) == 0 || slices.Contains(p.Limits.Providers.AllowedDrivers, driver)
}

// LocksInstance reports a field, such as config.binaryPath, that only the
// administrator can change on providers of the driver.
func (p *ManagedPolicy) LocksInstance(driver, field string) bool {
	return p != nil && slices.Contains(p.Limits.Providers.LockedInstanceFields[driver], field)
}

// Instance is a provider as the server's settings have it, with its status.
type Instance struct {
	ID, Driver  string
	DisplayName string // the user's own, if any
	Configured  bool   // the settings say something about it; else it is as the server ships it
	Enabled     bool   // on for the whole server
	Known       bool   // the server has reported its status
	Status      Provider
	Environment []string // names of its environment variables

	config map[string]json.RawMessage
}

// Setting is a text of the instance's config, "" when it is not set.
func (i Instance) Setting(key string) string {
	var text string
	_ = json.Unmarshal(i.config[key], &text)
	return text
}

// alwaysListed are the drivers that are on until they are turned off.
var alwaysListed = []string{"codex", "claudeAgent"}

// Default reports the instance a driver has without anyone adding it. Removing
// it only puts its settings back.
func (i Instance) Default() bool { return i.ID == i.Driver }

// ComesBack reports an instance that stays in the list when it is removed.
func (i Instance) ComesBack() bool { return i.Default() && slices.Contains(alwaysListed, i.Driver) }

func (c *Config) Instance(id string) Instance {
	status, known := c.Provider(id)
	set, configured := c.instances[id]
	i := Instance{
		ID: id, Driver: firstText(set.Driver, status.Driver), DisplayName: set.DisplayName,
		Configured: configured, Known: known, Status: status, Enabled: status.Enabled,
	}
	for _, v := range set.Environment {
		i.Environment = append(i.Environment, v.Name)
	}
	_ = json.Unmarshal(set.Config, &i.config)
	if configured {
		// The status may be behind, or on for a single project.
		var on *bool
		_ = json.Unmarshal(i.config["enabled"], &on)
		if set.Enabled != nil && *set.Enabled || set.Enabled == nil && on != nil && *on {
			i.Enabled = true
		}
		i.Enabled = i.Enabled && !set.off()
	}
	return i
}

func firstText(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// InstanceIDs lists the providers worth showing: those set up, turned on, or
// on unless turned off. The server reports the rest of its drivers too.
func (c *Config) InstanceIDs() []string {
	var out []string
	for _, p := range c.Providers {
		if _, set := c.instances[p.InstanceID]; set || p.Enabled || slices.Contains(alwaysListed, p.InstanceID) {
			out = append(out, p.InstanceID)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(c.instances)) {
		if !slices.Contains(out, id) {
			out = append(out, id) // just added
		}
	}
	return out
}

// AddableDrivers are the drivers the server has that the policy allows.
func (c *Config) AddableDrivers() []string {
	var out []string
	for _, p := range c.Providers {
		if p.InstanceID == p.Driver && c.Policy.AllowsDriver(p.Driver) {
			out = append(out, p.Driver)
		}
	}
	return out
}

// NewInstanceID is a free id for another provider of the driver, made as
// deriveAvailableInstanceId in packages/client-runtime/src/providerInstanceIds.ts
// does. name is empty for one that goes by the driver's own name.
func (c *Config) NewInstanceID(driver, name string) string {
	slug := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return ' '
	}, strings.ToLower(name))
	slug = strings.Join(strings.Fields(slug), "_")
	base := driver
	if slug = strings.Trim(slug[:min(len(slug), 48)], "_"); slug != "" {
		base += "_" + slug
	}
	taken := func(id string) bool {
		_, set := c.instances[id]
		return set || slices.Contains(alwaysListed, id)
	}
	id := base
	for n := 2; taken(id); n++ {
		id = base + "_" + strconv.Itoa(n)
	}
	return id
}

// InstanceWith is the instance as the settings have it, changed. The server
// replaces it whole, so everything else goes back as it came, also fields this
// client does not know and the marks that stand for secrets. A nil value takes
// a field out; config fields are changed one by one.
func (c *Config) InstanceWith(id string, fields, config map[string]any) (map[string]json.RawMessage, error) {
	set := c.instances[id]
	out := map[string]json.RawMessage{}
	if len(set.raw) > 0 {
		if err := json.Unmarshal(set.raw, &out); err != nil {
			return nil, err
		}
	} else {
		status, _ := c.Provider(id)
		out["driver"], _ = json.Marshal(firstText(status.Driver, id))
	}
	if err := change(out, fields); err != nil {
		return nil, err
	}
	if len(config) == 0 {
		return out, nil
	}
	inner := map[string]json.RawMessage{}
	if len(out["config"]) > 0 {
		if err := json.Unmarshal(out["config"], &inner); err != nil {
			return nil, err // not an object: a newer server's, which is not ours to replace
		}
	}
	if err := change(inner, config); err != nil {
		return nil, err
	}
	if len(inner) == 0 {
		delete(out, "config")
		return out, nil
	}
	raw, err := json.Marshal(inner)
	out["config"] = raw
	return out, err
}

func change(object map[string]json.RawMessage, fields map[string]any) error {
	for key, value := range fields {
		if value == nil {
			delete(object, key)
			continue
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return err
		}
		object[key] = raw
	}
	return nil
}

// ModelsInOrder are all the provider's models, also the hidden ones, in the
// order the user gave them.
func (c *Config) ModelsInOrder(p Provider) []Model {
	order := c.modelVisibility[p.InstanceID].ModelOrder
	place := func(m Model) int {
		if i := slices.Index(order, m.Slug); i >= 0 {
			return i
		}
		return len(order)
	}
	return slices.SortedStableFunc(slices.Values(p.Models), func(x, y Model) int { return place(x) - place(y) })
}

// ModelHidden reports a model the user hid. Custom models cannot be hidden.
func (c *Config) ModelHidden(instanceID string, m Model) bool {
	return !m.IsCustom && slices.Contains(c.modelVisibility[instanceID].HiddenModels, m.Slug)
}

// Checking reports a status the server has yet to make: the instance is new,
// was just turned on, or the server just started.
func (i Instance) Checking() bool {
	p := i.Status
	if !i.Known {
		return true
	}
	return p.Availability != "unavailable" && (!p.Enabled || p.Status == "disabled")
}
