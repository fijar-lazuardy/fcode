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
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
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
func (a *App) composer(e *Env) {
	// PORT: composer waits for its port to MyGo 1.0.
}

func (a *App) attachmentChip(key string, at attachment) {
	// PORT: attachmentChip waits for its port to MyGo 1.0.
}

// pasteImage attaches an image from the clipboard, returning whether it took
// the paste (so text is not inserted). It runs between frames on the main
// thread, as OnPaste requires.
func (a *App) pasteImage(key string) bool {
	// PORT: pasteImage waits for its port to MyGo 1.0.
	var z0 bool
	return z0
}

// draftPreview renders the draft as Markdown below the input, so code fences
// and other formatting show the way they will once sent.
func (a *App) draftPreview(draft string) {
	ui.Column().Style(style.Gap(6), style.Padding(8, 2, 2, 2), style.Margin(2, 0, 0, 0), style.BorderColor(style.Palette.Border), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		sectionLabel("Preview")
		markdown.View(draft, &a.md)
	})
}
