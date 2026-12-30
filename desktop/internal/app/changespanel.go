package app

import (
	"cmp"
	"fmt"
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// changesPanel is the thread's right-hand panel. It shows the changed files
// of a source — the working tree or this thread — and the diff of the file
// selected below the list. It also has a Files view showing the workspace tree,
// and an Output view of what runs in the thread's terminals.
func (a *App) changesPanel(e *Env, cwd string) {
	gp := a.getGitPanel(e)

	ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Padding(10, 12), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
			ui.Icon(iconFileDiff).Style(fontSize(14), s.TextColor(s.Palette.TextMuted))
			ui.Text("Changes").Style(s.FontWeight(600), s.Grow(1))
			ui.Show(live(a, func() bool {
				return gp.loading || gp.diffLoading || gp.branchDiffLoading || gp.turnDiffLoading || gp.fileView.Loading || gp.search.loading
			}), func() { ui.Spinner() })
			iconButton(iconRefresh, "Refresh").OnClick(a.do(func() {
				switch {
				case gp.viewIdx.Peek() == 0:
					a.refreshChanges(e, cwd)
				case gp.viewIdx.Peek() == outputView: // it streams
				case gp.fileView.Path != "":
					a.loadViewer(e, gp.fileView.fileSource)
				case !blank(gp.search.query.Peek()):
					a.searchFiles(e, gp, cwd)
				default:
					a.refreshFiles(e, cwd)
				}
			}))
		})

		// The view selector.
		ui.Row().Style(s.Padding(8, 12, 0, 12)).Children(func() {
			segmented(gp.viewIdx, "Changes", "Files", "Output").Style(s.Grow(1))
		})
		ui.Watch(gp.viewIdx.Get, func(view, _ int) {
			if view == gp.view { // not picked here
				return
			}
			a.showPanelView(e, gp, cwd, view)
			a.changed()
		})
		ui.DynamicOn(gp.viewIdx.Get, func(view int) {
			switch view {
			case filesPane:
				a.filesView(e, gp, cwd)
			case outputView:
				a.outputPane(e)
			default:
				a.changesView(e, gp, cwd)
			}
		})
	})
}

// filesPane is the index of the panel's Files view.
const filesPane = 1

// showPanelView turns the panel to a view, at its start.
func (a *App) showPanelView(e *Env, gp *gitPanel, cwd string, view int) {
	gp.view = view
	gp.selectedFile = ""
	a.closeFile(gp)
	if view == filesPane && gp.treeChildren[""] == nil && !gp.treeLoading[""] {
		a.loadTreeFolder(e, cwd, "")
	}
}

// changesSources are the values of gitPanel.source by the selector's index.
var changesSources = []string{"working", "thread", "branch"}

// changesView picks a source and shows its files, or the diff of one.
func (a *App) changesView(e *Env, gp *gitPanel, cwd string) {
	// The source selector: the working tree, this thread, or a chosen
	// branch. Branch compares the merge base with the picked base branch to the
	// working tree, uncommitted and untracked files included.
	ui.Row().Style(s.Padding(6, 12, 0, 12)).Children(func() {
		segmented(gp.sourceIdx, "Working tree", "This thread", "Branch").Style(s.Grow(1))
	})
	ui.Watch(gp.sourceIdx.Get, func(i, _ int) {
		if gp.source == changesSources[i] { // not picked here
			return
		}
		gp.source = changesSources[i]
		gp.selectedFile = ""
		a.loadChangesSource(e, cwd)
		a.changed()
	})

	ui.Show(live(a, func() bool { return gp.source == "branch" }), func() { a.branchCompareRow(e, gp, cwd) })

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
				centered(func() {
					ui.Column().Style(s.Gap(6), s.Padding(16, 20), s.Align(s.Center)).Children(func() {
						for _, line := range strings.Split(msg, "\n") {
							ui.Text(line).Style(fontSize(12), s.TextColor(s.Palette.TextMuted))
						}
					})
				})
			})
			return
		}
		cutNotice(live(a, gp.cut), truncatedText)
		ui.Show(live(a, func() bool { return gp.source != "thread" }), func() {
			ui.Text(live(a, func() string {
				files := a.changesFiles(gp)
				ins, del := gp.insertions, gp.deletions
				if gp.source == "branch" {
					ins, del = 0, 0
					for _, f := range files {
						ins += f.Insertions
						del += f.Deletions
					}
				}
				return fmt.Sprintf("%d file%s changed  (+%d / -%d)", len(files), plural(len(files)), ins, del)
			})).Style(fontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(8, 12, 0, 12))
		})
		ui.Row().Style(s.Padding(8, 12, 0, 12), s.NoShrink(true)).Children(func() {
			ui.SearchField(gp.fileFilter).Placeholder("Filter files").Label("Filter changed files").Style(s.Grow(1), fontSize(12))
		})
		shown := live(a, func() []changedFile { return gp.shownFiles(a.changesFiles(gp), gp.fileFilter.Get()) })
		ui.Show(func() bool { return len(shown()) == 0 }, func() {
			ui.Text("No files match.").Style(fontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(10, 12, 0, 12))
		})
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Padding(10, 12)).Children(func() {
			ui.List(shown, func(f changedFile) string { return f.Path }, func(f changedFile, _ ui.ListRow) {
				a.fileRow(e, gp, f)
			}).Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Gap(2)).TrackScroll(gp.listScroll)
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
		return "No changes from this thread yet.\nThis compares the thread's checkpoints from its first turn to its last completed turn."
	case "branch":
		if gp.branchDiffErr != "" {
			return gp.branchDiffErr
		}
		base := shortRef(cmp.Or(gp.baseRef, gp.resolvedBaseRef))
		if base == "" {
			base = "the default branch"
		}
		return "No changes vs " + base + ".\nBranch compares your working tree, uncommitted and untracked files included, with its merge base with that branch."
	default:
		if gp.diffErr != "" {
			return gp.diffErr
		}
		if gp.err != "" {
			return gp.err
		}
		return "No uncommitted changes.\nWorking tree compares your uncommitted edits against HEAD, including untracked files."
	}
}

// refreshFiles reloads the open folders in the tree view.
func (a *App) refreshFiles(e *Env, cwd string) {
	gp := a.getGitPanel(e)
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
		a.loadTreeFolder(e, cwd, dir)
	}
}

// refreshChanges reloads the selected source.
func (a *App) refreshChanges(e *Env, cwd string) {
	gp := a.getGitPanel(e)
	switch gp.source {
	case "thread":
		gp.turnDiffText = ""
		a.parseThreadDiffFiles(gp)
		a.loadThreadDiff(e, a.threadID)
		return
	case "branch":
		gp.clearBranchDiff()
		gp.bases.forget()
		a.loadBranchDiff(e, cwd)
		return
	}
	a.loadGitStatus(e, cwd)
	a.loadDiffPreview(e, cwd)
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
			back := a.do(func() { gp.selectedFile = "" })
			ui.Row().Style(s.Gap(8), s.Padding(4, 8), s.Align(s.Center)).OnClick(back).Children(func() {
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
		back := a.do(func() { gp.selectedFile = "" })
		ui.Row().Style(s.Gap(8), s.Padding(4, 8), s.Align(s.Center)).OnClick(back).Children(func() {
			backButton("Back to files").OnClick(back)
			ui.Text(changeLabel(fd.ChangeType())).Style(fontSize(10), s.FontWeight(600), s.TextColor(func() s.Color {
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
		ui.Text(text).Style(fontSize(12), s.TextColor(s.Palette.Warning), s.Padding(8, 12, 0, 12), s.NoShrink(true))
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
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Padding(10, 12), s.Gap(2)).Children(func() {
			a.fileSearchField(e, gp, cwd)
			ui.Show(func() bool { return blank(gp.search.query.Get()) }, func() { a.treeBody(e, gp, cwd) }, func() { a.fileSearchResults(e, gp, cwd) })
		})
	})
}

// treeBody is the tree's content.
func (a *App) treeBody(e *Env, gp *gitPanel, cwd string) {
	muted := func(text string) {
		centered(func() { ui.Text(text).Style(s.TextColor(s.Palette.TextMuted)) })
	}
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
		case "loading":
			ui.Spinner()
		case "error":
			ui.ScrollView().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0)).Children(func() {
				ui.Text(live(a, func() string { return gp.treeErr[""] })).Style(fontSize(12), s.TextColor(s.Palette.Danger))
			})
		case "none":
			muted("No files")
		case "empty":
			muted("Empty directory")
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
				ui.Text(it.err).Style(fontSize(11), s.TextColor(s.Palette.Danger))
			case it.note == "loading":
				ui.Spinner()
			case it.note == "truncated":
				ui.Text("list truncated").Style(fontSize(11), s.TextColor(s.Palette.TextMuted))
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
		Style(s.Direction(s.Horizontal), s.Gap(6), s.PaddingY(3), s.PaddingRight(8), s.Radius(6), s.Align(s.Center), s.Hover(s.Background(s.Palette.SurfaceHover)))
	arrow := ui.Row().Style(s.Width(scaled(14)), s.Height(scaled(14)))
	if entry.IsDir() {
		dir := entry.Path
		arrow.Children(func() {
			ui.Icon(iconChevron).Style(fontSize(11), s.TextColor(s.Palette.TextMuted), s.Rotate(func() float32 { return arrowAngle(r.Expanded()) }))
		})
		ui.Icon(iconFolder).Style(fontSize(13), s.TextColor(s.Palette.TextMuted))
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
	label := ui.Text(entry.Name()).Style(fontSize(12), s.SingleLine(true))
	if entry.Ignored {
		label.Style(s.TextColor(pal.subtle))
	}
}

// fileIcon shows an icon of fileIconFor, muted where it has no color.
func fileIcon(icon *ui.SVG, color s.Color) ui.Element {
	if !color.IsSet() {
		color = s.Palette.TextMuted
	}
	return ui.Icon(icon).Style(fontSize(13), s.TextColor(color))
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
		ui.Row().Style(s.Gap(8), s.Padding(10, 12), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
			back := "Back to tree"
			if !blank(gp.search.query.Peek()) {
				back = "Back to results"
			}
			backButton(back).OnClick(a.do(func() { a.closeFile(gp) }))
			fileIcon(fileIconFor(path))
			ui.Text(path).Selectable().Style(fontSize(12), s.Grow(1), s.SingleLine(true))
			ui.Show(live(a, func() bool { return src.attached.ID == "" && serverEditor(e) != "" }), func() {
				iconButton(iconCode, "Open on server").OnClick(a.do(func() { a.openOnServer(e, src.cwd, path) }))
			})
			ui.Show(live(a, func() bool { return gp.fileView.Truncated }), func() {
				ui.Text("truncated").Style(fontSize(10), s.TextColor(s.Palette.Warning))
			})
		})

		a.previewBar(gp)
		ui.DynamicOn(live(a, gp.fileViewState), func(state string) {
			switch state {
			case "loading":
				centered(func() { ui.Spinner() })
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
		Style(s.Padding(6), s.Radius(8), s.Hover(s.Background(s.Palette.SurfacePressed))).
		Children(func() {
			ui.Icon(iconChevron).Style(fontSize(16), s.TextColor(s.Palette.TextMuted), s.Rotate(90))
		})
}
