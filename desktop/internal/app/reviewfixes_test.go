package app

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// holdWork keeps background work until the test runs it, in any order.
func (h *harness) holdWork() (run func(i int)) {
	var held []func()
	h.a.opts.spawn = func(fn func()) { held = append(held, fn) }
	return func(i int) {
		h.t.Helper()
		if i >= len(held) {
			h.t.Fatalf("work %d of %d", i, len(held))
		}
		held[i]()
		h.flush()
	}
}

func (h *harness) runWork() { h.a.opts.spawn = func(fn func()) { fn() } }

// elsewhere has the app on another thread, without the loads opening it makes.
func (h *harness) elsewhere() *gitPanel {
	h.a.threadID = "t2"
	return h.a.getGitPanel(h.a.env(envID))
}

func TestGitActionReloadsItsOwnPanel(t *testing.T) {
	h := commitThread(t, dirtyTree)
	e := h.a.env(envID)
	gp := h.a.getGitPanel(e)
	run := h.holdWork()
	h.a.do(func() { h.a.runGitAction(e, project.WorkspaceRoot, gitCommit) })()
	other := h.elsewhere()
	h.runWork()
	h.b.reply["vcs.refreshStatus"] = commitStatus(map[string]any{"aheadCount": 1})
	run(0)
	if other.refName != "" || other.isRepo {
		t.Errorf("the other thread got this folder's status: %q", other.refName)
	}
	if gp.aheadCount != 1 || gp.hasChanges {
		t.Errorf("the panel of the action was not read again: ahead %d", gp.aheadCount)
	}
}

func TestSwitchBranchReloadsItsOwnPanel(t *testing.T) {
	h := commitThread(t, dirtyTree)
	e := h.a.env(envID)
	gp := h.a.getGitPanel(e)
	run := h.holdWork()
	h.a.switchBranch(e, gp, project.WorkspaceRoot, "main", false)
	other := h.elsewhere()
	h.runWork()
	h.b.reply["vcs.refreshStatus"] = commitStatus(map[string]any{"refName": "main", "aheadCount": 7})
	run(0)
	if other.isRepo {
		t.Error("the other thread got this folder's status")
	}
	if gp.aheadCount != 7 {
		t.Errorf("the switched panel was not read again: ahead %d", gp.aheadCount)
	}
}

func TestOpenOnServerErrorStaysWithItsThread(t *testing.T) {
	h := commitThread(t, dirtyTree)
	e := h.a.env(envID)
	gp := h.a.getGitPanel(e)
	h.b.opts.OnConfig([]byte(`{"type":"snapshot","config":{"providers":[],"settings":{},"availableEditors":["zed"]}}`))
	h.b.reply["shell.openInEditor"] = func(map[string]any) (any, error) { return nil, errors.New("no") }
	run := h.holdWork()
	h.a.openOnServer(e, "/repo", "a.go")
	other := h.elsewhere()
	run(0)
	if other.treeErr[""] != "" || gp.treeErr[""] == "" {
		t.Errorf("the error is %q there and %q here", other.treeErr[""], gp.treeErr[""])
	}
}

// A commit that failed to push was still made: the folder is read again and
// only then is the message done with.
func TestFailedGitActionReadsAgain(t *testing.T) {
	phase := func(names ...string) (out streamEvents) {
		for _, n := range names {
			out = append(out, map[string]any{"kind": "phase_started", "phase": n})
		}
		return out
	}
	for _, tc := range []struct {
		name   string
		events streamEvents
		kept   string
	}{
		{"commit failed", phase("commit"), "fix it"},
		{"push failed", phase("commit", "push"), ""},
		{"PR failed", phase("commit", "push", "pr"), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := commitThread(t, dirtyTree)
			gp := h.a.getGitPanel(h.a.env(envID))
			gp.commitMsg.Set("fix it")
			h.settle()
			h.b.reply["git.runStackedAction"] = func(map[string]any) (any, error) {
				return tc.events, errors.New("rejected by the remote")
			}
			before := h.calls("vcs.refreshStatus")
			h.click("Commit & push")
			if h.calls("vcs.refreshStatus") == before {
				t.Error("the status was not read again")
			}
			if got := gp.commitMsg.Peek(); got != tc.kept {
				t.Errorf("message %q, want %q", got, tc.kept)
			}
			h.shows("rejected by the remote")
		})
	}
}

func TestCommitClosesTheFileNoLongerChanged(t *testing.T) {
	h := commitThread(t, dirtyTree)
	e := h.a.env(envID)
	gp := h.a.getGitPanel(e)
	h.a.do(func() { h.a.selectDiff(gp, "internal/app/theme.go") })()
	h.settle()
	h.b.reply["vcs.refreshStatus"] = commitStatus(map[string]any{"aheadCount": 1})
	before := h.calls("review.getDiffPreview")
	h.a.do(func() { h.a.runGitAction(e, project.WorkspaceRoot, gitCommit) })()
	h.settle()
	if h.calls("review.getDiffPreview") == before {
		t.Error("the diff was not read again")
	}
	if gp.selectedFile != "" {
		t.Errorf("%q is still open", gp.selectedFile)
	}
}

func onePatch(line string) string {
	return "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-old\n+" + line + "\n"
}

func previewReply(line string) func(map[string]any) (any, error) {
	return func(map[string]any) (any, error) {
		return map[string]any{"sources": []any{map[string]any{"kind": "working-tree", "diff": onePatch(line)}}}, nil
	}
}

var completed = []state.Run{{ID: "r1", Ordinal: 1, Status: "completed"}}

// A reply to a load that another replaced is dropped, whenever it comes.
func TestOlderDiffDoesNotOverwriteNewer(t *testing.T) {
	for _, source := range []string{"working", "thread"} {
		t.Run(source, func(t *testing.T) {
			h := openThread(t, threadSnap{runs: completed})
			e := h.a.env(envID)
			gp := h.a.getGitPanel(e)
			gp.source = source
			tag := "review.getDiffPreview"
			reply := previewReply
			if source == "thread" {
				tag = "orchestration.getFullThreadDiff"
				reply = func(line string) func(map[string]any) (any, error) {
					return func(map[string]any) (any, error) { return map[string]any{"diff": onePatch(line)}, nil }
				}
			}
			run := h.holdWork()
			h.a.refreshChanges(e, project.WorkspaceRoot)
			h.a.refreshChanges(e, project.WorkspaceRoot)
			got := func() string {
				if source == "thread" {
					return gp.turnDiffText
				}
				return gp.diffText
			}
			// Each refresh of the working tree also reads the status.
			first, second := 0, 1
			if source == "working" {
				first, second = 1, 3
			}
			h.b.reply[tag] = reply("newer")
			run(second)
			h.b.reply[tag] = reply("older")
			run(first)
			if !strings.Contains(got(), "+newer") {
				t.Errorf("shows %q", got())
			}
		})
	}
}

func TestLoadingAnySourceSettlesStaleChanges(t *testing.T) {
	for name, snap := range map[string]threadSnap{"thread": {runs: completed}, "thread without turns": {}, "branch": {}, "working": {}} {
		t.Run(name, func(t *testing.T) {
			h := openThread(t, snap)
			e := h.a.env(envID)
			gp := h.a.getGitPanel(e)
			gp.source, _, _ = strings.Cut(name, " ")
			gp.changesStale = true
			h.a.loadChangesSource(e, project.WorkspaceRoot)
			h.settle()
			if gp.changesStale {
				t.Error("still stale, so every turn to the tab loads again")
			}
		})
	}
}

// Meant for -race: the thread's runs are written by its stream.
func TestThreadDiffReadsRunsUnderTheLock(t *testing.T) {
	h := openThread(t, threadSnap{runs: completed})
	e := h.a.env(envID)
	gp := h.a.getGitPanel(e)
	h.holdWork()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := range 200 {
			e.mu.Lock()
			e.threads["t1"].data.Runs = []state.Run{{ID: "r1", Ordinal: i + 1, Status: "completed"}}
			e.config.Editors = []string{"zed"}
			e.mu.Unlock()
		}
	}()
	for range 200 {
		gp.turnDiffLoading = false
		h.a.loadThreadDiff(e, "t1")
		h.a.openOnServer(e, "/repo", "a.go")
	}
	<-done
}

// The more menu and the commit area's menu have one rule for a pull request.
func TestCreatePRRule(t *testing.T) {
	clean := map[string]any{"aheadOfDefaultCount": 2}
	pr := func(state string) map[string]any {
		return merged(clean, map[string]any{"pr": map[string]any{"number": 3, "url": "https://x", "state": state}})
	}
	for _, tc := range []struct {
		name   string
		status map[string]any
		want   bool
	}{
		{"ahead of default", clean, true},
		{"merged PR", pr("merged"), true},
		{"closed PR", pr("closed"), true},
		{"open PR", pr("open"), false},
		{"behind", merged(clean, map[string]any{"behindCount": 1}), false},
		{"nothing over default", map[string]any{"aheadOfDefaultCount": 0}, false},
		{"commit area has it", merged(clean, map[string]any{"aheadCount": 1}), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := openThread(t, threadSnap{})
			h.b.reply["vcs.refreshStatus"] = commitStatus(tc.status)
			h.a.loadGitStatus(h.a.env(envID), project.WorkspaceRoot)
			h.settle()
			h.click("Thread actions")
			if got := slices.Contains(h.drawnMenu(), "Create PR"); got != tc.want {
				t.Errorf("Create PR shown: %v", got)
			}
		})
	}
}

func TestStatusWithoutProviderForgetsIt(t *testing.T) {
	h := commitThread(t, dirtyTree)
	gp := h.a.getGitPanel(h.a.env(envID))
	h.status(map[string]any{"sourceControlProvider": nil})
	if gp.sourceProvider != "" {
		t.Errorf("provider %q", gp.sourceProvider)
	}
}

func TestAnotherThreadClosesThePanelsPopups(t *testing.T) {
	h := commitThread(t, dirtyTree)
	e := h.a.env(envID)
	gp := h.a.getGitPanel(e)
	pp := h.a.getPRPanel(e, "p1")
	ip := h.a.getIssuePanel(e, "p1")
	scope := h.a.getITSettings(e).picker("linear", "p1")
	all := []*ui.Signal[bool]{gp.bases.open, gp.textGenModelOpen, gp.commitMenu, gp.branches.open,
		pp.authorPickerOpen, pp.mergeMenuOpen, pp.labels.open, pp.reviewers.open,
		ip.statePickerOpen, ip.labelPickerOpen, ip.assigneePickerOpen, ip.scopePickOpen, scope}
	for _, open := range all {
		open.Set(true)
	}
	pp.actionMenuOpen = true
	h.a.do(func() { h.a.choose(itemID("new", envID, "p1")) })()
	for i, open := range all {
		if open.Peek() {
			t.Errorf("popup %d stayed open", i)
		}
	}
	if pp.actionMenuOpen {
		t.Error("the PR action menu stayed open")
	}
}

func TestModelSaveErrorShowsAboveTheMessage(t *testing.T) {
	h := commitThread(t, dirtyTree)
	h.a.do(func() { h.a.getGitPanel(h.a.env(envID)).modelErr = "Model not saved: the disk is full" })()
	h.settle()
	text, ok := h.tt.Find("Model not saved: the disk is full")
	field, ok2 := h.widget("Commit message")
	if !ok || !ok2 || text.Y+text.H > field.Bounds.Y {
		t.Errorf("the error is at %v, the field at %v", text, field.Bounds)
	}
}

func TestHelperControlSizes(t *testing.T) {
	h := commitThread(t, dirtyTree)
	gp := h.a.getGitPanel(h.a.env(envID))
	h.click("Change model")
	row := h.bounds("Claude Opus 5.6 with a long context")
	if row.H != 32 {
		t.Errorf("a model row is %v high", row.H)
	}
	h.keys(0, ui.KeyEscape)
	h.a.do(func() { h.a.selectDiff(gp, "internal/app/theme.go") })()
	h.settle()
	if b := h.bounds("Back to files"); b.H != 28 || b.W != 28 {
		t.Errorf("back is %v by %v", b.W, b.H)
	}
}

// Beside a long title both keep a readable part, or the project goes with its gap.
func TestProjectPrefixBesideALongTitle(t *testing.T) {
	title := "Rework the whole of " + longName
	shown := func(t *testing.T, name string, width float32) (*harness, bool) {
		h := headerHarness(t, title, longBranch)
		p := maps.Clone(map[string]state.Project{"p": project})["p"]
		p.Title = name
		h.shell([]state.Project{p}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Row", Status: "running"}}, 2)
		h.a.sidebarWidth.Set(sidebarMinW)
		h.resize(width, 760)
		h.settle()
		_, ok := h.prefix(name)
		return h, ok
	}
	for _, name := range []string{"App", "the-very-long-project-name"} {
		t.Run(name, func(t *testing.T) {
			h, ok := shown(t, name, 800)
			if !ok {
				t.Fatalf("no prefix in %q", h.tt.Texts())
			}
			prefix, _ := h.prefix(name)
			heading, _ := h.tt.Find(title)
			if name == "App" && prefix.W < 30 || prefix.W < 40 && name != "App" {
				t.Errorf("the project has %v", prefix.W)
			}
			if heading.W < 60 {
				t.Errorf("the title has %v", heading.W)
			}
			h.look("topbar-sidebar-shut-long-title")
		})
	}
	t.Run("no room", func(t *testing.T) {
		h, ok := shown(t, "the-very-long-project-name", 368+sidebarMinW+4+2)
		heading, _ := h.tt.Find(title)
		branch := h.bounds("Switch branch")
		if ok {
			prefix, _ := h.prefix("the-very-long-project-name")
			if prefix.W < 40 {
				t.Errorf("the project has only %v", prefix.W)
			}
		}
		if heading.X+heading.W > branch.X {
			t.Error(fmt.Sprint("the title runs into the branch: ", heading, branch))
		}
	})
}

// A source picked while an action runs is read, not left empty, and the working
// tree is read anew when it is picked again.
func TestGitActionKeepsTheSourcePickedMeanwhile(t *testing.T) {
	for source, tag := range map[string]string{"thread": "orchestration.getFullThreadDiff", "branch": "review.getDiffPreview"} {
		t.Run(source, func(t *testing.T) {
			h := openThread(t, threadSnap{runs: completed})
			e := h.a.env(envID)
			gp := h.a.getGitPanel(e)
			gp.diffLoaded = true
			h.b.reply[tag] = func(map[string]any) (any, error) {
				return map[string]any{"diff": onePatch("new"), "sources": []any{map[string]any{"kind": "branch-range", "diff": onePatch("new")}}}, nil
			}
			run := h.holdWork()
			h.a.do(func() { h.a.runGitAction(e, project.WorkspaceRoot, gitPush) })()
			gp.source = source
			h.a.refreshChanges(e, project.WorkspaceRoot)
			h.runWork()
			run(0)
			run(1) // the answer from before the action ended
			if text := gp.turnDiffText + gp.branchDiffText; !strings.Contains(text, "+new") {
				t.Errorf("the diff shows %q", text)
			}
			if gp.diffLoaded {
				t.Error("the working tree from before the action counts as loaded")
			}
		})
	}
}
