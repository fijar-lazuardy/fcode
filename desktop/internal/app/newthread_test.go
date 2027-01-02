package app

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/auth"
	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

func ntwStatus(ref string, dirty bool, prNumber int) func(map[string]any) (any, error) {
	return func(map[string]any) (any, error) {
		out := map[string]any{
			"isRepo":                true,
			"refName":               ref,
			"hasWorkingTreeChanges": dirty,
		}
		if prNumber > 0 {
			out["pr"] = map[string]any{
				"number":  prNumber,
				"title":   "Redesign desktop app",
				"url":     "https://github.com/org/lokal/pull/80",
				"state":   "open",
				"isDraft": false,
			}
		}
		return out, nil
	}
}

func ntwRefs() func(map[string]any) (any, error) {
	return func(map[string]any) (any, error) {
		return map[string]any{
			"isRepo": true,
			"refs": []any{
				map[string]any{"name": "chore/redesign-desktop", "current": true, "isDefault": false, "worktreePath": "/home/u/lokal"},
				map[string]any{"name": "main", "current": false, "isDefault": true, "worktreePath": nil},
				map[string]any{"name": "fix/reconnect", "current": false, "isDefault": false, "worktreePath": "/home/u/lokal-wt"},
				map[string]any{"name": "feat/pairing-link", "current": false, "isDefault": false, "isRemote": true, "worktreePath": nil},
			},
			"nextCursor": nil,
		}, nil
	}
}

func ntwHarness(t *testing.T, multi bool) *harness {
	return ntwHarnessWithLabel(t, multi, "lazu-pc")
}

func ntwHarnessWithLabel(t *testing.T, multi bool, label string) *harness {
	t.Helper()
	h := newHarness(t, true, nil)
	h.config(json.RawMessage(twoModels))
	lokalProj := state.Project{
		ID:            "p1",
		Title:         "lokal",
		WorkspaceRoot: "/home/u/lokal",
		RepositoryIdentity: &state.RepositoryIdentity{
			CanonicalKey: "github.com/org/lokal",
			DisplayName:  "org/lokal",
		},
	}
	e1 := h.a.env(envID)
	e1.cred.Label = label
	e1.cred.HTTPBase = "http://127.0.0.1:3780"
	h.b.reply["vcs.refreshStatus"] = ntwStatus("chore/redesign-desktop", true, 80)
	h.b.reply["vcs.listRefs"] = ntwRefs()
	h.b.reply["orchestration.launchThread"] = func(map[string]any) (any, error) {
		return map[string]any{"threadId": "t99"}, nil
	}
	h.b.reply["vcs.switchRef"] = func(p map[string]any) (any, error) {
		return map[string]any{"refName": p["refName"]}, nil
	}
	h.b.reply["vcs.createRef"] = func(p map[string]any) (any, error) {
		return map[string]any{"refName": p["refName"]}, nil
	}
	h.shell([]state.Project{lokalProj}, nil, 1)

	if multi {
		add := func(id, label, httpBase string, projects []state.Project) {
			cred := auth.Credential{EnvironmentID: id, Label: label, HTTPBase: httpBase}
			fb := &fakeBackend{reply: map[string]func(map[string]any) (any, error){
				"vcs.refreshStatus": ntwStatus("main", false, 0),
				"vcs.listRefs":      ntwRefs(),
			}}
			origFactory := h.a.opts.makeBackend
			h.a.opts.makeBackend = func(_ auth.Credential, opts session.Options) backend {
				fb.opts = opts
				fb.opts.OnState(session.State{Kind: session.Ready})
				return fb
			}
			e := h.a.addEnv(cred)
			h.a.opts.makeBackend = origFactory
			e.cred = cred
			fb.opts.OnConfig(json.RawMessage(twoModels))
			raw, _ := json.Marshal(map[string]any{
				"kind": "snapshot",
				"snapshot": map[string]any{
					"snapshotSequence": 1,
					"projects":         projects,
					"threads":          []any{},
					"archivedThreads":  []any{},
				},
			})
			e.lock()
			_ = e.shell.Apply(raw)
			e.unlock()
		}
		add("env-home", "home-server", "https://home.example.com", []state.Project{{
			ID:            "p-home",
			Title:         "lokal-copy",
			WorkspaceRoot: "/srv/lokal",
			RepositoryIdentity: &state.RepositoryIdentity{
				CanonicalKey: "github.com/fork/lokal",
				Origin:       &state.RepositoryOrigin{CanonicalKey: "github.com/org/lokal"},
			},
		}})
		add("env-office", "office-mini", "https://office.example.com", []state.Project{{
			ID:            "p-other",
			Title:         "other-app",
			WorkspaceRoot: "/srv/other",
			RepositoryIdentity: &state.RepositoryIdentity{
				CanonicalKey: "github.com/org/other-app",
			},
		}})
	}

	h.settle()
	h.click("New thread")
	h.resize(1240, 800)
	h.settle()
	return h
}

func TestIsLocalServer(t *testing.T) {
	for _, tc := range []struct {
		url  string
		want bool
	}{
		{"http://localhost:3780", true},
		{"http://127.0.0.1:3780", true},
		{"http://[::1]:3780", true},
		{"https://home.example.com", false},
		{"http://100.64.0.1:3780", false},
	} {
		e := &Env{cred: auth.Credential{HTTPBase: tc.url}}
		if got := isLocalServer(e); got != tc.want {
			t.Errorf("isLocalServer(%q) = %v, want %v", tc.url, got, tc.want)
		}
	}
}

func TestMatchingProjectOn(t *testing.T) {
	e := &Env{}
	raw, _ := json.Marshal(map[string]any{
		"kind": "snapshot",
		"snapshot": map[string]any{
			"snapshotSequence": 1,
			"projects": []state.Project{
				{ID: "p-repo", Title: "renamed", WorkspaceRoot: "/srv/renamed", RepositoryIdentity: &state.RepositoryIdentity{CanonicalKey: "github.com/org/app"}},
				{ID: "p-name", Title: "PlainApp", WorkspaceRoot: "/srv/plain"},
			},
			"threads": []any{},
		},
	})
	_ = e.shell.Apply(raw)

	// RepoKey match wins even if title differs.
	p, ok := matchingProjectOn(e, state.Project{
		Title: "different", WorkspaceRoot: "/w/diff",
		RepositoryIdentity: &state.RepositoryIdentity{
			CanonicalKey: "github.com/fork/app",
			Origin:       &state.RepositoryOrigin{CanonicalKey: "github.com/org/app"},
		},
	})
	if !ok || p.ID != "p-repo" {
		t.Fatalf("expected repo key match p-repo, got %+v ok=%v", p, ok)
	}
	// Non-matching RepoKey does not fall back to title.
	if _, ok := matchingProjectOn(e, state.Project{
		Title: "PlainApp", WorkspaceRoot: "/srv/plain",
		RepositoryIdentity: &state.RepositoryIdentity{CanonicalKey: "github.com/org/unrelated"},
	}); ok {
		t.Fatal("expected no match when RepoKey differs")
	}
	// Missing RepoKey falls back to case-insensitive title or basename.
	p, ok = matchingProjectOn(e, state.Project{Title: "plainapp", WorkspaceRoot: "/other/dir"})
	if !ok || p.ID != "p-name" {
		t.Fatalf("expected title fallback p-name, got %+v ok=%v", p, ok)
	}
}

func TestNewThreadServerSwitchCarriesDraft(t *testing.T) {
	h := ntwHarness(t, true)
	h.tt.Type("Keep this prompt across servers")
	h.settle()
	h.click("Server: lazu-pc")
	if !h.tt.HasText("lokal is not added here") {
		t.Fatalf("expected disabled server message, got %q", h.tt.Texts())
	}
	h.click("home-server")
	if h.a.envID != "env-home" || h.a.projectID != "p-home" {
		t.Fatalf("switched to env=%s proj=%s, want env-home/p-home", h.a.envID, h.a.projectID)
	}
	if got := h.a.draftText("env-home/new/p-home"); got != "Keep this prompt across servers" {
		t.Fatalf("draft not carried: %q", got)
	}
	if old := h.a.draftText(envID + "/new/p1"); old != "" {
		t.Fatalf("old draft not cleared: %q", old)
	}
}

func TestNewThreadBranchMenuSwitchAndCreate(t *testing.T) {
	h := ntwHarness(t, false)
	h.click("Branch chore/redesign-desktop, uncommitted changes")
	for _, want := range []string{"In another worktree", "Remote", "Uncommitted changes come along when you switch."} {
		if !h.tt.HasText(want) {
			t.Errorf("branch menu missing %q; texts=%q", want, h.tt.Texts())
		}
	}
	// Switch branch: calls vcs.switchRef and NEVER thread.metadata.update.
	h.stale = true // the toast is the window's own state, which a new view lacks
	h.b.reply["vcs.refreshStatus"] = ntwStatus("main", true, 80)
	h.click("main")
	if sw := h.b.last("vcs.switchRef"); sw["refName"] != "main" {
		t.Fatalf("vcs.switchRef = %v", sw)
	}
	for _, s := range h.b.sent {
		if s.tag == "dispatch" && s.payload["type"] == "thread.metadata.update" {
			t.Fatalf("unexpected thread.metadata.update before thread exists: %v", s.payload)
		}
	}
	// Create branch from query.
	h.click("Branch main, uncommitted changes")
	h.typeInto("Find a branch", "feat/new-strip")
	h.click("Create “feat/new-strip”")
	cr := h.b.last("vcs.createRef")
	if cr["refName"] != "feat/new-strip" || cr["switchRef"] != true {
		t.Fatalf("vcs.createRef = %v", cr)
	}
}

func TestNewThreadWorktreeFromAndPRVisibility(t *testing.T) {
	h := ntwHarness(t, false)
	if !h.tt.HasText("#80") {
		t.Fatalf("expected #80 PR button in Project folder mode, got %q", h.tt.Texts())
	}
	h.click("Project folder")
	h.click("New worktree")
	if h.tt.HasText("#80") {
		t.Fatalf("PR button should be hidden in New worktree mode, got %q", h.tt.Texts())
	}
	// Open "from <branch>" picker and switch to feat/pairing-link without calling switchRef.
	h.click("Branch from main")
	if !h.tt.HasText("Current") || !h.tt.HasText("Remote") {
		t.Fatalf("from menu missing Current/Remote tags: %q", h.tt.Texts())
	}
	h.click("feat/pairing-link")
	if h.b.last("vcs.switchRef") != nil {
		t.Fatal("picking worktree base ref must not call vcs.switchRef")
	}
	h.tt.Type("Build it")
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	ws := h.b.last("orchestration.launchThread")["workspaceStrategy"].(map[string]any)
	if ws["type"] != "worktree" || ws["baseRef"] != "feat/pairing-link" {
		t.Fatalf("workspaceStrategy = %v", ws)
	}
}

func TestNewThreadSpecialCases(t *testing.T) {
	t.Run("offline", func(t *testing.T) {
		h := ntwHarness(t, true)
		h.tt.Type("Make the sidebar remember its width")
		h.b.opts.OnState(session.State{Kind: session.Offline})
		h.settle()
		if !h.tt.HasText("Offline") || !h.tt.HasText("lazu-pc is not connected. Your text stays here until it is back.") {
			t.Fatalf("missing offline note: %q", h.tt.Texts())
		}
		if h.tt.HasText("#80") {
			t.Fatal("PR button should be hidden offline")
		}
		send := h.control("Send")
		if !send.Disabled {
			t.Fatal("Send should be disabled offline")
		}
		if got := h.a.draftText(envID + "/new/p1"); got != "Make the sidebar remember its width" {
			t.Fatalf("draft lost offline: %q", got)
		}
	})

	t.Run("busy-folder", func(t *testing.T) {
		h := ntwHarness(t, false)
		run := "r1"
		h.shell([]state.Project{{ID: "p1", Title: "lokal", WorkspaceRoot: "/home/u/lokal"}}, []state.ThreadSummary{{
			ID: "t1", ProjectID: "p1", Title: "Working", Status: "running", ActiveRunID: &run,
		}}, 2)
		h.settle()
		if !h.tt.HasText("An agent is already working in this folder.") || !h.tt.HasText("Use new worktree") {
			t.Fatalf("missing busy note: %q", h.tt.Texts())
		}
		h.click("Use new worktree")
		if w := h.a.workspace(envID + "/new/p1"); !w.worktree() {
			t.Fatal("Use new worktree did not switch to worktree mode")
		}
	})

	t.Run("non-git", func(t *testing.T) {
		h := ntwHarness(t, false)
		h.b.reply["vcs.refreshStatus"] = func(map[string]any) (any, error) { return map[string]any{"isRepo": false}, nil }
		h.b.reply["vcs.listRefs"] = func(map[string]any) (any, error) { return map[string]any{"isRepo": false, "refs": []any{}}, nil }
		h.a.refreshRefs()
		h.settle()
		if !h.tt.HasText("No git in this folder") {
			t.Fatalf("missing non-git label: %q", h.tt.Texts())
		}
		if !h.control("Project folder").Disabled {
			t.Fatal("Folder button should be disabled without git")
		}
	})
}

func TestNewThreadNarrowAtLargestText(t *testing.T) {
	check := func(t *testing.T, serverLabel string) {
		t.Helper()
		h := ntwHarnessWithLabel(t, true, serverLabel)
		h.a.setTextSize(len(textSizes) - 1) // 1.35x
		h.resize(480, 760)
		h.settle()
		h.withinWindow(480)

		labels := []string{"Server: " + serverLabel, "Project folder", "Branch chore/redesign-desktop, uncommitted changes", "Pull request #80"}
		var rects []ui.Rect
		for _, label := range labels {
			r := h.control(label).Bounds
			if r.W <= 0 || r.H <= 0 {
				t.Fatalf("%q has empty bounds %+v", label, r)
			}
			rects = append(rects, r)
		}
		baseCY := rects[0].Y + rects[0].H/2
		for i, r := range rects {
			cy := r.Y + r.H/2
			if math.Abs(float64(cy-baseCY)) > 2.5 {
				t.Errorf("%q centerY=%v differs from %q centerY=%v (bounds=%+v)", labels[i], cy, labels[0], baseCY, r)
			}
			if i > 0 && rects[i-1].X+rects[i-1].W > r.X+0.5 {
				t.Errorf("%q (%+v) overlaps %q (%+v)", labels[i-1], rects[i-1], labels[i], r)
			}
		}
	}

	t.Run("default-server", func(t *testing.T) {
		check(t, "lazu-pc")
	})
	t.Run("long-server", func(t *testing.T) {
		check(t, "my-very-long-production-workstation-server")
	})
}

func TestNewThreadSwitchBranchWhileNavigating(t *testing.T) {
	h := ntwHarness(t, false)
	h.shell([]state.Project{
		{ID: "p1", Title: "lokal", WorkspaceRoot: "/home/u/lokal"},
		{ID: "p2", Title: "docs", WorkspaceRoot: "/home/u/docs"},
	}, nil, 2)
	h.a.choose(itemID("new", envID, "p1"))
	h.settle()

	// Hold async RPCs so vcs.switchRef stays in flight while we navigate.
	origSpawn := h.a.opts.spawn
	var queued []func()
	h.a.opts.spawn = func(fn func()) { queued = append(queued, fn) }
	defer func() { h.a.opts.spawn = origSpawn }()

	h.b.reply["vcs.switchRef"] = func(p map[string]any) (any, error) {
		return map[string]any{"refName": p["refName"]}, nil
	}
	h.a.switchNewThreadBranch(h.a.env(envID), "/home/u/lokal", "main", false)
	if len(queued) != 1 {
		t.Fatalf("expected 1 queued switchRef job, got %d", len(queued))
	}

	// Navigate to p2 and set up its distinct workspaceChoice state.
	h.a.choose(itemID("new", envID, "p2"))
	h.a.opts.spawn = origSpawn
	p2Key := envID + "/new/p2"
	w1 := h.a.workspace(envID + "/new/p1")
	w2 := h.a.workspace(p2Key)
	w2.currentBranch = "develop"
	w2.prNumber = 0
	w2.statusSeq = 7
	w2.refsSeq = 9
	queued = queued[:1] // drop any background jobs queued by choose(p2)
	h.settle()

	// Move focus away from the composer so we can detect focus stealing.
	h.click("Search")
	if h.tt.Focused("Message") {
		t.Fatal("expected focus away from Message composer before switch completes")
	}

	// Complete p1's in-flight switchRef and drain its follow-up refreshes.
	h.stale = true
	h.b.reply["vcs.refreshStatus"] = ntwStatus("main", true, 80)
	h.b.reply["vcs.listRefs"] = ntwRefs()
	queued[0]()
	h.settle()

	if w1.switching || w1.currentBranch != "main" {
		t.Fatalf("p1 workspace not updated: switching=%v currentBranch=%q", w1.switching, w1.currentBranch)
	}
	if w1.statusSeq == 0 || w1.refsSeq == 0 {
		t.Fatalf("expected p1 status/refs reload, got statusSeq=%d refsSeq=%d", w1.statusSeq, w1.refsSeq)
	}
	if w2.currentBranch != "develop" || w2.prNumber != 0 || w2.statusSeq != 7 || w2.refsSeq != 9 {
		t.Fatalf("p2 workspace corrupted: branch=%q pr=%d statusSeq=%d refsSeq=%d", w2.currentBranch, w2.prNumber, w2.statusSeq, w2.refsSeq)
	}
	if h.tt.Focused("Message") {
		t.Fatal("completed branch switch for p1 stole focus to p2 composer")
	}
}

func TestNewThreadBranchPopoverLiveMetadata(t *testing.T) {
	h := ntwHarness(t, false)
	h.click("Branch chore/redesign-desktop, uncommitted changes")
	if !h.control("fix/reconnect").Disabled {
		t.Fatal("expected fix/reconnect to be disabled while checked out in another worktree")
	}
	if !h.tt.HasText("In another worktree") {
		t.Fatalf("expected 'In another worktree' subtitle, got %q", h.tt.Texts())
	}

	// Refresh refs while popover stays open: fix/reconnect becomes current in this worktree.
	h.b.reply["vcs.listRefs"] = func(map[string]any) (any, error) {
		return map[string]any{
			"isRepo": true,
			"refs": []any{
				map[string]any{"name": "chore/redesign-desktop", "current": false, "isDefault": false, "worktreePath": nil},
				map[string]any{"name": "main", "current": false, "isDefault": true, "worktreePath": nil},
				map[string]any{"name": "fix/reconnect", "current": true, "isDefault": false, "worktreePath": "/home/u/lokal"},
				map[string]any{"name": "feat/pairing-link", "current": false, "isDefault": false, "isRemote": true, "worktreePath": nil},
			},
			"nextCursor": nil,
		}, nil
	}
	h.a.refreshRefs()
	h.settle()

	if h.control("fix/reconnect").Disabled {
		t.Fatal("expected fix/reconnect to become enabled after refs refresh")
	}
	if h.tt.HasText("In another worktree") {
		t.Fatalf("stale 'In another worktree' subtitle remained after refs refresh: %q", h.tt.Texts())
	}
}

func TestNewThreadSnapshots(t *testing.T) {
	h := ntwHarness(t, true)
	h.look("ntw-default")

	h.click("Server: lazu-pc")
	h.look("ntw-server-menu")
	h.keys(0, ui.KeyEscape)

	h.click("Project folder")
	h.look("ntw-folder-menu")
	h.keys(0, ui.KeyEscape)

	h.click("Branch chore/redesign-desktop, uncommitted changes")
	h.look("ntw-branch-menu")
	h.keys(0, ui.KeyEscape)

	h.click("Project folder")
	h.click("New worktree")
	h.click("Branch from main")
	h.look("ntw-worktree-from")
	h.keys(0, ui.KeyEscape)
	h.click("New worktree")
	h.click("Project folder")

	h.tt.Type("Make the sidebar remember its width")
	h.b.opts.OnState(session.State{Kind: session.Offline})
	h.settle()
	h.look("ntw-offline")
	h.b.opts.OnState(session.State{Kind: session.Ready})
	h.a.draft(envID + "/new/p1").Set("")
	h.settle()

	run := "r1"
	h.shell([]state.Project{{ID: "p1", Title: "lokal", WorkspaceRoot: "/home/u/lokal"}}, []state.ThreadSummary{{
		ID: "t1", ProjectID: "p1", Title: "Working", Status: "running", ActiveRunID: &run,
	}}, 2)
	h.settle()
	h.look("ntw-busy")
	h.shell([]state.Project{{ID: "p1", Title: "lokal", WorkspaceRoot: "/home/u/lokal"}}, nil, 3)
	h.settle()

	h.b.reply["vcs.refreshStatus"] = func(map[string]any) (any, error) { return map[string]any{"isRepo": false}, nil }
	h.b.reply["vcs.listRefs"] = func(map[string]any) (any, error) { return map[string]any{"isRepo": false, "refs": []any{}}, nil }
	h.a.refreshRefs()
	h.settle()
	h.look("ntw-nogit")

	h.b.reply["vcs.refreshStatus"] = ntwStatus("chore/redesign-desktop", true, 80)
	h.b.reply["vcs.listRefs"] = ntwRefs()
	h.a.refreshRefs()
	h.a.palette.Set("dracula")
	activePalette.Set("dracula")
	h.settle()
	h.look("ntw-dracula")

	h.a.palette.Set("default")
	activePalette.Set("default")
	h.resize(480, 760)
	h.settle()
	h.look("ntw-480")
}
