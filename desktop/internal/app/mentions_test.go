package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

func TestDetectPathTrigger(t *testing.T) {
	for _, tc := range []struct {
		name     string
		text     string
		caret    int
		wantOK   bool
		wantQ    string
		wantStrt int
	}{
		{"plain word is not a trigger", "hello", 5, false, "", 0},
		{"bare at", "@", 1, true, "", 0},
		{"at with query", "see @comp", 9, true, "comp", 4},
		{"at mid sentence", "a @src/x and", 8, true, "src/x", 2},
		{"caret before the word end", "@compose here", 5, true, "comp", 0},
		{"space breaks the token", "@a b", 4, false, "", 0},
		{"email is not a mention", "me@host", 7, false, "", 0},
		{"newline separates", "@one\n@two", 9, true, "two", 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q, start, ok := detectPathTrigger([]rune(tc.text), tc.caret)
			if ok != tc.wantOK || q != tc.wantQ || (ok && start != tc.wantStrt) {
				t.Fatalf("got (%q, %d, %v), want (%q, %d, %v)", q, start, ok, tc.wantQ, tc.wantStrt, tc.wantOK)
			}
		})
	}
}

func TestDetectTriggerKinds(t *testing.T) {
	for _, tc := range []struct {
		name  string
		text  string
		caret int
		kind  triggerKind
		query string
	}{
		{"slash command", "/comp", 5, trigSlash, "comp"},
		{"slash over a path is ignored", "/src/app.go", 11, trigNone, ""},
		{"skill", "$review", 7, trigSkill, "review"},
		{"money is not a skill", "$10k", 4, trigNone, ""},
		{"path", "@app", 4, trigPath, "app"},
		{"plain word", "hello", 5, trigNone, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kind, q, _ := detectTrigger([]rune(tc.text), tc.caret)
			if kind != tc.kind || (kind != trigNone && q != tc.query) {
				t.Fatalf("got (%v, %q), want (%v, %q)", kind, q, tc.kind, tc.query)
			}
		})
	}
}

func TestSerializeFileLink(t *testing.T) {
	for _, tc := range []struct{ path, want string }{
		{"src/app.go", "[app.go](./src/app.go)"},
		{"a file.txt", "[a file.txt](./a%20file.txt)"},
		{"src/__init__.py", `[\_\_init\_\_.py](./src/__init__.py)`},
		{"/etc/hosts", "[hosts](/etc/hosts)"},
		{"a(b).ts", "[a(b).ts](./a%28b%29.ts)"},
	} {
		if got := serializeFileLink(tc.path); got != tc.want {
			t.Errorf("serializeFileLink(%q) = %q, want %q", tc.path, got, tc.want)
		}
	}
}

// mentionThread opens a thread wired to reply to file searches with entries.
func mentionThread(t *testing.T, entries []map[string]any) *harness {
	h := openThread(t, threadSnap{})
	h.b.reply["projects.searchEntries"] = func(map[string]any) (any, error) {
		return map[string]any{"entries": entries, "truncated": false}, nil
	}
	return h
}

func TestMentionPicksAFileIntoTheDraft(t *testing.T) {
	h := mentionThread(t, []map[string]any{
		{"path": "src/app.go", "kind": "file"},
		{"path": "src/main.go", "kind": "file"},
	})
	h.click("Message")
	h.tt.Type("see @app")
	h.settle()
	if p := h.b.last("projects.searchEntries"); p == nil || p["cwd"] != "/home/u/app" || p["query"] != "app" {
		t.Fatalf("search request %v", p)
	}
	if !h.tt.HasText("app.go") {
		t.Fatalf("no suggestion shown: %q", h.tt.Texts())
	}
	h.snapshot("composer-mention")

	// Enter chooses the highlighted file instead of sending.
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if h.b.last("dispatch") != nil {
		t.Fatalf("Enter sent while the menu was open: %v", h.b.last("dispatch"))
	}
	if got := h.a.draftText(envID + "/t1"); got != "see [app.go](./src/app.go) " {
		t.Fatalf("draft after pick %q", got)
	}
	if h.tt.HasText("main.go") {
		t.Fatal("menu stayed open after picking")
	}
}

// Files in different folders often share a name; each row must pick its own.
func TestMentionTellsFilesWithTheSameNameApart(t *testing.T) {
	h := mentionThread(t, []map[string]any{
		{"path": "client/index.go", "kind": "file"},
		{"path": "server/index.go", "kind": "file"},
	})
	h.click("Message")
	h.tt.Type("@index")
	h.settle()
	h.click("server")
	if got := h.a.draftText(envID + "/t1"); got != "[index.go](./server/index.go) " {
		t.Fatalf("draft after picking the server's file %q", got)
	}
}

func TestMentionArrowsAndEscape(t *testing.T) {
	h := mentionThread(t, []map[string]any{
		{"path": "a.go", "kind": "file"},
		{"path": "b.go", "kind": "file"},
	})
	h.click("Message")
	h.tt.Type("@")
	h.settle()
	h.tt.Key(0, ui.KeyDown) // highlight the second entry
	h.settle()
	h.tt.Key(0, ui.KeyTab) // Tab also accepts
	h.settle()
	if got := h.a.draftText(envID + "/t1"); got != "[b.go](./b.go) " {
		t.Fatalf("draft after arrow+tab %q", got)
	}

	h.a.draft(envID + "/t1").Set("")
	h.tt.Frame()
	h.tt.Type("@a")
	h.settle()
	if !h.tt.HasText("a.go") {
		t.Fatalf("menu not open: %q", h.tt.Texts())
	}
	h.tt.Key(0, ui.KeyEscape)
	h.settle()
	if h.tt.HasText("a.go") {
		t.Fatal("Escape did not close the menu")
	}
	// With the menu dismissed, Enter sends the message as usual.
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if cmd := h.b.last("dispatch"); cmd == nil || cmd["text"] != "@a" {
		t.Fatalf("Enter after Escape did not send: %v", cmd)
	}
}

const catalogConfig = `{"type":"snapshot","config":{"providers":[
	{"instanceId":"claude","driver":"claudeAgent","displayName":"Claude","enabled":true,"status":"ready",
	 "models":[{"slug":"haiku","name":"Claude Haiku","isDefault":true},{"slug":"sonnet","name":"Claude Sonnet"}],
	 "slashCommands":[{"name":"compact","description":"Compact the context"},{"name":"review-pr"}],
	 "skills":[{"name":"code-review","enabled":true,"displayName":"Code review"},{"name":"hidden","enabled":true,"userInvocable":false}]}],
	"settings":{}}}`

// catalogThread opens a thread on the claude provider, which carries slash
// commands and skills, with its file search stubbed to return nothing.
func catalogThread(t *testing.T) *harness {
	h := newHarness(t, true, nil)
	h.b.opts.OnConfig([]byte(catalogConfig))
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix the bug"}}, 1)
	h.b.reply["projects.searchEntries"] = func(map[string]any) (any, error) {
		return map[string]any{"entries": []any{}, "truncated": false}, nil
	}
	h.click("Fix the bug")
	h.thread("t1", threadSnap{model: &state.ModelSelection{InstanceID: "claude", Model: "haiku"}})
	return h
}

func TestSlashMenuInsertsCommand(t *testing.T) {
	h := catalogThread(t)
	h.click("Message")
	h.tt.Type("/comp")
	h.settle()
	if h.b.last("projects.searchEntries") != nil {
		t.Fatal("a slash command searched files")
	}
	if !h.tt.HasText("/compact") {
		t.Fatalf("command not offered: %q", h.tt.Texts())
	}
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if got := h.a.draftText(envID + "/t1"); got != "/compact " {
		t.Fatalf("draft after pick %q", got)
	}
}

func TestSlashModelOpensThePicker(t *testing.T) {
	h := catalogThread(t)
	h.click("Message")
	h.tt.Type("/model")
	h.settle()
	if !h.tt.HasText("/model") {
		t.Fatalf("no /model item: %q", h.tt.Texts())
	}
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if !h.a.picker.open.Peek() || h.a.draftText(envID+"/t1") != "" {
		t.Fatalf("picker %v draft %q", h.a.picker.open.Peek(), h.a.draftText(envID+"/t1"))
	}
}

func TestSkillMenuHidesNonInvocable(t *testing.T) {
	h := catalogThread(t)
	h.click("Message")
	h.tt.Type("$")
	h.settle()
	if !h.tt.HasText("$code-review") || h.tt.HasText("$hidden") {
		t.Fatalf("skill rows wrong: %q", h.tt.Texts())
	}
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if got := h.a.draftText(envID + "/t1"); got != "$code-review " {
		t.Fatalf("draft after pick %q", got)
	}
}

func TestModelMentionInsertsToken(t *testing.T) {
	h := catalogThread(t)
	h.click("Message")
	h.tt.Type("@haiku")
	h.settle()
	// With the menu open on the model, Enter picks it instead of sending.
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if h.b.last("dispatch") != nil {
		t.Fatalf("Enter sent instead of picking the model: %v", h.b.last("dispatch"))
	}
	if got := h.a.draftText(envID + "/t1"); got != "model:claude/haiku " {
		t.Fatalf("draft after pick %q", got)
	}
}

func TestMentionNeedsAProjectRoot(t *testing.T) {
	// A project without a workspace root gives no cwd, so no search fires.
	h := newHarness(t, true, nil)
	h.b.opts.OnConfig([]byte(twoModels))
	h.shell([]state.Project{{ID: "p1", Title: "App"}}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix the bug"}}, 1)
	h.click("Fix the bug")
	h.thread("t1", threadSnap{})
	h.click("Message")
	h.tt.Type("@x")
	h.settle()
	if h.b.last("projects.searchEntries") != nil {
		t.Fatal("searched files without a workspace root")
	}
}
