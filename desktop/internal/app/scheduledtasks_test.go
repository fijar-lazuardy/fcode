package app

import (
	"strings"
	"testing"

	"github.com/fijar-lazuardy/fcode/desktop/internal/rpc"
	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

func scheduled(id, title string, more map[string]any) map[string]any {
	t := map[string]any{"id": id, "title": title, "prompt": "Do it\nwell", "enabled": true, "projectId": "p1", "threadId": nil,
		"schedule": map[string]any{"type": "interval", "everyMs": 3600000}, "nextRunAt": "2030-01-02T09:00:00.000Z",
		"lastRunAt": nil, "lastRunStatus": "never", "lastRunError": nil}
	for k, v := range more {
		t[k] = v
	}
	return t
}

func (h *harness) tasks(tasks ...any) {
	h.t.Helper()
	h.b.push(h.t, subscribeScheduledTasksRPC, map[string]any{"tasks": tasks})
	h.settle()
}

func openTasks(t *testing.T, tasks ...any) *harness {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix the bug"}}, 1)
	h.openSettingsPage(scheduledTasksPage)
	h.tasks(tasks...)
	return h
}

func TestScheduledTasksListSoonestFirst(t *testing.T) {
	h := openTasks(t,
		scheduled("a", "Later", map[string]any{"nextRunAt": "2031-01-01T00:00:00.000Z"}),
		scheduled("b", "Paused one", map[string]any{"enabled": false}),
		scheduled("c", "Broken", map[string]any{"lastRunStatus": "failed", "lastRunError": "The model is gone.", "lastRunAt": "2026-01-01T00:00:00.000Z"}),
		scheduled("w", "Hooked", map[string]any{"schedule": map[string]any{"type": "webhook", "signature": nil}, "nextRunAt": nil}),
		map[string]any{"id": 7}) // from a newer server
	h.snapshot("settings-scheduled-tasks")
	all := strings.Join(h.tt.Texts(), "|")
	at := -1
	for _, title := range []string{"Broken", "Later", "Hooked", "Paused one"} {
		i := strings.Index(all, "|"+title+"|")
		if i <= at {
			t.Fatalf("%q out of order in %q", title, all)
		}
		at = i
	}
	h.shows("Every hour · App", "The model is gone.", "On webhook · App", "Paused · Never run")
	if _, ok := h.tt.AccessNamed("Run now: Hooked"); ok {
		t.Error("a webhook task offers a run the server refuses")
	}
}

func TestScheduledTaskCommands(t *testing.T) {
	h := openTasks(t, scheduled("a", "Triage", nil))
	h.b.reply["scheduledTasks.setEnabled"] = func(p map[string]any) (any, error) {
		return map[string]any{"task": scheduled("a", "Triage", map[string]any{"enabled": p["enabled"]})}, nil
	}
	h.click("Enabled: Triage")
	if p := h.b.last("scheduledTasks.setEnabled"); p["id"] != "a" || p["enabled"] != false {
		t.Fatalf("sent %v", p)
	}
	h.shows("Paused")

	h.stale = true // a new view does not have the toast
	h.click("Run now: Triage")
	h.shows("Started: Triage")
	if p := h.b.last("scheduledTasks.runNow"); p["id"] != "a" {
		t.Fatalf("sent %v", p)
	}

	h.click("Delete…")
	if h.b.last("scheduledTasks.delete") != nil {
		t.Fatal("deleted without asking")
	}
	h.click("Keep it")
	h.click("Delete…")
	h.click("Delete task")
	if p := h.b.last("scheduledTasks.delete"); p["id"] != "a" {
		t.Fatalf("sent %v", p)
	}
	h.tasks()
	h.shows("No scheduled tasks.")
}

func TestFailedPauseLeavesTheTaskOnAndSaysWhy(t *testing.T) {
	h := openTasks(t, scheduled("a", "Triage", nil))
	h.b.reply["scheduledTasks.setEnabled"] = func(map[string]any) (any, error) {
		return nil, &rpc.FailError{Tag: "ScheduledTaskError", Message: "Disk full."}
	}
	h.click("Enabled: Triage")
	h.shows("“Triage” was not paused: Disk full.")
	if info, _ := h.tt.AccessNamed("Enabled: Triage"); !info.Checked {
		t.Fatalf("the switch shows a pause that did not happen: %+v", info)
	}
}

func TestScheduledTaskOpensItsThread(t *testing.T) {
	h := openTasks(t, scheduled("a", "Triage", map[string]any{"threadId": "t1"}), scheduled("b", "Gone", map[string]any{"threadId": "t9"}))
	h.click("Open thread")
	if h.a.page != pageThread || h.a.threadID != "t1" {
		t.Fatalf("page %d, thread %q", h.a.page, h.a.threadID)
	}
}

func TestScheduledTasksStreamOnlyWhileShown(t *testing.T) {
	h := openTasks(t, scheduled("a", "Triage", nil))
	open := func() (n int) {
		for _, s := range h.b.subs {
			if s.tag == subscribeScheduledTasksRPC && !s.closed {
				n++
			}
		}
		return n
	}
	if open() != 1 {
		t.Fatalf("%d streams while shown", open())
	}
	h.click("Appearance")
	if open() != 0 {
		t.Fatal("still streaming on another page")
	}
	h.click(scheduledTasksPage)
	h.tasks(scheduled("a", "Triage", nil))
	h.b.opts.OnState(session.State{Kind: session.Offline})
	h.settle()
	if info, _ := h.tt.AccessNamed("Run now: Triage"); !info.Disabled {
		t.Error("a run is offered while offline")
	}
	h.click("Back")
	if open() != 0 {
		t.Fatal("still streaming after settings closed")
	}
}

func TestRunThatCannotStartSaysSo(t *testing.T) {
	h := openTasks(t, scheduled("a", "Triage", nil))
	h.b.reply["scheduledTasks.runNow"] = func(map[string]any) (any, error) {
		return map[string]any{"task": scheduled("a", "Triage", map[string]any{"lastRunStatus": "failed", "lastRunError": "The model is gone."})}, nil
	}
	h.stale = true // a new view does not have the toast
	h.click("Run now: Triage")
	h.shows("Could not start: Triage", "The model is gone.")
	h.hides("Started: Triage")
}
