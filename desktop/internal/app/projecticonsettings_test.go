package app

import (
	"reflect"
	"testing"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

func TestProjectIcon(t *testing.T) {
	h := projectHarness(t, settingsNow, toolsCapable)
	h.b.reply["projects.searchEntries"] = func(map[string]any) (any, error) {
		return jsonMap{"entries": []any{jsonMap{"path": "assets/logo.png", "kind": "file"}}, "truncated": false}, nil
	}
	sent := func(icon, favicon any) {
		t.Helper()
		m := h.b.last("projects.mutate")
		if m["type"] != "project.update" || !reflect.DeepEqual(m["projectIcon"], icon) || !reflect.DeepEqual(m["faviconPath"], favicon) {
			t.Fatalf("sent %v", m)
		}
	}
	h.clickSegment("Project icon", "Emoji")
	h.writeField("Emoji to show", "🚀")
	h.click("Use emoji")
	sent(map[string]any{"kind": "emoji", "emoji": "🚀"}, nil)

	h.clickSegment("Project icon", "Letters")
	h.writeField("Letters to show", "a b")
	h.click("Use letters")
	h.shows("Enter letters or digits, without spaces.")
	h.writeField("Letters to show", "Ap")
	h.click("Color teal")
	h.snapshot("project-settings-icon-letters")
	h.click("Use letters")
	sent(map[string]any{"kind": "monogram", "text": "Ap", "color": "teal"}, nil)

	h.clickSegment("Project icon", "Image")
	h.snapshot("project-settings-icon-image")
	m := h.b.last("projects.searchEntries")
	if m["imageOnly"] != true || m["cwd"] != project.WorkspaceRoot {
		t.Fatalf("searched %v", m)
	}
	h.click("Use assets/logo.png")
	sent(nil, "assets/logo.png")

	// Back to what the server finds itself.
	picked := project
	picked.Icon = &state.ProjectIcon{Kind: "emoji", Emoji: "🚀"}
	h.shell([]state.Project{picked}, nil, 2)
	h.clickSegment("Project icon", "Automatic")
	sent(nil, nil)
}

func TestAnIconOfAnUnknownKindCanBeReset(t *testing.T) {
	h := projectHarness(t, settingsNow, toolsCapable)
	picked := project
	picked.Icon = &state.ProjectIcon{Kind: "lucide"}
	h.shell([]state.Project{picked}, nil, 2)
	h.click("Use the automatic icon")
	m := h.b.last("projects.mutate")
	if m["type"] != "project.update" || m["projectIcon"] != nil || m["faviconPath"] != nil {
		t.Fatalf("sent %v", m)
	}
}
