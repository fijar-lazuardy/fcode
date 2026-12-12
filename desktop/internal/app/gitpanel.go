package app

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

const (
	gitTabActions = iota
	gitTabFiles
	gitTabDiff
	gitTabBrowse
)

// gitPanel holds the git operations state for a thread's workspace.
type gitPanel struct {
	open    bool
	loading bool
	running bool
	err     string
	result  string
	tab     int

	// vcs status fields
	isRepo         bool
	refName        string
	hasChanges     bool
	files          []changedFile
	insertions     int
	deletions      int
	hasUpstream    bool
	aheadCount     int
	behindCount    int
	prURL          string
	prNumber       int
	sourceProvider string

	// diff viewer
	diffText    string
	diffFiles   []diffFileStat
	diffLoading bool
	diffErr     string

	// changes view of the right panel
	source          string          // "working" or "thread": which diff the panel shows
	sourceIdx       int             // the segmented control's index: 0 working, 1 thread
	viewIdx         int             // the segmented control's index: 0 changes, 1 files
	threadDiffFiles []changedFile   // the thread's diff's files, parsed once on load
	openedBars      map[string]bool // file path + fold bar start, of runs the user opened

	// files view of the right panel
	treeChildren map[string][]fileEntry // key = relative dir ("" = root), loaded folders
	treeOpen     map[string]*bool       // key = relative dir, open state (pointer for ui.Tree)
	treeLoading  map[string]bool        // key = relative dir, loading state
	treeErr      map[string]string      // key = relative dir, error message
	fileView     struct {
		Path      string // workspace-relative path of the file being viewed
		Contents  string // file contents
		Truncated bool   // whether the file was truncated
		Loading   bool   // whether the file is loading
		Err       string // error message if loading failed
	}

	// diff options
	hideWhitespace bool
	collapsedFiles map[string]bool // file path -> collapsed state
	diffExpanded   bool            // show full height diff

	// turn diff (full thread diff)
	turnDiffText    string
	turnDiffLoading bool
	turnDiffErr     string

	// user input
	commitMsg    string
	selectedFile string // path of file selected for detail diff

	// text generation model selection
	textGenModel       *state.ModelSelection
	textGenModelLoaded bool
	textGenModelOpen   bool // popover open

	// file browser
	fileBrowserOpen    bool
	fileBrowserPath    string // current directory, workspace-relative ("" is the root)
	fileBrowserFiles   []fileEntry
	fileBrowserLoading bool
	fileBrowserErr     string
}

type changedFile struct {
	Path       string `json:"path"`
	Insertions int    `json:"insertions"`
	Deletions  int    `json:"deletions"`
}

// fileEntry is one ProjectEntry from projects.listEntries; Path is
// workspace-relative.
type fileEntry struct {
	Path    string `json:"path"`
	Kind    string `json:"kind"`
	Ignored bool   `json:"ignored"`
}

func (f fileEntry) IsDir() bool  { return f.Kind == "directory" }
func (f fileEntry) Name() string { return filepath.Base(f.Path) }

type diffFileStat struct {
	Path         string  `json:"path"`
	PreviousPath *string `json:"previousPath"`
	ChangeType   string  `json:"changeType"`
	Additions    int     `json:"additions"`
	Deletions    int     `json:"deletions"`
}

// vcsStatusResult matches the JSON shape of VcsRefreshStatusResult.
type vcsStatusResult struct {
	IsRepo                bool    `json:"isRepo"`
	RefName               *string `json:"refName"`
	HasWorkingTreeChanges bool    `json:"hasWorkingTreeChanges"`
	WorkingTree           struct {
		RootPath   string        `json:"rootPath"`
		Files      []changedFile `json:"files"`
		Insertions int           `json:"insertions"`
		Deletions  int           `json:"deletions"`
	} `json:"workingTree"`
	HasUpstream           bool `json:"hasUpstream"`
	AheadCount            int  `json:"aheadCount"`
	BehindCount           int  `json:"behindCount"`
	SourceControlProvider *struct {
		Kind string `json:"kind"`
		Name string `json:"name"`
	} `json:"sourceControlProvider"`
	Pr *struct {
		Number int    `json:"number"`
		URL    string `json:"url"`
		Title  string `json:"title"`
		State  string `json:"state"`
	} `json:"pr"`
}

// diffPreviewResult matches the JSON shape of ReviewDiffPreviewResult.
type diffPreviewResult struct {
	Sources []struct {
		Kind  string         `json:"kind"`
		Title string         `json:"title"`
		Diff  string         `json:"diff"`
		Files []diffFileStat `json:"files"`
	} `json:"sources"`
}

// threadDiffResult matches the JSON shape of OrchestrationGetFullThreadDiffResult.
type threadDiffResult struct {
	Diff         string `json:"diff"`
	Repositories []struct {
		Name           string `json:"name"`
		RepositoryPath string `json:"repositoryPath"`
		RelativePath   string `json:"relativePath"`
		Diff           string `json:"diff"`
	} `json:"repositories"`
}

// gitRunResult matches the JSON shape of GitRunStackedActionResult.
type gitRunResult struct {
	Action string `json:"action"`
	Branch struct {
		Status string  `json:"status"`
		Name   *string `json:"name"`
	} `json:"branch"`
	Commit struct {
		Status    string  `json:"status"`
		CommitSha *string `json:"commitSha"`
		Subject   *string `json:"subject"`
	} `json:"commit"`
	Push struct {
		Status string  `json:"status"`
		Branch *string `json:"branch"`
	} `json:"push"`
	Pr struct {
		Status string  `json:"status"`
		URL    *string `json:"url"`
		Number *int    `json:"number"`
		Title  *string `json:"title"`
	} `json:"pr"`
	Toast struct {
		Title       string `json:"title"`
		Description string `json:"description"`
	} `json:"toast"`
}

func (a *App) gitPanelKey(e *Env) string {
	return e.ID() + "/" + a.threadID + "/git"
}

func (a *App) getGitPanel(e *Env) *gitPanel {
	key := a.gitPanelKey(e)
	if a.gitPanels == nil {
		a.gitPanels = map[string]*gitPanel{}
	}
	gp := a.gitPanels[key]
	if gp == nil {
		gp = &gitPanel{
			source:       "working",
			treeChildren: map[string][]fileEntry{},
			treeOpen:     map[string]*bool{},
			treeLoading:  map[string]bool{},
			treeErr:      map[string]string{},
		}
		a.gitPanels[key] = gp
	}
	return gp
}

// serverSettingsResult is the subset of server.getSettings we care about.
type serverSettingsResult struct {
	TextGenerationModelSelection      *state.ModelSelection `json:"textGenerationModelSelection"`
	SourceControlWriterModelSelection *state.ModelSelection `json:"sourceControlWriterModelSelection"`
}

func (a *App) loadTextGenModel(e *Env) {
	gp := a.getGitPanel(e)
	if gp.textGenModelLoaded {
		return
	}
	later(a, func(ctx context.Context) (serverSettingsResult, error) {
		var res serverSettingsResult
		raw, err := e.backend.Call(ctx, "server.getSettings", map[string]any{})
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		return res, err
	}, func(res serverSettingsResult, err error) {
		gp.textGenModelLoaded = true
		if err != nil {
			return
		}
		if res.SourceControlWriterModelSelection != nil {
			gp.textGenModel = res.SourceControlWriterModelSelection
		} else if res.TextGenerationModelSelection != nil {
			gp.textGenModel = res.TextGenerationModelSelection
		}
	})
}

func (a *App) setTextGenModel(e *Env, sel state.ModelSelection) {
	gp := a.getGitPanel(e)
	gp.textGenModel = &sel
	later(a, func(ctx context.Context) (json.RawMessage, error) {
		return e.backend.Call(ctx, "server.updateSettings", map[string]any{
			"patch": map[string]any{
				"sourceControlWriterModelSelection": sel,
			},
		})
	}, func(_ json.RawMessage, err error) {
		if err != nil {
			gp.err = "Model not saved: " + friendly(err)
		}
	})
}

func (a *App) loadGitStatus(e *Env, cwd string) {
	gp := a.getGitPanel(e)
	if gp.loading || cwd == "" {
		return
	}
	gp.loading = true
	gp.err = ""
	later(a, func(ctx context.Context) (vcsStatusResult, error) {
		var res vcsStatusResult
		raw, err := e.backend.Call(ctx, "vcs.refreshStatus", map[string]any{"cwd": cwd})
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		return res, err
	}, func(res vcsStatusResult, err error) {
		gp.loading = false
		if err != nil {
			gp.err = friendly(err)
			return
		}
		gp.isRepo = res.IsRepo
		if res.RefName != nil {
			gp.refName = *res.RefName
		} else {
			gp.refName = ""
		}
		gp.hasChanges = res.HasWorkingTreeChanges
		gp.files = res.WorkingTree.Files
		gp.insertions = res.WorkingTree.Insertions
		gp.deletions = res.WorkingTree.Deletions
		gp.hasUpstream = res.HasUpstream
		gp.aheadCount = res.AheadCount
		gp.behindCount = res.BehindCount
		if res.Pr != nil {
			gp.prURL = res.Pr.URL
			gp.prNumber = res.Pr.Number
		} else {
			gp.prURL = ""
			gp.prNumber = 0
		}
		if res.SourceControlProvider != nil {
			gp.sourceProvider = res.SourceControlProvider.Kind
		}
	})
}

func (a *App) loadDiffPreview(e *Env, cwd string) {
	gp := a.getGitPanel(e)
	if gp.diffLoading {
		return
	}
	gp.diffLoading = true
	gp.diffErr = ""
	later(a, func(ctx context.Context) (diffPreviewResult, error) {
		var res diffPreviewResult
		raw, err := e.backend.Call(ctx, "review.getDiffPreview", map[string]any{
			"cwd":        cwd,
			"sourceKind": "working-tree",
		})
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		return res, err
	}, func(res diffPreviewResult, err error) {
		gp.diffLoading = false
		if err != nil {
			gp.diffErr = friendly(err)
			return
		}
		var allDiff strings.Builder
		var allFiles []diffFileStat
		for _, src := range res.Sources {
			if src.Diff != "" {
				allDiff.WriteString(src.Diff)
			}
			allFiles = append(allFiles, src.Files...)
		}
		gp.diffText = allDiff.String()
		gp.diffFiles = allFiles
	})
}

func (a *App) loadThreadDiff(e *Env, threadID string) {
	gp := a.getGitPanel(e)
	if gp.turnDiffLoading {
		return
	}
	gp.turnDiffLoading = true
	gp.turnDiffErr = ""
	later(a, func(ctx context.Context) (threadDiffResult, error) {
		var res threadDiffResult
		raw, err := e.backend.Call(ctx, "orchestration.getFullThreadDiff", map[string]any{
			"threadId":    threadID,
			"toTurnCount": 999999,
		})
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		return res, err
	}, func(res threadDiffResult, err error) {
		gp.turnDiffLoading = false
		if err != nil {
			gp.turnDiffErr = friendly(err)
			return
		}
		var buf strings.Builder
		if res.Diff != "" {
			buf.WriteString(res.Diff)
		}
		for _, repo := range res.Repositories {
			if repo.Diff != "" {
				buf.WriteString("\n")
				buf.WriteString(repo.Diff)
			}
		}
		gp.turnDiffText = buf.String()
		a.parseThreadDiffFiles(gp)
	})
}

// parseThreadDiffFiles lists the files a thread diff covers, parsed once on
// load so the panel's file list is not re-parsed every frame.
func (a *App) parseThreadDiffFiles(gp *gitPanel) {
	if gp.turnDiffText == "" {
		gp.threadDiffFiles = nil
		return
	}
	var files []changedFile
	for _, f := range parseUnifiedDiff(gp.turnDiffText) {
		add, del := 0, 0
		for _, l := range f.Lines {
			if l.Kind == '+' {
				add++
			} else if l.Kind == '-' {
				del++
			}
		}
		files = append(files, changedFile{Path: f.Path(), Insertions: add, Deletions: del})
	}
	gp.threadDiffFiles = files
}

func (a *App) runGitAction(e *Env, cwd, action string) {
	gp := a.getGitPanel(e)
	if gp.running {
		return
	}
	gp.running = true
	gp.err, gp.result = "", ""

	input := map[string]any{
		"actionId": session.NewID(),
		"cwd":      cwd,
		"action":   action,
	}
	if msg := strings.TrimSpace(gp.commitMsg); msg != "" {
		input["commitMessage"] = msg
	}
	if a.threadID != "" {
		input["threadId"] = a.threadID
	}

	later(a, func(ctx context.Context) (gitRunResult, error) {
		var res gitRunResult
		raw, err := e.backend.Call(ctx, "git.runStackedAction", input)
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		return res, err
	}, func(res gitRunResult, err error) {
		gp.running = false
		if err != nil {
			gp.err = friendly(err)
			return
		}
		gp.result = res.Toast.Title
		if res.Toast.Description != "" {
			gp.result += " — " + res.Toast.Description
		}
		if strings.Contains(action, "commit") && res.Commit.Status == "created" {
			gp.commitMsg = ""
		}
		gp.loading = false
		a.loadGitStatus(e, cwd)
	})
}

// gitBranchBadge renders the git branch indicator in the thread header.
func (a *App) gitBranchBadge(c *ui.Context, e *Env, cwd string) {
	t := c.Theme()
	gp := a.getGitPanel(e)
	if !gp.isRepo && !gp.loading {
		return
	}
	label := gp.refName
	if label == "" {
		label = "git"
	}

	b := ui.ButtonBase(c).Label("Git operations").Tooltip("Git operations").Padding(4, 8).Radius(6).Gap(4).AlignItems(ui.Center)
	if gp.open {
		b.Background(t.SurfacePressed)
	} else if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		ui.Icon(c, iconGitBranch).FontSize(12).TextColor(t.TextMuted)
		ui.Text(c, label).FontSize(11).TextColor(t.TextMuted).NoWrap()
		if gp.hasChanges {
			ui.Box(c).Size(6, 6).Radius(3).Background(t.Warning)
		}
		if gp.aheadCount > 0 {
			ui.Text(c, fmt.Sprintf("↑%d", gp.aheadCount)).FontSize(10).TextColor(t.TextMuted)
		}
	})
	if b.Clicked() {
		gp.open = !gp.open
		if gp.open {
			a.loadGitStatus(e, cwd)
			a.loadTextGenModel(e)
		}
	}
}

// gitActionPanel renders the expanded git operations card below the header.
func (a *App) gitActionPanel(c *ui.Context, e *Env, cwd string) {
	gp := a.getGitPanel(e)
	if !gp.open || !gp.isRepo {
		return
	}
	t := c.Theme()

	centered(c, func() {
		card(c.Key("git-panel")).Gap(10).Padding(12, 14).Margin(0, 20, 0, 20).Children(func() {
			// Header
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, iconGitBranch).FontSize(14).TextColor(t.TextMuted)
				ui.Text(c, gp.refName).FontWeight(600).FontSize(13)
				ui.Spacer(c)
				if gp.loading || gp.diffLoading || gp.turnDiffLoading {
					ui.Spinner(c)
				}
				if iconButton(c, iconRefresh, "Refresh").Clicked() {
					a.loadGitStatus(e, cwd)
					if gp.tab == gitTabDiff {
						a.loadDiffPreview(e, cwd)
					}
				}
				if iconButton(c, iconX, "Close").Clicked() {
					gp.open = false
				}
			})

			// Tabs
			if segmented(c.Key("git-tab"), &gp.tab, "Actions", "Files", "Diff", "Browse").Changed() {
				if gp.tab == gitTabDiff && gp.diffText == "" && !gp.diffLoading {
					a.loadDiffPreview(e, cwd)
				}
				if gp.tab == gitTabBrowse && len(gp.fileBrowserFiles) == 0 && !gp.fileBrowserLoading {
					a.loadFileBrowser(e, cwd, "")
				}
			}

			switch gp.tab {
			case gitTabActions:
				a.gitActionsTab(c, e, gp, cwd)
			case gitTabFiles:
				a.gitFilesTab(c, e, gp, cwd)
			case gitTabDiff:
				a.gitDiffTab(c, e, gp, cwd)
			case gitTabBrowse:
				a.gitBrowseTab(c, e, gp, cwd)
			}
		})
	})
}

// gitActionsTab renders the commit/push/PR controls.
func (a *App) gitActionsTab(c *ui.Context, e *Env, gp *gitPanel, cwd string) {
	t := c.Theme()
	ready := e.conn.Kind == session.Ready && !gp.running

	// Status summary
	if gp.hasChanges {
		summary := fmt.Sprintf("%d changed file", len(gp.files))
		if len(gp.files) != 1 {
			summary += "s"
		}
		if gp.insertions > 0 || gp.deletions > 0 {
			summary += fmt.Sprintf("  (+%d / -%d)", gp.insertions, gp.deletions)
		}
		ui.Text(c, summary).FontSize(12).TextColor(t.TextMuted)
	} else {
		ui.Text(c, "Working tree clean").FontSize(12).TextColor(t.Success)
	}

	// Remote status
	if gp.hasUpstream {
		var parts []string
		if gp.aheadCount > 0 {
			parts = append(parts, fmt.Sprintf("%d ahead", gp.aheadCount))
		}
		if gp.behindCount > 0 {
			parts = append(parts, fmt.Sprintf("%d behind", gp.behindCount))
		}
		if len(parts) > 0 {
			ui.Text(c, strings.Join(parts, ", ")+" of remote").FontSize(12).TextColor(t.TextMuted)
		}
	}

	if gp.prURL != "" {
		ui.Text(c, fmt.Sprintf("PR #%d", gp.prNumber)).FontSize(12).TextColor(t.Accent)
	}

	// Text generation model
	a.textGenModelRow(c, e, gp)

	// Commit message
	ui.Column(c).Gap(4).Children(func() {
		sectionLabel(c, "Commit message")
		ui.TextAreaBase(c.Key("git-commit-msg"), &gp.commitMsg).
			Placeholder("Leave empty for auto-generated message").
			Label("Commit message").Lines(2, 4)
	})

	// Action buttons
	ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
		canCommit := ready && gp.hasChanges
		canPush := ready
		canPR := ready && gp.sourceProvider != ""

		if gitActionButton(c, iconGitCommit, "Commit", canCommit, gp.running).Clicked() {
			a.runGitAction(e, cwd, "commit")
		}
		if gitActionButton(c, iconUpload, "Push", canPush, gp.running).Clicked() {
			a.runGitAction(e, cwd, "push")
		}
		if gitActionButton(c, iconGitPullRequest, "Create PR", canPR, gp.running).Clicked() {
			a.runGitAction(e, cwd, "create_pr")
		}
		ui.Box(c).Width(1).Height(20).Background(t.Border)
		if gitActionButton(c, iconArrowUp, "Commit & Push", canCommit, gp.running).Clicked() {
			a.runGitAction(e, cwd, "commit_push")
		}
		if gitActionButton(c, iconGitPullRequest, "Commit, Push & PR", canCommit && gp.sourceProvider != "", gp.running).Clicked() {
			a.runGitAction(e, cwd, "commit_push_pr")
		}
	})

	if gp.err != "" {
		ui.Text(c, gp.err).Wrap().FontSize(12).TextColor(t.Danger)
	}
	if gp.result != "" {
		ui.Text(c, gp.result).Wrap().FontSize(12).TextColor(t.Success)
	}
}

// gitFilesTab renders the file tree of changed files.
func (a *App) gitFilesTab(c *ui.Context, e *Env, gp *gitPanel, cwd string) {
	t := c.Theme()

	if !gp.hasChanges || len(gp.files) == 0 {
		ui.Text(c, "No changed files").FontSize(12).TextColor(t.TextMuted)
		return
	}

	// Summary line
	ui.Text(c, fmt.Sprintf("%d file%s changed  (+%d / -%d)",
		len(gp.files), plural(len(gp.files)), gp.insertions, gp.deletions)).
		FontSize(12).TextColor(t.TextMuted)

	// Thread diff button
	if gp.turnDiffText == "" && !gp.turnDiffLoading && a.threadID != "" {
		if ui.Button(c, "Load thread diff").Clicked() {
			a.loadThreadDiff(e, a.threadID)
		}
	}
	if gp.turnDiffErr != "" {
		ui.Text(c, gp.turnDiffErr).Wrap().FontSize(12).TextColor(t.Danger)
	}

	// File list
	ui.Column(c).Gap(2).Children(func() {
		for _, f := range gp.files {
			a.fileRow(c, e, gp, f)
		}
	})
}

// fileRow renders one changed file with stats and a comment button.
func (a *App) fileRow(c *ui.Context, e *Env, gp *gitPanel, f changedFile) {
	t := c.Theme()
	selected := gp.selectedFile == f.Path

	b := ui.ButtonBase(c).Label(f.Path).Padding(4, 8).Radius(6).Gap(8).AlignItems(ui.Center).Justify(ui.Start)
	if selected {
		b.Background(t.SurfacePressed)
	} else if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		ui.Icon(c, iconFile).FontSize(12).TextColor(t.TextMuted)
		ui.Text(c, filepath.Base(f.Path)).FontSize(12).Grow(1).NoWrap().Ellipsis("…")

		dir := filepath.Dir(f.Path)
		if dir != "." && dir != "" {
			ui.Text(c, dir).FontSize(10).TextColor(pal(c).subtle).NoWrap().Ellipsis("…").MaxWidth(200)
		}

		if f.Insertions > 0 {
			ui.Text(c, fmt.Sprintf("+%d", f.Insertions)).FontSize(10).TextColor(t.Success)
		}
		if f.Deletions > 0 {
			ui.Text(c, fmt.Sprintf("-%d", f.Deletions)).FontSize(10).TextColor(t.Danger)
		}

		if iconButton(c, iconMessageCircle, "Comment on "+filepath.Base(f.Path)).Clicked() {
			a.prefillComposer(e, f.Path)
		}
	})
	if b.Clicked() {
		if selected {
			gp.selectedFile = ""
		} else {
			gp.selectedFile = f.Path
		}
	}
}

// gitDiffTab renders the unified diff text.
func (a *App) gitDiffTab(c *ui.Context, e *Env, gp *gitPanel, cwd string) {
	t := c.Theme()

	if gp.diffErr != "" {
		ui.Text(c, gp.diffErr).Wrap().FontSize(12).TextColor(t.Danger)
		return
	}
	if gp.diffLoading {
		return
	}

	// Diff options toolbar
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		// Whitespace toggle
		wsLabel := "Show whitespace"
		if gp.hideWhitespace {
			wsLabel = "Whitespace hidden"
		}
		if toggleButton(c, iconEye, wsLabel, !gp.hideWhitespace).Clicked() {
			gp.hideWhitespace = !gp.hideWhitespace
		}

		// Expand/collapse toggle
		expandLabel := "Expand"
		if gp.diffExpanded {
			expandLabel = "Collapse"
		}
		if toggleButton(c, iconChevron, expandLabel, gp.diffExpanded).Clicked() {
			gp.diffExpanded = !gp.diffExpanded
		}

		ui.Spacer(c)

		// File count summary
		if len(gp.diffFiles) > 0 {
			ui.Text(c, fmt.Sprintf("%d file%s", len(gp.diffFiles), plural(len(gp.diffFiles)))).
				FontSize(11).TextColor(t.TextMuted)
		}
	})

	// Diff file stats with collapsible sections
	if len(gp.diffFiles) > 0 {
		ui.Column(c).Gap(2).Children(func() {
			for _, f := range gp.diffFiles {
				collapsed := gp.collapsedFiles != nil && gp.collapsedFiles[f.Path]
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					// Collapse toggle
					chevron := "▸"
					if !collapsed {
						chevron = "▾"
					}
					cb := ui.ButtonBase(c).Label("Toggle").Padding(2).Radius(4)
					if cb.Hovered() {
						cb.Background(t.SurfaceHover)
					}
					cb.Children(func() {
						ui.Text(c, chevron).FontSize(10).TextColor(t.TextMuted)
					})
					if cb.Clicked() {
						if gp.collapsedFiles == nil {
							gp.collapsedFiles = map[string]bool{}
						}
						gp.collapsedFiles[f.Path] = !collapsed
					}

					label := changeLabel(f.ChangeType)
					fg := changeColor(t, f.ChangeType)
					ui.Text(c, label).FontSize(10).FontWeight(600).TextColor(fg).MinWidth(12)
					ui.Text(c, filepath.Base(f.Path)).FontSize(12).Grow(1).NoWrap().Ellipsis("…")
					if f.Additions > 0 {
						ui.Text(c, fmt.Sprintf("+%d", f.Additions)).FontSize(10).TextColor(t.Success)
					}
					if f.Deletions > 0 {
						ui.Text(c, fmt.Sprintf("-%d", f.Deletions)).FontSize(10).TextColor(t.Danger)
					}
				})
			}
		})
	}

	// Unified diff
	if gp.diffText == "" {
		ui.Text(c, "No diff to show").FontSize(12).TextColor(t.TextMuted)
		return
	}

	diffText := gp.diffText
	if gp.hideWhitespace {
		diffText = filterWhitespaceChanges(diffText)
	}

	maxHeight := float32(400)
	if gp.diffExpanded {
		maxHeight = 800
	}
	a.diffBlockWithOptions(c, e, diffText, gp.collapsedFiles, maxHeight)

	// Thread diff section
	if gp.turnDiffText != "" {
		ui.Column(c).Gap(4).Margin(8, 0, 0, 0).Children(func() {
			sectionLabel(c, "Thread changes")
			a.diffBlockWithComments(c, e, gp.turnDiffText)
		})
	}
}

// gitBrowseTab renders the workspace file browser.
func (a *App) gitBrowseTab(c *ui.Context, e *Env, gp *gitPanel, cwd string) {
	t := c.Theme()

	// Path breadcrumb and navigation
	ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
		dir := gp.fileBrowserPath
		if dir != "" {
			pb := ui.ButtonBase(c).Label("Parent").Tooltip("Go to parent directory").Padding(4, 8).Radius(6).Gap(4).AlignItems(ui.Center)
			if pb.Hovered() {
				pb.Background(t.SurfaceHover)
			}
			pb.Children(func() {
				ui.Icon(c, iconArrowUp).FontSize(12).TextColor(t.TextMuted)
				ui.Text(c, "Up").FontSize(11)
			})
			if pb.Clicked() {
				parent := filepath.Dir(dir)
				if parent == "." {
					parent = ""
				}
				a.loadFileBrowser(e, cwd, parent)
			}
			hb := ui.ButtonBase(c).Label("Home").Tooltip("Go to project root").Padding(4, 8).Radius(6).Gap(4).AlignItems(ui.Center)
			if hb.Hovered() {
				hb.Background(t.SurfaceHover)
			}
			hb.Children(func() {
				ui.Icon(c, iconFolder).FontSize(12).TextColor(t.TextMuted)
				ui.Text(c, "Root").FontSize(11)
			})
			if hb.Clicked() {
				a.loadFileBrowser(e, cwd, "")
			}
		}
		ui.Spacer(c)
		if gp.fileBrowserLoading {
			ui.Spinner(c)
		}
		if iconButton(c, iconRefresh, "Refresh").Clicked() {
			a.loadFileBrowser(e, cwd, gp.fileBrowserPath)
		}
	})

	// Current path
	ui.Row(c).Gap(4).Padding(4, 0).Children(func() {
		ui.Icon(c, iconFolder).FontSize(12).TextColor(t.TextMuted)
		ui.Text(c, shortenPath(filepath.Join(cwd, gp.fileBrowserPath))).FontSize(11).TextColor(t.TextMuted).NoWrap().Ellipsis("…")
	})

	if gp.fileBrowserErr != "" {
		ui.Text(c, gp.fileBrowserErr).Wrap().FontSize(12).TextColor(t.Danger)
	}

	// File list
	if len(gp.fileBrowserFiles) > 0 {
		ui.Column(c).Gap(2).Children(func() {
			for _, f := range gp.fileBrowserFiles {
				a.fileEntryRow(c, e, gp, cwd, f)
			}
		})
	} else if !gp.fileBrowserLoading && gp.fileBrowserErr == "" {
		ui.Text(c, "Empty directory").FontSize(12).TextColor(t.TextMuted)
	}
}

// diffLineContext tracks file and line info for a diff line.
type diffLineContext struct {
	FilePath   string
	LineNumber int // source line number (0 if unknown or hunk header)
	IsAddition bool
	IsDeletion bool
}

// parseDiffContext parses a unified diff and returns context for each line.
func parseDiffContext(diff string) []diffLineContext {
	lines := strings.Split(diff, "\n")
	result := make([]diffLineContext, len(lines))

	var currentFile string
	var srcLine, dstLine int

	for i, line := range lines {
		ctx := diffLineContext{FilePath: currentFile}

		switch {
		case strings.HasPrefix(line, "diff --git "):
			// Extract file path from "diff --git a/path b/path"
			parts := strings.Split(line, " ")
			if len(parts) >= 4 {
				// Use the b/ path (new file)
				path := parts[len(parts)-1]
				if strings.HasPrefix(path, "b/") {
					currentFile = path[2:]
				} else {
					currentFile = path
				}
			}
			ctx.FilePath = currentFile
		case strings.HasPrefix(line, "+++ "):
			// Alternative way to get file path
			path := strings.TrimPrefix(line, "+++ ")
			if strings.HasPrefix(path, "b/") {
				currentFile = path[2:]
			} else if path != "/dev/null" {
				currentFile = path
			}
			ctx.FilePath = currentFile
		case strings.HasPrefix(line, "@@"):
			// Parse hunk header: @@ -srcStart,srcCount +dstStart,dstCount @@
			if idx := strings.Index(line, "+"); idx > 0 {
				end := strings.Index(line[idx:], " ")
				if end < 0 {
					end = strings.Index(line[idx:], ",")
				}
				if end < 0 {
					end = len(line[idx:])
				}
				if end > 0 {
					fmt.Sscanf(line[idx+1:idx+end], "%d", &dstLine)
				}
			}
			if idx := strings.Index(line, "-"); idx > 0 {
				end := strings.Index(line[idx:], ",")
				if end < 0 {
					end = strings.Index(line[idx:], " ")
				}
				if end < 0 {
					end = len(line[idx:])
				}
				if end > 0 {
					fmt.Sscanf(line[idx+1:idx+end], "%d", &srcLine)
				}
			}
			ctx.FilePath = currentFile
		case strings.HasPrefix(line, "+"):
			ctx.LineNumber = dstLine
			ctx.IsAddition = true
			dstLine++
		case strings.HasPrefix(line, "-"):
			ctx.LineNumber = srcLine
			ctx.IsDeletion = true
			srcLine++
		default:
			// Context line - advance both
			ctx.LineNumber = dstLine
			srcLine++
			dstLine++
		}
		result[i] = ctx
	}
	return result
}

// diffBlock renders a unified diff as a styled code block with line-level coloring.
func (a *App) diffBlock(c *ui.Context, diff string) {
	a.diffBlockWithComments(c, nil, diff)
}

// diffBlockWithComments renders a unified diff with optional line-level commenting.
func (a *App) diffBlockWithComments(c *ui.Context, e *Env, diff string) {
	t := c.Theme()
	lines := strings.Split(diff, "\n")
	lineCtx := parseDiffContext(diff)

	addBg := ui.RGBA(34, 197, 94, 0.08)   // green tint
	delBg := ui.RGBA(239, 68, 68, 0.08)   // red tint
	hunkBg := ui.RGBA(96, 165, 250, 0.08) // blue tint
	if !t.Dark {
		addBg = ui.RGBA(34, 197, 94, 0.12)
		delBg = ui.RGBA(239, 68, 68, 0.12)
		hunkBg = ui.RGBA(96, 165, 250, 0.12)
	}

	list := a.listState("diff-block")
	list.FollowEnd = false
	ui.List(c.Key("diff-lines"), list, len(lines), func(i int) {
		line := lines[i]
		ctx := diffLineContext{}
		if i < len(lineCtx) {
			ctx = lineCtx[i]
		}

		var bg ui.Color
		var fg ui.Color
		switch {
		case strings.HasPrefix(line, "+++") || strings.HasPrefix(line, "---"):
			fg = t.TextMuted
		case strings.HasPrefix(line, "@@"):
			bg, fg = hunkBg, t.Accent
		case strings.HasPrefix(line, "+"):
			bg, fg = addBg, t.Success
		case strings.HasPrefix(line, "-"):
			bg, fg = delBg, t.Danger
		default:
			fg = t.Text
		}

		// Row with hover for comment action
		b := ui.ButtonBase(c).Label("Diff line").Padding(0, 4).Radius(0).Gap(0).AlignItems(ui.Start).Justify(ui.Start)
		if bg != (ui.Color{}) {
			b.Background(bg)
		}
		showComment := e != nil && ctx.FilePath != "" && ctx.LineNumber > 0 && b.Hovered()
		b.Children(func() {
			ui.Text(c, fmt.Sprintf("%4d", i+1)).FontSize(11).Font("monospace").TextColor(pal(c).subtle).MinWidth(36)
			el := ui.Text(c, line).FontSize(11).Font("monospace").Selectable().Wrap().Grow(1)
			if fg != (ui.Color{}) {
				el.TextColor(fg)
			}
			if showComment {
				if iconButton(c, iconMessageCircle, "Comment on this line").Clicked() {
					a.prefillComposerWithLine(e, ctx.FilePath, ctx.LineNumber, line)
				}
			}
		})
		if showComment && b.Clicked() {
			a.prefillComposerWithLine(e, ctx.FilePath, ctx.LineNumber, line)
		}
	}).MaxHeight(400).Radius(8).Background(t.SurfaceHover).Padding(4, 0)
}

// prefillComposerWithLine sets the composer draft to reference a specific line in a file.
func (a *App) prefillComposerWithLine(e *Env, filePath string, lineNum int, lineContent string) {
	key := a.draftKey(e)
	existing := a.drafts[key]

	// Format: `filepath:lineNum`: ```content```
	ref := fmt.Sprintf("`%s:%d`", filePath, lineNum)
	content := strings.TrimSpace(lineContent)
	if len(content) > 80 {
		content = content[:80] + "…"
	}
	if content != "" {
		// Show a snippet of the line content
		ref += ": "
	}

	if existing == "" {
		a.drafts[key] = ref
	} else if !strings.Contains(existing, fmt.Sprintf("%s:%d", filePath, lineNum)) {
		a.drafts[key] = existing + "\n" + ref
	}
	a.composerFocus.Focus()
}

// prefillComposer sets the composer draft to reference a file path.
func (a *App) prefillComposer(e *Env, filePath string) {
	key := a.draftKey(e)
	existing := a.drafts[key]
	ref := "`" + filePath + "`: "
	if existing == "" {
		a.drafts[key] = ref
	} else if !strings.Contains(existing, filePath) {
		a.drafts[key] = existing + "\n" + ref
	}
	a.composerFocus.Focus()
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func changeLabel(ct string) string {
	switch ct {
	case "new":
		return "A"
	case "deleted":
		return "D"
	case "rename-pure", "rename-changed":
		return "R"
	default:
		return "M"
	}
}

func changeColor(t *ui.Theme, ct string) ui.Color {
	switch ct {
	case "new":
		return t.Success
	case "deleted":
		return t.Danger
	case "rename-pure", "rename-changed":
		return t.Accent
	default:
		return t.Warning
	}
}

// textGenModelRow renders the text generation model selector in the actions tab.
// Called with e.mu held.
func (a *App) textGenModelRow(c *ui.Context, e *Env, gp *gitPanel) {
	t := c.Theme()

	providers := usableProviders(&e.config)

	label := "Auto-generate model"
	modelLabel := "Loading…"
	if gp.textGenModelLoaded {
		modelLabel = "Not set"
		if gp.textGenModel != nil {
			for _, p := range providers {
				if p.InstanceID == gp.textGenModel.InstanceID {
					for _, m := range p.Models {
						if m.Slug == gp.textGenModel.Model {
							modelLabel = p.Name() + " — " + firstNonEmpty(m.Name, m.Slug)
							break
						}
					}
					if modelLabel == "Not set" {
						modelLabel = p.Name() + " — " + gp.textGenModel.Model
					}
					break
				}
			}
			if modelLabel == "Not set" {
				modelLabel = gp.textGenModel.InstanceID + "/" + gp.textGenModel.Model
			}
		}
	}

	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, iconSparkles).FontSize(12).TextColor(t.TextMuted)
		ui.Text(c, label).FontSize(12).TextColor(t.TextMuted)
		ui.Spacer(c)
		b := ui.ButtonBase(c).Label("Change model").Padding(3, 8).Radius(6).Gap(4).AlignItems(ui.Center)
		if gp.textGenModelOpen || b.Hovered() {
			b.Background(t.SurfaceHover)
		}
		b.Children(func() {
			ui.Text(c, modelLabel).FontSize(11).NoWrap().Ellipsis("…").MaxWidth(200)
			ui.Icon(c, iconChevron).FontSize(10).TextColor(t.TextMuted)
		})
		if b.Clicked() {
			gp.textGenModelOpen = !gp.textGenModelOpen
		}
		a.textGenModelPopover(c, e, gp, b, providers)
	})
}

// textGenModelPopover renders the model selection dropdown.
func (a *App) textGenModelPopover(c *ui.Context, e *Env, gp *gitPanel, anchor ui.Element, providers []state.Provider) {
	t := c.Theme()
	ui.PopoverBase(c, anchor, &gp.textGenModelOpen, func(panel ui.Element) {
		panel.Margin(6, 0, 0, 0).Radius(10).Background(t.Background).Border(1, t.Border).
			Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, 0.2)).Width(280).Clip()
		ui.Scroll(c).MaxHeight(300).Children(func() {
			ui.Column(c).Gap(2).Padding(6).Children(func() {
				for _, p := range providers {
					if !p.Usable() {
						continue
					}
					for _, m := range p.Models {
						current := gp.textGenModel != nil &&
							gp.textGenModel.InstanceID == p.InstanceID &&
							gp.textGenModel.Model == m.Slug
						name := firstNonEmpty(m.Name, m.Slug)
						r := ui.ButtonBase(c.Key("tg-"+p.InstanceID+"/"+m.Slug)).
							Label(name).Padding(6, 8).Radius(6).Gap(8).AlignItems(ui.Center).Justify(ui.Start)
						if r.Hovered() {
							r.Background(t.SurfaceHover)
						}
						r.Children(func() {
							providerIcon(c, p.Driver, p.Name(), 14)
							ui.Column(c).Grow(1).Children(func() {
								ui.Text(c, name).FontSize(12).NoWrap().Ellipsis("…")
								ui.Text(c, p.Name()).FontSize(10).TextColor(t.TextMuted).NoWrap()
							})
							if current {
								ui.Icon(c, iconCheck).FontSize(13).TextColor(t.Accent)
							}
						})
						if r.Clicked() {
							sel := state.ModelSelection{InstanceID: p.InstanceID, Model: m.Slug}
							a.setTextGenModel(e, sel)
							gp.textGenModelOpen = false
						}
					}
				}
				if len(providers) == 0 {
					ui.Text(c, "No providers available.").FontSize(12).TextColor(t.TextMuted).Padding(8)
				}
			})
		})
	})
}

// gitActionButton is a small labeled button for git actions.
func gitActionButton(c *ui.Context, icon *ui.SVG, label string, enabled, busy bool) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c).Label(label).Tooltip(label).Padding(6, 10).Radius(8).Gap(6).AlignItems(ui.Center).Disabled(!enabled)
	fg := t.TextMuted
	if enabled {
		fg = t.Text
		if b.Hovered() {
			b.Background(t.SurfaceHover)
		}
	}
	b.Border(1, t.Border)
	b.Children(func() {
		if busy {
			ui.Spinner(c)
		} else {
			ui.Icon(c, icon).FontSize(14).TextColor(fg)
		}
		ui.Text(c, label).FontSize(12).TextColor(fg)
	})
	return b
}

// toggleButton is a small toggle button for diff options.
func toggleButton(c *ui.Context, icon *ui.SVG, label string, active bool) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c).Label(label).Tooltip(label).Padding(4, 8).Radius(6).Gap(4).AlignItems(ui.Center)
	if active {
		b.Background(t.SurfacePressed)
	} else if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		ui.Icon(c, icon).FontSize(12).TextColor(t.TextMuted)
		ui.Text(c, label).FontSize(11).TextColor(t.TextMuted)
	})
	return b
}

// filterWhitespaceChanges removes whitespace-only changes from a unified diff.
func filterWhitespaceChanges(diff string) string {
	lines := strings.Split(diff, "\n")
	var result []string
	var pendingAdd, pendingDel []string

	flushPending := func() {
		// Check if pending changes are whitespace-only
		if len(pendingAdd) > 0 || len(pendingDel) > 0 {
			// Compare non-whitespace content
			addContent := ""
			delContent := ""
			for _, l := range pendingAdd {
				addContent += strings.TrimSpace(strings.TrimPrefix(l, "+"))
			}
			for _, l := range pendingDel {
				delContent += strings.TrimSpace(strings.TrimPrefix(l, "-"))
			}
			// Only keep if content differs (not just whitespace)
			if addContent != delContent {
				result = append(result, pendingDel...)
				result = append(result, pendingAdd...)
			}
		}
		pendingAdd, pendingDel = nil, nil
	}

	for _, line := range lines {
		switch {
		case strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++"):
			pendingAdd = append(pendingAdd, line)
		case strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---"):
			pendingDel = append(pendingDel, line)
		default:
			flushPending()
			result = append(result, line)
		}
	}
	flushPending()
	return strings.Join(result, "\n")
}

// diffBlockWithOptions renders a diff with collapsed files and configurable max height.
func (a *App) diffBlockWithOptions(c *ui.Context, e *Env, diff string, collapsed map[string]bool, maxHeight float32) {
	t := c.Theme()
	lines := strings.Split(diff, "\n")
	lineCtx := parseDiffContext(diff)

	addBg := ui.RGBA(34, 197, 94, 0.08)
	delBg := ui.RGBA(239, 68, 68, 0.08)
	hunkBg := ui.RGBA(96, 165, 250, 0.08)
	if !t.Dark {
		addBg = ui.RGBA(34, 197, 94, 0.12)
		delBg = ui.RGBA(239, 68, 68, 0.12)
		hunkBg = ui.RGBA(96, 165, 250, 0.12)
	}

	// Build visible line indices based on collapsed state
	var visibleLines []int
	var currentFile string
	for i, ctx := range lineCtx {
		if ctx.FilePath != "" && ctx.FilePath != currentFile {
			currentFile = ctx.FilePath
		}
		if collapsed != nil && collapsed[currentFile] {
			// Skip lines for collapsed files, but show file header
			line := lines[i]
			if strings.HasPrefix(line, "diff --git") || strings.HasPrefix(line, "---") || strings.HasPrefix(line, "+++") {
				visibleLines = append(visibleLines, i)
			}
			continue
		}
		visibleLines = append(visibleLines, i)
	}

	list := a.listState("diff-block-opts")
	list.FollowEnd = false
	ui.List(c.Key("diff-lines-opts"), list, len(visibleLines), func(vi int) {
		i := visibleLines[vi]
		line := lines[i]
		ctx := diffLineContext{}
		if i < len(lineCtx) {
			ctx = lineCtx[i]
		}

		var bg ui.Color
		var fg ui.Color
		switch {
		case strings.HasPrefix(line, "+++") || strings.HasPrefix(line, "---"):
			fg = t.TextMuted
		case strings.HasPrefix(line, "@@"):
			bg, fg = hunkBg, t.Accent
		case strings.HasPrefix(line, "+"):
			bg, fg = addBg, t.Success
		case strings.HasPrefix(line, "-"):
			bg, fg = delBg, t.Danger
		default:
			fg = t.Text
		}

		b := ui.ButtonBase(c).Label("Diff line").Padding(0, 4).Radius(0).Gap(0).AlignItems(ui.Start).Justify(ui.Start)
		if bg != (ui.Color{}) {
			b.Background(bg)
		}
		showComment := e != nil && ctx.FilePath != "" && ctx.LineNumber > 0 && b.Hovered()
		b.Children(func() {
			ui.Text(c, fmt.Sprintf("%4d", i+1)).FontSize(11).Font("monospace").TextColor(pal(c).subtle).MinWidth(36)
			el := ui.Text(c, line).FontSize(11).Font("monospace").Selectable().Wrap().Grow(1)
			if fg != (ui.Color{}) {
				el.TextColor(fg)
			}
			if showComment {
				if iconButton(c, iconMessageCircle, "Comment on this line").Clicked() {
					a.prefillComposerWithLine(e, ctx.FilePath, ctx.LineNumber, line)
				}
			}
		})
		if showComment && b.Clicked() {
			a.prefillComposerWithLine(e, ctx.FilePath, ctx.LineNumber, line)
		}
	}).MaxHeight(maxHeight).Radius(8).Background(t.SurfaceHover).Padding(4, 0)
}

// loadFileBrowser loads the file list for a directory.
func (a *App) loadFileBrowser(e *Env, cwd, dir string) {
	gp := a.getGitPanel(e)
	if gp.fileBrowserLoading {
		return
	}
	gp.fileBrowserLoading = true
	gp.fileBrowserErr = ""
	gp.fileBrowserPath = dir

	later(a, func(ctx context.Context) ([]fileEntry, error) {
		var res struct {
			Entries []fileEntry `json:"entries"`
		}
		raw, err := e.backend.Call(ctx, "projects.listEntries", map[string]any{
			"cwd":           cwd,
			"directoryPath": dir,
		})
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		return res.Entries, err
	}, func(files []fileEntry, err error) {
		gp.fileBrowserLoading = false
		if err != nil {
			gp.fileBrowserErr = friendly(err)
			return
		}
		sortTree(files)
		gp.fileBrowserFiles = files
	})
}

// loadTreeFolder loads the children of a directory in the tree, if not already loaded.
func (a *App) loadTreeFolder(e *Env, cwd, dir string) {
	gp := a.getGitPanel(e)
	if gp.treeLoading[dir] || gp.treeChildren[dir] != nil {
		return
	}
	gp.treeLoading[dir] = true
	gp.treeErr[dir] = ""

	later(a, func(ctx context.Context) ([]fileEntry, error) {
		var res struct {
			Entries []fileEntry `json:"entries"`
		}
		raw, err := e.backend.Call(ctx, "projects.listEntries", map[string]any{
			"cwd":           cwd,
			"directoryPath": dir,
		})
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		return res.Entries, err
	}, func(files []fileEntry, err error) {
		gp.treeLoading[dir] = false
		if err != nil {
			gp.treeErr[dir] = friendly(err)
			return
		}
		sortTree(files)
		gp.treeChildren[dir] = files
	})
}

// loadFileViewer loads a file's contents for the read-only viewer.
func (a *App) loadFileViewer(e *Env, cwd, path string) {
	gp := a.getGitPanel(e)
	gp.fileView.Path = path
	gp.fileView.Loading = true
	gp.fileView.Err = ""
	gp.fileView.Contents = ""
	gp.fileView.Truncated = false

	later(a, func(ctx context.Context) (struct {
		Contents  string `json:"contents"`
		Truncated bool   `json:"truncated"`
	}, error) {
		var res struct {
			Contents  string `json:"contents"`
			Truncated bool   `json:"truncated"`
		}
		raw, err := e.backend.Call(ctx, "projects.readFile", map[string]any{
			"cwd":          cwd,
			"relativePath": path,
		})
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		return res, err
	}, func(res struct {
		Contents  string `json:"contents"`
		Truncated bool   `json:"truncated"`
	}, err error) {
		gp.fileView.Loading = false
		if err != nil {
			gp.fileView.Err = friendly(err)
			return
		}
		gp.fileView.Contents = res.Contents
		gp.fileView.Truncated = res.Truncated
	})
}

// serverEditor is the first editor the server can launch, or "" for none.
// The file manager is skipped: it reveals a folder rather than opening a file.
func serverEditor(e *Env) string {
	for _, id := range e.config.Editors {
		if id != "file-manager" {
			return id
		}
	}
	return ""
}

// openOnServer opens a workspace file in an editor on the server's machine,
// which over a remote connection is not the screen in front of the user.
func (a *App) openOnServer(e *Env, cwd, rel string) {
	editor := serverEditor(e)
	if editor == "" {
		return
	}
	later(a, func(ctx context.Context) (json.RawMessage, error) {
		return e.backend.Call(ctx, "shell.openInEditor", map[string]any{
			"cwd":         filepath.Join(cwd, rel),
			"editor":      editor,
			"position":    map[string]any{},
			"projectRoot": cwd,
		})
	}, func(_ json.RawMessage, err error) {
		if err != nil {
			gp := a.getGitPanel(e)
			gp.fileBrowserErr = "Could not open: " + friendly(err)
		}
	})
}

// fileEntryRow renders a single file entry in the browser.
func (a *App) fileEntryRow(c *ui.Context, e *Env, gp *gitPanel, cwd string, f fileEntry) {
	t := c.Theme()

	name := f.Name()
	canOpen := serverEditor(e) != ""
	b := ui.ButtonBase(c).Label(name).Padding(4, 8).Radius(6).Gap(8).AlignItems(ui.Center).Justify(ui.Start)
	if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		if f.IsDir() {
			ui.Icon(c, iconFolder).FontSize(12).TextColor(t.TextMuted)
		} else {
			ui.Icon(c, iconFile).FontSize(12).TextColor(t.TextMuted)
		}
		label := ui.Text(c, name).FontSize(12).Grow(1).NoWrap().Ellipsis("…")
		if f.Ignored {
			label.TextColor(pal(c).subtle)
		}

		if !f.IsDir() {
			if canOpen && iconButton(c, iconCode, "Open on server").Clicked() {
				a.openOnServer(e, cwd, f.Path)
			}
			if iconButton(c, iconMessageCircle, "Comment on "+name).Clicked() {
				a.prefillComposer(e, f.Path)
			}
		}
	})
	if b.Clicked() {
		if f.IsDir() {
			a.loadFileBrowser(e, cwd, f.Path)
		} else if canOpen {
			a.openOnServer(e, cwd, f.Path)
		}
	}
}
