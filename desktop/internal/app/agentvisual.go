package app

import (
	"context"
	"strings"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

func (a *App) toolItem(e *Env, typ string, item *ui.Memo[state.TurnItem]) {
	ui.DynamicOn(func() state.ToolShown { return item.Get().Shown }, func(t state.ToolShown) {
		switch {
		case t.AttachmentID != "":
			a.pageCard(e, t)
		case t.Message != "":
			markdown.View(func() string { return t.Message }, &a.md)
		default:
			a.workItem(e, typ, item)
		}
	})
}

// pageCard stands for a page the agent made, which the browser shows.
func (a *App) pageCard(e *Env, t state.ToolShown) {
	key := e.ID() + "/" + t.AttachmentID
	open := a.do(func() { a.openPage(e, key, t) })
	card().Children(func() {
		ui.Row().Style(s.Gap(12), s.Padding(12, 14), s.Align(s.Center)).Children(func() {
			ui.Icon(iconTrendingUp).Style(s.FontSize(18), s.TextColor(s.Palette.Accent), s.Shrink(0))
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Text(t.Title).Selectable().Style(s.FontWeight(600), s.MaxLines(2))
				ui.Text("Made by the agent. Opens in your browser.").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			})
			ui.Button("Open").Label("Open " + t.Title).Disabled(live(a, func() bool { return a.pagesOpening[key] })).OnClick(open)
		})
	})
}

// openPage has the browser show a page through a signed URL, which works for
// that page alone and for an hour. The server keeps the page from the app's
// data, and the page follows the browser's light or dark setting.
func (a *App) openPage(e *Env, key string, t state.ToolShown) {
	if a.pagesOpening[key] {
		return
	}
	a.pagesOpening[key] = true
	later(a, func(ctx context.Context) (string, error) {
		return assetURL(ctx, e, map[string]any{
			"_tag": "attachment", "attachmentId": t.AttachmentID,
			"fileName": pageFileName(t.Title), "mimeType": "text/html", "disposition": "inline",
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
