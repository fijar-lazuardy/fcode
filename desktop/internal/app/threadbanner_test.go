package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// claudeIs is a config whose Claude has the given fields, beside a Codex that works.
func claudeIs(fields string) json.RawMessage {
	return json.RawMessage(`{"type":"snapshot","config":{"providers":[
		{"instanceId":"claude","driver":"claudeAgent","displayName":"Claude","models":[{"slug":"haiku","name":"Claude Haiku","isDefault":true}],` + fields + `},
		{"instanceId":"codex","driver":"codex","displayName":"Codex","enabled":true,"installed":true,"status":"ready","models":[{"slug":"gpt","name":"GPT-6"}]}],"settings":{}}}`)
}

const (
	signedOut = `"enabled":true,"installed":true,"status":"error","auth":{"status":"unauthenticated"},"message":"Run claude auth login and try again."`
	isReady   = `"enabled":true,"installed":true,"status":"ready","auth":{"status":"authenticated"}`
)

var onClaude = &state.ModelSelection{InstanceID: "claude", Model: "haiku"}

func (h *harness) config(raw json.RawMessage) {
	h.b.opts.OnConfig(raw)
	h.settle()
}

func (h *harness) hides(texts ...string) {
	h.t.Helper()
	for _, w := range texts {
		if h.tt.HasText(w) {
			h.t.Errorf("%q is shown: %q", w, h.tt.Texts())
		}
	}
}

// Each state needs a different fix, so each is named, in words and not only by
// a colour, with what the server says about it.
func TestProviderBannerSaysWhyNothingRuns(t *testing.T) {
	for _, tc := range []struct {
		name, fields string
		want         []string // none: no banner
	}{
		{"ready", isReady, nil},
		// A server that just started has not looked yet: a warning now would flash.
		{"unchecked", `"enabled":true,"installed":false,"status":"warning","auth":{"status":"unknown"},"message":"Not checked in this session yet."`, nil},
		{"signed-out", signedOut, []string{"Claude is signed out", "Run claude auth login"}},
		{"missing", `"enabled":true,"installed":false,"status":"error","auth":{"status":"unknown"},"message":"claude was not found on PATH."`, []string{"Claude is not installed", "not found on PATH"}},
		{"off", `"enabled":false,"installed":false,"status":"disabled","auth":{"status":"unknown"},"message":"Claude is disabled in settings."`, []string{"Claude is turned off", "disabled in settings"}},
		{"unavailable", `"enabled":false,"installed":false,"status":"disabled","availability":"unavailable","unavailableReason":"This build has no such driver."`, []string{"Claude is not available", "no such driver"}},
		{"error", `"enabled":true,"installed":true,"status":"error","message":"The CLI failed to run."`, []string{"Claude is not working", "The CLI failed to run."}},
		{"warning", `"enabled":true,"installed":true,"status":"warning","message":"Timed out checking the account."`, []string{"Claude may not work properly", "Timed out checking"}},
		{"no-message", `"enabled":true,"installed":true,"status":"error"`, []string{"Claude is not working"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := openThread(t, threadSnap{model: onClaude})
			h.config(claudeIs(tc.fields))
			h.shows(tc.want...)
			if tc.want == nil {
				h.hides("Claude is", "Claude may", "Change model", "Not checked")
			} else {
				h.snapshot("banner-provider-" + tc.name)
			}
			h.resize(480, 760)
			h.withinWindow(480)
			if tc.want != nil {
				if title, ok := h.tt.Find(tc.want[0]); !ok || title.W < 100 {
					t.Errorf("the button leaves the title %v", title)
				}
				h.snapshot("banner-provider-" + tc.name + "-narrow")
			}
		})
	}
}

// The banner is about the model the next message goes to, so another provider's
// model ends it, and the button to pick one has to work.
func TestProviderBannerFollowsThePickedModel(t *testing.T) {
	h := openThread(t, threadSnap{model: onClaude})
	h.config(claudeIs(signedOut))
	h.snapshot("banner-before-pick")
	h.click("Change model")
	h.snapshot("banner-picking")
	if !h.a.picker.open.Peek() {
		t.Fatal("the model picker did not open")
	}
	h.a.picker.open.Set(false)
	h.a.setModel(h.a.env(envID), state.ModelSelection{InstanceID: "codex", Model: "gpt"})
	h.settle()
	h.hides("Claude is signed out")
	h.a.setModel(h.a.env(envID), *onClaude)
	h.settle()
	h.shows("Claude is signed out")
	h.config(claudeIs(isReady))
	h.hides("Claude is signed out")
}

// The provider works elsewhere, so without this the page would offer it and
// the server refuse.
func TestProviderOffForOneProject(t *testing.T) {
	h := openThread(t, threadSnap{model: onClaude})
	config := strings.Replace(string(claudeIs(isReady)), `"settings":{}`, `"settings":{"projectSettingsOverrides":{"p1":{"providerInstances":{"claude":{"enabled":false}}}}}`, 1)
	h.config(json.RawMessage(config))
	h.shows("Claude is turned off", "off for this project")
	h.click("Change model")
	h.shows("GPT-6")
	if h.tt.HasText("Claude Haiku") && strings.Count(strings.Join(h.tt.Texts(), "|"), "Claude Haiku") > 1 {
		t.Fatalf("the picker offers it: %q", h.tt.Texts())
	}
}

func TestProviderBannerOnANewThread(t *testing.T) {
	start := func(config string) *harness {
		h := newHarness(t, true, nil)
		h.shell([]state.Project{project}, nil, 1)
		h.click("New thread")
		h.hides("No provider is ready") // nothing is known before the config
		h.config(json.RawMessage(config))
		return h
	}
	h := start(strings.Replace(string(claudeIs(signedOut)), `"settings":{}`, `"settings":{"defaultModelSelection":{"instanceId":"claude","model":"haiku"}}`, 1))
	h.shows("Claude is signed out")

	// A provider taken off the server leaves the default pointing at nothing.
	h = start(strings.Replace(string(claudeIs(isReady)), `"settings":{}`, `"settings":{"defaultModelSelection":{"instanceId":"gone","model":"x"}}`, 1))
	h.shows("gone is not set up on the server")

	// With no provider ready there is no model either, and still a reason to give.
	h = start(`{"type":"snapshot","config":{"providers":[
		{"instanceId":"claude","displayName":"Claude","enabled":true,"installed":true,"status":"error","auth":{"status":"unauthenticated"},"message":"Run claude auth login."},
		{"instanceId":"grok","displayName":"Grok","enabled":false,"status":"disabled"}],"settings":{}}}`)
	h.shows("No provider is ready on the server", "Claude is signed out: Run claude auth login.")
	h.hides("Grok", "Change model")
	h.snapshot("banner-no-provider")
}

// One problem gets one banner: with the server gone, what it last said about
// its providers and runs is not what stops the user.
func TestBannersGiveWayToTheConnection(t *testing.T) {
	h := failedThread(t, state.ThreadSummary{LastError: "Overloaded."})
	h.config(claudeIs(signedOut))
	// One message at a time: a provider that cannot run is the one to say.
	h.shows("Claude is signed out")
	h.hides("The last run failed")
	h.snapshot("banner-both")
	h.resize(480, 760)
	h.withinWindow(480)
	h.snapshot("banner-both-narrow")
	h.b.opts.OnState(session.State{Kind: session.Connecting})
	h.settle()
	h.hides("Claude is signed out", "The last run failed")
	h.shows("Connecting to box")
}

// failedThread opens a thread whose run r1 ended as why says, with items.
func failedThread(t *testing.T, why state.ThreadSummary, items ...any) *harness {
	h := openThread(t, threadSnap{model: onClaude, items: items})
	h.fail("r1", "2026-12-24T10:00:00.000Z", why, 2)
	return h
}

func (h *harness) fail(runID, at string, why state.ThreadSummary, seq int) {
	why.ID, why.ProjectID, why.Title, why.Status, why.LatestRunID, why.LatestRunCompletedAt = "t1", "p1", "Fix the bug", "failed", runID, &at
	h.shell([]state.Project{project}, []state.ThreadSummary{why}, seq)
}

func errorRow(runID, message string) map[string]any {
	return map[string]any{"id": "e-" + runID, "runId": runID, "type": "error", "status": "failed", "failure": map[string]any{"message": message}}
}

// The timeline's row has the whole reason already; the banner says what to do.
// A provider session that broke leaves no row, so then the banner has to say it.
func TestFailureBannerDoesNotRepeatTheTimeline(t *testing.T) {
	const why = "API Error: 529 overloaded."
	count := func(h *harness) int { return strings.Count(strings.Join(h.tt.Texts(), "\n"), why) }
	sum := state.ThreadSummary{LastError: why, LastErrorClass: "transport_error", LastErrorCode: "529"}

	h := failedThread(t, sum, errorRow("r1", why))
	h.shows("The last run failed: no connection to the provider", "Send a message to try again. Error code: 529.")
	if n := count(h); n != 1 {
		t.Errorf("the reason shows %d times: %q", n, h.tt.Texts())
	}
	h.snapshot("banner-failed")

	h = failedThread(t, sum)
	if count(h) != 1 {
		t.Errorf("a reason without a row is lost: %q", h.tt.Texts())
	}
	// The row of an earlier run does not tell about this one.
	h = failedThread(t, sum, errorRow("r0", why))
	if count(h) != 2 {
		t.Errorf("the latest reason is taken for an earlier one: %q", h.tt.Texts())
	}
}

// A dismissal is for one failure: the next is news, even with the same words.
func TestFailureBannerDismissedUntilTheNextFailure(t *testing.T) {
	const title = "The last run failed"
	why := state.ThreadSummary{LastError: "Overloaded."}
	h := failedThread(t, why)
	h.click("Dismiss")
	h.hides(title)
	h.click("New thread")
	h.click("Fix the bug")
	h.hides(title)

	h.fail("r2", "2026-12-24T11:00:00.000Z", why, 3)
	h.shows(title)

	// A new run ends it, whichever stream tells first.
	h.thread("t1", threadSnap{model: onClaude, runs: []state.Run{{ID: "r3", Ordinal: 3, Status: "running"}}})
	h.hides(title)
	h.thread("t1", threadSnap{model: onClaude})
	h.shows(title)
	why.ID, why.ProjectID, why.Title, why.Status = "t1", "p1", "Fix the bug", "running"
	h.shell([]state.Project{project}, []state.ThreadSummary{why}, 4)
	h.hides(title)
}

func TestFailureBannerSaysWhenTheLimitEnds(t *testing.T) {
	later, earlier := time.Now().Add(3*time.Hour), time.Now().Add(-time.Hour)
	for _, tc := range []struct {
		name  string
		class string
		code  string
		reset string
		want  string
	}{
		{"ahead", "usage_limit", "", later.UTC().Format(time.RFC3339), "Resets " + later.Format("Jan 2, 15:04") + "."},
		{"over", "usage_limit", "", earlier.UTC().Format(time.RFC3339), "Send a message to go on."},
		{"unknown", "usage_limit", "", "", ""},
		{"chatgpt", "provider_error", "subscription_sharing_usage_limit_exceeded", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := failedThread(t, state.ThreadSummary{LastError: "Limit.", LastErrorClass: tc.class, LastErrorCode: tc.code, UsageLimitResetAt: tc.reset}, errorRow("r1", "Limit."))
			h.shows("usage limit reached", tc.want, "Change model")
			if tc.reset == "" {
				h.hides("Resets", "Jan 1")
			}
			h.snapshot("banner-limit-" + tc.name)
		})
	}
}

// A reason may be 4,096 characters: it must neither push the chat away nor
// be out of reach.
func TestLongBannerMessageIsBoundedAndReadable(t *testing.T) {
	var lines []string
	for i := range 60 {
		lines = append(lines, fmt.Sprintf("line %d of the stack trace at /home/u/app/%s", i, strings.Repeat("deep", 12)))
	}
	long := strings.Join(lines, "\n")
	h := failedThread(t, state.ThreadSummary{LastError: long})
	height := func() float32 {
		t.Helper()
		msg, ok := h.tt.Find(long)
		if !ok {
			t.Fatalf("no reason: %q", h.tt.Texts())
		}
		return msg.H
	}
	for _, width := range []float32{1100, 480} {
		h.resize(width, 760)
		if got := height(); got > 60 {
			t.Errorf("%v wide: the cut reason is %v high", width, got)
		}
		h.snapshot(fmt.Sprintf("banner-long-%v", width))
		h.click("Show all")
		h.snapshot(fmt.Sprintf("banner-long-%v-open", width))
		h.withinWindow(width)
		if got := height(); got < 60*10 {
			t.Errorf("%v wide: Show all gives %v high", width, got)
		}
		composer, ok := h.tt.Find("Message")
		if !ok || composer.Y+composer.H > 760 || composer.Y < 300 {
			t.Errorf("%v wide: the composer is at %+v", width, composer)
		}
		h.click("Show less")
	}
}

// Servers from before these fields, and null ones, still open.
func TestBannersNeedNoneOfTheNewFields(t *testing.T) {
	h := openThread(t, threadSnap{model: onClaude})
	h.b.push(t, state.SubscribeShellRPC, json.RawMessage(`{"kind":"snapshot","snapshot":{"snapshotSequence":2,
		"projects":[{"id":"p1","title":"App","workspaceRoot":"/home/u/app"}],
		"threads":[{"id":"t1","projectId":"p1","title":"Fix the bug","status":"failed","latestRunId":null,"lastError":null,"lastErrorClass":null,"lastErrorCode":null,"usageLimitResetAt":null}]}}`))
	h.settle()
	h.shows("The last run failed", "Send a message to try again.")
}
