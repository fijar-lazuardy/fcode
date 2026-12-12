// Package state decodes the server's shell and thread streams into the subset
// the desktop renders. It does no I/O and is not safe for concurrent use; the
// owner applies items on one goroutine and hands copies to the UI.
package state

import (
	"encoding/json"
	"errors"
)

// ErrResnapshot means an event that changes what we render could not be
// applied. Drop the cursor and resubscribe for a fresh snapshot.
var ErrResnapshot = errors.New("state: need a fresh snapshot")

type Project struct {
	ID                    string          `json:"id"`
	Title                 string          `json:"title"`
	WorkspaceRoot         string          `json:"workspaceRoot"`
	DefaultModelSelection *ModelSelection `json:"defaultModelSelection"`
}

type PendingRequest struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
}

type ThreadSummary struct {
	ID                    string          `json:"id"`
	ProjectID             string          `json:"projectId"`
	Title                 string          `json:"title"`
	Status                string          `json:"status"` // idle or a run status
	ActiveRunID           *string         `json:"activeRunId"`
	UpdatedAt             string          `json:"updatedAt"`
	ModelSelection        json.RawMessage `json:"modelSelection"`
	PendingRuntimeRequest *PendingRequest `json:"pendingRuntimeRequest"`
	PinnedAt              *string         `json:"pinnedAt"`
}

// ArchivedShell is what orchestration.getArchivedShellSnapshot answers: the
// archived threads with the projects they belong to.
type ArchivedShell struct {
	Projects []Project        `json:"projects"`
	Threads  []ArchivedThread `json:"threads"`
}

type ArchivedThread struct {
	ThreadSummary
	ArchivedAt string `json:"archivedAt"`
}

type ThreadInfo struct {
	ID              string          `json:"id"`
	ProjectID       string          `json:"projectId"`
	Title           string          `json:"title"`
	ModelSelection  json.RawMessage `json:"modelSelection"`
	RuntimeMode     string          `json:"runtimeMode"`
	InteractionMode string          `json:"interactionMode"`
}

type Run struct {
	ID        string  `json:"id"`
	Ordinal   int     `json:"ordinal"`
	Status    string  `json:"status"`
	StartedAt *string `json:"startedAt"`
}

// Active reports a run that has not finished.
func (r Run) Active() bool {
	switch r.Status {
	case "preparing", "queued", "starting", "running", "waiting":
		return true
	}
	return false
}

type RunAttempt struct {
	ID         string  `json:"id"`
	RunID      string  `json:"runId"`
	RootNodeID *string `json:"rootNodeId"`
	Status     string  `json:"status"`
}

type RuntimeRequest struct {
	ID     string          `json:"id"`
	RunID  *string         `json:"runId"`
	Kind   string          `json:"kind"`
	Status string          `json:"status"`
	Raw    json.RawMessage `json:"-"`
}

func (r *RuntimeRequest) UnmarshalJSON(b []byte) error {
	type plain RuntimeRequest
	if err := json.Unmarshal(b, (*plain)(r)); err != nil {
		return err
	}
	r.Raw = append(json.RawMessage(nil), b...) // the decoder reuses b
	return nil
}

// TurnItem keeps the fields the timeline logic needs; Raw has the rest for rendering.
type TurnItem struct {
	ID          string          `json:"id"`
	Type        string          `json:"type"`
	ThreadID    string          `json:"threadId"`
	RunID       *string         `json:"runId"`
	NodeID      *string         `json:"nodeId"`
	Ordinal     int             `json:"ordinal"`
	Status      string          `json:"status"`
	InputIntent string          `json:"inputIntent"`
	Text        string          `json:"text"`
	Streaming   bool            `json:"streaming"`
	Title       string          `json:"title"`
	Raw         json.RawMessage `json:"-"`
}

func (t *TurnItem) UnmarshalJSON(b []byte) error {
	type plain TurnItem
	if err := json.Unmarshal(b, (*plain)(t)); err != nil {
		return err
	}
	t.Raw = append(json.RawMessage(nil), b...)
	return nil
}

// Row is one entry of the rendered timeline (visibleTurnItems).
type Row struct {
	Position       int      `json:"position"`
	Visibility     string   `json:"visibility"` // local, inherited or synthetic
	SourceThreadID string   `json:"sourceThreadId"`
	SourceItemID   string   `json:"sourceItemId"`
	Item           TurnItem `json:"item"`
}

func eq(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
