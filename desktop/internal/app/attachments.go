package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// attachment is a file waiting to go with a draft. An image is held in memory;
// any other file stays on disk.
type attachment struct {
	id       int
	file     string // its name in the drafts folder
	name     string
	mimeType string
	size     int64
	path     string         // where the user has it; "" for a restored one
	data     []byte         // an image's
	thumb    ui.ImageSource // decoded preview, nil if it could not be decoded
}

// The server's limits (packages/contracts/src/chatAttachment.ts).
const (
	maxImageBytes      = 10 << 20
	maxFileBytes       = 50 << 20
	maxImageTotalBytes = 80 << 20
	maxAttachments     = 100
	maxMessageChars    = 120_000
)

// maxReasons is how many files left out are named with the reason; the rest are counted.
const maxReasons = 3

// isChatImage reports a type the server takes as an image. It takes any other
// type as a file.
func isChatImage(mimeType string) bool {
	return slices.Contains([]string{"image/png", "image/jpeg", "image/gif", "image/webp"}, mimeType)
}

func mimeOf(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	if ext == ".webp" { // not every system knows it
		return "image/webp"
	}
	t, _, _ := mime.ParseMediaType(mime.TypeByExtension(ext))
	return firstNonEmpty(t, "application/octet-stream")
}

// unreadable names a file that could not be read without its whole path.
func unreadable(name string, err error) error {
	var p *fs.PathError
	if errors.As(err, &p) {
		err = p.Err
	}
	return fmt.Errorf("%s could not be read: %w", name, err)
}

func loadAttachment(path string) (attachment, error) {
	name := filepath.Base(path)
	info, err := os.Stat(path)
	switch {
	case err != nil:
		return attachment{}, unreadable(name, err)
	case info.IsDir():
		return attachment{}, fmt.Errorf("%s is a folder", name)
	case !info.Mode().IsRegular(): // opening a pipe would wait for its writer
		return attachment{}, fmt.Errorf("%s is not a file", name)
	case info.Size() == 0:
		return attachment{}, fmt.Errorf("%s is empty", name)
	}
	mimeType := mimeOf(name)
	if isChatImage(mimeType) {
		if info.Size() > maxImageBytes {
			return attachment{}, fmt.Errorf("%s is over 10 MB, the most for an image", name)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return attachment{}, unreadable(name, err)
		}
		return makeImageAttachment(name, mimeType, data), nil
	}
	if info.Size() > maxFileBytes {
		return attachment{}, fmt.Errorf("%s is over 50 MB", name)
	}
	f, err := os.Open(path)
	if err != nil {
		return attachment{}, unreadable(name, err)
	}
	f.Close()
	return makeFileAttachment(name, mimeType, path, info.Size()), nil
}

func imageBytes(atts []attachment) int64 {
	var n int64
	for _, at := range atts {
		if isChatImage(at.mimeType) {
			n += at.size
		}
	}
	return n
}

// attach adds the files pick returns to a draft, leaving out what the server
// would refuse.
func (a *App) attach(key string, pick func() ([]string, error)) {
	have := slices.Clone(a.attachments[key])
	later(a, func(context.Context) ([]attachment, error) {
		paths, err := pick()
		if err != nil {
			return nil, err
		}
		var bad []string
		past, all := 0, have
		for i, p := range paths {
			if len(all) >= maxAttachments {
				past = len(paths) - i
				break
			}
			at, err := loadAttachment(p)
			if err == nil && isChatImage(at.mimeType) && imageBytes(all)+at.size > maxImageTotalBytes {
				err = fmt.Errorf("%s takes the images over 80 MB in all", at.name)
			}
			if err != nil {
				bad = append(bad, err.Error())
				continue
			}
			all = append(all, at)
		}
		if more := len(bad) - maxReasons; more > 0 {
			bad = append(bad[:maxReasons], fmt.Sprintf("and %d more", more))
		}
		if past > 0 {
			bad = append(bad, fmt.Sprintf("%d file%s over the %d a message takes", past, plural(past), maxAttachments))
		}
		if len(bad) > 0 {
			err = errors.New(strings.Join(bad, "; "))
		}
		return all[len(have):], err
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

// dropFiles attaches files dropped anywhere on the window to the message on
// screen.
func (a *App) dropFiles(files []string) {
	key, ok := a.composing()
	if !ok {
		a.toast = "Open a thread or start a new one, then drop the files again."
		return
	}
	if a.takesNoMessages() {
		a.toast = readOnlyText
		return
	}
	a.attach(key, func() ([]string, error) { return files, nil })
}

func (a *App) takesNoMessages() bool {
	e := a.env(a.envID)
	e.lock()
	defer e.unlock()
	return a.readOnly(e)
}

// pasteFiles attaches what the clipboard holds of files or an image, or a text
// too long for a message, returning whether it took the paste (so text is not
// inserted).
func (a *App) pasteFiles(key, text string) bool {
	clip := ui.Current().Clipboard()
	// Files go first: a file manager may offer a copied file's icon as an image.
	if files, err := clip.Data(transfer.FileList, transfer.URIList).Files(); err == nil && len(files) > 0 {
		a.attach(key, func() ([]string, error) { return files, nil })
		return true
	}
	data := clip.Data(transfer.PNG)
	if !slices.Contains(data.Formats(), transfer.PNG) {
		return a.pasteLongText(key, text) // Data falls back to the text when there is no image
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

// dropSent removes the attachments a message took, keeping any added since.
func (a *App) dropSent(key string, sent []attachment) {
	a.attachments[key] = slices.DeleteFunc(a.attachments[key], func(at attachment) bool {
		return slices.ContainsFunc(sent, func(s attachment) bool { return s.id == at.id })
	})
	if len(a.attachments[key]) == 0 {
		delete(a.attachments, key)
	}
}

// overLimit says why the server would refuse a draft as it is, or "". Drafts
// brought together from the stash can go over what attach lets in.
func (a *App) overLimit(key, text string) string {
	atts := a.attachments[key]
	if n := len(atts) - maxAttachments; n > 0 {
		return fmt.Sprintf("A message takes up to %d files. Remove %d to send it.", maxAttachments, n)
	}
	if imageBytes(atts) > maxImageTotalBytes {
		return "A message takes up to 80 MB of images. Remove some to send it."
	}
	for _, q := range a.quotes[key] {
		q.comment.Get() // withQuotes only peeks
	}
	if why := overCommentLimit(a.comments[key]); why != "" {
		return why
	}
	return tooLong(withComments(written(a.comments[key]), withQuotes(a.quotes[key], strings.TrimSpace(text))))
}

// tooLong says by how much a message is longer than the server takes, or "".
func tooLong(message string) string {
	// Runs as the user types; bytes are never fewer than UTF-16 units.
	if len(message) <= maxMessageChars && !strings.Contains(message, "t3-citation://") {
		return ""
	}
	over := state.MessageLength(message) - maxMessageChars
	if over <= 0 {
		return ""
	}
	return fmt.Sprintf("This message is %s character%s over the limit of %s. Shorten or split it to send it.",
		thousands(over), plural(over), thousands(maxMessageChars))
}

func thousands(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// open reads an attachment from memory, from its copy with the saved drafts,
// or from where the user has it while there is no copy yet.
func (at attachment) open(draftsDir string) (io.ReadCloser, error) {
	if at.data != nil {
		return io.NopCloser(bytes.NewReader(at.data)), nil
	}
	f, err := (*os.File)(nil), fs.ErrNotExist
	if draftsDir != "" {
		f, err = os.Open(filepath.Join(draftsDir, at.file))
	}
	if err != nil && at.path != "" {
		f, err = os.Open(at.path)
	}
	if err != nil {
		return nil, unreadable(at.name, err)
	}
	if info, err := f.Stat(); err != nil || info.Size() != at.size {
		f.Close()
		return nil, fmt.Errorf("%s has changed since you attached it. Remove it and attach it again", at.name)
	}
	return f, nil
}

// uploadTime is how long sending a message with these may take: the usual
// minute, and enough for a connection of 100 KB a second.
func uploadTime(atts []attachment) time.Duration {
	var n int64
	for _, at := range atts {
		n += at.size
	}
	return callTimeout + time.Duration(n/(100<<10))*time.Second
}

// uploadAttachments uploads files for a message, which then refers to them.
// The server clears away by itself the files of a message that is never sent.
// While it runs, a.uploads[key] tells how far it is.
func (a *App) uploadAttachments(ctx context.Context, e *Env, key string, atts []attachment) ([]map[string]any, error) {
	refs := make([]map[string]any, len(atts))
	if len(atts) == 0 {
		return refs, nil
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	defer a.post(func() { delete(a.uploads, key) })
	for i, at := range atts {
		a.post(func() { a.uploads[key] = uploading{at: i + 1, of: len(atts), stop: stop} })
		ref, err := a.uploadAttachment(ctx, e, at)
		if errors.Is(ctx.Err(), context.Canceled) {
			return nil, errUploadStopped
		}
		if err != nil {
			return nil, err
		}
		refs[i] = ref
	}
	return refs, nil
}

// uploadAttachment uploads one file and returns how a message refers to it.
func (a *App) uploadAttachment(ctx context.Context, e *Env, at attachment) (map[string]any, error) {
	ref := map[string]any{"type": "file", "name": at.name, "mimeType": at.mimeType, "sizeBytes": at.size}
	if isChatImage(at.mimeType) {
		ref["type"] = "image"
	}
	raw, err := e.backend.Call(ctx, "attachments.createUploadUrl", ref)
	if err != nil {
		return nil, err
	}
	var slot struct {
		ID  string `json:"attachmentId"`
		URL string `json:"relativeUrl"`
	}
	if err := json.Unmarshal(raw, &slot); err != nil || slot.ID == "" || !strings.HasPrefix(slot.URL, "/") {
		return nil, fmt.Errorf("unexpected upload reply %.80s", raw)
	}
	if err := a.upload(ctx, e, at, slot.URL); err != nil {
		return nil, err
	}
	ref["id"] = slot.ID
	return ref, nil
}

func (a *App) upload(ctx context.Context, e *Env, at attachment, relativeURL string) error {
	body, err := at.open(a.opts.DraftsDir)
	if err != nil {
		return err
	}
	defer body.Close()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSuffix(e.cred.HTTPBase, "/")+relativeURL, body)
	if err != nil {
		return err
	}
	req.ContentLength = at.size
	req.Header.Set("Content-Type", at.mimeType)
	req.Header.Set("Authorization", "Bearer "+e.cred.AccessToken) // for a proxy, as in fetchAsset
	resp, err := a.opts.HTTP.Do(req)
	if err != nil {
		var u *url.Error
		if errors.As(err, &u) {
			err = u.Err // without the signed URL
		}
		return fmt.Errorf("%s could not be uploaded: %w", at.name, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		why, _ := io.ReadAll(io.LimitReader(resp.Body, 200))
		return fmt.Errorf("%s could not be uploaded: %s", at.name, firstLine(string(why), resp.Status))
	}
	return nil
}

// chip is an attachment as the composer lists it.
type chip struct {
	id   int
	name string
	size int64
}

func (a *App) attachmentChips(key string) {
	chips := live(a, func() []chip {
		var chips []chip
		for _, at := range a.attachments[key] {
			chips = append(chips, chip{at.id, at.name, at.size})
		}
		return chips
	})
	ui.Show(func() bool { return len(chips()) > 0 }, func() {
		ui.ScrollView().Style(style.MaxHeight(138)).Children(func() {
			ui.Row().Style(style.Wrap(true), style.Gap(8)).Children(func() {
				ui.For(chips, func(c chip) int { return c.id }, func(c chip) { a.attachmentChip(key, c) })
			})
		})
	})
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
	ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Padding(4, 8, 4, 4), style.Radius(8), style.Background(style.Palette.SurfaceHover)).Children(func() {
		ui.Show(func() bool { return thumb() != nil }, func() {
			ui.Image(thumb).Fit(ui.Cover).Style(style.Width(28), style.Height(28), style.Radius(8), style.Overflow(style.Clip))
		}, func() {
			ui.Row().Style(style.Width(28), style.Height(28), style.Align(style.Center), style.Justify(style.Center)).Children(func() { fileIcon(fileIconFor(c.name)).Style(iconSize(16)) })
		})
		ui.Text(c.name).Style(style.SingleLine(true), style.MaxWidth(180))
		fileSize(c.size)
		iconButton(iconX, "Remove "+c.name).OnClick(a.do(func() { a.dropSent(key, []attachment{{id: c.id}}) }))
	})
}

func fileSize(n int64) {
	ui.Text(byteSize(n)).Style(textSmall, style.TextColor(style.Palette.TextMuted), style.NoWrap(true))
}

// resource is a sent file as an asset to download.
func (at chatAttachment) resource() map[string]any {
	return map[string]any{"_tag": "attachment", "attachmentId": at.ID, "fileName": at.Name, "mimeType": at.MimeType, "disposition": "attachment"}
}

// sentFile shows a file of a sent message. A click opens it in the panel.
func (a *App) sentFile(e *Env, at chatAttachment) {
	ui.Row().Style(style.Gap(4), style.Align(style.Center), style.MinWidth(0)).Children(func() {
		ui.ButtonBase().Label("Open "+at.Name).
			Style(style.Padding(4, 8), style.Radius(8), style.Gap(8), style.Align(style.Center), style.Justify(style.Start), style.MinWidth(0), style.Shrink(1),
				style.Background(style.Palette.Surface), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Hover(style.Background(style.Palette.SurfaceHover))).
			Children(func() {
				fileIcon(fileIconFor(at.Name)).Style(iconSize(16))
				ui.Text(at.Name).Style(style.SingleLine(true), style.MinWidth(0), style.Shrink(1), style.MaxWidth(320))
				fileSize(at.SizeBytes)
			}).
			OnClick(a.do(func() { a.openSentFile(e, at) }))
		iconButton(iconDownload, "Download "+at.Name).OnClick(a.do(func() { a.download(e, at.resource()) }))
	})
}

// dropMark covers the message box while files are dragged over the window.
func (a *App) dropMark() {
	ui.Show(a.filesOver.Get, func() {
		ui.Row().Style(style.Position(style.Absolute), style.Top(0), style.Right(0), style.Bottom(0), style.Left(0),
			style.Radius(12), style.Background(style.Palette.Surface), style.Gap(8), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			ui.Icon(iconPaperclip).Style(iconSize(16), style.TextColor(style.Palette.Accent))
			ui.Text("Drop to attach to your message").Style(style.FontWeight(600))
		})
	})
}
