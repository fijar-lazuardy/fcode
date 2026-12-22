package state

import "slices"

const (
	BuildMode = "default"
	PlanMode  = "plan"
)

// Plan is a plan an agent proposed (OrchestrationV2PlanArtifact). Its status
// is active until a message with a sourcePlanRef to it completes it, but some
// providers report every plan completed.
type Plan struct {
	ID       string  `json:"id"`
	ThreadID string  `json:"threadId"`
	RunID    *string `json:"runId"`
	Kind     string  `json:"kind"`
	Status   string  `json:"status"` // draft, active, completed or superseded
	Markdown string  `json:"markdown"`
}

// PlanRef names the plan a run implements.
type PlanRef struct {
	ThreadID string `json:"threadId"`
	PlanID   string `json:"planId"`
}

// OffersPlanMode reports a provider that can be told to plan first.
func (p Provider) OffersPlanMode() bool {
	return p.InstanceID != "" && (p.ShowInteractionModeToggle == nil || *p.ShowInteractionModeToggle)
}

func (r Run) dropped() bool {
	return r.Status == "rolled_back" || (r.Status == "cancelled" && r.StartedAt == nil)
}

func (t *Thread) plan(id string) (Plan, bool) {
	i := slices.IndexFunc(t.Plans, func(p Plan) bool { return p.ID == id })
	if i < 0 {
		return Plan{}, false
	}
	return t.Plans[i], true
}

// PlanSuperseded reports a plan the agent replaced with a newer one.
func (t *Thread) PlanSuperseded(id string) bool {
	p, ok := t.plan(id)
	return ok && p.Status == "superseded"
}

// PlanImplemented reports a run in this thread that took the plan on.
func (t *Thread) PlanImplemented(id string) bool {
	return slices.ContainsFunc(t.Runs, func(r Run) bool {
		return r.SourcePlanRef != nil && r.SourcePlanRef.PlanID == id && !r.dropped()
	})
}

// OpenPlan is the plan the user can implement now: the thread's latest, once
// its turn has ended, unless something else was built since.
func (t *Thread) OpenPlan() (Plan, bool) {
	if t.ActiveRun() != nil {
		return Plan{}, false
	}
	for _, row := range slices.Backward(t.Visible) {
		if row.Item.Type != "proposed_plan" {
			continue
		}
		p, ok := t.plan(row.Item.PlanID)
		if !ok || p.Status != "active" || row.Item.Streaming || t.PlanImplemented(p.ID) {
			return Plan{}, false
		}
		return p, t.Info.InteractionMode == PlanMode || t.lastRunIs(p.RunID)
	}
	return Plan{}, false
}

func (t *Thread) lastRunIs(id *string) bool {
	var last *Run
	for i, r := range t.Runs {
		if !r.dropped() && (last == nil || r.Ordinal > last.Ordinal) {
			last = &t.Runs[i]
		}
	}
	return id != nil && last != nil && last.ID == *id
}
