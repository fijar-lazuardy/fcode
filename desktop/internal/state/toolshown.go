package state

import (
	"bytes"
	"cmp"
	"encoding/json"
	"strings"
)

// ToolShown is what a finished tool call put in front of the user, which shows
// in place of the call: a page (html_render) or a message (send_to_user).
type ToolShown struct {
	AttachmentID, Title string // a page
	Message             string
}

// shownByTool reads the compact result the server streams for these tools
// (packages/shared/src/toolOutput.ts). OpenCode reports a script's nested
// calls as one "execute".
func shownByTool(raw json.RawMessage) ToolShown {
	// Most calls show nothing; the names spare decoding them.
	if !bytes.Contains(raw, []byte(`"htmlRender"`)) && !bytes.Contains(raw, []byte(`"sentMessage"`)) {
		return ToolShown{}
	}
	var item struct {
		ToolName string `json:"toolName"`
		Output   struct {
			IsError    bool   `json:"isError"`
			Message    string `json:"sentMessage"`
			HTMLRender struct {
				AttachmentID string `json:"attachmentId"`
				Title        string `json:"title"`
			} `json:"htmlRender"`
		} `json:"output"`
	}
	if json.Unmarshal(raw, &item) != nil || item.Output.IsError {
		return ToolShown{}
	}
	from := func(tool string) bool { return item.ToolName == "execute" || strings.HasSuffix(item.ToolName, tool) }
	switch page := item.Output.HTMLRender; {
	case page.AttachmentID != "" && from("html_render"):
		return ToolShown{AttachmentID: page.AttachmentID, Title: cmp.Or(strings.TrimSpace(page.Title), "Page")}
	case strings.TrimSpace(item.Output.Message) != "" && from("send_to_user"):
		return ToolShown{Message: item.Output.Message}
	}
	return ToolShown{}
}
