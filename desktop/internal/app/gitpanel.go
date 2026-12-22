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
	open    *ui.Signal[bool]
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
	source            string          // "working", "thread" or "branch": which diff the panel shows
	sourceIdx         *ui.Signal[int] // the segmented control's index: 0 working, 1 thread, 2 branch
	viewIdx           *ui.Signal[int] // the segmented control's index: 0 changes, 1 files
	view              int             // the view shown; behind viewIdx only as the user picks one
	threadDiffFiles   []changedFile   // the thread's diff's files, parsed once on load
	branchDiffFiles   []changedFile   // the branch comparison's files, parsed once on load
	branchDiffText    string
	branchDiffErr     string
	branchDiffLoading bool
	branchDiffSeq     int                // the latest branch load; replies to earlier ones are dropped
	baseRef           string             // chosen comparison branch; "" = server default
	basePick          *ui.Signal[string] // the picker's value, which follows baseRef
	listScroll        *ui.ScrollState
	branchRefs        []string // local branches offered by the picker
	branchRefsLoad    bool
	branchRefsErr     string
	branchRefsRepo    bool
	diffViewer        *editor.DiffState
	diffViewerFile    *parsedFileDiff // what diffViewer holds
	diffUnreadable    bool            // it is not a patch the viewer reads
	parsedPick        diffPick        // the selected file last parsed
	parsedDiff        *parsedFileDiff
	fileEditor        *editor.State
	fileEditorPath    string
	fileEditorText    string
	fileViewSeq       int // the latest file load; replies to earlier ones are dropped

	// files view of the right panel
	treeChildren  map[string][]fileEntry // key = relative dir ("" = root), loaded folders
	treeOpen      *ui.Set[string]        // relative dirs that are open
	treeScroll    *ui.ScrollState
	treeLoading   map[string]bool   // key = relative dir, loading state
	treeErr       map[string]string // key = relative dir, error message
	treeTruncated map[string]bool   // key = relative dir, listing was truncated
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
	commitMsg    *ui.Signal[string]
	selectedFile string // path of file selected for detail diff

	// text generation model selection
	textGenModel       *state.ModelSelection
	textGenModelLoaded bool
	textGenModelOpen   *ui.Signal[bool] // popover open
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
			sourceIdx:     ui.NewSignal(0),
			viewIdx:       ui.NewSignal(0),
			basePick:      ui.NewSignal(""),
			listScroll:    ui.NewScrollState(),
			treeOpen:      ui.NewSet[string](),
			treeScroll:    ui.NewScrollState(),
			treeLoading:   map[string]bool{},
			treeErr:       map[string]string{},
			treeTruncated: map[string]bool{},

			open:             ui.NewSignal(false),
			commitMsg:        ui.NewSignal(""),
			textGenModelOpen: ui.NewSignal(false),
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
// resolves a remote-tracking ref when the picker holds a short name. It
// replaces a load still running.
func (a *App) loadBranchDiff(e *Env, cwd string) {
	gp := a.getGitPanel(e)
	if cwd == "" {
		return
	}
	gp.branchDiffSeq++
	seq := gp.branchDiffSeq
	gp.branchDiffLoading = true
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
		if seq != gp.branchDiffSeq {
			return // another base was picked meanwhile
		}
		gp.branchDiffLoading = false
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
// load so the panel's file list is not re-parsed on every change.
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
	if msg := strings.TrimSpace(gp.commitMsg.Peek()); msg != "" {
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
			gp.commitMsg.Set("")
		}
		gp.loading = false
		a.loadGitStatus(e, cwd)
	})
}

// gitBranchBadge renders the git branch indicator in the thread header. When
// narrow it leaves out the branch and count, which its popover shows too.
func (a *App) gitBranchBadge(e *Env, cwd string, narrow func() bool) {
	gp := a.getGitPanel(e)
	muted := s.TextColor(s.Palette.TextMuted)
	ui.Show(live(a, func() bool { return gp.isRepo || gp.loading }), func() {
		b := ui.ButtonBase().Label("Git operations").Tooltip("Git operations").
			Style(s.Padding(4, 8), s.Radius(6), s.Gap(4), s.Align(s.Center), s.Shrink(1), lit(gp.open.Get, s.Palette.SurfacePressed, s.Palette.SurfaceHover)).
			Children(func() {
				ui.Icon(iconGitBranch).Style(s.FontSize(12), muted)
				ui.Show(func() bool { return !narrow() }, func() {
					ui.Text(live(a, func() string { return firstNonEmpty(gp.refName, "git") })).Style(s.FontSize(11), muted, s.SingleLine(true))
				})
				ui.Show(live(a, func() bool { return gp.hasChanges }), func() {
					ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(s.Palette.Warning))
				})
				ahead := live(a, func() int { return gp.aheadCount })
				ui.Show(func() bool { return ahead() > 0 && !narrow() }, func() {
					ui.Text(func() string { return fmt.Sprintf("↑%d", ahead()) }).Style(s.FontSize(10), muted)
				})
			}).
			OnClick(a.do(func() {
				gp.open.Set(!gp.open.Peek())
				if gp.open.Peek() {
					a.loadGitStatus(e, cwd)
					a.loadTextGenModel(e)
				}
			}))
		ui.Show(live(a, func() bool { return gp.isRepo }), func() { a.gitActionPopover(e, gp, cwd, b) })
	})
}

// gitActionPopover renders the git operations card as a popover anchored to
// the branch badge: it floats above the chat instead of pushing it down.
// Clicking outside it, pressing Escape, or the close button closes it.
// Files, Diff and Browse live in the right-side changes panel.
func (a *App) gitActionPopover(e *Env, gp *gitPanel, cwd string, anchor ui.Element) {
	ui.PopoverBase(anchor, gp.open, func(panel ui.Element) {
		panel.Style(s.Width(fitWindow(560)), caret)
		card().Style(s.Gap(10), s.Padding(12, 14)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Icon(iconGitBranch).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
				ui.Text(live(a, func() string { return gp.refName })).Style(s.FontWeight(600), s.FontSize(13))
				ui.Spacer()
				ui.Show(live(a, func() bool { return gp.loading }), func() { ui.Spinner() })
				iconButton(iconRefresh, "Refresh").OnClick(a.do(func() { a.loadGitStatus(e, cwd) }))
				iconButton(iconX, "Close").OnClick(func() { gp.open.Set(false) })
			})
			a.gitActionsTab(e, gp, cwd)
		})
	}, ui.Placement{Align: s.End, Offset: 6})
}

// remoteSummary says how the branch differs from its remote, "" if it does not.
func (gp *gitPanel) remoteSummary() string {
	var parts []string
	if gp.aheadCount > 0 {
		parts = append(parts, fmt.Sprintf("%d ahead", gp.aheadCount))
	}
	if gp.behindCount > 0 {
		parts = append(parts, fmt.Sprintf("%d behind", gp.behindCount))
	}
	if !gp.hasUpstream || len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, ", ") + " of remote"
}

// gitActionsTab renders the commit/push/PR controls.
func (a *App) gitActionsTab(e *Env, gp *gitPanel, cwd string) {
	// line is a line of small text, there while it says something.
	line := func(color s.Color, text func() string) {
		text = live(a, text)
		ui.Show(func() bool { return text() != "" }, func() { ui.Text(text).Style(s.FontSize(12), s.TextColor(color)) })
	}

	line(s.Palette.TextMuted, func() string {
		if !gp.hasChanges {
			return ""
		}
		summary := fmt.Sprintf("%d changed file%s", len(gp.files), plural(len(gp.files)))
		if gp.insertions > 0 || gp.deletions > 0 {
			summary += fmt.Sprintf("  (+%d / -%d)", gp.insertions, gp.deletions)
		}
		return summary
	})
	line(s.Palette.Success, func() string {
		if gp.hasChanges {
			return ""
		}
		return "Working tree clean"
	})
	line(s.Palette.TextMuted, gp.remoteSummary)
	line(s.Palette.Accent, func() string {
		if gp.prURL == "" {
			return ""
		}
		return fmt.Sprintf("PR #%d", gp.prNumber)
	})

	a.textGenModelRow(e, gp)

	ui.Column().Style(s.Gap(4)).Children(func() {
		sectionLabel("Commit message")
		ui.TextAreaBase(gp.commitMsg).
			Placeholder("Leave empty for auto-generated message").
			Lines(2, 4).
			Label("Commit message")
	})

	ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
		busy := live(a, func() bool { return gp.running })
		canPush := live(a, func() bool { return e.conn.Kind == session.Ready && !gp.running })
		canCommit := live(a, func() bool { return canPush() && gp.hasChanges })
		canPR := live(a, func() bool { return canPush() && gp.sourceProvider != "" })
		button := func(icon *ui.SVG, label, action string, enabled func() bool) {
			gitActionButton(icon, label, enabled, busy).OnClick(a.do(func() { a.runGitAction(e, cwd, action) }))
		}

		button(iconGitCommit, "Commit", "commit", canCommit)
		button(iconUpload, "Push", "push", canPush)
		button(iconGitPullRequest, "Create PR", "create_pr", canPR)
		ui.Box().Style(s.Width(1), s.Height(20), s.Background(s.Palette.Border))
		button(iconArrowUp, "Commit & Push", "commit_push", canCommit)
		button(iconGitPullRequest, "Commit, Push & PR", "commit_push_pr", func() bool { return canCommit() && canPR() })
	})

	line(s.Palette.Danger, func() string { return gp.err })
	line(s.Palette.Success, func() string { return gp.result })
}

// fileRow renders one changed file with stats and a comment button.
func (a *App) fileRow(e *Env, gp *gitPanel, f changedFile) {
	selected := live(a, func() bool { return gp.selectedFile == f.Path })
	ui.ButtonBase().Label(f.Path).
		Style(s.Padding(4, 8), s.Radius(6), s.Gap(8), s.Align(s.Center), s.Justify(s.Start), lit(selected, s.Palette.SurfacePressed, s.Palette.SurfaceHover)).
		Children(func() {
			fileIcon(fileIconFor(f.Path))
			ui.Text(filepath.Base(f.Path)).Style(s.FontSize(12), s.Grow(1), s.MinWidth(60), s.SingleLine(true))
			if dir := filepath.Dir(f.Path); dir != "." && dir != "" {
				ui.Text(dir).Style(s.FontSize(10), s.TextColor(pal.subtle), s.SingleLine(true), s.MinWidth(10), s.MaxWidth(200), s.Shrink(1))
			}
			if f.Insertions > 0 {
				ui.Textf("+%d", f.Insertions).Style(s.FontSize(10), s.TextColor(s.Palette.Success))
			}
			if f.Deletions > 0 {
				ui.Textf("-%d", f.Deletions).Style(s.FontSize(10), s.TextColor(s.Palette.Danger))
			}
			iconButton(iconMessageCircle, "Comment on "+filepath.Base(f.Path)).OnClick(a.do(func() { a.prefillComposer(e, f.Path) }))
		}).
		OnClick(a.do(func() {
			if gp.selectedFile == f.Path {
				gp.selectedFile = ""
			} else {
				gp.selectedFile = f.Path
			}
		}))
}

// The tints of a diff's added, deleted and hunk header lines.
var (
	diffAddBg  = s.LightDark(s.RGBA(34, 197, 94, 0.12), s.RGBA(34, 197, 94, 0.08))
	diffDelBg  = s.LightDark(s.RGBA(239, 68, 68, 0.12), s.RGBA(239, 68, 68, 0.08))
	diffHunkBg = s.LightDark(s.RGBA(96, 165, 250, 0.12), s.RGBA(96, 165, 250, 0.08))
)

// diffBlock renders a unified diff as a styled code block with line-level coloring.
func (a *App) diffBlock(diff string) {
	type diffLine struct {
		n    int
		text string
	}
	var lines []diffLine
	for i, text := range strings.Split(diff, "\n") {
		lines = append(lines, diffLine{i + 1, text})
	}
	ui.List(lines, func(l diffLine) int { return l.n }, func(l diffLine, _ ui.ListRow) {
		var bg s.Color
		fg := s.Palette.Text
		switch {
		case strings.HasPrefix(l.text, "+++") || strings.HasPrefix(l.text, "---"):
			fg = s.Palette.TextMuted
		case strings.HasPrefix(l.text, "@@"):
			bg, fg = diffHunkBg, s.Palette.Accent
		case strings.HasPrefix(l.text, "+"):
			bg, fg = diffAddBg, s.Palette.Success
		case strings.HasPrefix(l.text, "-"):
			bg, fg = diffDelBg, s.Palette.Danger
		}
		ui.ButtonBase().Label("Diff line").
			Style(s.Padding(0, 4), s.Radius(0), s.Gap(0), s.Align(s.Start), s.Justify(s.Start), s.Background(bg)).
			Children(func() {
				ui.Textf("%4d", l.n).Style(s.FontSize(11), s.Font("monospace"), s.TextColor(pal.subtle), s.MinWidth(36))
				ui.Text(l.text).Selectable().Style(s.FontSize(11), s.Font("monospace"), s.Grow(1), s.TextColor(fg))
			})
	}).Style(s.MaxHeight(400), s.Radius(8), s.Background(s.Palette.SurfaceHover), s.Padding(4, 0))
}

// prefillComposer sets the composer draft to reference a file path.
func (a *App) prefillComposer(e *Env, filePath string) {
	draft := a.draft(a.draftKey(e))
	existing := draft.Peek()
	ref := "`" + filePath + "`: "
	if existing == "" {
		draft.Set(ref)
	} else if !strings.Contains(existing, filePath) {
		draft.Set(existing + "\n" + ref)
	}
	a.refs.composer.Focus()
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

// textGenModelLabel names the text generation model. Called with e locked.
func (gp *gitPanel) textGenModelLabel(e *Env) string {
	sel := gp.textGenModel
	switch {
	case !gp.textGenModelLoaded:
		return "Loading…"
	case sel == nil:
		return "Not set"
	}
	for _, p := range usableProviders(&e.config) {
		if p.InstanceID != sel.InstanceID {
			continue
		}
		for _, m := range p.Models {
			if m.Slug == sel.Model {
				return p.Name() + " — " + firstNonEmpty(m.Name, m.Slug)
			}
		}
		return p.Name() + " — " + sel.Model
	}
	return sel.InstanceID + "/" + sel.Model
}

// textGenModelRow renders the text generation model selector in the actions tab.
func (a *App) textGenModelRow(e *Env, gp *gitPanel) {
	muted := s.TextColor(s.Palette.TextMuted)
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Icon(iconSparkles).Style(s.FontSize(12), muted)
		ui.Text("Auto-generate model").Style(s.FontSize(12), muted)
		ui.Spacer()
		b := ui.ButtonBase().Label("Change model").
			Style(s.Padding(3, 8), s.Radius(6), s.Gap(4), s.Align(s.Center), lit(gp.textGenModelOpen.Get, s.Palette.SurfaceHover, s.Palette.SurfaceHover)).
			Children(func() {
				ui.Text(live(a, func() string { return gp.textGenModelLabel(e) })).Style(s.FontSize(11), s.SingleLine(true), s.MaxWidth(200))
				ui.Icon(iconChevron).Style(s.FontSize(10), muted)
			}).
			OnClick(func() { gp.textGenModelOpen.Set(!gp.textGenModelOpen.Peek()) })
		a.textGenModelPopover(e, gp, b)
	})
}

// textGenChoice is a row of the text generation model dropdown.
type textGenChoice struct{ instanceID, driver, provider, slug, name string }

// textGenModelPopover renders the model selection dropdown.
func (a *App) textGenModelPopover(e *Env, gp *gitPanel, anchor ui.Element) {
	choices := live(a, func() []textGenChoice {
		var out []textGenChoice
		for _, p := range usableProviders(&e.config) {
			for _, m := range p.Models {
				out = append(out, textGenChoice{p.InstanceID, p.Driver, p.Name(), m.Slug, firstNonEmpty(m.Name, m.Slug)})
			}
		}
		return out
	})
	ui.PopoverBase(anchor, gp.textGenModelOpen, func(panel ui.Element) {
		panel.Style(s.Radius(10), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Shadow(s.BoxShadow{Y: 8, Blur: 24, Color: s.RGBA(0, 0, 0, 0.2)}), s.Width(280), s.Overflow(s.Clip))
		ui.ScrollView().Style(s.MaxHeight(300)).Children(func() {
			ui.Column().Style(s.Gap(2), s.Padding(6)).Children(func() {
				ui.For(choices, func(m textGenChoice) string { return m.instanceID + "/" + m.slug }, func(m textGenChoice) {
					sel := state.ModelSelection{InstanceID: m.instanceID, Model: m.slug}
					ui.ButtonBase().Label(m.name).
						Style(s.Padding(6, 8), s.Radius(6), s.Gap(8), s.Align(s.Center), s.Justify(s.Start), s.Hover(s.Background(s.Palette.SurfaceHover))).
						Children(func() {
							providerIcon(m.driver, m.provider, 14)
							ui.Column().Style(s.Grow(1)).Children(func() {
								ui.Text(m.name).Style(s.FontSize(12), s.SingleLine(true))
								ui.Text(m.provider).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
							})
							ui.Show(live(a, func() bool {
								cur := gp.textGenModel
								return cur != nil && cur.InstanceID == m.instanceID && cur.Model == m.slug
							}), func() { ui.Icon(iconCheck).Style(s.FontSize(13), s.TextColor(s.Palette.Accent)) })
						}).
						OnClick(a.do(func() {
							a.setTextGenModel(e, sel)
							gp.textGenModelOpen.Set(false)
						}))
				})
				ui.Show(live(a, func() bool { return len(usableProviders(&e.config)) == 0 }), func() {
					ui.Text("No providers available.").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(8))
				})
			})
		})
	}, ui.Placement{Align: s.End, Offset: 6})
}

// gitActionButton is a small labeled button for git actions.
func gitActionButton(icon *ui.SVG, label string, enabled, busy func() bool) ui.Element {
	fg := s.TextColor(func() s.Color {
		if enabled() {
			return s.Palette.Text
		}
		return s.Palette.TextMuted
	})
	return ui.ButtonBase().Label(label).Tooltip(label).Disabled(func() bool { return !enabled() }).
		Style(s.Padding(6, 10), s.Radius(8), s.Gap(6), s.Align(s.Center), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.When(enabled, s.Hover(s.Background(s.Palette.SurfaceHover)))).
		Children(func() {
			ui.Show(busy, func() { ui.Spinner() }, func() { ui.Icon(icon).Style(s.FontSize(14), fg) })
			ui.Text(label).Style(s.FontSize(12), fg)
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

// loadFileViewer loads a file's contents for the read-only viewer. It
// replaces a load still running.
func (a *App) loadFileViewer(e *Env, cwd, path string) {
	gp := a.getGitPanel(e)
	gp.fileViewSeq++
	seq := gp.fileViewSeq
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
		if seq != gp.fileViewSeq {
			return // another file was opened meanwhile
		}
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
