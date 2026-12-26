package app

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/rpc"
	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

const (
	progressRPC = "orchestration.getTeamProgress"
	skipRPC     = "orchestration.setTeamStepSkipped"
)

func step(name, at string, canSkip, canUndo bool) jsonMap {
	return jsonMap{"step": name, "state": at, "canSkip": canSkip, "canUndo": canUndo}
}

var everyState = []any{
	step("research", "done", false, false), step("plan", "skipped", false, true),
	step("implementation", "running", true, false), step("review", "todo", true, false),
}

func rounds(limit int) jsonMap {
	return jsonMap{"used": limit, "limit": limit, "waiting": true}
}

func teamThreadInfo(over jsonMap) jsonMap {
	return with(jsonMap{"id": "t1", "title": "Fix the bug", "agentTeamId": "m", "modelSelection": model("claude", "sonnet")}, over)
}

func teamSnap(subagents ...any) threadSnap {
	return threadSnap{runs: []state.Run{{ID: "r1", Ordinal: 1, Status: "completed"}}, extra: map[string]any{
		"thread": teamThreadInfo(nil), "subagents": subagents,
	}}
}

// openLead opens the thread of a team's lead. progress is what the server
// answers about it.
func openLead(t *testing.T, progress *jsonMap, snap threadSnap, children ...state.ThreadSummary) *harness {
	h := newHarness(t, true, nil)
	h.b.opts.OnConfig(withSettings(twoModels, teamsNow))
	h.b.reply[progressRPC] = func(jsonMap) (any, error) { return *progress, nil }
	h.children(1, children...)
	h.click("Fix the bug")
	h.thread("t1", snap)
	return h
}

func (h *harness) payloads(tag string) (out []map[string]any) {
	for _, s := range h.b.sent {
		if s.tag == tag {
			out = append(out, s.payload)
		}
	}
	return out
}

func (h *harness) teamEvent(seq int, typ string, payload any) {
	h.t.Helper()
	h.b.push(h.t, state.SubscribeThreadRPC, jsonMap{"kind": "event", "sequence": seq,
		"event": jsonMap{"type": typ, "threadId": "t1", "payload": payload}})
	h.settle()
}

func (h *harness) wantAsked(n int, after string) {
	h.t.Helper()
	if got := len(h.payloads(progressRPC)); got != n {
		h.t.Fatalf("asked %d times after %s, want %d", got, after, n)
	}
}

func task(id, child, role, status string, over jsonMap) jsonMap {
	m := jsonMap{"id": id, "threadId": "t1", "runId": "r1", "origin": "app_owned", "status": status, "childThreadId": child,
		"role": role, "modelSelection": model("claude", "haiku")}
	for k, v := range over {
		m[k] = v
	}
	return m
}

func TestTeamProgressIsAskedForWhenTheAnswerMayHaveChanged(t *testing.T) {
	progress := jsonMap{"steps": everyState, "rounds": nil}
	h := openLead(t, &progress, teamSnap())
	h.wantAsked(1, "opening")
	if h.payloads(progressRPC)[0]["threadId"] != "t1" {
		t.Fatalf("asked %v", h.payloads(progressRPC))
	}
	item := state.TurnItem{ID: "a1", Type: "assistant_message", Text: "Look", Streaming: true}
	for i := range 3 {
		item.Text += "ing"
		h.teamEvent(2+i, "turn-item.updated", item)
	}
	h.wantAsked(1, "streamed text")

	seq, asked := 10, 1
	changed := func(what, typ string, payload any) {
		t.Helper()
		seq++
		h.teamEvent(seq, typ, payload)
		asked++
		h.wantAsked(asked, what)
	}
	changed("a new task", "subagent.created", task("s1", "c1", "research", "running", nil))
	seq++
	h.teamEvent(seq, "subagent.updated", task("s1", "c1", "research", "running", jsonMap{"progress": "Reading"}))
	h.wantAsked(asked, "a task's progress")
	h.children(2, childOf("t1", "c1", "Look", "running", nil))
	asked++
	h.wantAsked(asked, "its thread appearing")
	changed("its end", "subagent.updated", task("s1", "c1", "research", "completed", nil))
	changed("a verdict", "subagent.updated", task("s1", "c1", "research", "completed", jsonMap{"reviewVerdict": jsonMap{"outcome": "fail"}}))
	changed("a run", "run.created", state.Run{ID: "r2", Ordinal: 2, Status: "running"})
	changed("a user message", "message.updated", jsonMap{"id": "m1", "role": "user", "text": "Go on"})
	question := func(status string) jsonMap { return jsonMap{"id": "q1", "kind": "user_input", "status": status} }
	changed("a question", "runtime-request.updated", question("pending"))
	changed("its answer", "runtime-request.updated", question("resolved"))
	changed("a skip", "thread.metadata-updated", teamThreadInfo(jsonMap{"teamSkips": []any{jsonMap{"step": "plan"}}}))
	changed("a decision", "thread.metadata-updated", teamThreadInfo(jsonMap{"teamSkips": []any{jsonMap{"step": "plan"}},
		"teamBrief": with(teamPlan(), jsonMap{"decision": jsonMap{"revisionId": "v1", "status": "approved", "teamId": "m"}})}))
	changed("archiving", "thread.archived", teamThreadInfo(jsonMap{"archivedAt": "2026-12-25T10:00:00Z"}))
	h.b.opts.OnConfig(withSettings(twoModels, strings.Replace(teamsNow, `"flow":"fixed"`, `"flow":"auto"`, 1)))
	h.settle()
	asked++
	h.wantAsked(asked, "the team's settings")
	h.settle()
	h.wantAsked(asked, "nothing")

	h.b.opts.OnState(session.State{Kind: session.Offline})
	h.settle()
	h.wantAsked(asked, "losing the connection")
	h.b.opts.OnState(session.State{Kind: session.Ready})
	h.settle()
	h.wantAsked(asked+1, "the reconnect")

	changed = nil
	progress = jsonMap{"steps": []any{}, "rounds": nil}
	h.a.choose(itemID("thread", envID, "c1"))
	h.settle()
	h.wantAsked(asked+1, "leaving for a thread with no team")
	h.a.choose(itemID("thread", envID, "t1"))
	h.settle()
	h.wantAsked(asked+2, "coming back")
}

// A request is on its way at a time, one more follows what changed meanwhile,
// and no answer lands on another thread or team.
func TestTeamProgressRequestsDoNotPileUp(t *testing.T) {
	progress := jsonMap{"steps": []any{step("research", "todo", false, false)}, "rounds": nil}
	h := openLead(t, &progress, teamSnap())
	var held []func()
	h.a.opts.spawn = func(fn func()) { held = append(held, fn) }
	release := func() {
		t.Helper()
		for len(held) > 0 {
			fn := held[0]
			held = held[1:]
			fn()
			h.settle()
		}
	}
	h.shows("Research")
	h.teamEvent(2, "subagent.created", task("s1", "c1", "research", "running", nil))
	h.teamEvent(3, "subagent.updated", task("s1", "c1", "research", "completed", nil))
	h.teamEvent(4, "run.created", state.Run{ID: "r2", Ordinal: 2, Status: "running"})
	if len(held) != 1 {
		t.Fatalf("%d requests at once", len(held))
	}
	h.shows("Research") // the last answer stays while the next one loads
	release()
	h.wantAsked(3, "what changed meanwhile")

	h.teamEvent(5, "run.updated", state.Run{ID: "r2", Ordinal: 2, Status: "completed"})
	h.a.choose(itemID("thread", envID, "other"))
	h.settle()
	progress = jsonMap{"steps": []any{step("review", "todo", false, false)}, "rounds": nil}
	release()
	if h.tt.HasText("Review") {
		t.Fatal("another thread shows it")
	}
}

func TestTeamProgressStaysAwayWhereThereIsNone(t *testing.T) {
	progress := jsonMap{"steps": everyState, "rounds": nil}
	plain := teamSnap()
	plain.extra["thread"] = teamThreadInfo(jsonMap{"agentTeamId": nil})
	h := openLead(t, &progress, plain)
	h.wantAsked(0, "a thread without a team")

	h = newHarness(t, true, nil)
	h.b.opts.OnConfig(json.RawMessage(twoModels))
	h.children(1)
	h.click("Fix the bug")
	h.thread("t1", teamSnap())
	h.wantAsked(0, "a server without teams")

	// An older server with teams has no such request.
	h = newHarness(t, true, nil)
	h.b.opts.OnConfig(withSettings(twoModels, teamsNow))
	h.b.reply[progressRPC] = func(jsonMap) (any, error) { return nil, &rpc.FailError{Message: "Unknown request"} }
	h.children(1)
	h.click("Fix the bug")
	h.thread("t1", teamSnap())
	h.settle()
	h.settle()
	h.wantAsked(1, "a refusal")
	if h.tt.HasText("Unknown request") || h.tt.HasText("Research") {
		t.Fatalf("shows %q", h.tt.Texts())
	}
}

func (h *harness) stepLabels() (out []string) {
	for _, info := range h.tt.AccessAll() {
		for _, name := range []string{"Research: ", "Planning: ", "Implementation: ", "Review: "} {
			if strings.HasPrefix(info.Name, name) && info.Role != ui.RoleText {
				out = append(out, info.Name)
			}
		}
	}
	return out
}

func TestTeamStepsSkipAndUndo(t *testing.T) {
	progress := jsonMap{"steps": everyState, "rounds": nil}
	h := openLead(t, &progress, teamSnap()) // no child threads yet
	want := []string{"Research: done", "Planning: skipped", "Implementation: running", "Review: to do"}
	if got := h.stepLabels(); !slices.Equal(got, want) {
		t.Fatalf("steps %q", got)
	}
	h.snapshot("team-steps")
	h.click("Research: done")
	if h.tt.Menu() != nil {
		t.Fatalf("a finished step offers %q", h.tt.Menu())
	}

	choose := func(label, item string) {
		t.Helper()
		h.click(label)
		if got := h.tt.Menu(); !slices.Equal(got, []string{item}) {
			t.Fatalf("%q offers %q", label, got)
		}
		if err := h.tt.ChooseMenuItem(item); err != nil {
			t.Fatal(err)
		}
		h.settle()
	}
	var held []func()
	h.a.opts.spawn = func(fn func()) { held = append(held, fn) }
	release := func() {
		for len(held) > 0 {
			fn := held[0]
			held = held[1:]
			fn()
			h.settle()
		}
	}
	choose("Review: to do", "Skip this step")
	if !h.control("Review: to do").Disabled {
		t.Fatal("can be asked twice")
	}
	h.click("Review: to do")
	if h.tt.Menu() != nil {
		t.Fatalf("offers %q while on its way", h.tt.Menu())
	}
	progress = jsonMap{"steps": []any{step("review", "skipped", false, true)}, "rounds": nil}
	release()
	if got := h.payloads(skipRPC); len(got) != 1 || got[0]["threadId"] != "t1" || got[0]["step"] != "review" || got[0]["skipped"] != true {
		t.Fatalf("sent %v", got)
	}
	if h.control("Review: skipped").Disabled {
		t.Fatal("still off")
	}

	choose("Review: skipped", "Undo skip")
	progress = jsonMap{"steps": []any{step("review", "todo", true, false)}, "rounds": nil}
	release()
	if got := h.payloads(skipRPC); len(got) != 2 || got[1]["skipped"] != false {
		t.Fatalf("sent %v", got)
	}

	h.b.reply[skipRPC] = func(jsonMap) (any, error) {
		return nil, &rpc.FailError{Message: "Thread t1 is archived."}
	}
	choose("Review: to do", "Skip this step")
	release()
	h.shows("Not skipped: Thread t1 is archived.")
	if h.control("Review: to do").Disabled {
		t.Fatal("cannot be tried again")
	}
	h.snapshot("team-steps-refused")

	// A lost answer keeps the steps, and a reconnect asks again, however short
	// the break was.
	h.b.reply[progressRPC] = func(jsonMap) (any, error) { return nil, errors.New("timed out") }
	h.teamEvent(2, "run.created", state.Run{ID: "r2", Ordinal: 2, Status: "running"})
	release()
	if len(h.stepLabels()) == 0 {
		t.Fatal("a lost answer takes the steps away")
	}
	h.b.reply[progressRPC] = func(jsonMap) (any, error) {
		return jsonMap{"steps": []any{step("review", "running", false, false)}, "rounds": nil}, nil
	}
	h.b.opts.OnState(session.State{Kind: session.Offline})
	h.b.opts.OnState(session.State{Kind: session.Ready})
	h.settle()
	release()
	h.control("Review: running")
}

func TestARefusedSkipIsNotToldOnAnotherThread(t *testing.T) {
	progress := jsonMap{"steps": everyState, "rounds": nil}
	h := openLead(t, &progress, teamSnap())
	h.b.reply[skipRPC] = func(jsonMap) (any, error) { return nil, &rpc.FailError{Message: "No."} }
	var held []func()
	h.a.opts.spawn = func(fn func()) { held = append(held, fn) }
	h.a.skipTeamStep(h.a.env(envID), "review", true)
	h.a.choose(itemID("thread", envID, "other"))
	h.settle()
	for _, fn := range held {
		fn()
	}
	h.stale = true // a toast shows once
	h.settle()
	h.shows("Not skipped: No.")
	if h.a.sendErr != "" {
		t.Fatalf("says %q by the message box", h.a.sendErr)
	}
}

func TestTeamProgressOfAnEarlierTeamIsDropped(t *testing.T) {
	progress := jsonMap{"steps": []any{step("research", "todo", false, false)}, "rounds": nil}
	h := openLead(t, &progress, teamSnap())
	var held []func()
	h.a.opts.spawn = func(fn func()) { held = append(held, fn) }
	h.teamEvent(2, "run.created", state.Run{ID: "r2", Ordinal: 2, Status: "running"})
	h.teamEvent(3, "thread.metadata-updated", teamThreadInfo(jsonMap{"agentTeamId": "other"}))
	if len(held) != 1 {
		t.Fatalf("%d requests", len(held))
	}
	held[0]()
	h.settle()
	if len(h.stepLabels()) != 0 {
		t.Fatal("shows the steps of the team before")
	}
}

func TestTeamOutOfFixRounds(t *testing.T) {
	for limit, want := range []string{
		"This team allows no fix after a failed review. Reply to let it go on.",
		"The lead used its one fix round. Reply to let it go on.",
		"The lead used its 2 fix rounds. Reply to let it go on.",
	} {
		// An Auto team has no steps.
		progress := jsonMap{"steps": []any{}, "rounds": rounds(limit)}
		h := openLead(t, &progress, teamSnap())
		h.shows(want)
		if len(h.stepLabels()) != 0 {
			t.Fatalf("steps %q", h.stepLabels())
		}
		if limit == 2 {
			h.snapshot("team-rounds")
			h.resize(480, 600)
			h.snapshot("team-rounds-narrow")
		}
		progress = jsonMap{"steps": []any{}, "rounds": jsonMap{"used": 0, "limit": 2, "waiting": false}}
		h.teamEvent(2, "message.updated", jsonMap{"id": "m1", "role": "user", "text": "Go on"})
		if h.tt.HasText(want) {
			t.Fatal("still waiting")
		}
	}
}

var verdictChecks = jsonMap{"outcome": "fail", "checks": []any{
	jsonMap{"check": "The login page works", "status": "pass", "reason": "Signed in with a test account."},
	jsonMap{"check": "Tests pass", "status": "fail", "reason": "TestLogin fails: the password is compared before it is hashed."},
	jsonMap{"check": "No new dependencies", "status": "not_verified", "reason": "The lock file could not be read."},
}, "findings": []any{"auth.go:41 compares the plain password.", "No test covers a wrong password."}, "briefRevisionId": "v1"}

func reviews() (threadSnap, []state.ThreadSummary) {
	verdict := func(outcome string) jsonMap {
		return jsonMap{"reviewVerdict": with(verdictChecks, jsonMap{"outcome": outcome})}
	}
	snap := teamSnap(
		// Reviewed twice: the newest verdict counts.
		task("s0", "c1", "review", "completed", verdict("fail")),
		task("s1", "c1", "review", "completed", verdict("pass")),
		task("s2", "c2", "review", "completed", verdict("fail")),
		task("s3", "c3", "review", "completed", verdict("not_verified")),
		task("s4", "c4", "review", "completed", verdict("missing")),
		task("s5", "c5", "review", "completed", verdict("something_new")),
		task("s6", "c6", "implementation", "completed", nil),
		// A follow-up: the role and the verdict stay.
		task("s7", "c2", "review", "completed", jsonMap{"role": "advisor"}),
		jsonMap{"id": "n1", "threadId": "t1", "origin": "provider_native", "status": "completed", "childThreadId": "c7", "role": "review"},
	)
	children := []state.ThreadSummary{
		childOf("t1", "c1", "Check the login page", "completed", nil),
		childOf("t1", "c2", "Check the tests of the whole project for flakiness", "completed", nil),
		childOf("t1", "c3", "Check the lock file", "completed", nil),
		childOf("t1", "c4", "Check the docs", "completed", nil),
		childOf("t1", "c5", "Check the names", "completed", nil),
		childOf("t1", "c6", "Build the form", "completed", nil),
		childOf("t1", "c7", "Explore", "completed", nil),
		childOf("t1", "c8", "Plain helper", "completed", nil),
	}
	return snap, children
}

func TestTeamTaskRowsSayWhoAndWhat(t *testing.T) {
	progress := jsonMap{"steps": []any{}, "rounds": nil}
	snap, children := reviews()
	h := openLead(t, &progress, snap, children...)
	h.click("8 child threads · 8 done")
	h.resize(1100, 800)
	for _, label := range []string{
		"Check the login page, Review, Haiku", "Verdict of Check the login page: Pass",
		"Verdict of Check the tests of the whole project for flakiness: Fail",
		"Verdict of Check the lock file: Not verified", "Verdict of Check the docs: No verdict",
		"Check the names, Review, Haiku, done", "Build the form, Implementation, Haiku, done",
		"Explore, done", "Plain helper, done",
	} {
		h.wantControl(label)
	}
	h.snapshot("team-rows")

	h.click("Verdict of Check the tests of the whole project for flakiness: Fail")
	h.shows("The login page works", "TestLogin fails: the password is compared before it is hashed.", "Not verified",
		"Findings", "No test covers a wrong password.")
	if h.a.threadID != "t1" {
		t.Fatal("the verdict opened the thread")
	}
	h.snapshot("team-verdict")
	h.resize(480, 600)
	h.snapshot("team-verdict-narrow")
	h.tt.Key(0, ui.KeyEscape)
	h.settle()
	if h.tt.HasText("Findings") {
		t.Fatal("still open")
	}
	h.snapshot("team-rows-narrow")
	h.resize(1100, 800)
	h.click("Check the login page, Review, Haiku")
	if h.a.threadID != "c1" {
		t.Fatalf("opened %q", h.a.threadID)
	}
}

// A plan card keeps its buttons with the steps, the waiting line and an open
// child list above it, and so does a long question.
func TestCardsStayInReachBelowTheSteps(t *testing.T) {
	progress := jsonMap{"steps": everyState, "rounds": rounds(2)}
	var children []state.ThreadSummary
	var tasks []any
	for _, id := range []string{"c1", "c2", "c3", "c4", "c5"} {
		children = append(children, childOf("t1", id, "Research "+id, "running", nil))
		tasks = append(tasks, task("s"+id, id, "research", "running", nil))
	}
	plan := "## Steps\n\n" + strings.Repeat("- Do one more careful thing to the login page\n", 40)
	question := planSnap(with(teamPlan(), jsonMap{"plan": plan}), "q1")
	question.extra["subagents"] = tasks
	long := teamSnap(tasks...)
	long.requests = []map[string]any{{"id": "q2", "kind": "user_input", "status": "pending"}}
	long.items = []any{jsonMap{"id": "i-q2", "type": "user_input_request", "requestId": "q2", "status": "waiting",
		"questions": []any{jsonMap{"id": "a", "header": "Which", "question": strings.Repeat("Which of these do you want? ", 30),
			"options": []any{jsonMap{"label": "One"}, jsonMap{"label": "Two"}}}}}}
	for name, tc := range map[string]struct {
		snap    threadSnap
		buttons []string
	}{
		"plan":     {question, []string{"Approve plan", "Request changes", "Edit", "Dismiss", "Attach files"}},
		"question": {long, []string{"Submit", "Dismiss", "Attach files"}},
	} {
		h := openLead(t, &progress, tc.snap, children...)
		h.resize(480, 600)
		h.settle()
		h.shows("5 child threads · 5 working")
		for _, label := range tc.buttons {
			r, ok := h.tt.Find(label)
			if label == "Attach files" { // the bottom of the message box
				r, ok = h.control(label).Bounds, true
			}
			if !ok || r.X+r.W > 480 || r.Y+r.H > 600 {
				t.Errorf("%s: %q at %+v of 480x600", name, label, r)
			}
		}
		if r := h.control("Send").Bounds; r.Y+r.H > 600 {
			t.Errorf("%s: the message box ends at %v", name, r.Y+r.H)
		}
		h.snapshot("team-steps-" + name + "-narrow")
	}
}
