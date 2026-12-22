package app

import (
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// changesPanel is the thread's right-hand panel. It shows the changed files
// of a source — the working tree or this thread — and the diff of the file
// selected below the list. It also has a Files view showing the workspace tree.
func (a *App) changesPanel(e *Env, cwd string) {
	gp := a.getGitPanel(e)

	ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Padding(10, 12), s.Align(s.Center), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0)).Children(func() {
			ui.Icon(iconFileDiff).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
			ui.Text("Changes").Style(s.FontWeight(600), s.Grow(1))
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if gp.loading || gp.diffLoading || gp.turnDiffLoading || gp.fileView.Loading {
				ui.Spinner()
			}
			iconButton(iconRefresh, "Refresh").OnClick(func() {
				if gp.viewIdx == 1 {
					a.refreshFiles(e, cwd)
				} else {
					a.refreshChanges(e, cwd)
				}
			})
		})

		// The view selector: changes or files.
		// TODO(mygo 1.0): segmented no longer takes a context: give the key to the element it makes with .Key
		viewSeg := segmented(&gp.viewIdx, "Changes", "Files")
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		if viewSeg.Changed() {
			gp.selectedFile = ""
			gp.fileView.Path = ""
			if gp.viewIdx == 1 {
				// Files view: load the root if not loaded yet.
				if gp.treeChildren[""] == nil && !gp.treeLoading[""] {
					a.loadTreeFolder(e, cwd, "")
				}
			}
		}

		if gp.viewIdx == 1 {
			// Files view.
			a.filesView(e, gp, cwd)
			return
		}

		// Changes view.
		// The source selector: the working tree, this thread, or a chosen
		// branch. Branch shows committed changes since the merge-base with
		// the picked base branch, not uncommitted edits.
		// TODO(mygo 1.0): segmented no longer takes a context: give the key to the element it makes with .Key
		seg := segmented(&gp.sourceIdx, "Working tree", "This thread", "Branch")
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		if seg.Changed() {
			switch gp.sourceIdx {
			case 1:
				gp.source = "thread"
			case 2:
				gp.source = "branch"
			default:
				gp.source = "working"
			}
			gp.selectedFile = ""
			a.loadChangesSource(e, cwd)
		}

		if gp.source == "branch" {
			a.branchCompareRow(e, gp, cwd)
		}

		if gp.selectedFile != "" {
			a.changesDiff(e, gp)
			return
		}

		files := a.changesFiles(gp)
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if len(files) == 0 {
			if gp.loading || gp.diffLoading || gp.turnDiffLoading {
				return
			}
			if msg := gp.changesEmptyMessage(); msg != "" {
				centered(func() {
					ui.Column().Style(s.Gap(6), s.Padding(16, 20), s.Align(s.Center)).Children(func() {
						for _, line := range strings.Split(msg, "\n") {
							ui.Text(line).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
						}
					})
				})
			}
			return
		}

		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if gp.source == "working" || gp.source == "branch" {
			ins, del := gp.insertions, gp.deletions
			if gp.source == "branch" {
				ins, del = 0, 0
				for _, f := range files {
					ins += f.Insertions
					del += f.Deletions
				}
			}
			ui.Textf("%d file%s changed  (+%d / -%d)",
				len(files), plural(len(files)), ins, del).
				Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		}
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Padding(10, 12)).Children(func() {
			list := a.listState("changes-files")
			list.FollowEnd = false
			ui.List(list, len(files), func(i int) {
				a.fileRow(e, gp, files[i])
			}).Key("changes-files-list").
				Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Gap(2))
		})
	})
}

// branchCompareRow picks the base branch for the Branch source. Until the
// branch list lands it shows a spinner; after that it is a plain Select
// over the local branches, defaulting to the repository default.
func (a *App) branchCompareRow(e *Env, gp *gitPanel, cwd string) {
	ui.Row().Style(s.Gap(8), s.Padding(8, 12), s.Align(s.Center)).Children(func() {
		ui.Text("Compare").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		switch {
		case gp.branchRefsErr != "":
			ui.Text(gp.branchRefsErr).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
		case gp.branchRefs == nil:
			ui.Spinner()
			ui.Text("Loading branches…").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		case !gp.branchRefsRepo:
			ui.Text("Not a Git repository").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		case len(gp.branchRefs) == 0:
			ui.Text("No local branches").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		default:
			options := gp.branchRefs
			// TODO(mygo 1.0): ui.Select takes a signal in 1.0, not a pointer: keep gp.baseRef in a *ui.Signal and pass it
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			if ui.Select(&gp.baseRef, options).Key("changes-branch-base").Changed() {
				gp.selectedFile = ""
				gp.branchDiffText = ""
				gp.branchDiffFiles = nil
				a.loadBranchDiff(e, cwd)
			}
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if gp.branchDiffErr != "" && gp.branchRefs != nil {
			ui.Text(gp.branchDiffErr).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
		}
	})
}

// changesEmptyMessage says what was compared and what to do next, instead
// of the bare "No changes" the three scopes shared. "" while loading.
func (gp *gitPanel) changesEmptyMessage() string {
	if gp.loading || gp.diffLoading || gp.turnDiffLoading {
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
		base := gp.baseRef
		if base == "" {
			base = "the default branch"
		}
		return "No committed changes vs " + base + ".\nBranch compares committed changes since the merge-base with that branch; uncommitted edits stay under Working tree."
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
	for dir, openPtr := range gp.treeOpen {
		if openPtr != nil && *openPtr && dir != "" {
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
		gp.branchDiffText = ""
		gp.branchDiffFiles = nil
		gp.branchRefs = nil
		a.loadBranchRefs(e, cwd)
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

// changesDiff shows the selected file's diff with gutters, tints and folded
// context runs. The file list is gone while the diff shows; the back button
// brings it back.
func (a *App) changesDiff(e *Env, gp *gitPanel) {
	c := ui.Current()
	t := c.Theme()
	fd := gp.selectedDiff()
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if fd == nil {
		ui.Text("File not found in this diff").Style(s.TextColor(s.Palette.TextMuted))
	} else {
		hdr := ui.Row().Style(s.Gap(8), s.Padding(4, 8), s.Align(s.Center))
		hdr.Children(func() {
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … }) (left as it is: the if has an init, an else, or leaves the function)
			if backButton("Back to files").Clicked() {
				gp.selectedFile = ""
				return
			}
			// TODO(mygo 1.0): .TextColor(changeColor(t, fd.ChangeType())) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(changeLabel(fd.ChangeType())).Style(s.FontSize(10), s.FontWeight(600), s.TextColor(changeColor(t, fd.ChangeType())))
			ui.Text(fd.Path()).Style(s.FontSize(12), s.Grow(1), s.SingleLine(true)).Selectable()
			iconButton(iconMessageCircle, "Comment on "+fd.Path()).OnClick(func() {
				a.prefillComposer(e, fd.Path())
			})
		})
		// TODO(mygo 1.0): this handler changes gp.selectedFile, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		hdr.OnClick(func() {
			gp.selectedFile = ""
		})
		if fd != nil {
			a.fileDiffView(e, gp, fd)
		}
	}
}

// fileDiffView renders one file's diff with MyGo's diff viewer: syntax
// highlighting in the file's language, old/new gutters, and unchanged runs
// collapsed behind separators that expand in place. SetPatch highlights
// each hunk on its own from its first line, as git colors it.
func (a *App) fileDiffView(e *Env, gp *gitPanel, fd *parsedFileDiff) {
	st := a.diffViewerState(gp, fd)
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if st == nil {
		ui.Text("Could not render this diff").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		return
	}
	editor.DiffView(st).Grow(1).Shrink(1).MinHeight(0).FillWidth()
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
			Wrap:           true,
		}
	}
	key := fd.Path() + "\x00" + fd.RawDiff()
	if gp.diffViewerKey == key {
		return gp.diffViewer
	}
	gp.diffViewerKey = key
	patches, err := editor.ParsePatch(fd.RawDiff())
	if err != nil || len(patches) == 0 {
		return nil
	}
	gp.diffViewer.SetPatch(patches[0])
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

// selectedDiff is the parsed file whose path is gp.selectedFile, or nil.
func (gp *gitPanel) selectedDiff() *parsedFileDiff {
	diff := gp.diffText
	switch gp.source {
	case "thread":
		diff = gp.turnDiffText
	case "branch":
		diff = gp.branchDiffText
	}
	if gp.selectedFile == "" || diff == "" {
		return nil
	}
	files := parseUnifiedDiff(diff)
	for i := range files {
		if files[i].Path() == gp.selectedFile {
			return &files[i]
		}
	}
	return nil
}

// filesView renders the workspace file tree and the file viewer.
func (a *App) filesView(e *Env, gp *gitPanel, cwd string) {
	// If a file is being viewed, show the viewer.
	if gp.fileView.Path != "" {
		a.fileViewer(e, gp, cwd)
		return
	}

	// Show the tree.
	ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Padding(10, 12), s.Gap(2)).Children(func() {
		ui.ScrollView().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0)).Children(func() {
			a.treeBody(e, gp, cwd)
		})
	})
}

// treeBody is the tree's content.
func (a *App) treeBody(e *Env, gp *gitPanel, cwd string) {
	{
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if gp.treeLoading[""] {
			ui.Spinner()
			return
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if gp.treeErr[""] != "" {
			ui.Text(gp.treeErr[""]).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
			return
		}
		children := gp.treeChildren[""]
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if children == nil {
			centered(func() { ui.Text("No files").Style(s.TextColor(s.Palette.TextMuted)) })
			return
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if len(children) == 0 {
			centered(func() { ui.Text("Empty directory").Style(s.TextColor(s.Palette.TextMuted)) })
			return
		}
		a.treeRender(e, gp, cwd, "")
	}
}

// treeRender renders the loaded children of dir as tree items, with a
// folder/file icon on every row.
func (a *App) treeRender(e *Env, gp *gitPanel, cwd, dir string) {
	children := gp.treeChildren[dir]
	if children == nil {
		return
	}
	tree := ui.TreeBase()
	tree.Root.Children(func() {
		for _, entry := range children {
			a.treeNode(e, gp, cwd, tree, entry)
		}
	})
}

// TODO(mygo 1.0): ui.TreeParts is gone: ui.TreeBase(roots, key, children, row) is a Tree without its look
// treeNode renders one tree row: chevron for folders, a colored file icon
// for files, dimmed when the entry is gitignored. Clicking a file opens
// the read-only viewer; clicking a folder toggles it (loading on first open).
func (a *App) treeNode(e *Env, gp *gitPanel, cwd string, tree ui.TreeParts, entry fileEntry) {
	c := ui.Current()
	if entry.IsDir() {
		dir := entry.Path
		openPtr, ok := gp.treeOpen[dir]
		if !ok {
			val := false
			openPtr = &val
			gp.treeOpen[dir] = openPtr
		}
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		c.Key(dir)
		item := tree.Item(openPtr)
		row := item.Row.Gap(6).Padding(3, 8).Radius(6).AlignItems(s.Center)
		if row.Hovered() {
			row.Background(s.Palette.SurfaceHover)
		}
		row.Children(func() {
			ui.Box().Style(s.Width(14), s.Height(14)).Children(func() {
				// TODO(mygo 1.0): transforms are attributes in 1.0 (s.X, s.Y, s.Scale, s.Rotate…, or s.Pose(s.Transform{…})), animated with ui.Animate(…); ui.Transforms([]s.Transform{…}) composes them in the order given, as the calls did
				ui.Icon(iconChevron).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted)).Rotate(arrowAngle(*openPtr))
			})
			ui.Icon(iconFolder).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			label := ui.Text(entry.Name()).Style(s.FontSize(12), s.SingleLine(true))
			if entry.Ignored {
				// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
				label.TextColor(pal().subtle)
			}
		})
		if row.Clicked() {
			if !*openPtr && gp.treeChildren[dir] == nil && !gp.treeLoading[dir] {
				a.loadTreeFolder(e, cwd, dir)
			}
			*openPtr = !*openPtr
		}
		item.Group(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if gp.treeLoading[dir] {
				ui.Spinner()
				return
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if gp.treeErr[dir] != "" {
				ui.Text(gp.treeErr[dir]).Style(s.FontSize(11), s.TextColor(s.Palette.Danger))
				return
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if gp.treeTruncated[dir] {
				ui.Text("list truncated").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			}
			a.treeRender(e, gp, cwd, dir)
		})
		return
	}
	c.Key(entry.Path)
	item := tree.Item(nil)
	row := item.Row.Gap(6).Padding(3, 8).Radius(6).AlignItems(s.Center)
	if row.Hovered() {
		row.Background(s.Palette.SurfaceHover)
	}
	row.Children(func() {
		ui.Box().Style(s.Width(14), s.Height(14))
		fIcon, fColor := fileIconFor(entry.Path)
		ic := ui.Icon(fIcon).Style(s.FontSize(13))
		if fColor != (s.Color{}) && !entry.Ignored {
			// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
			ic.TextColor(fColor)
		} else {
			// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
			ic.TextColor(s.Palette.TextMuted)
		}
		label := ui.Text(entry.Name()).Style(s.FontSize(12), s.SingleLine(true))
		if entry.Ignored {
			// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
			label.TextColor(pal().subtle)
		}
	})
	if row.Clicked() {
		a.loadFileViewer(e, cwd, entry.Path)
	}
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

// fileViewer renders the read-only file viewer: the code editor in
// read-only mode, highlighted in the language the file's content gives.
func (a *App) fileViewer(e *Env, gp *gitPanel, cwd string) {
	ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Padding(10, 12), s.Align(s.Center), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0)).Children(func() {
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … }) (left as it is: the if has an init, an else, or leaves the function)
			if backButton("Back to tree").Clicked() {
				gp.fileView.Path = ""
				gp.fileView.Contents = ""
				gp.fileView.Truncated = false
				gp.fileView.Err = ""
				return
			}
			fIcon, fColor := fileIconFor(gp.fileView.Path)
			fic := ui.Icon(fIcon).Style(s.FontSize(13))
			if fColor != (s.Color{}) {
				// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
				fic.TextColor(fColor)
			} else {
				// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
				fic.TextColor(s.Palette.TextMuted)
			}
			ui.Text(gp.fileView.Path).Style(s.FontSize(12), s.Grow(1), s.SingleLine(true)).Selectable()
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
			if serverEditor(e) != "" && iconButton(iconCode, "Open on server").Clicked() {
				a.openOnServer(e, cwd, gp.fileView.Path)
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if gp.fileView.Truncated {
				ui.Text("truncated").Style(s.FontSize(10), s.TextColor(s.Palette.Warning))
			}
		})

		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if gp.fileView.Loading {
			centered(func() { ui.Spinner() })
			return
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if gp.fileView.Err != "" {
			centered(func() { ui.Text(gp.fileView.Err).Style(s.FontSize(12), s.TextColor(s.Palette.Danger)) })
			return
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if gp.fileView.Contents == "" {
			centered(func() { ui.Text("empty").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted)) })
			return
		}
		editor.View(a.fileEditorState(gp)).Grow(1).Shrink(1).MinHeight(0).FillWidth()
	})
}

// fileEditorState is the read-only editor state for the file being viewed,
// rebuilt only when the file or its contents change.
func (a *App) fileEditorState(gp *gitPanel) *editor.State {
	if gp.fileEditor == nil {
		gp.fileEditor = &editor.State{ReadOnly: true, SoftWrap: true, Label: "File contents"}
		gp.fileEditor.Buffer = editor.NewBuffer("")
	}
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
	gp.fileEditor.ReadOnly = true
	gp.fileEditor.SoftWrap = true
	return gp.fileEditor
}

// backButton is a left-pointing chevron button (iconChevron points down).
func backButton(label string) ui.Element {
	b := ui.ButtonBase().Label(label).Tooltip(label).Style(s.Padding(6), s.Radius(8))
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if b.Hovered() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(s.Palette.SurfacePressed)
	}
	b.Children(func() {
		// TODO(mygo 1.0): transforms are attributes in 1.0 (s.X, s.Y, s.Scale, s.Rotate…, or s.Pose(s.Transform{…})), animated with ui.Animate(…); ui.Transforms([]s.Transform{…}) composes them in the order given, as the calls did
		ui.Icon(iconChevron).Style(s.FontSize(16), s.TextColor(s.Palette.TextMuted)).Rotate(90)
	})
	return b
}
