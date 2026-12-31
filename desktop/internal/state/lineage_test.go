package state

import (
	"encoding/json"
	"testing"
)

// A server from before lineage, or one that sends null, must not lose its threads.
func TestThreadsWithoutLineageAreListed(t *testing.T) {
	for _, raw := range []string{`{"id":"a"}`, `{"id":"a","lineage":null}`, `{"id":"a","lineage":{"parentThreadId":null,"relationshipToParent":null,"rootThreadId":"a"}}`} {
		var s ThreadSummary
		if err := json.Unmarshal([]byte(raw), &s); err != nil || !s.IsListed() {
			t.Errorf("%s: listed %v, err %v", raw, s.IsListed(), err)
		}
	}
}

// A corrupt chain of parents must not hang the client.
func TestALoopOfParentsEnds(t *testing.T) {
	var s Shell
	if err := s.Apply([]byte(`{"kind":"snapshot","snapshot":{"snapshotSequence":1,"threads":[
		{"id":"a","status":"waiting","pendingRuntimeRequest":{"id":"q","kind":"command"},"lineage":{"parentThreadId":"b","relationshipToParent":"subagent"}},
		{"id":"b","lineage":{"parentThreadId":"a","relationshipToParent":"subagent"}}]}}`)); err != nil {
		t.Fatal(err)
	}
	if up := s.ListedAncestor(s.Threads[0]); up.ID != "a" {
		t.Fatalf("ancestor %q", up.ID)
	}
}
