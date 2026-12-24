package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"net/http"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	_ "golang.org/x/image/webp" // DecodeImage; MyGo registers PNG, JPEG and GIF

	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// imageState is a chat image the view asked for: decoded once, then cached.
type imageState struct {
	src ui.ImageSource
	err error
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

// loadImage fetches a sent attachment once; the result stays in a.images.
func (a *App) loadImage(e *Env, at chatAttachment) {
	key := e.ID() + "/" + at.ID
	if a.images[key] != nil {
		return
	}
	st := &imageState{}
	a.images[key] = st
	later(a, func(ctx context.Context) (ui.ImageSource, error) {
		return a.fetchImage(ctx, e, at)
	}, func(src ui.ImageSource, err error) { st.src, st.err = src, err })
}

// fetchImage fetches an attachment and decodes its bytes.
func (a *App) fetchImage(ctx context.Context, e *Env, at chatAttachment) (ui.ImageSource, error) {
	data, err := a.fetchAsset(ctx, e, map[string]any{
		"_tag": "attachment", "attachmentId": at.ID,
		"fileName": at.Name, "mimeType": at.MimeType, "disposition": "inline",
	})
	if err != nil {
		return nil, err
	}
	return ui.DecodeImage(data)
}

// assetURL mints a signed URL for an AssetResource of the server.
func assetURL(ctx context.Context, e *Env, resource map[string]any) (string, error) {
	raw, err := e.backend.Call(ctx, "assets.createUrl", map[string]any{"resource": resource})
	if err != nil {
		return "", err
	}
	var res struct {
		RelativeURL string `json:"relativeUrl"`
	}
	if err := json.Unmarshal(raw, &res); err != nil || !strings.HasPrefix(res.RelativeURL, "/") {
		return "", fmt.Errorf("unexpected asset reply %.80s", raw)
	}
	return strings.TrimSuffix(e.cred.HTTPBase, "/") + res.RelativeURL, nil
}

var errAssetTooLarge = errors.New("the file is over 10 MB")

// fetchAsset fetches an AssetResource's bytes, up to maxImageBytes.
func (a *App) fetchAsset(ctx context.Context, e *Env, resource map[string]any) ([]byte, error) {
	if a.opts.HTTP == nil {
		return nil, fmt.Errorf("no HTTP client")
	}
	url, err := assetURL(ctx, e, resource)
	if err != nil {
		return nil, err
	}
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
	if resp.ContentLength > maxImageBytes {
		return nil, errAssetTooLarge
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxImageBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxImageBytes {
		return nil, errAssetTooLarge
	}
	return data, nil
}

// maxImagePixels takes a phone's 12 megapixel photo. A few bytes can claim far
// more, and decoding needs several bytes for each.
const maxImagePixels = 4096 * 3072

var errTooManyPixels = errors.New("the image has too many pixels")

// imageDimensions reads an image's size without decoding its pixels.
func imageDimensions(data []byte) (w, h float32, err error) {
	c, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err == nil {
		if int64(c.Width)*int64(c.Height) > maxImagePixels {
			return 0, 0, errTooManyPixels
		}
		return float32(c.Width), float32(c.Height), nil
	}
	svg, serr := ui.ParseSVG(data)
	if serr != nil {
		return 0, 0, err
	}
	if w, h = ui.ImageSize(svg); w <= 0 || h <= 0 {
		return 0, 0, err
	}
	return w, h, nil
}

// decodeWithin decodes an image to at most side pixels along its longer side,
// and gives the size it had.
func decodeWithin(data []byte, side int) (src ui.ImageSource, w, h float32, err error) {
	if w, h, err = imageDimensions(data); err != nil {
		return nil, 0, 0, err
	}
	bitmap, err := ui.DecodeBitmapScaled(data, side)
	if err != nil {
		svg, serr := ui.ParseSVG(data)
		if serr != nil {
			return nil, 0, 0, err
		}
		return svg, w, h, nil
	}
	if bw, bh := bitmap.Size(); (bw > bh) != (w > h) {
		w, h = h, w // the photo was taken with the camera on its side
	}
	return bitmap, w, h, nil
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
	key := e.ID() + "/" + at.ID
	st := live(a, func() imageState {
		if st := a.images[key]; st != nil {
			return *st
		}
		return imageState{}
	})
	// Only what scrolls into view is worth fetching.
	ui.Current().After(0, a.do(func() { a.loadImage(e, at) }))
	ui.Show(func() bool { return st().src != nil }, func() {
		w, h := imageSize(ui.Untrack(st).src, 360, 320)
		ui.Image(func() ui.ImageSource { return st().src }).Style(style.Width(w), style.Height(h), style.Radius(10), style.Overflow(style.Clip))
	}, func() {
		ui.Row().Style(style.Width(200), style.Height(120), style.Radius(10), style.Background(style.Palette.SurfaceHover), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Align(style.Center), style.Justify(style.Center), style.Gap(6)).Children(func() {
			ui.Show(func() bool { return st().err != nil }, func() {
				ui.Icon(iconImage).Style(style.FontSize(16), style.TextColor(style.Palette.TextMuted))
				ui.Text("Image unavailable").Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
			}, func() { ui.Spinner() })
		})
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
