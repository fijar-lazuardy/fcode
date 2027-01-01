package state

import (
	"encoding/json"
	"fmt"
	"slices"
)

type Model struct {
	Slug         string             `json:"slug"`
	Name         string             `json:"name"`
	ShortName    string             `json:"shortName"`
	IsDefault    bool               `json:"isDefault"`
	IsCustom     bool               `json:"isCustom"`
	IsLegacy     bool               `json:"isLegacy"` // an older one, listed apart
	Capabilities *ModelCapabilities `json:"capabilities"`
}

type Provider struct {
	InstanceID    string         `json:"instanceId"`
	Driver        string         `json:"driver"`
	DisplayName   string         `json:"displayName"`
	Enabled       bool           `json:"enabled"`
	Status        string         `json:"status"` // ready, warning, error or disabled
	Message       string         `json:"message"`
	Availability  string         `json:"availability"`
	Models        []Model        `json:"models"`
	SlashCommands []SlashCommand `json:"slashCommands"`
	Skills        []Skill        `json:"skills"`
	Installed     bool           `json:"installed"`
	Auth          ProviderAuth   `json:"auth"`
	UsageLimits   *UsageLimits   `json:"usageLimits"`

	UnavailableReason string `json:"unavailableReason"`

	Setup ProviderSetup `json:"setup"`

	SupportedRuntimeModes     []string `json:"supportedRuntimeModes"`
	ShowInteractionModeToggle *bool    `json:"showInteractionModeToggle"`
	SupportsTextGeneration    *bool    `json:"supportsTextGeneration"` // nil means it does

	ProviderVersions
}

// ProviderAuth is a provider's sign-in and the account it names.
type ProviderAuth struct {
	Status      string `json:"status"` // authenticated, unauthenticated or unknown
	Label       string `json:"label"`  // the kind of account
	CanLogout   *bool  `json:"canLogout"`
	Email       string `json:"email"`
	WorkspaceID string `json:"workspaceId"`
}

// SlashCommand is one entry of a provider's machine catalog, as the composer's
// / menu offers it (packages/contracts/src/server.ts ServerProviderSlashCommand).
type SlashCommand struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Input       *struct {
		Hint string `json:"hint"`
	} `json:"input"`
}

// Skill is a provider skill the composer's $ menu offers.
type Skill struct {
	Name             string `json:"name"`
	Description      string `json:"description"`
	ShortDescription string `json:"shortDescription"`
	DisplayName      string `json:"displayName"`
	Enabled          bool   `json:"enabled"`
	// Nil means invocable; false hides the skill from users (userInvocable:false).
	UserInvocable *bool `json:"userInvocable"`
}

// Invocable reports a skill the user may trigger from the composer.
func (s Skill) Invocable() bool {
	return s.Enabled && (s.UserInvocable == nil || *s.UserInvocable)
}

func (p Provider) Name() string {
	if p.DisplayName != "" {
		return p.DisplayName
	}
	return p.InstanceID
}

// Provider finds a provider by its instance id. ok is false when none matches,
// as for a thread whose provider is no longer configured.
func (c *Config) Provider(instanceID string) (Provider, bool) {
	for _, p := range c.Providers {
		if p.InstanceID == instanceID {
			return p, true
		}
	}
	return Provider{}, false
}

// Usable reports a provider a new turn can run on.
func (p Provider) Usable() bool {
	return p.Enabled && p.Availability != "unavailable" && (p.Status == "ready" || p.Status == "warning") && len(p.Models) > 0
}

// ModelSelection is the wire shape the server takes for a model.
type ModelSelection struct {
	InstanceID string          `json:"instanceId"`
	Model      string          `json:"model"`
	Options    json.RawMessage `json:"options,omitempty"`
}

// Config is the server config stream's subset: providers, the default model,
// and the editors the server can launch on its own machine.
type Config struct {
	Providers    []Provider
	DefaultModel *ModelSelection
	Editors      []string

	DefaultTeam         string            // id of the team new threads lead; "" for none
	DefaultRuntimeMode  string            // for new threads; "" when the server did not say
	ProjectRuntimeModes map[string]string // the project's own default, by project id
	Policy              *ManagedPolicy
	UsageModelFilter    json.RawMessage // passed back when asking for usage
	Favorites           []ModelFavorite
	ServerVersion       string
	SideChats           bool // the server can start side chats
	ThreadStop          bool // the server accepts thread.stop without a run id
	SettingsSeq         int  // counts the settings received; 0 before the first
	ThreadSettings      ThreadSettings
	ScriptKeys          []ScriptKey
	ScratchRoot         string // where threads without a project work; "" for a server without them

	MCPServers         map[string]MCPServer
	DisabledSkills     []string
	WorktreesDirectory string // where the server makes worktrees; "" for its default
	AgentTools         bool   // the server has MCP servers and skill switches
	WorktreesSetting   bool   // the server lets WorktreesDirectory be set
	ThreadGroups       bool   // the server keeps a thread's group
	AgentTeamFallbacks bool   // the server keeps and uses a team role's backup models
	Windows            bool   // the server runs on Windows, so its paths are

	projectModels   map[string]projectModels
	projectEntries  map[string]map[string]json.RawMessage // all a project's own settings, by project id
	instances       map[string]instanceSettings
	projectsFolded  bool // project defaults live only in the settings now
	modelVisibility map[string]modelPreferences
	agentTeams      map[string]json.RawMessage // nil from a server without them
	scripts         []Script                   // of every project without its own
	scriptOverrides map[string]json.RawMessage
	worktreeCleanup json.RawMessage
	storageCleanup  CleanupRules
	FileCleanup     FileCleanup
	snoozePresets   *[]json.RawMessage // nil from a server without them
}

// ModelFavorite is a model the user starred, on any client of the server.
type ModelFavorite struct {
	Provider string `json:"provider"` // instance id
	Model    string `json:"model"`
}

// projectModels is what a project's own settings say about models and scripts.
type projectModels struct {
	// Default is empty when the project has none of its own, and JSON null when
	// it asks for no default, which overrides the server's too.
	Default   json.RawMessage `json:"defaultModelSelection"`
	Providers map[string]struct {
		Enabled *bool `json:"enabled"`
	} `json:"providerInstances"`
	Scripts         *[]Script       `json:"defaultProjectScripts"`
	WorktreeCleanup json.RawMessage `json:"worktreeCleanup"` // empty and null differ, as for Default
}

// instanceSettings is whether a provider is on for the whole server. Its status
// does not say: the server also runs one that is on for a single project.
type instanceSettings struct {
	Driver      string          `json:"driver"`
	DisplayName string          `json:"displayName"`
	Enabled     *bool           `json:"enabled"`
	Config      json.RawMessage `json:"config"`
	Environment []struct {
		Name string `json:"name"`
	} `json:"environment"`
	raw json.RawMessage // all of it, for sending it back
}

func (i *instanceSettings) UnmarshalJSON(raw []byte) error {
	type plain instanceSettings
	if err := json.Unmarshal(raw, (*plain)(i)); err != nil {
		return err
	}
	i.raw = slices.Clone(raw)
	return nil
}

func (i instanceSettings) off() bool {
	var config struct {
		Enabled *bool `json:"enabled"`
	}
	_ = json.Unmarshal(i.Config, &config)
	return i.Enabled != nil && !*i.Enabled || config.Enabled != nil && !*config.Enabled
}

type modelPreferences struct {
	HiddenModels []string `json:"hiddenModels"`
	ModelOrder   []string `json:"modelOrder"`
}

type configSettings struct {
	DefaultModelSelection    *ModelSelection             `json:"defaultModelSelection"`
	DefaultRuntimeMode       string                      `json:"defaultRuntimeMode"`
	AgentTeams               map[string]json.RawMessage  `json:"agentTeams"`
	DefaultAgentTeamID       string                      `json:"defaultAgentTeamId"`
	UsageModelFilter         json.RawMessage             `json:"usageModelFilter"`
	ProjectSettingsOverrides map[string]projectOverrides `json:"projectSettingsOverrides"`
	ProviderInstances        map[string]instanceSettings `json:"providerInstances"`
	ProjectSettingsFolded    bool                        `json:"projectSettingsFolded"`
	ProviderModelPreferences map[string]modelPreferences `json:"providerModelPreferences"`
	Favorites                []ModelFavorite             `json:"favorites"`
	DefaultProjectScripts    []Script                    `json:"defaultProjectScripts"`
	ProjectScriptOverrides   map[string]json.RawMessage  `json:"projectScriptOverrides"`
	SnoozePresets            *[]json.RawMessage          `json:"snoozePresets"`
	MCPServers               map[string]MCPServer        `json:"mcpServers"`
	DisabledSkills           []string                    `json:"disabledSkills"`
	WorktreesDirectory       string                      `json:"worktreesDirectory"`
	WorktreeCleanup          json.RawMessage             `json:"worktreeCleanup"`
	StorageCleanup           struct {
		CleanupRules
		FileCleanup
	} `json:"storageCleanup"`
	ThreadSettings
}

func (c *Config) applySettings(s configSettings) {
	c.DefaultModel, c.DefaultRuntimeMode = s.DefaultModelSelection, s.DefaultRuntimeMode
	c.agentTeams, c.DefaultTeam = s.AgentTeams, s.DefaultAgentTeamID
	c.UsageModelFilter, c.Favorites = s.UsageModelFilter, s.Favorites
	c.projectsFolded, c.modelVisibility = s.ProjectSettingsFolded, s.ProviderModelPreferences
	c.instances = s.ProviderInstances
	c.scripts, c.scriptOverrides = s.DefaultProjectScripts, s.ProjectScriptOverrides
	c.snoozePresets, c.ThreadSettings = s.SnoozePresets, s.ThreadSettings
	c.worktreeCleanup, c.storageCleanup, c.FileCleanup = s.WorktreeCleanup, s.StorageCleanup.CleanupRules, s.StorageCleanup.FileCleanup
	c.MCPServers, c.DisabledSkills, c.WorktreesDirectory = s.MCPServers, s.DisabledSkills, s.WorktreesDirectory
	c.SettingsSeq++
	c.ProjectRuntimeModes = map[string]string{}
	c.projectModels = map[string]projectModels{}
	c.projectEntries = map[string]map[string]json.RawMessage{}
	for id, o := range s.ProjectSettingsOverrides {
		c.ProjectRuntimeModes[id] = o.DefaultRuntimeMode
		c.projectModels[id] = o.projectModels
		c.projectEntries[id] = o.fields
	}
}

type configEvent struct {
	Type   string `json:"type"`
	Config *struct {
		Providers        []Provider      `json:"providers"`
		AvailableEditors []string        `json:"availableEditors"`
		Settings         configSettings  `json:"settings"`
		ManagedPolicy    *ManagedPolicy  `json:"managedPolicy"`
		Keybindings      json.RawMessage `json:"keybindings"`
		ScratchRoot      string          `json:"scratchWorkspaceRoot"`
		Environment      struct {
			ServerVersion string `json:"serverVersion"`
			Platform      struct {
				OS string `json:"os"`
			} `json:"platform"`
			Capabilities struct {
				SideChats          bool `json:"sideChats"`
				ThreadStop         bool `json:"threadStop"`
				AgentTools         bool `json:"agentTools"`
				WorktreesDirectory bool `json:"worktreesDirectory"`
				ThreadGroups       bool `json:"threadGroups"`
				AgentTeamFallbacks bool `json:"agentTeamFallbacks"`
			} `json:"capabilities"`
		} `json:"environment"`
	} `json:"config"`
	Payload struct {
		Providers   []json.RawMessage `json:"providers"`
		Settings    *configSettings   `json:"settings"`
		Keybindings json.RawMessage   `json:"keybindings"`
	} `json:"payload"`
}

func (c *Config) Apply(raw json.RawMessage) error {
	var ev configEvent
	if err := json.Unmarshal(raw, &ev); err != nil {
		return fmt.Errorf("server config: %w", err)
	}
	switch ev.Type {
	case "snapshot":
		if ev.Config == nil {
			return fmt.Errorf("server config snapshot without config")
		}
		c.Providers = ev.Config.Providers
		c.applySettings(ev.Config.Settings)
		c.Policy = ev.Config.ManagedPolicy
		c.Editors = ev.Config.AvailableEditors
		c.ScriptKeys = scriptKeys(ev.Config.Keybindings)
		c.ScratchRoot = ev.Config.ScratchRoot
		c.ServerVersion = ev.Config.Environment.ServerVersion
		c.SideChats = ev.Config.Environment.Capabilities.SideChats
		c.ThreadStop = ev.Config.Environment.Capabilities.ThreadStop
		c.AgentTools = ev.Config.Environment.Capabilities.AgentTools
		c.WorktreesSetting = ev.Config.Environment.Capabilities.WorktreesDirectory
		c.ThreadGroups = ev.Config.Environment.Capabilities.ThreadGroups
		c.AgentTeamFallbacks = ev.Config.Environment.Capabilities.AgentTeamFallbacks
		c.Windows = ev.Config.Environment.Platform.OS == "windows"
	case "providerStatuses":
		providers := make([]Provider, 0, len(ev.Payload.Providers))
		for _, raw := range ev.Payload.Providers {
			var p Provider
			if json.Unmarshal(raw, &p) == nil {
				providers = append(providers, p)
			}
		}
		c.Providers = providers
	case "providerStatusDeltas":
		// Each delta is a whole provider whose models are left out when unchanged
		// (applyServerProviderDeltas in packages/contracts/src/server.ts).
		held := map[string]Provider{}
		for _, p := range c.Providers {
			held[p.InstanceID] = p
		}
		providers := make([]Provider, 0, len(ev.Payload.Providers))
		for _, raw := range ev.Payload.Providers {
			var p Provider
			var fields map[string]json.RawMessage
			if json.Unmarshal(raw, &p) != nil || json.Unmarshal(raw, &fields) != nil {
				continue
			}
			base, knew := held[p.InstanceID]
			if _, sent := fields["models"]; !sent {
				if !knew {
					continue // a list this client never held cannot be rebuilt
				}
				p.Models = base.Models
			}
			if _, sent := fields["slashCommands"]; !sent && knew {
				p.SlashCommands = base.SlashCommands
			}
			if _, sent := fields["skills"]; !sent && knew {
				p.Skills = base.Skills
			}
			providers = append(providers, p)
		}
		c.Providers = providers
	case "keybindingsUpdated":
		c.ScriptKeys = scriptKeys(ev.Payload.Keybindings)
	case "settingsUpdated":
		if ev.Payload.Settings != nil {
			c.applySettings(*ev.Payload.Settings)
		}
	}
	return nil
}

// ApplySettings takes the settings the server answers a change with. seq is
// SettingsSeq as the change was sent: once the stream has moved on, it may be
// ahead of the answer.
func (c *Config) ApplySettings(raw json.RawMessage, seq int) {
	var s configSettings
	if c.SettingsSeq == seq && json.Unmarshal(raw, &s) == nil {
		c.applySettings(s)
	}
}

// projectDefaultModel is the default a new thread in the project starts from,
// nil for none, as resolveProjectSettings in packages/shared/src/projectSettings.ts
// has it. A project default that is switched off or hidden gives way to the server's.
func (c *Config) projectDefaultModel(p Project) *ModelSelection {
	own := c.projectModels[p.ID]
	pick := p.DefaultModelSelection
	if c.projectsFolded {
		pick = nil // the project's field is stale once folded into the settings
	}
	if len(own.Default) > 0 {
		var m *ModelSelection
		if json.Unmarshal(own.Default, &m) == nil {
			if m == nil {
				return nil
			}
			pick = m
		}
	}
	if pick == nil || pick.InstanceID == "" || pick.Model == "" {
		return c.DefaultModel
	}
	provider, known := c.Provider(pick.InstanceID)
	enabled := c.enabled(p.ID, pick.InstanceID, !known || provider.Enabled)
	custom := slices.ContainsFunc(provider.Models, func(m Model) bool { return m.Slug == pick.Model && m.IsCustom })
	hidden := !custom && slices.Contains(c.modelVisibility[pick.InstanceID].HiddenModels, pick.Model)
	if !enabled || hidden {
		return c.DefaultModel
	}
	return pick
}

// enabled is resolveProjectProviderInstanceEnabled in
// packages/contracts/src/settings.ts, with status for what no setting says.
func (c *Config) enabled(projectID, instanceID string, status bool) bool {
	if on := c.projectModels[projectID].Providers[instanceID].Enabled; on != nil {
		return *on
	}
	return status && !c.instances[instanceID].off()
}

// ProvidersFor lists the providers with Enabled as it is for threads of a
// project, or of the server for "".
func (c *Config) ProvidersFor(projectID string) []Provider {
	out := slices.Clone(c.Providers)
	for i := range out {
		out[i].Enabled = c.enabled(projectID, out[i].InstanceID, out[i].Enabled)
	}
	return out
}

// OfferedModels are the provider's models to choose from: without those the
// user hid, in the order the user gave them. Custom models cannot be hidden.
func (c *Config) OfferedModels(p Provider) []Model {
	return slices.DeleteFunc(c.ModelsInOrder(p), func(m Model) bool { return c.ModelHidden(p.InstanceID, m) })
}

// NewThreadModel picks the model for a new thread: the project's default, the
// server's default, then the first usable provider's default model.
func (c *Config) NewThreadModel(project Project) (ModelSelection, bool) {
	if m := c.projectDefaultModel(project); m != nil && m.InstanceID != "" && m.Model != "" {
		// The server's own default stands even while it cannot run, unless the
		// project switched its provider off.
		if on := c.projectModels[project.ID].Providers[m.InstanceID].Enabled; on == nil || *on {
			return *m, true
		}
	}
	for _, p := range c.ProvidersFor(project.ID) {
		if !p.Usable() {
			continue
		}
		models := c.OfferedModels(p)
		if len(models) == 0 {
			continue
		}
		model := models[0]
		for _, m := range models {
			if m.IsDefault {
				model = m
				break
			}
		}
		return ModelSelection{InstanceID: p.InstanceID, Model: model.Slug}, true
	}
	return ModelSelection{}, false
}
