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

// A thread the server pins carries pinnedAt; the shell stream moves an
// archived thread with location "archive".
func TestPinAndArchiveFieldsDecode(t *testing.T) {
	var s Shell
	if err := s.Apply(json.RawMessage(`{"kind":"snapshot","snapshot":{"snapshotSequence":1,"projects":[{"id":"p1","title":"App","workspaceRoot":"/w"}],
		"threads":[{"id":"t1","projectId":"p1","title":"Fix","status":"idle","updatedAt":"2026-12-01T10:00:00.000Z","pinnedAt":"2026-12-02T09:00:00.000Z"},
		{"id":"t2","projectId":"p1","title":"Older","status":"idle","updatedAt":"2026-11-28T10:00:00.000Z"}]}}`)); err != nil {
		t.Fatal(err)
	}
	if s.Threads[0].PinnedAt == nil || *s.Threads[0].PinnedAt != "2026-12-02T09:00:00.000Z" {
		t.Fatalf("pinnedAt %v", s.Threads[0].PinnedAt)
	}
	if s.Threads[1].PinnedAt != nil {
		t.Fatalf("unpinned thread has pinnedAt %v", *s.Threads[1].PinnedAt)
	}
	err := s.Apply(json.RawMessage(`{"kind":"thread.updated","sequence":2,"location":"archive",
		"thread":{"id":"t2","projectId":"p1","title":"Older","status":"idle","updatedAt":"2026-11-28T10:00:00.000Z"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Threads) != 1 || s.Threads[0].ID != "t1" {
		t.Fatalf("archive did not drop the thread: %+v", s.Threads)
	}

	var arch ArchivedShell
	raw := `{"projects":[{"id":"p1","title":"App","workspaceRoot":"/w"}],
		"threads":[{"id":"t2","projectId":"p1","title":"Older","status":"idle","updatedAt":"2026-11-28T10:00:00.000Z","archivedAt":"2026-12-03T08:00:00.000Z"}]}`
	if err := json.Unmarshal(json.RawMessage(raw), &arch); err != nil {
		t.Fatal(err)
	}
	if arch.Threads[0].ArchivedAt != "2026-12-03T08:00:00.000Z" || arch.Threads[0].Title != "Older" || len(arch.Projects) != 1 {
		t.Fatalf("archived snapshot %+v", arch)
	}
}
