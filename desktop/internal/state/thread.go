package state

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

const (
	SubscribeThreadRPC     = "orchestration.subscribeThread"
	GetThreadProjectionRPC = "orchestration.getThreadProjection"
)

// Thread is one thread's projection, limited to what the desktop renders.
// Ported from packages/client-runtime/src/state/orchestrationV2Projection.ts
// for full (unbounded) snapshots.
type Thread struct {
	ID              string
	Sequence        int
	HasSnapshot     bool
	SnapshotCount   uint64 // bumped on each applied snapshot
	Synchronized    bool
	Info            ThreadInfo
	Runs            []Run
	Attempts        []RunAttempt
	RuntimeRequests []RuntimeRequest
	TurnItems       []TurnItem
	Visible         []Row
	VisibleRev      uint64 // bumped when Visible changes shape, item type, or ToolShown
	AgentReqKnown   bool
	AgentReqCount   int
	Plans           []Plan // kind proposed_plan only
	Subagents       []Subagent

	// What the queue above the composer needs; see queue.go.
	Messages         []UserMessage // role user only
	ProviderSessions []ProviderSession
	ProviderThreads  []ProviderThread
	ProviderTurns    []ProviderTurn

	size    int64 // ApproxBytes, as of sizedAt
	sizedAt [2]uint64
}

func NewThread(id string) *Thread { return &Thread{ID: id} }

func (t *Thread) SubscribePayload() any {
	p := map[string]any{"threadId": t.ID}
	if t.HasSnapshot {
		p["afterSequence"] = t.Sequence
	}
	return p
}

func (t *Thread) Reset() { t.HasSnapshot, t.Synchronized = false, false }

// ActiveRun is the newest run under way, or nil. Queued runs only wait: they
// have higher ordinals, but the server cannot stop or steer them.
func (t *Thread) ActiveRun() *Run {
	for i := len(t.Runs) - 1; i >= 0; i-- {
		if t.Runs[i].Active() {
			return &t.Runs[i]
		}
	}
	return nil
}

type projection struct {
	Thread          ThreadInfo       `json:"thread"`
	Runs            []Run            `json:"runs"`
	Attempts        []RunAttempt     `json:"attempts"`
	RuntimeRequests []RuntimeRequest `json:"runtimeRequests"`
	TurnItems       []TurnItem       `json:"turnItems"`
	Visible         []Row            `json:"visibleTurnItems"`
	Plans           []Plan           `json:"plans"`
	Subagents       []Subagent       `json:"subagents"`

	Messages         []UserMessage     `json:"messages"`
	ProviderSessions []ProviderSession `json:"providerSessions"`
	ProviderThreads  []ProviderThread  `json:"providerThreads"`
	ProviderTurns    []ProviderTurn    `json:"providerTurns"`
}

type threadItem struct {
	Kind             string      `json:"kind"`
	Sequence         int         `json:"sequence"`
	SnapshotSequence int         `json:"snapshotSequence"`
	Projection       *projection `json:"projection"`
	Event            struct {
		Type     string          `json:"type"`
		ThreadID string          `json:"threadId"`
		Payload  json.RawMessage `json:"payload"`
	} `json:"event"`
}

// DecodeThreadProjection decodes a standalone orchestration.getThreadProjection
// payload into a Thread snapshot.
func DecodeThreadProjection(id string, raw json.RawMessage) (*Thread, error) {
	var p projection
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	t := NewThread(id)
	t.applyProjection(0, &p)
	return t, nil
}

func (t *Thread) applyProjection(snapshotSequence int, p *projection) {
	t.Sequence = snapshotSequence
	t.Info, t.Runs, t.Attempts, t.RuntimeRequests = p.Thread, p.Runs, p.Attempts, p.RuntimeRequests
	// Copied to size: the decoder leaves up to as much again spare.
	t.TurnItems, t.Visible = slices.Clone(p.TurnItems), slices.Clone(p.Visible)
	shareItems(t.Visible, t.TurnItems)
	t.VisibleRev++
	t.AgentReqKnown, t.AgentReqCount = true, 0
	for i := range t.TurnItems {
		if isAgentRequestType(t.TurnItems[i].Type) {
			t.AgentReqCount++
		}
	}
	t.Plans = keep(p.Plans, func(p Plan) bool { return p.Kind == "proposed_plan" })
	t.Subagents = p.Subagents
	t.Messages = keep(p.Messages, func(m UserMessage) bool { return m.Role == "user" })
	t.ProviderSessions, t.ProviderThreads, t.ProviderTurns = p.ProviderSessions, p.ProviderThreads, p.ProviderTurns
	t.HasSnapshot = true
	t.SnapshotCount++
}

// shareItems has a row hold the item of the list where the snapshot sent the
// same one twice, so that its text is kept once. Inherited and synthetic rows
// have items of their own.
func shareItems(rows []Row, items []TurnItem) {
	type key struct{ thread, id string }
	at := make(map[key]int, len(items))
	for i := range items {
		at[key{items[i].ThreadID, items[i].ID}] = i
	}
	for r := range rows {
		row := &rows[r].Item
		if i, ok := at[key{row.ThreadID, row.ID}]; ok && bytes.Equal(row.Raw, items[i].Raw) &&
			row.Text == items[i].Text && row.Markdown == items[i].Markdown {
			*row = items[i]
		}
	}
}

// keep copies the wanted elements, so that the rest are not kept alive.
func keep[T any](list []T, wanted func(T) bool) []T {
	n := 0
	for _, v := range list {
		if wanted(v) {
			n++
		}
	}
	if n == 0 {
		return nil
	}
	out := make([]T, 0, n)
	for _, v := range list {
		if wanted(v) {
			out = append(out, v)
		}
	}
	return out
}

// ApproxBytes is about what the thread holds in text, which is most of it. It
// is counted again only after a change.
func (t *Thread) ApproxBytes() int64 {
	at := [2]uint64{uint64(t.Sequence), t.VisibleRev}
	if t.sizedAt == at && t.size > 0 {
		return t.size
	}
	var n int
	item := func(it *TurnItem) { n += len(it.Text) + len(it.Markdown) + len(it.Raw) }
	counted := make(map[uint64]bool, len(t.TurnItems))
	for i := range t.TurnItems {
		item(&t.TurnItems[i])
		counted[t.TurnItems[i].Rev] = true
	}
	for i := range t.Visible {
		if rev := t.Visible[i].Item.Rev; rev == 0 || !counted[rev] {
			item(&t.Visible[i].Item)
		}
	}
	for _, p := range t.Plans {
		n += len(p.Markdown)
	}
	for _, m := range t.Messages {
		n += len(m.Text)
		for _, a := range m.Attachments {
			n += len(a)
		}
		for _, r := range m.Context.Records {
			n += len(r)
		}
	}
	t.sizedAt, t.size = at, int64(n)
	return t.size
}

func (t *Thread) Apply(raw json.RawMessage) error {
	var it threadItem
	if err := json.Unmarshal(raw, &it); err != nil {
		return fmt.Errorf("%w: thread item: %v", ErrResnapshot, err)
	}
	switch it.Kind {
	case "snapshot":
		if it.Projection == nil {
			return fmt.Errorf("%w: thread snapshot without projection", ErrResnapshot)
		}
		t.applyProjection(it.SnapshotSequence, it.Projection)
		return nil
	case "synchronized":
		t.Synchronized = true
		return nil
	case "event":
	default:
		return nil
	}
	// Replayed events at or before the cursor are already applied.
	if !t.HasSnapshot || it.Sequence <= t.Sequence {
		return nil
	}
	if it.Event.ThreadID == t.ID {
		if err := t.applyEvent(it.Event.Type, it.Event.Payload); err != nil {
			return fmt.Errorf("%w: %s: %v", ErrResnapshot, it.Event.Type, err)
		}
	}
	// Events we do not render, including types newer than this client, still advance the cursor.
	t.Sequence = it.Sequence
	return nil
}

func (t *Thread) applyEvent(typ string, payload json.RawMessage) error {
	switch typ {
	case "thread.created", "thread.archived", "thread.unarchived", "thread.deleted",
		"thread.settled", "thread.unsettled", "thread.snoozed", "thread.unsnoozed",
		"thread.auto-settle-set", "thread.pinned", "thread.unpinned", "thread.pin-reordered",
		"thread.active-reordered", "thread.metadata-updated", "thread.pull-request-synced",
		"thread.issue-synced", "thread.runtime-mode-updated", "thread.interaction-mode-updated",
		"thread.model-selection-updated", "thread.provider-switched", "thread.guest-share-updated",
		"thread.visited", "thread.tags-updated", "thread.marked-unread":
		var info ThreadInfo
		if err := json.Unmarshal(payload, &info); err != nil {
			return err
		}
		t.Info = info

	case "run.created", "run.updated":
		var run Run
		if err := json.Unmarshal(payload, &run); err != nil {
			return err
		}
		i := slices.IndexFunc(t.Runs, func(r Run) bool { return r.ID == run.ID })
		wasQueued := i >= 0 && t.Runs[i].Status == "queued"
		t.Runs = upsert(t.Runs, run, func(r Run) bool { return r.ID == run.ID })
		t.Visible = t.activeVisible()
		if wasQueued && run.Status != "queued" {
			t.restoreQueuedUserItems(run.ID)
		}

	case "run-attempt.created", "run-attempt.updated":
		var a RunAttempt
		if err := json.Unmarshal(payload, &a); err != nil {
			return err
		}
		t.Attempts = upsert(t.Attempts, a, func(e RunAttempt) bool { return e.ID == a.ID })
		t.Visible = t.activeVisible()

	case "runtime-request.updated":
		var r RuntimeRequest
		if err := json.Unmarshal(payload, &r); err != nil {
			return err
		}
		t.RuntimeRequests = upsert(t.RuntimeRequests, r, func(e RuntimeRequest) bool { return e.ID == r.ID })

	case "plan.updated":
		var p Plan
		if err := json.Unmarshal(payload, &p); err != nil {
			return err
		}
		if p.Kind == "proposed_plan" {
			t.Plans = upsert(t.Plans, p, func(o Plan) bool { return o.ID == p.ID })
		}

	case "subagent.created", "subagent.updated":
		var sub Subagent
		if err := json.Unmarshal(payload, &sub); err != nil {
			return err
		}
		t.Subagents = upsert(t.Subagents, sub, func(s Subagent) bool { return s.ID == sub.ID })

	case "turn-item.updated":
		var item TurnItem
		if err := json.Unmarshal(payload, &item); err != nil {
			return err
		}
		if knownTurnItemTypes[item.Type] {
			t.applyTurnItem(item)
		}

	default:
		return t.applyQueueEvent(typ, payload)
	}
	return nil
}

// Upstream skips a turn-item.updated whose item type it does not know.
var knownTurnItemTypes = map[string]bool{
	"notification": true, "user_message": true, "assistant_message": true, "reasoning": true,
	"proposed_plan": true, "todo_list": true, "user_input_request": true, "file_change": true,
	"command_execution": true, "file_search": true, "web_search": true, "approval_request": true,
	"checkpoint": true, "run_interrupt_request": true, "run_interrupt_result": true,
	"system_notice": true, "error": true, "compaction": true, "handoff": true, "fork": true,
	"thread_created": true, "secret_request": true, "link_request": true, "feedback_request": true,
	"subagent": true, "dynamic_tool": true,
}

func (t *Thread) applyTurnItem(item TurnItem) {
	// Streamed updates land on the newest items, so search from the end.
	i := len(t.TurnItems) - 1
	for i >= 0 && t.TurnItems[i].ID != item.ID {
		i--
	}
	var previousType string
	if i == -1 {
		t.TurnItems = append(t.TurnItems, item)
	} else {
		previousType = t.TurnItems[i].Type
		t.TurnItems[i] = item
	}
	if isAgentRequestType(previousType) {
		t.AgentReqCount--
	}
	if isAgentRequestType(item.Type) {
		t.AgentReqCount++
	}
	// Only interrupt requests change another item's visibility.
	if item.Type == "run_interrupt_request" || previousType == "run_interrupt_request" {
		t.Visible = t.activeVisible()
		t.VisibleRev++
	}
	if t.visibility()(item) {
		var changed bool
		t.Visible, changed = upsertVisible(t.Visible, item)
		if changed {
			t.VisibleRev++
		}
	} else {
		var changed bool
		t.Visible, changed = removeVisible(t.Visible, item.ID)
		if changed {
			t.VisibleRev++
		}
	}
}

func isAgentRequestType(typ string) bool {
	return typ == "secret_request" || typ == "link_request"
}

// A user item retained for a queued run stays hidden until the run leaves the queue.
func (t *Thread) restoreQueuedUserItems(runID string) {
	visible := t.visibility()
	for _, item := range t.TurnItems {
		if item.RunID == nil || *item.RunID != runID || item.Type != "user_message" || item.InputIntent != "queued_turn" {
			continue
		}
		if visible(item) {
			var changed bool
			t.Visible, changed = upsertVisible(t.Visible, item)
			if changed {
				t.VisibleRev++
			}
		}
	}
}

func (t *Thread) activeVisible() []Row {
	visible := t.visibility()
	kept := t.Visible[:0:0]
	for _, row := range t.Visible {
		if row.Visibility != "local" || visible(row.Item) {
			kept = append(kept, row)
		}
	}
	t.VisibleRev++
	return renumber(kept)
}

// visibility ports createOrchestrationV2TurnItemVisibility from
// packages/shared/src/orchestrationV2Timeline.ts.
func (t *Thread) visibility() func(TurnItem) bool {
	hidden := map[string]string{} // run id -> rolled_back, queued or cancelled
	for _, r := range t.Runs {
		held := r.Status == "queued" || (r.Status == "cancelled" && r.StartedAt == nil)
		if r.Status == "rolled_back" || held {
			hidden[r.ID] = r.Status
		} else {
			delete(hidden, r.ID)
		}
	}
	superseded := map[string]map[string]bool{} // run id -> root node ids
	for _, a := range t.Attempts {
		if a.Status != "superseded" || a.RootNodeID == nil {
			continue
		}
		if superseded[a.RunID] == nil {
			superseded[a.RunID] = map[string]bool{}
		}
		superseded[a.RunID][*a.RootNodeID] = true
	}
	interruptRuns := map[string]bool{}
	for _, it := range t.TurnItems {
		if it.Type == "run_interrupt_request" && it.RunID != nil {
			interruptRuns[*it.RunID] = true
		}
	}
	return func(item TurnItem) bool {
		if item.RunID == nil {
			return true
		}
		switch hidden[*item.RunID] {
		case "rolled_back":
			return false
		case "queued", "cancelled":
			if item.Type == "user_message" && item.InputIntent == "queued_turn" {
				return false
			}
		}
		// Hide legacy plain-steer results of a superseded attempt with no matching request.
		return !(item.Type == "run_interrupt_result" && item.NodeID != nil &&
			superseded[*item.RunID][*item.NodeID] && !interruptRuns[*item.RunID])
	}
}

func upsertVisible(rows []Row, item TurnItem) ([]Row, bool) {
	index := len(rows) - 1
	for index >= 0 && rows[index].SourceItemID != item.ID {
		index--
	}
	next := Row{Visibility: "local", SourceThreadID: item.ThreadID, SourceItemID: item.ID, Item: item}
	if index >= 0 {
		prev := rows[index]
		if prev.Visibility == "local" && prev.SourceThreadID == next.SourceThreadID && prev.Item.Ordinal == item.Ordinal {
			shapeChanged := prev.Item.Type != item.Type || prev.Item.Shown != item.Shown
			next.Position = prev.Position
			rows[index] = next
			return rows, shapeChanged
		}
	}
	// Insert before the first later local row, as if the old row were removed first.
	insertion := len(rows)
	for c, row := range rows {
		if c != index && row.Visibility == "local" &&
			(row.Item.Ordinal > item.Ordinal || (row.Item.Ordinal == item.Ordinal && strings.Compare(row.Item.ID, item.ID) > 0)) {
			insertion = c
			break
		}
	}
	updated := make([]Row, 0, len(rows)+1)
	for source, row := range rows {
		if source == insertion {
			updated = append(updated, next)
		}
		if source != index {
			updated = append(updated, row)
		}
	}
	if insertion == len(rows) {
		updated = append(updated, next)
	}
	return renumber(updated), true
}

func removeVisible(rows []Row, itemID string) ([]Row, bool) {
	i := slices.IndexFunc(rows, func(r Row) bool { return r.SourceItemID == itemID })
	if i == -1 {
		return rows, false
	}
	return renumber(slices.Delete(rows, i, i+1)), true
}

func renumber(rows []Row) []Row {
	for i := range rows {
		rows[i].Position = i
	}
	return rows
}
