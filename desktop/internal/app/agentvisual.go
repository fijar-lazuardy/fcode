package app

import (
	"context"
	"encoding/json"
	"strings"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// toolShown is what a finished tool call put in front of the user, which shows
// in place of the call: a page (html_render) or a message (send_to_user).
type toolShown struct {
	attachmentID, title string // a page
	message             string
}

// shownByTool reads the compact result the server streams for these tools
// (packages/shared/src/toolOutput.ts). OpenCode reports a script's nested
// calls as one "execute".
func shownByTool(it state.TurnItem) toolShown {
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
	if it.Type != "dynamic_tool" || it.Status != "completed" || json.Unmarshal(it.Raw, &item) != nil || item.Output.IsError {
		return toolShown{}
	}
	from := func(tool string) bool { return item.ToolName == "execute" || strings.HasSuffix(item.ToolName, tool) }
	switch page := item.Output.HTMLRender; {
	case page.AttachmentID != "" && from("html_render"):
		return toolShown{attachmentID: page.AttachmentID, title: firstNonEmpty(strings.TrimSpace(page.Title), "Page")}
	case strings.TrimSpace(item.Output.Message) != "" && from("send_to_user"):
		return toolShown{message: item.Output.Message}
	}
	return toolShown{}
}

func (a *App) toolItem(e *Env, typ string, item *ui.Memo[state.TurnItem]) {
	ui.DynamicOn(ui.NewMemo(func() toolShown { return shownByTool(item.Get()) }).Get, func(t toolShown) {
		switch {
		case t.attachmentID != "":
			a.pageCard(e, t)
		case t.message != "":
			markdown.View(func() string { return t.message }, &a.md)
		default:
			a.workItem(e, typ, item)
		}
	})
}

// pageCard stands for a page the agent made, which the browser shows.
func (a *App) pageCard(e *Env, t toolShown) {
	key := e.ID() + "/" + t.attachmentID
	open := a.do(func() { a.openPage(e, key, t) })
	card().Children(func() {
		ui.Row().Style(s.Gap(12), s.Padding(12, 14), s.Align(s.Center)).Children(func() {
			ui.Icon(iconTrendingUp).Style(s.FontSize(18), s.TextColor(s.Palette.Accent), s.Shrink(0))
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Text(t.title).Selectable().Style(s.FontWeight(600), s.MaxLines(2))
				ui.Text("Made by the agent. Opens in your browser.").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			})
			ui.Button("Open").Label("Open " + t.title).Disabled(live(a, func() bool { return a.pagesOpening[key] })).OnClick(open)
		})
	})
}

// openPage has the browser show a page through a signed URL, which works for
// that page alone and for an hour. The server keeps the page from the app's
// data, and the page follows the browser's light or dark setting.
func (a *App) openPage(e *Env, key string, t toolShown) {
	if a.pagesOpening[key] {
		return
	}
	a.pagesOpening[key] = true
	later(a, func(ctx context.Context) (string, error) {
		return assetURL(ctx, e, map[string]any{
			"_tag": "attachment", "attachmentId": t.attachmentID,
			"fileName": pageFileName(t.title), "mimeType": "text/html", "disposition": "inline",
		})
	}, func(url string, err error) {
		delete(a.pagesOpening, key)
		if err != nil {
			a.toast = "Could not open the page: " + friendly(err)
			return
		}
		a.refs.window.OpenURL(url)
	})
}

// pageFileName is what the browser would save a page as.
func pageFileName(title string) string {
	name := strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`\/:*?"<>|`, r) {
			return ' '
		}
		return r
	}, title)), " ")
	if r := []rune(name); len(r) > 60 {
		name = strings.TrimSpace(string(r[:60]))
	}
	return firstNonEmpty(name, "Page") + ".html"
}
