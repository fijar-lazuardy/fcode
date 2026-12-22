// Package app is the desktop client's interface. Views read state under each
// Env's lock and never touch the network; actions run on goroutines and come
// back through Window.Update.
package app

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"

	"github.com/fijar-lazuardy/fcode/desktop/internal/auth"
	"github.com/fijar-lazuardy/fcode/desktop/internal/rpc"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// Window is the part of *mygo.Window the app uses.
type Window interface {
	Update(fn func())
	Invalidate()
}

type Options struct {
	Store  *auth.Store
	Device auth.Device
	HTTP   *http.Client
	// PrefsPath holds app preferences; empty keeps them in memory.
	PrefsPath string
	// DraftsDir holds unsent messages and their images, and nothing else;
	// empty keeps them in memory.
	DraftsDir string
	// SetTheme applies "system", "light" or "dark".
	SetTheme func(theme string)
	// Notify shows a desktop notification while Focused reports false;
	// SetBadge shows how many threads wait on the user; SetTitle names the
	// window after what it shows. Any may be nil.
	Notify   func(title, body string, onClick func())
	Focused  func() bool
	SetBadge func(n int)
	SetTitle func(title string)
	// PickImages asks for image files to attach; nil hides the button.
	// It is called off the main thread.
	PickImages func() ([]string, error)
	// Pair, revoke and backends default to the real network; tests replace them.
	Pair        func(ctx context.Context, t auth.Target) (auth.Credential, error)
	revoke      func(ctx context.Context, c auth.Credential, sessionID string) error
	makeBackend backendFactory
	spawn       func(func())                // runs background work; tests run it inline
	after       func(time.Duration, func()) // runs fn once, later; tests run it inline
}

const (
	pageNone = iota
	pageThread
	pageNewThread
	pageAddProject
	pagePair
	pageSettings
	pageUsage
)

// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
type App struct {
	opts Options
	win  Window
	envs []*Env

	// Everything below is touched only on the main thread.
	selected       string // sidebar item id
	page           int
	envID          string // environment of the page
	threadID       string
	projectID      string
	sidebarWidth   float32
	md             markdown.Options
	lists          map[string]*ui.ListState
	drafts         map[string]string
	savedDrafts    map[string]savedDraft // drafts as last written to disk
	draftsSaving   bool                  // a save is waiting or being written
	draftsFailed   bool                  // the last save did not make it to disk
	draftWrites    sync.WaitGroup
	sendErr        string
	sending        bool
	responding     map[string]bool                 // runtime request ids answered
	stopping       map[string]bool                 // run ids asked to stop
	queueEdits     map[string]*queueEdit           // queued message being edited, per draft key
	queueBusy      map[string]bool                 // a queue command is on its way, per draft key
	questionDrafts map[string]*questionDraft       // user_input answers in progress, keyed by request id
	models         map[string]state.ModelSelection // model picked per draft key
	modes          map[string]state.Modes          // modes picked for a new thread, per draft key; "" is the default
	modeChanges    map[string]*modeChange          // a mode change the thread's stream has yet to show, per draft key
	permissions    bool                            // the permissions menu is open
	planOpen       map[string]bool                 // long plans shown whole, by env/item id
	implementing   map[string]bool                 // plan ids sent to be implemented
	modelCommands  map[string]string               // command id of the last model pick, per draft key
	modelSeqs      map[string]int                  // the thread's stream has that pick from here on; 0 until the server answers
	workspaces     map[string]*workspaceChoice     // where a new thread runs, per draft key
	attachments    map[string][]attachment         // images per draft key
	images         map[string]*imageState          // decoded chat images, by env/attachment id
	workRows       map[string]*workRow             // timeline work rows, by env/thread/item id
	showPreview    bool                            // render the draft as Markdown below the composer
	gitPanels      map[string]*gitPanel            // git operations state per thread workspace
	prPanels       map[string]*prPanel             // pull request browser state per project
	issuePanels    map[string]*issuePanel          // issue browser state per project
	issueTrackerUI map[string]*itSettings          // issue-tracker connect/bind state per env
	rightPanelOpen map[string]bool                 // changes panel open per thread (gitPanelKey)
	rightPanelW    float32                         // changes panel width the user chose
	queued         []func()                        // sidebar actions held until the env locks are released
	rename         threadEdit                      // sidebar title being edited
	renameDrawn    bool                            // the rename row was built this frame
	confirmDelete  string                          // sidebar item id of the thread the delete dialog asks about
	archivedTotal  int                             // archived threads counted while drawing the sidebar
	showArchived   bool
	groupCollapse  map[string]bool // sidebar Working/Settled groups the user toggled, by key
	sidebarErr     string
	picker         pickerState
	mention        mentionState
	composerFocus  ui.Handle
	prefs          prefs
	badge          int
	title          string // last window title set
	nextAttachment int
	startLink      string // the pairing link the app was started with

	theme    *ui.Theme // fcode's version of the system's theme
	themeKey themeKey  // what it was made from

	// setThreadMenuEnabled greys the menu bar's Thread actions in or out;
	// main.go sets it, nil in tests.
	setThreadMenuEnabled func(bool)
	threadMenuOn         bool

	pair     pairForm
	project  projectForm
	settings settingsForm
	usage    usagePage
	toast    string // message waiting for c.Toast in View
}

func New(opts Options) *App {
	if opts.Pair == nil {
		opts.Pair = func(ctx context.Context, t auth.Target) (auth.Credential, error) {
			return auth.Pair(ctx, opts.HTTP, t, opts.Device)
		}
	}
	if opts.revoke == nil {
		opts.revoke = func(ctx context.Context, c auth.Credential, sessionID string) error {
			return auth.RevokeClient(ctx, opts.HTTP, c, sessionID)
		}
	}
	if opts.makeBackend == nil {
		opts.makeBackend = realBackend(opts.HTTP)
	}
	if opts.spawn == nil {
		opts.spawn = func(fn func()) { go fn() }
	}
	if opts.after == nil {
		opts.after = func(d time.Duration, fn func()) { time.AfterFunc(d, fn) }
	}
	// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
	a := &App{
		opts:           opts,
		sidebarWidth:   260,
		rightPanelW:    panelDefaultW,
		lists:          map[string]*ui.ListState{},
		drafts:         map[string]string{},
		responding:     map[string]bool{},
		stopping:       map[string]bool{},
		queueEdits:     map[string]*queueEdit{},
		queueBusy:      map[string]bool{},
		questionDrafts: map[string]*questionDraft{},
		models:         map[string]state.ModelSelection{},
		modelCommands:  map[string]string{},
		modelSeqs:      map[string]int{},
		modes:          map[string]state.Modes{},
		modeChanges:    map[string]*modeChange{},
		planOpen:       map[string]bool{},
		implementing:   map[string]bool{},
		workspaces:     map[string]*workspaceChoice{},
		attachments:    map[string][]attachment{},
		images:         map[string]*imageState{},
		workRows:       map[string]*workRow{},
		rightPanelOpen: map[string]bool{},
		prefs:          loadPrefs(opts.PrefsPath),
	}
	a.md.Extensions = parser.Default | parser.ExtDollarMath
	a.md.Math = func(tex string) { mathBlock(tex) }
	return a
}

// Start loads the paired environments and connects to each. Call it once the
// window exists.
func (a *App) Start(win Window) error {
	a.win = win
	if a.opts.SetTheme != nil {
		a.opts.SetTheme(a.prefs.Theme)
	}
	a.restoreDrafts()
	creds, err := a.opts.Store.Load()
	for _, c := range creds {
		a.addEnv(c)
	}
	if len(a.envs) == 0 {
		a.page = pagePair
	}
	if a.startLink != "" {
		a.showLink(a.startLink)
	}
	return err
}

// Stop saves the drafts and closes every connection.
func (a *App) Stop() {
	a.flushDrafts()
	for _, e := range a.envs {
		e.stop()
	}
}

func (a *App) addEnv(c auth.Credential) *Env {
	for i, e := range a.envs {
		if e.ID() == c.EnvironmentID { // re-paired: replace the parked session
			e.stop()
			a.envs = append(a.envs[:i], a.envs[i+1:]...)
			break
		}
	}
	e := startEnv(c, a.opts.makeBackend, a.win.Invalidate, func(e *Env, notes []notice) {
		a.win.Update(func() { a.shellChanged(e.ID(), notes) })
	})
	a.envs = append(a.envs, e)
	return e
}

func (a *App) env(id string) *Env {
	for _, e := range a.envs {
		if e.ID() == id {
			return e
		}
	}
	return nil
}

// later runs fn on a goroutine and then done on the main thread.
func later[T any](a *App, fn func(ctx context.Context) (T, error), done func(T, error)) {
	a.opts.spawn(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		v, err := fn(ctx)
		a.win.Update(func() { done(v, err) })
	})
}

func (a *App) View() {
	c := ui.Current()
	defer a.autosaveDrafts()
	// The runtime hands back one pointer for every frame, so key on its contents.
	if base := c.Theme(); a.theme == nil || (themeKey{base.Dark, base.FontSize}) != a.themeKey {
		a.themeKey, a.theme = themeKey{base.Dark, base.FontSize}, fcodeTheme(base)
	}
	c.SetTheme(a.theme)
	if t := a.windowTitle(); t != a.title && a.opts.SetTitle != nil {
		a.title = t
		a.opts.SetTitle(t)
	}
	a.shortcuts()
	if open := a.HasOpenThread(); open != a.threadMenuOn {
		a.threadMenuOn = open
		if a.setThreadMenuEnabled != nil {
			a.setThreadMenuEnabled(open)
		}
	}
	if a.toast != "" {
		c.Toast(a.toast)
		a.toast = ""
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if a.page == pagePair && len(a.envs) == 0 {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center)).Children(func() { a.pairView() })
		return
	}
	side := func() { a.sidebar() }
	if a.page == pageSettings {
		side = func() { a.settingsNav() }
	}
	// TODO(mygo 1.0): ui.Split takes a signal in 1.0, not a pointer: keep a.sidebarWidth in a *ui.Signal and pass it
	// TODO(mygo 1.0): SplitReset is a split's .Reset in 1.0, called before Style
	ui.Split(&a.sidebarWidth, side, func() { a.content() }).SplitReset(260).Style(style.Width(style.Fill), style.Height(style.Fill))
	if a.confirmDelete != "" {
		a.deleteDialog()
	}
}

func (a *App) content() {
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		if e := a.env(a.envID); e != nil {
			a.banner(e)
		}
		// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		switch a.page {
		case pagePair:
			ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center)).Children(func() { a.pairView() })
		case pageAddProject:
			a.addProjectView()
		case pageSettings:
			a.settingsView()
		case pageUsage:
			a.usageView()
		case pageThread, pageNewThread:
			if e := a.env(a.envID); e != nil {
				a.threadView(e)
				return
			}
			a.emptyView()
		default:
			a.emptyView()
		}
	})
}

func (a *App) emptyView() {
	ui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(10)).Children(func() {
		// TODO(mygo 1.0): .TextColor(pal().subtle) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(iconMessage).Style(style.FontSize(28), style.TextColor(pal().subtle))
		ui.Text("Pick a thread, or start one under a project.").Style(style.TextColor(style.Palette.TextMuted))
	})
}

// select item ids: "thread|env|id", "new|env|project".
func itemID(kind, env, id string) string { return kind + "|" + env + "|" + id }

func (a *App) choose(id string) {
	parts := strings.SplitN(id, "|", 3)
	if len(parts) != 3 {
		return
	}
	a.leavePage()
	a.selected = id
	a.envID = parts[1]
	switch parts[0] {
	case "thread":
		a.page, a.threadID, a.projectID = pageThread, parts[2], ""
		if e := a.env(a.envID); e != nil {
			e.openThread(a.threadID)
			e.mu.Lock()
			for _, s := range e.shell.Threads {
				if s.ID == a.threadID {
					for i := range e.shell.Projects {
						if e.shell.Projects[i].ID == s.ProjectID && e.shell.Projects[i].WorkspaceRoot != "" {
							a.loadGitStatus(e, e.shell.Projects[i].WorkspaceRoot)
						}
					}
				}
			}
			e.mu.Unlock()
			a.visit(e, a.threadID, true)
		}
	case "new":
		a.page, a.threadID, a.projectID = pageNewThread, "", parts[2]
		a.refreshRefs()
	}
}

// toggleChangesPanel shows or hides the changes panel of the thread's env.
func (a *App) toggleChangesPanel(e *Env, cwd string) {
	key := a.gitPanelKey(e)
	if a.rightPanelOpen[key] {
		delete(a.rightPanelOpen, key)
		return
	}
	a.rightPanelOpen[key] = true
	a.loadChangesSource(e, cwd)
}

// loadChangesSource loads the selected source's diff when the panel opens.
// Render never loads; the loaders guard themselves against repeats.
func (a *App) loadChangesSource(e *Env, cwd string) {
	gp := a.getGitPanel(e)
	switch gp.source {
	case "thread":
		a.loadThreadDiff(e, a.threadID)
		return
	case "branch":
		a.loadBranchRefs(e, cwd)
		a.loadBranchDiff(e, cwd)
		return
	}
	a.loadGitStatus(e, cwd)
	a.loadDiffPreview(e, cwd)
}

// threadCwd is the workspace root of the project a thread runs in, "" when
// the shell does not know it yet.
func (a *App) threadCwd(e *Env, projectID string) string {
	if e == nil {
		return ""
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := range e.shell.Projects {
		if e.shell.Projects[i].ID == projectID {
			return e.shell.Projects[i].WorkspaceRoot
		}
	}
	return ""
}

// toggleChangesPanelShortcut toggles the panel of the env in view, for the
// menu bar and the shortcut; the panel only exists on a thread page.
func (a *App) toggleChangesPanelShortcut() {
	e := a.env(a.envID)
	if e == nil || a.page != pageThread {
		return
	}
	projectID := ""
	e.mu.Lock()
	for _, s := range e.shell.Threads {
		if s.ID == a.threadID {
			projectID = s.ProjectID
			break
		}
	}
	e.mu.Unlock()
	a.toggleChangesPanel(e, a.threadCwd(e, projectID))
}

// leavePage ends the live streams only the current page needed.
func (a *App) leavePage() {
	switch a.page {
	case pageThread:
		if e := a.env(a.envID); e != nil {
			a.visit(e, a.threadID, false) // covers activity that landed while it was open
			e.closeThread(a.threadID)
		}
	case pageSettings:
		for _, e := range a.envs {
			e.unwatchAccess()
		}
	}
	a.rename = threadEdit{}
	a.sendErr = ""
}

// friendly turns errors into text for people, not logs.
func friendly(err error) string {
	var fail *rpc.FailError
	switch {
	case err == nil:
		return ""
	case errors.Is(err, context.DeadlineExceeded):
		return "The server did not answer in time."
	case errors.As(err, &fail) && fail.Message != "":
		return fail.Message
	}
	return err.Error()
}
