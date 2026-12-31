package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// draftSaveDelay is how much typing a crash can lose; quitting loses none.
const draftSaveDelay = 500 * time.Millisecond

const draftsFile = "drafts.json"

// savedDraft is one composer's text and files in drafts.json, by draft key.
type savedDraft struct {
	Text     string                `json:"text,omitempty"`
	Files    []savedFile           `json:"images,omitempty"` // named when only images could be attached
	Quotes   []state.Citation      `json:"quotes,omitempty"`
	Comments []state.ReviewComment `json:"comments,omitempty"`
}

// savedFile names the file beside drafts.json that holds an attachment's
// bytes, so that typing never rewrites them.
type savedFile struct {
	Name     string `json:"name"`
	MimeType string `json:"mimeType"`
	File     string `json:"file"`
	from     attachment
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

// unsentText is what the draft of key holds if the message on its way from
// there, if any, fails: that and what was written since.
func (a *App) unsentText(key string) string {
	text, had := a.sending[key], a.draftText(key)
	switch {
	case text == "":
		return had
	case strings.TrimSpace(had) == "":
		return text
	}
	return text + "\n\n" + had
}

func (a *App) currentDrafts() map[string]savedDraft {
	out := map[string]savedDraft{}
	for key := range a.drafts {
		if text := a.unsentText(key); text != "" {
			out[key] = savedDraft{Text: text}
		}
	}
	for key, atts := range a.attachments {
		if strings.HasPrefix(key, questionFiles) {
			continue
		}
		d := out[key]
		for _, at := range atts {
			d.Files = append(d.Files, savedFile{Name: at.name, MimeType: at.mimeType, File: at.file, from: at})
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
	for key, comments := range a.comments {
		d := out[key]
		for _, c := range comments {
			d.Comments = append(d.Comments, c.record())
		}
		out[key] = d
	}
	return out
}

func sameDrafts(x, y map[string]savedDraft) bool {
	return maps.EqualFunc(x, y, func(x, y savedDraft) bool {
		return x.Text == y.Text && slices.Equal(x.Quotes, y.Quotes) && slices.Equal(x.Comments, y.Comments) && slices.EqualFunc(x.Files, y.Files, func(x, y savedFile) bool { return x.File == y.File })
	})
}

// autosaveDrafts runs after every change of the app's state and every edit of
// a draft.
func (a *App) autosaveDrafts() {
	if a.opts.DraftsDir == "" || a.draftsSaving || sameDrafts(a.currentDrafts(), a.savedDrafts) {
		return
	}
	a.draftsSaving = true
	a.opts.after(draftSaveDelay, func() { a.win.Update(a.saveDrafts) })
}

func (a *App) saveDrafts() {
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
	if !a.draftsFailed && sameDrafts(drafts, a.savedDrafts) {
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
		a.draft(key).Set(d.Text) // even without text, as the stash lists the keys
		for _, c := range d.Quotes {
			a.nextQuote++
			comment := c.Comment
			c.Comment = ""
			a.quotes[key] = append(a.quotes[key], quote{Citation: c, id: a.nextQuote, comment: ui.NewSignal(comment)})
		}
		for _, c := range d.Comments {
			a.comments[key] = append(a.comments[key], newDiffComment(c))
		}
		for _, f := range d.Files {
			a.nextAttachment++
			id := a.nextAttachment
			f.from.id = id
			a.attachments[key] = append(a.attachments[key], f.from)
			if f.from.data == nil {
				continue
			}
			// Decoding a large image takes long enough to hold up the first frame.
			later(a, func(context.Context) (ui.ImageSource, error) {
				return decodeThumbnail(f.from.data)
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
	maps.DeleteFunc(a.briefDrafts, func(key string, _ *briefDraft) bool { return gone(key) })
	for key, draft := range a.drafts {
		if gone(key) {
			draft.Set("")
		}
	}
	maps.DeleteFunc(a.sending, func(key, _ string) bool { return gone(key) })
	maps.DeleteFunc(a.quotes, func(key string, _ []quote) bool { return gone(key) })
	maps.DeleteFunc(a.comments, func(key string, _ []diffComment) bool { return gone(key) })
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
		var found []savedFile
		for _, f := range d.Files {
			at := attachment{file: f.File, name: f.Name, mimeType: f.MimeType}
			info, readErr := os.Stat(filepath.Join(dir, f.File))
			if readErr == nil && isChatImage(f.MimeType) {
				at.data, readErr = os.ReadFile(filepath.Join(dir, f.File))
			}
			if readErr != nil {
				err = unreadable(f.Name, readErr)
				continue
			}
			at.size = info.Size()
			f.from = at
			found = append(found, f)
		}
		d.Files = found
		drafts[key] = d
	}
	return drafts, err
}

// writeDrafts writes new files before the drafts that name them, and removes
// the files no draft names after, so a crash in between loses nothing. One it
// cannot copy, as the user moved it, does not keep the rest from being saved.
func writeDrafts(dir string, drafts map[string]savedDraft) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	keep := map[string]bool{draftsFile: true}
	var failed error
	for _, d := range drafts {
		for _, f := range d.Files {
			keep[f.File] = true
			path := filepath.Join(dir, f.File)
			if _, err := os.Stat(path); err == nil {
				continue
			}
			src, err := f.from.open("")
			if err == nil {
				err = replaceFile(path, src)
				src.Close()
			}
			if err != nil {
				failed = err
			}
		}
	}
	raw, err := json.MarshalIndent(drafts, "", "  ")
	if err != nil {
		return err
	}
	if err := replaceFile(filepath.Join(dir, draftsFile), bytes.NewReader(raw)); err != nil {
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
	return failed
}

// replaceFile leaves either the old file or the whole new one after a crash.
func replaceFile(path string, data io.Reader) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*") // created 0600
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
