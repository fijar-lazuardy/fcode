package app

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/auth"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

func TestNotifications(t *testing.T) {
	h := newHarness(t, true, nil)
	run := "r1"
	request := &state.PendingRequest{ID: "q1", Kind: "approval"}
	thread := func(status string, runID *string, req *state.PendingRequest) state.ThreadSummary {
		return state.ThreadSummary{ID: "t1", ProjectID: "p1", Title: "Fix login", Status: status, ActiveRunID: runID, PendingRuntimeRequest: req}
	}
	other := state.ThreadSummary{ID: "t2", ProjectID: "p1", Title: "Docs", Status: "running", ActiveRunID: &run}

	// The first snapshot only says how things are, even with a request waiting.
	h.shell([]state.Project{project}, []state.ThreadSummary{thread("running", &run, request), other}, 1)
	if len(h.notifications) != 0 || !slices.Equal(h.badges, []int{1}) {
		t.Fatalf("first snapshot: notes %+v badges %v", h.notifications, h.badges)
	}

	// One request answered and the next asked between two updates.
	h.shell([]state.Project{project}, []state.ThreadSummary{thread("running", &run, &state.PendingRequest{ID: "q2", Kind: "user_input"}), other}, 3)
	if len(h.notifications) != 1 || !slices.Equal(h.badges, []int{1}) {
		t.Fatalf("new request: notes %+v badges %v", h.notifications, h.badges)
	}
	q := h.notifications[0]
	if q.ID != "lokal://threads/env-1/t1" || q.Group != "env-1/p1" || q.Title != "Fix login" || q.Subtitle != "App · Question" || q.Body != "Waiting for your answer." {
		t.Fatalf("unexpected question notification: %+v", q)
	}

	h.shell([]state.Project{project}, []state.ThreadSummary{thread("completed", nil, nil), {ID: "t2", ProjectID: "p1", Title: "Docs", Status: "interrupted"}}, 4)
	if len(h.notifications) != 2 || !slices.Equal(h.badges, []int{1, 0}) {
		t.Fatalf("finished (and an interrupted one): notes %+v badges %v", h.notifications, h.badges)
	}
	fin := h.notifications[1]
	if fin.Title != "Fix login" || fin.Subtitle != "App · Finished" || fin.Body != "Waiting for your next message." {
		t.Fatalf("unexpected finished notification: %+v", fin)
	}

	// Verify OpenNotification triggers redraw without h.settle().
	revBefore := h.a.rev.Peek()
	h.a.OpenNotification(fin.ID)
	h.flush()
	if h.a.rev.Peek() <= revBefore {
		t.Fatalf("OpenNotification did not bump rev: before=%d after=%d", revBefore, h.a.rev.Peek())
	}
	if h.a.page != pageThread || h.a.threadID != "t1" {
		t.Fatalf("click opened page %d thread %q", h.a.page, h.a.threadID)
	}

	h.focused = true
	h.shell([]state.Project{project}, []state.ThreadSummary{thread("running", &run, nil)}, 5)
	h.shell([]state.Project{project}, []state.ThreadSummary{thread("failed", nil, nil)}, 6)
	if len(h.notifications) != 2 {
		t.Fatalf("focused window still notified: %+v", h.notifications)
	}
	h.focused = false
	h.shell([]state.Project{project}, []state.ThreadSummary{thread("running", &run, nil)}, 7)
	h.shell([]state.Project{project}, []state.ThreadSummary{thread("failed", nil, nil)}, 8)
	fail := h.notifications[len(h.notifications)-1]
	if fail.Subtitle != "App · Failed" || fail.Body != "Turn failed." {
		t.Fatalf("failed: %+v", fail)
	}
}

func TestNotificationRichFormatting(t *testing.T) {
	t.Run("finished uses cached markdown-stripped reply without RPC", func(t *testing.T) {
		h := newHarness(t, true, nil)
		run := "r1"
		h.shell([]state.Project{project}, []state.ThreadSummary{
			{ID: "t1", ProjectID: "p1", Title: "Refactor auth", Status: "running", ActiveRunID: &run},
		}, 1)
		h.click("Refactor auth")
		h.thread("t1", threadSnap{
			runs: []state.Run{{ID: "r1", Ordinal: 1, Status: "completed"}},
			items: []any{
				map[string]any{"id": "i1", "type": "assistant_message", "runId": "r1", "status": "completed", "text": "Fixed **token**\u200b refresh in `auth.go`.\n\n\u202eAll tests pass."},
			},
		})
		h.b.sent = nil
		h.shell([]state.Project{project}, []state.ThreadSummary{
			{ID: "t1", ProjectID: "p1", Title: "Refactor auth", Status: "completed", LatestRunID: "r1"},
		}, 2)
		if h.b.last(state.GetThreadProjectionRPC) != nil {
			t.Fatalf("expected cached fast path with 0 projection RPCs, got %v", h.b.sent)
		}
		if len(h.notifications) != 1 {
			t.Fatalf("notes %+v", h.notifications)
		}
		n := h.notifications[0]
		if n.Subtitle != "App · Finished" || n.Body != "Fixed token refresh in auth.go. All tests pass." {
			t.Fatalf("unexpected note: %+v", n)
		}
	})

	t.Run("finished fetches projection when uncached", func(t *testing.T) {
		h := newHarness(t, true, nil)
		run := "r1"
		h.b.reply[state.GetThreadProjectionRPC] = func(p map[string]any) (any, error) {
			if p["threadId"] != "t1" {
				t.Fatalf("unexpected threadId %v", p["threadId"])
			}
			return map[string]any{
				"thread":    map[string]any{"id": "t1", "title": ""},
				"runs":      []any{map[string]any{"id": "r1", "ordinal": 1, "status": "completed"}},
				"turnItems": []any{map[string]any{"id": "m1", "type": "assistant_message", "runId": "r1", "status": "completed", "text": "Updated *docs* and tests."}},
			}, nil
		}
		h.shell([]state.Project{project}, []state.ThreadSummary{
			{ID: "t1", ProjectID: "p1", Title: "", Status: "running", ActiveRunID: &run},
		}, 1)
		h.shell([]state.Project{project}, []state.ThreadSummary{
			{ID: "t1", ProjectID: "p1", Title: "", Status: "completed", LatestRunID: "r1"},
		}, 2)
		if len(h.notifications) != 1 {
			t.Fatalf("notes %+v", h.notifications)
		}
		n := h.notifications[0]
		if n.Title != "Untitled" || n.Subtitle != "App · Finished" || n.Body != "Updated docs and tests." {
			t.Fatalf("unexpected note: %+v", n)
		}
	})

	t.Run("finished falls back cleanly when projection RPC fails", func(t *testing.T) {
		h := newHarness(t, true, nil)
		run := "r1"
		h.b.reply[state.GetThreadProjectionRPC] = func(map[string]any) (any, error) {
			return nil, errors.New("timeout")
		}
		h.shell([]state.Project{project}, []state.ThreadSummary{
			{ID: "t1", ProjectID: "p1", Title: "Sync", Status: "running", ActiveRunID: &run},
		}, 1)
		h.shell([]state.Project{project}, []state.ThreadSummary{
			{ID: "t1", ProjectID: "p1", Title: "Sync", Status: "completed", LatestRunID: "r1"},
		}, 2)
		if len(h.notifications) != 1 || h.notifications[0].Body != "Waiting for your next message." {
			t.Fatalf("unexpected fallback: %+v", h.notifications)
		}
	})

	t.Run("finished with proposed plan", func(t *testing.T) {
		h := newHarness(t, true, nil)
		run := "r1"
		h.b.reply[state.GetThreadProjectionRPC] = func(map[string]any) (any, error) {
			return map[string]any{
				"thread": map[string]any{"id": "t1"},
				"plans": []any{map[string]any{
					"id": "pl1", "threadId": "t1", "runId": "r1", "kind": "proposed_plan", "status": "active",
					"markdown": "# Migrate DB\n\n## Summary\nAdd **index** on `user_id`.\nSecond line.",
				}},
			}, nil
		}
		h.shell([]state.Project{project}, []state.ThreadSummary{
			{ID: "t1", ProjectID: "p1", Title: "Migration", Status: "running", ActiveRunID: &run},
		}, 1)
		h.shell([]state.Project{project}, []state.ThreadSummary{
			{ID: "t1", ProjectID: "p1", Title: "Migration", Status: "completed", LatestRunID: "r1", HasActionableProposedPlan: true},
		}, 2)
		if len(h.notifications) != 1 {
			t.Fatalf("notes %+v", h.notifications)
		}
		n := h.notifications[0]
		if n.Subtitle != "App · Plan ready" || n.Body != "Migrate DB: Add index on user_id." {
			t.Fatalf("unexpected plan note: %+v", n)
		}
	})

	t.Run("failed uses shell lastError and usage limit reset time", func(t *testing.T) {
		h := newHarness(t, true, nil)
		run := "r1"
		reset := time.Now().Add(2 * time.Hour).Truncate(time.Minute).UTC()
		h.b.sent = nil
		h.shell([]state.Project{project}, []state.ThreadSummary{
			{ID: "t1", ProjectID: "p1", Title: "Build", Status: "running", ActiveRunID: &run},
		}, 1)
		h.shell([]state.Project{project}, []state.ThreadSummary{
			{ID: "t1", ProjectID: "p1", Title: "Build", Status: "failed", LatestRunID: "r1", LastError: "Quota reached", LastErrorClass: "usage_limit", UsageLimitResetAt: reset.Format(time.RFC3339)},
		}, 2)
		if h.b.last(state.GetThreadProjectionRPC) != nil {
			t.Fatal("failed with lastError should not fetch projection")
		}
		want := "Quota reached. Retry after " + state.Clock(reset.Local())
		if len(h.notifications) != 1 || h.notifications[0].Body != want {
			t.Fatalf("got %+v, want body %q", h.notifications, want)
		}
	})

	t.Run("failed falls back to error item via projection RPC", func(t *testing.T) {
		h := newHarness(t, true, nil)
		run := "r1"
		h.b.reply[state.GetThreadProjectionRPC] = func(map[string]any) (any, error) {
			return map[string]any{
				"thread":    map[string]any{"id": "t1"},
				"turnItems": []any{map[string]any{"id": "e1", "type": "error", "runId": "r1", "failure": map[string]any{"message": "Process exited with code 1"}}},
			}, nil
		}
		h.shell([]state.Project{project}, []state.ThreadSummary{
			{ID: "t1", ProjectID: "p1", Title: "Build", Status: "running", ActiveRunID: &run},
		}, 1)
		h.shell([]state.Project{project}, []state.ThreadSummary{
			{ID: "t1", ProjectID: "p1", Title: "Build", Status: "failed", LatestRunID: "r1"},
		}, 2)
		if len(h.notifications) != 1 || h.notifications[0].Body != "Process exited with code 1" {
			t.Fatalf("got %+v", h.notifications)
		}
	})

	t.Run("approval formats by requestKind and appName", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			item map[string]any
			want string
		}{
			{"command", map[string]any{"id": "i1", "type": "approval_request", "requestId": "q1", "requestKind": "command", "prompt": "go test ./..."}, "Run command: go test ./..."},
			{"file-change", map[string]any{"id": "i1", "type": "approval_request", "requestId": "q1", "requestKind": "file-change", "title": "main.go"}, "Edit file: main.go"},
			{"file-read", map[string]any{"id": "i1", "type": "approval_request", "requestId": "q1", "requestKind": "file-read", "reason": "Inspect config"}, "Read file: Inspect config"},
			{"mcp", map[string]any{"id": "i1", "type": "approval_request", "requestId": "q1", "requestKind": "mcp-elicitation", "appName": "Linear", "prompt": "Create issue"}, "MCP: Linear: Create issue"},
			{"command fallback", map[string]any{"id": "i1", "type": "approval_request", "requestId": "q1", "requestKind": "command"}, "Approve command"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				h := newHarness(t, true, nil)
				run := "r1"
				h.b.reply[state.GetThreadProjectionRPC] = func(map[string]any) (any, error) {
					return map[string]any{"thread": map[string]any{"id": "t1"}, "turnItems": []any{tc.item}}, nil
				}
				h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Deploy", Status: "running", ActiveRunID: &run}}, 1)
				h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Deploy", Status: "running", ActiveRunID: &run, PendingRuntimeRequest: &state.PendingRequest{ID: "q1", Kind: "command"}}}, 2)
				if len(h.notifications) != 1 || h.notifications[0].Body != tc.want || h.notifications[0].Subtitle != "App · Approval needed" {
					t.Fatalf("got %+v, want %q", h.notifications, tc.want)
				}
			})
		}
	})

	t.Run("questions, secret cards without leaking values, and link cards without unverified label", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			req      *state.PendingRequest
			item     map[string]any
			wantSub  string
			wantBody string
		}{
			{
				"single question",
				&state.PendingRequest{ID: "q1", Kind: "user_input"},
				map[string]any{"id": "i1", "type": "user_input_request", "requestId": "q1", "questions": []any{map[string]any{"id": "a", "question": "Which database?"}}},
				"App · Question", "Which database?",
			},
			{
				"multi question",
				&state.PendingRequest{ID: "q1", Kind: "user_input"},
				map[string]any{"id": "i1", "type": "user_input_request", "requestId": "q1", "questions": []any{
					map[string]any{"id": "a", "header": "DB", "question": ""},
					map[string]any{"id": "b", "question": "Region?"},
					map[string]any{"id": "c", "question": "Backup?"},
				}},
				"App · Question", "DB (+2 more)",
			},
			{
				"secret request omits value",
				&state.PendingRequest{ID: "sec1", Kind: "user_input", UserOnly: true},
				map[string]any{"id": "sec1", "type": "secret_request", "label": "API_TOKEN", "reason": "Run smoke tests", "value": "sk-super-secret", "secret": "sk-super-secret"},
				"App · Input needed", "Secret needed: API_TOKEN — Run smoke tests",
			},
			{
				"link request omits unverified label",
				&state.PendingRequest{ID: "lnk1", Kind: "user_input", UserOnly: true},
				map[string]any{"id": "lnk1", "type": "link_request", "label": "Spoofed Prod Box", "reason": "Deploy preview"},
				"App · Input needed", "Link server: Deploy preview",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				h := newHarness(t, true, nil)
				run := "r1"
				h.b.reply[state.GetThreadProjectionRPC] = func(map[string]any) (any, error) {
					return map[string]any{"thread": map[string]any{"id": "t1"}, "turnItems": []any{tc.item}}, nil
				}
				h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Setup", Status: "running", ActiveRunID: &run}}, 1)
				h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Setup", Status: "running", ActiveRunID: &run, PendingRuntimeRequest: tc.req}}, 2)
				if len(h.notifications) != 1 {
					t.Fatalf("notes %+v", h.notifications)
				}
				n := h.notifications[0]
				if n.Subtitle != tc.wantSub || n.Body != tc.wantBody {
					t.Fatalf("got sub=%q body=%q, want sub=%q body=%q", n.Subtitle, n.Body, tc.wantSub, tc.wantBody)
				}
				if strings.Contains(n.Body, "sk-super-secret") || strings.Contains(n.Body, "Spoofed Prod Box") {
					t.Fatalf("leaked forbidden field: %q", n.Body)
				}
			})
		}
	})

	t.Run("child thread request wraps detail", func(t *testing.T) {
		h := newHarness(t, true, nil)
		h.b.reply[state.GetThreadProjectionRPC] = func(p map[string]any) (any, error) {
			if p["threadId"] != "c1" {
				t.Fatalf("fetched %v, want child c1", p["threadId"])
			}
			return map[string]any{
				"thread":    map[string]any{"id": "c1"},
				"turnItems": []any{map[string]any{"id": "i1", "type": "approval_request", "requestId": "q1", "requestKind": "command", "prompt": "rm -rf tmp"}},
			}, nil
		}
		h.children(1)
		h.children(2, childOf("t1", "c1", "Write tests", "waiting", approve))
		if len(h.notifications) != 1 {
			t.Fatalf("notes %+v", h.notifications)
		}
		n := h.notifications[0]
		if n.ID != "lokal://threads/env-1/t1" || n.Body != "“Write tests”: Run command: rm -rf tmp" {
			t.Fatalf("unexpected child note: %+v", n)
		}
	})

	t.Run("multi-server subtitle includes server label and rune truncation", func(t *testing.T) {
		h := newHarness(t, true, nil)
		h.a.addEnv(auth.Credential{EnvironmentID: "env-2", Label: "vps", HTTPBase: "http://vps:3773"})
		run := "r1"
		longTitle := strings.Repeat("é", 80)
		longBody := strings.Repeat("🚀", 210)
		h.b.reply[state.GetThreadProjectionRPC] = func(map[string]any) (any, error) {
			return map[string]any{
				"thread":    map[string]any{"id": "t1"},
				"turnItems": []any{map[string]any{"id": "m1", "type": "assistant_message", "runId": "r1", "status": "completed", "text": longBody}},
			}, nil
		}
		h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: longTitle, Status: "running", ActiveRunID: &run}}, 1)
		h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: longTitle, Status: "completed", LatestRunID: "r1"}}, 2)
		if len(h.notifications) != 1 {
			t.Fatalf("notes %+v", h.notifications)
		}
		n := h.notifications[0]
		if n.Subtitle != "App · box · Finished" {
			t.Fatalf("subtitle %q", n.Subtitle)
		}
		if utf8.RuneCountInString(n.Title) != maxNotifyTitle || !strings.HasSuffix(n.Title, "…") {
			t.Fatalf("title not rune-truncated: len=%d %q", utf8.RuneCountInString(n.Title), n.Title)
		}
		if utf8.RuneCountInString(n.Body) != maxNotifyBody || !strings.HasSuffix(n.Body, "…") {
			t.Fatalf("body not rune-truncated: len=%d", utf8.RuneCountInString(n.Body))
		}
	})
}

func TestNotificationSuppressionAndDedupe(t *testing.T) {
	run := "r1"

	t.Run("auth_refresh ignored on listed thread", func(t *testing.T) {
		h := newHarness(t, true, nil)
		h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "T", Status: "running", ActiveRunID: &run}}, 1)
		h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "T", Status: "running", ActiveRunID: &run, PendingRuntimeRequest: &state.PendingRequest{ID: "ar1", Kind: "auth_refresh"}}}, 2)
		if len(h.notifications) != 0 {
			t.Fatalf("auth_refresh notified: %+v", h.notifications)
		}
	})

	t.Run("archived thread, archived ancestor, and unarchive transition", func(t *testing.T) {
		h := newHarness(t, true, nil)
		arch := "2026-12-01T00:00:00Z"
		h.shell([]state.Project{project}, []state.ThreadSummary{
			{ID: "t1", ProjectID: "p1", Title: "ArchParent", Status: "running", ActiveRunID: &run, ArchivedAt: &arch},
		}, 1)
		h.shell([]state.Project{project}, []state.ThreadSummary{
			{ID: "t1", ProjectID: "p1", Title: "ArchParent", Status: "completed", LatestRunID: "r1", ArchivedAt: &arch},
			childOf("t1", "c1", "Helper", "waiting", approve),
		}, 2)
		// Unarchiving a completed thread must not fire a completion notice.
		h.shell([]state.Project{project}, []state.ThreadSummary{
			{ID: "t1", ProjectID: "p1", Title: "ArchParent", Status: "completed", LatestRunID: "r1"},
		}, 3)
		if len(h.notifications) != 0 {
			t.Fatalf("archived/unarchive notified: %+v", h.notifications)
		}
	})

	t.Run("delegated thread notifies on request but not turn end", func(t *testing.T) {
		h := newHarness(t, true, nil)
		h.shell([]state.Project{project}, []state.ThreadSummary{
			{ID: "t1", ProjectID: "p1", Title: "Delegated", Status: "running", ActiveRunID: &run, DelegatedFrom: &struct{}{}},
		}, 1)
		h.shell([]state.Project{project}, []state.ThreadSummary{
			{ID: "t1", ProjectID: "p1", Title: "Delegated", Status: "running", ActiveRunID: &run, DelegatedFrom: &struct{}{}, PendingRuntimeRequest: &state.PendingRequest{ID: "q1", Kind: "command"}},
		}, 2)
		h.shell([]state.Project{project}, []state.ThreadSummary{
			{ID: "t1", ProjectID: "p1", Title: "Delegated", Status: "completed", LatestRunID: "r1", DelegatedFrom: &struct{}{}},
		}, 3)
		if len(h.notifications) != 1 || h.notifications[0].Subtitle != "App · Approval needed" {
			t.Fatalf("delegated notes: %+v", h.notifications)
		}
	})

	t.Run("latestRunStopRequested suppresses finished and failed", func(t *testing.T) {
		h := newHarness(t, true, nil)
		h.shell([]state.Project{project}, []state.ThreadSummary{
			{ID: "t1", ProjectID: "p1", Title: "A", Status: "running", ActiveRunID: &run},
			{ID: "t2", ProjectID: "p1", Title: "B", Status: "running", ActiveRunID: &run},
		}, 1)
		h.shell([]state.Project{project}, []state.ThreadSummary{
			{ID: "t1", ProjectID: "p1", Title: "A", Status: "completed", LatestRunID: "r1", LatestRunStopRequested: true},
			{ID: "t2", ProjectID: "p1", Title: "B", Status: "failed", LatestRunID: "r1", LatestRunStopRequested: true},
		}, 2)
		if len(h.notifications) != 0 {
			t.Fatalf("stopped turn notified: %+v", h.notifications)
		}
	})

	t.Run("pending background work holds completed until clear, failed fires immediately", func(t *testing.T) {
		h := newHarness(t, true, nil)
		subTask := []state.PendingBackgroundTask{{TaskID: "s1", Kind: "subagent"}}
		monTask := []state.PendingBackgroundTask{{TaskID: "m1", Kind: "monitor"}}
		h.shell([]state.Project{project}, []state.ThreadSummary{
			{ID: "t1", ProjectID: "p1", Title: "BG", Status: "running", ActiveRunID: &run},
			{ID: "t2", ProjectID: "p1", Title: "FailBG", Status: "running", ActiveRunID: &run},
			{ID: "t3", ProjectID: "p1", Title: "Mon", Status: "running", ActiveRunID: &run},
		}, 1)
		h.shell([]state.Project{project}, []state.ThreadSummary{
			{ID: "t1", ProjectID: "p1", Title: "BG", Status: "completed", LatestRunID: "r1", PendingBackgroundTasks: subTask},
			{ID: "t2", ProjectID: "p1", Title: "FailBG", Status: "failed", LatestRunID: "r1", PendingBackgroundTasks: subTask},
			{ID: "t3", ProjectID: "p1", Title: "Mon", Status: "completed", LatestRunID: "r1", LatestRunBackgroundWake: true, PendingBackgroundTasks: monTask},
		}, 2)
		if len(h.notifications) != 1 || h.notifications[0].Title != "FailBG" {
			t.Fatalf("expected only immediate failure, got %+v", h.notifications)
		}
		h.shell([]state.Project{project}, []state.ThreadSummary{
			{ID: "t1", ProjectID: "p1", Title: "BG", Status: "completed", LatestRunID: "r1"},
			{ID: "t2", ProjectID: "p1", Title: "FailBG", Status: "failed", LatestRunID: "r1"},
			{ID: "t3", ProjectID: "p1", Title: "Mon", Status: "completed", LatestRunID: "r1", LatestRunBackgroundWake: true},
		}, 3)
		if len(h.notifications) != 3 {
			t.Fatalf("expected held completions to fire, got %+v", h.notifications)
		}
	})

	t.Run("dedupe suppresses repeated alertID across resnapshots", func(t *testing.T) {
		h := newHarness(t, true, nil)
		h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "T", Status: "running", ActiveRunID: &run}}, 1)
		h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "T", Status: "completed", LatestRunID: "r1"}}, 2)
		h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "T", Status: "running", ActiveRunID: &run}}, 3)
		h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "T", Status: "completed", LatestRunID: "r1"}}, 4)
		if len(h.notifications) != 1 {
			t.Fatalf("duplicate notification emitted: %+v", h.notifications)
		}
	})

	t.Run("focusing window mid-fetch drops notification", func(t *testing.T) {
		h := newHarness(t, true, nil)
		var deferred []func()
		h.a.opts.spawn = func(fn func()) { deferred = append(deferred, fn) }
		h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "T", Status: "running", ActiveRunID: &run}}, 1)
		h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "T", Status: "completed", LatestRunID: "r1"}}, 2)
		if len(deferred) != 1 {
			t.Fatalf("expected 1 deferred fetch, got %d", len(deferred))
		}
		h.focused = true
		deferred[0]()
		h.flush()
		if len(h.notifications) != 0 {
			t.Fatalf("notified despite focus mid-fetch: %+v", h.notifications)
		}
	})
}

func TestOpenNotificationBehavior(t *testing.T) {
	t.Run("cold launch OpenNotification before Start opens target and ignores non-thread IDs", func(t *testing.T) {
		h := newHarness(t, true, nil)
		h.beforeStart = func(a *App) {
			a.OpenNotification("not-a-thread-link")
			if a.startLink != "" {
				t.Fatalf("invalid notification ID stored in startLink: %q", a.startLink)
			}
			a.OpenNotification("lokal://threads/env-1/t1")
		}
		h.restart()
		if h.a.startLink != "" {
			t.Fatalf("startLink not cleared: %q", h.a.startLink)
		}
		h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Target", Status: "idle"}}, 1)
		if h.a.page != pageThread || h.a.threadID != "t1" {
			t.Fatalf("cold launch opened page %d thread %q", h.a.page, h.a.threadID)
		}
	})

	t.Run("cold launch missing thread closes and toasts", func(t *testing.T) {
		h := newHarness(t, true, nil)
		h.beforeStart = func(a *App) {
			a.OpenNotification("lokal://threads/env-1/gone")
		}
		h.restart()
		h.stale = true // toast is transient window state
		h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Other", Status: "idle"}}, 1)
		if h.a.page != pageNone || !h.tt.HasText("That thread is no longer available.") {
			t.Fatalf("page=%d texts=%q", h.a.page, h.tt.Texts())
		}
	})

	t.Run("dismisses overlays, reveals archived, clears incompatible filter", func(t *testing.T) {
		h := newHarness(t, true, nil)
		arch := "2026-12-01T00:00:00Z"
		h.shell([]state.Project{project}, []state.ThreadSummary{
			{ID: "t1", ProjectID: "p1", Title: "One", Status: "idle"},
			{ID: "t2", ProjectID: "p1", Title: "Two", Status: "idle", ArchivedAt: &arch},
		}, 1)
		h.click("One")
		h.stale = true // overlay signals set directly before OpenNotification dismisses them
		h.a.commands.Open.Set(true)
		h.a.deleting.Set(true)
		h.a.confirmDelete = []string{"thread|env-1|t1"}
		h.a.snoozing.open.Set(true)
		h.a.picker.open.Set(true)
		h.a.permissions.Set(true)
		h.a.teamMenu.Set(true)
		h.a.mention.open.Set(true)
		h.a.details.open.Set(true)
		h.a.ring.open.Set(true)
		h.a.getGitPanel(h.a.env(envID)).branches.open.Set(true)
		h.a.stashOpen.Set(true)
		h.a.rename.id = "thread|env-1|t1"
		pr := h.a.getPRPanel(h.a.env(envID), "p1")
		pr.authorPickerOpen.Set(true)
		ip := h.a.getIssuePanel(h.a.env(envID), "p1")
		ip.statePickerOpen.Set(true)
		verdict := ui.NewSignal(true)
		h.a.verdictsOpen["env-1/child"] = verdict
		h.a.openFind()
		h.a.setFilter(threadFilters[0]) // "Needs you" — incompatible with t2
		h.settle()

		h.a.OpenNotification("lokal://threads/env-1/t2")
		h.flush()
		h.stale = false
		h.checkFresh()
		if h.a.page != pageThread || h.a.threadID != "t2" {
			t.Fatalf("opened page %d thread %q", h.a.page, h.a.threadID)
		}
		if h.a.commands.Open.Peek() || h.a.deleting.Peek() || h.a.snoozing.open.Peek() ||
			h.a.picker.open.Peek() || h.a.permissions.Peek() || h.a.teamMenu.Peek() ||
			h.a.mention.open.Peek() || h.a.details.open.Peek() || h.a.ring.open.Peek() || h.a.stashOpen.Peek() ||
			h.a.find.open || h.a.rename.id != "" || pr.authorPickerOpen.Peek() || ip.statePickerOpen.Peek() || verdict.Peek() {
			t.Fatal("overlay remained open after OpenNotification")
		}
		if !h.a.showArchived || h.a.filter != nil {
			t.Fatalf("showArchived=%v filter=%v", h.a.showArchived, h.a.filter)
		}
	})

	t.Run("compatible filter is preserved", func(t *testing.T) {
		h := newHarness(t, true, nil)
		h.shell([]state.Project{project}, []state.ThreadSummary{
			{ID: "t1", ProjectID: "p1", Title: "Waiting", Status: "running", PendingRuntimeRequest: &state.PendingRequest{ID: "q1", Kind: "command"}},
		}, 1)
		h.a.setFilter(threadFilters[0]) // "Needs you"
		h.settle()
		h.a.OpenNotification("lokal://threads/env-1/t1")
		h.flush()
		if h.a.filter != threadFilters[0] {
			t.Fatalf("compatible filter was cleared: %v", h.a.filter)
		}
		h.a.OpenNotification("fcode://threads/env-1/t1")
		h.flush()
		if h.a.page != pageThread || h.a.threadID != "t1" {
			t.Fatalf("legacy notification link opened page %d thread %q", h.a.page, h.a.threadID)
		}
	})

	t.Run("already-open thread does not resubscribe and dismisses rename", func(t *testing.T) {
		h := newHarness(t, true, nil)
		h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Open", Status: "idle"}}, 1)
		h.click("Open")
		sub := h.stream("t1")
		subCount := len(h.b.subs)
		h.a.rename.id = "thread|env-1|t1"
		h.a.OpenNotification("lokal://threads/env-1/t1")
		h.flush()
		if sub.closed || len(h.b.subs) != subCount {
			t.Fatalf("already-open thread resubscribed: closed=%v subs=%d->%d", sub.closed, subCount, len(h.b.subs))
		}
		if h.a.rename.id != "" {
			t.Fatalf("rename stayed active on already-open thread: %q", h.a.rename.id)
		}
	})

	t.Run("missing server and missing thread show toasts", func(t *testing.T) {
		h := newHarness(t, true, nil)
		h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "One", Status: "idle"}}, 1)
		h.a.OpenNotification("lokal://threads/unknown-env/t1")
		h.flush()
		if !h.tt.HasText("That thread is on a server this computer is not paired with.") {
			t.Fatalf("missing server toast absent: %q", h.tt.Texts())
		}
		h.a.OpenNotification("lokal://threads/env-1/missing")
		h.flush()
		if !h.tt.HasText("That thread is no longer available.") {
			t.Fatalf("missing thread toast absent: %q", h.tt.Texts())
		}
	})

	t.Run("all-invisible childName does not emit empty quotes", func(t *testing.T) {
		body := formatNoticeBody(notice{kind: noticeApproval, childName: "\u200b\u202e"}, "Run command: ls")
		if body != "Run command: ls" {
			t.Fatalf("body = %q, want %q", body, "Run command: ls")
		}
	})
}
