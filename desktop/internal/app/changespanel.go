package app

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// changesPanel is the thread's right-hand panel. It shows the changed files
// of a source — the working tree or this thread — and the diff of the file
// selected below the list. It also has a Files view showing the workspace tree.
func (a *App) changesPanel(c *ui.Context, e *Env, cwd string) {
	t := c.Theme()
	gp := a.getGitPanel(e)

	ui.Column(c).Grow(1).Shrink(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		ui.Row(c).Gap(8).Padding(10, 12).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
			ui.Icon(c, iconFileDiff).FontSize(14).TextColor(t.TextMuted)
			ui.Text(c, "Changes").FontWeight(600).Grow(1)
			if gp.loading || gp.diffLoading || gp.turnDiffLoading || gp.fileView.Loading {
				ui.Spinner(c)
			}
			if iconButton(c, iconRefresh, "Refresh").Clicked() {
				if gp.viewIdx == 1 {
					a.refreshFiles(e, cwd)
				} else {
					a.refreshChanges(e, cwd)
				}
			}
		})

		// The view selector: changes or files.
		viewSeg := segmented(c.Key("changes-view"), &gp.viewIdx, "Changes", "Files")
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
			a.filesView(c, e, gp, cwd)
			return
		}

		// Changes view.
		// The source selector: the working tree, this thread, or a chosen
		// branch. Branch shows committed changes since the merge-base with
		// the picked base branch, not uncommitted edits.
		seg := segmented(c.Key("changes-source"), &gp.sourceIdx, "Working tree", "This thread", "Branch")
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
			a.branchCompareRow(c, e, gp, cwd)
		}

		if gp.selectedFile != "" {
			a.changesDiff(c, e, gp)
			return
		}

		files := a.changesFiles(gp)
		if len(files) == 0 {
			if gp.loading || gp.diffLoading || gp.turnDiffLoading {
				return
			}
			if msg := gp.changesEmptyMessage(); msg != "" {
				centered(c, func() {
					ui.Column(c).Gap(6).Padding(16, 20).AlignItems(ui.Center).Children(func() {
						for _, line := range strings.Split(msg, "\n") {
							ui.Text(c, line).Wrap().FontSize(12).TextColor(t.TextMuted)
						}
					})
				})
			}
			return
		}

		if gp.source == "working" || gp.source == "branch" {
			ins, del := gp.insertions, gp.deletions
			if gp.source == "branch" {
				ins, del = 0, 0
				for _, f := range files {
					ins += f.Insertions
					del += f.Deletions
				}
			}
			ui.Text(c, fmt.Sprintf("%d file%s changed  (+%d / -%d)",
				len(files), plural(len(files)), ins, del)).
				FontSize(12).TextColor(t.TextMuted)
		}
		ui.Column(c).Grow(1).Shrink(1).MinHeight(0).Padding(10, 12).Children(func() {
			list := a.listState("changes-files")
			list.FollowEnd = false
			ui.List(c.Key("changes-files-list"), list, len(files), func(i int) {
				a.fileRow(c, e, gp, files[i])
			}).Grow(1).Shrink(1).MinHeight(0).Gap(2)
		})
	})
}

// branchCompareRow picks the base branch for the Branch source. Until the
// branch list lands it shows a spinner; after that it is a plain Select
// over the local branches, defaulting to the repository default.
func (a *App) branchCompareRow(c *ui.Context, e *Env, gp *gitPanel, cwd string) {
	t := c.Theme()
	ui.Row(c).Gap(8).Padding(8, 12).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "Compare").FontSize(12).TextColor(t.TextMuted)
		switch {
		case gp.branchRefsErr != "":
			ui.Text(c, gp.branchRefsErr).Wrap().FontSize(12).TextColor(t.Danger)
		case gp.branchRefs == nil:
			ui.Spinner(c)
			ui.Text(c, "Loading branches…").FontSize(12).TextColor(t.TextMuted)
		case !gp.branchRefsRepo:
			ui.Text(c, "Not a Git repository").FontSize(12).TextColor(t.TextMuted)
		case len(gp.branchRefs) == 0:
			ui.Text(c, "No local branches").FontSize(12).TextColor(t.TextMuted)
		default:
			options := gp.branchRefs
			if ui.Select(c.Key("changes-branch-base"), &gp.baseRef, options).Changed() {
				gp.selectedFile = ""
				gp.branchDiffText = ""
				gp.branchDiffFiles = nil
				a.loadBranchDiff(e, cwd)
			}
		}
		if gp.branchDiffErr != "" && gp.branchRefs != nil {
			ui.Text(c, gp.branchDiffErr).Wrap().FontSize(12).TextColor(t.Danger)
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
func (a *App) changesDiff(c *ui.Context, e *Env, gp *gitPanel) {
	t := c.Theme()
	fd := gp.selectedDiff()
	if fd == nil {
		ui.Text(c, "File not found in this diff").TextColor(t.TextMuted)
	} else {
		hdr := ui.Row(c).Gap(8).Padding(4, 8).AlignItems(ui.Center)
		hdr.Children(func() {
			if backButton(c, "Back to files").Clicked() {
				gp.selectedFile = ""
				return
			}
			ui.Text(c, changeLabel(fd.ChangeType())).FontSize(10).FontWeight(600).TextColor(changeColor(t, fd.ChangeType()))
			ui.Text(c, fd.Path()).FontSize(12).Grow(1).NoWrap().Ellipsis("…").Selectable()
			if iconButton(c, iconMessageCircle, "Comment on "+fd.Path()).Clicked() {
				a.prefillComposer(e, fd.Path())
			}
		})
		if hdr.Clicked() {
			gp.selectedFile = ""
		}
		if fd != nil {
			a.fileDiffView(c, e, gp, fd)
		}
	}
}

// fileDiffView renders one file's diff with MyGo's diff viewer: syntax
// highlighting in the file's language, old/new gutters, and unchanged runs
// collapsed behind separators that expand in place. SetPatch highlights
// each hunk on its own from its first line, as git colors it.
func (a *App) fileDiffView(c *ui.Context, e *Env, gp *gitPanel, fd *parsedFileDiff) {
	st := a.diffViewerState(gp, fd)
	if st == nil {
		ui.Text(c, "Could not render this diff").FontSize(12).TextColor(c.Theme().TextMuted)
		return
	}
	editor.DiffView(c, st).Grow(1).Shrink(1).MinHeight(0).FillWidth()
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
func (a *App) filesView(c *ui.Context, e *Env, gp *gitPanel, cwd string) {
	// If a file is being viewed, show the viewer.
	if gp.fileView.Path != "" {
		a.fileViewer(c, e, gp, cwd)
		return
	}

	// Show the tree.
	ui.Column(c).Grow(1).Shrink(1).MinHeight(0).Padding(10, 12).Gap(2).Children(func() {
		ui.Scroll(c).Grow(1).Shrink(1).MinHeight(0).Children(func() {
			a.treeBody(c, e, gp, cwd)
		})
	})
}

// treeBody is the tree's content.
func (a *App) treeBody(c *ui.Context, e *Env, gp *gitPanel, cwd string) {
	t := c.Theme()
	{
		if gp.treeLoading[""] {
			ui.Spinner(c)
			return
		}
		if gp.treeErr[""] != "" {
			ui.Text(c, gp.treeErr[""]).Wrap().FontSize(12).TextColor(t.Danger)
			return
		}
		children := gp.treeChildren[""]
		if children == nil {
			centered(c, func() { ui.Text(c, "No files").TextColor(t.TextMuted) })
			return
		}
		if len(children) == 0 {
			centered(c, func() { ui.Text(c, "Empty directory").TextColor(t.TextMuted) })
			return
		}
		a.treeRender(c, e, gp, cwd, "")
	}
}

// treeRender renders the loaded children of dir as tree items, with a
// folder/file icon on every row.
func (a *App) treeRender(c *ui.Context, e *Env, gp *gitPanel, cwd, dir string) {
	children := gp.treeChildren[dir]
	if children == nil {
		return
	}
	tree := ui.TreeBase(c)
	tree.Root.Children(func() {
		for _, entry := range children {
			a.treeNode(c, e, gp, cwd, tree, entry)
		}
	})
}

// treeNode renders one tree row: chevron for folders, a colored file icon
// for files, dimmed when the entry is gitignored. Clicking a file opens
// the read-only viewer; clicking a folder toggles it (loading on first open).
func (a *App) treeNode(c *ui.Context, e *Env, gp *gitPanel, cwd string, tree ui.TreeParts, entry fileEntry) {
	t := c.Theme()
	if entry.IsDir() {
		dir := entry.Path
		openPtr, ok := gp.treeOpen[dir]
		if !ok {
			val := false
			openPtr = &val
			gp.treeOpen[dir] = openPtr
		}
		c.Key(dir)
		item := tree.Item(openPtr)
		row := item.Row.Gap(6).Padding(3, 8).Radius(6).AlignItems(ui.Center)
		if row.Hovered() {
			row.Background(t.SurfaceHover)
		}
		row.Children(func() {
			ui.Box(c).Size(14, 14).Children(func() {
				ui.Icon(c, iconChevron).FontSize(11).TextColor(t.TextMuted).Rotate(arrowAngle(*openPtr))
			})
			ui.Icon(c, iconFolder).FontSize(13).TextColor(t.TextMuted)
			label := ui.Text(c, entry.Name()).FontSize(12).NoWrap().Ellipsis("…")
			if entry.Ignored {
				label.TextColor(pal(c).subtle)
			}
		})
		if row.Clicked() {
			if !*openPtr && gp.treeChildren[dir] == nil && !gp.treeLoading[dir] {
				a.loadTreeFolder(e, cwd, dir)
			}
			*openPtr = !*openPtr
		}
		item.Group(func() {
			if gp.treeLoading[dir] {
				ui.Spinner(c)
				return
			}
			if gp.treeErr[dir] != "" {
				ui.Text(c, gp.treeErr[dir]).FontSize(11).TextColor(t.Danger)
				return
			}
			if gp.treeTruncated[dir] {
				ui.Text(c, "list truncated").FontSize(11).TextColor(t.TextMuted)
			}
			a.treeRender(c, e, gp, cwd, dir)
		})
		return
	}
	c.Key(entry.Path)
	item := tree.Item(nil)
	row := item.Row.Gap(6).Padding(3, 8).Radius(6).AlignItems(ui.Center)
	if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	row.Children(func() {
		ui.Box(c).Size(14, 14)
		fIcon, fColor := fileIconFor(entry.Path)
		ic := ui.Icon(c, fIcon).FontSize(13)
		if fColor != (ui.Color{}) && !entry.Ignored {
			ic.TextColor(fColor)
		} else {
			ic.TextColor(t.TextMuted)
		}
		label := ui.Text(c, entry.Name()).FontSize(12).NoWrap().Ellipsis("…")
		if entry.Ignored {
			label.TextColor(pal(c).subtle)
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
func fileIconFor(path string) (*ui.SVG, ui.Color) {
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
	return iconFile, ui.Color{}
}

// fileViewer renders the read-only file viewer: the code editor in
// read-only mode, highlighted in the language the file's content gives.
func (a *App) fileViewer(c *ui.Context, e *Env, gp *gitPanel, cwd string) {
	t := c.Theme()

	ui.Column(c).Grow(1).Shrink(1).MinHeight(0).Children(func() {
		ui.Row(c).Gap(8).Padding(10, 12).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
			if backButton(c, "Back to tree").Clicked() {
				gp.fileView.Path = ""
				gp.fileView.Contents = ""
				gp.fileView.Truncated = false
				gp.fileView.Err = ""
				return
			}
			fIcon, fColor := fileIconFor(gp.fileView.Path)
			fic := ui.Icon(c, fIcon).FontSize(13)
			if fColor != (ui.Color{}) {
				fic.TextColor(fColor)
			} else {
				fic.TextColor(t.TextMuted)
			}
			ui.Text(c, gp.fileView.Path).FontSize(12).Grow(1).NoWrap().Ellipsis("…").Selectable()
			if serverEditor(e) != "" && iconButton(c, iconCode, "Open on server").Clicked() {
				a.openOnServer(e, cwd, gp.fileView.Path)
			}
			if gp.fileView.Truncated {
				ui.Text(c, "truncated").FontSize(10).TextColor(t.Warning)
			}
		})

		if gp.fileView.Loading {
			centered(c, func() { ui.Spinner(c) })
			return
		}
		if gp.fileView.Err != "" {
			centered(c, func() { ui.Text(c, gp.fileView.Err).Wrap().FontSize(12).TextColor(t.Danger) })
			return
		}
		if gp.fileView.Contents == "" {
			centered(c, func() { ui.Text(c, "empty").FontSize(12).TextColor(t.TextMuted) })
			return
		}
		editor.View(c, a.fileEditorState(gp)).Grow(1).Shrink(1).MinHeight(0).FillWidth()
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
func backButton(c *ui.Context, label string) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c).Label(label).Tooltip(label).Padding(6).Radius(8)
	if b.Hovered() {
		b.Background(t.SurfacePressed)
	}
	b.Children(func() { ui.Icon(c, iconChevron).FontSize(16).TextColor(t.TextMuted).Rotate(90) })
	return b
}
