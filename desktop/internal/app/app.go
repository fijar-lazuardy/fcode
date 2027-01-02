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
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"

	"github.com/fijar-lazuardy/lokal/desktop/internal/auth"
	"github.com/fijar-lazuardy/lokal/desktop/internal/forward"
	"github.com/fijar-lazuardy/lokal/desktop/internal/pdf"
	"github.com/fijar-lazuardy/lokal/desktop/internal/rpc"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// Window is the part of *mygo.Window the app uses.
type Window interface {
	Update(fn func())
}

type Options struct {
	Version string // of the app; empty while developing
	Store   *auth.Store
	Device  auth.Device
	HTTP    *http.Client
	// PrefsPath holds app preferences; empty keeps them in memory.
	PrefsPath string
	// DraftsDir holds unsent messages and their files, and nothing else;
	// empty keeps them in memory.
	DraftsDir string
	// SetTheme applies "system", "light" or "dark".
	SetTheme func(theme string)
	// Notify shows a desktop notification while Focused reports false;
	// SetBadge shows how many threads wait on the user; SetTitle names the
	// window after what it shows. Any may be nil.
	Notify   func(Notification)
	Focused  func() bool
	SetBadge func(n int)
	SetTitle func(title string)
	// Controls are for the window buttons; nil where the system draws its own.
	Controls *WindowControls
	// PickFiles asks for files to attach. It is called off the main thread.
	PickFiles func() ([]string, error)
	// SaveFile asks where to save a file of that name, returning "" if the user
	// cancels. It is called off the main thread.
	SaveFile func(name string) (string, error)
	// Pair, revoke and backends default to the real network; tests replace them.
	Pair        func(ctx context.Context, t auth.Target) (auth.Credential, error)
	revoke      func(ctx context.Context, c auth.Credential, sessionID string) error
	makeBackend backendFactory
	tunnel      func(auth.Credential) forward.Dialer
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
	pageProject
)

type App struct {
	opts Options
	win  Window
	envs []*Env

	redrawing atomic.Bool // redraw has posted

	// Everything below is touched only on the main thread.
	rev               *ui.Signal[int] // see live.go
	refs              viewRefs
	find              findState
	selected          string          // sidebar item id
	openRow           string          // the row lit for it: a child thread's is its listed ancestor's
	childrenOpen      map[string]bool // child lists the user opened or closed, by env/thread id
	page              int
	history           history
	details           threadDetails
	ring              ringSignals
	runSeen           runSeen
	menus             barMenus
	stashOpen         *ui.Signal[bool]           // the list of stashed messages
	selection         *ui.Signal[state.Citation] // what is selected in an agent's reply, if anything
	quotes            map[string][]quote         // that go with a draft, by draft key
	nextQuote         int
	quoteFocus        int       // the quote whose comment takes the focus as it shows
	newSince          time.Time // when the open thread was last visited, if it had news
	reopen            string    // sidebar item id of the thread an undo brings back
	envID             string    // environment of the page
	threadID          string
	projectID         string
	sidebarWidth      *ui.Signal[float32]
	sidebarHidden     *ui.Signal[bool] // put away by the user, in a window with room for it
	window            windowState
	sidebarShown      float32 // the width last seen, to tell a drag from our own
	sidebarUnsaved    bool
	sidebarOpen       *ui.Signal[bool] // the folded sidebar shows over the page
	focusRow          string           // the thread row that takes the focus as the sidebar opens
	sidebarSaid       string           // the sidebarErr last seen, to say it once
	textStep          *ui.Signal[int]  // index in textSizes
	md                markdown.Options
	replyMD           markdown.Options // md, with the pictures of an agent\'s reply
	previewMD         markdown.Options // md, for the file in the panel, whose links start at its folder
	diagrams          diagrams
	maths             maths
	pdfs              pdf.Engine
	viewing           *ui.Signal[imageRef]          // the picture the viewer shows, if any
	drafts            map[string]*ui.Signal[string] // by draft key, see draft
	savedDrafts       map[string]savedDraft         // drafts as last written to disk
	draftsSaving      bool                          // a save is waiting or being written
	draftsFailed      bool                          // the last save did not make it to disk
	draftWrites       sync.WaitGroup
	sendErr           string
	sending           map[string]string        // the text of each message on its way, by draft key
	comments          map[string][]diffComment // comments on diff lines, by draft key
	commentBox        string                   // the comment whose box is open under its line
	staleComments     map[string]bool          // comments on lines the diff no longer has
	responding        map[string]bool          // runtime request ids answered
	stopping          map[string]bool          // run ids asked to stop
	fileScripts       fileScripts
	scriptsStarting   map[string]bool                          // scripts on their way to a terminal, by env/thread/terminal id
	scriptsStarted    map[string]time.Time                     // when each was started, until something reports it running
	devPagesOpening   map[string]bool                          // web pages of a server on their way to the browser, by env/port
	pagesOpening      map[string]bool                          // agents' pages waiting for a link, by env/attachment id
	queueEdits        map[string]*queueEdit                    // queued message being edited, per draft key
	queueBusy         map[string]bool                          // a queue command is on its way, per draft key
	questionDrafts    map[string]questionDraft                 // user_input answers in progress, keyed by request id
	requestInputs     map[string]map[string]*ui.Signal[string] // typed into secret and link cards, by request id; never saved
	models            map[string]state.ModelSelection          // model picked per draft key
	modes             map[string]state.Modes                   // modes picked for a new thread, per draft key; "" is the default
	modeChanges       map[string]*modeChange                   // a mode change the thread's stream has yet to show, per draft key
	permissions       *ui.Signal[bool]                         // the permissions menu is open
	plusOpen          *ui.Signal[bool]                         // the message box plus menu is open
	teams             map[string]string                        // team picked for a new thread, per draft key; "" is none
	teamMenu          *ui.Signal[bool]
	planOpen          map[string]bool             // long plans shown whole, by env/item id
	briefDrafts       map[string]*briefDraft      // what is being written about a team's plan, by env/thread id
	teamWatches       map[string]*teamWatch       // where a team's work stands, by env/thread id
	teamWatched       string                      // the env/thread id that was last open
	verdictsOpen      map[string]*ui.Signal[bool] // a review's checks shown, by env/child id
	planAnswers       map[string]bool             // runtime request ids answered from a plan's card
	noticesSeen       map[string]string           // the notice dismissed of each kind, by pageNotice.kind
	bannerOpen        string                      // the banner message shown whole
	implementing      map[string]bool             // plan ids sent to be implemented
	modelCommands     map[string]string           // command id of the last model pick, per draft key
	modelSeqs         map[string]int              // the thread's stream has that pick from here on; 0 until the server answers
	workspaces        map[string]*workspaceChoice // where a new thread runs, per draft key
	attachments       map[string][]attachment     // files per draft key
	uploads           map[string]uploading        // files on their way, by draft key
	images            map[string]*cachedImage     // decoded chat images, by env/attachment id
	imageCache        imageCache
	decoding          chan struct{}             // a slot per image being decoded
	openWork          map[string]*openWork      // timeline work rows the user opened, by env/thread/item id
	places            map[string]*timelinePlace // where each timeline was scrolled to, by env/thread id
	filesOver         *ui.Signal[bool]          // files are dragged over the window
	showPreview       bool                      // render the draft as Markdown below the composer
	gitPanels         map[string]*gitPanel      // git operations state per thread workspace
	prPanels          map[string]*prPanel       // pull request browser state per project
	issuePanels       map[string]*issuePanel    // issue browser state per project
	draftIssues       map[string][]draftIssue   // issues a new thread is to be linked to, per draft key; not saved
	issueTrackerUI    map[string]*itSettings    // issue-tracker connect/bind state per env
	rightPanelOpen    map[string]bool           // changes panel open per thread (gitPanelKey)
	rightPanelW       *ui.Signal[float32]       // changes panel width the user chose
	rename            threadEdit                // sidebar title being edited
	confirmDelete     []string                  // sidebar item ids of the threads the delete dialog asks about
	deleting          *ui.Signal[bool]          // the delete dialog is open
	snoozing          snoozeForm
	grouping          groupForm
	showArchived      bool
	picks             threadPicks
	lots              int               // how many times an undo was offered for several threads
	lotUndos          map[string]string // the toast that offers it, by undoToastID of each thread
	filter            *threadFilter     // nil shows every thread
	filterKept        string            // sidebar item id of the open thread while it stays in the filtered list
	groupCollapse     map[string]bool   // sidebar groups and long lists the user opened or closed, by key
	sidebarErr        string
	sides             sideChats
	commands          *commandBox
	groupFind         []string // the threads "Find group…" opened the command box for
	messages          messageSearch
	picker            pickerState
	mention           mentionState
	prefs             prefs
	palette           *ui.Signal[string]
	systemHours       int                        // 12 or 24 as the system writes times, 0 if unknown
	projectIcons      map[string]*projectPicture // by projectPictureKey
	badge             int
	title             string // last window title set
	nextAttachment    int
	startLink         string // the link the app was started with
	pendingLinkTarget string // itemID opened from a link/notification before shell snapshot
	notifiedRing      []noticeKey
	notifiedSet       map[noticeKey]bool
	notifying         map[noticeKey]bool // in-flight detail fetches

	// setThreadMenuEnabled greys the menu bar's Thread actions in or out;
	// main.go sets it, nil in tests.
	setThreadMenuEnabled func(bool)
	threadMenuOn         bool
	keys                 map[Command]ui.KeyShortcut // each command's; see shortcutkeys.go
	rebuildMenu          func()                     // makes the menu bar anew with them

	pair        pairForm
	project     projectForm
	projectPage *projectSettings // of the project last opened
	settings    settingsForm
	usage       usagePage
	shorts      shortQueue
	toast       string // short message waiting to show
	toastKind   string // its kind, see say and fail
	asking      deleteQuestion

	openWorkRev      uint64
	groupCollapseRev uint64
	sidebarCache     sidebarCache
	paletteCache     paletteCache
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
	if opts.tunnel == nil {
		opts.tunnel = forward.Tunnel
	}
	if opts.spawn == nil {
		opts.spawn = func(fn func()) { go fn() }
	}
	if opts.after == nil {
		opts.after = func(d time.Duration, fn func()) { time.AfterFunc(d, fn) }
	}
	a := &App{
		opts:            opts,
		sidebarWidth:    ui.NewSignal[float32](sidebarW),
		sidebarOpen:     ui.NewSignal(false),
		window:          windowState{ui.NewSignal(false), ui.NewSignal(false)},
		rightPanelW:     ui.NewSignal[float32](panelDefaultW),
		rev:             ui.NewSignal(0),
		find:            findState{query: ui.NewSignal("")},
		drafts:          map[string]*ui.Signal[string]{},
		permissions:     ui.NewSignal(false),
		plusOpen:        ui.NewSignal(false),
		teams:           map[string]string{},
		teamMenu:        ui.NewSignal(false),
		commands:        newCommandPalette(),
		picker:          pickerState{open: ui.NewSignal(false), query: ui.NewSignal("")},
		mention:         mentionState{open: ui.NewSignal(false)},
		responding:      map[string]bool{},
		stopping:        map[string]bool{},
		pagesOpening:    map[string]bool{},
		devPagesOpening: map[string]bool{},
		selection:       ui.NewSignal(state.Citation{}),
		viewing:         ui.NewSignal(imageRef{}),
		stashOpen:       ui.NewSignal(false),
		details:         threadDetails{open: ui.NewSignal(false), link: ui.NewSignal("")},
		ring:            ringSignals{ui.NewSignal(false), ui.NewSignal(false)},
		menus:           barMenus{ui.NewSignal(false), ui.NewSignal(false)},
		quotes:          map[string][]quote{},
		scriptsStarting: map[string]bool{},
		scriptsStarted:  map[string]time.Time{},
		queueEdits:      map[string]*queueEdit{},
		queueBusy:       map[string]bool{},
		questionDrafts:  map[string]questionDraft{},
		requestInputs:   map[string]map[string]*ui.Signal[string]{},
		models:          map[string]state.ModelSelection{},
		modelCommands:   map[string]string{},
		modelSeqs:       map[string]int{},
		modes:           map[string]state.Modes{},
		modeChanges:     map[string]*modeChange{},
		planOpen:        map[string]bool{},
		briefDrafts:     map[string]*briefDraft{},
		teamWatches:     map[string]*teamWatch{},
		verdictsOpen:    map[string]*ui.Signal[bool]{},
		planAnswers:     map[string]bool{},
		noticesSeen:     map[string]string{},
		childrenOpen:    map[string]bool{},
		sides:           sideChats{fresh: map[string]bool{}},
		implementing:    map[string]bool{},
		workspaces:      map[string]*workspaceChoice{},
		attachments:     map[string][]attachment{},
		sending:         map[string]string{},
		comments:        map[string][]diffComment{},
		staleComments:   map[string]bool{},
		uploads:         map[string]uploading{},
		filesOver:       ui.NewSignal(false),
		draftIssues:     map[string][]draftIssue{},
		images:          map[string]*cachedImage{},
		decoding:        make(chan struct{}, 2),
		openWork:        map[string]*openWork{},
		places:          map[string]*timelinePlace{},
		projectIcons:    map[string]*projectPicture{},
		rightPanelOpen:  map[string]bool{},
		rename:          threadEdit{title: ui.NewSignal("")},
		deleting:        ui.NewSignal(false),
		asking:          deleteQuestion{open: ui.NewSignal(false)},
		grouping:        groupForm{open: ui.NewSignal(false), name: ui.NewSignal(""), color: ui.NewSignal("")},
		lotUndos:        map[string]string{},
		snoozing:        newSnoozeForm(),
		pair:            newPairForm(),
		project:         newProjectForm(),
		usage:           newUsagePage(),
		prefs:           loadPrefs(opts.PrefsPath),
	}
	a.palette = ui.NewSignal(a.prefs.Palette)
	a.textStep = ui.NewSignal(sizeIndex(textSizes, a.prefs.TextSize))
	textScale.Set(textSizes[a.textStep.Peek()].scale)
	threadSize.Set(sizeIndex(threadSizes, a.prefs.ThreadSize))
	a.sidebarWidth.Set(savedSidebarWidth(a.prefs.SidebarWidth))
	a.sidebarShown = a.sidebarWidth.Peek()
	a.sidebarHidden = ui.NewSignal(a.prefs.SidebarHidden)
	activePalette.Set(a.prefs.Palette)
	activeCodePalette.Set(a.prefs.CodePalette)
	a.keys = resolveShortcuts(a.prefs.Shortcuts)
	for _, md := range []*markdown.Options{&a.md, &a.replyMD, &a.previewMD} {
		md.Extensions = parser.Default | parser.ExtDollarMath
		// A code block is a card like the others in the chat.
		md.Theme = &markdown.Theme{CodeFont: monoFont, CodeBlockBackground: style.Palette.Surface,
			CodeBlockBorder: style.Palette.Border, CodeBlockRadius: 12, CodeBlockPadding: 1.15}
		md.CodeBlock = codeCardBlock
		md.Math, md.InlineMath = a.mathBlock, a.inlineMath
		md.Code = map[string]func(*markdown.CodeBlockView){"mermaid": a.mermaidBlock, "math": a.mathCode}
		md.OnLink, md.CodeLink = a.openLink, a.codeLink
	}
	a.previewMD.OnLink = a.openPreviewLink
	a.replyMD.Block = a.replyImages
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
	a.recallSideChats()
	if a.startLink != "" {
		link := a.startLink
		a.startLink = ""
		a.showLink(link)
	}
	a.changed()
	return err
}

// Stop saves the drafts and closes every connection.
func (a *App) Stop() {
	a.flushDrafts()
	a.flushSidebarWidth()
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
	e := startEnv(c, a.opts.makeBackend, a.redraw, func(e *Env, notes []notice) {
		a.post(func() { a.shellChanged(e.ID(), notes) })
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

const callTimeout = 60 * time.Second

// later runs fn on a goroutine and then done on the main thread.
func later[T any](a *App, fn func(ctx context.Context) (T, error), done func(T, error)) {
	laterWithin(a, callTimeout, fn, done)
}

func laterWithin[T any](a *App, limit time.Duration, fn func(ctx context.Context) (T, error), done func(T, error)) {
	a.opts.spawn(func() {
		ctx, cancel := context.WithTimeout(context.Background(), limit)
		defer cancel()
		v, err := fn(ctx)
		a.post(func() { done(v, err) })
	})
}

func (a *App) View() {
	registerFonts()
	c := ui.Current()
	a.refs.window = c
	a.refs.box = ui.NewSignal(messageBox{})
	ui.Effect(func() {
		p := c.Preferences() // the desktop's text scale
		pal := paletteByID(a.palette.Get())
		size := textSizes[a.textStep.Get()].scale
		theme := func(t *ui.Theme) *ui.Theme {
			t.FontSize = 14 // the design's body size, on every system
			t = t.WithPreferences(p)
			t.FontSize *= size
			return lokalTheme(t, pal)
		}
		c.SetThemes(theme(ui.LightTheme()), theme(ui.DarkTheme()))
	})
	ui.Effect(func() { c.SetTooltipStyle(tooltipLook()) })
	a.display(c)
	a.followTextScale(c)
	a.keepSidebarWidth()
	a.followFold()
	var tick func()
	tick = a.do(func() { c.After(30*time.Second, tick) }) // keeps "3m ago" current
	c.After(30*time.Second, tick)
	a.shortcuts()
	ui.Show(live(a, func() bool { return a.page == pagePair && len(a.envs) == 0 }), func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), caret).Children(func() {
			a.plainBar()
			ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
				ui.Column().Style(style.Grow(1), style.MinHeight(style.Fill), style.Align(style.Center), style.Justify(style.Center)).Children(a.pairView)
			})
		})
	}, func() {
		// One Split at every width, so that the page is not made anew by a resize.
		ui.Split(a.sidebarWidth, func() {
			ui.Show(live(a, func() bool { return !a.folded() }), a.nav)
		}, a.content).Collapsed(live(a, a.folded)).Gap(0).Handle(8).Reset(sidebarW).Limits(sidebarLimits).Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(pal.sidebar), caret).
			OnFileDragOver(a.filesOver.Set).OnFileDrop(func(files []string) { a.do(func() { a.dropFiles(files) })() })
	})
	a.sidebarOverlay()
	a.deleteDialog()
	a.askDialog()
	a.detailsDialog()
	a.snoozeDialog()
	a.groupDialog()
	a.imageViewer()
	a.commandPalette()
	a.shortMessages()
}

// place is what the content shows. A change of it makes the page anew, so
// within a page these are constants.
type place struct {
	page              int
	env               *Env // re-pairing makes a new one
	thread, projectID string
}

func (a *App) place() place {
	return place{a.page, a.env(a.envID), a.threadID, a.projectID}
}

// content is the page, with a line between it and the sidebar beside it.
func (a *App) content() {
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Overflow(style.Clip),
		style.BorderColor(style.Palette.Border), style.Background(style.Palette.Background),
		style.Dynamic(func() style.Attr {
			if a.folded() {
				return style.BorderWidth(0)
			}
			return style.BorderWidth(0, 0, 0, 1)
		})).Children(a.pageContent)
}

func (a *App) pageContent() {
	ui.DynamicOn(live(a, a.place), func(p place) {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			if p.env == nil || p.page != pageThread && p.page != pageNewThread {
				a.plainBar()
			}
			// A page with a message box has its message below the top bar.
			if p.env != nil && p.page != pageThread && p.page != pageNewThread {
				a.pageNotices(p.env, false, style.PaddingX(24))
			}
			switch p.page {
			case pagePair:
				ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
					ui.Column().Style(style.Grow(1), style.MinHeight(style.Fill), style.Align(style.Center), style.Justify(style.Center)).Children(a.pairView)
				})
			case pageAddProject:
				a.addProjectView()
			case pageSettings:
				a.settingsView()
			case pageUsage:
				a.usageView()
			case pageProject:
				if p.env != nil {
					a.projectView(p.env, p.projectID)
				}
			case pageThread, pageNewThread:
				if p.env != nil {
					a.threadView(p.env)
					return
				}
				a.emptyView()
			default:
				a.emptyView()
			}
		})
	})
}

// emptyView is the window with no thread open.
func (a *App) emptyView() {
	projects := live(a, func() bool { return len(a.projects()) > 0 })
	emptyPage(iconMessage, "No thread open", "Pick a thread, or start one under a project.", func() {
		ui.Show(projects, func() {
			normalButton("New thread").OnClick(a.do(a.newThreadHere))
		}, func() {
			normalButton("Add project").OnClick(a.do(a.openAddProject))
		})
	})
}

// select item ids: "thread|env|id", "new|env|project".
func itemID(kind, env, id string) string { return kind + "|" + env + "|" + id }

func (a *App) choose(id string) {
	parts := strings.SplitN(id, "|", 3)
	if len(parts) != 3 {
		return
	}
	if id != a.pendingLinkTarget {
		a.pendingLinkTarget = ""
	}
	a.leavePage()
	a.selected, a.newSince = id, time.Time{}
	a.details.open.Set(false)
	a.closeBarPopups()
	a.details.link.Set("")
	a.envID = parts[1]
	switch parts[0] {
	case "thread":
		a.page, a.threadID, a.projectID = pageThread, parts[2], ""
		if e := a.env(a.envID); e != nil {
			e.openThread(a.threadID)
			e.lock()
			for _, s := range e.shell.Threads {
				if s.ID == a.threadID {
					a.newSince = lastSeen(s)
				}
			}
			e.unlock()
			a.loadGitStatus(e, a.threadCwd(e, a.threadID))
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
		a.closeCommentBox()
		delete(a.rightPanelOpen, key)
		return
	}
	a.rightPanelOpen[key] = true
	a.loadPanelView(e, cwd)
}

// loadChangesSource loads the selected source's diff.
// Render never loads; the loaders guard themselves against repeats.
func (a *App) loadChangesSource(e *Env, cwd string) {
	gp := a.getGitPanel(e)
	switch gp.source {
	case "thread":
		a.loadThreadDiff(e, a.threadID)
		return
	case "branch":
		a.loadBranchDiff(e, cwd)
		return
	}
	a.loadGitStatus(e, cwd)
	a.loadDiffPreview(e, cwd)
	a.loadTextGenModel(e)
}

// threadCwd is the folder a thread works in, "" when the shell does not know
// it yet.
func (a *App) threadCwd(e *Env, threadID string) string {
	e.lock()
	defer e.unlock()
	cwd, _ := e.workFolder(threadID)
	return cwd
}

// syncWorkFolder starts the open thread's git panel afresh when the thread
// moved to another folder, as into the worktree the server makes after it. What
// the panel knows is about the old one; how the user has it stays.
func (a *App) syncWorkFolder() {
	e := a.env(a.envID)
	if e == nil || a.page != pageThread {
		return
	}
	cwd, old := a.threadCwd(e, a.threadID), a.getGitPanel(e)
	if cwd == "" || cwd == old.folder {
		return
	}
	if old.folder == "" {
		old.folder = cwd
		return
	}
	key := a.gitPanelKey(e)
	delete(a.gitPanels, key)
	gp := a.getGitPanel(e)
	gp.folder, gp.branches.open, gp.commitMsg = cwd, old.branches.open, old.commitMsg
	gp.commitMenu, gp.textGenModelOpen = old.commitMenu, old.textGenModelOpen
	gp.view, gp.viewIdx, gp.source, gp.terminal = old.view, old.viewIdx, old.source, old.terminal
	gp.search.mode, gp.search.query, gp.search.matchCase, gp.search.wholeWord, gp.search.regex = old.search.mode, old.search.query, old.search.matchCase, old.search.wholeWord, old.search.regex
	a.searchFiles(e, gp, cwd)
	gp.textGenModel, gp.textGenModelLoaded = old.textGenModel, old.textGenModelLoaded
	if !a.rightPanelOpen[key] || gp.view != panelChanges || gp.source != "working" {
		a.loadGitStatus(e, cwd) // the header shows it
	}
	if a.rightPanelOpen[key] {
		a.loadPanelView(e, cwd)
	}
}

// toggleChangesPanelShortcut toggles the panel of the env in view, for the
// menu bar and the shortcut; the panel only exists on a thread page.
func (a *App) toggleChangesPanelShortcut() {
	e := a.env(a.envID)
	if e == nil || a.page != pageThread {
		return
	}
	a.toggleChangesPanel(e, a.threadCwd(e, a.threadID))
}

func (a *App) closeComposerPopovers() {
	a.plusOpen.Set(false)
	a.picker.open.Set(false)
	a.permissions.Set(false)
	a.teamMenu.Set(false)
	a.stashOpen.Set(false)
	for _, w := range a.workspaces {
		w.closePopovers()
	}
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
			e.unwatchTasks()
		}
	}
	for id := range a.requestInputs {
		a.forgetRequestInputs(id)
	}
	a.closeComposerPopovers()
	a.closeQuestions()
	a.closeCommentBox()
	a.closeSidebar()
	a.rename.id = ""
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
