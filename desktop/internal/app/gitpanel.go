package app

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// gitPanel holds the git operations state for a thread's workspace.
type gitPanel struct {
	open    bool
	loading bool
	running bool
	err     string
	result  string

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
	diffLoading bool
	diffErr     string

	// changes view of the right panel
	source          string        // "working", "thread" or "branch": which diff the panel shows
	sourceIdx       int           // the segmented control's index: 0 working, 1 thread, 2 branch
	viewIdx         int           // the segmented control's index: 0 changes, 1 files
	threadDiffFiles []changedFile // the thread's diff's files, parsed once on load
	branchDiffFiles []changedFile // the branch comparison's files, parsed once on load
	branchDiffText  string
	branchDiffErr   string
	baseRef         string   // chosen comparison branch; "" = server default
	branchRefs      []string // local branches offered by the picker
	branchRefsLoad  bool
	branchRefsErr   string
	branchRefsRepo  bool
	diffViewer      *editor.DiffState
	diffViewerKey   string
	fileEditor      *editor.State
	fileEditorPath  string
	fileEditorText  string

	// files view of the right panel
	treeChildren  map[string][]fileEntry // key = relative dir ("" = root), loaded folders
	treeOpen      map[string]*bool       // key = relative dir, open state (pointer for ui.Tree)
	treeLoading   map[string]bool        // key = relative dir, loading state
	treeErr       map[string]string      // key = relative dir, error message
	treeTruncated map[string]bool        // key = relative dir, listing was truncated
	fileView      struct {
		Path      string // workspace-relative path of the file being viewed
		Contents  string // file contents
		Truncated bool   // whether the file was truncated
		Loading   bool   // whether the file is loading
		Err       string // error message if loading failed
	}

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
		Kind    string         `json:"kind"`
		Title   string         `json:"title"`
		BaseRef *string        `json:"baseRef"`
		Diff    string         `json:"diff"`
		Files   []diffFileStat `json:"files"`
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
			source:        "working",
			treeChildren:  map[string][]fileEntry{},
			treeOpen:      map[string]*bool{},
			treeLoading:   map[string]bool{},
			treeErr:       map[string]string{},
			treeTruncated: map[string]bool{},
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
		for _, src := range res.Sources {
			if src.Diff != "" {
				allDiff.WriteString(src.Diff)
			}
		}
		gp.diffText = allDiff.String()
	})
}

func (a *App) loadThreadDiff(e *Env, threadID string) {
	gp := a.getGitPanel(e)
	if gp.turnDiffLoading {
		return
	}
	toTurnCount := a.threadTurnCount(e, threadID)
	if toTurnCount == 0 {
		gp.turnDiffText = ""
		gp.threadDiffFiles = nil
		gp.turnDiffErr = ""
		return
	}
	gp.turnDiffLoading = true
	gp.turnDiffErr = ""
	later(a, func(ctx context.Context) (threadDiffResult, error) {
		var res threadDiffResult
		raw, err := e.backend.Call(ctx, "orchestration.getFullThreadDiff", map[string]any{
			"threadId":    threadID,
			"toTurnCount": toTurnCount,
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

// threadTurnCount is the newest completed run's ordinal in the thread
// projection, which the server stamps onto checkpoints as appRunOrdinal.
// orchestration.getFullThreadDiff rejects a toTurnCount past the last
// checkpointed turn, so 999999 always failed and the panel showed an empty
// thread diff. Called with e.mu held, like projectRoot.
func (a *App) threadTurnCount(e *Env, threadID string) int {
	entry := e.threads[threadID]
	if entry == nil || entry.data == nil {
		return 0
	}
	max := 0
	for _, run := range entry.data.Runs {
		if run.Status == "completed" && run.Ordinal > max {
			max = run.Ordinal
		}
	}
	return max
}

// loadBranchRefs lists local branches for the branch comparison picker.
func (a *App) loadBranchRefs(e *Env, cwd string) {
	gp := a.getGitPanel(e)
	if cwd == "" || gp.branchRefsLoad || gp.branchRefs != nil {
		return
	}
	gp.branchRefsLoad = true
	gp.branchRefsErr = ""
	later(a, func(ctx context.Context) (refsResult, error) {
		var res refsResult
		raw, err := e.backend.Call(ctx, "vcs.listRefs", map[string]any{
			"cwd": cwd, "refKind": "local", "limit": 200,
		})
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		return res, err
	}, func(res refsResult, err error) {
		gp.branchRefsLoad = false
		if err != nil {
			gp.branchRefsErr = "Could not list branches: " + friendly(err)
			return
		}
		gp.branchRefsRepo = res.IsRepo
		def, current := "", ""
		refs := make([]string, 0, len(res.Refs))
		for _, r := range res.Refs {
			refs = append(refs, r.Name)
			if r.IsDefault && def == "" {
				def = r.Name
			}
			if r.Current {
				current = r.Name
			}
		}
		slices.Sort(refs)
		gp.branchRefs = refs
		if gp.baseRef == "" {
			// The server resolves the default base when baseRef is omitted;
			// preselect that branch here so the picker reads truthfully.
			gp.baseRef = firstNonEmpty(def, firstOf(refs))
			_ = current
		}
	})
}

// loadBranchDiff loads the committed branch-range diff: merge-base of the
// chosen base and HEAD through HEAD, via review.getDiffPreview. The server
// resolves a remote-tracking ref when the picker holds a short name.
func (a *App) loadBranchDiff(e *Env, cwd string) {
	gp := a.getGitPanel(e)
	if gp.diffLoading || cwd == "" {
		return
	}
	gp.diffLoading = true
	gp.branchDiffErr = ""
	baseRef := gp.baseRef
	later(a, func(ctx context.Context) (diffPreviewResult, error) {
		var res diffPreviewResult
		payload := map[string]any{
			"cwd":        cwd,
			"sourceKind": "branch-range",
		}
		if baseRef != "" {
			payload["baseRef"] = baseRef
		}
		raw, err := e.backend.Call(ctx, "review.getDiffPreview", payload)
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		return res, err
	}, func(res diffPreviewResult, err error) {
		gp.diffLoading = false
		if err != nil {
			gp.branchDiffErr = friendly(err)
			return
		}
		gp.branchDiffText = ""
		gp.branchDiffFiles = nil
		for _, src := range res.Sources {
			if src.Kind != "branch-range" {
				continue
			}
			if src.BaseRef != nil && *src.BaseRef != "" {
				gp.baseRef = *src.BaseRef
			}
			gp.branchDiffText = src.Diff
			for _, f := range src.Files {
				gp.branchDiffFiles = append(gp.branchDiffFiles, changedFile{
					Path: f.Path, Insertions: f.Additions, Deletions: f.Deletions,
				})
			}
			if len(src.Files) == 0 && src.Diff != "" {
				for _, f := range parseUnifiedDiff(src.Diff) {
					add, del := 0, 0
					for _, l := range f.Lines {
						if l.Kind == '+' {
							add++
						} else if l.Kind == '-' {
							del++
						}
					}
					gp.branchDiffFiles = append(gp.branchDiffFiles, changedFile{
						Path: f.Path(), Insertions: add, Deletions: del,
					})
				}
			}
		}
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

// gitBranchBadge renders the git branch indicator in the thread header. When
// narrow it leaves out the branch and count, which its popover shows too.
func (a *App) gitBranchBadge(e *Env, cwd string, narrow bool) {
	gp := a.getGitPanel(e)
	if !gp.isRepo && !gp.loading {
		return
	}
	label := gp.refName
	if label == "" {
		label = "git"
	}

	b := ui.ButtonBase().Label("Git operations").Tooltip("Git operations").Style(s.Padding(4, 8), s.Radius(6), s.Gap(4), s.Align(s.Center), s.Shrink(1))
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if gp.open {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(s.Palette.SurfacePressed)
	} else if b.Hovered() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(s.Palette.SurfaceHover)
	}
	b.Children(func() {
		ui.Icon(iconGitBranch).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		if !narrow {
			ui.Text(label).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if gp.hasChanges {
			ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(s.Palette.Warning))
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if gp.aheadCount > 0 && !narrow {
			ui.Textf("↑%d", gp.aheadCount).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
		}
	})
	// TODO(mygo 1.0): this handler changes gp.open, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	b.OnClick(func() {
		gp.open = !gp.open
		if gp.open {
			a.loadGitStatus(e, cwd)
			a.loadTextGenModel(e)
		}
	})
	a.gitActionPopover(e, gp, cwd, b)
}

// gitActionPopover renders the git operations card as a popover anchored to
// the branch badge: it floats above the chat instead of pushing it down.
// Clicking outside it, pressing Escape, or the close button sets *open to
// false. Files, Diff and Browse live in the right-side changes panel.
func (a *App) gitActionPopover(e *Env, gp *gitPanel, cwd string, anchor ui.Element) {
	if !gp.isRepo {
		return
	}

	// TODO(mygo 1.0): ui.PopoverBase takes a signal in 1.0, not a pointer: keep gp.open in a *ui.Signal and pass it
	p := ui.PopoverBase(anchor, &gp.open, func(panel ui.Element) {
		// TODO(mygo 1.0): .MaxWidth is an attribute now: put s.MaxWidth(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Margin is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
		panel.Margin(6, 0, 0, 0).Width(fitWindow(560)).MaxWidth(760)
		// TODO(mygo 1.0): card no longer takes a context: give the key to the element it makes with .Key
		card().Style(s.Gap(10), s.Padding(12, 14)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Icon(iconGitBranch).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
				ui.Text(gp.refName).Style(s.FontWeight(600), s.FontSize(13))
				ui.Spacer()
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if gp.loading {
					ui.Spinner()
				}
				iconButton(iconRefresh, "Refresh").OnClick(func() {
					a.loadGitStatus(e, cwd)
				})
				// TODO(mygo 1.0): this handler changes gp.open, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				iconButton(iconX, "Close").OnClick(func() {
					gp.open = false
				})
			})
			a.gitActionsTab(e, gp, cwd)
		})
	}).Key("git-panel")

	if p.Dismissed() {
		gp.open = false
	}
}

// gitActionsTab renders the commit/push/PR controls.
func (a *App) gitActionsTab(e *Env, gp *gitPanel, cwd string) {
	ready := e.conn.Kind == session.Ready && !gp.running

	// Status summary
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if gp.hasChanges {
		summary := fmt.Sprintf("%d changed file", len(gp.files))
		if len(gp.files) != 1 {
			summary += "s"
		}
		if gp.insertions > 0 || gp.deletions > 0 {
			summary += fmt.Sprintf("  (+%d / -%d)", gp.insertions, gp.deletions)
		}
		ui.Text(summary).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	} else {
		ui.Text("Working tree clean").Style(s.FontSize(12), s.TextColor(s.Palette.Success))
	}

	// Remote status
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if gp.hasUpstream {
		var parts []string
		if gp.aheadCount > 0 {
			parts = append(parts, fmt.Sprintf("%d ahead", gp.aheadCount))
		}
		if gp.behindCount > 0 {
			parts = append(parts, fmt.Sprintf("%d behind", gp.behindCount))
		}
		if len(parts) > 0 {
			ui.Text(strings.Join(parts, ", ")+" of remote").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		}
	}

	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if gp.prURL != "" {
		ui.Textf("PR #%d", gp.prNumber).Style(s.FontSize(12), s.TextColor(s.Palette.Accent))
	}

	// Text generation model
	a.textGenModelRow(e, gp)

	// Commit message
	ui.Column().Style(s.Gap(4)).Children(func() {
		sectionLabel("Commit message")
		// TODO(mygo 1.0): ui.TextAreaBase takes a signal in 1.0, not a pointer: keep gp.commitMsg in a *ui.Signal and pass it
		ui.TextAreaBase(&gp.commitMsg).
			Placeholder("Leave empty for auto-generated message").
			Lines(2, 4).Key("git-commit-msg").
			Label("Commit message")
	})

	// Action buttons
	ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
		canCommit := ready && gp.hasChanges
		canPush := ready
		canPR := ready && gp.sourceProvider != ""

		gitActionButton(iconGitCommit, "Commit", canCommit, gp.running).OnClick(func() {
			a.runGitAction(e, cwd, "commit")
		})
		gitActionButton(iconUpload, "Push", canPush, gp.running).OnClick(func() {
			a.runGitAction(e, cwd, "push")
		})
		gitActionButton(iconGitPullRequest, "Create PR", canPR, gp.running).OnClick(func() {
			a.runGitAction(e, cwd, "create_pr")
		})
		ui.Box().Style(s.Width(1), s.Height(20), s.Background(s.Palette.Border))
		gitActionButton(iconArrowUp, "Commit & Push", canCommit, gp.running).OnClick(func() {
			a.runGitAction(e, cwd, "commit_push")
		})
		gitActionButton(iconGitPullRequest, "Commit, Push & PR", canCommit && gp.sourceProvider != "", gp.running).OnClick(func() {
			a.runGitAction(e, cwd, "commit_push_pr")
		})
	})

	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if gp.err != "" {
		ui.Text(gp.err).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if gp.result != "" {
		ui.Text(gp.result).Style(s.FontSize(12), s.TextColor(s.Palette.Success))
	}
}

// fileRow renders one changed file with stats and a comment button.
func (a *App) fileRow(e *Env, gp *gitPanel, f changedFile) {
	selected := gp.selectedFile == f.Path

	b := ui.ButtonBase().Label(f.Path).Style(s.Padding(4, 8), s.Radius(6), s.Gap(8), s.Align(s.Center), s.Justify(s.Start))
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if selected {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(s.Palette.SurfacePressed)
	} else if b.Hovered() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(s.Palette.SurfaceHover)
	}
	b.Children(func() {
		fIcon, fColor := fileIconFor(f.Path)
		ic := ui.Icon(fIcon).Style(s.FontSize(13))
		if fColor != (s.Color{}) {
			// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
			ic.TextColor(fColor)
		} else {
			// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
			ic.TextColor(s.Palette.TextMuted)
		}
		ui.Text(filepath.Base(f.Path)).Style(s.FontSize(12), s.Grow(1), s.MinWidth(60), s.SingleLine(true))

		dir := filepath.Dir(f.Path)
		if dir != "." && dir != "" {
			// TODO(mygo 1.0): .TextColor(pal().subtle) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(dir).Style(s.FontSize(10), s.TextColor(pal().subtle), s.SingleLine(true), s.MinWidth(10), s.MaxWidth(200), s.Shrink(1))
		}

		if f.Insertions > 0 {
			ui.Textf("+%d", f.Insertions).Style(s.FontSize(10), s.TextColor(s.Palette.Success))
		}
		if f.Deletions > 0 {
			ui.Textf("-%d", f.Deletions).Style(s.FontSize(10), s.TextColor(s.Palette.Danger))
		}

		iconButton(iconMessageCircle, "Comment on "+filepath.Base(f.Path)).OnClick(func() {
			a.prefillComposer(e, f.Path)
		})
	})
	// TODO(mygo 1.0): this handler changes gp.selectedFile, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
	b.OnClick(func() {
		if selected {
			gp.selectedFile = ""
		} else {
			gp.selectedFile = f.Path
		}
	})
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
func (a *App) diffBlock(diff string) {
	a.diffBlockWithComments(nil, diff)
}

// diffBlockWithComments renders a unified diff with optional line-level commenting.
func (a *App) diffBlockWithComments(e *Env, diff string) {
	c := ui.Current()
	t := c.Theme()
	lines := strings.Split(diff, "\n")
	lineCtx := parseDiffContext(diff)

	addBg := s.RGBA(34, 197, 94, 0.08)   // green tint
	delBg := s.RGBA(239, 68, 68, 0.08)   // red tint
	hunkBg := s.RGBA(96, 165, 250, 0.08) // blue tint
	if !t.Dark {
		addBg = s.RGBA(34, 197, 94, 0.12)
		delBg = s.RGBA(239, 68, 68, 0.12)
		hunkBg = s.RGBA(96, 165, 250, 0.12)
	}

	list := a.listState("diff-block")
	list.FollowEnd = false
	ui.List(list, len(lines), func(i int) {
		line := lines[i]
		ctx := diffLineContext{}
		if i < len(lineCtx) {
			ctx = lineCtx[i]
		}

		var bg s.Color
		var fg s.Color
		switch {
		case strings.HasPrefix(line, "+++") || strings.HasPrefix(line, "---"):
			fg = s.Palette.TextMuted
		case strings.HasPrefix(line, "@@"):
			bg, fg = hunkBg, s.Palette.Accent
		case strings.HasPrefix(line, "+"):
			bg, fg = addBg, s.Palette.Success
		case strings.HasPrefix(line, "-"):
			bg, fg = delBg, s.Palette.Danger
		default:
			fg = s.Palette.Text
		}

		// Row with hover for comment action
		b := ui.ButtonBase().Label("Diff line").Style(s.Padding(0, 4), s.Radius(0), s.Gap(0), s.Align(s.Start), s.Justify(s.Start))
		if bg != (s.Color{}) {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			b.Background(bg)
		}
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		showComment := e != nil && ctx.FilePath != "" && ctx.LineNumber > 0 && b.Hovered()
		b.Children(func() {
			// TODO(mygo 1.0): .TextColor(pal().subtle) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Textf("%4d", i+1).Style(s.FontSize(11), s.Font("monospace"), s.TextColor(pal().subtle), s.MinWidth(36))
			el := ui.Text(line).Style(s.FontSize(11), s.Font("monospace"), s.Grow(1)).Selectable()
			if fg != (s.Color{}) {
				// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
				el.TextColor(fg)
			}
			if showComment {
				iconButton(iconMessageCircle, "Comment on this line").OnClick(func() {
					a.prefillComposerWithLine(e, ctx.FilePath, ctx.LineNumber, line)
				})
			}
		})
		// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
		if showComment && b.Clicked() {
			a.prefillComposerWithLine(e, ctx.FilePath, ctx.LineNumber, line)
		}
	}).Key("diff-lines").
		Style(s.MaxHeight(400), s.Radius(8), s.Background(s.Palette.SurfaceHover), s.Padding(4, 0))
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

func changeColor(t *ui.Theme, ct string) s.Color {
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
func (a *App) textGenModelRow(e *Env, gp *gitPanel) {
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

	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Icon(iconSparkles).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		ui.Text(label).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		ui.Spacer()
		b := ui.ButtonBase().Label("Change model").Style(s.Padding(3, 8), s.Radius(6), s.Gap(4), s.Align(s.Center))
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		if gp.textGenModelOpen || b.Hovered() {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			b.Background(s.Palette.SurfaceHover)
		}
		b.Children(func() {
			ui.Text(modelLabel).Style(s.FontSize(11), s.SingleLine(true), s.MaxWidth(200))
			ui.Icon(iconChevron).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
		})
		// TODO(mygo 1.0): this handler changes gp.textGenModelOpen, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		b.OnClick(func() {
			gp.textGenModelOpen = !gp.textGenModelOpen
		})
		a.textGenModelPopover(e, gp, b, providers)
	})
}

// textGenModelPopover renders the model selection dropdown.
func (a *App) textGenModelPopover(e *Env, gp *gitPanel, anchor ui.Element, providers []state.Provider) {
	// TODO(mygo 1.0): ui.PopoverBase takes a signal in 1.0, not a pointer: keep gp.textGenModelOpen in a *ui.Signal and pass it
	ui.PopoverBase(anchor, &gp.textGenModelOpen, func(panel ui.Element) {
		// TODO(mygo 1.0): .Clip is an attribute now: put s.Overflow(s.Clip) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Margin is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
		panel.Margin(6, 0, 0, 0).Radius(10).Background(s.Palette.Background).Border(1, s.Palette.Border).
			Shadow(0, 8, 24, 0, s.RGBA(0, 0, 0, 0.2)).Width(280).Clip()
		ui.ScrollView().Style(s.MaxHeight(300)).Children(func() {
			ui.Column().Style(s.Gap(2), s.Padding(6)).Children(func() {
				for _, p := range providers {
					if !p.Usable() {
						continue
					}
					for _, m := range p.Models {
						current := gp.textGenModel != nil &&
							gp.textGenModel.InstanceID == p.InstanceID &&
							gp.textGenModel.Model == m.Slug
						name := firstNonEmpty(m.Name, m.Slug)
						r := ui.ButtonBase().Key("tg-"+p.InstanceID+"/"+m.Slug).
							Label(name).Style(s.Padding(6, 8), s.Radius(6), s.Gap(8), s.Align(s.Center), s.Justify(s.Start))
						// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
						if r.Hovered() {
							// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
							r.Background(s.Palette.SurfaceHover)
						}
						r.Children(func() {
							providerIcon(p.Driver, p.Name(), 14)
							ui.Column().Style(s.Grow(1)).Children(func() {
								ui.Text(name).Style(s.FontSize(12), s.SingleLine(true))
								ui.Text(p.Name()).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
							})
							// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
							if current {
								ui.Icon(iconCheck).Style(s.FontSize(13), s.TextColor(s.Palette.Accent))
							}
						})
						// TODO(mygo 1.0): this handler changes gp.textGenModelOpen, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
						r.OnClick(func() {
							sel := state.ModelSelection{InstanceID: p.InstanceID, Model: m.Slug}
							a.setTextGenModel(e, sel)
							gp.textGenModelOpen = false
						})
					}
				}
				if len(providers) == 0 {
					ui.Text("No providers available.").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(8))
				}
			})
		})
	})
}

// gitActionButton is a small labeled button for git actions.
func gitActionButton(icon *ui.SVG, label string, enabled, busy bool) ui.Element {
	b := ui.ButtonBase().Label(label).Tooltip(label).Style(s.Padding(6, 10), s.Radius(8), s.Gap(6), s.Align(s.Center)).Disabled(!enabled)
	fg := s.Palette.TextMuted
	if enabled {
		fg = s.Palette.Text
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		if b.Hovered() {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			b.Background(s.Palette.SurfaceHover)
		}
	}
	// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
	b.Border(1, s.Palette.Border)
	b.Children(func() {
		if busy {
			ui.Spinner()
		} else {
			ui.Icon(icon).Style(s.FontSize(14), s.TextColor(fg))
		}
		ui.Text(label).Style(s.FontSize(12), s.TextColor(fg))
	})
	return b
}

// toggleButton is a small toggle button for diff options.
func toggleButton(icon *ui.SVG, label string, active bool) ui.Element {
	b := ui.ButtonBase().Label(label).Tooltip(label).Style(s.Padding(4, 8), s.Radius(6), s.Gap(4), s.Align(s.Center))
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if active {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(s.Palette.SurfacePressed)
	} else if b.Hovered() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(s.Palette.SurfaceHover)
	}
	b.Children(func() {
		ui.Icon(icon).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		ui.Text(label).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	})
	return b
}

// loadTreeFolder loads the children of a directory in the tree, if not already loaded.
func (a *App) loadTreeFolder(e *Env, cwd, dir string) {
	gp := a.getGitPanel(e)
	if gp.treeLoading[dir] || gp.treeChildren[dir] != nil {
		return
	}
	gp.treeLoading[dir] = true
	gp.treeErr[dir] = ""

	later(a, func(ctx context.Context) (struct {
		Entries   []fileEntry `json:"entries"`
		Truncated bool        `json:"truncated"`
	}, error) {
		var res struct {
			Entries   []fileEntry `json:"entries"`
			Truncated bool        `json:"truncated"`
		}
		raw, err := e.backend.Call(ctx, "projects.listEntries", map[string]any{
			"cwd":           cwd,
			"directoryPath": dir,
		})
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		return res, err
	}, func(res struct {
		Entries   []fileEntry `json:"entries"`
		Truncated bool        `json:"truncated"`
	}, err error) {
		gp.treeLoading[dir] = false
		if err != nil {
			gp.treeErr[dir] = friendly(err)
			return
		}
		sortTree(res.Entries)
		gp.treeChildren[dir] = res.Entries
		gp.treeTruncated[dir] = res.Truncated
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
			gp.treeErr[""] = "Could not open: " + friendly(err)
		}
	})
}
