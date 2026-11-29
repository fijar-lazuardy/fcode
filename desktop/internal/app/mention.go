package app

import (
	"crypto/rand"
	"encoding/hex"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// mention is a file reference waiting to go with a draft.
type mention struct {
	id   int
	path string // absolute path
}

// contextRecord returns the mention as a context record for the server.
func (m mention) contextRecord() map[string]any {
	return map[string]any{
		"version":   1,
		"contextId": randomContextID(),
		"label":     filepath.Base(m.path),
		"kind":      "mention",
		"path":      m.path,
	}
}

func randomContextID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// addMention opens a file picker and adds selected files as mentions.
func (a *App) addMention(key string) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title:    "Add file reference",
		Multiple: true,
	})
	if err != nil || len(paths) == 0 {
		return
	}
	for _, p := range paths {
		a.nextAttachment++
		a.mentions[key] = append(a.mentions[key], mention{id: a.nextAttachment, path: p})
	}
}

// dropMention removes a mention from the draft.
func (a *App) dropMention(key string, m mention) {
	a.mentions[key] = slices.DeleteFunc(a.mentions[key], func(x mention) bool {
		return x.id == m.id
	})
	if len(a.mentions[key]) == 0 {
		delete(a.mentions, key)
	}
}

// dropSentMentions removes the mentions a message took, keeping any added since.
func (a *App) dropSentMentions(key string, sent []mention) {
	a.mentions[key] = slices.DeleteFunc(a.mentions[key], func(m mention) bool {
		return slices.ContainsFunc(sent, func(s mention) bool { return s.id == m.id })
	})
	if len(a.mentions[key]) == 0 {
		delete(a.mentions, key)
	}
}

// mentionChip renders a file reference chip in the composer.
func (a *App) mentionChip(c *ui.Context, key string, m mention) {
	t := c.Theme()
	ui.Row(c.Key("mention-"+string(rune(m.id)))).Gap(6).AlignItems(ui.Center).Padding(4, 4, 4, 8).Radius(8).Background(t.SurfaceHover).Children(func() {
		ui.Icon(c, iconFile).FontSize(14).TextColor(t.TextMuted)
		ui.Text(c, filepath.Base(m.path)).NoWrap().Ellipsis("…").MaxWidth(180)
		if iconButton(c, iconX, "Remove "+filepath.Base(m.path)).Clicked() {
			a.dropMention(key, m)
		}
	})
}

// mentionContextRecords returns context records for all mentions on the draft.
func (a *App) mentionContextRecords(key string) []map[string]any {
	mentions := a.mentions[key]
	if len(mentions) == 0 {
		return nil
	}
	records := make([]map[string]any, len(mentions))
	for i, m := range mentions {
		records[i] = m.contextRecord()
	}
	return records
}
