package state

import "slices"

// Lineage is where a thread came from. Older servers send none.
type Lineage struct {
	ParentThreadID       string `json:"parentThreadId"`
	RelationshipToParent string `json:"relationshipToParent"` // fork, subagent or ""
	SideChat             bool   `json:"sideChat"`
	WorkflowStep         bool   `json:"workflowStep"`
}

// IsListed is isListedThreadLineage in packages/contracts/src/orchestrationV2.ts:
// other threads show under their parent, never in thread lists.
func (t ThreadSummary) IsListed() bool {
	return t.Lineage.RelationshipToParent != "subagent" && !t.Lineage.SideChat && !t.Lineage.WorkflowStep
}

// TakesSideChats is the rule in apps/server/src/orchestration-v2/ThreadForkService.ts:
// a side chat, a subagent and a task from another server start none.
func (t ThreadSummary) TakesSideChats() bool { return t.IsListed() && t.DelegatedFrom == nil }

// IsNativeSubagent reports a conversation its provider owns
// (isProviderNativeSubagentThread): the server refuses messages to it, and its
// requests are asked on the parent.
func (t ThreadSummary) IsNativeSubagent() bool {
	return t.Lineage.RelationshipToParent == "subagent" && t.CreationSource == "provider"
}

// NeedsUser reports a request on the thread or below it.
func (t ThreadSummary) NeedsUser() bool { return t.PendingRuntimeRequest != nil || t.ChildNeedsUser }

// AsksParent reports a request of a child thread that can be answered from its
// parent, as asksParent does in packages/client-runtime/src/state/threadShell.ts.
// A question outlives a subagent's run, but then nothing waits on the answer.
func (t ThreadSummary) AsksParent() bool {
	if t.IsListed() || t.PendingRuntimeRequest == nil || t.PendingRuntimeRequest.Kind == "auth_refresh" {
		return false
	}
	return t.Lineage.RelationshipToParent != "subagent" || !t.IsNativeSubagent() && t.HasLiveRun()
}

// AsksUser is AsksParent without the questions of subagents, which the agent
// that started them answers.
func (t ThreadSummary) AsksUser() bool {
	return t.AsksParent() && (t.PendingRuntimeRequest.Kind != "user_input" || t.PendingRuntimeRequest.UserOnly ||
		t.Lineage.RelationshipToParent != "subagent")
}

func (t ThreadSummary) HasLiveRun() bool {
	return t.ActivityRunStatus != nil || Run{Status: t.Status}.Active()
}

// above lists the places in Threads of a thread's parent, its parent and so
// on, up to the first listed one.
func (s *Shell) above(t ThreadSummary) []int {
	var out []int
	for !t.IsListed() {
		i := slices.IndexFunc(s.Threads, func(p ThreadSummary) bool { return p.ID == t.Lineage.ParentThreadID })
		if i < 0 || slices.Contains(out, i) {
			break
		}
		out, t = append(out, i), s.Threads[i]
	}
	return out
}

// ListedAncestor is the thread whose row stands for t in thread lists: t
// itself if it is listed or no listed thread leads to it.
func (s *Shell) ListedAncestor(t ThreadSummary) ThreadSummary {
	if up := s.above(t); len(up) > 0 && s.Threads[up[len(up)-1]].IsListed() {
		return s.Threads[up[len(up)-1]]
	}
	return t
}

// AskingBelow lists the threads anywhere below a thread that ask through it.
func (s *Shell) AskingBelow(id string) []ThreadSummary {
	var out []ThreadSummary
	for _, t := range s.Threads {
		if t.ID != id && t.AsksParent() && slices.ContainsFunc(s.above(t), func(i int) bool { return s.Threads[i].ID == id }) {
			out = append(out, t)
		}
	}
	return out
}

func (s *Shell) markParents() {
	for i := range s.Threads {
		s.Threads[i].ChildNeedsUser = false
	}
	for _, t := range s.Threads {
		if t.AsksUser() {
			for _, i := range s.above(t) {
				s.Threads[i].ChildNeedsUser = true
			}
		}
	}
}
