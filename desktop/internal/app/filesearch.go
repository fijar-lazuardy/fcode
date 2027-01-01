package app

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf16"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

const (
	fileSearchDelay = 200 * time.Millisecond // after the last key
	fileSearchMax   = 256                    // what the server takes, in UTF-16 units
	fileSearchLimit = 500
	fileSearchCap   = 100 // lines the server gives of one file, without saying there are more
	fileNamesLimit  = 200
)

// The values of fileSearch.mode, by the selector's index.
const (
	searchNames = iota
	searchContents
)

// fileSearch is the Files view's search for files, by their names or in their text.
type fileSearch struct {
	mode                        *ui.Signal[int] // searchNames or searchContents
	query                       *ui.Signal[string]
	matchCase, wholeWord, regex *ui.Signal[bool]

	seq       int // the latest search; replies to earlier ones are dropped
	loading   bool
	searched  bool // rows are the answer to a search
	err       string
	badRegex  bool // so the server looked for the pattern as plain text
	truncated bool
	rows      []foundLine
	files     int
	names     []fileEntry // the files found by name, best first

	pick        *ui.Signal[int] // the row Enter opens
	scroll      *ui.ScrollState
	list        *ui.ListElement[foundLine, string]
	namesScroll *ui.ScrollState
	namesList   *ui.ListElement[fileEntry, string]
	focus       bool // the field takes the focus as it is made
}

// foundLine is a line with a match, or the file that heads its lines.
type foundLine struct {
	path  string
	count int // of a file's lines; 0 for a line
	spot  fileSpot
	parts []linePart
}

// linePart is a piece of a line, which the search matched or not.
type linePart struct {
	text  string
	found bool
}

// fileSpot is what to show of a file: bytes from to to of a line, counted from 1.
type fileSpot struct{ line, from, to int }

type matchRange struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

type fileMatch struct {
	Path   string       `json:"path"`
	Line   int          `json:"lineNumber"`
	Text   string       `json:"lineContent"`
	Ranges []matchRange `json:"matchRanges"` // in UTF-16 units
}

func newFileSearch() fileSearch {
	return fileSearch{
		mode:      ui.NewSignal(searchNames),
		query:     ui.NewSignal(""),
		matchCase: ui.NewSignal(false),
		wholeWord: ui.NewSignal(false),
		regex:     ui.NewSignal(false),
		pick:      ui.NewSignal(0),
		scroll:    ui.NewScrollState(),

		namesScroll: ui.NewScrollState(),
	}
}

// openFileSearch shows the open thread's search for files, by name or in their
// text, ready to type in.
func (a *App) openFileSearch(mode int) {
	e := a.env(a.envID)
	if e == nil || a.page != pageThread {
		return
	}
	cwd := a.threadCwd(e, a.threadID)
	if cwd == "" {
		return
	}
	if !a.rightPanelOpen[a.gitPanelKey(e)] {
		a.toggleChangesPanel(e, cwd)
	}
	gp := a.getGitPanel(e)
	shown := gp.view == panelFiles && gp.fileView.Path == ""
	if a.find.open && a.refs.panelCovers != nil && a.refs.panelCovers() {
		a.closeFind() // it has the panel's place
		shown = false
	}
	a.showPanelView(e, gp, cwd, panelFiles)
	if gp.search.mode.Peek() != mode {
		gp.search.mode.Set(mode)
		a.switchFileSearch(e, gp, cwd)
	}
	if field := a.refs.fileSearch; shown && field != nil && field.Valid() {
		gp.search.focusField(field)
		return
	}
	gp.search.focus = true
}

// focusField has what the user types take the place of the text there.
func (f *fileSearch) focusField(field *ui.TextInputElement) {
	f.focus = false
	field.SetTextSelection(0, len([]rune(f.query.Peek())))
	field.Focus()
}

// typeFileSearch searches once the user stops typing.
func (a *App) typeFileSearch(e *Env, gp *gitPanel, cwd string) {
	f := &gp.search
	if blank(f.query.Peek()) {
		a.searchFiles(e, gp, cwd)
		return
	}
	f.seq++
	f.loading = true
	seq := f.seq
	a.opts.after(fileSearchDelay, func() {
		a.post(func() {
			if f.seq == seq {
				a.searchFiles(e, gp, cwd)
			}
		})
	})
}

// switchFileSearch searches anew, as what the other mode found does not apply.
func (a *App) switchFileSearch(e *Env, gp *gitPanel, cwd string) {
	gp.search.clear()
	a.searchFiles(e, gp, cwd)
}

// clear forgets what was found.
func (f *fileSearch) clear() {
	f.loading, f.searched, f.err, f.badRegex, f.truncated, f.rows, f.files, f.names = false, false, "", false, false, nil, 0, nil
}

// searchFiles searches for what the field holds, spaces included unless there
// is nothing else. What the last search found stays until the reply.
func (a *App) searchFiles(e *Env, gp *gitPanel, cwd string) {
	f := &gp.search
	f.seq++
	seq, query := f.seq, f.query.Peek()
	if blank(query) {
		f.clear()
		return
	}
	if f.mode.Peek() == searchNames {
		query = strings.TrimSpace(query)
	}
	if len(utf16.Encode([]rune(query))) > fileSearchMax {
		f.clear()
		f.err = fmt.Sprintf("Search for %d characters at most.", fileSearchMax)
		return
	}
	f.loading = true
	if f.mode.Peek() == searchNames {
		a.searchFileNames(e, gp, cwd, query, seq)
		return
	}
	input := map[string]any{
		"cwd": cwd, "query": query, "limit": fileSearchLimit,
		"caseSensitive": f.matchCase.Peek(), "wholeWord": f.wholeWord.Peek(), "useRegex": f.regex.Peek(),
	}
	type found struct {
		Matches    []fileMatch `json:"matches"`
		Truncated  bool        `json:"truncated"`
		RegexError *string     `json:"regexFallbackError"`
		rows       []foundLine
		files      int
	}
	later(a, func(ctx context.Context) (found, error) {
		var res found
		raw, err := e.backend.Call(ctx, "projects.searchContents", input)
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		res.rows, res.files = foundLines(res.Matches)
		return res, err
	}, func(res found, err error) {
		if f.seq != seq {
			return
		}
		f.clear()
		if err != nil {
			f.err = friendly(err)
			if failureOf(err) == "search_index_scan_timed_out" {
				f.err = "The server is still reading this folder. Try again in a moment."
			}
			return
		}
		f.searched, f.badRegex, f.truncated = true, res.RegexError != nil, res.Truncated
		f.rows, f.files = res.rows, res.files
		f.pick.Set(1) // below its file
		if f.list != nil && f.list.Valid() {
			f.list.ScrollTo(0, s.Start)
		}
	})
}

// searchFileNames asks for the files whose path fuzzy-matches query. The server
// ranks them.
func (a *App) searchFileNames(e *Env, gp *gitPanel, cwd, query string, seq int) {
	f := &gp.search
	type found struct {
		Entries   []fileEntry `json:"entries"`
		Truncated bool        `json:"truncated"`
	}
	later(a, func(ctx context.Context) (found, error) {
		var res found
		raw, err := e.backend.Call(ctx, "projects.searchEntries", map[string]any{
			"cwd": cwd, "query": query, "limit": fileNamesLimit, "kind": "file",
		})
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		return res, err
	}, func(res found, err error) {
		if f.seq != seq {
			return
		}
		f.clear()
		if err != nil {
			f.err = friendly(err)
			return
		}
		f.searched, f.truncated, f.names = true, res.Truncated, res.Entries
		f.pick.Set(0)
		if f.namesList != nil && f.namesList.Valid() {
			f.namesList.ScrollTo(0, s.Start)
		}
	})
}

// foundLines puts matches below their files, in the order the files came.
func foundLines(matches []fileMatch) (rows []foundLine, files int) {
	byFile := map[string][]foundLine{}
	var order []string
	for _, m := range matches {
		if byFile[m.Path] == nil {
			order = append(order, m.Path)
		}
		byFile[m.Path] = append(byFile[m.Path], m.row())
	}
	for _, p := range order {
		rows = append(rows, foundLine{path: p, count: len(byFile[p])})
		rows = append(rows, byFile[p]...)
	}
	return rows, len(order)
}

// row cuts the line around its matches. A row is short, so what comes before
// the first is left out where it would push the match out of sight.
func (m fileMatch) row() foundLine {
	u := utf16.Encode([]rune(m.Text))
	cut := func(from, to int) string { return string(utf16.Decode(u[from:to])) }
	first := len(u)
	if len(m.Ranges) > 0 {
		first = min(max(0, m.Ranges[0].Start), len(u))
	}
	row := foundLine{path: m.Path, spot: fileSpot{m.Line, 0, len(m.Text)}}
	at := 0
	skipSpace := func() {
		for at < first && (u[at] == ' ' || u[at] == '\t') {
			at++
		}
	}
	skipSpace()
	if first < len(u) && first-at > snippetLead {
		at = first - snippetLead
		skipSpace()
		row.parts = append(row.parts, linePart{"…", false})
	}
	add := func(to int, found bool) {
		if to > at {
			row.parts = append(row.parts, linePart{strings.ReplaceAll(cut(at, to), "\t", " "), found})
			at = to
		}
	}
	for i, r := range m.Ranges {
		start, end := min(max(at, r.Start), len(u)), min(r.End, len(u))
		if i == 0 && start < end {
			row.spot.from = len(cut(0, start))
			row.spot.to = row.spot.from + len(cut(start, end))
		}
		add(start, false)
		add(end, true)
	}
	add(len(u), false)
	return row
}

// openFound opens the file of a found line, at that line.
func (a *App) openFound(e *Env, gp *gitPanel, cwd string, l foundLine) {
	a.loadFileViewer(e, cwd, l.path)
	gp.previewIdx.Set(1) // a preview has no lines
	gp.fileSpot = &l.spot
}

// showFileSpot scrolls the open file to the line asked for, once it is read.
func (a *App) showFileSpot(gp *gitPanel) {
	spot := gp.fileSpot
	if spot == nil || gp.fileView.Loading || gp.fileView.dropped {
		return
	}
	gp.fileSpot = nil
	if gp.fileView.Contents == "" {
		return
	}
	st := a.fileEditorState(gp)
	line := spot.line - 1
	if line >= st.Buffer.LineCount() {
		a.toast = fmt.Sprintf("Line %d is past the part of the file shown here.", spot.line)
		return
	}
	st.GoTo(editor.Pos{Line: line})
	st.Select(st.Buffer.Offset(editor.Pos{Line: line, Col: spot.from}), st.Buffer.Offset(editor.Pos{Line: line, Col: spot.to}))
}

// fileSearchFilter picks what the search looks in.
func (a *App) fileSearchFilter(e *Env, gp *gitPanel, cwd string) {
	f := &gp.search
	filterRow(func() {
		filterDropdown("Search by", func() []string { return []string{"Names", "Contents"} }, f.mode.Get, func(i int) {
			a.do(func() {
				if f.mode.Peek() != i {
					f.mode.Set(i)
					a.switchFileSearch(e, gp, cwd)
				}
			})()
		})
	})
}

// fileSearchField is the field above the file tree and, for text, how to
// match.
func (a *App) fileSearchField(e *Env, gp *gitPanel, cwd string) {
	f := &gp.search
	ui.Row().Style(s.Gap(4), s.Align(s.Center), s.PaddingX(8), s.PaddingBottom(4), s.NoShrink(true)).Children(func() {
		label := live(a, func() string {
			if f.mode.Get() == searchNames {
				return "Find a file"
			}
			return "Search in files"
		})
		field := ui.SearchField(f.query)
		field.OnChange(a.do(func() { a.typeFileSearch(e, gp, cwd) })).
			OnTextKey(func(k ui.TextKey) bool {
				if k.Mods != 0 || blank(f.query.Peek()) {
					return false
				}
				switch k.Key {
				case ui.KeyDown:
					f.step(1)
				case ui.KeyUp:
					f.step(-1)
				case ui.KeyEnter:
					a.do(func() { a.openPicked(e, gp, cwd) })()
				default:
					return false
				}
				return true
			}).
			Style(s.Grow(1), s.MinWidth(80), s.Height(scaled(32)), s.Radius(8), fontSize(13))
		field.Placeholder(label).Label(label)
		a.refs.fileSearch = field
		if f.focus {
			f.focus = false
			// Once a palette that led here has given the focus back.
			ui.Current().After(0, func() {
				if field.Valid() {
					f.focusField(field)
				}
			})
		}
		ui.Show(func() bool { return f.mode.Get() == searchContents }, func() {
			ui.ToggleGroup(func() {
				for _, o := range []struct {
					on          *ui.Signal[bool]
					sign, label string
				}{{f.matchCase, "Aa", "Match case"}, {f.wholeWord, "ab", "Match whole word"}, {f.regex, ".*", "Use regular expression"}} {
					ui.Toggle(o.on, "").Label(o.label).Tooltip(o.label).
						Style(s.Padding(4, 8), s.Radius(8), fontSize(12), s.Font("monospace")).
						Children(func() { ui.Text(o.sign).Style(s.Underline(o.on == f.wholeWord)) }).
						OnChange(a.do(func() { a.searchFiles(e, gp, cwd) }))
				}
			}).Label("How to match")
		})
	})
}

// openPicked opens the picked result. While it searches, the rows are of
// another search.
func (a *App) openPicked(e *Env, gp *gitPanel, cwd string) {
	f := &gp.search
	i := f.pick.Peek()
	switch {
	case f.loading:
	case f.mode.Peek() == searchNames:
		if i < len(f.names) {
			a.loadFileViewer(e, cwd, f.names[i].Path)
		}
	case i < len(f.rows):
		a.openFound(e, gp, cwd, f.rows[i])
	}
}

// step moves the pick to the next file or line, over the files' rows, wrapping
// round.
func (f *fileSearch) step(by int) {
	if f.mode.Peek() == searchNames {
		if n := len(f.names); n > 0 {
			i := (f.pick.Peek() + by + n) % n
			f.pick.Set(i)
			if f.namesList != nil && f.namesList.Valid() {
				f.namesList.ScrollTo(i, 0)
			}
		}
		return
	}
	n := len(f.rows)
	if n == 0 {
		return
	}
	i := f.pick.Peek()
	for {
		i = (i + by + n) % n
		if f.rows[i].count == 0 {
			break
		}
	}
	f.pick.Set(i)
	if f.list != nil && f.list.Valid() {
		to := i
		if i == 1 {
			to = 0 // along with its file
		}
		f.list.ScrollTo(to, 0)
	}
}

// status says how the search went, "" for nothing to say.
func (f *fileSearch) status() string {
	lines := len(f.rows) - f.files
	switch {
	case f.err != "":
		return f.err
	case f.loading:
		return "Searching…"
	case !f.searched:
		return ""
	case f.mode.Peek() == searchNames:
		return f.namesStatus()
	case lines == 0 && f.truncated:
		return "Nothing found, but not every file was searched."
	case lines == 0:
		return "Nothing found."
	}
	text := fmt.Sprintf("%d result%s in %d file%s", lines, plural(lines), f.files, plural(f.files))
	if f.truncated {
		return text + ". There are more: search for something longer."
	}
	if slices.ContainsFunc(f.rows, func(l foundLine) bool { return l.count >= fileSearchCap }) {
		return text + fmt.Sprintf(". Only the first %d lines of a file are listed.", fileSearchCap)
	}
	return text
}

// namesStatus says how a search by name went.
func (f *fileSearch) namesStatus() string {
	n := len(f.names)
	switch {
	case n == 0 && f.truncated:
		return "No files match, but not every file was searched."
	case n == 0:
		return "No files match."
	case f.truncated:
		return fmt.Sprintf("%d file%s. There are more: type more of the name.", n, plural(n))
	}
	return fmt.Sprintf("%d file%s", n, plural(n))
}

// fileNameResults lists the files found by name.
func (a *App) fileNameResults(e *Env, gp *gitPanel, cwd string) {
	f := &gp.search
	list := ui.List(live(a, func() []fileEntry { return f.names }), func(entry fileEntry) string { return entry.Path },
		func(entry fileEntry, r ui.ListRow) {
			picked := func() bool { return f.pick.Get() == r.Index() }
			ui.ButtonBase().Label(entry.Path).
				Style(s.Height(scaled(32)), s.Gap(8), s.PaddingX(8), s.Radius(8), s.Align(s.Center), s.Justify(s.Start), s.Width(s.Fill), lit(picked, s.Palette.SurfacePressed, s.Palette.SurfaceHover)).
				Children(func() {
					dir, name := path.Split(entry.Path)
					fileIcon(fileIconFor(entry.Path))
					ui.Text(name).Style(fontSize(13), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
					ui.Text(cmp.Or(strings.TrimSuffix(dir, "/"), " ")).Style(fontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0))
				}).
				OnClick(a.do(func() {
					f.pick.Set(r.Index())
					a.loadFileViewer(e, cwd, entry.Path)
				}))
		})
	f.namesList = list
	list.Style(s.Grow(1), s.Shrink(1), s.MinHeight(0)).FocusGroup(ui.Vertical).TrackScroll(f.namesScroll)
}

// fileSearchResults lists what was found.
func (a *App) fileSearchResults(e *Env, gp *gitPanel, cwd string) {
	f := &gp.search
	ui.Text(live(a, f.status)).Role(ui.RoleStatus).Style(fontSize(12), s.PaddingX(8), s.PaddingBottom(4), s.NoShrink(true), s.TextColor(live(a, func() s.Color {
		if f.err != "" {
			return s.Palette.Danger
		}
		return s.Palette.TextMuted
	})))
	ui.Show(live(a, func() bool { return f.badRegex }), func() {
		ui.Text("Not a valid regular expression, so this looks for the text as typed.").Style(fontSize(12), s.PaddingX(8), s.PaddingBottom(4), s.NoShrink(true), s.TextColor(s.Palette.Warning))
	})
	ui.DynamicOn(live(a, f.mode.Get), func(mode int) {
		if mode == searchNames {
			a.fileNameResults(e, gp, cwd)
		} else {
			a.foundLineResults(e, gp, cwd)
		}
	})
}

// foundLineResults lists the lines found, by file.
func (a *App) foundLineResults(e *Env, gp *gitPanel, cwd string) {
	f := &gp.search
	list := ui.List(live(a, func() []foundLine { return f.rows }), func(l foundLine) string {
		return fmt.Sprint(l.spot.line, " ", l.path)
	}, func(l foundLine, r ui.ListRow) {
		if l.count > 0 {
			foundFile(l)
			return
		}
		picked := func() bool { return f.pick.Get() == r.Index() }
		ui.ButtonBase().Label(fmt.Sprintf("%s line %d", l.path, l.spot.line)).
			Style(s.Gap(8), s.Padding(4, 8), s.Radius(8), s.Align(s.Center), s.Justify(s.Start), s.Width(s.Fill), lit(picked, s.Palette.SurfacePressed, s.Palette.SurfaceHover)).
			Children(func() {
				ui.Text(fmt.Sprint(l.spot.line)).Style(fontSize(12), s.Font("monospace"), s.TextColor(pal.subtle), s.MinWidth(32), s.TextAlign(s.End), s.NoShrink(true))
				spans := make([]ui.Span, len(l.parts))
				for i, p := range l.parts {
					spans[i].Text = p.text
					if p.found {
						spans[i].Style = s.Of(s.Background(foundBg), s.Radius(2))
					}
				}
				ui.Spans(spans).Style(fontSize(12), s.Font("monospace"), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0))
			}).
			OnClick(a.do(func() {
				f.pick.Set(r.Index())
				a.openFound(e, gp, cwd, l)
			}))
	}).Header(func(l foundLine) bool { return l.count > 0 })
	f.list = list
	list.Style(s.Grow(1), s.Shrink(1), s.MinHeight(0)).FocusGroup(ui.Vertical).TrackScroll(f.scroll)
}

// foundBg marks the found text.
var foundBg = s.LightDark(s.RGBA(250, 204, 21, 0.45), s.RGBA(250, 204, 21, 0.3))

// foundFile heads the lines found in a file: its name, then its folder.
func foundFile(l foundLine) {
	dir, name := path.Split(l.path)
	ui.Row().Style(s.Gap(6), s.Padding(8, 8, 4, 8), s.Align(s.Center), s.Background(s.Palette.Background)).Children(func() {
		fileIcon(fileIconFor(l.path))
		ui.Text(name).Style(fontSize(13), s.FontWeight(600), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
		ui.Text(cmp.Or(strings.TrimSuffix(dir, "/"), " ")).Style(fontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0))
		ui.Text(fmt.Sprint(l.count)).Style(fontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
	})
}
