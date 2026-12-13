package app

import (
	"encoding/json"
	"testing"
)

// The tree must call the server's real listing method with a workspace-relative
// directory: the method the old Browse tab used does not exist, so Browse only
// ever showed "Unknown request tag".
func TestBrowseListsWorkspaceEntries(t *testing.T) {
	h := newHarness(t, true, nil)
	e := h.a.envs[0]
	h.b.reply["projects.listEntries"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{"entries":[
			{"path":"src","kind":"directory"},
			{"path":"node_modules","kind":"directory","ignored":true},
			{"path":"README.md","kind":"file"}
		],"truncated":false}`), nil
	}

	h.a.loadTreeFolder(e, "/repo", "")
	h.settle()
	if got := h.b.last("projects.listEntries"); got == nil || got["cwd"] != "/repo" || got["directoryPath"] != "" {
		t.Fatalf("listEntries payload %v", got)
	}
	gp := h.a.getGitPanel(e)
	if gp.treeErr[""] != "" {
		t.Fatalf("tree error %q", gp.treeErr[""])
	}
	files := gp.treeChildren[""]
	// After sorting: node_modules (dir, ignored), src (dir), README.md (file)
	if len(files) != 3 || !files[0].IsDir() || files[2].IsDir() || files[2].Name() != "README.md" {
		t.Fatalf("entries %+v", files)
	}
	if !files[0].Ignored || files[1].Ignored {
		t.Fatalf("ignored flags lost: %+v", files)
	}

	// Opening a folder lists it by its workspace-relative path.
	h.a.loadTreeFolder(e, "/repo", "src/lib")
	h.settle()
	if got := h.b.last("projects.listEntries"); got["directoryPath"] != "src/lib" {
		t.Fatalf("nested payload %v", got)
	}
}

// Open on server launches the server's own editor at the file's absolute path;
// with no editor on the server nothing is sent, rather than a request it rejects.
func TestOpenOnServerUsesTheServersEditor(t *testing.T) {
	h := newHarness(t, true, nil)
	e := h.a.envs[0]

	h.a.openOnServer(e, "/repo", "src/main.go")
	h.settle()
	if got := h.b.last("shell.openInEditor"); got != nil {
		t.Fatalf("sent with no server editor: %v", got)
	}

	h.b.opts.OnConfig(json.RawMessage(`{"type":"snapshot","config":{"providers":[],"settings":{},"availableEditors":["file-manager","zed"]}}`))
	h.a.openOnServer(e, "/repo", "src/main.go")
	h.settle()
	got := h.b.last("shell.openInEditor")
	if got == nil || got["cwd"] != "/repo/src/main.go" || got["editor"] != "zed" || got["projectRoot"] != "/repo" {
		t.Fatalf("openInEditor payload %v", got)
	}
}
