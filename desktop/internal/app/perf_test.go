package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

func TestSidebarCacheInvalidatesOnStateAndSnoozeWake(t *testing.T) {
	h := newHarness(t, true, nil)
	done := time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
	seen := time.Now().Add(-2 * time.Minute).UTC().Format(time.RFC3339)
	wake := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	threads := []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "Pinned snoozed", PinnedAt: ptr(seen), SnoozedUntil: ptr(wake), UpdatedAt: done},
		{ID: "t2", ProjectID: "p1", Title: "Settled unread", SettledAt: ptr(done), LatestRunCompletedAt: ptr(done), LastVisitedAt: ptr(seen), UpdatedAt: done},
		{ID: "t3", ProjectID: "p1", Title: "Archived", ArchivedAt: ptr(done), UpdatedAt: done},
	}
	h.shell([]state.Project{project}, threads, 1)

	e := h.a.envs[0]
	e.lock()
	d1 := h.a.sidebarData()
	firstPtr := &d1.rows[0]
	if !d1.hasArchived {
		t.Fatal("hasArchived false")
	}
	if g := d1.groups["env-1|p1|settled"]; g.count != 1 || !g.unread {
		t.Fatalf("settled group stats = %+v", g)
	}
	if d1.nextWake.IsZero() {
		t.Fatal("nextWake not recorded for snoozed pinned thread")
	}
	// Repeat call with unchanged state hits the cache.
	d2 := h.a.sidebarData()
	if &d2.rows[0] != firstPtr {
		t.Fatal("sidebar cache missed on identical state")
	}
	e.unlock()

	// Selecting the unread thread as openRow invalidates and clears unread dot.
	h.a.openRow = itemID("thread", e.ID(), "t2")
	e.lock()
	d3 := h.a.sidebarData()
	if &d3.rows[0] == firstPtr {
		t.Fatal("sidebar cache did not invalidate on openRow change")
	}
	if g := d3.groups["env-1|p1|settled"]; g.unread {
		t.Fatalf("openRow thread still counted unread: %+v", g)
	}
	prevPtr := &d3.rows[0]
	e.unlock()

	// Toggling group collapse invalidates.
	h.a.toggleGroup("env-1|p1|settled", true)
	e.lock()
	d4 := h.a.sidebarData()
	if &d4.rows[0] == prevPtr {
		t.Fatal("sidebar cache did not invalidate on toggleGroup")
	}
	prevPtr = &d4.rows[0]
	e.unlock()

	// Expiring nextWake invalidates without a shell update.
	h.a.sidebarCache.nextWake = time.Now().Add(-time.Millisecond)
	e.lock()
	d5 := h.a.sidebarData()
	if &d5.rows[0] == prevPtr {
		t.Fatal("sidebar cache did not invalidate after nextWake")
	}
	e.unlock()
}

func TestPaletteCacheInvalidatesOnShellAndSelection(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "One", UpdatedAt: "2026-12-01T10:00:00Z"},
		{ID: "t2", ProjectID: "p1", Title: "Two", UpdatedAt: "2026-12-01T11:00:00Z"},
	}, 1)

	e := h.a.envs[0]
	e.lock()
	p1, _ := h.a.paletteThreads()
	ptr1 := &p1[0]
	p2, _ := h.a.paletteThreads()
	if &p2[0] != ptr1 || len(p2) != 2 {
		t.Fatal("palette cache missed on unchanged state")
	}
	e.unlock()

	h.a.selected = itemID("thread", e.ID(), "t1")
	e.lock()
	p3, _ := h.a.paletteThreads()
	if &p3[0] == ptr1 || len(p3) != 1 || p3[0].ID != itemID("thread", e.ID(), "t2") {
		t.Fatalf("palette cache did not reflect selected change: %+v", p3)
	}
	ptr3 := &p3[0]
	e.unlock()

	h.shell([]state.Project{project}, []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "One", UpdatedAt: "2026-12-01T10:00:00Z"},
		{ID: "t2", ProjectID: "p1", Title: "Two", UpdatedAt: "2026-12-01T11:00:00Z"},
		{ID: "t3", ProjectID: "p1", Title: "Three", UpdatedAt: "2026-12-01T12:00:00Z"},
	}, 2)
	e.lock()
	p4, _ := h.a.paletteThreads()
	if &p4[0] == ptr3 || len(p4) != 2 {
		t.Fatalf("palette cache did not invalidate on shell update: len=%d", len(p4))
	}
	e.unlock()
}

func TestThreadCacheEvictsLeastRecentlyUsed(t *testing.T) {
	h := newHarness(t, true, nil)
	e := h.a.envs[0]
	total := maxCachedThreads + 2
	for i := 1; i <= total; i++ {
		id := fmt.Sprintf("t%d", i)
		e.openThread(id)
		if i == 3 {
			// Re-touch t1 so t2 and t3 become the oldest entries.
			e.openThread("t1")
		}
	}
	e.lock()
	defer e.unlock()
	if len(e.threads) != maxCachedThreads {
		t.Fatalf("cached threads = %d, want %d", len(e.threads), maxCachedThreads)
	}
	if _, ok := e.threads["t1"]; !ok {
		t.Fatal("recently re-opened t1 was evicted")
	}
	if _, ok := e.threads["t2"]; ok {
		t.Fatal("oldest thread t2 was not evicted")
	}
	if _, ok := e.threads["t3"]; ok {
		t.Fatal("second-oldest thread t3 was not evicted")
	}
	openSubs := 0
	for _, s := range h.b.subs {
		if s.tag == state.SubscribeThreadRPC && !s.closed {
			openSubs++
		}
	}
	if openSubs != maxCachedThreads {
		t.Fatalf("open thread subscriptions = %d, want %d", openSubs, maxCachedThreads)
	}
}
