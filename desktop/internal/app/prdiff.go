package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// prDiff is the diff of the open pull request, read a page of files at a time.
type prDiff struct {
	files   []*prFile
	omitted []string // too large for the host to send
	cursor  string   // where the next page starts
	sha     string   // the commit it was read at
	seq     int      // the newest request; replies to earlier ones are dropped
	loading bool
	loaded  bool
	err     string
	file    string // the file shown, "" for the list
	thread  string // the thread to show it at
}

// prFile is a file of the diff, with the numbers of the lines in its texts:
// the viewer counts only the lines of the patch.
type prFile struct {
	patch      editor.FilePatch
	adds, dels int
	old, new   []patchLine // by the viewer's line
}

func newPRFile(p editor.FilePatch) *prFile {
	x := indexPatch(p)
	f := &prFile{patch: p, adds: x.adds, dels: x.dels}
	for _, i := range x.old {
		f.old = append(f.old, x.lines[i])
	}
	for _, i := range x.new {
		f.new = append(f.new, x.lines[i])
	}
	return f
}

func (f *prFile) path() string {
	if f.patch.NewName != "" {
		return f.patch.NewName
	}
	return f.patch.OldName
}

func (f *prFile) change() string {
	switch {
	case f.patch.OldName == "":
		return "new"
	case f.patch.NewName == "":
		return "deleted"
	case f.patch.OldName != f.patch.NewName:
		return "rename-pure"
	}
	return ""
}

// at finds a line of the file in the viewer.
func (f *prFile) at(line int, side string) (editor.DiffSide, int, bool) {
	in, lines, number := editor.DiffNew, f.new, func(l patchLine) int { return l.new }
	if side == "left" {
		in, lines, number = editor.DiffOld, f.old, func(l patchLine) int { return l.old }
	}
	i := slices.IndexFunc(lines, func(l patchLine) bool { return line > 0 && number(l) == line })
	return in, i, i >= 0
}

// lineDraft is a comment on a line that goes with the user's next review.
type lineDraft struct {
	id            int
	path, oldPath string
	line          patchLine
	side          string
	sha           string // the commit it was written on
	text          *ui.Signal[string]
}

func (l *lineDraft) number() int {
	if l.side == "left" {
		return l.line.old
	}
	return l.line.new
}

// wire is the comment as a PullRequestReviewCommentDraft.
func (l *lineDraft) wire() map[string]any {
	position := map[string]any{"kind": "context", "oldLine": l.line.old, "newLine": l.line.new, "side": l.side}
	switch {
	case l.line.old == 0:
		position = map[string]any{"kind": "added", "newLine": l.line.new}
	case l.line.new == 0:
		position = map[string]any{"kind": "deleted", "oldLine": l.line.old}
	}
	out := map[string]any{"path": l.path, "position": position, "body": l.text.Peek()}
	if l.oldPath != "" {
		out["oldPath"] = l.oldPath
	}
	return out
}

// written are the comments on lines that say something.
func (dr *prDrafts) written() []*lineDraft {
	return slices.DeleteFunc(slices.Clone(dr.lines), func(l *lineDraft) bool { return blank(l.text.Peek()) })
}

// count is how many written has, for a binding.
func (dr *prDrafts) count() int {
	n := 0
	for _, l := range dr.lines {
		if !blank(l.text.Get()) {
			n++
		}
	}
	return n
}

func (dr *prDrafts) line(id int) *lineDraft {
	for _, l := range dr.lines {
		if l.id == id {
			return l
		}
	}
	return nil
}

func (dr *prDrafts) drop(id int) {
	dr.lines = slices.DeleteFunc(slices.Clone(dr.lines), func(l *lineDraft) bool { return l.id == id })
}

type prDiffResult struct {
	Patch   string `json:"patch"`
	Next    string `json:"nextCursor"`
	Omitted []struct {
		Path string `json:"path"`
	} `json:"omittedFileStats"`
	files []*prFile
}

// maxDiffBytes is far above what a host sends for one page.
const maxDiffBytes = 64 << 20

// fetchPRDiff reads a page of the diff, which the server offers over HTTP only.
func (a *App) fetchPRDiff(ctx context.Context, e *Env, input map[string]any) (prDiffResult, error) {
	var res prDiffResult
	if a.opts.HTTP == nil {
		return res, errors.New("no HTTP client")
	}
	body, err := json.Marshal(input)
	if err != nil {
		return res, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSuffix(e.cred.HTTPBase, "/")+"/api/pull-requests/diff", bytes.NewReader(body))
	if err != nil {
		return res, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+e.cred.AccessToken)
	resp, err := a.opts.HTTP.Do(req)
	if err != nil {
		return res, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxDiffBytes))
	if err != nil {
		return res, err
	}
	if resp.StatusCode != http.StatusOK {
		var why struct{ Detail, Requirement, Message string }
		_ = json.Unmarshal(raw, &why)
		return res, errors.New(firstNonEmpty(why.Detail, why.Requirement, why.Message, "The server answered "+resp.Status))
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return res, err
	}
	patches, err := editor.ParsePatch(res.Patch)
	for _, p := range patches {
		res.files = append(res.files, newPRFile(p))
	}
	return res, err
}

// loadPRDiff reads the diff from its start, or the page after what is loaded.
func (a *App) loadPRDiff(e *Env, projectID string, more bool) {
	pp := a.getPRPanel(e, projectID)
	if pp.selected == nil {
		return
	}
	df := &pp.diff
	df.seq++
	seq := df.seq
	df.loading, df.err = true, ""
	if pp.detail != nil && !more {
		df.sha = pp.detail.HeadSha
	}
	input := prRef(pp.selected)
	if more {
		input["cursor"] = df.cursor
	}
	later(a, func(ctx context.Context) (prDiffResult, error) { return a.fetchPRDiff(ctx, e, input) }, func(res prDiffResult, err error) {
		if seq != df.seq {
			return
		}
		df.loading = false
		if err != nil {
			df.err = "The changes could not be loaded: " + friendly(err)
			return
		}
		if !more {
			df.files, df.omitted = nil, nil
		}
		df.loaded, df.cursor = true, res.Next
		df.files = append(slices.Clone(df.files), res.files...)
		for _, f := range res.Omitted {
			df.omitted = append(df.omitted, f.Path)
		}
	})
}

// followPRHead reads a diff again that is of an older commit than the detail.
func (a *App) followPRHead(e *Env, projectID string) {
	pp := a.getPRPanel(e, projectID)
	if (pp.diff.loaded || pp.diff.loading) && pp.diff.sha != pp.detail.HeadSha {
		a.loadPRDiff(e, projectID, false)
	}
}

// showPRTab has the tab chosen find what it shows.
func (a *App) showPRTab(e *Env, projectID string) {
	pp := a.getPRPanel(e, projectID)
	if pp.tab.Peek() == 1 && !pp.diff.loaded && !pp.diff.loading {
		a.loadPRDiff(e, projectID, false)
	}
}

func (a *App) showInPRDiff(e *Env, projectID string, t *prThread) {
	pp := a.getPRPanel(e, projectID)
	pp.diff.file, pp.diff.thread = t.Path, t.ID
	pp.reviewOpen = false
	pp.tab.Set(1)
	a.showPRTab(e, projectID)
}

// prChanges is the Changes tab: the files, one's diff, or the review that the
// comments written there go with.
func (a *App) prChanges(e *Env, pp *prPanel, projectID string, d func() *prDetail) {
	df := &pp.diff
	column := ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinHeight(0))
	column.Children(func() { a.prChangesBody(e, pp, projectID, d, df) })
}

func (a *App) prChangesBody(e *Env, pp *prPanel, projectID string, d func() *prDetail, df *prDiff) {
	ui.DynamicOn(live(a, func() string {
		switch {
		case pp.reviewOpen && len(d().offeredVerdicts()) > 0:
			return "review"
		case df.file != "":
			return "file"
		}
		return "files"
	}), func(part string) {
		switch part {
		case "review":
			ui.ScrollView().Style(style.Grow(1), style.Shrink(1), style.MinHeight(0)).Children(func() {
				ui.Column().Style(style.Padding(12, 16)).Children(func() { a.prReviewComposer(e, pp, projectID, d) })
			})
			return
		case "file":
			scrollWhenShort(260, func() { a.prFileView(e, pp, projectID, d) })
		default:
			ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinHeight(0), style.Padding(8, 16, 12, 16), style.Gap(8)).Children(func() {
				a.prFileList(e, pp, projectID)
			})
		}
		waiting := live(a, func() int { return pp.draft.count() })
		ui.Show(func() bool { return waiting() > 0 }, func() {
			ui.Row().Style(style.Gap(8), style.Padding(12, 16), style.Align(style.Center), style.NoShrink(true),
				style.BorderWidth(1, 0, 0, 0), style.BorderColor(style.Palette.Border)).Children(func() {
				prNote(func() string { return fmt.Sprintf("%d comment%s not sent yet", waiting(), plural(waiting())) })
				ui.Spacer()
				mainButton("Finish review…").OnClick(a.do(func() { pp.reviewOpen = true }))
			})
		})
	})
}

// scrollWhenShort fills the room there is, and scrolls in a panel too short for
// a diff to be read.
func scrollWhenShort(least float32, children func()) {
	view := ui.ScrollView().Style(style.Grow(1), style.Shrink(1), style.MinHeight(0))
	size := view.Size()
	view.Children(func() {
		ui.Column().Style(style.Height(func() float32 { return max(size.Get().Height, least) }), style.Gap(8)).Children(children)
	})
}

// prDiffProblem says why the diff did not load; the refresh turns as it does.
func (a *App) prDiffProblem(pp *prPanel) {
	failure := live(a, func() string { return pp.diff.err })
	ui.Show(func() bool { return failure() != "" }, func() {
		ui.Text(failure).Style(textSmall, style.TextColor(style.Palette.Danger))
	})
}

// prFileRow is a file in the list, comparable so that rows stay.
type prFileRow struct {
	path, change         string
	adds, dels, comments int
}

func (a *App) prFileList(e *Env, pp *prPanel, projectID string) {
	df := &pp.diff
	a.prDiffProblem(pp)
	rows := live(a, func() []prFileRow {
		comments := map[string]int{}
		if pp.activity != nil {
			for _, t := range pp.activity.ReviewThreads {
				if !t.IsResolved {
					comments[t.Path]++
				}
			}
		}
		for _, l := range pp.draft.lines {
			comments[l.path]++
		}
		out := make([]prFileRow, len(df.files))
		for i, f := range df.files {
			out[i] = prFileRow{f.path(), f.change(), f.adds, f.dels, comments[f.path()]}
		}
		return out
	})
	ui.Show(live(a, func() bool { return df.loaded && len(df.files) == 0 && !df.loading }), func() { prNote("No changes to show.") })
	ui.List(rows, func(f prFileRow) string { return f.path }, func(f prFileRow, _ ui.ListRow) {
		listRow(f.path).
			Style(style.Height(scaled(32))).
			Children(func() {
				prChangeMark(f.change)
				ui.Text(f.path).Style(style.Font(monoFont), textSmall, style.Grow(1), style.Shrink(1), style.MinWidth(0), style.SingleLine(true))
				if f.comments > 0 {
					ui.Icon(iconMessageCircle).Style(iconSize(12), style.TextColor(style.Palette.TextMuted))
					prNote(fmt.Sprint(f.comments))
				}
				if f.adds > 0 {
					ui.Textf("+%d", f.adds).Style(textSmall, style.Font(monoFont), style.TextColor(style.Palette.Success))
				}
				if f.dels > 0 {
					ui.Textf("-%d", f.dels).Style(textSmall, style.Font(monoFont), style.TextColor(style.Palette.Danger))
				}
			}).
			OnClick(a.do(func() { df.file, df.thread = f.path, "" }))
	}).Style(style.Grow(1), style.Shrink(1), style.MinHeight(0))
	left := live(a, func() string { return strings.Join(df.omitted, ", ") })
	ui.Show(func() bool { return left() != "" }, func() {
		prNote(func() string { return "Too large to show here: " + left() })
	})
	ui.Show(live(a, func() bool { return df.cursor != "" }), func() {
		ui.Row().Children(func() {
			normalButton("Show more files").Disabled(live(a, func() bool { return df.loading })).
				OnClick(a.do(func() { a.loadPRDiff(e, projectID, true) }))
		})
	})
}

func prChangeMark(change string) {
	ui.Text(changeLabel(change)).Style(textSmall, style.FontWeight(600), style.TextColor(func() style.Color {
		return changeColor(ui.Current().Theme(), change)
	}))
}

func (a *App) prFileView(e *Env, pp *prPanel, projectID string, d func() *prDetail) {
	df := &pp.diff
	back := a.do(func() { df.file, df.thread = "", "" })
	place := live(a, func() string {
		if n := len(df.files); n > 0 {
			if i := slices.IndexFunc(df.files, func(f *prFile) bool { return f.path() == df.file }); i >= 0 {
				return fmt.Sprintf("%d of %d", i+1, n)
			}
		}
		return ""
	})
	panelBackRow(back, func() {
		backButton("Back to files").OnClick(back)
		ui.Text(live(a, func() string { return df.file })).Selectable().Style(style.Font(monoFont), textSmall, style.Grow(1), style.Shrink(1), style.MinWidth(0), style.SingleLine(true))
		ui.Show(func() bool { return place() != "" }, func() {
			ui.Text(place).Style(textSmall, style.TextColor(style.Palette.TextMuted), style.NoWrap(true), style.NoShrink(true))
		})
	})
	ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinHeight(0), style.Padding(8, 16, 12, 16), style.Gap(8)).Children(func() {
		a.prDiffProblem(pp)
		ui.DynamicOn(live(a, func() *prFile {
			for _, f := range df.files {
				if f.path() == df.file {
					return f
				}
			}
			return nil
		}), func(f *prFile) {
			switch {
			case f == nil:
				ui.Show(live(a, func() bool { return df.loaded && !df.loading }), func() {
					prNote("This file is not among the changes loaded so far.")
				})
			case len(f.patch.Hunks) == 0:
				prNote("There are no lines to show: the file is binary, or only its name changed.")
			default:
				a.prFileDiff(e, pp, projectID, d, f)
			}
		})
	})
}

// prFileDiff shows a file's diff with the review threads and the user's own
// comments under their lines.
func (a *App) prFileDiff(e *Env, pp *prPanel, projectID string, d func() *prDetail, f *prFile) {
	unplaced := live(a, func() int {
		n := 0
		if pp.activity != nil {
			for _, t := range pp.activity.ReviewThreads {
				if _, _, ok := f.at(t.Line, t.Side); t.Path == f.path() && !ok {
					n++
				}
			}
		}
		return n
	})
	ui.Show(func() bool { return unplaced() > 0 }, func() {
		prNote(func() string {
			n := unplaced()
			return fmt.Sprintf("%d review thread%s here %s on lines that are not in this diff. See the overview.", n, plural(n), map[bool]string{true: "is", false: "are"}[n == 1])
		})
	})
	ui.Show(live(a, func() bool { return d().canCommentOnLines() }), func() {
		prNote("Click a line's number to comment on it.")
	})

	st := &editor.DiffState{Layout: editor.DiffUnified, ContextLines: 3, ExpansionLines: 100, Wrap: !a.prefs.NoWrap, Font: codeFont()}
	st.SetPatch(f.patch)
	const threadNote, draftNote = "thread ", "draft "
	heights := map[any]float32{}
	notes := func() []editor.DiffAnnotation {
		var out []editor.DiffAnnotation
		add := func(key string, line int, side string) {
			in, i, ok := f.at(line, side)
			if !ok {
				return
			}
			h := heights[key]
			if h == 0 { // until it was laid out
				h = 90
			}
			out = append(out, editor.DiffAnnotation{Side: in, Line: i, Height: h, Key: key})
		}
		if pp.activity != nil {
			for _, t := range pp.activity.ReviewThreads {
				if t.Path == f.path() {
					add(threadNote+t.ID, t.Line, t.Side)
				}
			}
		}
		for _, l := range pp.draft.lines {
			if l.path == f.path() {
				add(fmt.Sprint(draftNote, l.id), l.number(), l.side)
			}
		}
		return out
	}
	st.RenderAnnotation = func(n editor.DiffAnnotation) {
		key := n.Key.(string)
		box := ui.Column().Style(style.Padding(4, 8, 8, 8), style.Shrink(0)).Children(func() {
			if id, ok := strings.CutPrefix(key, threadNote); ok {
				a.prThreadCard(e, pp, projectID, d, id, true)
				return
			}
			for _, l := range pp.draft.lines {
				if key == fmt.Sprint(draftNote, l.id) {
					a.prLineDraft(pp, l, false)
				}
			}
		})
		size := box.Size()
		ui.Watch(func() float32 { return size.Get().Height }, func(h, _ float32) {
			if h > 0 && heights[key] != h {
				heights[key] = h
				st.Annotations = notes()
				st.Refresh()
			}
		})
	}
	ui.WatchFunc(live(a, notes), func(now, _ []editor.DiffAnnotation) {
		st.Annotations = now
		st.Refresh()
	}, func(x, y []editor.DiffAnnotation) bool { return slices.Equal(x, y) })

	comment := func(r editor.DiffLineRange) {
		if !d().canCommentOnLines() || pp.writing {
			return
		}
		side, lines := "right", f.new
		if r.Side == editor.DiffOld {
			side, lines = "left", f.old
		}
		if r.End < len(lines) {
			a.commentOnLine(pp, f, lines[r.End], side)
			a.changed()
		}
	}
	st.OnGutterButton = comment
	st.LineSelection = true // also for deleted lines, which get no gutter button
	st.OnLineSelection = func(r editor.DiffLineRange) {
		if _, ok := st.SelectedLines(); ok {
			st.SetSelectedLines(editor.DiffLineRange{}, false)
			comment(r)
		}
	}
	editor.DiffView(st).Style(style.Grow(1), style.Shrink(1), style.MinHeight(0), style.Width(style.Fill), style.Radius(8), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Overflow(style.Clip))
	followCodeFont(&st.Font, st.Refresh)
	followCodeColors(&st.Theme, st.Refresh)
	if t := pp.thread(pp.diff.thread); t != nil {
		if side, i, ok := f.at(t.Line, t.Side); ok {
			ui.Current().After(0, func() { st.SetScrollY(max(st.LineTop(side, i)-40, 0)) })
		}
	}
}

// commentOnLine starts a comment on a line, unless there is one already.
func (a *App) commentOnLine(pp *prPanel, f *prFile, line patchLine, side string) {
	dr := pp.draft
	for _, l := range dr.lines {
		if l.path == f.path() && l.line == line && l.side == side {
			return
		}
	}
	dr.nextLine++
	l := &lineDraft{id: dr.nextLine, path: f.path(), line: line, side: side, sha: pp.diff.sha, text: ui.NewSignal("")}
	if f.patch.OldName != "" && f.patch.OldName != l.path {
		l.oldPath = f.patch.OldName
	}
	dr.lines = append(slices.Clone(dr.lines), l)
}

// prLineDraft is the box a comment on a line is written in. In the review it
// names its line; in the diff it is under it.
func (a *App) prLineDraft(pp *prPanel, l *lineDraft, named bool) {
	ui.Column().Style(style.Gap(8), style.Padding(12), style.Radius(12), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Background(style.Palette.Surface)).Children(func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			if named {
				ui.Text(linePlace(l.path, l.number(), l.side)).Style(textSmall, style.Font(monoFont), style.TextColor(style.Palette.TextMuted), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.SingleLine(true))
			} else {
				ui.Text("You, not sent yet").Style(textSmall, semibold, style.TextColor(style.Palette.Text), style.NoWrap(true))
				ui.Text("Goes with your review").Style(textSmall, style.TextColor(style.Palette.TextMuted), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.SingleLine(true))
			}
			iconButton(iconX, "Remove this comment").Disabled(live(a, func() bool { return pp.writing })).
				OnClick(a.do(func() { pp.draft.drop(l.id) }))
		})
		if named && !blank(l.line.text) {
			ui.Text(strings.TrimSpace(l.line.text)).Style(style.Font(monoFont), textSmall, style.SingleLine(true))
		}
		area := areaField(l.text).Placeholder("Comment on this line…").Lines(2, 8).Label("Comment on line " + fmt.Sprint(l.number())).
			Disabled(live(a, func() bool { return pp.writing }))
		if !named && blank(l.text.Peek()) {
			area.AutoFocus()
		}
	})
}

// prLineDrafts lists the comments on lines in the review they go with.
func (a *App) prLineDrafts(pp *prPanel, d func() *prDetail) {
	ui.For(live(a, func() []int {
		var ids []int
		for _, l := range pp.draft.lines {
			ids = append(ids, l.id)
		}
		return ids
	}), func(id int) int { return id }, func(id int) {
		if l := pp.draft.line(id); l != nil {
			a.prLineDraft(pp, l, true)
		}
	})
	ui.Show(live(a, func() bool {
		return slices.ContainsFunc(pp.draft.lines, func(l *lineDraft) bool { return l.sha != d().HeadSha })
	}), func() {
		ui.Text("There are new commits since you wrote some of these. Check that each is still on the right line.").
			Style(textSmall, style.TextColor(style.Palette.Warning))
	})
}
