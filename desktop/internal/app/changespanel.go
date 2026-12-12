package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

// changesPanel is the thread's right-hand panel. It shows the changed files
// of a source — the working tree or this thread — and the diff of the file
// selected below the list. It also has a Files view showing the workspace tree.
func (a *App) changesPanel(c *ui.Context, e *Env, cwd string) {
	t := c.Theme()
	gp := a.getGitPanel(e)

	ui.Column(c).Fill().Children(func() {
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
			gp.viewIdx = 0
			gp.selectedFile = ""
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
		// The source selector: the working tree's changes, or this thread's.
		seg := segmented(c.Key("changes-source"), &gp.sourceIdx, "Working tree", "This thread")
		if seg.Changed() {
			gp.source = "working"
			if gp.sourceIdx == 1 {
				gp.source = "thread"
			}
			gp.selectedFile = ""
			a.loadChangesSource(e, cwd)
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
			centered(c, func() { ui.Text(c, "No changes").TextColor(t.TextMuted) })
			return
		}

		if gp.source == "working" {
			ui.Text(c, fmt.Sprintf("%d file%s changed  (+%d / -%d)",
				len(files), plural(len(files)), gp.insertions, gp.deletions)).
				FontSize(12).TextColor(t.TextMuted)
		}
		ui.Column(c).Grow(1).Padding(10, 12).Gap(2).Children(func() {
			for _, f := range files {
				a.fileRow(c, e, gp, f)
			}
		})
	})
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
	if gp.source == "thread" {
		gp.turnDiffText = ""
		a.parseThreadDiffFiles(gp)
		a.loadThreadDiff(e, a.threadID)
		return
	}
	a.loadGitStatus(e, cwd)
	a.loadDiffPreview(e, cwd)
}

// changesFiles lists the changed files of the selected source, with the
// counts the row shows. The working tree's come from vcs.refreshStatus; the
// thread's are the files its diff touches.
func (a *App) changesFiles(gp *gitPanel) []changedFile {
	if gp.source == "working" {
		return gp.files
	}
	return gp.threadDiffFiles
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
			if iconButton(c, iconChevron, "Back to files").Clicked() {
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

// fileDiffView renders one file's diff: the gutters and tints of every line,
// and the unchanged runs folded behind "N unmodified lines" bars the user can
// open.
func (a *App) fileDiffView(c *ui.Context, e *Env, gp *gitPanel, fd *parsedFileDiff) {
	t := c.Theme()
	addBg := ui.RGBA(34, 197, 94, 0.08)
	delBg := ui.RGBA(239, 68, 68, 0.08)
	if !t.Dark {
		addBg = ui.RGBA(34, 197, 94, 0.12)
		delBg = ui.RGBA(239, 68, 68, 0.12)
	}

	ui.Column(c).Grow(1).Gap(0).Children(func() {
		bars := fd.Bars
		barAt := map[int]*foldBar{}
		for i := range bars {
			barAt[bars[i].Start] = &bars[i]
		}
		for i := range fd.Lines {
			line := &fd.Lines[i]
			if line.Folded {
				continue
			}
			a.diffLineRow(c, e, gp, fd, line, addBg, delBg)
			if bar, ok := barAt[i+1]; ok && !gp.openedBars[barKey(fd.Path(), bar.Start)] {
				a.foldBarRow(c, e, gp, fd, bar)
			}
		}
	})
}

// foldBarRow renders one "N unmodified lines" bar; choosing it opens the run.
func (a *App) foldBarRow(c *ui.Context, e *Env, gp *gitPanel, fd *parsedFileDiff, bar *foldBar) {
	b := ui.ButtonBase(c).Label("Show unmodified lines").Padding(2, 8).Radius(4).AlignItems(ui.Center).Justify(ui.Start)
	if b.Hovered() {
		b.Background(pal(c).card)
	}
	b.Children(func() {
		ui.Text(c, fmt.Sprintf("%d unmodified lines", bar.Count)).
			FontSize(11).TextColor(pal(c).subtle)
	})
	if b.Clicked() {
		if gp.openedBars == nil {
			gp.openedBars = map[string]bool{}
		}
		gp.openedBars[barKey(fd.Path(), bar.Start)] = true
	}
}

// diffLineRow renders one diff line: gutters, tint, and the comment action
// that prefills the composer with `file:line`.
func (a *App) diffLineRow(c *ui.Context, e *Env, gp *gitPanel, fd *parsedFileDiff, line *diffLine, addBg, delBg ui.Color) {
	t := c.Theme()
	var bg ui.Color
	var fg ui.Color
	switch line.Kind {
	case '+':
		bg, fg = addBg, t.Success
	case '-':
		bg, fg = delBg, t.Danger
	case 'b':
		fg = t.TextMuted
	default:
		fg = t.Text
	}

	b := ui.ButtonBase(c).Label("Diff line").Padding(0, 4).Radius(0).Gap(0).AlignItems(ui.Start).Justify(ui.Start)
	if bg != (ui.Color{}) {
		b.Background(bg)
	}
	hover := e != nil && b.Hovered()
	b.Children(func() {
		old, new := "", ""
		if line.Old > 0 {
			old = fmt.Sprintf("%d", line.Old)
		}
		if line.New > 0 {
			new = fmt.Sprintf("%d", line.New)
		}
		ui.Text(c, fmt.Sprintf("%4s %4s", old, new)).FontSize(11).Font("monospace").TextColor(pal(c).subtle).MinWidth(44)
		el := ui.Text(c, line.Text).FontSize(11).Font("monospace").Selectable().Wrap().Grow(1)
		if fg != (ui.Color{}) {
			el.TextColor(fg)
		}
		if hover {
			if iconButton(c, iconMessageCircle, "Comment on this line").Clicked() {
				a.prefillComposerWithLine(e, fd.Path(), line.New, line.Text)
			}
		}
	})
	if hover && b.Clicked() {
		a.prefillComposerWithLine(e, fd.Path(), line.New, line.Text)
	}
}

// barKey names a fold bar the user opened, for the panel's state.
func barKey(path string, start int) string {
	return path + "@" + fmt.Sprint(start)
}

// selectedDiff is the parsed file whose path is gp.selectedFile, or nil.
func (gp *gitPanel) selectedDiff() *parsedFileDiff {
	diff := gp.diffText
	if gp.source == "thread" {
		diff = gp.turnDiffText
	}
	if gp.selectedFile == "" || diff == "" {
		return nil
	}
	files := parseUnifiedDiff(diff)
	for i := range files {
		if files[i].Path() == gp.selectedFile {
			foldContext(&files[i])
			return &files[i]
		}
	}
	return nil
}

// filesView renders the workspace file tree and the file viewer.
func (a *App) filesView(c *ui.Context, e *Env, gp *gitPanel, cwd string) {
	t := c.Theme()

	// If a file is being viewed, show the viewer.
	if gp.fileView.Path != "" {
		a.fileViewer(c, e, gp, cwd)
		return
	}

	// Show the tree.
	ui.Column(c).Grow(1).Padding(10, 12).Gap(2).Children(func() {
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
	})
}

// treeRender recursively renders the tree items for a directory.
func (a *App) treeRender(c *ui.Context, e *Env, gp *gitPanel, cwd, dir string) {
	children := gp.treeChildren[dir]
	if children == nil {
		return
	}

	ui.Tree(c, func() {
		for _, entry := range children {
			if entry.IsDir() {
				a.treeFolder(c, e, gp, cwd, dir, entry)
			} else {
				a.treeFile(c, e, gp, cwd, entry)
			}
		}
	})
}

// treeFolder renders a folder item in the tree.
func (a *App) treeFolder(c *ui.Context, e *Env, gp *gitPanel, cwd, parentDir string, entry fileEntry) {
	t := c.Theme()
	dir := entry.Path

	// Get or create the pointer to the open state.
	openPtr, ok := gp.treeOpen[dir]
	if !ok {
		val := false
		openPtr = &val
		gp.treeOpen[dir] = openPtr
	}

	ui.TreeItem(c, entry.Name(), openPtr, func() {
		if gp.treeLoading[dir] {
			ui.Spinner(c)
			return
		}
		if gp.treeErr[dir] != "" {
			ui.Text(c, gp.treeErr[dir]).FontSize(11).TextColor(t.Danger)
			return
		}
		if gp.treeChildren[dir] == nil {
			// Load on first open.
			a.loadTreeFolder(e, cwd, dir)
			return
		}
		a.treeRender(c, e, gp, cwd, dir)
	})
}

// treeFile renders a file item in the tree.
func (a *App) treeFile(c *ui.Context, e *Env, gp *gitPanel, cwd string, entry fileEntry) {
	// For files, we use a nil open and nil children to make it a leaf.
	// The click is handled by checking if the TreeItem was clicked.
	// However, ui.TreeItem doesn't expose Clicked() directly on the returned element.
	// We'll use a workaround: render the label and check for clicks on the context.
	// Actually, looking at the tree.go source, TreeItem with nil open and nil children
	// makes it a leaf, and the row itself is clickable. We need to check if it was clicked.
	// Let's use the element's Clicked() method if available, or use a different approach.

	// For now, let's just render the label and add a comment that this needs to be fixed.
	// The proper way would be to use the treeItemParts.Row.Clicked(), but that's not exposed.
	ui.TreeItem(c, entry.Name(), nil, nil)

	// TODO: Handle file clicks to open the file viewer.
	// The ui.TreeItem API doesn't expose Clicked() directly for leaf items.
	// We may need to use TreeBase instead of Tree for more control.
}

// fileViewer renders the read-only file viewer with line numbers.
func (a *App) fileViewer(c *ui.Context, e *Env, gp *gitPanel, cwd string) {
	t := c.Theme()

	ui.Column(c).Fill().Children(func() {
		// Header with back button and file path.
		ui.Row(c).Gap(8).Padding(10, 12).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
			if iconButton(c, iconChevron, "Back to tree").Clicked() {
				gp.fileView.Path = ""
				gp.fileView.Contents = ""
				gp.fileView.Truncated = false
				gp.fileView.Err = ""
				return
			}
			ui.Text(c, gp.fileView.Path).FontSize(12).Grow(1).NoWrap().Ellipsis("…").Selectable()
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
			centered(c, func() { ui.Text(c, "Empty file").TextColor(t.TextMuted) })
			return
		}

		// Render the file contents with line numbers in a List for virtualization.
		lines := strings.Split(gp.fileView.Contents, "\n")
		list := a.listState("file-viewer")
		list.FollowEnd = false
		ui.List(c.Key("file-viewer-lines"), list, len(lines), func(i int) {
			ui.Row(c).Gap(0).Padding(0, 4).Children(func() {
				ui.Text(c, fmt.Sprintf("%4d", i+1)).FontSize(11).Font("monospace").TextColor(pal(c).subtle).MinWidth(44)
				ui.Text(c, lines[i]).FontSize(11).Font("monospace").Selectable().Wrap().Grow(1)
			})
		}).MaxHeight(600).Radius(8).Background(t.SurfaceHover).Padding(4, 0)
	})
}
