package state

import (
	"encoding/json"
	"testing"
)

// The server follows its first snapshot with an enrichment snapshot that has
// no threads; it must not empty the thread list.
func TestEnrichmentSnapshotKeepsThreads(t *testing.T) {
	var s Shell
	full := `{"kind":"snapshot","snapshot":{"schemaVersion":2,"snapshotSequence":417,"archivedThreads":[],
		"projects":[{"id":"p1","title":"fcode","workspaceRoot":"/w"}],
		"threads":[{"id":"t1","projectId":"p1","title":"Fix history","status":"idle","activeRunId":null,"updatedAt":"2026-11-28T10:00:00.000Z"}]}}`
	enrich := `{"kind":"snapshot","resolvedRepositoryIdentityRoots":["/w"],"snapshot":{"schemaVersion":2,"snapshotSequence":417,
		"archivedThreads":[],"threads":[],"projects":[{"id":"p1","title":"fcode","workspaceRoot":"/w"}]}}`
	for _, raw := range []string{full, enrich} {
		if err := s.Apply(json.RawMessage(raw)); err != nil {
			t.Fatal(err)
		}
	}
	if len(s.Threads) != 1 || s.Threads[0].ID != "t1" || len(s.Projects) != 1 || s.Sequence != 417 {
		t.Fatalf("after enrichment: threads %+v, projects %d, sequence %d", s.Threads, len(s.Projects), s.Sequence)
	}

	// A later full snapshot (after a resnapshot) still replaces everything.
	if err := s.Apply(json.RawMessage(`{"kind":"snapshot","snapshot":{"snapshotSequence":420,"projects":[],"threads":[],"archivedThreads":[]}}`)); err != nil {
		t.Fatal(err)
	}
	if len(s.Threads) != 0 || s.Sequence != 420 {
		t.Fatalf("full snapshot did not replace: %+v", s)
	}
}
