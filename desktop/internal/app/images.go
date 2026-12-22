package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// imageState is a chat image the view asked for: decoded once, then cached.
type imageState struct {
	src     ui.ImageSource
	err     error
	loading bool
}

// chatAttachment is the server's view of a file sent with a message. Only the
// fields the desktop needs to show and fetch an image are kept.
type chatAttachment struct {
	Type     string `json:"type"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	MimeType string `json:"mimeType"`
}

func (at chatAttachment) isImage() bool {
	return at.Type == "image" || strings.HasPrefix(at.MimeType, "image/")
}

// messageImages pulls the image attachments off a sent message's raw item.
func messageImages(it state.TurnItem) []chatAttachment {
	var fields struct {
		Attachments []chatAttachment `json:"attachments"`
	}
	if json.Unmarshal(it.Raw, &fields) != nil {
		return nil
	}
	var images []chatAttachment
	for _, at := range fields.Attachments {
		if at.ID != "" && at.isImage() {
			images = append(images, at)
		}
	}
	return images
}

// chatImage returns the decoded image for a sent attachment, loading it from
// the server on first use. It returns the state so callers can show a spinner
// while loading or a fallback on error.
func (a *App) chatImage(e *Env, at chatAttachment) *imageState {
	key := e.ID() + "/" + at.ID
	st := a.images[key]
	if st != nil {
		return st
	}
	st = &imageState{loading: true}
	a.images[key] = st
	later(a, func(ctx context.Context) (ui.ImageSource, error) {
		return a.fetchImage(ctx, e, at)
	}, func(src ui.ImageSource, err error) {
		if cur := a.images[key]; cur != nil {
			cur.src, cur.err, cur.loading = src, err, false
		}
	})
	return st
}

// fetchImage mints a signed asset URL for an attachment and decodes its bytes.
func (a *App) fetchImage(ctx context.Context, e *Env, at chatAttachment) (ui.ImageSource, error) {
	if a.opts.HTTP == nil {
		return nil, fmt.Errorf("no HTTP client")
	}
	resource := map[string]any{
		"_tag": "attachment", "attachmentId": at.ID,
		"fileName": at.Name, "mimeType": at.MimeType, "disposition": "inline",
	}
	raw, err := e.backend.Call(ctx, "assets.createUrl", map[string]any{"resource": resource})
	if err != nil {
		return nil, err
	}
	var res struct {
		RelativeURL string `json:"relativeUrl"`
	}
	if err := json.Unmarshal(raw, &res); err != nil || res.RelativeURL == "" {
		return nil, fmt.Errorf("unexpected asset reply %.80s", raw)
	}
	url := strings.TrimSuffix(e.cred.HTTPBase, "/") + res.RelativeURL
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	// The URL is self-authorizing (a signed token), but the Bearer keeps it
	// working behind an authenticating proxy.
	req.Header.Set("Authorization", "Bearer "+e.cred.AccessToken)
	resp, err := a.opts.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("asset fetch: %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxImageBytes+1))
	if err != nil {
		return nil, err
	}
	return ui.DecodeImage(data)
}

// imageSize fits an image within max DIPs across and down, keeping its aspect.
func imageSize(src ui.ImageSource, maxW, maxH float32) (w, h float32) {
	w, h = ui.ImageSize(src)
	if w <= 0 || h <= 0 {
		return maxW, maxH
	}
	if s := maxW / w; s < 1 {
		w, h = w*s, h*s
	}
	if s := maxH / h; s < 1 {
		w, h = w*s, h*s
	}
	return w, h
}

// messageImage shows an image a user sent: the picture once it loads, a
// spinner while it is fetched, or a quiet note if it could not be shown.
func (a *App) messageImage(e *Env, at chatAttachment) {
	st := a.chatImage(e, at)
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if st.src != nil {
		w, h := imageSize(st.src, 360, 320)
		// TODO(mygo 1.0): .Size(w) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Image(st.src).Style(style.Width(w), style.Height(h), style.Radius(10), style.Overflow(style.Clip))
		return
	}
	box := ui.Row().Style(style.Width(200), style.Height(120), style.Radius(10), style.Background(style.Palette.SurfaceHover), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Align(style.Center), style.Justify(style.Center), style.Gap(6))
	box.Children(func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if st.err != nil {
			ui.Icon(iconImage).Style(style.FontSize(16), style.TextColor(style.Palette.TextMuted))
			ui.Text("Image unavailable").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			return
		}
		ui.Spinner()
	})
}

// makeImageAttachment builds a draft attachment from image bytes, decoding a
// thumbnail for the composer preview.
func makeImageAttachment(name, mime string, data []byte) attachment {
	at := attachment{file: session.NewID(), name: name, mimeType: mime, data: data}
	if src, err := ui.DecodeImage(data); err == nil {
		at.thumb = src
	}
	return at
}
