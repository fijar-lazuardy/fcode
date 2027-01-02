package app

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/rpc"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

const shortPlan = "# Add a login page\n\n## Summary\n\nA form at `/login` that posts to the session API.\n\n1. Add the route\n2. Build the form\n3. Test both"

func planItem(id, markdown string) map[string]any {
	return map[string]any{"id": "i-" + id, "type": "proposed_plan", "threadId": "t1", "planId": id, "markdown": markdown, "status": "completed"}
}

func planArtifact(id, run, status, markdown string) map[string]any {
	return map[string]any{"id": id, "threadId": "t1", "runId": run, "kind": "proposed_plan", "status": status, "markdown": markdown}
}

func doneRun(id string, ordinal int) state.Run {
	return state.Run{ID: id, Ordinal: ordinal, Status: "completed", StartedAt: ptr("2026-12-22T10:00:00Z")}
}

// planned is a full-access thread in plan mode whose last turn proposed a plan.
func planned(markdown string) modeSnap {
	return modeSnap{runtime: state.FullAccess, interaction: state.PlanMode, threadSnap: threadSnap{
		runs:  []state.Run{doneRun("r1", 1)},
		items: []any{planItem("p1", markdown)},
		extra: map[string]any{"plans": []any{planArtifact("p1", "r1", "active", markdown)}},
	}}
}

func (h *harness) offered(label string) bool {
	info, ok := h.tt.AccessNamed(label)
	return ok && !info.Disabled
}

// Implement has to leave plan mode first, or the agent would only plan again,
// and the reference is what marks the plan done on the server.
func TestImplementLeavesPlanModeThenSendsThePlanOnce(t *testing.T) {
	h := openModeThread(t, planned(shortPlan))
	h.snapshot("plan")
	h.press("Implement")
	h.wantCommand(map[string]any{"type": "thread.interaction-mode.set", "interactionMode": "default"})
	_ = h.tt.Click("Implement")
	if got := h.commands(); len(got) != 1 {
		t.Fatalf("sent before the thread left plan mode: %v", got)
	}
	h.settle()
	_ = h.tt.Click("Implement")
	h.settle()
	if got := h.commands(); !slices.Equal(got, []string{"thread.interaction-mode.set", "message.dispatch"}) {
		t.Fatalf("commands %v", got)
	}
	cmd := h.b.last("dispatch")
	if cmd["text"] != "PLEASE IMPLEMENT THIS PLAN:\n"+shortPlan || cmd["threadId"] != "t1" ||
		!reflect.DeepEqual(cmd["sourcePlanRef"], map[string]any{"threadId": "t1", "planId": "p1"}) ||
		!reflect.DeepEqual(cmd["dispatchMode"], map[string]any{"type": "start_immediately"}) {
		t.Fatalf("sent %v", cmd)
	}
}

func TestFailedImplementCanBeRetried(t *testing.T) {
	h := openModeThread(t, planned(shortPlan))
	h.b.reply["dispatch"] = func(p map[string]any) (any, error) {
		if p["type"] == "message.dispatch" {
			return nil, &rpc.FailError{Tag: "OrchestrationError", Message: "server is restarting"}
		}
		return map[string]any{}, nil
	}
	h.click("Implement")
	if !h.tt.HasText("Plan not implemented: server is restarting") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
	// The thread did leave plan mode; that must not take the button away.
	s := planned(shortPlan)
	s.interaction = "default"
	h.thread("t1", s.snap())
	h.b.reply["dispatch"] = nil
	h.click("Implement")
	if got := h.commands(); !slices.Equal(got, []string{"thread.interaction-mode.set", "message.dispatch", "message.dispatch"}) {
		t.Fatalf("commands %v", got)
	}
}

func TestImplementDoesNotSendWhenPlanModeStays(t *testing.T) {
	h := openModeThread(t, planned(shortPlan))
	h.b.reply["dispatch"] = func(map[string]any) (any, error) {
		return nil, &rpc.FailError{Tag: "OrchestrationError", Message: "server is restarting"}
	}
	h.click("Implement")
	if got := h.commands(); len(got) != 1 || !h.offered("Implement") {
		t.Fatalf("commands %v, texts %q", got, h.tt.Texts())
	}
}

// Only the latest plan nobody acted on can be implemented.
func TestImplementIsOnlyOnTheOpenPlan(t *testing.T) {
	implements := doneRun("r2", 2)
	implements.SourcePlanRef = &state.PlanRef{ThreadID: "t1", PlanID: "p1"}
	two := func(first, second string) map[string]any {
		return map[string]any{"plans": []any{planArtifact("p1", "r1", first, "# One"), planArtifact("p2", "r2", second, "# Two")}}
	}
	for _, tc := range []struct {
		name  string
		snap  modeSnap
		offer bool
		says  string
	}{
		{"newer plan", modeSnap{interaction: state.PlanMode, threadSnap: threadSnap{
			runs: []state.Run{doneRun("r1", 1), doneRun("r2", 2)}, items: []any{planItem("p1", "# One"), planItem("p2", "# Two")}, extra: two("superseded", "active"),
		}}, true, "Replaced"},
		{"already implemented", modeSnap{interaction: "default", threadSnap: threadSnap{
			runs: []state.Run{doneRun("r1", 1), implements}, items: []any{planItem("p1", "# One")},
			extra: map[string]any{"plans": []any{planArtifact("p1", "r1", "completed", "# One")}},
		}}, false, "Implemented"},
		// ACP agents report every plan completed; the server refuses to implement those.
		{"reported completed", modeSnap{interaction: state.PlanMode, threadSnap: threadSnap{
			runs: []state.Run{doneRun("r1", 1)}, items: []any{planItem("p1", "# One")},
			extra: map[string]any{"plans": []any{planArtifact("p1", "r1", "completed", "# One")}},
		}}, false, ""},
		{"built something else since", modeSnap{interaction: "default", threadSnap: threadSnap{
			runs: []state.Run{doneRun("r1", 1), doneRun("r2", 2)}, items: []any{planItem("p1", "# One")},
			extra: map[string]any{"plans": []any{planArtifact("p1", "r1", "active", "# One")}},
		}}, false, ""},
		{"still planning", modeSnap{interaction: state.PlanMode, run: &modeRun, threadSnap: threadSnap{
			items: []any{planItem("p1", "# One")},
			extra: map[string]any{"plans": []any{planArtifact("p1", "r1", "active", "# One")}},
		}}, false, ""},
	} {
		tc.snap.runtime = state.FullAccess
		h := openModeThread(t, tc.snap)
		if got := h.offered("Implement"); got != tc.offer {
			t.Errorf("%s: Implement offered %v", tc.name, got)
		}
		if tc.says != "" && !h.tt.HasText(tc.says) || tc.says != "Implemented" && h.tt.HasText("Implemented") {
			t.Errorf("%s: texts %q", tc.name, h.tt.Texts())
		}
		if tc.offer {
			h.click("Implement")
			if ref := h.b.last("dispatch")["sourcePlanRef"].(map[string]any); ref["planId"] != "p2" {
				t.Errorf("%s: implements %v", tc.name, ref)
			}
		}
	}
}

// A reply refines the plan: it must stay in plan mode and not claim the plan.
func TestReplyInPlanModeRefinesThePlan(t *testing.T) {
	h := openModeThread(t, planned(shortPlan))
	h.click("Message")
	h.tt.Type("use OAuth instead")
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if got := h.commands(); !slices.Equal(got, []string{"message.dispatch"}) {
		t.Fatalf("commands %v", got)
	}
	if ref, claimed := h.b.last("dispatch")["sourcePlanRef"]; claimed {
		t.Fatalf("a refinement claimed the plan: %v", ref)
	}
}

// The stream, not a new snapshot, is what marks a plan implemented while the
// thread is open.
func TestPlanTurnsImplementedFromTheStream(t *testing.T) {
	h := openModeThread(t, planned(shortPlan))
	h.event(2, "plan.updated", planArtifact("p1", "r1", "completed", shortPlan))
	run := asMap(doneRun("r2", 2))
	run["sourcePlanRef"] = map[string]any{"threadId": "t1", "planId": "p1"}
	h.event(3, "run.created", run)
	h.snapshot("plan-implemented")
	if !h.tt.HasText("Implemented") || h.offered("Implement") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
}

func TestLongPlanCollapsesAndCopiesWhole(t *testing.T) {
	long := "# Migrate the queue\n\n" + strings.Repeat("- Move one more consumer over\n", 30) + "- Drop the old table\n\n"
	h := openModeThread(t, planned(long))
	if h.tt.HasText("Drop the old table") {
		t.Fatal("a long plan opened whole")
	}
	h.snapshot("plan-long")
	h.copy("Copy plan")
	if got := h.tt.Clipboard(); got != strings.TrimSpace(long)+"\n" {
		t.Fatalf("copied %q", got)
	}
	h.stale = true // the list stays at the line clicked; a view made anew shows the end
	h.click("Show all")
	if !h.tt.HasText("Drop the old table") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
	h.resize(1100, 1400)
	h.settle()
	h.stale = false
	h.click("Show less")
	if h.tt.HasText("Drop the old table") {
		t.Fatal("did not collapse again")
	}
	h.resize(480, 760)
	h.settle()
	h.snapshot("plan-narrow")
	const cardEnd = 480 - 20
	for _, label := range []string{"Show all", "Implement", "Permissions: Full access"} {
		if info, ok := h.tt.Find(label); !ok || info.W == 0 || info.X+info.W > cardEnd {
			t.Errorf("%q at %+v, past the card's end at %v", label, info, cardEnd)
		}
	}
}

func TestPlanToggleSetsTheThreadsMode(t *testing.T) {
	h := openModeThread(t, modeSnap{runtime: state.FullAccess})
	h.plus("Plan mode")
	h.press("Message")
	h.tt.Type("add a login page")
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if got := h.b.lastOfType("thread.interaction-mode.set"); got["interactionMode"] != "plan" || got["threadId"] != "t1" {
		t.Fatalf("interaction-mode.set %v", got)
	}
	if got := h.commands(); !slices.Equal(got, []string{"thread.interaction-mode.set", "message.dispatch"}) {
		t.Fatalf("commands %v", got)
	}
	h.thread("t1", modeSnap{runtime: state.FullAccess, interaction: state.PlanMode}.snap())
	h.click("Turn plan mode off")
	h.wantCommand(map[string]any{"type": "thread.interaction-mode.set", "interactionMode": "default"})
}

func TestPlanModeIsHiddenWhereTheProviderHasNone(t *testing.T) {
	h := openModeThread(t, modeSnap{provider: "muse", runtime: state.FullAccess})
	h.openMenu("Add")
	if slices.Contains(h.drawnMenu(), "Plan mode") {
		t.Fatal("offered plan mode on a provider without it")
	}
	h.closeMenu()
	// Left on by an earlier provider, it still needs a way out.
	h.thread("t1", modeSnap{provider: "muse", runtime: state.FullAccess, interaction: state.PlanMode}.snap())
	h.click("Turn plan mode off")
	h.wantCommand(map[string]any{"type": "thread.interaction-mode.set", "interactionMode": "default"})
}

func TestNewThreadCanStartInPlanMode(t *testing.T) {
	h := openNewThread(t, modeConfig("", ""))
	h.plus("Plan mode")
	h.snapshot("plan-new-thread")
	if got := h.launchModes(); got != [2]any{"full-access", "plan"} {
		t.Fatalf("launched %v", got)
	}

	h = openNewThread(t, modeConfig("", ""))
	h.plus("Plan mode")
	h.a.models[envID+"/new/p1"] = state.ModelSelection{InstanceID: "muse", Model: "muse"}
	h.settle()
	if got := h.launchModes(); got != [2]any{"full-access", "default"} {
		t.Fatalf("launched %v on a provider without plan mode", got)
	}
}

func TestRunningTurnSaysWhenItIsNotPlanning(t *testing.T) {
	h := openModeThread(t, modeSnap{runtime: state.FullAccess, interaction: state.PlanMode, run: &modeRun,
		started: &state.Modes{RuntimeMode: state.FullAccess, InteractionMode: "default"}})
	if !h.tt.HasText("The running turn is not in plan mode. The next one is.") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
}

func TestPlanTextDropsTheHeadingTheCardShows(t *testing.T) {
	for _, tc := range []struct{ md, title, body string }{
		{shortPlan, "Add a login page", "A form at `/login` that posts to the session API.\n\n1. Add the route\n2. Build the form\n3. Test both"},
		{"Just do it", "Proposed plan", "Just do it"},
		{"# Only a title", "Only a title", ""},
		{"", "Proposed plan", ""},
	} {
		if title, body := planText(tc.md); title != tc.title || body != tc.body {
			t.Errorf("%q: %q, %q", tc.md, title, body)
		}
	}
}
