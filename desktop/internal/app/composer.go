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

	"github.com/egoist/mygo/style"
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
func (a *App) composer(e *Env, th *state.Thread) {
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
	ui.Column().Style(style.Gap(8), style.Padding(4, 0, 16, 0)).Children(func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if a.sendErr != "" {
			ui.Text(a.sendErr).Style(style.TextColor(style.Palette.Danger))
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if a.page == pageNewThread {
			ui.Row().Style(style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() { a.workspacePicker(e) })
		}
		a.modeNote(e, th)
		// TODO(mygo 1.0): .BorderColor(pal().input) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		card().Style(style.Gap(10), style.Padding(12, 10, 8, 14), style.Radius(16), style.BorderColor(pal().input)).Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if atts := a.attachments[key]; len(atts) > 0 {
				ui.Row().Style(style.Wrap(true), style.Gap(6)).Children(func() {
					for _, at := range atts {
						a.attachmentChip(key, at)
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
			// TODO(mygo 1.0): ui.TextAreaBase takes a signal in 1.0, not a pointer: keep draft in a *ui.Signal and pass it
			// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
			ta = ui.TextAreaBase(&draft).Placeholder(placeholder).Lines(2, 10).
				OnPaste(func(string) bool { return a.pasteImage(key) }).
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
				}).Key(key).Label("Message").AutoFocus().Bind(&a.composerFocus)

			if a.showPreview && strings.TrimSpace(draft) != "" {
				a.draftPreview(draft)
			}
			ui.Row().Style(style.Wrap(true), style.GapX(6), style.GapY(4), style.Align(style.Center)).Children(func() {
				// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
				if a.opts.PickImages != nil && iconButton(iconPaperclip, "Attach images").Clicked() {
					a.attach(key)
				}
				// TODO(mygo 1.0): this handler changes a.showPreview, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				toggleIconButton(iconEye, "Toggle Markdown preview", a.showPreview).OnClick(func() {
					a.showPreview = !a.showPreview
				})
				a.permissionButton(e, th)
				a.planToggle(e, th)
				ui.Row().Style(style.Gap(6), style.Grow(1), style.Justify(style.End), style.Align(style.Center)).Children(func() {
					a.modelButton(e, th)
					switch {
					case active != nil:
						stopping := a.stopping[active.ID]
						roundButton(iconStop, "Stop", ready && !stopping, stopping).OnClick(func() {
							a.stop(e, a.threadID, active.ID)
						})
					default:
						roundButton(iconArrowUp, "Send", canSend, a.sending).OnClick(func() {
							submit(strings.TrimSpace(draft))
						})
					}
				})
			})
		})
		a.mentionMenu(e, ta, key, cwd, curModel.InstanceID, &draft)
	})
	if a.drafts[key] != "" || draft != "" {
		a.drafts[key] = draft
	}
}

func (a *App) attachmentChip(key string, at attachment) {
	ui.Row().Key(fmt.Sprint("att-", at.id)).Style(style.Gap(6), style.Align(style.Center), style.Padding(4, 8, 4, 4), style.Radius(8), style.Background(style.Palette.SurfaceHover)).Children(func() {
		if at.thumb != nil {
			ui.Image(at.thumb).Fit(ui.Cover).Style(style.Width(28), style.Height(28), style.Radius(6), style.Overflow(style.Clip))
		} else {
			ui.Icon(iconImage).Style(style.FontSize(14), style.TextColor(style.Palette.TextMuted))
		}
		ui.Text(at.name).Style(style.SingleLine(true), style.MaxWidth(180))
		iconButton(iconX, "Remove "+at.name).OnClick(func() {
			a.dropSent(key, []attachment{at})
		})
	})
}

// pasteImage attaches an image from the clipboard, returning whether it took
// the paste (so text is not inserted). It runs between frames on the main
// thread, as OnPaste requires.
func (a *App) pasteImage(key string) bool {
	c := ui.Current()
	// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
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
func (a *App) draftPreview(draft string) {
	ui.Column().Style(style.Gap(6), style.Padding(8, 2, 2, 2), style.Margin(2, 0, 0, 0), style.BorderColor(style.Palette.Border), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		sectionLabel("Preview")
		markdown.View(draft, &a.md)
	})
}

// toggleIconButton is a quiet icon button that stays lit while active.
func toggleIconButton(icon *ui.SVG, label string, active bool) ui.Element {
	b := ui.ButtonBase().Label(label).Tooltip(label).Style(style.Padding(6), style.Radius(8))
	fg := style.Palette.TextMuted
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	switch {
	case active:
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(style.Palette.SurfacePressed)
		fg = style.Palette.Text
	case b.Hovered():
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(style.Palette.SurfacePressed)
	}
	b.Children(func() { ui.Icon(icon).Style(style.FontSize(16), style.TextColor(fg)) })
	return b
}

// iconButton is a quiet square button showing only an icon.
func iconButton(icon *ui.SVG, label string) ui.Element {
	b := ui.ButtonBase().Label(label).Tooltip(label).Style(style.Padding(6), style.Radius(8))
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if b.Hovered() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(style.Palette.SurfacePressed)
	}
	b.Children(func() { ui.Icon(icon).Style(style.FontSize(16), style.TextColor(style.Palette.TextMuted)) })
	return b
}

// roundButton is the composer's send or stop button.
func roundButton(icon *ui.SVG, label string, enabled, busy bool) ui.Element {
	bg, fg := style.Palette.SurfacePressed, style.Palette.TextMuted
	if enabled {
		bg, fg = style.Palette.Text, style.Palette.Background
	}
	b := ui.ButtonBase().Label(label).Tooltip(label).Style(style.Width(32), style.Height(32), style.Radius(999), style.Align(style.Center), style.Justify(style.Center), style.Background(bg)).Disabled(!enabled)
	b.Children(func() {
		if busy {
			ui.Spinner()
			return
		}
		ui.Icon(icon).Style(style.FontSize(16), style.TextColor(fg))
	})
	return b
}
