package app

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

const groupsConfig = `{"type":"snapshot","config":{"providers":[],"settings":{},"environment":{"capabilities":{"threadGroups":true}}}}`

var billing = &state.ThreadGroup{ID: "g1", Name: "Billing", Icon: state.ColoredGroupIcon("violet")}

// groupsFixture has two threads in a group, one of them running, one outside,
// and one of each kind that a group does not take in.
func groupsFixture(t *testing.T) (*harness, []state.ThreadSummary) {
	h := newHarness(t, true, nil)
	threads := []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "Invoices", UpdatedAt: "2026-11-28T10:00:00Z", Group: billing, ActiveRunID: ptr("r1"), Status: "running"},
		{ID: "t2", ProjectID: "p1", Title: "Refunds", UpdatedAt: "2026-11-28T09:00:00Z", Group: billing},
		{ID: "t3", ProjectID: "p1", Title: "Loose", UpdatedAt: "2026-11-28T11:00:00Z"},
		{ID: "t4", ProjectID: "p1", Title: "Old plan", UpdatedAt: "2026-11-27T10:00:00Z", Group: billing, ArchivedAt: ptr("2026-11-27T11:00:00Z")},
		{ID: "t5", ProjectID: "p1", Title: "Done", UpdatedAt: "2026-11-27T09:00:00Z", Group: billing, SettledAt: ptr("2026-11-27T11:00:00Z")},
		{ID: "t6", ProjectID: "p1", Title: "Kept", UpdatedAt: "2026-11-27T08:00:00Z", Group: billing, PinnedAt: ptr("2026-11-27T11:00:00Z")},
		{ID: "t7", ProjectID: "p1", Title: "Later", UpdatedAt: "2026-11-27T07:00:00Z", Group: billing, SnoozedUntil: ptr("2099-01-01T00:00:00Z")},
	}
	// The server leaves archived threads out until they are asked for.
	h.b.reply["orchestration.getArchivedShellSnapshot"] = func(map[string]any) (any, error) {
		return map[string]any{"projects": []any{}, "threads": []state.ThreadSummary{threads[3]}}, nil
	}
	h.shell([]state.Project{project}, slices.Concat(threads[:3], threads[4:]), 1)
	h.config(json.RawMessage(groupsConfig))
	return h, threads
}

func (h *harness) order() string {
	var ids []string
	for _, id := range h.a.threadOrder() {
		ids = append(ids, id[strings.LastIndex(id, "|")+1:])
	}
	return strings.Join(ids, " ")
}

// sentGroups are the group commands by thread.
func (h *harness) sentGroups() map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, s := range h.b.sent {
		if s.payload["type"] == "thread.group.set" {
			out[s.payload["threadId"].(string)] = s.payload
		}
	}
	return out
}

func TestThreadGroupsInTheSidebar(t *testing.T) {
	h, _ := groupsFixture(t)
	h.shows("Billing", "Invoices", "Refunds", "Running")
	// Pinned first, then the group, then the loose, snoozed and settled ones.
	if got := h.order(); got != "t6 t1 t2 t3 t7" {
		t.Fatalf("order %q", got)
	}
	h.snapshot("thread-groups")

	h.click("Group Billing")
	if got := h.order(); got != "t6 t3 t7" {
		t.Fatalf("order with the group closed %q", got)
	}
	h.hides("Refunds")
	h.shows("Billing", "Running")
	h.snapshot("thread-groups-closed")

	// Kept on this device across a restart.
	h.restart()
	h.shell([]state.Project{project}, []state.ThreadSummary{
		{ID: "t2", ProjectID: "p1", Title: "Refunds", UpdatedAt: "2026-11-28T09:00:00Z", Group: billing},
	}, 1)
	h.shows("Billing")
	h.hides("Refunds")
	h.click("Group Billing")
	h.shows("Refunds")
}

func TestThreadMenuGroupsThreads(t *testing.T) {
	h, _ := groupsFixture(t)

	h.menu("Loose", "Group", "Billing")
	cmd := h.sentGroups()["t3"]
	if cmd == nil || cmd["expectedGroup"] != nil || asMap(cmd["group"])["id"] != "g1" || asMap(cmd["group"])["name"] != "Billing" {
		t.Fatalf("join sent %v", cmd)
	}
	h.menu("Refunds", "Group", "Remove from group")
	cmd = h.sentGroups()["t2"]
	if cmd == nil || cmd["group"] != nil || asMap(cmd["expectedGroup"])["id"] != "g1" {
		t.Fatalf("remove sent %v", cmd)
	}

	h.menu("Loose", "Group", "New group…")
	h.tt.Type("  Launch  ")
	h.click("Create")
	group := asMap(h.sentGroups()["t3"]["group"])
	if group["name"] != "Launch" || group["id"] == "" || group["id"] == "g1" || asMap(group["icon"])["color"] != "blue" {
		t.Fatalf("new group sent %v", group)
	}
}

func TestPickedThreadsAndThePaletteGroupThreads(t *testing.T) {
	h, _ := groupsFixture(t)
	a, b := itemID("thread", envID, "t3"), itemID("thread", envID, "t2")
	h.a.togglePick(a)
	h.a.togglePick(b)
	h.settle()
	h.menu("Loose", "Group", "New group…")
	h.tt.Type("Both")
	h.click("Create")
	sent := h.sentGroups()
	if len(sent) != 2 || asMap(sent["t3"]["group"])["id"] != asMap(sent["t2"]["group"])["id"] {
		t.Fatalf("picks sent %v", sent)
	}
	if len(h.a.picks.ids) != 0 {
		t.Fatalf("picks stay %v", h.a.picks.ids)
	}

	h.a.choose(a)
	h.settle()
	var titles []string
	for _, e := range h.a.paletteCommands() {
		titles = append(titles, e.Title)
	}
	for _, want := range []string{"New group for this thread…", "Move this thread to group: Billing"} {
		if !slices.Contains(titles, want) {
			t.Fatalf("palette lacks %q: %q", want, titles)
		}
	}
}

func TestGroupHeadingWritesEveryMemberAndSaysWhatFailed(t *testing.T) {
	h, _ := groupsFixture(t)
	h.b.reply["dispatch"] = func(cmd map[string]any) (any, error) {
		if cmd["threadId"] == "t5" {
			return nil, errors.New("The thread group changed. Review its membership and try again.")
		}
		return map[string]any{}, nil
	}

	h.menu("Group Billing", "Rename group…")
	h.tt.Type(" 2027")
	h.click("Rename")
	sent := h.sentGroups()
	// Every member, the archived, settled, pinned and snoozed ones too.
	if len(sent) != 6 {
		t.Fatalf("renamed %d threads: %v", len(sent), sent)
	}
	for id, cmd := range sent {
		group := asMap(cmd["group"])
		if group["name"] != "Billing 2027" || group["id"] != "g1" || asMap(group["icon"])["color"] != "violet" ||
			asMap(cmd["expectedGroup"])["name"] != "Billing" {
			t.Fatalf("%s sent %v", id, cmd)
		}
	}
	h.shows("1 of 6 threads not renamed", "Done")

	delete(h.b.reply, "dispatch")
	h.b.sent = nil
	h.menu("Group Billing", "Color…")
	h.click("Color green")
	h.click("Save")
	if got := h.sentGroups(); len(got) != 6 || asMap(asMap(got["t4"]["group"])["icon"])["color"] != "green" {
		t.Fatalf("color sent %v", got)
	}

	h.b.sent = nil
	h.menu("Group Billing", "Ungroup all")
	if got := h.sentGroups(); len(got) != 6 || got["t1"]["group"] != nil || got["t4"]["group"] != nil {
		t.Fatalf("ungroup sent %v", got)
	}
}

func TestServerWithoutThreadGroupsHasNoControls(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Loose", UpdatedAt: "2026-11-28T11:00:00Z"}}, 1)
	h.rightClick("Loose")
	if items := h.menuItems(); len(items) == 0 || slices.Contains(items, "Group") {
		t.Fatalf("menu offers groups: %q", items)
	}
	h.closeMenu()
}

// Threads whose names differ after a rename that failed for some of them.
func TestAGroupGoesByItsNewestThread(t *testing.T) {
	h := newHarness(t, true, nil)
	pinned := &state.ThreadGroup{ID: "g1", Name: "Ledger"}
	renamed := &state.ThreadGroup{ID: "g1", Name: "Accounts"}
	h.shell([]state.Project{project}, []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "Old", UpdatedAt: "2026-11-28T09:00:00Z", Group: billing},
		{ID: "t2", ProjectID: "p1", Title: "New", UpdatedAt: "2026-11-28T10:00:00Z", Group: renamed},
	}, 1)
	h.config(json.RawMessage(groupsConfig))
	h.shows("Accounts")
	e := h.a.envs[0]
	e.lock()
	defer e.unlock()
	if got := e.projectGroups([]string{"p1"}); len(got) != 1 || got[0].Name != "Accounts" {
		t.Fatalf("groups %+v", got)
	}
	e.unlock()
	// Also by one that is pinned, which stands outside the group.
	h.shell([]state.Project{project}, []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "Old", UpdatedAt: "2026-11-28T09:00:00Z", Group: billing},
		{ID: "t3", ProjectID: "p1", Title: "Pin", UpdatedAt: "2026-11-28T11:00:00Z", Group: pinned, PinnedAt: ptr("2026-11-28T11:00:00Z")},
	}, 2)
	h.shows("Ledger")
	h.hides("Billing")
	e.lock()
}
