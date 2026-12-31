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
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	_ "golang.org/x/image/webp" // DecodeImage; MyGo registers PNG, JPEG and GIF

	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// imageState is a chat image the view asked for: decoded once, then cached.
type imageState struct {
	src  ui.ImageSource
	w, h float32 // the picture's own size, which src may be scaled down from
	err  error
}

// chatAttachment is the server's view of a file sent with a message. Only the
// fields the desktop needs to show and fetch it are kept.
type chatAttachment struct {
	Type      string `json:"type"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	MimeType  string `json:"mimeType"`
	SizeBytes int64  `json:"sizeBytes"`
}

// isImage reports a picture the timeline can show.
func (at chatAttachment) isImage() bool {
	return (at.Type == "image" || isChatImage(at.MimeType) || at.MimeType == "image/svg+xml") && at.SizeBytes <= maxImageBytes
}

// messageAttachments pulls the attachments off a sent message's raw item.
func messageAttachments(it state.TurnItem) []chatAttachment {
	var fields struct {
		Attachments []chatAttachment `json:"attachments"`
	}
	if json.Unmarshal(it.Raw, &fields) != nil {
		return nil
	}
	return slices.DeleteFunc(fields.Attachments, func(at chatAttachment) bool { return at.ID == "" })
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
	return a.fetchAssetURL(ctx, e, url)
}

// fetchAssetURL is fetchAsset for a URL of assetURL.
func (a *App) fetchAssetURL(ctx context.Context, e *Env, url string) ([]byte, error) {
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

// thumbnailPixels is the longer side of a composer thumbnail, sharp for its
// chip on a dense screen.
const thumbnailPixels = 128

// decodeThumbnail decodes a picture of any size small: unlike decodeWithin it
// takes photos of more pixels than the timeline shows.
func decodeThumbnail(data []byte) (ui.ImageSource, error) {
	bitmap, err := ui.DecodeBitmapScaled(data, thumbnailPixels)
	if err == nil {
		return bitmap, nil
	}
	if svg, serr := ui.ParseSVG(data); serr == nil {
		return svg, nil
	}
	return nil, err
}

// makeImageAttachment builds a draft attachment from image bytes, decoding a
// thumbnail for the composer preview.
func makeImageAttachment(name, mime string, data []byte) attachment {
	at := attachment{file: session.NewID(), name: name, mimeType: mime, size: int64(len(data)), data: data}
	if src, err := decodeThumbnail(data); err == nil {
		at.thumb = src
	}
	return at
}

func makeFileAttachment(name, mime, path string, size int64) attachment {
	return attachment{file: session.NewID(), name: name, mimeType: mime, size: size, path: path}
}
