package app

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

const scriptConfig = `{"type":"snapshot","config":{"providers":[],"settings":{
	"defaultProjectScripts":[{"id":"test","name":"Test","command":"go test ./...","icon":"test","runOnWorktreeCreate":false}]}}}`

func scriptsHarness(t *testing.T, worktree *string) *harness {
	h := newHarness(t, true, nil)
	h.b.reply["projects.readFile"] = func(p map[string]any) (any, error) {
		return map[string]any{"contents": `{"scripts":[{"name":"Dev","command":"vp run dev","stopOnSettle":true},{"name":"test","command":"other"}]}`}, nil
	}
	h.config(json.RawMessage(scriptConfig))
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix the bug", WorktreePath: worktree}, {ID: "t2", ProjectID: "p1", Title: "Other"}}, 1)
	h.click("Fix the bug")
	h.thread("t1", threadSnap{})
	return h
}

func (h *harness) terminal(id string, busy bool) {
	h.t.Helper()
	h.b.push(h.t, subscribeTerminalsRPC, map[string]any{"type": "upsert", "terminal": map[string]any{
		"threadId": "t1", "terminalId": id, "status": "running", "hasRunningSubprocess": busy, "label": "zsh", "updatedAt": "2026-12-24T10:00:00.000Z"}})
	h.settle()
}

func (h *harness) runMenu(item string) {
	h.t.Helper()
	h.press("Run a script")
	h.settle()
	if err := h.tt.ChooseMenuItem(item); err != nil {
		h.t.Fatalf("%v; items %q", err, h.tt.Menu())
	}
	h.settle()
}

func (h *harness) terminalCalls() []string {
	var out []string
	for _, s := range h.b.sent {
		if name, ok := strings.CutPrefix(s.tag, "terminal."); ok {
			out = append(out, name)
		}
	}
	return out
}

func TestRunAScript(t *testing.T) {
	h := scriptsHarness(t, ptr("/w/fix"))
	if p := h.b.last("projects.readFile"); p["cwd"] != "/w/fix" || p["relativePath"] != "t3.json" {
		t.Fatalf("read %v", p)
	}
	h.runMenu("Run Dev") // from t3.json, whose "test" gives way to the project's own
	if got := h.terminalCalls(); !slices.Equal(got, []string{"open", "write"}) {
		t.Fatalf("called %q", got)
	}
	open := h.b.last("terminal.open")
	if open["cwd"] != "/w/fix" || open["worktreePath"] != "/w/fix" || open["terminalId"] != "script-dev" || open["stopOnSettle"] != true ||
		asMap(open["env"])["T3CODE_PROJECT_ROOT"] != project.WorkspaceRoot {
		t.Fatalf("opened %v", open)
	}
	if p := h.b.last("terminal.write"); p["data"] != " vp run dev\r" {
		t.Fatalf("wrote %v", p)
	}
	h.shows("Nothing has run in this thread yet.")

	h.terminal("script-dev", true)
	h.b.push(t, observeTerminalRPC, map[string]any{"type": "snapshot", "snapshot": map[string]any{"history": "$ vp run dev\r\n", "cols": 120, "rows": 40}})
	h.b.push(t, observeTerminalRPC, map[string]any{"type": "output", "data": "\x1b[32mready\x1b[0m 10%\rready 100%\r\nlistening on 5173\r\n"})
	h.settle()
	h.shows("Dev", "running", "vp run dev", "ready 100%", "listening on 5173")
	h.hides("10%\r", "Run again", "Close")
	h.snapshot("script-output")
	h.click("Stop")
	if p := h.b.last("terminal.write"); p["data"] != "\x03" || p["terminalId"] != "script-dev" {
		t.Fatalf("stopped with %v", p)
	}

	h.terminal("script-dev", false)
	h.click("Run again")
	if got := h.terminalCalls(); !slices.Equal(got[3:], []string{"clear", "open", "write"}) {
		t.Fatalf("ran again with %q", got)
	}
	// The server takes seconds to notice; typing into it then would be wrong.
	h.terminal("script-dev", false)
	h.shows("running", "Stop")
	h.hides("Run again")
	h.terminal("script-dev", true)
	h.terminal("script-dev", false)
	h.click("Close")
	if p := h.b.last("terminal.close"); p["terminalId"] != "script-dev" || p["deleteHistory"] != true {
		t.Fatalf("closed %v", p)
	}
	h.b.push(t, subscribeTerminalsRPC, map[string]any{"type": "remove", "threadId": "t1", "terminalId": "script-dev"})
	h.settle()
	h.shows("Nothing has run in this thread yet.")
}

// The shell knows at once what the server takes half a minute to see.
func TestTheShellsWordGoesFirst(t *testing.T) {
	h := scriptsHarness(t, nil)
	h.runMenu("Run Test")
	h.terminal("script-test", false)
	h.shows("running", "Stop")
	say := func(data string) {
		h.b.push(t, observeTerminalRPC, map[string]any{"type": "output", "data": data})
		h.settle()
	}
	say("% \x1b[?2004h go test ./...\x1b[?2004l\r\nok\r\n")
	h.terminal("script-test", true)
	h.shows("Stop")
	say("% \x1b[?2004h")
	h.shows("Run again")
	h.hides("Stop", "running")
}

func TestARunningScriptIsShownNotStartedAgain(t *testing.T) {
	h := scriptsHarness(t, nil)
	h.terminal("script-test", true)
	h.press("Run a script (one is running)")
	h.settle()
	if err := h.tt.ChooseMenuItem("Show Test (running)"); err != nil {
		t.Fatalf("%v; items %q", err, h.tt.Menu())
	}
	h.settle()
	h.shows("go test ./...", "Stop")
	if got := h.terminalCalls(); len(got) > 0 {
		t.Fatalf("called %q", got)
	}
}

// Another client's terminal can be read here, not stopped or closed.
func TestOtherTerminalsAreReadOnly(t *testing.T) {
	h := scriptsHarness(t, nil)
	h.terminal("term-1", true)
	h.runMenuBusy("Show Output")
	h.shows("zsh")
	h.hides("Stop", "Close")
}

func (h *harness) runMenuBusy(item string) {
	h.t.Helper()
	h.press("Run a script (one is running)")
	h.settle()
	if err := h.tt.ChooseMenuItem(item); err != nil {
		h.t.Fatal(err)
	}
	h.settle()
}

func TestScriptThatCannotStartSaysSo(t *testing.T) {
	h := scriptsHarness(t, nil)
	h.b.reply["terminal.open"] = func(map[string]any) (any, error) { return nil, errors.New("no such folder") }
	h.stale = true // a new view does not have the toast
	h.key(ui.Cmd, ui.KeyK)
	h.tt.Type("run test")
	h.settle()
	h.key(0, ui.KeyEnter)
	h.shows("Could not run Test: no such folder")
	if h.b.last("terminal.write") != nil {
		t.Fatal("typed into a terminal that did not open")
	}
}

func TestOutputStreamsOnlyWhileShown(t *testing.T) {
	h := scriptsHarness(t, nil)
	open := func(tag string) (n int) {
		for _, s := range h.b.subs {
			if s.tag == tag && !s.closed {
				n++
			}
		}
		return n
	}
	h.terminal("script-test", false)
	if open(observeTerminalRPC) != 0 {
		t.Fatal("streams output nobody sees")
	}
	h.runMenu("Show Output")
	if open(observeTerminalRPC) != 1 {
		t.Fatal("does not stream the output shown")
	}
	h.click("Files")
	if open(observeTerminalRPC) != 0 {
		t.Fatal("still streams behind the files")
	}
	h.click("Output")
	h.click("Other")
	h.click("Usage")
	if open(observeTerminalRPC) != 0 || open(subscribeTerminalsRPC) != 0 {
		t.Fatal("still streams after the thread was left")
	}
}
