package state

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
)

// The MCP servers and hidden skills of packages/contracts/src/agentTools.ts.

const (
	mcpServersKey     = "mcpServers"
	disabledSkillsKey = "disabledSkills"

	MCPStdio = "stdio"
	MCPHTTP  = "http"
)

// MCPVariable is an env variable or header. The server keeps a secret value to
// itself and says so with ValueRedacted; sent back empty with it, it stays.
type MCPVariable struct {
	Name          string          `json:"name"`
	Value         string          `json:"value"`
	Sensitive     bool            `json:"sensitive"`
	ValueRedacted bool            `json:"valueRedacted,omitempty"`
	StoredAs      json.RawMessage `json:"storedAs,omitempty"`
}

type MCPTransport struct {
	Type    string        `json:"type"`
	Command string        `json:"command,omitempty"`
	Args    []string      `json:"args,omitempty"`
	Env     []MCPVariable `json:"env,omitempty"`
	URL     string        `json:"url,omitempty"`
	Headers []MCPVariable `json:"headers,omitempty"`
}

// Target is what the server is reached by, on one line.
func (t MCPTransport) Target() string {
	if t.Type == MCPHTTP {
		return t.URL
	}
	target := t.Command
	for _, arg := range t.Args {
		target += " " + arg
	}
	return target
}

type MCPServer struct {
	Enabled   bool         `json:"enabled"`
	Transport MCPTransport `json:"transport"`
}

// MCPPatch adds or replaces the server called name; nil removes it.
func MCPPatch(name string, server *MCPServer) map[string]any {
	return map[string]any{mcpServersKey: map[string]any{name: server}}
}

// DisabledSkillsPatch hides the skill called name from agents, or shows it.
func (c *Config) DisabledSkillsPatch(name string, hidden bool) map[string]any {
	names := slices.DeleteFunc(slices.Clone(c.DisabledSkills), func(n string) bool { return strings.EqualFold(n, name) })
	if hidden {
		names = append(names, name)
		slices.Sort(names)
	}
	if names == nil {
		names = []string{}
	}
	return map[string]any{disabledSkillsKey: names}
}

// HidesSkills reports a provider driver that keeps switched-off skills from
// its agents. The others start with all of their own.
func HidesSkills(driver string) bool {
	return driver == "claudeAgent" || driver == "codex" || driver == "opencode"
}

// SkillDisabled reports a skill the server's settings switch off. Skill names
// match without case.
func (c *Config) SkillDisabled(name string) bool {
	return slices.ContainsFunc(c.DisabledSkills, func(n string) bool { return strings.EqualFold(n, name) })
}

// SkillHidden reports a skill switched off for a project, or for the server
// where the project says nothing.
func (c *Config) SkillHidden(projectID, name string) bool {
	var own map[string]bool
	if raw, ok := c.projectEntries[projectID][disabledSkillsKey]; ok {
		_ = json.Unmarshal(raw, &own)
	}
	for n, on := range own {
		if strings.EqualFold(n, name) {
			return !on
		}
	}
	return c.SkillDisabled(name)
}

// ProjectMCPServer is what a project's settings say about one server. Without
// a transport it only switches the server's own on or off.
type ProjectMCPServer struct {
	Enabled   bool          `json:"enabled"`
	Transport *MCPTransport `json:"transport"`
}

func (c *Config) projectMCP(projectID string) map[string]json.RawMessage {
	servers := map[string]json.RawMessage{}
	if raw, ok := c.projectEntries[projectID][mcpServersKey]; ok {
		_ = json.Unmarshal(raw, &servers)
	}
	if servers == nil {
		servers = map[string]json.RawMessage{}
	}
	return servers
}

// ProjectMCPNames are the servers a project can switch, its own included.
func (c *Config) ProjectMCPNames(projectID string) []string {
	names := slices.Collect(maps.Keys(c.MCPServers))
	for name := range c.projectMCP(projectID) {
		if _, shared := c.MCPServers[name]; !shared {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// ProjectMCP is a project's override of one server, or nil when it follows
// the server.
func (c *Config) ProjectMCP(projectID, name string) *ProjectMCPServer {
	raw, ok := c.projectMCP(projectID)[name]
	if !ok {
		return nil
	}
	own := &ProjectMCPServer{Enabled: true}
	if json.Unmarshal(raw, own) != nil {
		return nil
	}
	return own
}

// ProjectMCPPatch switches a server on or off for a project; nil has it follow
// the server. A project's own transport is sent back as it is.
func (c *Config) ProjectMCPPatch(projectID, name string, enabled *bool) map[string]any {
	servers := c.projectMCP(projectID)
	if enabled == nil {
		delete(servers, name)
	} else {
		entry := map[string]json.RawMessage{}
		_ = json.Unmarshal(servers[name], &entry)
		if entry == nil {
			entry = map[string]json.RawMessage{}
		}
		entry["enabled"], _ = json.Marshal(*enabled)
		servers[name], _ = json.Marshal(entry)
	}
	if len(servers) == 0 {
		return c.ProjectReset(projectID, mcpServersKey)
	}
	return c.ProjectPatch(projectID, mcpServersKey, servers)
}
