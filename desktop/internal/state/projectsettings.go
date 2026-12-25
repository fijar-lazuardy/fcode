package state

import (
	"encoding/json"
	"maps"
)

// projectOverrides are a project's own settings (ProjectSettingsOverrides in
// packages/contracts/src/settings.ts). What it leaves out follows the server.
type projectOverrides struct {
	DefaultRuntimeMode string `json:"defaultRuntimeMode"`
	projectModels
	fields map[string]json.RawMessage // all of them, also those this client does not know
}

func (o *projectOverrides) UnmarshalJSON(raw []byte) error {
	type plain projectOverrides
	if err := json.Unmarshal(raw, (*plain)(o)); err != nil {
		return err
	}
	return json.Unmarshal(raw, &o.fields)
}

// HasOwn reports a setting, by its wire name, in which a project does not
// follow the server.
func (c *Config) HasOwn(projectID, key string) bool {
	_, own := c.projectEntries[projectID][key]
	return own
}

// ProjectModel is the model a project's settings name for new threads, or the
// server's, also when it cannot be used now.
func (c *Config) ProjectModel(projectID string) *ModelSelection {
	raw, own := c.projectEntries[projectID]["defaultModelSelection"]
	if !own {
		return c.DefaultModel
	}
	var m *ModelSelection
	_ = json.Unmarshal(raw, &m)
	return m
}

// ProjectPatch is the change of the server's settings that gives a project its
// own value of one. The server replaces all the project has, so the rest is
// sent along.
func (c *Config) ProjectPatch(projectID, key string, value any) map[string]any {
	entry := c.projectEntry(projectID)
	entry[key] = value
	return projectPatch(projectID, entry)
}

// ProjectReset is the change that has a project follow the server again.
func (c *Config) ProjectReset(projectID, key string) map[string]any {
	entry := c.projectEntry(projectID)
	delete(entry, key)
	return projectPatch(projectID, entry)
}

func (c *Config) projectEntry(projectID string) map[string]any {
	entry := map[string]any{}
	for k, v := range c.projectEntries[projectID] {
		entry[k] = v
	}
	return entry
}

func projectPatch(projectID string, entry map[string]any) map[string]any {
	var value any
	if len(entry) > 0 {
		value = entry
	}
	return map[string]any{"projectSettingsOverrides": map[string]any{projectID: value}}
}

const worktreeCleanupKey = "worktreeCleanup"

// ProjectCleanup is off, custom, or "" for a project that follows the server.
func (c *Config) ProjectCleanup(projectID string) string {
	mode, _ := cleanupPolicy(c.projectModels[projectID].WorktreeCleanup)
	return mode
}

// ProjectCleanupPatch turns the cleanup of a project's worktrees off, or gives
// it rules of its own, which start as the server's.
func (c *Config) ProjectCleanupPatch(projectID, mode string) map[string]any {
	policy := map[string]any{"mode": mode}
	if mode == "custom" {
		policy["rules"] = c.cleanupRules("", c.worktreeCleanup)
	}
	return c.ProjectPatch(projectID, worktreeCleanupKey, policy)
}

// ProjectCleanupRulePatch changes one of a project's own rules.
func (c *Config) ProjectCleanupRulePatch(projectID, rule string, value any) map[string]any {
	rules := c.cleanupRules(projectID, c.projectModels[projectID].WorktreeCleanup)
	rules[rule] = value
	return c.ProjectPatch(projectID, worktreeCleanupKey, map[string]any{"mode": "custom", "rules": rules})
}

// cleanupRules are all rules in force, with what raw has besides.
func (c *Config) cleanupRules(projectID string, raw json.RawMessage) map[string]any {
	rules := map[string]any{}
	known, _ := json.Marshal(c.CleanupRulesFor(projectID))
	_ = json.Unmarshal(known, &rules)
	var policy struct {
		Rules map[string]any `json:"rules"`
	}
	_ = json.Unmarshal(raw, &policy)
	maps.Copy(rules, policy.Rules)
	return rules
}

const projectProvidersKey = "providerInstances"

// ProjectProviderOverride is a project's enabled override for one provider
// instance, or nil when the project follows the server.
func (c *Config) ProjectProviderOverride(projectID, instanceID string) *bool {
	return c.projectModels[projectID].Providers[instanceID].Enabled
}

// ProjectProviderPatch overrides one provider instance for a project while
// keeping other instances and unknown fields. A nil enabled removes the override.
func (c *Config) ProjectProviderPatch(projectID, instanceID string, enabled *bool) map[string]any {
	providers := map[string]map[string]any{}
	if raw, ok := c.projectEntries[projectID][projectProvidersKey]; ok {
		_ = json.Unmarshal(raw, &providers)
	}
	if providers == nil {
		providers = map[string]map[string]any{}
	}
	if enabled == nil {
		delete(providers, instanceID)
	} else {
		entry := providers[instanceID]
		if entry == nil {
			entry = map[string]any{}
		}
		entry["enabled"] = *enabled
		providers[instanceID] = entry
	}
	if len(providers) == 0 {
		return c.ProjectReset(projectID, projectProvidersKey)
	}
	return c.ProjectPatch(projectID, projectProvidersKey, providers)
}
