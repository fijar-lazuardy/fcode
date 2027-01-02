package app

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/rpc"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// modeConfig has a provider with every mode and one, like Muse, with two and
// no plan mode. rest is more of the config, starting with a comma.
func modeConfig(settings, rest string) json.RawMessage {
	return json.RawMessage(`{"type":"snapshot","config":{"providers":[
		{"instanceId":"claude","driver":"claudeAgent","displayName":"Claude","enabled":true,"status":"ready","showInteractionModeToggle":true,
			"models":[{"slug":"haiku","name":"Claude Haiku","isDefault":true}]},
		{"instanceId":"muse","driver":"muse","displayName":"Muse Code","enabled":true,"status":"ready","showInteractionModeToggle":false,
			"supportedRuntimeModes":["approval-required","full-access"],"models":[{"slug":"muse","name":"Muse"}]}],
		"settings":{` + settings + `}` + rest + `}}`)
}

const acme = `,"managedPolicy":{"organization":"Acme","lockedSettings":[],"limits":{"maxRuntimeMode":"auto-accept-edits"}}`

type modeSnap struct {
	provider, runtime, interaction string
	run                            *state.Run
	started                        *state.Modes // of the run's turn
	switches                       bool         // the session takes a new mode while a turn runs
	threadSnap
}

func (s modeSnap) snap() threadSnap {
	out := s.threadSnap
	if s.provider == "" {
		s.provider = "claude"
	}
	if s.interaction == "" {
		s.interaction = "default"
	}
	model := map[string]string{"claude": "haiku", "muse": "muse"}[s.provider]
	extra := map[string]any{"thread": map[string]any{
		"id": "t1", "title": "Fix the bug", "runtimeMode": s.runtime, "interactionMode": s.interaction,
		"modelSelection": map[string]any{"instanceId": s.provider, "model": model},
	}}
	if s.run != nil {
		out.runs = append(out.runs, *s.run)
		extra["attempts"] = []any{map[string]any{"id": "at1", "runId": "r1", "status": "running", "startedModes": s.started}}
		extra["providerThreads"] = []any{map[string]any{"id": "pt1", "appThreadId": "t1", "providerSessionId": "s1"}}
		extra["providerSessions"] = []any{map[string]any{"id": "s1", "status": "running",
			"capabilities": map[string]any{"sessions": map[string]any{"supportsRuntimeModeSwitchInSession": s.switches}}}}
	}
	for k, v := range out.extra {
		extra[k] = v
	}
	out.extra = extra
	return out
}

func openModeThread(t *testing.T, s modeSnap) *harness {
	h := newHarness(t, true, nil)
	h.b.opts.OnConfig(modeConfig("", ""))
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix the bug"}}, 1)
	h.click("Fix the bug")
	h.thread("t1", s.snap())
	return h
}

func (h *harness) event(seq int, typ string, payload any) {
	h.b.push(h.t, state.SubscribeThreadRPC, map[string]any{"kind": "event", "sequence": seq,
		"event": map[string]any{"type": typ, "threadId": "t1", "payload": payload}})
	h.settle()
}

// press clicks without letting what the server answered come back yet.
func (h *harness) press(label string) {
	h.t.Helper()
	if err := h.tt.Click(label); err != nil {
		h.t.Fatalf("click %q: %v; texts %q", label, err, h.tt.Texts())
	}
}

func (h *harness) commands() []string {
	var out []string
	for _, s := range h.b.sent {
		if typ, _ := s.payload["type"].(string); s.tag == "dispatch" && typ != "thread.visit" {
			out = append(out, typ)
		}
	}
	return out
}

// The control never claims a stricter mode than the one in force: it shows the
// server's until the thread's own stream carries the change.
func TestPermissionShowsTheModeInForceUntilTheStreamHasTheChange(t *testing.T) {
	h := openModeThread(t, modeSnap{runtime: state.FullAccess})
	h.b.reply["dispatch"] = func(map[string]any) (any, error) { return map[string]any{"sequence": 7}, nil }
	h.click("Permissions: Full access")
	h.click("Supervised")
	h.wantCommand(map[string]any{"type": "thread.runtime-mode.set", "runtimeMode": "approval-required"})
	if !h.tt.HasText("Full access") || h.tt.HasText("Supervised") {
		t.Fatalf("shown before the server had it: %q", h.tt.Texts())
	}
	h.event(7, "thread.runtime-mode-updated", map[string]any{"id": "t1", "projectId": "p1", "runtimeMode": "approval-required", "interactionMode": "default"})
	if !h.tt.HasText("Supervised") || h.tt.HasText("Full access") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
	// Another client can loosen it again; that must show too.
	h.event(8, "thread.runtime-mode-updated", map[string]any{"id": "t1", "projectId": "p1", "runtimeMode": "full-access", "interactionMode": "default"})
	if !h.tt.HasText("Full access") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
}

func TestFailedPermissionChangeSaysSoAndKeepsTheRealMode(t *testing.T) {
	h := openModeThread(t, modeSnap{runtime: state.FullAccess})
	h.b.reply["dispatch"] = func(map[string]any) (any, error) {
		return nil, &rpc.FailError{Tag: "OrchestrationError", Message: "background work is running"}
	}
	h.click("Permissions: Full access")
	h.click("Supervised")
	if !h.tt.HasText("Permissions not changed: background work is running") || !h.tt.HasText("Full access") || h.tt.HasText("Supervised") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
	h.b.reply["dispatch"] = nil
	h.click("Permissions: Full access")
	h.click("Supervised") // and it can be tried again
	if got := h.commands(); len(got) != 2 {
		t.Fatalf("commands %v", got)
	}
}

// The server handles each request on its own, so a message sent with the
// change still on its way could start with full access.
func TestMessageWaitsForThePermissionChange(t *testing.T) {
	h := openModeThread(t, modeSnap{runtime: state.FullAccess})
	h.press("Permissions: Full access")
	h.press("Supervised")
	h.press("Message")
	h.tt.Type("delete the old files")
	h.tt.Key(0, ui.KeyEnter)
	if got := h.commands(); !slices.Equal(got, []string{"thread.runtime-mode.set"}) {
		t.Fatalf("sent before the server confirmed the mode: %v", got)
	}
	h.settle()
	if got := h.commands(); !slices.Equal(got, []string{"thread.runtime-mode.set", "message.dispatch"}) {
		t.Fatalf("commands %v", got)
	}
	if text := h.b.last("dispatch")["text"]; text != "delete the old files" {
		t.Fatalf("text %v", text)
	}
}

func TestMessageIsNotSentWhenThePermissionChangeFails(t *testing.T) {
	h := openModeThread(t, modeSnap{runtime: state.FullAccess})
	h.b.reply["dispatch"] = func(map[string]any) (any, error) {
		return nil, &rpc.FailError{Tag: "OrchestrationError", Message: "background work is running"}
	}
	h.press("Permissions: Full access")
	h.press("Supervised")
	h.press("Message")
	h.tt.Type("delete the old files")
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if got := h.commands(); !slices.Equal(got, []string{"thread.runtime-mode.set"}) {
		t.Fatalf("ran under the old mode: %v", got)
	}
	if h.a.draftText(envID+"/t1") != "delete the old files" || len(h.a.sending) != 0 {
		t.Fatalf("draft %q, sending %v", h.a.draftText(envID+"/t1"), h.a.sending)
	}
	if !h.tt.HasText("Not sent: the thread's settings did not change. background work is running") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
}

// A queued message would start under the old mode too.
func TestQueueWaitsForThePermissionChange(t *testing.T) {
	h := openModeThread(t, modeSnap{runtime: state.FullAccess, threadSnap: threadSnap{
		runs:  []state.Run{queuedRun("qa", 1, true)},
		extra: map[string]any{"messages": []any{map[string]any{"id": "m-qa", "role": "user", "text": "Then run the tests"}}},
	}})
	h.press("Permissions: Full access")
	h.press("Supervised")
	_ = h.tt.Click("Resume")
	if got := h.commands(); !slices.Equal(got, []string{"thread.runtime-mode.set"}) {
		t.Fatalf("commands %v", got)
	}
	h.settle()
	h.click("Resume")
	h.wantCommand(map[string]any{"type": "queue.resume"})
}

func TestOnlyTheProvidersPermissionModesAreOffered(t *testing.T) {
	h := openModeThread(t, modeSnap{provider: "muse", runtime: state.FullAccess})
	h.click("Permissions: Full access")
	if !h.tt.HasText("Supervised") || h.tt.HasText("Auto") || h.tt.HasText("Edit files") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
	// The server runs a mode the provider lacks as Supervised, so that is what it says.
	h.thread("t1", modeSnap{provider: "muse", runtime: state.Auto}.snap())
	if _, ok := h.tt.AccessNamed("Permissions: Supervised"); !ok {
		t.Fatalf("texts %q", h.tt.Texts())
	}
}

func TestPolicyCapsThePermissionModes(t *testing.T) {
	h := openModeThread(t, modeSnap{runtime: state.FullAccess})
	h.b.opts.OnConfig(modeConfig("", acme))
	h.settle()
	if !h.tt.HasText("Acme limits threads to Edit files. Change this thread's permissions to continue.") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
	h.click("Permissions: Full access")
	_ = h.tt.Click("Auto")
	h.settle()
	if got := h.commands(); len(got) != 0 {
		t.Fatalf("sent a mode above the ceiling: %v", got)
	}
	h.snapshot("permissions-policy")
	h.click("Edit files")
	h.wantCommand(map[string]any{"type": "thread.runtime-mode.set", "runtimeMode": "auto-accept-edits"})
}

var modeRun = state.Run{ID: "r1", Ordinal: 1, Status: "running", ActiveAttemptID: ptr("at1"), ProviderThreadID: ptr("pt1")}

// Codex keeps its session, so the turn goes on with the mode it started with.
// Showing only the new one would hide that it still has full access.
func TestRunningTurnKeepsItsPermissionMode(t *testing.T) {
	h := openModeThread(t, modeSnap{runtime: state.Supervised, run: &modeRun, switches: true,
		started: &state.Modes{RuntimeMode: state.FullAccess, InteractionMode: "default"}})
	if !h.tt.HasText("The running turn keeps Full access. Supervised starts with the next turn.") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
	h.snapshot("permissions-running-turn")
	h.click("Permissions: Supervised")
	h.click("Full access")
	h.wantCommand(map[string]any{"type": "thread.runtime-mode.set", "runtimeMode": "full-access"})
}

// The server closes a session that cannot switch, turn and all.
func TestPermissionChangeCannotKillARunningTurn(t *testing.T) {
	h := openModeThread(t, modeSnap{runtime: state.FullAccess, run: &modeRun})
	h.click("Permissions: Full access")
	if !h.tt.HasText("Changing this now would end the running turn.") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
	_ = h.tt.Click("Supervised")
	h.settle()
	if got := h.commands(); len(got) != 0 {
		t.Fatalf("commands %v", got)
	}
}

func (h *harness) launchModes() [2]any {
	h.t.Helper()
	h.b.reply["orchestration.launchThread"] = func(map[string]any) (any, error) { return map[string]any{"threadId": "t9"}, nil }
	h.click("Message")
	h.tt.Type("hi")
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	p := h.b.last("orchestration.launchThread")
	if p == nil {
		h.t.Fatalf("not launched: %q", h.tt.Texts())
	}
	return [2]any{p["runtimeMode"], p["interactionMode"]}
}

func openNewThread(t *testing.T, config json.RawMessage) *harness {
	h := newHarness(t, true, nil)
	h.b.opts.OnConfig(config)
	h.shell([]state.Project{project}, nil, 1)
	h.click("New thread")
	return h
}

func TestNewThreadStartsInTheChosenPermissionMode(t *testing.T) {
	h := openNewThread(t, modeConfig("", ""))
	h.click("Permissions: Full access")
	h.snapshot("permissions-menu")
	h.click("Supervised")
	h.snapshot("permissions-new-thread")
	if len(h.commands()) != 0 {
		t.Fatal("a new thread has nothing to change on the server yet")
	}
	if got := h.launchModes(); got != [2]any{"approval-required", "default"} {
		t.Fatalf("launched %v", got)
	}
	if len(h.a.modes) != 0 {
		t.Fatal("the pick would carry over to the next new thread")
	}
}

func TestNewThreadUsesTheServersDefaultPermissions(t *testing.T) {
	for _, tc := range []struct{ name, settings, rest, want string }{
		{"none set", ``, ``, "full-access"},
		{"server", `"defaultRuntimeMode":"auto"`, ``, "auto"},
		{"project", `"defaultRuntimeMode":"auto","projectSettingsOverrides":{"p1":{"defaultRuntimeMode":"approval-required"}}`, ``, "approval-required"},
		{"above the policy", ``, acme, "auto-accept-edits"},
	} {
		h := openNewThread(t, modeConfig(tc.settings, tc.rest))
		if _, ok := h.tt.AccessNamed("Permissions: " + permission(tc.want).label); !ok {
			t.Errorf("%s: texts %q", tc.name, h.tt.Texts())
		}
		if got := h.launchModes(); got[0] != tc.want {
			t.Errorf("%s: launched %v, want %s", tc.name, got, tc.want)
		}
	}
}

// Both modes stay readable, and Full access stands out, however narrow the window.
func TestPermissionControlFitsANarrowWindow(t *testing.T) {
	h := openModeThread(t, modeSnap{runtime: state.AutoAcceptEdits, threadSnap: threadSnap{items: []any{
		state.TurnItem{ID: "i1", Type: "assistant_message", Text: "Done."},
	}}})
	h.snapshot("permissions")
	h.resize(480, 760)
	h.settle()
	h.snapshot("permissions-narrow")
	if r, ok := h.tt.Find("Haiku"); !ok || r.X+r.W > 480 {
		t.Errorf("%q at %+v of 480", "Haiku", r)
	}
	if r, ok := h.tt.Find("Permissions: Edit files"); !ok || r.X+r.W > 480 {
		t.Errorf("%q at %+v of 480", "Permissions: Edit files", r)
	}
	h.click("Permissions: Edit files")
	h.snapshot("permissions-menu-narrow")
	if !strings.Contains(strings.Join(h.tt.Texts(), "|"), "Applies from the next turn") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
}
