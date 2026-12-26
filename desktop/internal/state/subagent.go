package state

import (
	"bytes"
	"encoding/json"
)

// Subagent is a subagent record in a thread projection.
type Subagent struct {
	ID            string  `json:"id"`
	ThreadID      string  `json:"threadId"`
	RunID         *string `json:"runId"`
	Origin        string  `json:"origin"` // "app_owned" or "provider_native"
	Driver        string  `json:"driver"`
	Status        string  `json:"status"`
	ChildThreadID *string `json:"childThreadId"`
	NativeTaskRef *struct {
		Strength string  `json:"strength"`
		NativeID *string `json:"nativeId"`
	} `json:"nativeTaskRef"`
	Workflow json.RawMessage `json:"workflow"`

	// What a team's task carries.
	Role           string          `json:"role"`
	ModelSelection *ModelSelection `json:"modelSelection"`
	ReviewVerdict  *ReviewVerdict  `json:"reviewVerdict"`
	CompletedAt    *string         `json:"completedAt"`
}

// Active reports a subagent that has not yet settled.
func (s Subagent) Active() bool {
	return s.Status == "pending" || s.Status == "running" || s.Status == "waiting"
}

// SubagentStop describes how to stop a subagent. Kind is "", "workflow",
// "native", or "app_owned"; an empty Kind means it cannot be stopped.
type SubagentStop struct {
	Kind          string
	ThreadID      string
	RunID         string
	SubagentID    string
	ChildThreadID string
}

// OK reports whether the target can be stopped.
func (t SubagentStop) OK() bool { return t.Kind != "" }

// StopTarget resolves how to stop s. Workflow and provider-native rules mirror
// resolveSubagentStopTarget and Orchestrator.dispatchSubagentStop, which reject
// native stops without a strong Claude nativeTaskRef.
func (s Subagent) StopTarget() SubagentStop {
	return s.stopTarget(false)
}

// StopTargetForChild resolves how to stop s when the caller also knows whether
// an app-owned child thread currently has a live run.
func (s Subagent) StopTargetForChild(childActive bool) SubagentStop {
	return s.stopTarget(childActive)
}

func (s Subagent) isWorkflow() bool {
	w := bytes.TrimSpace(s.Workflow)
	return len(w) > 0 && !bytes.Equal(w, []byte("null"))
}

func (s Subagent) stopTarget(childActive bool) SubagentStop {
	if s.isWorkflow() {
		if s.Status == "running" &&
			s.Origin == "provider_native" &&
			s.Driver == "claudeAgent" &&
			s.NativeTaskRef != nil &&
			s.NativeTaskRef.NativeID != nil &&
			*s.NativeTaskRef.NativeID != "" {
			return SubagentStop{
				Kind:       "workflow",
				ThreadID:   s.ThreadID,
				SubagentID: s.ID,
			}
		}
		return SubagentStop{}
	}
	if s.Origin == "provider_native" {
		if s.Active() &&
			s.Driver == "claudeAgent" &&
			s.RunID != nil &&
			*s.RunID != "" &&
			s.NativeTaskRef != nil &&
			s.NativeTaskRef.Strength == "strong" &&
			s.NativeTaskRef.NativeID != nil &&
			*s.NativeTaskRef.NativeID != "" {
			return SubagentStop{
				Kind:       "native",
				ThreadID:   s.ThreadID,
				RunID:      *s.RunID,
				SubagentID: s.ID,
			}
		}
		return SubagentStop{}
	}
	if s.Origin == "app_owned" &&
		s.ChildThreadID != nil &&
		*s.ChildThreadID != "" &&
		(s.Active() || childActive) {
		runID := ""
		if s.RunID != nil {
			runID = *s.RunID
		}
		return SubagentStop{
			Kind:          "app_owned",
			ThreadID:      s.ThreadID,
			RunID:         runID,
			SubagentID:    s.ID,
			ChildThreadID: *s.ChildThreadID,
		}
	}
	return SubagentStop{}
}
