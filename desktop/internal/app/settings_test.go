package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/auth"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

func device(id, label string, current, connected bool) map[string]any {
	return map[string]any{
		"sessionId": id, "subject": "u", "scopes": []any{}, "method": "bearer-session-token",
		"client":   map[string]any{"label": label, "deviceType": "desktop", "os": "Linux"},
		"issuedAt": "2026-11-20T10:00:00.000Z", "expiresAt": "2026-12-20T10:00:00.000Z",
		"lastConnectedAt": "2026-11-27T09:30:00.000Z", "connected": connected, "current": current,
	}
}

// showArchived chooses "Show archived" in the filter menu.
func (h *harness) showArchived() {
	h.t.Helper()
	h.openMenu("Filter threads")
	if err := h.chooseItem("Show archived"); err != nil {
		h.t.Fatal(err)
	}
}

// openSidebar shows the sidebar of a folded window, over the page.
func (h *harness) openSidebar() {
	h.t.Helper()
	if h.a.folded() && !h.a.sidebarOpen.Peek() {
		h.click("Show sidebar")
	}
}

func (h *harness) openSettings() {
	h.t.Helper()
	h.openSidebar()
	h.click("Settings")
	if h.a.page != pageSettings {
		h.t.Fatalf("page %d", h.a.page)
	}
}

func (h *harness) openSettingsPage(title string) {
	h.t.Helper()
	h.openSettings()
	h.openSidebar()
	h.click(title)
}

func (h *harness) accessSub() *fakeSub {
	for _, s := range h.b.subs {
		if s.tag == subscribeAuthAccessRPC && !s.closed {
			return s
		}
	}
	return nil
}

func TestSettingsListsDevicesAndRevokesOthers(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, nil, 1)
	h.openSettingsPage("Paired devices")
	if !h.tt.HasText("Loading…") {
		t.Fatalf("texts %q before the snapshot", h.tt.Texts())
	}
	h.b.push(t, subscribeAuthAccessRPC, map[string]any{"version": 1, "revision": 1, "type": "snapshot", "payload": map[string]any{
		"pairingLinks": []any{}, "clientSessions": []any{device("s1", "laptop", true, true), device("s2", "old-phone", false, false)},
	}})
	h.settle()
	h.snapshot("settings")
	if !h.tt.HasText("This device") || !h.tt.HasText("old-phone") || !h.tt.HasText("Linux · Connected now") {
		t.Fatalf("texts %q", h.tt.Texts())
	}

	h.revoke = errors.New("server answered 403 (operation_forbidden)")
	h.click("Revoke…")
	if len(h.revoked) != 0 {
		t.Fatal("revoked without asking")
	}
	h.click("Revoke")
	if !h.tt.HasText("Not revoked: server answered 403 (operation_forbidden)") || h.a.settings.revoking["s2"] {
		t.Fatalf("failed revoke: texts %q", h.tt.Texts())
	}
	h.revoke = nil
	h.click("Revoke…")
	h.click("Revoke")
	if len(h.revoked) != 2 || h.revoked[1] != envID+"/s2" {
		t.Fatalf("revoked %v", h.revoked)
	}
	if !h.tt.HasText("old-phone") {
		t.Fatal("row dropped before the server said so")
	}
	h.b.push(t, subscribeAuthAccessRPC, map[string]any{"version": 1, "revision": 2, "type": "clientRemoved", "payload": map[string]any{"sessionId": "s2"}})
	h.settle()
	if h.tt.HasText("old-phone") {
		t.Fatal("revoked device still listed")
	}

	sub := h.accessSub()
	h.click("Back")
	if !sub.closed {
		t.Fatal("device stream left open after leaving settings")
	}
}

func TestRemoveForgetsTheServerAfterConfirming(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, nil, 1)
	h.openSettingsPage("Servers")
	h.click("Remove…")
	if creds, _ := h.store.Load(); len(creds) != 1 {
		t.Fatal("removed before confirming")
	}
	h.click("Cancel")
	h.click("Remove…")
	h.click("Remove box")
	if creds, _ := h.store.Load(); len(creds) != 0 || len(h.a.envs) != 0 || h.a.page != pagePair {
		t.Fatalf("after remove: creds %v envs %d page %d", creds, len(h.a.envs), h.a.page)
	}
	if !h.tt.HasText("Connect to a Lokal server") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
}

func TestSettingsGoBackToWhatWasOpen(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.openSettings()
	h.a.RunCommand(CmdSettings) // again, which must not forget the thread
	h.settle()
	h.click("Back")
	if h.a.page != pageThread || h.a.threadID != "t1" || h.a.selected != itemID("thread", envID, "t1") {
		t.Fatalf("page %d thread %q", h.a.page, h.a.threadID)
	}

	h.openSettings()
	h.shell([]state.Project{project}, nil, 2) // deleted on another device
	h.click("Back")
	if h.a.page != pageNone {
		t.Fatalf("went back to a deleted thread: page %d", h.a.page)
	}
}

func TestPairAgainPrefillsTheServer(t *testing.T) {
	h := newHarness(t, true, nil)
	h.openSettingsPage("Servers")
	h.click("Pair again")
	if h.a.page != pagePair || h.a.pair.host.Peek() != "http://box:3773" {
		t.Fatalf("page %d host %q", h.a.page, h.a.pair.host.Peek())
	}
}

func TestPairingLinkOpensTheFilledForm(t *testing.T) {
	const link = "lokal://pair?pairingUrl=http%3A%2F%2Fbox2%3A3773%2Fpair%23token%3Dtok"
	var got []auth.Target
	pair := func(_ context.Context, target auth.Target) (auth.Credential, error) {
		got = append(got, target)
		return auth.Credential{EnvironmentID: "env-2", HTTPBase: target.HTTPBase}, nil
	}
	h := newHarness(t, true, pair)
	h.a.OpenLink(link)
	h.settle()
	if h.a.page != pagePair || h.a.pair.link.Peek() != link || len(got) != 0 {
		t.Fatalf("page %d link %q, paired %v before the user confirmed", h.a.page, h.a.pair.link.Peek(), got)
	}
	h.click("Connect")
	if len(got) != 1 || got[0].HTTPBase != "http://box2:3773/" || got[0].Credential != "tok" {
		t.Fatalf("paired %+v", got)
	}

	// Started by the link, before any window.
	h.link = link
	h.start(pair)
	h.settle()
	if h.a.page != pagePair || h.a.pair.link.Peek() != link {
		t.Fatalf("at start: page %d link %q", h.a.page, h.a.pair.link.Peek())
	}

	for _, legacy := range []string{
		"fcode://pair?pairingUrl=http%3A%2F%2Fbox2%3A3773%2Fpair%23token%3Dtok",
		"lokal-dev://pair?pairingUrl=http%3A%2F%2Fbox2%3A3773%2Fpair%23token%3Dtok",
		"t3code-preview://pair?pairingUrl=http%3A%2F%2Fbox2%3A3773%2Fpair%23token%3Dtok",
	} {
		h.a.OpenLink(legacy)
		h.settle()
		if h.a.page != pagePair || h.a.pair.link.Peek() != legacy {
			t.Fatalf("legacy %q: page %d link %q", legacy, h.a.page, h.a.pair.link.Peek())
		}
	}
}

func TestThemeAppliesAndSurvivesARelaunch(t *testing.T) {
	h := newHarness(t, true, nil)
	if len(h.themes) != 1 || h.themes[0] != "system" {
		t.Fatalf("themes at start %v", h.themes)
	}
	h.openSettings()
	h.click("Dark")
	if h.themes[len(h.themes)-1] != "dark" {
		t.Fatalf("themes %v", h.themes)
	}
	h.themes = nil
	h.start(nil)
	if len(h.themes) != 1 || h.themes[0] != "dark" {
		t.Fatalf("themes after relaunch %v", h.themes)
	}
}

func refs(names ...string) func(map[string]any) (any, error) {
	return func(map[string]any) (any, error) {
		var list []any
		for i, n := range names {
			list = append(list, map[string]any{"name": n, "current": i == len(names)-1, "isDefault": n == "main", "worktreePath": nil})
		}
		return map[string]any{"isRepo": true, "hasPrimaryRemote": true, "refs": list, "nextCursor": nil, "totalCount": len(names)}, nil
	}
}

// branchRefs lists branches, those of origin as remote ones.
func branchRefs(names ...string) func(map[string]any) (any, error) {
	return func(map[string]any) (any, error) {
		var list []any
		for _, n := range names {
			list = append(list, map[string]any{"name": n, "isRemote": strings.HasPrefix(n, "origin/")})
		}
		return map[string]any{"isRepo": true, "refs": list, "nextCursor": nil}, nil
	}
}

func newThreadPage(t *testing.T) *harness {
	h := newHarness(t, true, nil)
	h.b.opts.OnConfig(json.RawMessage(twoModels))
	h.shell([]state.Project{project}, nil, 1)
	h.b.reply["orchestration.launchThread"] = func(map[string]any) (any, error) {
		return map[string]any{"threadId": "t9"}, nil
	}
	h.click("New thread")
	return h
}

func TestWorktreeLaunchBranchesFromTheDefaultBranch(t *testing.T) {
	h := newThreadPage(t)
	h.b.reply["vcs.refreshStatus"] = func(map[string]any) (any, error) {
		return map[string]any{"isRepo": true, "refName": "main"}, nil
	}
	h.b.reply["vcs.listRefs"] = refs("main", "feature")
	h.a.refreshRefs()
	h.settle()
	h.click("Project folder")
	h.click("New worktree")
	if p := h.b.last("vcs.listRefs"); p["cwd"] != "/home/u/app" {
		t.Fatalf("listRefs %v", p)
	}
	h.snapshot("new-thread-worktree")
	h.tt.Type("Try it")
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	ws := h.b.last("orchestration.launchThread")["workspaceStrategy"].(map[string]any)
	if ws["type"] != "worktree" || ws["baseRef"] != "main" {
		t.Fatalf("strategy %v", ws)
	}
}

func TestProjectFolderLaunchIsTheDefault(t *testing.T) {
	h := newThreadPage(t)
	h.tt.Type("Try it")
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	ws := h.b.last("orchestration.launchThread")["workspaceStrategy"].(map[string]any)
	if ws["type"] != "root" {
		t.Fatalf("strategy %v", ws)
	}
}

func TestWorktreeOutsideGitIsRefused(t *testing.T) {
	h := newThreadPage(t)
	h.b.reply["vcs.refreshStatus"] = func(map[string]any) (any, error) {
		return map[string]any{"isRepo": false}, nil
	}
	h.b.reply["vcs.listRefs"] = func(map[string]any) (any, error) {
		return map[string]any{"isRepo": false, "hasPrimaryRemote": false, "refs": []any{}, "nextCursor": nil, "totalCount": 0}, nil
	}
	h.a.refreshRefs()
	h.settle()
	if !h.tt.HasText("No git in this folder") {
		t.Fatalf("expected non-git message, got %q", h.tt.Texts())
	}
	// Even if New worktree was remembered from before the repo lost .git, launch refuses it.
	h.a.workspace(h.a.draftKey(h.a.env(envID))).where.Set(1)
	h.settle()
	h.tt.Type("Try it")
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if h.b.last("orchestration.launchThread") != nil || !h.tt.HasText("Not sent: this project is not a Git repository, so it cannot have worktrees") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
	if h.a.draftText(envID+"/new/p1") != "Try it" {
		t.Fatalf("draft %q", h.a.draftText(envID+"/new/p1"))
	}
}

// Archived threads arrive in the shell but stay out of the sidebar and Ctrl+Tab.
func TestArchivedThreadsStayOutOfTheSidebar(t *testing.T) {
	h := newHarness(t, true, nil)
	archivedAt := "2026-11-27T10:00:00Z"
	h.b.push(t, state.SubscribeShellRPC, map[string]any{"kind": "snapshot", "snapshot": map[string]any{
		"snapshotSequence": 1, "projects": []state.Project{project},
		"threads": []state.ThreadSummary{
			{ID: "t1", ProjectID: "p1", Title: "Active one", UpdatedAt: "2026-11-26T10:00:00Z"},
			{ID: "t2", ProjectID: "p1", Title: "Archived later", UpdatedAt: "2026-11-27T10:00:00Z"},
		},
		"archivedThreads": []state.ThreadSummary{
			{ID: "t3", ProjectID: "p1", Title: "Old archived", UpdatedAt: "2026-11-28T10:00:00Z", ArchivedAt: &archivedAt},
		},
	}})
	h.settle()
	if h.tt.HasText("Old archived") || !h.tt.HasText("Archived later") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
	h.b.push(t, state.SubscribeShellRPC, map[string]any{"kind": "thread.updated", "sequence": 2, "location": "archived",
		"thread": state.ThreadSummary{ID: "t2", ProjectID: "p1", Title: "Archived later", UpdatedAt: archivedAt, ArchivedAt: &archivedAt}})
	h.settle()
	if h.tt.HasText("Archived later") {
		t.Fatalf("archived thread still listed: %q", h.tt.Texts())
	}
	h.tt.Key(ui.Ctrl, ui.KeyTab)
	h.settle()
	h.tt.Key(ui.Ctrl, ui.KeyTab)
	h.settle()
	if h.a.threadID != "t1" {
		t.Fatalf("Ctrl+Tab reached %q", h.a.threadID)
	}
}

// While "Show archived" is on, Ctrl+Tab cycles archived threads too;
// TestArchivedThreadsStayOutOfTheSidebar covers them staying out when it's off.
func TestCtrlTabCyclesArchivedThreadsWhileShowArchivedIsOn(t *testing.T) {
	h := newHarness(t, true, nil)
	archivedAt := "2026-11-27T10:00:00Z"
	h.b.push(t, state.SubscribeShellRPC, map[string]any{"kind": "snapshot", "snapshot": map[string]any{
		"snapshotSequence": 1, "projects": []state.Project{project},
		"threads": []state.ThreadSummary{
			{ID: "t1", ProjectID: "p1", Title: "Older", UpdatedAt: "2026-11-26T10:00:00Z"},
			{ID: "t2", ProjectID: "p1", Title: "Newer", UpdatedAt: "2026-11-27T11:00:00Z"},
		},
		"archivedThreads": []state.ThreadSummary{
			{ID: "t3", ProjectID: "p1", Title: "Archived newest", UpdatedAt: "2026-11-28T10:00:00Z", ArchivedAt: &archivedAt},
		},
	}})
	h.settle()
	h.showArchived()
	if !h.tt.HasText("Archived newest") {
		t.Fatalf("archived thread hidden with Show archived on: %q", h.tt.Texts())
	}
	// The cycle is t2, t1, then the archived t3 — newest first overall.
	for _, want := range []string{"t2", "t1", "t3"} {
		h.tt.Key(ui.Ctrl, ui.KeyTab)
		h.settle()
		if h.a.threadID != want {
			t.Fatalf("Ctrl+Tab opened %q, want %q", h.a.threadID, want)
		}
	}
	h.tt.Key(ui.Ctrl|ui.Shift, ui.KeyTab)
	h.settle()
	if h.a.threadID != "t1" {
		t.Fatalf("Ctrl+Shift+Tab opened %q, want t1", h.a.threadID)
	}
}

func TestShortcuts(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "Newer", UpdatedAt: "2026-11-28T10:00:00Z"},
		{ID: "t2", ProjectID: "p1", Title: "Older", UpdatedAt: "2026-11-27T10:00:00Z"},
		{ID: "t3", ProjectID: "p1", Title: "Oldest", UpdatedAt: "2026-11-26T10:00:00Z"},
	}, 1)

	h.tt.Key(ui.Ctrl, ui.KeyTab)
	h.settle()
	if h.a.threadID != "t1" {
		t.Fatalf("Ctrl+Tab from nothing opened %q", h.a.threadID)
	}
	h.thread("t1", threadSnap{runs: running})
	h.tt.Key(ui.Ctrl, ui.KeyTab)
	h.settle()
	if h.a.threadID != "t2" {
		t.Fatalf("Ctrl+Tab opened %q", h.a.threadID)
	}
	h.tt.Key(ui.Ctrl|ui.Shift, ui.KeyTab)
	h.settle()
	if h.a.threadID != "t1" {
		t.Fatalf("Ctrl+Shift+Tab opened %q", h.a.threadID)
	}

	h.tt.Key(ui.Cmd, ui.KeyPeriod)
	h.settle()
	if cmd := h.b.last("dispatch"); cmd == nil || cmd["type"] != "run.interrupt" || cmd["runId"] != "r1" {
		t.Fatalf("Cmd+. sent %v", cmd)
	}

	h.tt.Key(ui.Cmd, ui.KeyN)
	h.settle()
	if h.a.page != pageNewThread || h.a.projectID != "p1" {
		t.Fatalf("Cmd+N: page %d project %q", h.a.page, h.a.projectID)
	}

	h.tt.Key(ui.Cmd, ui.KeyComma)
	h.settle()
	if h.a.page != pageSettings {
		t.Fatalf("Cmd+, page %d", h.a.page)
	}

	h.a.RunCommand(CmdNextThread)
	h.settle()
	if h.a.page != pageThread || h.a.threadID != "t1" {
		t.Fatalf("menu Next Thread: page %d thread %q", h.a.page, h.a.threadID)
	}
}
