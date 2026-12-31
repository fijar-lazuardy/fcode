package app

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/auth"
	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

func pinnedAs(id, title, key string) state.ThreadSummary {
	t := state.ThreadSummary{ID: id, ProjectID: "p1", Title: title, PinnedAt: ptr("2026-12-01T10:00:00Z"),
		CreatedAt: "2026-12-01T10:00:00.000Z", UpdatedAt: time.Now().Add(-3 * time.Hour).UTC().Format(time.RFC3339)}
	if key != "" {
		t.PinOrderKey = ptr(key)
	}
	return t
}

// twoServers has a thread pinned on each and an open one; laptop is the second
// server's backend.
func twoServers(t *testing.T) (h *harness, laptop *fakeBackend) {
	h = newHarness(t, true, nil)
	h.b.opts.OnConfig(json.RawMessage(twoModels))
	run, box := "r1", h.b
	running := pinnedAs("t2", "Second", "n")
	running.ActiveRunID, running.Branch, running.ProviderInstanceID = &run, ptr("feat/settlement-accounts"), "claude"
	running.BranchPullRequest = &state.LinkedPR{Repository: "acme/app", Number: 3928}
	h.shell([]state.Project{project}, []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "Open one", UpdatedAt: "2026-12-02T10:00:00Z"},
		running,
	}, 1)
	h.b = &fakeBackend{reply: map[string]func(map[string]any) (any, error){}}
	h.a.addEnv(auth.Credential{EnvironmentID: "env-2", Label: "laptop", HTTPBase: "http://laptop:3773"})
	h.b.opts.OnState(session.State{Kind: session.Ready})
	h.shell([]state.Project{{ID: "p1", Title: "Site"}}, []state.ThreadSummary{pinnedAs("s1", "First", "f"), pinnedAs("s2", "Third", "")}, 1)
	laptop, h.b = h.b, box
	return h, laptop
}

func (h *harness) wantOrder(want ...string) {
	h.t.Helper()
	if got := h.a.threadOrder(); !slices.Equal(got, want) {
		h.t.Fatalf("threads %q, want %q", got, want)
	}
}

func (h *harness) menuRefuses(row, item string) bool {
	h.t.Helper()
	if err := h.tt.RightClick(row); err != nil {
		h.t.Fatal(err)
	}
	h.settle()
	if !slices.Contains(h.tt.Menu(), item) {
		h.t.Fatalf("no %q in %q", item, h.tt.Menu())
	}
	return h.tt.ChooseMenuItem(item) != nil
}

// One list for all servers, and each thread in it once: a second row for it in
// its project would light up, rename and be stepped to as well.
func TestPinnedThreadsOfAllServersStandTogether(t *testing.T) {
	h, _ := twoServers(t)
	h.wantOrder("thread|env-2|s1", "thread|env-1|t2", "thread|env-2|s2", "thread|env-1|t1")
	texts := h.tt.Texts()
	for _, want := range []string{"Pinned", "App · box", "Site · laptop"} {
		if !slices.Contains(texts, want) {
			t.Errorf("no %q in %q", want, texts)
		}
	}
	var rows []string
	for _, r := range h.a.sidebarRows() {
		if r.kind == threadItem {
			rows = append(rows, r.key)
		}
	}
	if !slices.Equal(rows, h.a.threadOrder()) {
		t.Errorf("rows %q", rows)
	}
	h.click("Second")
	if h.a.openRow != "thread|env-1|t2" {
		t.Errorf("lit row %q", h.a.openRow)
	}
	h.snapshot("pinned")
	h.a.stepThread(1)
	h.settle()
	if h.a.threadID != "s2" || h.a.envID != "env-2" {
		t.Errorf("the next thread is %s on %s", h.a.threadID, h.a.envID)
	}
	h.resize(480, 360)
	h.snapshot("pinned-narrow")
}

func TestNoPinnedSectionWithoutPins(t *testing.T) {
	h := newHarness(t, true, nil)
	shelved := pinnedAs("t2", "Shelved", "n")
	shelved.ArchivedAt = ptr("2026-12-02T10:00:00Z")
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "One"}, shelved}, 1)
	if h.tt.HasText("Pinned") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
}

// As on mobile, a snooze takes a pinned thread out of the section, not the pin.
func TestSnoozedPinnedThreadWaitsInItsProject(t *testing.T) {
	h := newHarness(t, true, nil)
	later := pinnedAs("t2", "Later", "n")
	later.SnoozedUntil = ptr(time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
	threads := []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "One", UpdatedAt: "2999-01-01T00:00:00Z"}, later}
	h.shell([]state.Project{project}, threads, 1)
	h.wantOrder("thread|env-1|t1", "thread|env-1|t2")
	threads[1].SnoozedUntil = nil
	h.shell([]state.Project{project}, threads, 2)
	h.wantOrder("thread|env-1|t2", "thread|env-1|t1")
}

// Pinning in the middle of a rename moves the row, not the caret.
func TestPinningKeepsTheRename(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "One"}, {ID: "t2", ProjectID: "p1", Title: "Two"}}, 1)
	h.menu("Two", "Rename")
	h.tt.Type(" and more")
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "One"}, pinnedAs("t2", "Two", "n")}, 2)
	if !h.tt.HasText("Pinned") || !h.tt.Focused("Thread title") {
		t.Fatalf("the rename lost the focus: %q", h.tt.Texts())
	}
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if cmd := h.b.lastOfType("thread.metadata.update"); cmd == nil || cmd["title"] != "Two and more" {
		t.Fatalf("sent %v", cmd)
	}
}

func TestANewPinGoesToTheTop(t *testing.T) {
	h, _ := twoServers(t)
	h.menu("Open one", "Pin")
	if cmd := h.b.lastOfType("thread.pin"); cmd["orderKey"] != state.PinKeyBetween("", "f") {
		t.Fatalf("sent %v", cmd)
	}
}

func TestMovePinnedThreads(t *testing.T) {
	h, laptop := twoServers(t)
	h.menu("Second", "Move Up")
	if cmd := h.b.lastOfType("thread.pin.reorder"); cmd["threadId"] != "t2" || cmd["orderKey"] != state.PinKeyBetween("", "f") {
		t.Fatalf("sent %v", cmd)
	}
	if !h.menuRefuses("First", "Move Up") || !h.menuRefuses("Third", "Move Down") {
		t.Error("a thread at an end can move past it")
	}

	// The thread without a key has to get one, and the others with it.
	h.b.sent = nil
	h.menu("Second", "Move Down")
	keys := map[string]string{}
	for _, s := range slices.Concat(h.b.sent, laptop.sent) {
		if s.payload["type"] == "thread.pin.reorder" {
			keys[s.payload["threadId"].(string)] = s.payload["orderKey"].(string)
		}
	}
	if keys["s1"] == "" || keys["s1"] >= keys["s2"] || keys["s2"] >= keys["t2"] {
		t.Fatalf("keys %q", keys)
	}
}

// Half of the keys written would leave the threads in some third order.
func TestNoMoveThatNeedsAServerThatIsAway(t *testing.T) {
	h, laptop := twoServers(t)
	laptop.opts.OnState(session.State{Kind: session.Offline, RetryAt: time.Now().Add(time.Hour)})
	h.settle()
	if !h.menuRefuses("Second", "Move Down") {
		t.Fatal("moved")
	}
	h.menu("Second", "Move Up") // only its own key
	if h.b.lastOfType("thread.pin.reorder") == nil {
		t.Fatal("not moved")
	}
}

func TestFailedMoveSaysWhy(t *testing.T) {
	h, _ := twoServers(t)
	h.b.reply["dispatch"] = func(map[string]any) (any, error) { return nil, errors.New("the thread is not pinned") }
	h.menu("Second", "Move Up")
	if !h.tt.HasText("the thread is not pinned") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
}
