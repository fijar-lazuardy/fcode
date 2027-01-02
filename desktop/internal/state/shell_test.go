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
		"projects":[{"id":"p1","title":"lokal","workspaceRoot":"/w"}],
		"threads":[{"id":"t1","projectId":"p1","title":"Fix history","status":"idle","activeRunId":null,"updatedAt":"2026-11-28T10:00:00.000Z"}]}}`
	enrich := `{"kind":"snapshot","resolvedRepositoryIdentityRoots":["/w"],"snapshot":{"schemaVersion":2,"snapshotSequence":417,
		"archivedThreads":[],"threads":[],"projects":[{"id":"p1","title":"lokal","workspaceRoot":"/w"}]}}`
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

func TestEnrichmentSnapshotUpdatesRepositoryIdentity(t *testing.T) {
	var s Shell
	full := `{"kind":"snapshot","snapshot":{"schemaVersion":2,"snapshotSequence":10,"archivedThreads":[],
		"projects":[{"id":"p1","title":"lokal","workspaceRoot":"/w"},{"id":"p2","title":"other","workspaceRoot":"/o"}],
		"threads":[{"id":"t1","projectId":"p1","title":"Keep me","status":"idle","updatedAt":"2026-11-28T10:00:00.000Z"}]}}`
	enrich := `{"kind":"snapshot","resolvedRepositoryIdentityRoots":["/w"],"snapshot":{"schemaVersion":2,"snapshotSequence":10,
		"archivedThreads":[],"threads":[],
		"projects":[{"id":"p1","title":"lokal","workspaceRoot":"/w","repositoryIdentity":{"canonicalKey":"github.com/fork/lokal","displayName":"fork/lokal","origin":{"canonicalKey":"github.com/upstream/lokal"}}},
			{"id":"p2","title":"other","workspaceRoot":"/o","repositoryIdentity":{"canonicalKey":"github.com/org/other"}}]}}`
	if err := s.Apply(json.RawMessage(full)); err != nil {
		t.Fatal(err)
	}
	revBefore := s.Rev
	if err := s.Apply(json.RawMessage(enrich)); err != nil {
		t.Fatal(err)
	}
	if s.Rev == revBefore {
		t.Fatal("expected Rev to bump after identity enrichment")
	}
	if len(s.Threads) != 1 || s.Threads[0].ID != "t1" {
		t.Fatalf("enrichment altered threads: %+v", s.Threads)
	}
	if got := s.Projects[0].RepoKey(); got != "github.com/upstream/lokal" {
		t.Fatalf("p1 RepoKey = %q, want origin canonical key", got)
	}
	if got := s.Projects[1].RepoKey(); got != "github.com/org/other" {
		t.Fatalf("p2 RepoKey = %q, want canonical key", got)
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
}

func TestNotificationShellFieldsAndHoldsCompletion(t *testing.T) {
	var s Shell
	raw := `{"kind":"snapshot","snapshot":{"snapshotSequence":1,"projects":[{"id":"p1","title":"App","workspaceRoot":"/w"}],
		"threads":[
			{"id":"t1","projectId":"p1","title":"Work","status":"completed","updatedAt":"2026-12-01T10:00:00.000Z",
				"latestRunStopRequested":true,"latestRunBackgroundWake":true,"hasActionableProposedPlan":true,
				"pendingBackgroundTasks":[{"taskId":"sub-1","kind":"subagent","description":"Run tests"}]},
			{"id":"t2","projectId":"p1","title":"BG","status":"completed","updatedAt":"2026-12-01T10:00:00.000Z",
				"pendingBackgroundTasks":[{"taskId":"bg-1","kind":"background_task"}]},
			{"id":"t3","projectId":"p1","title":"Cmd","status":"completed","updatedAt":"2026-12-01T10:00:00.000Z",
				"pendingBackgroundTasks":[{"taskId":"cmd-1","kind":"command"}]},
			{"id":"t4","projectId":"p1","title":"AwaitedCmd","status":"completed","updatedAt":"2026-12-01T10:00:00.000Z",
				"pendingBackgroundTasks":[{"taskId":"cmd-2","kind":"command","awaited":true}]},
			{"id":"t5","projectId":"p1","title":"WakeMon","status":"completed","updatedAt":"2026-12-01T10:00:00.000Z",
				"latestRunBackgroundWake":true,
				"pendingBackgroundTasks":[{"taskId":"mon-1","kind":"monitor"}]},
			{"id":"t6","projectId":"p1","title":"MonNoWake","status":"completed","updatedAt":"2026-12-01T10:00:00.000Z",
				"latestRunBackgroundWake":false,
				"pendingBackgroundTasks":[{"taskId":"mon-2","kind":"monitor"}]},
			{"id":"t7","projectId":"p1","title":"PRWatchWake","status":"completed","updatedAt":"2026-12-01T10:00:00.000Z",
				"latestRunBackgroundWake":true,
				"pendingBackgroundTasks":[{"taskId":"pull-request-watch:github.com/o/r#1","kind":"monitor"}]},
			{"id":"t8","projectId":"p1","title":"PRWatchAwaited","status":"completed","updatedAt":"2026-12-01T10:00:00.000Z",
				"latestRunBackgroundWake":true,
				"pendingBackgroundTasks":[{"taskId":"pull-request-watch:github.com/o/r#2","kind":"monitor","awaited":true}]},
			{"id":"t9","projectId":"p1","title":"Legacy","status":"completed","updatedAt":"2026-12-01T10:00:00.000Z"}
		]}}`
	if err := s.Apply(json.RawMessage(raw)); err != nil {
		t.Fatal(err)
	}
	t1, _ := s.Thread("t1")
	if !t1.LatestRunStopRequested || !t1.LatestRunBackgroundWake || !t1.HasActionableProposedPlan {
		t.Fatalf("flags not decoded: %+v", t1)
	}
	if len(t1.PendingBackgroundTasks) != 1 || t1.PendingBackgroundTasks[0].Description != "Run tests" {
		t.Fatalf("pending tasks not decoded: %+v", t1.PendingBackgroundTasks)
	}
	cases := []struct {
		id        string
		wantBG    bool
		wantMon   bool
		wantHolds bool
	}{
		{"t1", true, false, true},
		{"t2", true, false, true},
		{"t3", false, false, false},
		{"t4", true, false, true},
		{"t5", false, true, true},
		{"t6", false, false, false},
		{"t7", false, false, false},
		{"t8", true, false, true},
		{"t9", false, false, false},
	}
	for _, tc := range cases {
		th, ok := s.Thread(tc.id)
		if !ok {
			t.Fatalf("missing %s", tc.id)
		}
		if th.BackgroundWorkHoldsCompletion() != tc.wantBG ||
			th.MonitorHoldsWakeCompletion() != tc.wantMon ||
			th.HoldsCompletion() != tc.wantHolds {
			t.Errorf("%s: bg=%v mon=%v holds=%v, want %v/%v/%v",
				tc.id, th.BackgroundWorkHoldsCompletion(), th.MonitorHoldsWakeCompletion(), th.HoldsCompletion(),
				tc.wantBG, tc.wantMon, tc.wantHolds)
		}
	}
}

func TestDecodeThreadProjection(t *testing.T) {
	raw := json.RawMessage(`{
		"thread":{"id":"t1","projectId":"p1","title":"Hello"},
		"runs":[{"id":"r1","ordinal":1,"status":"completed"}],
		"attempts":[],
		"runtimeRequests":[{"id":"q1","kind":"command","status":"pending"}],
		"turnItems":[
			{"id":"i1","type":"assistant_message","threadId":"t1","runId":"r1","status":"completed","text":"All done."},
			{"id":"i2","type":"approval_request","threadId":"t1","requestId":"q1","requestKind":"command","prompt":"go test ./..."}
		],
		"visibleTurnItems":[],
		"plans":[{"id":"pl1","threadId":"t1","runId":"r1","kind":"proposed_plan","status":"active","markdown":"# Ship it\n\nDetails"}],
		"subagents":[],
		"messages":[],
		"providerSessions":[],
		"providerThreads":[],
		"providerTurns":[]
	}`)
	th, err := DecodeThreadProjection("t1", raw)
	if err != nil {
		t.Fatal(err)
	}
	if !th.HasSnapshot || th.ID != "t1" || th.Info.Title != "Hello" || len(th.TurnItems) != 2 || len(th.Plans) != 1 || len(th.RuntimeRequests) != 1 {
		t.Fatalf("unexpected decoded thread: %+v", th)
	}
}
