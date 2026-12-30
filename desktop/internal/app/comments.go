package app

import (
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

	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// diffComment is a comment on lines of a diff that goes with a draft. Its
// text lives in the signal, the rest as it was written.
type diffComment struct {
	state.ReviewComment // but for its text
	text                *ui.Signal[string]
}

func newDiffComment(c state.ReviewComment) diffComment {
	text := c.Text
	c.Text = ""
	return diffComment{c, ui.NewSignal(text)}
}

func (c diffComment) record() state.ReviewComment {
	r := c.ReviewComment
	r.Text = strings.TrimSpace(c.text.Peek())
	return r
}

// written are the comments that say something, as they are sent.
func written(comments []diffComment) []state.ReviewComment {
	var out []state.ReviewComment
	for _, c := range comments {
		if r := c.record(); r.Text != "" || r.PullRequest() {
			out = append(out, r)
		}
	}
	return out
}

// hasWritten reports a comment to send; bindings follow what is typed.
func hasWritten(comments []diffComment) bool {
	found := false
	for _, c := range comments {
		found = !blank(c.text.Get()) || c.PullRequest() || found // reads every one
	}
	return found
}

// withComments is text with a link to each comment after it, without which
// the agent does not see them.
func withComments(comments []state.ReviewComment, text string) string {
	if len(comments) == 0 {
		return text
	}
	links := make([]string, len(comments))
	for i, c := range comments {
		links[i] = c.Link()
	}
	if text == "" {
		return strings.Join(links, "\n")
	}
	return text + "\n\n" + strings.Join(links, "\n")
}

// commentContext is a message's context holding the comments, nil without.
func commentContext(comments []state.ReviewComment) map[string]any {
	if len(comments) == 0 {
		return nil
	}
	records := make([]any, len(comments))
	for i, c := range comments {
		records[i] = c.Record()
	}
	return map[string]any{"version": 1, "records": records}
}

func utf16Length(s string) int { return len(utf16.Encode([]rune(s))) }

// overCommentLimit says why the server would drop or refuse the comments, or "".
func overCommentLimit(comments []diffComment) string {
	if len(comments) > state.MaxContextRecords {
		return fmt.Sprintf("A message takes up to %d comments. Remove some to send it.", state.MaxContextRecords)
	}
	for _, c := range comments {
		if utf16Length(strings.TrimSpace(c.text.Get())) > state.MaxReviewCommentText {
			return fmt.Sprintf("The comment on %s is over %s characters. Shorten it to send it.", c.FilePath, thousands(state.MaxReviewCommentText))
		}
	}
	return ""
}

// commentPlace names where a comment is, as "main.go · +12 to +15".
func commentPlace(c state.ReviewComment) string {
	if c.PullRequest() {
		return c.SectionTitle
	}
	return c.FilePath + " · " + c.RangeLabel
}

// The diffs of the changes panel, as comments name them.
const (
	sectionWorking = "git:working-tree"
	sectionBranch  = "git:branch-range"
	sectionThread  = "thread"
)

// section names the diff the panel shows.
func (gp *gitPanel) section() (id, title string) {
	switch gp.source {
	case "thread":
		return sectionThread, "This thread"
	case "branch":
		base := shortRef(firstNonEmpty(gp.baseRef, gp.resolvedBaseRef))
		return sectionBranch, "Branch vs " + firstNonEmpty(base, "the default branch")
	}
	return sectionWorking, "Working tree"
}

// sectionDiff is a section's diff and whether it is all there to compare with.
func (gp *gitPanel) sectionDiff(id string) (diff string, known, cut bool) {
	switch id {
	case sectionThread:
		return gp.turnDiffText, gp.turnDiffLoaded && !gp.turnDiffLoading, false
	case sectionBranch:
		return gp.branchDiffText, gp.branchDiffLoaded && !gp.branchDiffLoading, gp.branchDiffTruncated
	case sectionWorking:
		return gp.diffText, gp.diffLoaded && !gp.diffLoading, gp.diffTruncated
	}
	return "", false, false
}

// sectionFiles are a section's files, numbered once for each diff.
type sectionFiles struct {
	diff  string
	files map[string]*patchIndex
}

// fileIndex numbers the lines of a file in a section's diff, nil if the file
// is not in it.
func (gp *gitPanel) fileIndex(id, diff, file string) *patchIndex {
	if gp.indexes == nil {
		gp.indexes = map[string]*sectionFiles{}
	}
	sf := gp.indexes[id]
	if sf == nil || sf.diff != diff {
		sf = &sectionFiles{diff: diff, files: map[string]*patchIndex{}}
		gp.indexes[id] = sf
	}
	x, ok := sf.files[file]
	if ok {
		return x
	}
	for _, f := range parseUnifiedDiff(diff) {
		if f.Path() != file {
			continue
		}
		if patches, err := editor.ParsePatch(f.RawDiff()); err == nil && len(patches) > 0 {
			x = indexPatch(patches[0])
		}
		break
	}
	sf.files[file] = x
	return x
}

// markStaleComments notes which comments of the composer on screen are on
// lines that the loaded diffs no longer have. What is not loaded keeps its
// mark.
func (a *App) markStaleComments() {
	key, ok := a.composing()
	if !ok || a.page != pageThread || len(a.comments[key]) == 0 {
		return
	}
	gp := a.gitPanels[a.gitPanelKey(a.env(a.envID))]
	if gp == nil {
		return
	}
	for _, c := range a.comments[key] {
		diff, known, cut := gp.sectionDiff(c.SectionID)
		if !known || c.PullRequest() {
			continue
		}
		x := gp.fileIndex(c.SectionID, diff, c.FilePath)
		if x == nil && cut {
			continue
		}
		if x.matches(c.StartIndex, c.EndIndex, c.Diff) {
			delete(a.staleComments, c.ContextID)
		} else {
			a.staleComments[c.ContextID] = true
		}
	}
}

func (a *App) comment(key, id string) (diffComment, bool) {
	for _, c := range a.comments[key] {
		if c.ContextID == id {
			return c, true
		}
	}
	return diffComment{}, false
}

// dropComments removes these comments, keeping any written since.
func (a *App) dropComments(key string, gone []string) {
	a.comments[key] = slices.DeleteFunc(slices.Clone(a.comments[key]), func(c diffComment) bool { return slices.Contains(gone, c.ContextID) })
	if len(a.comments[key]) == 0 {
		delete(a.comments, key)
	}
	for _, id := range gone {
		delete(a.staleComments, id)
	}
}

// closeCommentBox closes the box under a diff's line, dropping a comment left
// empty.
func (a *App) closeCommentBox() {
	id := a.commentBox
	a.commentBox = ""
	for key := range a.comments {
		if c, ok := a.comment(key, id); ok && blank(c.text.Peek()) {
			a.dropComments(key, []string{id})
		}
	}
}

// commentOn starts a comment on lines of the file shown, or opens the one
// those lines have already.
func (a *App) commentOn(e *Env, gp *gitPanel, fd *parsedFileDiff, r editor.DiffLineRange) {
	e.lock()
	readOnly := a.readOnly(e)
	e.unlock()
	if readOnly {
		a.toast = readOnlyText
		return
	}
	x := gp.diffIndex
	if x == nil || r.Start < 0 || r.End >= len(x.side(r.Side)) {
		return
	}
	start, end := x.side(r.Side)[r.Start], x.side(r.Side)[r.End]
	key := a.draftKey(e)
	if a.isSending(key) {
		a.toast = "Wait for the message on its way, then comment."
		return
	}
	id, title := gp.section()
	excerpt := x.excerpt(start, end)
	for _, c := range a.comments[key] {
		if c.SectionID == id && c.FilePath == fd.Path() && c.StartIndex == start && c.EndIndex == end && c.Diff == excerpt {
			a.closeCommentBoxBut(c.ContextID)
			a.commentBox = c.ContextID
			return
		}
	}
	switch {
	case utf16Length(excerpt) > state.MaxReviewCommentDiff:
		a.toast = "That selection is too long to comment on. Select fewer lines."
		return
	case len(a.comments[key]) >= state.MaxContextRecords:
		a.toast = fmt.Sprintf("A message takes up to %d comments.", state.MaxContextRecords)
		return
	}
	a.closeCommentBoxBut("")
	label := x.rangeLabel(start, end)
	c := newDiffComment(state.ReviewComment{
		ContextID: session.NewID(), Label: state.ContextLabel(path.Base(fd.Path()) + " " + label),
		SectionID: id, SectionTitle: title, FilePath: fd.Path(),
		StartIndex: start, EndIndex: end, RangeLabel: label, Diff: excerpt, FenceLanguage: "diff",
	})
	a.comments[key] = append(slices.Clone(a.comments[key]), c)
	a.commentBox = c.ContextID
}

// selectDiff shows a file's diff in the changes panel, or its files for "".
func (a *App) selectDiff(gp *gitPanel, file string) {
	a.closeCommentBox()
	gp.selectedFile = file
}

func (a *App) closeCommentBoxBut(id string) {
	if a.commentBox != id {
		a.closeCommentBox()
	}
}

// jumpToComment shows the lines a comment is on.
func (a *App) jumpToComment(e *Env, c state.ReviewComment) {
	gp := a.getGitPanel(e)
	source := map[string]string{sectionWorking: "working", sectionThread: "thread", sectionBranch: "branch"}[c.SectionID]
	if source == "" {
		return
	}
	a.closeCommentBoxBut(c.ContextID)
	gp.view = 0
	gp.viewIdx.Set(0)
	gp.source = source
	gp.sourceIdx.Set(slices.Index(changesSources, source))
	gp.selectedFile = c.FilePath
	gp.jump = c.ContextID
	a.rightPanelOpen[a.gitPanelKey(e)] = true
	if diff, _, _ := gp.sectionDiff(c.SectionID); diff == "" {
		a.loadChangesSource(e, a.threadCwd(e, a.threadID))
	}
}

// draftComments shows the comments of a draft, each with its text.
func (a *App) draftComments(e *Env, key string) {
	ids := live(a, func() []string {
		var out []string
		for _, c := range a.comments[key] {
			out = append(out, c.ContextID)
		}
		return out
	})
	sending := live(a, func() bool { return a.isSending(key) })
	ui.Show(func() bool { return len(ids()) > 0 }, func() {
		ui.ScrollView().Style(s.MaxHeight(220)).Children(func() {
			ui.Column().Style(s.Gap(8)).Children(func() {
				ui.For(ids, func(id string) string { return id }, func(id string) {
					c, ok := a.comment(key, id)
					if !ok {
						return
					}
					place := commentPlace(c.ReviewComment)
					stale := live(a, func() bool { return a.staleComments[id] })
					ui.Row().Style(s.Gap(8), s.Align(s.Start)).Children(func() {
						ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(4), s.Padding(2, 0, 2, 10), s.BorderColor(s.Palette.Accent), s.BorderWidth(0, 0, 0, 2)).Children(func() {
							ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
								ui.ButtonBase().Label("Show "+place).Tooltip("Show these lines").
									Style(s.MinWidth(0), s.Padding(0, 4, 0, 0), s.Radius(4), s.Justify(s.Start), s.Hover(s.Background(s.Palette.SurfaceHover))).
									Children(func() {
										ui.Text(place).Style(fontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
									}).OnClick(a.do(func() { a.jumpToComment(e, c.ReviewComment) }))
								ui.Show(stale, func() {
									ui.Text("diff changed since").Style(fontSize(11), s.TextColor(s.Palette.Warning), s.NoWrap(true))
								})
							})
							if c.PullRequest() {
								return
							}
							in := ui.TextInputBase(c.text).OnSubmit(func() { a.refs.composer.Focus() })
							in.Placeholder("Write a comment to send it").Label("Comment on " + place).Disabled(sending)
							in.OnChange(a.autosaveDrafts)
							in.Style(caret, fontSize(13))
						})
						iconButton(iconX, "Remove the comment on "+place).Disabled(sending).
							OnClick(a.do(func() { a.dropComments(key, []string{id}) }))
					})
				})
			})
		})
	})
}

// sentComments shows the comments of a message.
func sentComments(comments func() []state.ReviewComment) {
	places := func() []int {
		out := make([]int, len(comments()))
		for i := range out {
			out[i] = i
		}
		return out
	}
	ui.For(places, func(i int) int { return i }, func(i int) {
		c := func() state.ReviewComment {
			if all := comments(); i < len(all) {
				return all[i]
			}
			return state.ReviewComment{}
		}
		isPR := func() bool { return c().PullRequest() }
		ui.Column().Style(s.Gap(4), s.Padding(8, 10), s.Radius(8), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Background(s.Palette.Surface)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Icon(iconMessageCircle).Style(fontSize(11), s.TextColor(s.Palette.TextMuted))
				ui.Text(func() string {
					if isPR() {
						return firstNonEmpty(c().RangeLabel, c().FilePath) + " · " + c().SectionTitle
					}
					return commentPlace(c())
				}).Selectable().Style(fontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.MinWidth(0))
			})
			ui.Show(func() bool { return !isPR() && c().Diff != "" }, func() {
				ui.Text(func() string { return excerptBody(c().Diff) }).Selectable().
					Style(breakLong(func() string { return excerptBody(c().Diff) }), s.Font("monospace"), fontSize(11), s.MaxLines(6))
			})
			ui.Show(func() bool { return !isPR() && c().Text != "" }, func() {
				ui.Text(func() string { return c().Text }).Selectable().Style(breakLong(func() string { return c().Text }))
			})
		})
	})
}

// excerptBody is an excerpt without its first hunk header. Later ones stay,
// to show where lines are left out.
func excerptBody(diff string) string {
	if head, rest, ok := strings.Cut(diff, "\n"); ok && strings.HasPrefix(head, "@@") {
		return rest
	}
	return diff
}

// userRecords reads the context records of a user message's turn item.
func userRecords(raw json.RawMessage) []json.RawMessage {
	var item struct {
		Context json.RawMessage `json:"context"`
	}
	_ = json.Unmarshal(raw, &item)
	return state.ContextRecords(item.Context)
}

// diffNotes keeps the panel's diff viewer showing the comments on its file:
// the lines marked, and under the last one the box of the comment being
// written, or a note that there is one.
func (a *App) diffNotes(e *Env, gp *gitPanel, fd *parsedFileDiff, st *editor.DiffState) {
	const notePrefix = "comment "
	heights := map[any]float32{}
	type shown struct {
		notes  []editor.DiffAnnotation
		marked []editor.DiffLineRange
	}
	current := func() (out shown) {
		x := gp.diffIndex
		if x == nil {
			return out
		}
		section, _ := gp.section()
		for _, c := range a.comments[a.draftKey(e)] {
			if c.SectionID != section || c.FilePath != fd.Path() || !x.matches(c.StartIndex, c.EndIndex, c.Diff) {
				continue
			}
			side, i, ok := x.place(c.EndIndex)
			if !ok {
				continue
			}
			key := notePrefix + c.ContextID
			h := heights[key]
			if h == 0 { // until it was laid out
				h = 30
				if a.commentBox == c.ContextID {
					h = 96
				}
			}
			out.notes = append(out.notes, editor.DiffAnnotation{Side: side, Line: i, Height: h, Key: key})
			out.marked = append(out.marked, x.shownRanges(c.StartIndex, c.EndIndex)...)
		}
		return out
	}
	apply := func() {
		now := current()
		st.Annotations = now.notes
		st.SetExtraSelectedLines(now.marked)
	}
	st.RenderAnnotation = func(n editor.DiffAnnotation) {
		key := n.Key.(string)
		id := strings.TrimPrefix(key, notePrefix)
		box := ui.Column().Style(s.Padding(4, 8, 6, 6), s.Shrink(0)).Children(func() {
			ui.DynamicOn(live(a, func() bool { return a.commentBox == id }), func(open bool) {
				c, ok := a.comment(a.draftKey(e), id)
				if !ok {
					return
				}
				if !open {
					ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Padding(2, 8)).Children(func() {
						ui.Icon(iconMessageCircle).Style(fontSize(11), s.TextColor(s.Palette.TextMuted))
						ui.Text(func() string { return "Comment: " + firstLine(c.text.Get(), "not written yet") }).
							Style(fontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.MinWidth(0))
					})
					return
				}
				a.commentBoxView(c)
			})
		})
		size := box.Size()
		ui.Watch(func() float32 { return size.Get().Height }, func(h, _ float32) {
			if h > 0 && heights[key] != h {
				heights[key] = h
				apply()
				st.Refresh()
			}
		})
	}
	ui.WatchFunc(live(a, current), func(now, _ shown) {
		st.Annotations = now.notes
		st.SetExtraSelectedLines(now.marked)
	}, func(x, y shown) bool { return slices.Equal(x.notes, y.notes) && slices.Equal(x.marked, y.marked) })
	ui.Watch(live(a, func() string { return gp.jump }), func(id, _ string) {
		c, ok := a.comment(a.draftKey(e), id)
		if !ok || c.FilePath != fd.Path() {
			return
		}
		gp.jump = ""
		if side, i, ok := gp.diffIndex.place(c.StartIndex); ok {
			ui.Current().After(0, func() { st.SetScrollY(max(st.LineTop(side, i)-40, 0)) })
		}
	})
}

// commentBoxView is the box a comment is written in, under its lines. What is
// typed is part of the draft at once.
func (a *App) commentBoxView(c diffComment) {
	done := a.do(func() {
		a.closeCommentBox()
		a.refs.composer.Focus()
	})
	ui.Column().Style(s.Gap(6), s.Padding(8, 10), s.Radius(8), s.Background(s.Palette.SurfaceHover)).Children(func() {
		area := ui.TextAreaBase(c.text)
		area.Style(breakLong(c.text.Get))
		area.Placeholder("What should change here?").Lines(2, 8).
			OnChange(a.autosaveDrafts).
			OnTextKey(func(k ui.TextKey) bool {
				if k.Mods == 0 && (k.Key == ui.KeyEnter || k.Key == ui.KeyEscape) {
					done()
					return true
				}
				return false
			}).
			Label("Comment on " + commentPlace(c.ReviewComment)).AutoFocus()
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text("Goes with your next message").Style(fontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.SingleLine(true))
			ui.Button("Remove").Style(fontSize(12), s.Padding(3, 10)).
				OnClick(a.do(func() {
					a.commentBox = ""
					a.dropComments(a.composerKey(), []string{c.ContextID})
				}))
			ui.Button("Done").Label("Keep the comment").Style(fontSize(12), s.Padding(3, 10)).OnClick(done)
		})
	})
}

// composerKey is the draft key of the composer on screen, "" without one.
func (a *App) composerKey() string {
	key, _ := a.composing()
	return key
}

// selectLines comments on the lines a drag over the numbers selected, once it
// is released.
func (a *App) selectLines(e *Env, gp *gitPanel, fd *parsedFileDiff, st *editor.DiffState) {
	c, waiting := ui.Current(), false
	var wait func()
	wait = func() {
		if st.DraggingLines() {
			c.After(30*time.Millisecond, wait)
			return
		}
		waiting = false
		if r, ok := st.SelectedLines(); ok {
			st.SetSelectedLines(editor.DiffLineRange{}, false)
			a.commentOn(e, gp, fd, r)
			a.changed()
		}
	}
	st.LineSelection = true // also for deleted lines, which get no gutter button
	st.OnLineSelection = func(editor.DiffLineRange) {
		if !waiting {
			waiting = true
			c.After(0, wait) // the drag starts after this
		}
	}
	st.OnGutterButton = func(r editor.DiffLineRange) {
		a.commentOn(e, gp, fd, r)
		a.changed()
	}
}
