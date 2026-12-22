package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// attachment is an image waiting to go with a draft.
type attachment struct {
	id       int
	file     string // its name in the drafts folder
	name     string
	mimeType string
	data     []byte
	thumb    ui.ImageSource // decoded preview, nil if it could not be decoded
}

// The server takes these images, up to 10 MB each
// (packages/contracts/src/chatAttachment.ts).
var imageTypes = map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp"}

const maxImageBytes = 10 << 20

var ImageExtensions = []string{"png", "jpg", "jpeg", "gif", "webp"}

func loadImage(path string) (attachment, error) {
	name := filepath.Base(path)
	mime, ok := imageTypes[strings.ToLower(filepath.Ext(path))]
	if !ok {
		return attachment{}, fmt.Errorf("%s is not a PNG, JPEG, GIF or WebP image", name)
	}
	info, err := os.Stat(path)
	if err != nil {
		return attachment{}, err
	}
	if info.Size() > maxImageBytes {
		return attachment{}, fmt.Errorf("%s is over 10 MB", name)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return attachment{}, err
	}
	return makeImageAttachment(name, mime, data), nil
}

func (a *App) attach(key string) {
	if a.opts.PickImages == nil {
		return
	}
	later(a, func(context.Context) ([]attachment, error) {
		paths, err := a.opts.PickImages()
		var out []attachment
		for _, p := range paths {
			if err != nil {
				break
			}
			var at attachment
			if at, err = loadImage(p); err == nil {
				out = append(out, at)
			}
		}
		return out, err
	}, func(got []attachment, err error) {
		for _, at := range got {
			a.nextAttachment++
			at.id = a.nextAttachment
			a.attachments[key] = append(a.attachments[key], at)
		}
		if err != nil {
			a.sendErr = "Not attached: " + err.Error()
		}
	})
}

// dropSent removes the attachments a message took, keeping any added since.
func (a *App) dropSent(key string, sent []attachment) {
	a.attachments[key] = slices.DeleteFunc(a.attachments[key], func(at attachment) bool {
		return slices.ContainsFunc(sent, func(s attachment) bool { return s.id == at.id })
	})
	if len(a.attachments[key]) == 0 {
		delete(a.attachments, key)
	}
}

// persistAttachments uploads images for a message, which then refers to them.
func persistAttachments(ctx context.Context, e *Env, threadID, messageID string, atts []attachment) ([]json.RawMessage, error) {
	if len(atts) == 0 {
		return []json.RawMessage{}, nil
	}
	uploads := make([]map[string]any, len(atts))
	for i, at := range atts {
		uploads[i] = map[string]any{"type": "image", "name": at.name, "mimeType": at.mimeType, "sizeBytes": len(at.data),
			"dataUrl": "data:" + at.mimeType + ";base64," + base64.StdEncoding.EncodeToString(at.data)}
	}
	raw, err := e.backend.Call(ctx, "assets.persistChatAttachments", map[string]any{"threadId": threadID, "messageId": messageID, "attachments": uploads})
	if err != nil {
		return nil, err
	}
	var res struct {
		Attachments []json.RawMessage `json:"attachments"`
	}
	if err := json.Unmarshal(raw, &res); err != nil || len(res.Attachments) != len(atts) {
		return nil, fmt.Errorf("unexpected attachment reply %.80s", raw)
	}
	return res.Attachments, nil
}

// composer is called with e.mu held.
func (a *App) composer(c *ui.Context, e *Env, th *state.Thread) {
	t := c.Theme()
	key := a.draftKey(e)
	draft := a.drafts[key]
	var active *state.Run
	if th != nil {
		active = th.ActiveRun()
	}
	ready := e.conn.Kind == session.Ready
	canSend := ready && !a.sending && strings.TrimSpace(draft) != ""
	cwd := a.composerCwd(e, th)
	curModel, _ := a.currentModel(e, th)
	submit := func(text string) {
		draft, a.drafts[key] = "", ""
		a.send(e, text, active != nil)
	}
	var ta ui.Element
	ui.Column(c).Gap(8).Padding(4, 0, 16, 0).Children(func() {
		if a.sendErr != "" {
			ui.Text(c, a.sendErr).Wrap().TextColor(t.Danger)
		}
		if a.page == pageNewThread {
			ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() { a.workspacePicker(c, e) })
		}
		a.modeNote(c, e, th)
		card(c).Gap(10).Padding(12, 10, 8, 14).Radius(16).BorderColor(pal(c).input).Children(func() {
			if atts := a.attachments[key]; len(atts) > 0 {
				ui.Row(c).Wrap().Gap(6).Children(func() {
					for _, at := range atts {
						a.attachmentChip(c, key, at)
					}
				})
			}
			placeholder := "Ask anything"
			if modes, _, ok := a.currentModes(e, th); ok && modes.InteractionMode == state.PlanMode {
				placeholder = "Describe what to plan"
				if th != nil {
					if _, open := th.OpenPlan(); open {
						placeholder = "Say what to change in the plan"
					}
				}
			}
			if active != nil {
				placeholder = "Queue a follow-up for after this turn"
			}
			ta = ui.TextAreaBase(c.Key(key), &draft).Placeholder(placeholder).Label("Message").Lines(2, 10).AutoFocus().Bind(&a.composerFocus).
				OnPaste(func(string) bool { return a.pasteImage(c, key) }).
				OnTextKey(func(k ui.TextKey) bool {
					if a.mentionKey(k) {
						return true
					}
					if k.Key != ui.KeyEnter || k.Mods != 0 {
						return false
					}
					if text := strings.TrimSpace(k.Text()); text != "" && ready && !a.sending {
						k.SetText("")
						submit(text)
					}
					return true
				})
			if a.showPreview && strings.TrimSpace(draft) != "" {
				a.draftPreview(c, draft)
			}
			ui.Row(c).Wrap().GapX(6).GapY(4).AlignItems(ui.Center).Children(func() {
				if a.opts.PickImages != nil && iconButton(c, iconPaperclip, "Attach images").Clicked() {
					a.attach(key)
				}
				if toggleIconButton(c, iconEye, "Toggle Markdown preview", a.showPreview).Clicked() {
					a.showPreview = !a.showPreview
				}
				a.permissionButton(c, e, th)
				a.planToggle(c, e, th)
				ui.Row(c).Gap(6).Grow(1).Justify(ui.End).AlignItems(ui.Center).Children(func() {
					a.modelButton(c, e, th)
					switch {
					case active != nil:
						stopping := a.stopping[active.ID]
						if roundButton(c, iconStop, "Stop", ready && !stopping, stopping).Clicked() {
							a.stop(e, a.threadID, active.ID)
						}
					default:
						if roundButton(c, iconArrowUp, "Send", canSend, a.sending).Clicked() {
							submit(strings.TrimSpace(draft))
						}
					}
				})
			})
		})
		a.mentionMenu(c, e, ta, key, cwd, curModel.InstanceID, &draft)
	})
	if a.drafts[key] != "" || draft != "" {
		a.drafts[key] = draft
	}
}

func (a *App) attachmentChip(c *ui.Context, key string, at attachment) {
	t := c.Theme()
	ui.Row(c.Key(fmt.Sprint("att-", at.id))).Gap(6).AlignItems(ui.Center).Padding(4, 8, 4, 4).Radius(8).Background(t.SurfaceHover).Children(func() {
		if at.thumb != nil {
			ui.Image(c, at.thumb).Size(28, 28).Fit(ui.Cover).Radius(6).Clip()
		} else {
			ui.Icon(c, iconImage).FontSize(14).TextColor(t.TextMuted)
		}
		ui.Text(c, at.name).SingleLine().MaxWidth(180)
		if iconButton(c, iconX, "Remove "+at.name).Clicked() {
			a.dropSent(key, []attachment{at})
		}
	})
}

// pasteImage attaches an image from the clipboard, returning whether it took
// the paste (so text is not inserted). It runs between frames on the main
// thread, as OnPaste requires.
func (a *App) pasteImage(c *ui.Context, key string) bool {
	items := c.Services().ReadClipboardData(transfer.PNG).Items()
	if len(items) == 0 {
		return false
	}
	for _, item := range items {
		b, err := item.Read(transfer.PNG)
		if err != nil || len(b) == 0 {
			continue
		}
		if len(b) > maxImageBytes {
			a.sendErr = "Not attached: pasted image is over 10 MB"
			continue
		}
		a.nextAttachment++
		at := makeImageAttachment(fmt.Sprintf("pasted-%d.png", a.nextAttachment), "image/png", b)
		at.id = a.nextAttachment
		a.attachments[key] = append(a.attachments[key], at)
	}
	return true
}

// draftPreview renders the draft as Markdown below the input, so code fences
// and other formatting show the way they will once sent.
func (a *App) draftPreview(c *ui.Context, draft string) {
	t := c.Theme()
	ui.Column(c).Gap(6).Padding(8, 2, 2, 2).Margin(2, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(t.Border).Children(func() {
		sectionLabel(c, "Preview")
		markdown.View(c, draft, &a.md)
	})
}

// toggleIconButton is a quiet icon button that stays lit while active.
func toggleIconButton(c *ui.Context, icon *ui.SVG, label string, active bool) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c).Label(label).Tooltip(label).Padding(6).Radius(8)
	fg := t.TextMuted
	switch {
	case active:
		b.Background(t.SurfacePressed)
		fg = t.Text
	case b.Hovered():
		b.Background(t.SurfacePressed)
	}
	b.Children(func() { ui.Icon(c, icon).FontSize(16).TextColor(fg) })
	return b
}

// iconButton is a quiet square button showing only an icon.
func iconButton(c *ui.Context, icon *ui.SVG, label string) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c).Label(label).Tooltip(label).Padding(6).Radius(8)
	if b.Hovered() {
		b.Background(t.SurfacePressed)
	}
	b.Children(func() { ui.Icon(c, icon).FontSize(16).TextColor(t.TextMuted) })
	return b
}

// roundButton is the composer's send or stop button.
func roundButton(c *ui.Context, icon *ui.SVG, label string, enabled, busy bool) ui.Element {
	t := c.Theme()
	bg, fg := t.SurfacePressed, t.TextMuted
	if enabled {
		bg, fg = t.Text, t.Background
	}
	b := ui.ButtonBase(c).Label(label).Tooltip(label).Size(32, 32).Radius(999).Center().Disabled(!enabled).Background(bg)
	b.Children(func() {
		if busy {
			ui.Spinner(c)
			return
		}
		ui.Icon(c, icon).FontSize(16).TextColor(fg)
	})
	return b
}
