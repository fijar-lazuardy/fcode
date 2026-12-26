package app

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

func some(v any) map[string]any { return map[string]any{"_tag": "Some", "value": v} }

var absent = map[string]any{"_tag": "None"}

func process(pid int, cpu float64, memory int, command string) map[string]any {
	return map[string]any{"pid": pid, "startTimeMs": pid * 1000, "ppid": 1, "pgid": absent, "status": "Run", "cpuPercent": cpu,
		"rssBytes": memory, "elapsed": "1:02:03", "command": command, "depth": 0, "childPids": []any{}}
}

func (h *harness) processes(list ...any) {
	h.b.reply["server.getProcessDiagnostics"] = func(map[string]any) (any, error) {
		return map[string]any{"serverPid": 1, "processes": list, "error": absent}, nil
	}
}

func openMaintenance(t *testing.T, settings string) *harness {
	h := newHarness(t, true, nil)
	h.b.opts.OnConfig([]byte(`{"type":"snapshot","config":{"environment":{"serverVersion":"0.0.31"},"providers":[
		{"instanceId":"claude","driver":"claudeAgent","displayName":"Claude","enabled":true,"installed":true,"status":"ready","version":"2.1.0",
			"versionAdvisory":{"status":"behind_latest","currentVersion":"2.1.0","latestVersion":"2.2.0","updateCommand":"claude update","canUpdate":true}},
		{"instanceId":"codex","driver":"codex","displayName":"Codex","enabled":true,"installed":true,"status":"ready","version":"0.9.0",
			"versionAdvisory":{"status":"behind_latest","currentVersion":"0.9.0","latestVersion":"1.0.0","updateCommand":"npm install -g @openai/codex","canUpdate":false}},
		{"instanceId":"cursor","driver":"cursor","displayName":"Cursor","enabled":true,"installed":true,"status":"ready","version":"3.0",
			"versionAdvisory":{"status":"behind_latest","currentVersion":"3.0","latestVersion":"4.0","updateCommand":"x","canUpdate":true},
			"compatibilityAdvisory":{"status":"supported","latestVersionStatus":"broken"}},
		{"instanceId":"grok","driver":"grok","displayName":"Grok","enabled":true,"installed":false,"status":"error","version":null}
	],"settings":{` + settings + `}}}`))
	h.shell([]state.Project{project, {ID: "p2", Title: "Web", WorkspaceRoot: "/home/u/web"}}, nil, 1)
	h.b.reply["server.getHostResources"] = func(map[string]any) (any, error) {
		return map[string]any{"sampledAt": 1, "cpuUtilization": 0.12, "cpuCount": 16, "availableMemoryBytes": 20 << 30, "totalMemoryBytes": 64 << 30}, nil
	}
	h.processes(process(10, 0, 300<<20, "/usr/bin/zsh -c 'TOKEN=abc deploy'"), process(11, 42, 900<<20, "node /opt/claude/cli.js --api-key hunter2hunter2"))
	h.resize(1100, 1300)
	h.openSettingsPage(maintenancePage)
	return h
}

func (h *harness) cleanupReport() {
	h.b.push(h.t, cleanupReportRPC, map[string]any{"trigger": "automatic", "startedAt": "2026-01-01T00:00:00.000Z", "finishedAt": "2026-01-01T00:00:00.000Z",
		"entries": []any{
			map[string]any{"kind": "worktree", "outcome": "failed", "reason": "Permission denied", "path": "/w/a", "threadTitle": "Fix login", "bytes": nil},
			map[string]any{"kind": "worktree", "outcome": "removed", "reason": "Thread was deleted", "path": "/w/b", "threadTitle": "Old work", "bytes": 2 << 30},
			map[string]any{"kind": "worktree", "outcome": "kept", "reason": "No thread uses this worktree", "path": "/w/c", "threadTitle": nil, "bytes": 5 << 20},
		},
		"counts": map[string]any{"removed": 1, "kept": 1, "failed": 1}, "omittedCount": 0, "bytesFreed": 2 << 30})
	h.settle()
}

func (h *harness) calls(tag string) int {
	n := 0
	for _, s := range h.b.sent {
		if s.tag == tag {
			n++
		}
	}
	return n
}

func (h *harness) openSubs(tag string) int {
	n := 0
	for _, s := range h.b.subs {
		if s.tag == tag && !s.closed {
			n++
		}
	}
	return n
}

const someRules = `"storageCleanup":{"worktreeKeepWhen":"uncommitted-changes","worktreeOnDelete":true,"worktreeSettledAfterDays":3,"logsAfterDays":7},
	"projectSettingsOverrides":{"p2":{"worktreeCleanup":{"mode":"off"}}}`

func TestMaintenanceAsksNothingWhileClosed(t *testing.T) {
	h := openMaintenance(t, someRules)
	h.b.push(t, databaseStorageRPC, nil) // before the server has measured
	h.settle()
	h.shows("Not measured yet", "Version 0.0.31 · CPU 12% of 16 cores · 20.0 GB of 64.0 GB memory free")
	h.b.push(t, databaseStorageRPC, map[string]any{"databaseBytes": 512 << 20, "reclaimableBytes": 200 << 20, "incrementalVacuumEnabled": true, "compactCommand": "x"})
	h.cleanupReport()
	h.shows("512.0 MB", "1 deleted, 2.0 GB freed, 1 failed.")
	h.snapshot("maintenance")
	if h.calls("server.getTraceDiagnostics") != 0 {
		t.Error("read the server's whole log without being asked")
	}

	h.click("About")
	asked := len(h.b.sent)
	h.settle()
	h.settle()
	if n := h.openSubs(databaseStorageRPC) + h.openSubs(cleanupReportRPC); n != 0 || len(h.b.sent) != asked {
		t.Fatalf("%d streams open, sent %v", n, h.b.sent[asked:])
	}
	h.click(maintenancePage)
	if h.openSubs(databaseStorageRPC) != 1 || h.calls("server.getProcessDiagnostics") != 2 {
		t.Fatal("opened again, it does not ask again")
	}
}

func TestMaintenanceOfAServerThatIsAway(t *testing.T) {
	h := openMaintenance(t, "")
	h.b.opts.OnState(session.State{Kind: session.Offline})
	h.settle()
	h.shows("Offline · This shows once the server is connected.")
	h.b.opts.OnState(session.State{Kind: session.Ready})
	h.settle()
	h.shows("node cli.js")
}

func TestCleanupSaysWhatItDeletesAndAsks(t *testing.T) {
	h := openMaintenance(t, someRules)
	h.click("Clean up now…")
	if h.calls("server.runStorageCleanup") != 0 {
		t.Fatal("ran without asking")
	}
	h.shows("a thread that was deleted, or has been settled for 3 days. One with changed or new files stays, but files Git ignores, such as .env, are lost.",
		"No worktrees of Web, where cleanup is off.", "Old server logs older than 7 days.")
	if h.tt.HasText("Browser screenshots") {
		t.Error("claims to delete browser files, whose rule is off")
	}
	h.snapshot("maintenance-cleanup")
	h.resize(480, 1500)
	h.snapshot("maintenance-narrow")
	h.resize(1100, 1300)
	h.click("Not now")
	h.click("Clean up now…")
	h.b.reply["server.runStorageCleanup"] = func(map[string]any) (any, error) { return nil, errors.New("no disk") }
	h.click("Clean up")
	h.shows("The cleanup did not finish: no disk")
	if h.calls("server.runStorageCleanup") != 1 {
		t.Fatal("not run once")
	}
}

func TestCleanupWithoutRulesLeadsToThem(t *testing.T) {
	h := openMaintenance(t, "")
	if h.tt.HasText("Clean up now…") {
		t.Fatal("offers a cleanup that deletes nothing")
	}
	h.click("Open Worktrees")
	if h.a.settings.page != worktreesPage {
		t.Fatal(h.a.settings.page)
	}
}

func TestCleanupDetails(t *testing.T) {
	h := openMaintenance(t, someRules)
	h.cleanupReport()
	h.click("Details")
	h.shows("Fix login", "Failed · Permission denied", "Deleted · 2.0 GB · Thread was deleted", "/w/c", "Kept · 5.0 MB · No thread uses this worktree")
	h.b.push(t, cleanupReportRPC, nil) // the server restarted
	h.settle()
	h.shows("It has not run since the server started.")
}

func TestProviderUpdatesOnlyWhereTheServerCan(t *testing.T) {
	h := openMaintenance(t, "")
	h.shows("2.1.0 · 2.2.0 is available", "npm install -g @openai/codex", "3.0 · 4.0 does not work with this server yet")
	for _, name := range []string{"Update Codex", "Update Cursor"} {
		if _, ok := h.tt.AccessNamed(name); ok {
			t.Errorf("offers %q", name)
		}
	}
	if h.tt.HasText("Grok") {
		t.Error("lists a CLI that is not installed")
	}
	h.b.reply["server.updateProvider"] = func(map[string]any) (any, error) { return nil, errors.New("connection lost") }
	h.click("Update Claude")
	if p := h.b.last("server.updateProvider"); p["provider"] != "claudeAgent" || p["instanceId"] != "claude" {
		t.Fatalf("sent %v", p)
	}
	h.shows("connection lost")

	h.b.opts.OnConfig([]byte(`{"type":"providerStatuses","payload":{"providers":[{"instanceId":"claude","driver":"claudeAgent","displayName":"Claude","installed":true,"version":"2.1.0",
		"versionAdvisory":{"status":"behind_latest","latestVersion":"2.2.0","canUpdate":true},"updateState":{"status":"running","message":"Waiting for running provider work to finish."}}]}}`))
	h.settle()
	h.shows("Waiting for running provider work to finish.")
	if _, ok := h.tt.AccessNamed("Update Claude"); ok {
		t.Error("an update that runs can be started again")
	}
}

func TestStoppingAProcessAsksThenForces(t *testing.T) {
	h := openMaintenance(t, "")
	var signals []string
	h.b.reply["server.signalProcess"] = func(p map[string]any) (any, error) {
		if p["pid"] != 11.0 || p["startTimeMs"] != 11000.0 {
			t.Errorf("signalled %v", p)
		}
		signals = append(signals, p["signal"].(string))
		if len(signals) == 2 {
			h.processes()
		}
		return map[string]any{"pid": p["pid"], "signal": p["signal"], "signaled": true, "message": absent}, nil
	}
	h.click("Stop: node cli.js")
	h.shows("Ask node cli.js to stop?", "Process 11: node /opt/claude/cli.js --api-key hunter2hunter2")
	h.snapshot("maintenance-stop")
	if len(signals) != 0 {
		t.Fatal("stopped without asking")
	}
	h.click("Stop it")
	h.shows("still running after it was asked to stop", "Force stop…")
	h.click("Stop: node cli.js")
	h.click("Force it to stop")
	if fmt.Sprint(signals) != "[SIGINT SIGKILL]" {
		t.Fatal(signals)
	}
	h.shows("No agents, scripts or other programs")
}

// The question of a row opened again would turn into the one that ends the
// process at once, under the pointer.
func TestStopIsOffUntilTheListSaysWhatItDid(t *testing.T) {
	h := openMaintenance(t, "")
	h.b.reply["server.signalProcess"] = func(p map[string]any) (any, error) {
		return map[string]any{"pid": p["pid"], "signal": p["signal"], "signaled": true, "message": absent}, nil
	}
	var reload func()
	h.a.opts.after = func(_ time.Duration, fn func()) { reload = fn }
	h.click("Stop: node cli.js")
	h.click("Stop it")
	off := func(name string) bool { b, ok := h.tt.AccessNamed(name); return ok && b.Disabled }
	if !off("Stop: node cli.js") || off("Stop: zsh") {
		t.Fatal("it can be stopped again, or another cannot")
	}
	h.a.opts.after = func(_ time.Duration, fn func()) { fn() }
	reload()
	h.settle()
	h.shows("still running after it was asked to stop", "Force stop…")
	if off("Stop: node cli.js") {
		t.Fatal("it cannot be forced")
	}
}

func TestAProcessThatWasNotStoppedSaysWhy(t *testing.T) {
	h := openMaintenance(t, "")
	h.b.reply["server.signalProcess"] = func(p map[string]any) (any, error) {
		return map[string]any{"pid": p["pid"], "signal": p["signal"], "signaled": false, "message": some("Process 11 is gone.")}, nil
	}
	h.click("Stop: node cli.js")
	h.click("Stop it")
	h.shows("node cli.js was not stopped: Process 11 is gone.")
	if h.tt.HasText("Force stop…") {
		t.Error("offers force for a process that was never asked")
	}
}

func TestAServerThatCannotListProcessesSaysSo(t *testing.T) {
	h := openMaintenance(t, "")
	h.b.reply["server.getProcessDiagnostics"] = func(map[string]any) (any, error) {
		return map[string]any{"processes": []any{}, "error": some(map[string]any{"message": "Resource monitor binary was not found for linux/x64."})}, nil
	}
	h.click("Refresh: box")
	h.shows("This server cannot show what it runs", "Resource monitor binary was not found")
}

func traceReply(map[string]any) (any, error) {
	failure := func(cause, at, trace string) map[string]any {
		return map[string]any{"name": "span", "cause": cause, "durationMs": 1, "endedAt": at, "traceId": trace, "spanId": "s"}
	}
	const git = "GitError: Git failed in status (/home/ada/code/secret-client): Git index is locked.\n    at file:///x"
	return map[string]any{
		"latestFailures": []any{
			failure(git, "2026-01-02T00:00:00.000Z", "a"), failure(git, "2026-01-02T00:00:00.000Z", "a"), failure(git, "2026-01-01T00:00:00.000Z", "b"),
			failure("Login failed for ada@example.com with token=abc123 at https://u:pw@host/x", "2026-01-03T00:00:00.000Z", "c"),
		},
		"latestWarningAndErrorLogs": []any{
			map[string]any{"spanName": "x", "level": "Warn", "message": "only a warning", "seenAt": "2026-01-03T00:00:00.000Z", "traceId": "d"},
			map[string]any{"spanName": "x", "level": "Error", "message": "Disk is full", "seenAt": "2026-01-04T00:00:00.000Z", "traceId": "d"},
		},
		"error": absent,
	}, nil
}

// One failure is in the log once for each step it passed through.
func TestRecentErrorsCountEachFailureOnce(t *testing.T) {
	h := openMaintenance(t, "")
	h.b.reply["server.getTraceDiagnostics"] = traceReply
	h.click("Show errors")
	h.shows("Disk is full", "Git index is locked.", "2 times, last")
	if h.tt.HasText("only a warning") || h.tt.HasText("3 times") {
		t.Errorf("texts %q", h.tt.Texts())
	}
	h.snapshot("maintenance-errors")
	h.resize(480, 360)
	h.snapshot("maintenance-small")
}

func TestReportHoldsNoSecrets(t *testing.T) {
	h := openMaintenance(t, "")
	h.stale = true // a new view does not have the toast
	h.b.reply["server.getTraceDiagnostics"] = traceReply
	h.click("Copy report: box")
	report := h.tt.Clipboard()
	for _, want := range []string{"Server: Version 0.0.31", "claudeAgent 2.1.0, 2.2.0 available", "node cli.js: 42% CPU", "- zsh:", "Git index is locked.", "Disk is full"} {
		if !strings.Contains(report, want) {
			t.Errorf("no %q in the report", want)
		}
	}
	for _, secret := range []string{"hunter2", "TOKEN", "abc", "ada", "secret-client", "pw", "host", "box"} {
		if strings.Contains(report, secret) {
			t.Errorf("%q is in the report", secret)
		}
	}
	if t.Failed() {
		t.Log(report)
	}
}

func TestScrub(t *testing.T) {
	for text, want := range map[string]string{
		"The thread is settled. Un-settle it to resume at the reset.": "The thread is settled. Un-settle it to resume at the reset.",
		"OrchestrationV2DispatchCommandError: nope":                   "OrchestrationV2DispatchCommandError: nope",
		"3/10 checks and/or none":                                     "3/10 checks and/or none",
		"open '/home/ada/My Files/x.txt' failed":                      "open [hidden] failed",
		`cannot read C:\Users\ada\x`:                                  "cannot read [hidden]",
		"Authorization: Bearer abc.def":                               "[hidden]",
		`{"apiKey":"abc def","n":1}`:                                  `{"[hidden],"n":1}`,
		"run --password hunter2 now":                                  "run[hidden] now",
		"key sk-ant-api03-abcdefgh":                                   "key [hidden]",
		"The head is now 0d05b0e7a0b1daa5734a2a7cfb02fd5882c03f87":    "The head is now [hidden]",
		"connect ECONNREFUSED 100.75.45.54:13780":                     "connect ECONNREFUSED [hidden]:13780",

		"no answer from box.tail1234.ts.net in 5.5s":                         "no answer from [hidden] in 5.5s",
		"Adas-MacBook.local is away, so is box.lan.":                         "[hidden] is away, so is [hidden].",
		"getaddrinfo ENOTFOUND box":                                          "getaddrinfo ENOTFOUND [hidden]",
		"cannot reach box:3773":                                              "cannot reach [hidden]",
		"GitVcsDriver.push failed in cli.js, version 1.2.3-beta.15":          "GitVcsDriver.push failed in cli.js, version 1.2.3-beta.15",
		"connect ECONNREFUSED fd7a:115c:a1e0::ab12:34":                       "connect ECONNREFUSED [hidden]",
		"listen on [::1]:80, fe80::1%eth0 or ::ffff:10.0.0.1":                "listen on [[hidden]]:80, [hidden] or [hidden]",
		"2001:0db8:0:0:0:0:0:1 is taken since 10:20:30":                      "[hidden] is taken since 10:20:30",
		"cannot open /home/ada/My Big Files/a.txt: denied":                   "cannot open [hidden]: denied",
		"cannot open /home/ada/My Files, retrying":                           "cannot open [hidden], retrying",
		`cannot open C:\Users\Ada Lovelace\x.txt: denied`:                    "cannot open [hidden]: denied",
		"Git failed in status (/home/ada/my client): Git index is locked.":   "Git failed in status ([hidden]): Git index is locked.",
		"Git command failed: git -C '/home/ada/x' push origin secret-branch": "Git command failed: git [hidden]",
		"git push origin secret-branch exited with 1":                        "git [hidden]",
		"refused by git@github.com:ada/client.git":                           "refused by [hidden]",
	} {
		if got := scrub(text); got != want {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
}
