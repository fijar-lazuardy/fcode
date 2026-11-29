package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/egoist/mygo/ui"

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
func (a *App) messageImage(c *ui.Context, e *Env, at chatAttachment) {
	t := c.Theme()
	st := a.chatImage(e, at)
	if st.src != nil {
		w, h := imageSize(st.src, 360, 320)
		ui.Image(c, st.src).Size(w, h).Radius(10).Clip()
		return
	}
	box := ui.Row(c).Width(200).Height(120).Radius(10).Background(t.SurfaceHover).Border(1, t.Border).Center().Gap(6)
	box.Children(func() {
		if st.err != nil {
			ui.Icon(c, iconImage).FontSize(16).TextColor(t.TextMuted)
			ui.Text(c, "Image unavailable").FontSize(12).TextColor(t.TextMuted)
			return
		}
		ui.Spinner(c)
	})
}

// makeImageAttachment builds a draft attachment from image bytes, decoding a
// thumbnail for the composer preview.
func makeImageAttachment(name, mime string, data []byte) attachment {
	at := attachment{
		name:     name,
		mimeType: mime,
		size:     len(data),
		dataURL:  "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data),
	}
	if src, err := ui.DecodeImage(data); err == nil {
		at.thumb = src
	}
	return at
}
