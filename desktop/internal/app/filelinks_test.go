package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

func TestParseFileLink(t *testing.T) {
	for dest, want := range map[string]fileLink{
		"/home/u/app/bag/bifast.go":           {"bag/bifast.go", 0},
		"/home/u/app/bag/bifast.go:42":        {"bag/bifast.go", 42},
		"bag/bifast.go:42:7":                  {"bag/bifast.go", 42},
		"bifast.go:4-9":                       {"bifast.go", 4},
		"./docs/a.md#L12-L20":                 {"docs/a.md", 12},
		"docs/a.md#setup":                     {"docs/a.md", 0},
		"./IAT-DOKTEK%20Trf%20BI-FAST%20.pdf": {"IAT-DOKTEK Trf BI-FAST .pdf", 0},
		"a%23b.md":                            {"a#b.md", 0},
		"file:///home/u/app/a%20b.go#L3":      {"a b.go", 3},
		"/etc/hosts":                          {"/etc/hosts", 0},
		"/home/u/application/a.go":            {"/home/u/application/a.go", 0},
		"../other/a.go":                       {"/home/u/other/a.go", 0},
		"~/notes.md":                          {"/home/u/notes.md", 0},
		"~/app/notes.md":                      {"notes.md", 0},
		`C:\src\a.go:3`:                       {`C:\src\a.go`, 3},
	} {
		l, ok := parseFileLink(dest)
		if got := (fileLink{l.inFolder("/home/u/app", ""), l.line}); !ok || got != want {
			t.Errorf("%s: %+v %v, want %+v", dest, got, ok, want)
		}
	}
	for _, dest := range []string{"", "#setup", "https://example.com/a.go", "mailto:me@example.com", "javascript:alert(1)", "//host/a.go", "file://host/a.go", "vscode://file/a.go:3"} {
		if l, ok := parseFileLink(dest); ok {
			t.Errorf("%q is taken as the file %+v", dest, l)
		}
	}
}

func TestFileCode(t *testing.T) {
	for _, code := range []string{"src/app.go", "app.go:12", "src/app.go:12:3", "/home/u/app/a.go", "~/a.md", "../a.ts", "docs/Makefile", "app/[id]/page.tsx", "/usr/bin/env:3", "線性/考試.pdf"} {
		dest, ok := fileCode(code)
		if !ok {
			t.Errorf("%q is no link", code)
			continue
		}
		if got, _ := parseFileLink(dest); got != splitLine(code) {
			t.Errorf("%q opens %+v", code, got)
		}
	}
	for _, code := range []string{"app.go", "fmt.Println", "and/or", "application/json", "/compact", "/api/v1/users", "/home/u/app", "src/", "github.com/o/r.go", "example.com:80", "10.0.0.1:80", "go test ./a.go", "src/.../a.go", "src/*.go", "v1/2.3", "key:12", ""} {
		if dest, ok := fileCode(code); ok {
			t.Errorf("%q links to %s", code, dest)
		}
	}
}

func openReply(t *testing.T, reply string, files map[string][]byte) (*harness, *gitPanel) {
	h := openThread(t, threadSnap{items: []any{state.TurnItem{ID: "i1", Type: "assistant_message", Text: reply}}})
	serveFiles(h, files)
	return h, h.a.getGitPanel(h.a.env(h.a.envID))
}

func TestAFileLinkOpensTheFileInThePanel(t *testing.T) {
	code := []byte(strings.Repeat("line\n", 200) + "the spot\n" + strings.Repeat("line\n", 50))
	h, gp := openReply(t, "[the code](/home/u/app/bifast.go:201)\n\n`docs/bag.md:3`\n\n[spec](docs/bag.md)\n\n[away](/etc/hosts)", map[string][]byte{
		"bifast.go": code, "docs/bag.md": []byte("# BAG\n\n[beside](other.md)\n"), "docs/other.md": []byte("Beside it"), "/etc/hosts": []byte("127.0.0.1 here"),
	})
	h.clickLink("the code")
	if !h.a.rightPanelOpen[h.a.gitPanelKey(h.a.env(h.a.envID))] || gp.viewIdx.Peek() != filesPane {
		t.Fatal("the panel does not show the files")
	}
	if gp.fileView.Path != "bifast.go" || gp.fileEditor.CursorPos().Line != 200 || gp.fileEditor.SelectedText() != "the spot" {
		t.Fatalf("%q at %v, selected %q", gp.fileView.Path, gp.fileEditor.CursorPos(), gp.fileEditor.SelectedText())
	}
	h.snapshot("file-link")
	h.clickLink("docs/bag.md:3")
	if gp.fileView.Path != "docs/bag.md" || gp.fileViewState() != "text" {
		t.Fatalf("%q as %s", gp.fileView.Path, gp.fileViewState())
	}
	h.click("Back to tree")
	h.clickLink("spec")
	if gp.fileViewState() != "markdown" {
		t.Fatalf("shows as %s", gp.fileViewState())
	}
	h.clickLink("beside") // a link in the file starts at its folder
	if gp.fileView.Path != "docs/other.md" {
		t.Fatalf("opened %q, %s", gp.fileView.Path, gp.fileView.Err)
	}
	h.clickLink("away")
	if gp.fileView.Path != "/etc/hosts" || gp.fileView.Contents != "127.0.0.1 here" {
		t.Fatalf("%+v", gp.fileView)
	}
	if got := h.tt.OpenedURLs(); len(got) != 0 {
		t.Fatalf("the browser opened %q", got)
	}
}

func TestASentFileOpensInThePanel(t *testing.T) {
	files := map[string][]byte{"spec v1.2.pdf": makeSamplePDF(), "trace.log": []byte("it broke"), "blob.bin": {1, 0, 2}, "long.txt": []byte("x" + strings.Repeat("é", maxTextBytes/2+10))}
	h := openThread(t, threadSnap{})
	t.Cleanup(h.a.pdfs.Unload)
	serveFiles(h, files)
	h.b.reply["assets.createUrl"] = func(p map[string]any) (any, error) {
		name, _ := asMap(p["resource"])["fileName"].(string) // none for the project's icon
		return map[string]any{"relativeUrl": "/api/assets/tok.sig/" + strings.ReplaceAll(name, " ", "%20")}, nil
	}
	var atts []any
	for _, name := range []string{"spec v1.2.pdf", "trace.log", "blob.bin", "long.txt"} {
		atts = append(atts, map[string]any{"type": "file", "id": "att-" + name, "name": name, "mimeType": mimeOf(name), "sizeBytes": len(files[name])})
	}
	h.thread("t1", threadSnap{items: []any{map[string]any{"id": "i1", "type": "user_message", "text": "Read these", "attachments": atts}}})
	gp := h.a.getGitPanel(h.a.env(h.a.envID))
	for name, state := range map[string]string{"trace.log": "text", "blob.bin": "card", "long.txt": "text", "spec v1.2.pdf": "pdf"} {
		h.click("Open " + name)
		if got := ui.Untrack(gp.fileViewState); got != state || gp.fileView.Path != name {
			t.Errorf("%s shows %q as %s %s", name, gp.fileView.Path, got, gp.fileView.Err)
		}
		if name == "long.txt" && (!gp.fileView.Truncated || !strings.HasSuffix(gp.fileView.Contents, "é")) {
			t.Error("the long file is not cut at a character")
		}
	}
	h.click("Open spec v1.2.pdf")
	h.snapshot("sent-pdf")
	h.click("Refresh")
	if got := ui.Untrack(gp.fileViewState); got != "pdf" {
		t.Errorf("after a refresh it shows as %s: %s", got, gp.fileView.Err)
	}
	for _, s := range h.b.sent {
		if s.tag == "projects.readFile" && slices.Contains([]any{"trace.log", "blob.bin", "long.txt"}, s.payload["relativePath"]) {
			t.Errorf("looked for %v in the workspace", s.payload["relativePath"])
		}
	}
}

// Other clients write a file into the text as a link to a record of the message.
func TestAContextLinkOpensItsFile(t *testing.T) {
	h := openThread(t, threadSnap{})
	t.Cleanup(h.a.pdfs.Unload)
	serveFiles(h, map[string][]byte{"docs/my plan.md": []byte("the plan"), "spec.pdf": makeSamplePDF()})
	workspace := h.b.reply["assets.createUrl"]
	h.b.reply["assets.createUrl"] = func(p map[string]any) (any, error) {
		if r := asMap(p["resource"]); r["_tag"] == "attachment" && r["attachmentId"] == "att-1" {
			return map[string]any{"relativeUrl": "/api/assets/tok.sig/spec.pdf"}, nil
		}
		return workspace(p)
	}
	h.thread("t1", threadSnap{items: []any{map[string]any{
		"id": "i1", "type": "user_message",
		"text":        "[the spec](t3-context://v1/file/file_8b47-ae40)\n\n[the plan](t3-context://v1/mention/m1)\n\n[lost](t3-context://v1/file/gone)",
		"attachments": []any{map[string]any{"type": "file", "id": "att-1", "name": "spec.pdf", "mimeType": "application/pdf", "sizeBytes": 1022}},
		"context": map[string]any{"version": 1, "records": []any{
			map[string]any{"version": 1, "contextId": "file_8b47-ae40", "label": "spec.pdf", "kind": "file", "attachmentId": "att-1", "name": "spec.pdf", "mimeType": "application/pdf", "sizeBytes": 1022},
			map[string]any{"version": 1, "contextId": "m1", "label": "my plan.md", "kind": "mention", "path": "docs/my plan.md"},
		}},
	}}})
	gp := h.a.getGitPanel(h.a.env(h.a.envID))
	h.clickLink("lost")
	if gp.fileView.Path != "" {
		t.Fatalf("a link without a record opened %q", gp.fileView.Path)
	}
	h.clickLink("the spec")
	if got := ui.Untrack(gp.fileViewState); got != "pdf" || gp.fileView.attached.ID != "att-1" {
		t.Fatalf("shows %q as %s %s", gp.fileView.Path, got, gp.fileView.Err)
	}
	h.clickLink("the plan")
	if gp.fileView.Path != "docs/my plan.md" || gp.fileView.Contents != "the plan" {
		t.Fatalf("%+v", gp.fileView)
	}
}
