package state

import (
	"encoding/json"
	"testing"
)

func TestShellThreadIndexStaysValidAcrossUpdatesAndRemovals(t *testing.T) {
	var s Shell
	snap := `{"kind":"snapshot","snapshot":{"snapshotSequence":1,
		"projects":[{"id":"p1","title":"App","workspaceRoot":"/w"}],
		"threads":[
			{"id":"t1","projectId":"p1","title":"Parent","status":"idle","updatedAt":"2026-12-01T10:00:00Z"},
			{"id":"t2","projectId":"p1","title":"Second","status":"idle","updatedAt":"2026-12-01T11:00:00Z"},
			{"id":"t3","projectId":"p1","title":"Third","status":"idle","updatedAt":"2026-12-01T12:00:00Z"},
			{"id":"c1","projectId":"p1","title":"Child","status":"running","updatedAt":"2026-12-01T12:00:00Z",
				"lineage":{"parentThreadId":"t1","relationshipToParent":"subagent"}}
		]}}`
	if err := s.Apply(json.RawMessage(snap)); err != nil {
		t.Fatal(err)
	}
	rev := s.Rev
	if th, ok := s.Thread("t2"); !ok || th.Title != "Second" {
		t.Fatalf("got %+v, %v", th, ok)
	}

	// Update in place.
	upd := `{"kind":"thread.updated","sequence":2,"location":"active",
		"thread":{"id":"t2","projectId":"p1","title":"Second v2","status":"idle","updatedAt":"2026-12-01T13:00:00Z"}}`
	if err := s.Apply(json.RawMessage(upd)); err != nil {
		t.Fatal(err)
	}
	if s.Rev <= rev {
		t.Fatal("Rev did not advance on thread.updated")
	}
	if !s.LastDelta.HadPrev || !s.LastDelta.HasNext || s.LastDelta.Prev.Title != "Second" || s.LastDelta.Next.Title != "Second v2" {
		t.Fatalf("unexpected LastDelta: %+v", s.LastDelta)
	}

	// Append a new thread and remove an earlier one to shift indices.
	add := `{"kind":"thread.updated","sequence":3,"location":"active",
		"thread":{"id":"t4","projectId":"p1","title":"Fourth","status":"idle","updatedAt":"2026-12-01T14:00:00Z"}}`
	if err := s.Apply(json.RawMessage(add)); err != nil {
		t.Fatal(err)
	}
	rem := `{"kind":"thread.removed","sequence":4,"threadId":"t2"}`
	if err := s.Apply(json.RawMessage(rem)); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Thread("t2"); ok {
		t.Fatal("removed thread still indexed")
	}
	for id, title := range map[string]string{"t1": "Parent", "t3": "Third", "t4": "Fourth", "c1": "Child"} {
		if th, ok := s.Thread(id); !ok || th.Title != title {
			t.Fatalf("lookup %s = (%+v, %v), want %q", id, th, ok, title)
		}
	}

	// Child index and AskingBelow reflect updates.
	childAsk := `{"kind":"thread.updated","sequence":5,"location":"active",
		"thread":{"id":"c1","projectId":"p1","title":"Child","status":"running","updatedAt":"2026-12-01T15:00:00Z",
			"lineage":{"parentThreadId":"t1","relationshipToParent":"subagent"},
			"pendingRuntimeRequest":{"id":"req1","kind":"approval"}}}`
	if err := s.Apply(json.RawMessage(childAsk)); err != nil {
		t.Fatal(err)
	}
	if got := s.Children("t1"); len(got) != 1 || got[0].ID != "c1" {
		t.Fatalf("Children(t1) = %+v", got)
	}
	if got := s.AskingBelow("t1"); len(got) != 1 || got[0].ID != "c1" {
		t.Fatalf("AskingBelow(t1) = %+v", got)
	}
	if p, _ := s.Thread("t1"); !p.ChildNeedsUser {
		t.Fatal("parent ChildNeedsUser not set")
	}

	// Full snapshot replacement sets LastDelta.Full with previous threads.
	snap2 := `{"kind":"snapshot","snapshot":{"snapshotSequence":10,"projects":[],"threads":[]}}`
	if err := s.Apply(json.RawMessage(snap2)); err != nil {
		t.Fatal(err)
	}
	if !s.LastDelta.Full || len(s.LastDelta.PrevAll) != 4 {
		t.Fatalf("replacement delta = full:%v prev:%d", s.LastDelta.Full, len(s.LastDelta.PrevAll))
	}
}

func TestThreadVisibleRevAgentReqCountAndParsedModel(t *testing.T) {
	th := NewThread("t1")
	snap := `{"kind":"snapshot","snapshotSequence":1,"projection":{
		"thread":{"id":"t1","title":"One","modelSelection":{"instanceId":"claude","model":"opus"}},
		"runs":[],"attempts":[],"runtimeRequests":[],
		"turnItems":[{"id":"i1","threadId":"t1","ordinal":1,"type":"assistant_message","status":"running","streaming":true,"text":"hi"}],
		"visibleTurnItems":[{"position":0,"visibility":"local","sourceThreadId":"t1","sourceItemId":"i1",
			"item":{"id":"i1","threadId":"t1","ordinal":1,"type":"assistant_message","status":"running","streaming":true,"text":"hi"}}],
		"plans":[],"messages":[]}}`
	if err := th.Apply(json.RawMessage(snap)); err != nil {
		t.Fatal(err)
	}
	if th.Info.ParsedModel.InstanceID != "claude" || th.Info.ParsedModel.Model != "opus" {
		t.Fatalf("ParsedModel = %+v", th.Info.ParsedModel)
	}
	if !th.AgentReqKnown || th.AgentReqCount != 0 {
		t.Fatalf("AgentReq = (%v, %d)", th.AgentReqKnown, th.AgentReqCount)
	}
	visRev := th.VisibleRev

	// Streaming text update keeps VisibleRev unchanged.
	tok := `{"kind":"event","sequence":2,"event":{"type":"turn-item.updated","threadId":"t1",
		"payload":{"id":"i1","threadId":"t1","ordinal":1,"type":"assistant_message","status":"running","streaming":true,"text":"hello world"}}}`
	if err := th.Apply(json.RawMessage(tok)); err != nil {
		t.Fatal(err)
	}
	if th.VisibleRev != visRev {
		t.Fatalf("VisibleRev changed on in-place text update: %d -> %d", visRev, th.VisibleRev)
	}

	// Adding a secret_request bumps VisibleRev and AgentReqCount.
	sec := `{"kind":"event","sequence":3,"event":{"type":"turn-item.updated","threadId":"t1",
		"payload":{"id":"s1","threadId":"t1","ordinal":2,"type":"secret_request","status":"pending","secretStatus":"pending"}}}`
	if err := th.Apply(json.RawMessage(sec)); err != nil {
		t.Fatal(err)
	}
	if th.VisibleRev <= visRev || th.AgentReqCount != 1 {
		t.Fatalf("after secret_request: VisibleRev=%d (was %d), AgentReqCount=%d", th.VisibleRev, visRev, th.AgentReqCount)
	}

	// Invalid modelSelection resets ParsedModel.
	badInfo := `{"kind":"event","sequence":4,"event":{"type":"thread.model-selection-updated","threadId":"t1",
		"payload":{"id":"t1","title":"One","modelSelection":"invalid"}}}`
	if err := th.Apply(json.RawMessage(badInfo)); err != nil {
		t.Fatal(err)
	}
	if th.Info.ParsedModel.InstanceID != "" || th.Info.ParsedModel.Model != "" {
		t.Fatalf("invalid modelSelection left ParsedModel=%+v", th.Info.ParsedModel)
	}
}
