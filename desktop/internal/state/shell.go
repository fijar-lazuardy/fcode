package state

import (
	"encoding/json"
	"fmt"
	"slices"
)

const SubscribeShellRPC = "orchestration.subscribeShell"

// Shell is the project and thread list. Ported from
// packages/client-runtime/src/state/shellReducer.ts applyShellStreamEvents.
type Shell struct {
	Sequence     int
	HasSnapshot  bool
	Synchronized bool
	Projects     []Project
	Threads      []ThreadSummary
}

// SubscribePayload resumes from the cursor once a snapshot is held. Without
// httpSnapshotFallback the server answers a gap with a socket snapshot.
func (s *Shell) SubscribePayload() any {
	if !s.HasSnapshot {
		return map[string]any{}
	}
	return map[string]any{"afterSequence": s.Sequence}
}

// Reset forgets the cursor so the next subscribe asks for a snapshot.
func (s *Shell) Reset() { s.HasSnapshot, s.Synchronized = false, false }

type shellItem struct {
	Kind     string `json:"kind"`
	Sequence int    `json:"sequence"`
	Snapshot *struct {
		SnapshotSequence int             `json:"snapshotSequence"`
		Projects         []Project       `json:"projects"`
		Threads          []ThreadSummary `json:"threads"`
		ArchivedThreads  []ThreadSummary `json:"archivedThreads"`
	} `json:"snapshot"`
	// Present only on an enrichment snapshot, which refreshes project
	// repository identities and carries no threads.
	ResolvedRoots *[]string       `json:"resolvedRepositoryIdentityRoots"`
	Location      string          `json:"location"`
	Project       json.RawMessage `json:"project"`
	ProjectID     string          `json:"projectId"`
	Thread        json.RawMessage `json:"thread"`
	ThreadID      string          `json:"threadId"`
}

func (s *Shell) Apply(raw json.RawMessage) error {
	var it shellItem
	if err := json.Unmarshal(raw, &it); err != nil {
		return fmt.Errorf("%w: shell item: %v", ErrResnapshot, err)
	}
	switch it.Kind {
	case "snapshot":
		if it.Snapshot == nil {
			return fmt.Errorf("%w: shell snapshot without body", ErrResnapshot)
		}
		if it.ResolvedRoots != nil && s.HasSnapshot {
			return nil // we keep no repository identities
		}
		s.Sequence = it.Snapshot.SnapshotSequence
		s.Projects = it.Snapshot.Projects
		threads := it.Snapshot.Threads
		if len(it.Snapshot.ArchivedThreads) > 0 {
			threads = append(threads, it.Snapshot.ArchivedThreads...)
		}
		s.Threads = threads
		s.markParents()
		s.HasSnapshot = true
		return nil
	case "synchronized":
		s.Synchronized = true
		return nil
	case "snapshot-required":
		return ErrResnapshot
	case "project.updated", "project.removed", "thread.updated", "thread.removed":
	default:
		return nil
	}
	if !s.HasSnapshot || it.Sequence <= s.Sequence {
		return nil
	}
	switch it.Kind {
	case "project.updated":
		var p Project
		if err := json.Unmarshal(it.Project, &p); err != nil {
			return fmt.Errorf("%w: project: %v", ErrResnapshot, err)
		}
		s.Projects = upsert(s.Projects, p, func(e Project) bool { return e.ID == p.ID })
	case "project.removed":
		s.Projects = slices.DeleteFunc(s.Projects, func(e Project) bool { return e.ID == it.ProjectID })
	case "thread.updated":
		var t ThreadSummary
		if err := json.Unmarshal(it.Thread, &t); err != nil {
			return fmt.Errorf("%w: thread: %v", ErrResnapshot, err)
		}
		switch it.Location {
		case "active", "archived":
			s.Threads = upsert(s.Threads, t, func(e ThreadSummary) bool { return e.ID == t.ID })
		default:
			s.Threads = slices.DeleteFunc(s.Threads, func(e ThreadSummary) bool { return e.ID == t.ID })
		}
	case "thread.removed":
		s.Threads = slices.DeleteFunc(s.Threads, func(e ThreadSummary) bool { return e.ID == it.ThreadID })
	}
	s.markParents()
	s.Sequence = it.Sequence
	return nil
}

func upsert[T any](items []T, item T, same func(T) bool) []T {
	if i := slices.IndexFunc(items, same); i >= 0 {
		items[i] = item
		return items
	}
	return append(items, item)
}
