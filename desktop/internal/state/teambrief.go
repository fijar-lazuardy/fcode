package state

import (
	"encoding/json"
	"slices"
)

// TeamBrief is what a team's lead recorded it will do (AgentTeamBrief in
// packages/contracts/src/agentTeam.ts). Its content never changes within a
// revision.
type TeamBrief struct {
	RevisionID string   `json:"revisionId"`
	Goal       string   `json:"goal"`
	DoneWhen   []string `json:"doneWhen"`
	Limits     string   `json:"limits"`
	Plan       string   `json:"plan"`

	PendingApprovalRequestID string             `json:"pendingApprovalRequestId"`
	Decision                 *TeamBriefDecision `json:"decision"`
}

type TeamBriefDecision struct {
	RevisionID string  `json:"revisionId"`
	Status     string  `json:"status"` // anything unknown is not approved
	TeamID     string  `json:"teamId"`
	AfterRunID *string `json:"afterRunId"`
	DecidedAt  string  `json:"decidedAt"`
}

// PlanStatus is where the approval of a team's plan stands.
type PlanStatus int

const (
	PlanNotAsked PlanStatus = iota // no brief, or the team does not ask
	PlanWaiting
	PlanApproved
	PlanChangesRequested
	PlanNotApproved
)

// PlanStatus follows the server's rules (isTeamBriefApproved and
// teamBriefApprovalRefusal in agentTeamBrief.ts). asks is whether the thread's
// team wants plans approved.
func (t *Thread) PlanStatus(asks bool) PlanStatus {
	b := t.Info.TeamBrief
	if b == nil || !asks {
		return PlanNotAsked
	}
	d := b.Decision
	decided := d != nil && d.RevisionID == b.RevisionID && d.TeamID == t.Info.AgentTeamID
	switch {
	case decided && d.Status == "approved" && !(d.AfterRunID != nil && t.rolledBack(*d.AfterRunID)):
		return PlanApproved
	case t.awaits(b.PendingApprovalRequestID):
		return PlanWaiting
	case decided && d.Status == "changes_requested":
		return PlanChangesRequested
	}
	return PlanNotApproved
}

func (t *Thread) rolledBack(runID string) bool {
	return slices.ContainsFunc(t.Runs, func(r Run) bool { return r.ID == runID && r.Status == "rolled_back" })
}

// awaits reports an open request whose question was not rewound past.
func (t *Thread) awaits(requestID string) bool {
	if requestID == "" || !slices.ContainsFunc(t.RuntimeRequests, func(r RuntimeRequest) bool { return r.ID == requestID && r.Status == "pending" }) {
		return false
	}
	for _, it := range t.TurnItems {
		if it.Type != "user_input_request" || it.RunID == nil {
			continue
		}
		var item struct {
			RequestID string `json:"requestId"`
		}
		if json.Unmarshal(it.Raw, &item) == nil && item.RequestID == requestID {
			return !t.rolledBack(*it.RunID)
		}
	}
	return true
}
