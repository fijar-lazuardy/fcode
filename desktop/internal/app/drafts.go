package app

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// draftSaveDelay is how much typing a crash can lose; quitting loses none.
const draftSaveDelay = 500 * time.Millisecond

const draftsFile = "drafts.json"

// savedDraft is one composer's text and images in drafts.json, by draft key.
type savedDraft struct {
	Text   string           `json:"text,omitempty"`
	Images []savedImage     `json:"images,omitempty"`
	Quotes []state.Citation `json:"quotes,omitempty"`
}

// savedImage names the file beside drafts.json that holds the image's bytes,
// so that typing never rewrites them.
type savedImage struct {
	Name     string `json:"name"`
	MimeType string `json:"mimeType"`
	File     string `json:"file"`
	data     []byte
}

// draft is the text of a composer. Its signal is never replaced, as a text
// area may be editing it.
func (a *App) draft(key string) *ui.Signal[string] {
	d := a.drafts[key]
	if d == nil {
		d = ui.NewSignal("")
		a.drafts[key] = d
	}
	return d
}

func (a *App) draftText(key string) string {
	if d := a.drafts[key]; d != nil {
		return d.Peek()
	}
	return ""
}

func (a *App) currentDrafts() map[string]savedDraft {
	out := map[string]savedDraft{}
	for key, draft := range a.drafts {
		if text := draft.Peek(); text != "" {
			out[key] = savedDraft{Text: text}
		}
	}
	for key, atts := range a.attachments {
		d := out[key]
		for _, at := range atts {
			d.Images = append(d.Images, savedImage{Name: at.name, MimeType: at.mimeType, File: at.file, data: at.data})
		}
		out[key] = d
	}
	for key, quotes := range a.quotes {
		d := out[key]
		for _, q := range quotes {
			d.Quotes = append(d.Quotes, q.citation())
		}
		out[key] = d
	}
	return out
}

func sameDrafts(x, y map[string]savedDraft) bool {
	return maps.EqualFunc(x, y, func(x, y savedDraft) bool {
		return x.Text == y.Text && slices.Equal(x.Quotes, y.Quotes) && slices.EqualFunc(x.Images, y.Images, func(x, y savedImage) bool { return x.File == y.File })
	})
}

// autosaveDrafts runs after every change of the app's state and every edit of
// a draft. A message on its way has left the composer but may still fail, so
// the file keeps it until the server answers.
func (a *App) autosaveDrafts() {
	if a.opts.DraftsDir == "" || a.draftsSaving || a.sending || sameDrafts(a.currentDrafts(), a.savedDrafts) {
		return
	}
	a.draftsSaving = true
	a.opts.after(draftSaveDelay, func() { a.win.Update(a.saveDrafts) })
}

func (a *App) saveDrafts() {
	if a.sending {
		a.draftsSaving = false
		return
	}
	drafts := a.currentDrafts()
	a.savedDrafts = drafts
	a.draftWrites.Add(1)
	later(a, func(context.Context) (struct{}, error) {
		defer a.draftWrites.Done()
		return struct{}{}, writeDrafts(a.opts.DraftsDir, drafts)
	}, func(_ struct{}, err error) {
		a.draftsSaving = false
		if err != nil && !a.draftsFailed {
			a.toast = "Drafts are not being saved: " + err.Error()
		}
		a.draftsFailed = err != nil
	})
}

// flushDrafts saves what the last autosave missed, before the app exits.
func (a *App) flushDrafts() {
	if a.opts.DraftsDir == "" {
		return
	}
	a.draftWrites.Wait()
	drafts := a.currentDrafts()
	if a.sending || (!a.draftsFailed && sameDrafts(drafts, a.savedDrafts)) {
		return
	}
	if err := writeDrafts(a.opts.DraftsDir, drafts); err != nil {
		log.Printf("saving drafts: %v", err)
	}
}

// restoreDrafts puts the drafts of the last run back in their composers.
func (a *App) restoreDrafts() {
	if a.opts.DraftsDir == "" {
		return
	}
	drafts, err := readDrafts(a.opts.DraftsDir)
	if err != nil {
		a.toast = "Your saved drafts could not be read: " + err.Error()
	}
	for key, d := range drafts {
		if d.Text != "" {
			a.draft(key).Set(d.Text)
		}
		for _, c := range d.Quotes {
			a.nextQuote++
			comment := c.Comment
			c.Comment = ""
			a.quotes[key] = append(a.quotes[key], quote{Citation: c, id: a.nextQuote, comment: ui.NewSignal(comment)})
		}
		for _, img := range d.Images {
			a.nextAttachment++
			id := a.nextAttachment
			a.attachments[key] = append(a.attachments[key],
				attachment{id: id, file: img.File, name: img.Name, mimeType: img.MimeType, data: img.data})
			// Decoding a large image takes long enough to hold up the first frame.
			later(a, func(context.Context) (ui.ImageSource, error) {
				return ui.DecodeImage(img.data)
			}, func(src ui.ImageSource, err error) {
				atts := a.attachments[key]
				if i := slices.IndexFunc(atts, func(at attachment) bool { return at.id == id }); i >= 0 && err == nil {
					atts[i].thumb = src
				}
			})
		}
	}
	a.savedDrafts = a.currentDrafts()
}

// forgetDrafts drops the drafts whose key matches, as their thread or server
// is gone for good.
func (a *App) forgetDrafts(gone func(key string) bool) {
	for key, draft := range a.drafts {
		if gone(key) {
			draft.Set("")
		}
	}
	maps.DeleteFunc(a.quotes, func(key string, _ []quote) bool { return gone(key) })
	maps.DeleteFunc(a.attachments, func(key string, _ []attachment) bool { return gone(key) })
}

func readDrafts(dir string) (map[string]savedDraft, error) {
	raw, err := os.ReadFile(filepath.Join(dir, draftsFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var drafts map[string]savedDraft
	if err := json.Unmarshal(raw, &drafts); err != nil {
		return nil, err
	}
	for key, d := range drafts {
		var found []savedImage
		for _, img := range d.Images {
			data, readErr := os.ReadFile(filepath.Join(dir, img.File))
			if readErr != nil {
				err = readErr
				continue
			}
			img.data = data
			found = append(found, img)
		}
		d.Images = found
		drafts[key] = d
	}
	return drafts, err
}

// writeDrafts writes new images before the drafts that name them, and removes
// the images no draft names after, so a crash in between loses nothing.
func writeDrafts(dir string, drafts map[string]savedDraft) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	keep := map[string]bool{draftsFile: true}
	for _, d := range drafts {
		for _, img := range d.Images {
			keep[img.File] = true
			path := filepath.Join(dir, img.File)
			if _, err := os.Stat(path); err == nil {
				continue
			}
			if err := replaceFile(path, img.data); err != nil {
				return err
			}
		}
	}
	raw, err := json.MarshalIndent(drafts, "", "  ")
	if err != nil {
		return err
	}
	if err := replaceFile(filepath.Join(dir, draftsFile), raw); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, f := range entries {
		if !keep[f.Name()] {
			_ = os.Remove(filepath.Join(dir, f.Name())) // tried again on the next save
		}
	}
	return nil
}

// replaceFile leaves either the old file or the whole new one after a crash.
func replaceFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*") // created 0600
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
