package app

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// changesPanel is the thread's right-hand panel: a row of tabs, and below it
// the open tab's filters and content. Each thread keeps its own tab.
func (a *App) changesPanel(e *Env, w workplace) {
	gp := a.getGitPanel(e)

	ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
		a.panelTabRow(e, gp, w)
		ui.DynamicOn(gp.viewIdx.Get, func(i int) {
			switch panelTabs[i] {
			case panelPRs:
				a.prTab(e, w.projectID)
			case panelIssues:
				a.issueTab(e, w.projectID)
			case panelFiles:
				a.filesView(e, gp, w.cwd)
			case panelOutput:
				a.outputPane(e)
			default:
				a.changesView(e, gp, w.cwd)
			}
		})
	})
}

// panelView is one of the views of the right panel.
type panelView int

const (
	panelChanges panelView = iota
	panelPRs
	panelIssues
	panelFiles
	panelOutput
)

// panelTabs are the views in the order of the tab row.
var panelTabs = []panelView{panelChanges, panelPRs, panelIssues, panelFiles, panelOutput}

var panelTabNames = []string{"Changes", "PRs", "Issues", "Files", "Output"}

// panelNarrowW is the panel width under which the tabs sit closer.
const panelNarrowW = 320

// panelTabRow is the tabs, and the one refresh of whichever is open.
func (a *App) panelTabRow(e *Env, gp *gitPanel, w workplace) {
	row := ui.Row().Style(s.Height(scaled(40)), s.PaddingX(8), s.Align(s.Center), s.NoShrink(true), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border))
	size := row.Size()
	narrow := func() bool { width := size.Get().Width; return width > 0 && width < panelNarrowW }
	row.Children(func() {
		tabs := ui.TabsBase(gp.viewIdx)
		// A panel taking over a small window is narrower than the tabs.
		tabs.List.Style(s.Direction(s.Horizontal), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.AlignSelf(s.Stretch), s.Align(s.Stretch), s.Overflow(s.Scroll))
		tabs.List.Label("Panel views").Children(func() {
			for i, name := range panelTabNames {
				on := func() bool { return gp.viewIdx.Get() == i }
				tabs.Tab().Label(name).Style(s.Height(scaled(39)), s.Justify(s.Center), s.Align(s.Center), s.Dynamic(func() s.Attr {
					if narrow() {
						return s.PaddingX(6)
					}
					return s.PaddingX(8)
				})).Children(func() {
					ui.Text(name).Style(s.NoWrap(true), fontSize(13), s.LineHeight(18.0/13), s.Dynamic(func() s.Attr {
						if on() {
							return s.Of(s.FontWeight(600), s.TextColor(s.Palette.Text))
						}
						return s.Of(s.FontWeight(400), s.TextColor(s.Palette.TextMuted))
					}))
					// Over the row's border line.
					ui.Show(on, func() {
						ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Bottom(0), s.Height(2), s.Background(s.Palette.Accent))
					})
				})
			}
		})
		a.panelRefresh(e, gp, w)
	})
	ui.Watch(gp.viewIdx.Get, func(i, _ int) {
		if panelTabs[i] == gp.view { // not picked here
			return
		}
		a.showPanelView(e, gp, w.cwd, panelTabs[i])
		a.changed()
	})
}

// panelLoading reports that the open tab is reading what it shows.
func (a *App) panelLoading(e *Env, gp *gitPanel, projectID string) bool {
	switch gp.view {
	case panelPRs:
		if projectID == "" {
			return false
		}
		pp := a.getPRPanel(e, projectID)
		if pp.selected != nil {
			return pp.detailLoading || pp.activityLoading || pp.diff.loading
		}
		return pp.loading
	case panelIssues:
		if projectID == "" {
			return false
		}
		ip := a.getIssuePanel(e, projectID)
		if ip.selected != nil {
			return ip.detailLoading
		}
		return ip.loading
	case panelFiles:
		if gp.fileView.Path != "" {
			return gp.fileView.Loading
		}
		for _, on := range gp.treeLoading {
			if on {
				return true
			}
		}
		return gp.search.loading
	case panelOutput:
		return false
	}
	switch gp.source {
	case "thread":
		return gp.turnDiffLoading
	case "branch":
		return gp.branchDiffLoading
	}
	return gp.loading || gp.diffLoading
}

// refreshPanel reads again what the open tab shows.
func (a *App) refreshPanel(e *Env, gp *gitPanel, w workplace) {
	switch {
	case gp.view == panelChanges:
		a.refreshChanges(e, w.cwd)
	case gp.view == panelPRs && w.projectID != "":
		if pp := a.getPRPanel(e, w.projectID); pp.selected != nil {
			a.rereadPR(e, w.projectID)
		} else {
			a.reloadPRList(e, pp, w.projectID)
		}
	case gp.view == panelIssues && w.projectID != "":
		a.rereadIssues(e, w.projectID)
	case gp.view != panelFiles: // output streams
	case gp.fileView.Path != "":
		a.loadViewer(e, gp.fileView.fileSource)
	case !blank(gp.search.query.Peek()):
		a.searchFiles(e, gp, w.cwd)
	default:
		a.refreshFiles(e, w.cwd)
	}
}

// panelRefresh is the refresh of the tab row. Its icon turns while the open
// tab loads, and only then is there an animation at all.
func (a *App) panelRefresh(e *Env, gp *gitPanel, w workplace) {
	loading := live(a, func() bool { return a.panelLoading(e, gp, w.projectID) })
	// Output streams, so there is nothing to ask for.
	off := live(a, func() bool { return gp.view == panelOutput })
	ui.ButtonBase().Label("Refresh").Tooltip("Refresh").Disabled(off).
		Style(s.Width(scaled(28)), s.Height(scaled(28)), s.NoShrink(true), s.Radius(8), s.Align(s.Center), s.Justify(s.Center),
			s.Hover(s.Background(s.Palette.SurfaceHover)), s.Disabled(s.Opacity(0.4))).
		Children(func() {
			ui.DynamicOn(loading, func(on bool) {
				icon := ui.Icon(iconRefresh).Style(fontSize(16), s.TextColor(s.Palette.TextMuted))
				if on {
					turn := ui.Loop(time.Second, ui.Linear)
					icon.Style(ui.LivePose(func() s.Transform { return s.Transform{Rotate: turn.Get() * 360} }))
				}
			})
		}).
		OnClick(a.do(func() { a.refreshPanel(e, gp, w) }))
}

// setView turns the panel and its tabs to a view, keeping what is open in it.
func (gp *gitPanel) setView(view panelView) {
	gp.view = view
	gp.viewIdx.Set(slices.Index(panelTabs, view))
}

// showPanelView turns the panel to a view, at its start.
func (a *App) showPanelView(e *Env, gp *gitPanel, cwd string, view panelView) {
	gp.setView(view)
	a.selectDiff(gp, "")
	a.closeFile(gp)
	if view == panelChanges && !gp.needsChanges() {
		return
	}
	a.loadPanelView(e, cwd)
}

// loadPanelView loads what the panel's view shows, as it is opened or turned
// to. Render never loads; the loaders guard themselves against repeats.
func (a *App) loadPanelView(e *Env, cwd string) {
	gp := a.getGitPanel(e)
	switch gp.view {
	case panelChanges:
		a.loadChangesSource(e, cwd)
	case panelPRs:
		if id := a.threadProject(e); id != "" {
			a.loadPRList(e, id)
		}
	case panelIssues:
		if id := a.threadProject(e); id != "" {
			a.loadIssueList(e, id)
		}
	case panelFiles:
		if gp.treeChildren[""] == nil && !gp.treeLoading[""] {
			a.loadTreeFolder(e, cwd, "")
		}
	}
}

// needsChanges reports that the source was never read, or may be out of date.
func (gp *gitPanel) needsChanges() bool {
	if gp.changesStale {
		return true
	}
	switch gp.source {
	case "thread":
		return !gp.turnDiffLoaded
	case "branch":
		return !gp.branchDiffLoaded
	}
	return !gp.diffLoaded
}

// threadProject is the open thread's project.
func (a *App) threadProject(e *Env) string {
	e.lock()
	defer e.unlock()
	th, _ := e.summary(a.threadID)
	return th.ProjectID
}

// togglePanelTab is the header's PR and Issues buttons: they open the panel on
// their tab, and close it when that tab is what shows.
func (a *App) togglePanelTab(e *Env, view panelView) {
	gp, key, cwd := a.getGitPanel(e), a.gitPanelKey(e), a.threadCwd(e, a.threadID)
	if a.find.open && a.refs.panelCovers != nil && a.refs.panelCovers() {
		a.closeFind() // it has the panel's place
	} else if a.rightPanelOpen[key] && gp.view == view {
		a.toggleChangesPanel(e, cwd)
		return
	}
	a.rightPanelOpen[key] = true
	if gp.view != view {
		a.showPanelView(e, gp, cwd, view)
		return
	}
	a.loadPanelView(e, cwd)
}

// emptyState is what a tab shows without content: a line, and one of help.
func emptyState(title, help string) {
	ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Align(s.Center), s.Justify(s.Center), s.Gap(4), s.Padding(24)).Children(func() {
		ui.Text(title).Style(fontSize(13), s.LineHeight(18.0/13), s.TextAlign(s.Center))
		if help != "" {
			ui.Text(help).Style(fontSize(12), s.LineHeight(16.0/12), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center))
		}
	})
}

// panelButton is a text button in a filter row.
func panelButton(label string) ui.Element {
	return ui.Button(label).Style(s.Height(scaled(28)), s.Padding(0, 8), s.Radius(8), fontSize(13), s.NoShrink(true))
}

// filterRow holds a tab's filters, below the tabs.
func filterRow(children func()) {
	ui.Row().Style(s.MinHeight(scaled(40)), s.PaddingX(8), s.PaddingY(6), s.Gap(4), s.Align(s.Center), s.Wrap(true), s.NoShrink(true)).Children(children)
}

// changesSources are the values of gitPanel.source by the selector's index.
var changesSources = []string{"working", "thread", "branch"}

var changesSourceNames = []string{"Working tree", "This thread", "Branch"}

// changesView picks a source and shows its files, or the diff of one.
func (a *App) changesView(e *Env, gp *gitPanel, cwd string) {
	filterRow(func() {
		filterDropdown("Changes of", func() []string { return changesSourceNames },
			live(a, func() int { return slices.Index(changesSources, gp.source) }),
			func(i int) { a.do(func() { a.chooseSource(e, gp, cwd, i) })() })
		ui.Spacer()
		a.changesCounts(gp)
	})

	// Branch compares the merge base with the picked base branch to the
	// working tree, uncommitted and untracked files included.
	ui.Show(live(a, func() bool { return gp.source == "branch" }), func() { a.branchCompareRow(e, gp, cwd) })

	ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinHeight(scaled(80))).Children(func() { a.changesBody(e, gp, cwd) })
	ui.Show(live(a, func() bool { return gp.source == "working" && gp.isRepo }), func() { a.commitArea(e, gp, cwd) })
}

func (a *App) chooseSource(e *Env, gp *gitPanel, cwd string, i int) {
	if gp.source == changesSources[i] {
		return
	}
	gp.source = changesSources[i]
	a.selectDiff(gp, "")
	a.loadChangesSource(e, cwd)
}

// changesCounts is how many files the source changed, and by how much.
func (a *App) changesCounts(gp *gitPanel) {
	type counts struct{ files, added, removed int }
	now := live(a, func() counts {
		files := a.changesFiles(gp)
		c := counts{files: len(files)}
		if gp.source == "working" {
			c.added, c.removed = gp.insertions, gp.deletions
			return c
		}
		for _, f := range files {
			c.added += f.Insertions
			c.removed += f.Deletions
		}
		return c
	})
	ui.Show(func() bool { return now().files > 0 }, func() {
		ui.Row().Style(s.Gap(6), s.PaddingX(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.Text(func() string { n := now().files; return fmt.Sprintf("%d file%s", n, plural(n)) }).
				Style(fontSize(12), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
			ui.Show(func() bool { return now().added > 0 }, func() {
				ui.Text(func() string { return fmt.Sprintf("+%d", now().added) }).Style(fontSize(12), s.Font("monospace"), s.TextColor(s.Palette.Success))
			})
			ui.Show(func() bool { return now().removed > 0 }, func() {
				ui.Text(func() string { return fmt.Sprintf("-%d", now().removed) }).Style(fontSize(12), s.Font("monospace"), s.TextColor(s.Palette.Danger))
			})
		})
	})
}

// changesBody is the files of the source, or the diff of one.
func (a *App) changesBody(e *Env, gp *gitPanel, cwd string) {
	ui.DynamicOn(live(a, func() string {
		switch {
		case gp.selectedFile != "":
			return "diff"
		case len(a.changesFiles(gp)) > 0:
			return "files"
		}
		return ""
	}), func(part string) {
		switch part {
		case "diff":
			a.changesDiff(e, gp)
			return
		case "":
			ui.DynamicOn(live(a, gp.changesEmptyMessage), func(msg string) {
				if msg == "" {
					return
				}
				title, help, _ := strings.Cut(msg, "\n")
				emptyState(title, help)
			})
			return
		}
		// The list is of an older read when this one failed.
		stale := live(a, func() string {
			if gp.source != "working" {
				return ""
			}
			return gp.err
		})
		ui.Show(func() bool { return stale() != "" }, func() {
			ui.Text(stale).Selectable().Style(fontSize(12), s.TextColor(s.Palette.Danger), s.Padding(8, 16), s.NoShrink(true))
		})
		cutNotice(live(a, gp.cut), truncatedText)
		ui.Row().Style(s.PaddingX(16), s.PaddingBottom(4), s.NoShrink(true)).Children(func() {
			ui.SearchField(gp.fileFilter).Placeholder("Filter files").Label("Filter changed files").Style(s.Grow(1), s.Height(scaled(32)), s.Radius(8), fontSize(13))
		})
		shown := live(a, func() []changedFile { return gp.shownFiles(a.changesFiles(gp), gp.fileFilter.Get()) })
		ui.Show(func() bool { return len(shown()) == 0 }, func() {
			ui.Text("No files match.").Style(fontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(8, 16))
		})
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Padding(4, 8)).Children(func() {
			ui.List(shown, func(f changedFile) string { return f.Path }, func(f changedFile, _ ui.ListRow) {
				a.fileRow(e, gp, f)
			}).Style(s.Grow(1), s.Shrink(1), s.MinHeight(0)).TrackScroll(gp.listScroll)
		})
	})
}

// changesEmptyMessage says what was compared and what to do next, instead
// of the bare "No changes" the three scopes shared. "" while loading.
func (gp *gitPanel) changesEmptyMessage() string {
	if gp.loading || gp.diffLoading || gp.branchDiffLoading || gp.turnDiffLoading {
		return ""
	}
	switch gp.source {
	case "thread":
		if gp.turnDiffErr != "" {
			return gp.turnDiffErr
		}
		return "No changes from this thread yet.\nWhat its finished turns changed shows here."
	case "branch":
		if gp.branchDiffErr != "" {
			return gp.branchDiffErr
		}
		base := shortRef(cmp.Or(gp.baseRef, gp.resolvedBaseRef))
		if base == "" {
			base = "the default branch"
		}
		return "No changes vs " + base + ".\nChanges from the merge base show here, uncommitted files included."
	default:
		if gp.diffErr != "" {
			return gp.diffErr
		}
		if gp.err != "" {
			return gp.err
		}
		return "No uncommitted changes.\nYour edits against HEAD show here, new files included."
	}
}

// refreshFiles reloads the open folders in the tree view.
func (a *App) refreshFiles(e *Env, cwd string) {
	a.refreshFilesInto(e, a.getGitPanel(e), cwd)
}

func (a *App) refreshFilesInto(e *Env, gp *gitPanel, cwd string) {
	// Reload the root and any open folders.
	dirs := []string{""}
	for _, dir := range gp.treeOpen.PeekKeys() {
		if dir != "" {
			dirs = append(dirs, dir)
		}
	}
	for _, dir := range dirs {
		delete(gp.treeChildren, dir)
		delete(gp.treeErr, dir)
		a.loadTreeFolderInto(e, gp, cwd, dir)
	}
}

// refreshChanges reloads the selected source.
func (a *App) refreshChanges(e *Env, cwd string) {
	a.refreshChangesInto(e, a.getGitPanel(e), cwd)
}

// refreshChangesInto replaces the loads still running.
func (a *App) refreshChangesInto(e *Env, gp *gitPanel, cwd string) {
	gp.dropDiffLoads()
	gp.loading = false
	switch gp.source {
	case "thread":
		gp.turnDiffText = ""
		a.parseThreadDiffFiles(gp)
		a.loadThreadDiffInto(e, gp, gp.threadID)
		return
	case "branch":
		gp.clearBranchDiff()
		gp.bases.forget()
		a.loadBranchDiffInto(e, gp, cwd)
		return
	}
	a.loadGitStatusInto(e, gp, cwd)
	a.loadDiffPreviewInto(e, gp, cwd)
}

// changesFiles lists the changed files of the selected source, with the
// counts the row shows. The working tree's come from vcs.refreshStatus; the
// thread's are the files its diff touches.
func (a *App) changesFiles(gp *gitPanel) []changedFile {
	switch gp.source {
	case "thread":
		return gp.threadDiffFiles
	case "branch":
		return gp.branchDiffFiles
	}
	return gp.files
}

// filteredFiles is a filtering of the changed files, kept while neither the
// files nor the filter change, as the panel redraws with every event.
type filteredFiles struct {
	query    string
	from, to []changedFile
}

func (gp *gitPanel) shownFiles(files []changedFile, query string) []changedFile {
	c := &gp.filtered
	if query != c.query || len(files) != len(c.from) || len(files) > 0 && &files[0] != &c.from[0] {
		*c = filteredFiles{query, files, fuzzyFilter(files, query)}
	}
	return c.to
}

// syncChanges has the open panel's viewers hold the file chosen in it.
func (a *App) syncChanges() {
	e := a.env(a.envID)
	if e == nil || a.page != pageThread || !a.rightPanelOpen[a.gitPanelKey(e)] {
		a.syncPreviews(e, nil)
		return
	}
	gp := a.getGitPanel(e)
	a.syncPreviews(e, gp)
	if fd := gp.selectedDiff(); fd != nil {
		a.diffViewerState(gp, fd)
	}
	if gp.fileView.Path != "" && gp.fileView.Contents != "" {
		a.fileEditorState(gp)
	}
	a.showFileSpot(gp)
}

// changesDiff shows the selected file's diff with gutters, tints and folded
// context runs. The file list is gone while the diff shows; the back button
// brings it back.
func (a *App) changesDiff(e *Env, gp *gitPanel) {
	ui.DynamicOn(live(a, gp.selectedDiff), func(fd *parsedFileDiff) {
		if fd == nil {
			back := a.do(func() { a.selectDiff(gp, "") })
			ui.Row().Style(s.Gap(8), s.PaddingX(8), s.PaddingY(4), s.Align(s.Center)).OnClick(back).Children(func() {
				backButton("Back to files").OnClick(back)
				ui.Text(live(a, func() string { return gp.selectedFile })).Style(fontSize(12), s.Grow(1), s.SingleLine(true))
			})
			ui.Text(live(a, func() string {
				if gp.source == "branch" && gp.branchDiffErr != "" {
					return gp.branchDiffErr
				}
				if gp.cut() {
					return "This file is left out: the diff is too large to show in full."
				}
				return "File not found in this diff"
			})).Style(fontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(8, 12))
			return
		}
		back := a.do(func() { a.selectDiff(gp, "") })
		ui.Row().Style(s.Gap(8), s.Padding(4, 8), s.Align(s.Center)).OnClick(back).Children(func() {
			backButton("Back to files").OnClick(back)
			ui.Text(changeLabel(fd.ChangeType())).Style(fontSize(12), s.FontWeight(600), s.TextColor(func() s.Color {
				return changeColor(ui.Current().Theme(), fd.ChangeType())
			}))
			ui.Text(fd.Path()).Selectable().Style(fontSize(12), s.Grow(1), s.SingleLine(true))
			iconButton(iconMessageCircle, "Comment on "+fd.Path()).OnClick(a.do(func() { a.prefillComposer(e, fd.Path()) }))
		})
		cutNotice(live(a, gp.cut), truncatedText)
		a.fileDiffView(e, gp, fd)
	})
}

const truncatedText = "This diff is too large to show in full, so some of it is left out."

// cut reports that the server left part of the shown diff out.
func (gp *gitPanel) cut() bool {
	switch gp.source {
	case "working":
		return gp.diffTruncated
	case "branch":
		return gp.branchDiffTruncated
	}
	return false
}

func cutNotice(shown func() bool, text string) {
	ui.Show(shown, func() {
		ui.Text(text).Style(fontSize(12), s.TextColor(s.Palette.Warning), s.Padding(8, 16), s.NoShrink(true))
	})
}

// fileDiffView renders one file's diff with MyGo's diff viewer: syntax
// highlighting in the file's language, old/new gutters, and unchanged runs
// collapsed behind separators that expand in place. SetPatch highlights
// each hunk on its own from its first line, as git colors it.
func (a *App) fileDiffView(e *Env, gp *gitPanel, fd *parsedFileDiff) {
	st := a.diffViewerState(gp, fd)
	if st == nil {
		ui.Text("Could not render this diff").Style(fontSize(12), s.TextColor(s.Palette.TextMuted))
		return
	}
	a.selectLines(e, gp, fd, st)
	a.diffNotes(e, gp, fd, st)
	editor.DiffView(st).Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Width(s.Fill))
	followCodeFont(&st.Font, st.Refresh)
	followCodeColors(&st.Theme, st.Refresh)
}

// diffViewerState returns the panel's diff viewer state for fd, rebuilding
// it only when the file or its diff changes. The language comes from the
// file's name; for a shebang-only file it falls back to the new text.
func (a *App) diffViewerState(gp *gitPanel, fd *parsedFileDiff) *editor.DiffState {
	if gp.diffViewer == nil {
		gp.diffViewer = &editor.DiffState{
			Layout:         editor.DiffUnified,
			ContextLines:   3,
			ExpansionLines: 100,
		}
	}
	gp.diffViewer.Wrap, gp.diffViewer.Font = !a.prefs.NoWrap, codeFont()
	if gp.diffViewerFile == fd {
		if gp.diffUnreadable {
			return nil
		}
		return gp.diffViewer
	}
	gp.diffViewerFile, gp.diffIndex = fd, nil
	gp.diffViewer.Annotations = nil
	gp.diffViewer.SetExtraSelectedLines(nil)
	gp.diffViewer.SetSelectedLines(editor.DiffLineRange{}, false)
	patches, err := editor.ParsePatch(fd.RawDiff())
	gp.diffUnreadable = err != nil || len(patches) == 0
	if gp.diffUnreadable {
		return nil
	}
	gp.diffViewer.SetPatch(patches[0])
	gp.diffIndex = indexPatch(patches[0])
	if st := gp.diffViewer; st.New != nil {
		if lang := editor.LanguageForText(fd.Path(), st.New.String()); lang != nil {
			st.New.SetLanguage(lang)
			if st.Old != nil {
				st.Old.SetLanguage(lang)
			}
		}
	}
	return gp.diffViewer
}

// diffPick is a file of a diff.
type diffPick struct{ file, diff string }

// selectedDiff is the parsed file whose path is gp.selectedFile, or nil. It is
// parsed again only when the file or the diff changes, and stays the same
// pointer until then.
func (gp *gitPanel) selectedDiff() *parsedFileDiff {
	pick := diffPick{gp.selectedFile, gp.diffText}
	switch gp.source {
	case "thread":
		pick.diff = gp.turnDiffText
	case "branch":
		pick.diff = gp.branchDiffText
	}
	if pick.file == "" || pick.diff == "" {
		return nil
	}
	if pick == gp.parsedPick {
		return gp.parsedDiff
	}
	gp.parsedPick, gp.parsedDiff = pick, nil
	files := parseUnifiedDiff(pick.diff)
	for i := range files {
		if files[i].Path() == pick.file {
			fd := files[i]
			gp.parsedDiff = &fd
			break
		}
	}
	return gp.parsedDiff
}

// filesView renders the workspace file tree or what a search in the files
// found, or the viewer of a file opened from either.
func (a *App) filesView(e *Env, gp *gitPanel, cwd string) {
	ui.DynamicOn(live(a, func() fileSource { return gp.fileView.fileSource }), func(src fileSource) {
		if src.Path != "" {
			a.fileViewer(e, gp, src)
			return
		}
		a.fileSearchFilter(e, gp, cwd)
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.PaddingX(8), s.PaddingBottom(8)).Children(func() {
			a.fileSearchField(e, gp, cwd)
			ui.Show(func() bool { return blank(gp.search.query.Get()) }, func() { a.treeBody(e, gp, cwd) }, func() { a.fileSearchResults(e, gp, cwd) })
		})
	})
}

// treeBody is the tree's content.
func (a *App) treeBody(e *Env, gp *gitPanel, cwd string) {
	ui.DynamicOn(live(a, func() string {
		children := gp.treeChildren[""]
		switch {
		case gp.treeLoading[""]:
			return "loading"
		case gp.treeErr[""] != "":
			return "error"
		case children == nil:
			return "none"
		case len(children) == 0:
			return "empty"
		}
		return "tree"
	}), func(state string) {
		switch state {
		case "loading": // the refresh turns meanwhile
		case "error":
			ui.ScrollView().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0)).Children(func() {
				ui.Text(live(a, func() string { return gp.treeErr[""] })).Style(fontSize(12), s.TextColor(s.Palette.Danger), s.PaddingX(8))
			})
		case "none":
			emptyState("No files", "Refresh to read the folder again.")
		case "empty":
			emptyState("Empty directory", "Files in the thread's folder show here.")
		default:
			a.fileTree(e, gp, cwd)
		}
	})
}

// treeItem is a row of the file tree: an entry, or what a folder shows
// instead of its entries or above them.
type treeItem struct {
	fileEntry
	note string // "loading" or "truncated"
	err  string
}

// treeItems are the rows below the folder dir, not nil even without any.
func (gp *gitPanel) treeItems(dir string) []treeItem {
	below := func(it treeItem) []treeItem {
		it.Path = dir + "/"
		return []treeItem{it}
	}
	items := []treeItem{}
	if dir != "" {
		switch {
		case gp.treeLoading[dir]:
			return below(treeItem{note: "loading"})
		case gp.treeErr[dir] != "":
			return below(treeItem{err: gp.treeErr[dir]})
		case gp.treeTruncated[dir]:
			items = below(treeItem{note: "truncated"})
		}
	}
	for _, entry := range gp.treeChildren[dir] {
		items = append(items, treeItem{fileEntry: entry})
	}
	return items
}

// fileTree renders the loaded folders as a tree, with a folder/file icon on
// every row.
func (a *App) fileTree(e *Env, gp *gitPanel, cwd string) {
	ui.TreeBase(live(a, func() []treeItem { return gp.treeItems("") }),
		func(it treeItem) string { return it.Path },
		func(it treeItem) []treeItem {
			if !it.IsDir() {
				return nil
			}
			return gp.treeItems(it.Path)
		},
		func(it treeItem, r ui.TreeRow) {
			r.Element().Style(s.PaddingLeft(8 + treeIndent*float32(r.Depth())))
			switch {
			case it.err != "":
				ui.Text(it.err).Style(fontSize(12), s.TextColor(s.Palette.Danger))
			case it.note == "loading":
				ui.Text("Loading…").Style(fontSize(12), s.TextColor(s.Palette.TextMuted))
			case it.note == "truncated":
				ui.Text("list truncated").Style(fontSize(12), s.TextColor(s.Palette.TextMuted))
			default:
				a.treeNode(e, gp, cwd, it.fileEntry, r)
			}
		}).Expanded(gp.treeOpen).
		Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Overflow(s.Scroll)).
		FocusGroup(ui.Vertical).TrackScroll(gp.treeScroll)
}

// treeIndent is how much further in each level of the file tree starts.
const treeIndent = 14

// treeNode renders one tree row: chevron for folders, a colored file icon
// for files, dimmed when the entry is gitignored. Clicking a file opens
// the read-only viewer; clicking a folder toggles it (loading on first open).
func (a *App) treeNode(e *Env, gp *gitPanel, cwd string, entry fileEntry, r ui.TreeRow) {
	row := r.Element().Focusable().
		Style(s.Direction(s.Horizontal), s.Gap(6), s.Height(scaled(32)), s.PaddingRight(8), s.Radius(8), s.Align(s.Center), s.Hover(s.Background(s.Palette.SurfaceHover)))
	arrow := ui.Row().Style(s.Width(scaled(14)), s.Height(scaled(14)))
	if entry.IsDir() {
		dir := entry.Path
		arrow.Children(func() {
			ui.Icon(iconChevron).Style(fontSize(12), s.TextColor(s.Palette.TextMuted), s.Rotate(func() float32 { return arrowAngle(r.Expanded()) }))
		})
		ui.Icon(iconFolder).Style(fontSize(16), s.TextColor(s.Palette.TextMuted))
		show := func(open bool) bool {
			defer a.changed()
			if open {
				a.loadTreeFolder(e, cwd, dir) // unless it is loaded
			}
			return gp.treeOpen.Set(dir, open)
		}
		row.OnClick(func() { show(!gp.treeOpen.PeekHas(dir)) }).OnKey(func(k ui.KeyEvent) bool {
			open := k.Key == ui.KeyRight
			return k.Mods == 0 && (open || k.Key == ui.KeyLeft) && show(open)
		})
	} else {
		fIcon, fColor := fileIconFor(entry.Path)
		if entry.Ignored {
			fColor = s.Color{}
		}
		fileIcon(fIcon, fColor)
		row.OnClick(a.do(func() { a.loadFileViewer(e, cwd, entry.Path) }))
	}
	label := ui.Text(entry.Name()).Style(fontSize(13), s.SingleLine(true))
	if entry.Ignored {
		label.Style(s.TextColor(pal.subtle))
	}
}

// fileIcon shows an icon of fileIconFor, muted where it has no color.
func fileIcon(icon *ui.SVG, color s.Color) ui.Element {
	if !color.IsSet() {
		color = s.Palette.TextMuted
	}
	return ui.Icon(icon).Style(fontSize(16), s.TextColor(color))
}

// arrowAngle is the chevron rotation for a folder row: pointing right when
// closed, down when open.
func arrowAngle(open bool) float32 {
	if open {
		return 0
	}
	return -90
}

// fileIconFor returns the colored icon for a workspace file, by extension
// and well-known name, as an editor's file tree does.
func fileIconFor(path string) (*ui.SVG, s.Color) {
	base := filepath.Base(path)
	lower := strings.ToLower(base)
	switch lower {
	case "go.mod", "go.sum", "go.work":
		return iconFileCode, fileIconGo
	case "package.json", "package-lock.json":
		return iconFileCode, fileIconJSON
	case "tsconfig.json", ".eslintrc.json", ".prettierrc.json":
		return iconFileCode, fileIconJSON
	case "dockerfile", "docker-compose.yml", "docker-compose.yaml":
		return iconFileCode, fileIconDocker
	case "makefile", "cmakelists.txt", "cargo.toml", "cargo.lock":
		return iconFileCode, fileIconToml
	case ".gitignore", ".gitattributes", ".dockerignore", ".editorconfig", ".env":
		return iconFileCog, fileIconMuted
	case "readme.md", "license", "license.md", "changelog.md", "authors":
		return iconFileText, fileIconMuted
	}
	switch strings.ToLower(filepath.Ext(base)) {
	case ".go":
		return iconFileCode, fileIconGo
	case ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs":
		return iconFileCode, fileIconTS
	case ".json", ".jsonc", ".json5":
		return iconFileCode, fileIconJSON
	case ".md", ".markdown", ".txt", ".rst":
		return iconFileText, fileIconMuted
	case ".toml", ".ini", ".cfg", ".conf", ".yaml", ".yml":
		return iconFileCog, fileIconToml
	case ".html", ".htm", ".xml", ".svg":
		return iconFileCode, fileIconHTML
	case ".css", ".scss", ".sass", ".less":
		return iconFileCode, fileIconCSS
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".ico", ".bmp", ".avif":
		return iconFileImage, fileIconImage
	case ".mp3", ".wav", ".ogg", ".flac":
		return iconFileAudio, fileIconImage
	case ".mp4", ".mov", ".webm", ".mkv":
		return iconFileVideo, fileIconImage
	case ".zip", ".tar", ".gz", ".tgz", ".xz", ".bz2", ".7z", ".rar":
		return iconFileArchive, fileIconMuted
	case ".pdf":
		return iconFileText, fileIconPDF
	case ".sh", ".bash", ".zsh", ".fish", ".ps1", ".bat", ".cmd":
		return iconFileCode, fileIconTerminal
	case ".lock":
		return iconFileCog, fileIconMuted
	case ".py", ".pyw":
		return iconFileCode, fileIconPy
	case ".rs":
		return iconFileCode, fileIconRust
	case ".c", ".h", ".cc", ".cpp", ".cxx", ".hpp", ".cs":
		return iconFileCode, fileIconC
	case ".java", ".kt", ".kts", ".scala":
		return iconFileCode, fileIconJava
	case ".rb", ".php", ".pl", ".pm":
		return iconFileCode, fileIconRuby
	case ".sql":
		return iconFileDatabase, fileIconDatabase
	case ".vue", ".svelte":
		return iconFileCode, fileIconHTML
	}
	return iconFile, s.Color{}
}

// fileViewer renders the read-only file viewer: the file's preview, or its
// text in the code editor, highlighted in the language its content gives.
func (a *App) fileViewer(e *Env, gp *gitPanel, src fileSource) {
	path := src.Path
	ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0)).Children(func() {
		ui.Row().Style(s.Gap(8), s.PaddingX(8), s.PaddingY(4), s.Align(s.Center), s.NoShrink(true), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
			back := "Back to tree"
			if !blank(gp.search.query.Peek()) {
				back = "Back to results"
			}
			backButton(back).OnClick(a.do(func() { a.closeFile(gp) }))
			fileIcon(fileIconFor(path))
			ui.Text(path).Selectable().Style(fontSize(13), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true))
			ui.Show(live(a, func() bool { return src.attached.ID == "" && serverEditor(e) != "" }), func() {
				iconButton(iconCode, "Open on server").OnClick(a.do(func() { a.openOnServer(e, src.cwd, path) }))
			})
			ui.Show(live(a, func() bool { return gp.fileView.Truncated }), func() {
				ui.Text("truncated").Style(fontSize(12), s.TextColor(s.Palette.Warning))
			})
		})

		a.previewBar(gp)
		ui.DynamicOn(live(a, gp.fileViewState), func(state string) {
			switch state {
			case "loading": // the refresh turns meanwhile
			case "error":
				centered(func() {
					ui.Text(live(a, func() string { return gp.fileView.Err })).Style(fontSize(12), s.TextColor(s.Palette.Danger), s.Padding(0, 16))
				})
			case "empty":
				centered(func() { ui.Text("empty").Style(fontSize(12), s.TextColor(s.Palette.TextMuted)) })
			case "text":
				st := a.fileEditorState(gp)
				editor.View(st).Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Width(s.Fill))
				followCodeFont(&st.Font, st.Refresh)
				followCodeColors(&st.Theme, st.Refresh)
			default:
				a.previewBody(e, gp, src, previewKind(state))
			}
		})
	})
}

// fileEditorState is the read-only editor state for the file being viewed,
// rebuilt only when the file or its contents change.
func (a *App) fileEditorState(gp *gitPanel) *editor.State {
	if gp.fileEditor == nil {
		gp.fileEditor = &editor.State{ReadOnly: true, Label: "File contents"}
		gp.fileEditor.Buffer = editor.NewBuffer("")
	}
	gp.fileEditor.SoftWrap, gp.fileEditor.Font = !a.prefs.NoWrap, codeFont()
	if gp.fileEditorPath != gp.fileView.Path || gp.fileEditorText != gp.fileView.Contents {
		gp.fileEditorPath = gp.fileView.Path
		gp.fileEditorText = gp.fileView.Contents
		gp.fileEditor.Buffer.Reset(gp.fileView.Contents)
		if lang := editor.LanguageForText(gp.fileView.Path, gp.fileView.Contents); lang != nil {
			gp.fileEditor.Buffer.SetLanguage(lang)
		} else {
			gp.fileEditor.Buffer.SetLanguage(nil)
		}
	}
	return gp.fileEditor
}

// backButton is a left-pointing chevron button (iconChevron points down).
func backButton(label string) ui.Element {
	return ui.ButtonBase().Label(label).Tooltip(label).
		Style(s.Width(scaled(28)), s.Height(scaled(28)), s.NoShrink(true), s.Radius(8), s.Align(s.Center), s.Justify(s.Center), s.Hover(s.Background(s.Palette.SurfaceHover))).
		Children(func() {
			ui.Icon(iconChevron).Style(fontSize(16), s.TextColor(s.Palette.TextMuted), s.Rotate(90))
		})
}
