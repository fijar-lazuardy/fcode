package state

import (
	"encoding/json"
	"fmt"
	"slices"
)

const SubscribeShellRPC = "orchestration.subscribeShell"

// ShellDelta describes the thread change made by the most recent Apply call.
type ShellDelta struct {
	Full             bool
	PrevAll          []ThreadSummary
	Prev, Next       ThreadSummary
	HadPrev, HasNext bool
}

// Shell is the project and thread list. Ported from
// packages/client-runtime/src/state/shellReducer.ts applyShellStreamEvents.
type Shell struct {
	Sequence     int
	Rev          uint64 // bumped whenever Projects or Threads change
	HasSnapshot  bool
	Synchronized bool
	Projects     []Project
	Threads      []ThreadSummary
	LastDelta    ShellDelta

	threadIdx map[string]int
	children  map[string][]int // parent thread ID -> indices of unlisted children in Threads
}

// Thread looks up a thread summary by ID in O(1) once populated by Apply.
func (s *Shell) Thread(id string) (ThreadSummary, bool) {
	if i := s.threadIndex(id); i >= 0 {
		return s.Threads[i], true
	}
	return ThreadSummary{}, false
}

func (s *Shell) threadIndex(id string) int {
	if s.threadIdx != nil {
		if i, ok := s.threadIdx[id]; ok && i < len(s.Threads) && s.Threads[i].ID == id {
			return i
		}
		return -1
	}
	return slices.IndexFunc(s.Threads, func(e ThreadSummary) bool { return e.ID == id })
}

func (s *Shell) rebuildThreadIdx() {
	idx := make(map[string]int, len(s.Threads))
	for i := range s.Threads {
		idx[s.Threads[i].ID] = i
	}
	s.threadIdx = idx
}

func (s *Shell) upsertThread(t ThreadSummary) {
	if i := s.threadIndex(t.ID); i >= 0 {
		s.Threads[i] = t
		return
	}
	if s.threadIdx == nil {
		s.rebuildThreadIdx()
	}
	s.threadIdx[t.ID] = len(s.Threads)
	s.Threads = append(s.Threads, t)
}

// Add holds a thread asked for on its own, such as an archived one, which the
// server leaves out of the list.
func (s *Shell) Add(t ThreadSummary) {
	if s.threadIndex(t.ID) >= 0 {
		return
	}
	s.upsertThread(t)
	s.markParents()
	s.Rev++
}

func (s *Shell) deleteThread(id string) {
	i := s.threadIndex(id)
	if i < 0 {
		return
	}
	s.Threads = slices.Delete(s.Threads, i, i+1)
	if s.threadIdx != nil {
		delete(s.threadIdx, id)
		for j := i; j < len(s.Threads); j++ {
			s.threadIdx[s.Threads[j].ID] = j
		}
	}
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
func (s *Shell) Reset() { s.HasSnapshot, s.Synchronized = false, false; s.Rev++ }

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
	s.LastDelta = ShellDelta{}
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
			byID := make(map[string]Project, len(it.Snapshot.Projects))
			for _, p := range it.Snapshot.Projects {
				byID[p.ID] = p
			}
			resolved := make(map[string]bool, len(*it.ResolvedRoots))
			for _, r := range *it.ResolvedRoots {
				resolved[r] = true
			}
			changed := false
			for i := range s.Projects {
				if p, ok := byID[s.Projects[i].ID]; ok && (p.RepositoryIdentity != nil || resolved[s.Projects[i].WorkspaceRoot]) {
					s.Projects[i].RepositoryIdentity = p.RepositoryIdentity
					changed = true
				}
			}
			if changed {
				s.Rev++
			}
			return nil
		}
		var prevAll []ThreadSummary
		if s.HasSnapshot {
			prevAll = s.Threads
		}
		s.Sequence = it.Snapshot.SnapshotSequence
		s.Projects = it.Snapshot.Projects
		threads := it.Snapshot.Threads
		if len(it.Snapshot.ArchivedThreads) > 0 {
			threads = append(threads, it.Snapshot.ArchivedThreads...)
		}
		s.Threads = threads
		s.rebuildThreadIdx()
		s.markParents()
		s.HasSnapshot = true
		s.Rev++
		s.LastDelta = ShellDelta{Full: prevAll != nil, PrevAll: prevAll}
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
		prev, hadPrev := s.Thread(t.ID)
		switch it.Location {
		case "active", "archived":
			s.upsertThread(t)
		default:
			s.deleteThread(t.ID)
		}
		s.markParents()
		next, hasNext := s.Thread(t.ID)
		s.Sequence = it.Sequence
		s.Rev++
		s.LastDelta = ShellDelta{Prev: prev, HadPrev: hadPrev, Next: next, HasNext: hasNext}
		return nil
	case "thread.removed":
		s.deleteThread(it.ThreadID)
	}
	s.markParents()
	s.Sequence = it.Sequence
	s.Rev++
	return nil
}

func upsert[T any](items []T, item T, same func(T) bool) []T {
	if i := slices.IndexFunc(items, same); i >= 0 {
		items[i] = item
		return items
	}
	return append(items, item)
}
