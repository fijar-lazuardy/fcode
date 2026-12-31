package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

const (
	maxNotebookRows  = 2_000  // cells and outputs
	maxNotebookText  = 20_000 // bytes of one cell or output
	maxNotebookImage = 1200   // pixels a plot keeps along its longer side
)

// notebookRow is a cell or one of its outputs. They are rows of their own so
// that only the plots in view are decoded.
type notebookRow struct {
	n     int
	kind  string // "markdown", "code", "text", "error", "note" or "image"
	label string // such as "In [3]"
	text  string
	lang  string // of code
	data  []byte // an encoded image
	w, h  float32
}

// jsonText is text a notebook has whole or as a list of lines.
type jsonText string

func (t *jsonText) UnmarshalJSON(raw []byte) error {
	var lines []string
	if json.Unmarshal(raw, &lines) == nil {
		*t = jsonText(strings.Join(lines, ""))
		return nil
	}
	return json.Unmarshal(raw, (*string)(t))
}

// notebookList keeps the start of a JSON list and counts the rest: a few bytes for
// each of millions of cells would take a hundred times that in memory.
type notebookList[T any] struct {
	items []T
	total int
}

func (l *notebookList[T]) UnmarshalJSON(raw []byte) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	start, err := dec.Token()
	if start == nil && err == nil { // null
		return nil
	}
	if start != json.Delim('[') {
		return errors.New("not a list")
	}
	l.items = []T{}
	var skipped json.RawMessage
	for ; dec.More(); l.total++ {
		if l.total >= maxNotebookRows {
			if err := dec.Decode(&skipped); err != nil {
				return err
			}
			continue
		}
		var item T
		if err := dec.Decode(&item); err != nil {
			return err
		}
		l.items = append(l.items, item)
	}
	return nil
}

type notebookOutput struct {
	Type      string                     `json:"output_type"`
	Text      jsonText                   `json:"text"`
	Data      map[string]json.RawMessage `json:"data"`
	Count     *int                       `json:"execution_count"`
	Name      string                     `json:"ename"`
	Value     string                     `json:"evalue"`
	Traceback []string                   `json:"traceback"`
}

// notebookPreview reads a notebook of format 4, Jupyter's since 2015.
func notebookPreview(data []byte) *filePreview {
	var nb struct {
		Metadata struct {
			Language struct {
				Name string `json:"name"`
			} `json:"language_info"`
			Kernel struct {
				Language string `json:"language"`
			} `json:"kernelspec"`
		} `json:"metadata"`
		Cells notebookList[struct {
			Type    string                       `json:"cell_type"`
			Source  jsonText                     `json:"source"`
			Count   *int                         `json:"execution_count"`
			Outputs notebookList[notebookOutput] `json:"outputs"`
		}] `json:"cells"`
	}
	if err := json.Unmarshal(data, &nb); err != nil || nb.Cells.items == nil {
		return &filePreview{note: "This notebook could not be read, so this is its source."}
	}
	lang := firstNonEmpty(nb.Metadata.Language.Name, nb.Metadata.Kernel.Language, "python")
	if !fenceLanguage.MatchString(lang) {
		lang = ""
	}
	p := &filePreview{kind: showsNotebook, info: fmt.Sprintf("%d cell%s", nb.Cells.total, plural(nb.Cells.total))}
	add := func(r notebookRow) {
		if len(r.text) > maxNotebookText {
			r.text = strings.ToValidUTF8(r.text[:maxNotebookText], "") + "\n… cut here; the source has the rest"
		}
		r.n = len(p.cells)
		p.cells = append(p.cells, r)
	}
	shown := 0
	for _, c := range nb.Cells.items {
		if len(p.cells) >= maxNotebookRows {
			break
		}
		shown++
		switch c.Type {
		case "markdown":
			add(notebookRow{kind: "markdown", text: string(c.Source)})
		case "code":
			add(notebookRow{kind: "code", label: "In " + runCount(c.Count), text: string(c.Source), lang: lang})
			for j, out := range c.Outputs.items {
				if len(p.cells) >= maxNotebookRows {
					add(notebookRow{kind: "note", text: fmt.Sprintf("%d more outputs are not shown.", c.Outputs.total-j)})
					break
				}
				add(outputRow(out))
			}
		default:
			add(notebookRow{kind: "text", text: string(c.Source)})
		}
	}
	if shown < nb.Cells.total {
		p.note = fmt.Sprintf("Only the first %d of %d cells show.", shown, nb.Cells.total)
	}
	return p
}

var fenceLanguage = regexp.MustCompile(`^[\w+#.-]+$`)

func runCount(n *int) string {
	if n == nil {
		return "[ ]"
	}
	return fmt.Sprintf("[%d]", *n)
}

func outputRow(out notebookOutput) notebookRow {
	switch out.Type {
	case "stream":
		return notebookRow{kind: "text", text: terminalText(string(out.Text))}
	case "error":
		text := strings.Join(out.Traceback, "\n")
		if text == "" {
			text = out.Name + ": " + out.Value
		}
		return notebookRow{kind: "error", text: terminalText(text)}
	}
	var r notebookRow
	if out.Type == "execute_result" {
		r.label = "Out " + runCount(out.Count)
	}
	value := func(mime string) (string, bool) {
		var t jsonText
		raw, ok := out.Data[mime]
		ok = ok && json.Unmarshal(raw, &t) == nil
		return string(t), ok
	}
	for _, mime := range []string{"image/png", "image/jpeg", "image/gif", "image/webp", "image/svg+xml"} {
		text, ok := value(mime)
		if !ok {
			continue
		}
		data := []byte(text)
		if mime != "image/svg+xml" {
			data, _ = base64.StdEncoding.DecodeString(text) // cut short, it is no image
		}
		w, h, err := imageDimensions(data)
		if err != nil {
			r.kind, r.text = "note", imageFailure(err)
			return r
		}
		r.kind, r.data, r.w, r.h = "image", data, w, h
		return r
	}
	if text, ok := value("text/plain"); ok {
		r.kind, r.text = "text", terminalText(text)
		return r
	}
	var kinds []string
	for mime := range out.Data {
		kinds = append(kinds, mime)
	}
	slices.Sort(kinds)
	r.kind, r.text = "note", "Output not shown: "+firstNonEmpty(strings.Join(kinds, ", "), "empty")
	return r
}

var (
	ansiEscape = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
	overwrote  = regexp.MustCompile(`[^\n]*\r`)
)

// terminalText is output without its colors, and with only the last state of
// the progress bars drawn over one line.
func terminalText(t string) string {
	t = strings.ReplaceAll(ansiEscape.ReplaceAllString(t, ""), "\r\n", "\n")
	return strings.TrimRight(overwrote.ReplaceAllString(t, ""), "\n")
}

// fenced is code as a Markdown block, its fence longer than any within.
func fenced(code, lang string) string {
	fence := "```"
	for strings.Contains(code, fence) {
		fence += "`"
	}
	return fence + lang + "\n" + strings.TrimRight(code, "\n") + "\n" + fence
}

func (a *App) notebookRow(r notebookRow) {
	ui.Column().Style(s.Gap(4), s.Padding(6, 16), s.Width(s.Fill)).Children(func() {
		if r.label != "" {
			ui.Text(r.label).Style(fontSize(11), s.Font("monospace"), s.TextColor(pal.subtle))
		}
		switch r.kind {
		case "markdown":
			a.markdownView(func() string { return r.text }, &a.md, nil)
		case "code":
			markdown.View(fenced(r.text, r.lang), &a.md)
		case "image":
			a.notebookImage(r)
		case "note":
			ui.Text(r.text).Style(fontSize(12), s.TextColor(s.Palette.TextMuted))
		default:
			color := s.Palette.Text
			if r.kind == "error" {
				color = s.Palette.Danger
			}
			ui.Text(r.text).Selectable().Style(fontSize(12), s.Font("monospace"), s.TextColor(color))
		}
	})
}

// notebookImage decodes a plot as its row comes into view. The pixels go with
// the row; its place is as high as the plot from the start, so nothing jumps.
func (a *App) notebookImage(r notebookRow) {
	src := ui.NewSignal[ui.ImageSource](nil)
	ui.Current().After(0, func() {
		later(a, func(context.Context) (ui.ImageSource, error) {
			img, _, _, err := decodeWithin(r.data, maxNotebookImage)
			return img, err
		}, func(img ui.ImageSource, err error) {
			if err == nil {
				src.Set(img)
			}
		})
	})
	ui.Column().Role(ui.RoleImage).Label("Output image").Style(s.Width(s.Fill), s.MaxWidth(r.w), s.AspectRatio(r.w/r.h)).Children(func() {
		ui.Show(func() bool { return src.Get() != nil }, func() {
			// Not its own height, which a narrow row has no room for
			ui.Image(src).Style(s.Width(s.Fill), s.Height(0), s.Grow(1)).
				ContextMenu(func(m *ui.Menu) {
					a.pictureMenu(m, pictureFile{"output", func(context.Context) ([]byte, error) { return r.data, nil }})
				})
		})
	})
}
