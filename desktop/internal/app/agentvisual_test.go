package app

import (
	"errors"
	"slices"
	"testing"
)

func toolItem(id, tool, status string, output map[string]any) map[string]any {
	return map[string]any{"id": id, "type": "dynamic_tool", "threadId": "t1", "status": status, "title": tool,
		"toolName": tool, "input": map[string]any{"title": "x"}, "output": output, "outputOmitted": true, "updatedAt": "2026-12-24T10:00:00.000Z"}
}

func TestAgentPageOpensInTheBrowser(t *testing.T) {
	h := openThread(t, threadSnap{items: []any{toolItem("i1", "mcp__t3-code__html_render", "completed", map[string]any{
		"htmlRender": map[string]any{"attachmentId": "att-1", "title": "Build times: before/after", "height": 420}})}})
	h.shows("Build times: before/after", "Opens in your browser.")
	h.hides("Tool: ")
	h.snapshot("agent-page")
	h.b.reply["assets.createUrl"] = func(map[string]any) (any, error) { return nil, errors.New("gone") }
	h.stale = true // a new view does not have the toast
	h.click("Open Build times: before/after")
	h.shows("Could not open the page")

	h.b.reply["assets.createUrl"] = func(map[string]any) (any, error) {
		return map[string]any{"relativeUrl": "/api/assets/tok.sig/x.html", "expiresAt": 1}, nil
	}
	h.click("Open Build times: before/after")
	if got := h.tt.OpenedURLs(); !slices.Equal(got, []string{"http://box:3773/api/assets/tok.sig/x.html"}) {
		t.Fatalf("opened %q", got)
	}
	res := asMap(h.b.last("assets.createUrl")["resource"])
	if res["_tag"] != "attachment" || res["attachmentId"] != "att-1" || res["disposition"] != "inline" ||
		res["mimeType"] != "text/html" || res["fileName"] != "Build times before after.html" {
		t.Fatalf("asked for %v", res)
	}
}

func TestSentMessageReadsAsTheAgentsWords(t *testing.T) {
	h := openThread(t, threadSnap{items: []any{toolItem("i1", "mcp__t3-code__send_to_user", "completed",
		map[string]any{"sentMessage": "Your screen is **locked** right now."})}})
	h.shows("Your screen is locked right now.")
	h.hides("Tool: ")
}

// A call that failed, still runs, or belongs to another tool stays a tool row.
func TestOtherToolCallsStayRows(t *testing.T) {
	page := map[string]any{"attachmentId": "att-1", "title": "Chart", "height": 420}
	for name, item := range map[string]map[string]any{
		"failed":     toolItem("i1", "mcp__t3-code__html_render", "completed", map[string]any{"isError": true, "htmlRender": page}),
		"running":    toolItem("i1", "mcp__t3-code__html_render", "running", map[string]any{"htmlRender": page}),
		"other tool": toolItem("i1", "mcp__other__draw", "completed", map[string]any{"htmlRender": page}),
	} {
		t.Run(name, func(t *testing.T) {
			h := openThread(t, threadSnap{items: []any{item}})
			h.shows("Tool: ")
			h.hides("Opens in your browser.")
		})
	}
}
