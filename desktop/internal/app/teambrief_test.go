package app

import (
	"maps"
	"reflect"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/rpc"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

const leadPlan = "1. Add a `form` to the **login** page.\n2. Check the password on the server.\n3. Cover both with tests."

func teamPlan() jsonMap {
	return jsonMap{
		"revisionId": "v1", "goal": "Let people sign in", "doneWhen": []any{"The login page works", "Tests pass"},
		"limits": "No new dependencies", "plan": leadPlan, "pendingApprovalRequestId": "q1", "updatedAt": "2026-12-25T10:00:00Z",
	}
}

func with(m jsonMap, over jsonMap) jsonMap {
	out := maps.Clone(m)
	for k, v := range over {
		if v == nil {
			delete(out, k)
		} else {
			out[k] = v
		}
	}
	return out
}

// planSnap is the thread of a lead that asked about brief in request.
func planSnap(brief jsonMap, request string) threadSnap {
	extra := map[string]any{"thread": jsonMap{
		"id": "t1", "title": "Fix the bug", "agentTeamId": "m", "modelSelection": model("claude", "sonnet"), "teamBrief": brief,
	}}
	snap := threadSnap{runs: []state.Run{{ID: "r1", Ordinal: 1, Status: "completed"}}, extra: extra}
	if request != "" {
		snap.requests = []map[string]any{{"id": request, "kind": "user_input", "status": "pending"}}
		snap.items = []any{jsonMap{"id": "i-" + request, "type": "user_input_request", "requestId": request, "runId": "r1", "status": "waiting",
			"questions": []any{jsonMap{"id": "team_plan_approval", "header": "Plan approval", "question": "Goal: as text",
				"options": []any{jsonMap{"label": "Approve plan", "value": "approve_plan"}, jsonMap{"label": "Request changes", "value": "request_changes"}}}}}}
	}
	return snap
}

func openPlan(t *testing.T, brief jsonMap) *harness {
	h := newHarness(t, true, nil)
	h.b.opts.OnConfig(withSettings(twoModels, teamsNow))
	h.shell([]state.Project{project}, []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "Fix the bug", UpdatedAt: "2026-12-25T10:00:00Z"},
		{ID: "t2", ProjectID: "p1", Title: "Other work"},
	}, 1)
	h.a.choose(itemID("thread", envID, "t1"))
	h.settle()
	h.thread("t1", planSnap(brief, "q1"))
	return h
}

func (h *harness) answers() (out []map[string]any) {
	for _, s := range h.b.sent {
		if s.tag == "orchestration.answerTeamBrief" {
			out = append(out, s.payload)
		}
	}
	return out
}

func (h *harness) wantAnswer(want jsonMap) {
	h.t.Helper()
	got := h.answers()
	if len(got) == 0 {
		h.t.Fatalf("not answered; texts %q", h.tt.Texts())
	}
	if !reflect.DeepEqual(got[len(got)-1], map[string]any(want)) {
		h.t.Fatalf("sent %v\nwant %v", got[len(got)-1], want)
	}
}

func (h *harness) replace(field, text string) {
	h.t.Helper()
	if err := h.tt.Click(field); err != nil {
		h.t.Fatalf("click %q: %v", field, err)
	}
	h.tt.Frame()
	h.tt.Key(ui.Cmd, ui.KeyA)
	if text == "" {
		h.tt.Key(0, ui.KeyBackspace)
	} else {
		h.tt.Type(text)
	}
	h.settle()
}

func TestPlanCardReplacesTheQuestion(t *testing.T) {
	h := openPlan(t, teamPlan())
	h.shows("Approve this plan?", "Let people sign in", "The login page works", "Tests pass", "No new dependencies",
		"Check the password on the server.", "Approve plan", "Request changes", "Edit", "Dismiss")
	if h.tt.HasText("The agent asked a question") {
		t.Fatal("the plain question shows too")
	}
	if _, ok := h.tt.AccessNamed("Submit"); ok {
		t.Fatal("offers the question's Submit")
	}
	h.snapshot("team-plan")

	h.click("Approve plan")
	h.wantAnswer(jsonMap{"threadId": "t1", "revisionId": "v1", "decision": "approve"})
	if !h.control("Approve plan").Disabled || !h.control("Dismiss").Disabled {
		t.Fatal("can be answered twice")
	}
}

// The brief and its question come one event at a time.
func TestPlanCardWaitsForTheBrief(t *testing.T) {
	h := openPlan(t, with(teamPlan(), jsonMap{"pendingApprovalRequestId": nil}))
	h.shows("The agent asked a question")
	h.thread("t1", planSnap(teamPlan(), "q1"))
	h.shows("Approve this plan?")
}

func TestPlanCardRequestsChanges(t *testing.T) {
	h := openPlan(t, teamPlan())
	h.click("Request changes")
	if !h.control("Send").Disabled {
		t.Fatal("offers to send nothing")
	}
	h.tt.Type("  Use the existing form ")
	h.settle()
	h.snapshot("team-plan-changes")
	h.click("Send")
	h.wantAnswer(jsonMap{"threadId": "t1", "revisionId": "v1", "decision": "request_changes", "feedback": "Use the existing form"})
}

func TestPlanCardEditsAndApproves(t *testing.T) {
	h := openPlan(t, teamPlan())
	h.resize(1100, 1600) // every field in view
	h.click("Edit")
	h.snapshot("team-plan-edit")
	h.replace("Edit goal", "Let people sign in by mail")
	h.replace("Edit checks", "Mail works\n\n  Tests pass  \n")
	h.replace("Edit limits", "")
	h.replace("Edit plan", "Send a link.")
	h.click("Approve my version")
	h.wantAnswer(jsonMap{"threadId": "t1", "revisionId": "v1", "decision": "approve",
		"brief": jsonMap{"goal": "Let people sign in by mail", "doneWhen": []any{"Mail works", "Tests pass"}, "plan": "Send a link."}})
}

func TestPlanCardSendsNoBriefWithoutEdits(t *testing.T) {
	h := openPlan(t, teamPlan())
	h.click("Edit")
	h.click("Approve my version")
	h.wantAnswer(jsonMap{"threadId": "t1", "revisionId": "v1", "decision": "approve"})

	h = openPlan(t, teamPlan())
	h.click("Edit")
	h.replace("Edit goal", "Something else")
	h.click("Discard edits")
	h.shows("Let people sign in", "Approve plan")
	h.click("Edit")
	if got := h.control("Edit goal").Value; got != "Let people sign in" {
		t.Fatalf("goal %q after discarding", got)
	}
}

func TestPlanCardRefusesAnIncompleteEdit(t *testing.T) {
	h := openPlan(t, teamPlan())
	h.resize(1100, 1600) // every field in view
	h.click("Edit")
	for _, tc := range []struct{ field, text, why, back string }{
		{"Edit goal", "  ", "Write a goal.", "Let people sign in"},
		{"Edit goal", strings.Repeat("x", maxBriefGoal+1), "The goal can have at most 1000 characters.", "Let people sign in"},
		{"Edit checks", "\n", "Add at least one check.", "Tests pass"},
		{"Edit checks", strings.Repeat("x\n", maxBriefChecks+1), "There can be at most 20 checks.", "Tests pass"},
		{"Edit plan", "", "Write a plan.", leadPlan},
	} {
		h.replace(tc.field, tc.text)
		h.shows(tc.why)
		if !h.control("Approve my version").Disabled {
			t.Fatalf("%s: can approve", tc.why)
		}
		h.replace(tc.field, tc.back)
		if h.tt.HasText(tc.why) || h.control("Approve my version").Disabled {
			t.Fatalf("%s: stays", tc.why)
		}
	}
}

func TestPlanCardKeepsTheDraftWhenRefused(t *testing.T) {
	const why = "The team brief changed before your answer was submitted. Review the latest brief and try again."
	h := openPlan(t, teamPlan())
	h.b.reply["orchestration.answerTeamBrief"] = func(map[string]any) (any, error) {
		return nil, &rpc.FailError{Tag: "OrchestrationV2AnswerTeamBriefError", Message: why}
	}
	h.click("Edit")
	h.replace("Edit goal", "My goal")
	h.click("Approve my version")
	h.shows("Not answered: " + why)
	if h.control("Edit goal").Value != "My goal" || h.control("Approve my version").Disabled {
		t.Fatalf("goal %q", h.control("Edit goal").Value)
	}

	// The newer plan arrives as a new question.
	h.thread("t1", planSnap(with(teamPlan(), jsonMap{"revisionId": "v2", "goal": "The lead's new goal", "pendingApprovalRequestId": "q2"}), "q2"))
	h.shows("The lead changed the plan while you were writing.", why)
	if got := h.control("Edit goal").Value; got != "My goal" {
		t.Fatalf("goal %q", got)
	}
	if !h.control("Approve my version").Disabled {
		t.Fatal("can approve over a plan not seen")
	}
	h.snapshot("team-plan-stale")
	h.click("See the new plan")
	h.shows("The lead's new goal", "Approve plan")
	delete(h.b.reply, "orchestration.answerTeamBrief")
	h.click("Approve plan")
	h.wantAnswer(jsonMap{"threadId": "t1", "revisionId": "v2", "decision": "approve"})
}

func TestPlanCardKeepsMyVersionOverANewerPlan(t *testing.T) {
	h := openPlan(t, teamPlan())
	h.click("Edit")
	h.replace("Edit goal", "My goal")
	h.thread("t1", planSnap(with(teamPlan(), jsonMap{"revisionId": "v2", "goal": "The lead's new goal", "pendingApprovalRequestId": "q2"}), "q2"))
	h.click("Keep my version")
	if h.tt.HasText("while you were writing") {
		t.Fatal("still warns")
	}
	h.click("Approve my version")
	h.wantAnswer(jsonMap{"threadId": "t1", "revisionId": "v2", "decision": "approve",
		"brief": jsonMap{"goal": "My goal", "doneWhen": []any{"The login page works", "Tests pass"}, "limits": "No new dependencies", "plan": leadPlan}})
}

func TestPlanCardTakesUntouchedChecksOfManyLines(t *testing.T) {
	check := strings.TrimSpace(strings.Repeat("a line\n", maxBriefChecks+1))
	h := openPlan(t, with(teamPlan(), jsonMap{"doneWhen": []any{check}}))
	h.click("Edit")
	h.replace("Edit goal", "My goal")
	h.click("Approve my version")
	h.wantAnswer(jsonMap{"threadId": "t1", "revisionId": "v1", "decision": "approve",
		"brief": jsonMap{"goal": "My goal", "doneWhen": []any{check}, "limits": "No new dependencies", "plan": leadPlan}})
}

// The plain question, shown until its brief is here, stays while it is answered.
func TestPlainPlanQuestionStaysWhileAnswered(t *testing.T) {
	h := openPlan(t, with(teamPlan(), jsonMap{"pendingApprovalRequestId": nil}))
	h.click("Dismiss")
	h.shows("The agent asked a question")
}

func TestPlanCardOutdatedWithoutADraft(t *testing.T) {
	h := openPlan(t, teamPlan())
	h.b.reply["orchestration.answerTeamBrief"] = func(map[string]any) (any, error) {
		return nil, &rpc.FailError{Tag: "OrchestrationV2AnswerTeamBriefError", Message: "The team brief changed."}
	}
	h.click("Approve plan")
	h.thread("t1", planSnap(with(teamPlan(), jsonMap{"revisionId": "v2", "goal": "The lead's new goal", "pendingApprovalRequestId": "q2"}), "q2"))
	h.shows("The lead's new goal", "Not answered: The team brief changed.")
	if h.tt.HasText("Let people sign in") || h.tt.HasText("while you were writing") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
}

// A draft with nothing of the user's own takes over the newer plan.
func TestAnUntouchedEditFollowsTheNewPlan(t *testing.T) {
	h := openPlan(t, teamPlan())
	h.click("Edit")
	h.thread("t1", planSnap(with(teamPlan(), jsonMap{"revisionId": "v2", "goal": "The lead's new goal", "pendingApprovalRequestId": "q2"}), "q2"))
	if h.tt.HasText("while you were writing") || h.control("Edit goal").Value != "The lead's new goal" {
		t.Fatalf("texts %q", h.tt.Texts())
	}
}

func TestAChangeRequestGoesToTheNewPlanOnceTold(t *testing.T) {
	h := openPlan(t, teamPlan())
	h.click("Request changes")
	h.tt.Type("Smaller steps")
	h.settle()
	h.thread("t1", planSnap(with(teamPlan(), jsonMap{"revisionId": "v2", "pendingApprovalRequestId": "q2"}), "q2"))
	h.shows("The lead changed the plan while you were writing.")
	h.click("Send")
	h.wantAnswer(jsonMap{"threadId": "t1", "revisionId": "v2", "decision": "request_changes", "feedback": "Smaller steps"})
}

func TestPlanDraftsOutliveAThreadSwitch(t *testing.T) {
	h := openPlan(t, teamPlan())
	h.click("Edit")
	h.replace("Edit goal", "My goal")
	h.click("Other work")
	if h.tt.HasText("Approve this plan?") {
		t.Fatal("the card shows on another thread")
	}
	h.click("Fix the bug")
	if got := h.control("Edit goal").Value; got != "My goal" {
		t.Fatalf("goal %q", got)
	}
	h.click("Approve my version")
	if len(h.a.briefDrafts) != 0 {
		t.Fatal("the draft stays after the answer")
	}

	h = openPlan(t, teamPlan())
	h.click("Request changes")
	h.tt.Type("No")
	h.settle()
	h.click("Dismiss")
	h.wantCommand(jsonMap{"type": "thread.user-input.dismiss", "threadId": "t1", "requestId": "q1"})
	if len(h.a.briefDrafts) != 0 {
		t.Fatal("the draft stays after dismissing")
	}
}

func TestPlanDraftGoesWhenAnsweredElsewhere(t *testing.T) {
	approved := func(revision string) jsonMap {
		return jsonMap{"revisionId": revision, "status": "approved", "teamId": "m", "afterRunId": "r1"}
	}
	for name, answered := range map[string]jsonMap{
		"approved":  {"decision": approved("v1")},
		"edited":    {"revisionId": "v2", "goal": "Their goal", "decision": approved("v2")},
		"dismissed": {},
	} {
		h := openPlan(t, teamPlan())
		h.click("Edit")
		h.replace("Edit goal", "My goal")
		answered["pendingApprovalRequestId"] = nil
		h.thread("t1", planSnap(with(teamPlan(), answered), ""))
		if len(h.a.briefDrafts) != 0 || h.tt.HasText("Approve my version") {
			t.Fatalf("%s: texts %q", name, h.tt.Texts())
		}
	}
}

func TestPlanDraftGoesWithItsThread(t *testing.T) {
	h := openPlan(t, teamPlan())
	h.click("Edit")
	h.a.forgetDrafts(func(key string) bool { return key == envID+"/t1" })
	if len(h.a.briefDrafts) != 0 {
		t.Fatal("the draft stays")
	}
}

func TestOtherQuestionsStayAsTheyWere(t *testing.T) {
	ordinary := planSnap(teamPlan(), "q1")
	ordinary.items[0].(jsonMap)["questions"] = []any{jsonMap{"id": "other", "question": "Which one?", "options": []any{jsonMap{"label": "First"}}}}
	for name, snap := range map[string]threadSnap{
		"another question":           ordinary,
		"a server without briefs":    planSnap(nil, "q1"),
		"a brief that waits on else": planSnap(with(teamPlan(), jsonMap{"pendingApprovalRequestId": "q9"}), "q1"),
	} {
		h := openPlan(t, teamPlan())
		h.thread("t1", snap)
		h.shows("The agent asked a question", "Submit", "Dismiss")
		if h.tt.HasText("Approve this plan?") {
			t.Fatalf("%s: shows the plan card", name)
		}
	}
}

func TestLongPlansFold(t *testing.T) {
	plan := "## Steps\n\n" + strings.Repeat("- Do one more careful thing to the login page\n", 40) + "\nThe very end."
	h := openPlan(t, with(teamPlan(), jsonMap{"plan": plan}))
	h.shows("Show all")
	if h.tt.HasText("The very end.") {
		t.Fatal("not folded")
	}
	h.snapshot("team-plan-long")
	h.click("Show all")
	h.shows("The very end.", "Show less")

	h.resize(480, 600)
	for _, label := range []string{"Approve plan", "Request changes", "Edit", "Dismiss", "Attach files"} {
		r, ok := h.tt.Find(label)
		if label == "Attach files" { // the bottom of the message box
			r, ok = h.control(label).Bounds, true
		}
		if !ok || r.X+r.W > 480 || r.Y+r.H > 600 {
			t.Errorf("%q at %+v of 480x600", label, r)
		}
	}
	h.snapshot("team-plan-narrow")
	h.click("Edit")
	for _, label := range []string{"Approve my version", "Discard edits", "Dismiss", "Attach files"} {
		r, ok := h.tt.Find(label)
		if label == "Attach files" {
			r, ok = h.control(label).Bounds, true
		}
		if !ok || r.X+r.W > 480 || r.Y+r.H > 600 {
			t.Errorf("%q at %+v of 480x600", label, r)
		}
	}
	h.snapshot("team-plan-edit-narrow")
}

func TestThreadDetailsSayWhereThePlanStands(t *testing.T) {
	decided := func(status, team string) jsonMap {
		return with(teamPlan(), jsonMap{"pendingApprovalRequestId": nil,
			"decision": jsonMap{"revisionId": "v1", "status": status, "teamId": team, "afterRunId": "r1"}})
	}
	rewound := planSnap(decided("approved", "m"), "")
	rewound.runs[0].Status = "rolled_back"
	rewoundAsk := planSnap(teamPlan(), "q1")
	rewoundAsk.runs[0].Status = "rolled_back"
	all := []string{"Waiting for you", "Approved", "You asked for changes", "Not approved"}
	for _, tc := range []struct {
		name string
		snap threadSnap
		want string
	}{
		{"asked", planSnap(teamPlan(), "q1"), "Waiting for you"},
		{"approved", planSnap(decided("approved", "m"), ""), "Approved"},
		{"sent back", planSnap(decided("changes_requested", "m"), ""), "You asked for changes"},
		{"another team's approval", planSnap(decided("approved", "old"), ""), "Not approved"},
		{"an older revision", planSnap(with(decided("approved", "m"), jsonMap{"revisionId": "v2"}), ""), "Not approved"},
		{"dismissed", planSnap(with(teamPlan(), jsonMap{"pendingApprovalRequestId": nil}), ""), "Not approved"},
		{"the question is gone", planSnap(teamPlan(), ""), "Not approved"},
		{"rewound past the approval", rewound, "Not approved"},
		{"rewound past the question", rewoundAsk, "Not approved"},
	} {
		h := openPlan(t, teamPlan())
		h.thread("t1", tc.snap)
		h.click("Context window: not reported yet")
		h.click("Show all")
		h.shows("Team plan", "Let people sign in", "Tests pass", "Show less", tc.want)
		for _, other := range all {
			// "Approve plan" and the like are the card's.
			if other != tc.want && countText(h, other) > 0 {
				t.Fatalf("%s: also says %q", tc.name, other)
			}
		}
		if tc.name == "approved" {
			h.snapshot("team-plan-details")
		}
	}

	// A team that does not ask has no status.
	h := openPlan(t, teamPlan())
	h.b.opts.OnConfig(withSettings(twoModels, strings.Replace(teamsNow, `"flow":"fixed"`, `"flow":"fixed","planApproval":false`, 1)))
	h.click("Context window: not reported yet")
	h.shows("Team plan")
	for _, status := range all {
		if countText(h, status) > 0 {
			t.Fatalf("says %q", status)
		}
	}
}

func countText(h *harness, text string) (n int) {
	for _, t := range h.tt.Texts() {
		if t == text {
			n++
		}
	}
	return n
}
