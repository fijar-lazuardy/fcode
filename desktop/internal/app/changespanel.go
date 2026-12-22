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
	// PORT: changesPanel waits for its port to MyGo 1.0.
}

// branchCompareRow picks the base branch for the Branch source. Until the
// branch list lands it shows a spinner; after that it is a plain Select
// over the local branches, defaulting to the repository default.
func (a *App) branchCompareRow(e *Env, gp *gitPanel, cwd string) {
	// PORT: branchCompareRow waits for its port to MyGo 1.0.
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
	// PORT: changesDiff waits for its port to MyGo 1.0.
}

// fileDiffView renders one file's diff with MyGo's diff viewer: syntax
// highlighting in the file's language, old/new gutters, and unchanged runs
// collapsed behind separators that expand in place. SetPatch highlights
// each hunk on its own from its first line, as git colors it.
func (a *App) fileDiffView(e *Env, gp *gitPanel, fd *parsedFileDiff) {
	// PORT: fileDiffView waits for its port to MyGo 1.0.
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
	// PORT: treeRender waits for its port to MyGo 1.0.
}

// treeNode renders one tree row: chevron for folders, a colored file icon
// for files, dimmed when the entry is gitignored. Clicking a file opens
// the read-only viewer; clicking a folder toggles it (loading on first open).
func (a *App) treeNode(e *Env, gp *gitPanel, cwd string, entry fileEntry) {
	// PORT: treeNode waits for its port to MyGo 1.0.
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
	// PORT: fileViewer waits for its port to MyGo 1.0.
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
	// PORT: backButton waits for its port to MyGo 1.0.
	return ui.Box()
}
