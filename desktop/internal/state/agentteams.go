package state

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
)

// TeamRoles are the kinds of work a team's lead hands out, in the order they
// usually happen, then the advisor it may ask at any time (AgentTeamRole in packages/contracts/src/agentTeam.ts).
var TeamRoles = []string{"research", "plan", "implementation", "review", "advisor"}

// TeamMember is who does one kind of work in a team.
type TeamMember struct {
	Model        ModelSelection `json:"modelSelection"`
	Instructions string         `json:"instructions"`
}

// AgentTeam is a lead model and the models it hands work to.
type AgentTeam struct {
	ID    string                `json:"-"`
	Name  string                `json:"name"`
	Lead  ModelSelection        `json:"lead"`
	Roles map[string]TeamMember `json:"roles"`

	PlanApproval    bool   `json:"planApproval"`
	MaxParallel     int    `json:"maxParallel"`     // workers at once
	Flow            string `json:"flow"`            // auto or fixed
	MaxReviewRounds int    `json:"maxReviewRounds"` // fixes after a failed review
}

const (
	agentTeamsKey  = "agentTeams"
	defaultTeamKey = "defaultAgentTeamId"
)

// HasAgentTeams reports a server that knows teams.
func (c *Config) HasAgentTeams() bool { return c.agentTeams != nil }

// AgentTeams lists the server's teams by name.
func (c *Config) AgentTeams() []AgentTeam {
	var out []AgentTeam
	for id := range c.agentTeams {
		if t, ok := c.AgentTeam(id); ok {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(x, y AgentTeam) int {
		if n := strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)); n != 0 {
			return n
		}
		return strings.Compare(x.ID, y.ID)
	})
	return out
}

func (c *Config) AgentTeam(id string) (AgentTeam, bool) {
	raw, ok := c.agentTeams[id]
	t := AgentTeam{ID: id, PlanApproval: true, MaxParallel: 4, Flow: "auto", MaxReviewRounds: 2} // the server's defaults
	return t, ok && json.Unmarshal(raw, &t) == nil
}

// AgentTeamRaw is a team as the server sent it, nil for none.
func (c *Config) AgentTeamRaw(id string) json.RawMessage { return c.agentTeams[id] }

// AgentTeamPatch changes one team. The server replaces a team whole, so what
// this client does not know is sent along. It is nil for a team that is gone.
func (c *Config) AgentTeamPatch(id string, change func(team map[string]any)) map[string]any {
	team := object(c.agentTeams[id])
	if len(team) == 0 {
		return nil
	}
	change(team)
	return NewAgentTeamPatch(id, team)
}

func NewAgentTeamPatch(id string, team map[string]any) map[string]any {
	return map[string]any{agentTeamsKey: map[string]any{id: team}}
}

// RemoveAgentTeamPatch also takes the team off as the default.
func (c *Config) RemoveAgentTeamPatch(id string) map[string]any {
	patch := map[string]any{agentTeamsKey: map[string]any{id: nil}}
	if c.DefaultTeam == id {
		patch[defaultTeamKey] = nil
	}
	return patch
}

// SetTeamMember gives a role of a team to a model, or to nobody for nil. The
// role keeps its instructions when only its model changes.
func SetTeamMember(team map[string]any, role string, model *ModelSelection) {
	roles := child(team, "roles")
	if model == nil {
		delete(roles, role)
		return
	}
	child(roles, role)["modelSelection"] = *model
}

// SetTeamInstructions changes what a role that has a model is told.
func SetTeamInstructions(team map[string]any, role, text string) {
	roles := child(team, "roles")
	if roles[role] == nil {
		return
	}
	if text == "" {
		delete(child(roles, role), "instructions")
		return
	}
	child(roles, role)["instructions"] = text
}

func child(of map[string]any, key string) map[string]any {
	m, ok := of[key].(map[string]any)
	if !ok {
		m = map[string]any{}
		of[key] = m
	}
	return m
}

func object(raw json.RawMessage) map[string]any {
	var m map[string]any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	_ = d.Decode(&m)
	return m
}

// ProjectTeam is the id of the team new threads of a project lead, its own or
// the server's. It is "" for none, and may name a team that is gone.
func (c *Config) ProjectTeam(projectID string) string {
	raw, own := c.projectEntries[projectID][defaultTeamKey]
	if !own {
		return c.DefaultTeam
	}
	var id string
	_ = json.Unmarshal(raw, &id)
	return id
}
