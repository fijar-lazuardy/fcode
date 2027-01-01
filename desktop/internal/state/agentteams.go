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

// MaxTeamBackups is how many models a role can have after its first choice.
const MaxTeamBackups = 8

// TeamMember is who does one kind of work in a team.
type TeamMember struct {
	Model        ModelSelection   `json:"modelSelection"`
	Fallbacks    []ModelSelection `json:"-"` // tried in order after Model
	Instructions string           `json:"instructions"`
}

// UnmarshalJSON drops a backup it cannot read by itself, not the whole team.
func (m *TeamMember) UnmarshalJSON(raw []byte) error {
	type plain TeamMember
	if err := json.Unmarshal(raw, (*plain)(m)); err != nil {
		return err
	}
	m.Fallbacks = nil
	if models := roleModels(object(raw)); len(models) > 1 {
		for _, v := range models[1:] {
			sel, _ := selection(v)
			m.Fallbacks = append(m.Fallbacks, sel)
		}
	}
	return nil
}

// Models are the role's models in the order they are tried.
func (m TeamMember) Models() []ModelSelection {
	return append([]ModelSelection{m.Model}, m.Fallbacks...)
}

func selection(v any) (ModelSelection, bool) {
	var sel ModelSelection
	raw, err := json.Marshal(v)
	ok := err == nil && json.Unmarshal(raw, &sel) == nil && sel.InstanceID != "" && sel.Model != ""
	return sel, ok
}

func sameModel(x, y any) bool {
	a, _ := selection(x)
	b, _ := selection(y)
	return a.InstanceID == b.InstanceID && a.Model == b.Model
}

// roleModels is a role's order as the server reads it: the first choice, then
// each other backup it can read, once.
func roleModels(member map[string]any) []any {
	first, ok := member["modelSelection"]
	if !ok {
		return nil
	}
	out := []any{first}
	fallbacks, _ := member["fallbacks"].([]any)
	for _, v := range fallbacks {
		_, readable := selection(v)
		if readable && len(out) <= MaxTeamBackups && !slices.ContainsFunc(out, func(x any) bool { return sameModel(x, v) }) {
			out = append(out, v)
		}
	}
	return out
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

// SetTeamMember sets the first choice of a role, or gives the role to nobody
// for nil. The role keeps its instructions when only its model changes.
func SetTeamMember(team map[string]any, role string, model *ModelSelection) {
	if model == nil {
		delete(child(team, "roles"), role)
		return
	}
	SetTeamModelAt(team, role, 0, *model)
}

// SetTeamModelAt changes the model at a place in a role's order, or adds a
// backup at its end. A model already elsewhere in the order changes places
// with it, each keeping what is stored about it.
func SetTeamModelAt(team map[string]any, role string, index int, model ModelSelection) {
	member := child(child(team, "roles"), role)
	models := roleModels(member)
	same := func(v any) bool { return sameModel(v, model) }
	switch {
	case index < 0 || index > len(models):
		return
	case index == len(models):
		if index > MaxTeamBackups || slices.ContainsFunc(models, same) {
			return
		}
		models = append(models, model)
	default:
		switch other := slices.IndexFunc(models, same); other {
		case index:
			return
		case -1:
			models[index] = model
		default:
			models[index], models[other] = models[other], models[index]
		}
	}
	setRoleModels(member, models)
}

// TeamModelIndex is the place a model has in a role's order, -1 for none. An
// edit finds its model again by this, as the order may have changed since it
// was shown.
func TeamModelIndex(team map[string]any, role string, model ModelSelection) int {
	member, _ := child(team, "roles")[role].(map[string]any)
	return slices.IndexFunc(roleModels(member), func(v any) bool { return sameModel(v, model) })
}

// SetTeamModelOption chooses a setting of a model the team has, as its lead
// or in a role, and keeps the rest of what is stored about it.
func SetTeamModelOption(team map[string]any, part string, model ModelSelection, id string, value any) {
	stored := team["lead"]
	if part != "lead" {
		member, _ := child(team, "roles")[part].(map[string]any)
		i := TeamModelIndex(team, part, model)
		if i < 0 {
			return
		}
		stored = roleModels(member)[i]
	}
	raw, _ := stored.(map[string]any)
	if current, ok := selection(stored); ok && raw != nil && sameModel(current, model) {
		raw["options"] = current.WithOption(id, value).Options
	}
}

// TeamModelCount is how many models a role of a team has, first choice included.
func TeamModelCount(team map[string]any, role string) int {
	member, _ := child(team, "roles")[role].(map[string]any)
	return len(roleModels(member))
}

// RemoveTeamModel takes a model off a role. Removing the first promotes the
// next, and removing the only one leaves the role to nobody.
func RemoveTeamModel(team map[string]any, role string, index int) {
	roles := child(team, "roles")
	member, _ := roles[role].(map[string]any)
	models := roleModels(member)
	if index < 0 || index >= len(models) {
		return
	}
	if len(models) == 1 {
		delete(roles, role)
		return
	}
	setRoleModels(member, slices.Delete(models, index, index+1))
}

// MoveTeamModel moves a model in a role's order.
func MoveTeamModel(team map[string]any, role string, from, to int) {
	member, _ := child(team, "roles")[role].(map[string]any)
	models := roleModels(member)
	if from < 0 || from >= len(models) || to < 0 || to >= len(models) {
		return
	}
	moved := models[from]
	setRoleModels(member, slices.Insert(slices.Delete(models, from, from+1), to, moved))
}

// The server keeps stored backups when "fallbacks" is left out, so an emptied
// list is sent as [].
func setRoleModels(member map[string]any, models []any) {
	member["modelSelection"] = models[0]
	if _, had := member["fallbacks"]; had || len(models) > 1 {
		member["fallbacks"] = append([]any{}, models[1:]...)
	}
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
