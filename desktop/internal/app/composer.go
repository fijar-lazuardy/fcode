package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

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

// maxReasons is how many files left out are named with the reason; the rest are counted.
const maxReasons = 3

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

// attach adds the images pick returns to a draft, leaving out what is not one.
func (a *App) attach(key string, pick func() ([]string, error)) {
	later(a, func(context.Context) ([]attachment, error) {
		paths, err := pick()
		if err != nil {
			return nil, err
		}
		var out []attachment
		var bad []string
		for _, p := range paths {
			at, err := loadImage(p)
			if err != nil {
				bad = append(bad, err.Error())
				continue
			}
			out = append(out, at)
		}
		if more := len(bad) - maxReasons; more > 0 {
			bad = append(bad[:maxReasons], fmt.Sprintf("and %d more", more))
		}
		if len(bad) > 0 {
			err = errors.New(strings.Join(bad, "; "))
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

// composer is where the user writes. Its text area is made once per page, so
// it keeps the focus, the caret and what an input method composes while the
// thread changes around it.
func (a *App) composer(e *Env) {
	key := a.draftKey(e)
	draft := a.draft(key)
	inThread := a.page == pageThread
	ready := live(a, func() bool { return e.conn.Kind == session.Ready })
	sending := live(a, func() bool { return a.sending })
	// activeRun is the id of the running turn, "" while there is none.
	activeRun := live(a, func() string {
		if th := a.loaded(e); th != nil {
			if run := th.ActiveRun(); run != nil {
				return run.ID
			}
		}
		return ""
	})
	written := func() bool { return strings.TrimSpace(draft.Get()) != "" }
	quoted := live(a, func() bool { return len(a.quotes[key]) > 0 })
	canSend := func() bool { return ready() && !sending() && (written() || quoted()) }
	// away leaves the message's thread to run and shows an empty new thread.
	submit := func(away bool) {
		if !canSend() {
			return
		}
		text := strings.TrimSpace(draft.Peek())
		draft.Set("")
		a.send(e, text, activeRun() != "", away)
	}
	placeholder := live(a, func() string {
		th := a.loaded(e)
		if th != nil && th.ActiveRun() != nil {
			return "Queue a follow-up for after this turn"
		}
		if modes, _, ok := a.currentModes(e, th); ok && modes.InteractionMode == state.PlanMode {
			if th != nil {
				if _, open := th.OpenPlan(); open {
					return "Say what to change in the plan"
				}
			}
			return "Describe what to plan"
		}
		return "Ask anything"
	})

	ui.Column().Style(style.Gap(8), style.Padding(4, 0, 16, 0)).Children(func() {
		a.sendError()
		if !inThread {
			ui.Row().Style(style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() { a.workspacePicker(e) })
		}
		note := live(a, func() string { return a.modeNote(e) })
		ui.Show(func() bool { return note() != "" }, func() {
			ui.Text(note).Style(style.FontSize(12), style.TextColor(style.Palette.Warning))
		})
		filesOver := ui.NewSignal(false)
		box := card().Style(style.Gap(10), style.Padding(12, 10, 8, 14), style.Radius(16), style.BorderColor(func() style.Color {
			if filesOver.Get() {
				return style.Palette.Accent
			}
			return pal.input
		}))
		if a.opts.PickImages != nil {
			box.OnFileDragOver(filesOver.Set).OnFileDrop(func(files []string) {
				a.attach(key, func() ([]string, error) { return files, nil })
			})
		}
		box.Children(func() {
			a.draftQuotes(key)
			chips := live(a, func() []chip {
				var chips []chip
				for _, at := range a.attachments[key] {
					chips = append(chips, chip{at.id, at.name})
				}
				return chips
			})
			ui.Show(func() bool { return len(chips()) > 0 }, func() {
				ui.Row().Style(style.Wrap(true), style.Gap(6)).Children(func() {
					ui.For(chips, func(c chip) int { return c.id }, func(c chip) { a.attachmentChip(key, c) })
				})
			})
			var area *ui.TextAreaElement
			a.codeFrame(draft, func() *ui.TextAreaElement {
				area = ui.TextAreaBase(draft)
				area.Placeholder(placeholder).Lines(2, 10).
					OnChange(a.autosaveDrafts).
					OnPaste(func(string) bool {
						defer a.changed()
						return a.pasteImage(key)
					}).
					OnTextKey(func(k ui.TextKey) bool {
						took := a.mentionKey(e, key, area, k)
						if !took {
							took = editMarkdown(area, draft.Peek(), k)
						}
						if !took && k.Key == ui.KeyEnter {
							switch {
							case k.Mods == 0:
								submit(false)
								took = true
							case k.Mods == ui.Cmd|ui.Alt, k.Mods == ui.Cmd && !inThread:
								submit(true)
								took = true
							}
						}
						if took {
							a.changed()
						}
						return took
					}).
					Label("Message").AutoFocus().Ref(&a.refs.composer)
				return area
			})
			a.refs.message = area
			a.mentionMenu(e, key, area)

			preview := live(a, func() bool { return a.showPreview })
			ui.Show(func() bool { return preview() && written() }, func() { a.draftPreview(draft) })
			ui.Row().Style(style.Wrap(true), style.GapX(6), style.GapY(4), style.Align(style.Center)).Children(func() {
				if a.opts.PickImages != nil {
					iconButton(iconPaperclip, "Attach images").OnClick(a.do(func() { a.attach(key, a.opts.PickImages) }))
				}
				a.stashButton(key)
				toggleIconButton(iconEye, "Toggle Markdown preview", preview).
					OnClick(a.do(func() { a.showPreview = !a.showPreview }))
				a.permissionButton(e)
				a.planToggle(e)
				ui.Row().Style(style.Gap(6), style.Grow(1), style.Justify(style.End), style.Align(style.Center)).Children(func() {
					a.modelButton(e)
					ui.DynamicOn(activeRun, func(runID string) {
						if runID == "" {
							roundButton(iconArrowUp, "Send", canSend, sending).
								OnClick(a.do(func() { submit(false) })).
								ContextMenu(func(m *ui.Menu) {
									m.Item(awayLabel(inThread)).Disabled(!canSend()).OnClick(a.do(func() { submit(true) }))
								})
							return
						}
						stopping := live(a, func() bool { return a.stopping[runID] })
						roundButton(iconStop, "Stop", func() bool { return ready() && !stopping() }, stopping).
							OnClick(a.do(func() { a.stop(e, a.threadID, runID) }))
					})
				})
			})
		})
	})
}

// awayLabel names sending without following the thread.
func awayLabel(inThread bool) string {
	if inThread {
		return "Send and Start New Thread"
	}
	return "Start in Background"
}

func (a *App) sendError() {
	sendErr := live(a, func() string { return a.sendErr })
	ui.Show(func() bool { return sendErr() != "" }, func() {
		ui.Text(sendErr).Style(style.TextColor(style.Palette.Danger))
	})
}

// chip is an attached image as the composer lists it.
type chip struct {
	id   int
	name string
}

func (a *App) attachmentChip(key string, c chip) {
	thumb := live(a, func() ui.ImageSource {
		for _, at := range a.attachments[key] {
			if at.id == c.id {
				return at.thumb
			}
		}
		return nil
	})
	ui.Row().Style(style.Gap(6), style.Align(style.Center), style.Padding(4, 8, 4, 4), style.Radius(8), style.Background(style.Palette.SurfaceHover)).Children(func() {
		ui.Show(func() bool { return thumb() != nil }, func() {
			ui.Image(thumb).Fit(ui.Cover).Style(style.Width(28), style.Height(28), style.Radius(6), style.Overflow(style.Clip))
		}, func() {
			ui.Icon(iconImage).Style(style.FontSize(14), style.TextColor(style.Palette.TextMuted))
		})
		ui.Text(c.name).Style(style.SingleLine(true), style.MaxWidth(180))
		iconButton(iconX, "Remove "+c.name).OnClick(a.do(func() { a.dropSent(key, []attachment{{id: c.id}}) }))
	})
}

// putBack gives the composer a text the server did not take, ready to go on
// writing if it is on screen.
func (a *App) putBack(key, text string) {
	a.draft(key).Set(text)
	e := a.env(a.envID)
	if e == nil || (a.page != pageThread && a.page != pageNewThread) || a.draftKey(e) != key || a.refs.message == nil {
		return
	}
	end := utf8.RuneCountInString(text)
	a.refs.message.SetTextSelection(end, end)
	a.refs.composer.Focus()
}

// pasteImage attaches an image from the clipboard, returning whether it took
// the paste (so text is not inserted).
func (a *App) pasteImage(key string) bool {
	data := ui.Current().Clipboard().Data(transfer.PNG)
	if !slices.Contains(data.Formats(), transfer.PNG) {
		return false // Data falls back to the text when there is no image
	}
	for _, item := range data.Items() {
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
func (a *App) draftPreview(draft *ui.Signal[string]) {
	ui.Column().Style(style.Gap(6), style.Padding(8, 2, 2, 2), style.Margin(2, 0, 0, 0), style.BorderColor(style.Palette.Border), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		sectionLabel("Preview")
		markdown.View(draft, &a.md)
	})
}

// reconcileComposer drops what the server has caught up with, and closes the
// menus that no longer apply.
func (a *App) reconcileComposer() {
	e := a.env(a.envID)
	if e == nil || (a.page != pageThread && a.page != pageNewThread) {
		return
	}
	e.lock()
	defer e.unlock()
	key, th := a.draftKey(e), a.loaded(e)
	if th != nil {
		if a.modelCaughtUp(key, th) {
			delete(a.models, key)
		}
		if a.modeChanges[key] != nil && !a.changingMode(e, th) {
			delete(a.modeChanges, key)
		}
		a.rescueQueueEdit(key, th.QueuedMessages())
	}
	if !a.modesOffered(e) {
		a.permissions.Set(false)
	}
	if m := &a.mention; m.index >= len(a.menuItems(e)) {
		m.index = 0
	}
	a.mention.open.Set(a.mentionVisible(e))
}
