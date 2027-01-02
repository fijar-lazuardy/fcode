// Package state decodes the server's shell and thread streams into the subset
// the desktop renders. It does no I/O and is not safe for concurrent use; the
// owner applies items on one goroutine and hands copies to the UI.
package state

import (
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"time"
)

// ErrResnapshot means an event that changes what we render could not be
// applied. Drop the cursor and resubscribe for a fresh snapshot.
var ErrResnapshot = errors.New("state: need a fresh snapshot")

type Project struct {
	ID                    string              `json:"id"`
	Title                 string              `json:"title"`
	WorkspaceRoot         string              `json:"workspaceRoot"`
	RepositoryIdentity    *RepositoryIdentity `json:"repositoryIdentity,omitempty"`
	DefaultModelSelection *ModelSelection     `json:"defaultModelSelection"`
	Scripts               []Script            `json:"scripts"`
	UpdatedAt             string              `json:"updatedAt"`
	FaviconPath           *string             `json:"faviconPath"` // picked by hand; nil has the server look for one
	Icon                  *ProjectIcon        `json:"projectIcon"` // takes the favicon's place
}

type RepositoryOrigin struct {
	CanonicalKey string `json:"canonicalKey"`
}

type RepositoryIdentity struct {
	CanonicalKey string            `json:"canonicalKey"`
	DisplayName  string            `json:"displayName,omitempty"`
	Origin       *RepositoryOrigin `json:"origin,omitempty"`
}

// RepoKey returns the canonical grouping key matching repositoryGroupingKeyOf
// in packages/contracts/src/environment.ts.
func (p Project) RepoKey() string {
	if p.RepositoryIdentity == nil {
		return ""
	}
	if p.RepositoryIdentity.Origin != nil && p.RepositoryIdentity.Origin.CanonicalKey != "" {
		return p.RepositoryIdentity.Origin.CanonicalKey
	}
	return p.RepositoryIdentity.CanonicalKey
}

// ProjectIcon is ProjectIconOverride in packages/contracts/src/project.ts.
type ProjectIcon struct {
	Kind  string `json:"kind"` // lucide, emoji or monogram
	Emoji string `json:"emoji"`
	Text  string `json:"text"`
	Color string `json:"color"`
}

type PendingRequest struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	// Secret and link cards, which no coordinating agent can answer.
	UserOnly bool `json:"userOnly"`
}

// PendingBackgroundTask is OrchestrationV2PendingBackgroundTask in
// packages/contracts/src/orchestrationV2.ts.
type PendingBackgroundTask struct {
	TaskID      string `json:"taskId"`
	Kind        string `json:"kind"`
	Description string `json:"description"`
	Awaited     bool   `json:"awaited"`
}

const pullRequestWatchTaskPrefix = "pull-request-watch:"

type ThreadSummary struct {
	ID                    string          `json:"id"`
	ProjectID             string          `json:"projectId"`
	Title                 string          `json:"title"`
	Status                string          `json:"status"` // idle or a run status
	ActiveRunID           *string         `json:"activeRunId"`
	UpdatedAt             string          `json:"updatedAt"`
	CreatedAt             string          `json:"createdAt"`
	Issues                []LinkedIssue   `json:"issues"`
	ModelSelection        json.RawMessage `json:"modelSelection"`
	PendingRuntimeRequest *PendingRequest `json:"pendingRuntimeRequest"`

	// Lifecycle fields decoded from the shell (orchestrationV2). All are optional
	// so older servers still decode; a nil pointer means the server sent null/absent.
	PinnedAt        *string `json:"pinnedAt"`
	ArchivedAt      *string `json:"archivedAt"`
	SettledAt       *string `json:"settledAt"`
	SettledOverride *string `json:"settledOverride"`
	UnsettledAt     *string `json:"unsettledAt"`
	SnoozedAt       *string `json:"snoozedAt"`
	SnoozedUntil    *string `json:"snoozedUntil"`
	LastVisitedAt   *string `json:"lastVisitedAt"`
	// When the latest run ended; null while one runs or before the first.
	LatestRunCompletedAt *string `json:"latestRunCompletedAt"`
	PinOrderKey          *string `json:"pinOrderKey"`
	ActiveOrderKey       *string `json:"activeOrderKey"`
	// Without what agents wrote as the user; null before the first.
	LatestUserAuthoredMessageAt *string `json:"latestUserAuthoredMessageAt"`

	// Context the sidebar shows per row. All optional so older servers decode.
	ProviderInstanceID string     `json:"providerInstanceId"`
	Branch             *string    `json:"branch"`
	WorktreePath       *string    `json:"worktreePath"`
	BranchPullRequest  *LinkedPR  `json:"branchPullRequest"`
	PullRequests       []LinkedPR `json:"pullRequests"`

	// Why the latest run failed. LastError alone is also set by a broken
	// provider session, whatever the latest run's status.
	LatestRunID       string `json:"latestRunId"`
	LastError         string `json:"lastError"`
	LastErrorClass    string `json:"lastErrorClass"`
	LastErrorCode     string `json:"lastErrorCode"`
	UsageLimitResetAt string `json:"usageLimitResetAt"`

	LatestRunStopRequested    bool                    `json:"latestRunStopRequested"`
	LatestRunBackgroundWake   bool                    `json:"latestRunBackgroundWake"`
	HasActionableProposedPlan bool                    `json:"hasActionableProposedPlan"`
	PendingBackgroundTasks    []PendingBackgroundTask `json:"pendingBackgroundTasks"`

	Lineage           Lineage      `json:"lineage"`
	CreationSource    string       `json:"creationSource"`
	Group             *ThreadGroup `json:"group"`
	DelegatedFrom     *struct{}    `json:"delegatedFrom"`     // set on work another server handed to this one
	ActivityRunStatus *string      `json:"activityRunStatus"` // set while a run is live, even behind a queued one

	ChildNeedsUser bool `json:"-"` // a thread below this one waits on the user; kept by Shell
}

// LinkedPR is a pull request linked to a thread, as the shell carries it. The
// branch PR has no snapshot; a link in PullRequests does.
type LinkedPR struct {
	Host       string `json:"host"`
	Source     string `json:"source"`
	Repository string `json:"repository"`
	Number     int    `json:"number"`
	URL        string `json:"url"`
	Snapshot   *struct {
		State string `json:"state"`
		Title string `json:"title"`
	} `json:"snapshot"`
}

// Title is the PR's title, or "" when unknown.
func (p LinkedPR) Title() string {
	if p.Snapshot == nil {
		return ""
	}
	return p.Snapshot.Title
}

// LinkedIssue is an issue linked to a thread (ThreadIssueLink in
// packages/contracts/src/issue.ts).
type LinkedIssue struct {
	Tracker    string `json:"tracker"`
	Host       string `json:"host"`
	Scope      string `json:"scope"`
	Key        string `json:"key"`
	URL        string `json:"url"`
	DisplayKey string `json:"displayKey"`
	Title      string `json:"title"`
}

// State is the PR's state (open/closed/merged), or "" when unknown.
func (p LinkedPR) State() string {
	if p.Snapshot == nil {
		return ""
	}
	return p.Snapshot.State
}

// IsPinned reports the server marked this thread pinned.
func (t ThreadSummary) IsPinned() bool { return t.PinnedAt != nil }

// UserActiveAt is when the user last wrote in the thread or, before that,
// started it. Unlike UpdatedAt it stands still while an agent works.
func (t ThreadSummary) UserActiveAt() string {
	if t.LatestUserAuthoredMessageAt != nil {
		return *t.LatestUserAuthoredMessageAt
	}
	return t.CreatedAt
}

// IsWorking reports a thread with a live run or one waiting on the user.
func (t ThreadSummary) IsWorking() bool {
	return t.ActiveRunID != nil || t.NeedsUser()
}

// LinkedPullRequest returns the PR to show in the sidebar: the branch's PR if
// there is one, else the first linked PR. ok is false when the thread has none.
func (t ThreadSummary) LinkedPullRequest() (LinkedPR, bool) {
	if t.BranchPullRequest != nil {
		pr := *t.BranchPullRequest
		if pr.Snapshot == nil {
			for _, l := range t.PullRequests {
				if l.Number == pr.Number {
					pr.Snapshot = l.Snapshot
					break
				}
			}
		}
		return pr, true
	}
	if len(t.PullRequests) > 0 {
		return t.PullRequests[0], true
	}
	return LinkedPR{}, false
}

// IsArchived reports the server marked this thread archived.
func (t ThreadSummary) IsArchived() bool { return t.ArchivedAt != nil }

// BackgroundWorkHoldsCompletion mirrors backgroundWorkHoldsCompletion in
// packages/shared/src/orchestrationV2PendingBackgroundWork.ts.
func (t ThreadSummary) BackgroundWorkHoldsCompletion() bool {
	for _, task := range t.PendingBackgroundTasks {
		if task.Awaited || task.Kind == "subagent" || task.Kind == "background_task" {
			return true
		}
	}
	return false
}

// MonitorHoldsWakeCompletion mirrors monitorHoldsWakeCompletion in
// packages/shared/src/orchestrationV2PendingBackgroundWork.ts.
func (t ThreadSummary) MonitorHoldsWakeCompletion() bool {
	if !t.LatestRunBackgroundWake {
		return false
	}
	for _, task := range t.PendingBackgroundTasks {
		if task.Kind == "monitor" && !strings.HasPrefix(task.TaskID, pullRequestWatchTaskPrefix) {
			return true
		}
	}
	return false
}

// HoldsCompletion reports background work that holds a completed turn's notification.
func (t ThreadSummary) HoldsCompletion() bool {
	return t.BackgroundWorkHoldsCompletion() || t.MonitorHoldsWakeCompletion()
}

// IsSettled reports settled state. The server can force settled via
// settledOverride, or leave it derived from settledAt.
func (t ThreadSummary) IsSettled() bool {
	if t.SettledOverride != nil {
		return *t.SettledOverride == "settled"
	}
	return t.SettledAt != nil
}

// IsSnoozed reports a snooze that has not yet ended at now.
func (t ThreadSummary) IsSnoozed(now time.Time) bool {
	if t.SnoozedUntil == nil {
		return false
	}
	until, err := time.Parse(time.RFC3339, *t.SnoozedUntil)
	return err == nil && until.After(now)
}

// IsUnread reports a run that finished after the user last looked, as
// threadHasUnseenCompletion does on mobile. updatedAt is no guide: pinning,
// renaming or archiving moves it too. A run the user stopped, and a thread
// never visited, count as read.
func (t ThreadSummary) IsUnread() bool {
	if t.LatestRunCompletedAt == nil || t.LastVisitedAt == nil || t.Status == "interrupted" || t.Status == "cancelled" {
		return false
	}
	done, err := time.Parse(time.RFC3339, *t.LatestRunCompletedAt)
	if err != nil {
		return false
	}
	seen, err := time.Parse(time.RFC3339, *t.LastVisitedAt)
	return err != nil || done.After(seen)
}

type ThreadInfo struct {
	ID              string          `json:"id"`
	ProjectID       string          `json:"projectId"`
	Title           string          `json:"title"`
	ModelSelection  json.RawMessage `json:"modelSelection"`
	ParsedModel     ModelSelection  `json:"-"` // decoded once here
	RuntimeMode     string          `json:"runtimeMode"`
	InteractionMode string          `json:"interactionMode"`
	AgentTeamID     string          `json:"agentTeamId"` // "" for none
	TeamBrief       *TeamBrief      `json:"teamBrief"`   // nil without one, or from an older server
	TeamSkips       json.RawMessage `json:"teamSkips"`   // steps the user skipped
	ArchivedAt      *string         `json:"archivedAt"`

	ActiveProviderThreadID *string `json:"activeProviderThreadId"`
}

func (i *ThreadInfo) UnmarshalJSON(b []byte) error {
	type plain ThreadInfo
	if err := json.Unmarshal(b, (*plain)(i)); err != nil {
		return err
	}
	i.ParsedModel = ModelSelection{}
	if len(i.ModelSelection) > 0 && json.Unmarshal(i.ModelSelection, &i.ParsedModel) != nil {
		i.ParsedModel = ModelSelection{}
	}
	return nil
}

type Run struct {
	ID        string  `json:"id"`
	Ordinal   int     `json:"ordinal"`
	Status    string  `json:"status"`
	StartedAt *string `json:"startedAt"`

	UserMessageID    string  `json:"userMessageId"`
	ActiveAttemptID  *string `json:"activeAttemptId"`
	ProviderThreadID *string `json:"providerThreadId"`

	// Set while queued. A held run waits for the user to resume the queue; one
	// with SteerWhenReadyRunID joins that run as soon as its turn is up.
	QueuePosition       *int            `json:"queuePosition"`
	QueueHeld           bool            `json:"queueHeld"`
	SteerWhenReadyRunID *string         `json:"steerWhenReadyRunId"`
	FreshContext        bool            `json:"freshContext"`
	OutputSchema        json.RawMessage `json:"outputSchema,omitempty"`

	SourcePlanRef *PlanRef `json:"sourcePlanRef"` // the plan it implements
}

// Active reports a run that is under way.
func (r Run) Active() bool {
	switch r.Status {
	case "preparing", "starting", "running", "waiting":
		return true
	}
	return false
}

type RunAttempt struct {
	ID         string  `json:"id"`
	RunID      string  `json:"runId"`
	RootNodeID *string `json:"rootNodeId"`
	Status     string  `json:"status"`

	StartedModes *Modes `json:"startedModes"`
}

type RuntimeRequest struct {
	ID     string  `json:"id"`
	RunID  *string `json:"runId"`
	Kind   string  `json:"kind"`
	Status string  `json:"status"`
}

// TurnItem keeps the fields the timeline logic needs; Raw has the rest for
// rendering. Raw of a message or plan leaves out its text and markdown, which
// are only in Text and Markdown.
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
	CompletedAt *string         `json:"completedAt"`
	Title       string          `json:"title"`
	PlanID      string          `json:"planId"`   // plans only
	Markdown    string          `json:"markdown"` // proposed plans only
	Raw         json.RawMessage `json:"-"`

	ChildThreadID string `json:"childThreadId"` // subagents only

	MessageID string `json:"messageId"` // messages only
	CreatedBy string `json:"createdBy"`
	RequestID string `json:"requestId"` // requests only

	Rev uint64 `json:"-"` // tells one decode from another; 0 if never decoded

	Shown ToolShown `json:"-"` // read once here, as the timeline asks at every change
}

var itemRevs atomic.Uint64

func (t *TurnItem) UnmarshalJSON(b []byte) error {
	type plain TurnItem
	if err := json.Unmarshal(b, (*plain)(t)); err != nil {
		return err
	}
	switch t.Type {
	case "assistant_message", "user_message", "reasoning", "proposed_plan":
		t.Raw = withoutProse(b)
	default:
		t.Raw = append(json.RawMessage(nil), b...) // the decoder reuses b
	}
	t.Rev = itemRevs.Add(1)
	if t.Type == "dynamic_tool" && t.Status == "completed" {
		t.Shown = shownByTool(t.Raw)
	}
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
