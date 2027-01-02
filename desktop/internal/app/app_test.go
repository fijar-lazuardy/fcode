package app

import (
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/auth"
	"github.com/fijar-lazuardy/lokal/desktop/internal/rpc"
	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// fakeWin queues what background work hands back, as the real window does
// between frames; flush runs it.
type fakeWin struct {
	mu      sync.Mutex
	pending []func()
}

func (w *fakeWin) Update(fn func()) {
	w.mu.Lock()
	w.pending = append(w.pending, fn)
	w.mu.Unlock()
}

type sent struct {
	tag     string
	payload map[string]any
}

type fakeSub struct {
	tag     string
	payload func() any
	onValue func(json.RawMessage) error
	closed  bool
}

func (s *fakeSub) Restart() {}
func (s *fakeSub) Close()   { s.closed = true }

type fakeBackend struct {
	opts  session.Options
	reply map[string]func(payload map[string]any) (any, error)
	sent  []sent
	subs  []*fakeSub
}

func (b *fakeBackend) State() session.State { return session.State{Kind: session.Ready} }
func (b *fakeBackend) Retry()               {}
func (b *fakeBackend) Stop()                {}

func (b *fakeBackend) Call(_ context.Context, tag string, payload any) (json.RawMessage, error) {
	p := asMap(payload)
	b.sent = append(b.sent, sent{tag, p})
	reply := b.reply[tag]
	if tag == "git.runStackedAction" {
		// A stream: Client.Call drops its events and gets the empty exit.
		return json.RawMessage(`null`), nil
	}
	if reply == nil {
		return json.RawMessage(`{}`), nil
	}
	v, err := reply(p)
	if err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(v)
	return raw, nil
}

// streamEvents is a reply that is a stream's events as they are.
type streamEvents []any

// Stream takes any other reply for the result of a finished git action.
func (b *fakeBackend) Stream(_ context.Context, tag string, payload any, on func(json.RawMessage)) error {
	p := asMap(payload)
	b.sent = append(b.sent, sent{tag, p})
	var v any = map[string]any{}
	var err error
	if reply := b.reply[tag]; reply != nil {
		v, err = reply(p)
	}
	events, ok := v.(streamEvents)
	if !ok && err == nil {
		events = streamEvents{map[string]any{"kind": "action_finished", "result": v}}
	}
	for _, event := range events {
		raw, _ := json.Marshal(event)
		on(raw)
	}
	return err
}

func (b *fakeBackend) Dispatch(ctx context.Context, command map[string]any) (json.RawMessage, error) {
	return b.Call(ctx, "dispatch", command)
}

func (b *fakeBackend) Subscribe(tag string, payload func() any, onValue func(json.RawMessage) error) subscription {
	s := &fakeSub{tag: tag, payload: payload, onValue: onValue}
	b.subs = append(b.subs, s)
	return s
}

func (b *fakeBackend) push(t *testing.T, tag string, v any) {
	t.Helper()
	raw, _ := json.Marshal(v)
	for _, s := range b.subs {
		if s.tag == tag && !s.closed {
			if err := s.onValue(raw); err != nil {
				t.Fatalf("%s: %v", tag, err)
			}
			return
		}
	}
	t.Fatalf("no open %s subscription", tag)
}

// last skips thread.visit, which opening a thread sends on its own; read visits with lastOfType.
func (b *fakeBackend) last(tag string) map[string]any {
	for i := len(b.sent) - 1; i >= 0; i-- {
		if b.sent[i].tag == tag && b.sent[i].payload["type"] != "thread.visit" {
			return b.sent[i].payload
		}
	}
	return nil
}

// lastOfType is the newest dispatched command of type typ.
func (b *fakeBackend) lastOfType(typ string) map[string]any {
	for i := len(b.sent) - 1; i >= 0; i-- {
		if b.sent[i].tag == "dispatch" && b.sent[i].payload["type"] == typ {
			return b.sent[i].payload
		}
	}
	return nil
}

func asMap(v any) map[string]any {
	raw, _ := json.Marshal(v)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	return m
}

type harness struct {
	pressed       []string // window buttons
	t             *testing.T
	a             *App
	b             *fakeBackend
	w             *fakeWin
	tt            *ui.Tester
	store         *auth.Store
	prefs         string
	drafts        string   // drafts folder; empty keeps drafts in memory
	themes        []string // every theme applied
	revoked       []string // session ids revoked
	revoke        error
	focused       bool
	notifications []Notification // every notification shown
	notes         []string       // "title: body" of each notification shown
	clicks        []func()       // click actions routing through OpenNotification
	badges        []int          // every badge count set
	titles        []string       // every window title set
	link          string         // the pairing link the next start opens with
	beforeStart   func(*App)     // runs after New and before Start on the next launch
	stale         bool           // skip the comparison with a view made anew, see checkFresh
	width         float32
	height        float32
	picked        []string // files the file picker returns
}

const envID = "env-1"

// newHarness starts the app with one paired, ready server, or none.
func newHarness(t *testing.T, paired bool, pair func(context.Context, auth.Target) (auth.Credential, error)) *harness {
	h := &harness{t: t, b: &fakeBackend{reply: map[string]func(map[string]any) (any, error){}}, w: &fakeWin{}}
	dir := t.TempDir()
	store := auth.NewStore(filepath.Join(dir, "credentials.json"))
	h.store, h.prefs = store, filepath.Join(dir, "settings.json")
	if paired {
		if err := store.Put(auth.Credential{EnvironmentID: envID, Label: "box", HTTPBase: "http://box:3773"}); err != nil {
			t.Fatal(err)
		}
	}
	h.start(pair)
	return h
}

// start opens the app on the harness's store and prefs, as a relaunch does.
func (h *harness) start(pair func(context.Context, auth.Target) (auth.Credential, error)) {
	t := h.t
	h.a = New(Options{
		Store:     h.store,
		PrefsPath: h.prefs,
		Controls: &WindowControls{
			Minimize:       func() { h.pressed = append(h.pressed, "minimize") },
			ToggleMaximize: func() { h.pressed = append(h.pressed, "maximize") },
			Close:          func() { h.pressed = append(h.pressed, "close") },
		},
		DraftsDir: h.drafts,
		SetTheme:  func(theme string) { h.themes = append(h.themes, theme) },
		Pair:      pair,
		revoke: func(_ context.Context, c auth.Credential, sessionID string) error {
			h.revoked = append(h.revoked, c.EnvironmentID+"/"+sessionID)
			return h.revoke
		},
		makeBackend: func(_ auth.Credential, opts session.Options) backend {
			h.b.opts = opts
			return h.b
		},
		spawn: func(fn func()) { fn() },
		after: func(_ time.Duration, fn func()) { fn() },
		Notify: func(n Notification) {
			h.notifications = append(h.notifications, n)
			h.notes = append(h.notes, n.Title+": "+n.Body)
			h.clicks = append(h.clicks, func() { h.a.OpenNotification(n.ID) })
		},
		Focused:   func() bool { return h.focused },
		SetBadge:  func(n int) { h.badges = append(h.badges, n) },
		SetTitle:  func(t string) { h.titles = append(h.titles, t) },
		PickFiles: func() ([]string, error) { return h.picked, nil },
	})
	if h.link != "" {
		h.a.OpenLink(h.link)
	}
	if h.beforeStart != nil {
		h.beforeStart(h.a)
	}
	if err := h.a.Start(h.w); err != nil {
		t.Fatal(err)
	}
	if creds, _ := h.store.Load(); len(creds) > 0 {
		h.b.opts.OnState(session.State{Kind: session.Ready})
	}
	h.width, h.height = 1100, 760
	h.tt = ui.NewTester(h.a.View, h.width, h.height)
}

func (h *harness) resize(w, height float32) {
	h.width, h.height = w, height
	h.tt.Resize(w, height)
	h.settle()
}

// flush drains queued window updates and renders a frame without calling
// a.changed(), proving that handlers triggered redraws on their own.
func (h *harness) flush() {
	h.t.Helper()
	for {
		h.w.mu.Lock()
		fns := h.w.pending
		h.w.pending = nil
		h.w.mu.Unlock()
		if len(fns) == 0 {
			break
		}
		for _, fn := range fns {
			fn()
		}
		h.tt.Frame()
	}
}

// settle runs what background work handed back, then draws. It counts as a
// change, so tests may set the app's fields directly before it.
func (h *harness) settle() {
	h.t.Helper()
	h.a.changed()
	h.tt.Frame()
	h.flush()
	h.checkFresh()
}

// checkFresh fails when the view, updated change by change, shows something
// else than one made now from the same state: a value read outside a binding.
// Set h.stale where the two differ for a good reason, such as a scrolled list.
func (h *harness) checkFresh() {
	h.t.Helper()
	for what, where := range map[string][]string{
		"signals read outside a binding":   h.tt.Untracked(),
		"signals written while drawing":    h.tt.OwnedWrites(),
		"effects that never run again":     h.tt.StaticEffects(),
		"memos used after their component": h.tt.DisposedMemos(),
	} {
		if len(where) > 0 {
			h.t.Errorf("%s: %q", what, where)
		}
	}
	// A view made anew has no menu open: that is the window's own state.
	if h.stale || h.drawnMenu() != nil {
		return
	}
	got, want := h.compareFresh()
	if !slices.Equal(got, want) {
		// An age such as "0s" can turn over between the two views. Looking
		// once more passes that, while a value read outside a binding stays.
		h.a.changed()
		h.tt.Frame()
		got, want = h.compareFresh()
	}
	if !slices.Equal(got, want) {
		h.t.Fatalf("the view is stale:\nshown only: %q\nmissing: %q", without(got, want), without(want, got))
	}
}

// compareFresh describes the view and one made anew from the same state.
func (h *harness) compareFresh() (got, want []string) {
	h.t.Helper()
	refs := h.a.refs
	fresh := ui.NewTester(h.a.View, h.width, h.height)
	// Drawn again, and read, as what measures itself (joined) settles: the
	// tester draws another frame only after a change, and swaps as it is read.
	for range 3 {
		h.a.changed()
		fresh.Frame()
		fresh.AccessAll()
	}
	want = describe(fresh)
	fresh.Close()
	h.a.refs = refs
	h.tt.Frame()
	return describe(h.tt), want
}

// drawnMenu lists the items of the menu the window draws, nil while none shows.
// The header's menus are drawn; a row's context menu is the system's.
func (h *harness) drawnMenu() []string {
	var out []string
	for _, a := range h.tt.AccessAll() {
		switch a.Role {
		case ui.RoleMenuItem, ui.RoleMenuItemCheckBox, ui.RoleMenuItemRadio:
			out = append(out, a.Name)
		}
	}
	return out
}

// menuEntry is an item of the menu that shows, whether the window draws it or
// the system does.
func (h *harness) menuEntry(label string, last bool) (found ui.AccessInfo, ok bool) {
	for _, a := range h.tt.AccessAll() {
		switch a.Role {
		case ui.RoleMenuItem, ui.RoleMenuItemCheckBox, ui.RoleMenuItemRadio:
			if a.Name == label {
				found, ok = a, true
				if !last {
					return found, ok
				}
			}
		}
	}
	return found, ok
}

// menuItems are the items of the menu that shows, nil while none does.
func (h *harness) menuItems() []string {
	if items := h.tt.Menu(); items != nil {
		return items
	}
	return h.drawnMenu()
}

// chooseItem picks the item at path in the menu that shows, through its submenus.
func (h *harness) chooseItem(path ...string) error {
	h.t.Helper()
	if h.tt.SystemMenu() != nil {
		err := h.tt.ChooseMenuItem(path...)
		h.settle()
		return err
	}
	for i, label := range path {
		item, ok := h.menuEntry(label, i > 0)
		if !ok {
			return fmt.Errorf("no menu item %q in %q", label, h.drawnMenu())
		}
		if item.Disabled {
			return fmt.Errorf("menu item %q is disabled", label)
		}
		h.tt.ClickAt(ui.Point{X: item.Bounds.X + item.Bounds.W/2, Y: item.Bounds.Y + item.Bounds.H/2})
		h.settle()
	}
	return nil
}

// closeMenu leaves the menu that shows without a choice.
func (h *harness) closeMenu() {
	h.t.Helper()
	if h.tt.SystemMenu() != nil {
		h.tt.CloseMenu()
	}
	for range 3 {
		if h.drawnMenu() != nil {
			h.tt.Key(0, ui.KeyEscape)
		}
	}
	h.settle()
}

// menu right-clicks row and picks the item at path.
func (h *harness) menu(row string, path ...string) {
	h.t.Helper()
	h.rightClick(row)
	if err := h.chooseItem(path...); err != nil {
		h.t.Fatalf("menu %v on %q: %v", path, row, err)
	}
}

func (h *harness) rightClick(on string) {
	h.t.Helper()
	if err := h.tt.RightClick(on); err != nil {
		h.t.Fatalf("right-click %q: %v; texts %q", on, err, h.tt.Texts())
	}
	h.settle()
}

// openMenu presses the button that opens a menu.
func (h *harness) openMenu(button string) {
	h.t.Helper()
	h.click(button)
}

// plus opens the message box's + menu and chooses item.
func (h *harness) plus(item string) {
	h.t.Helper()
	h.openMenu("Add")
	if err := h.chooseItem(item); err != nil {
		h.t.Fatalf("plus menu %q: %v", item, err)
	}
}

// queueMenu opens the actions menu for the nth (1-based) queued message and chooses item.
func (h *harness) queueMenu(n int, item string) {
	h.t.Helper()
	h.openMenu(fmt.Sprintf("Actions for queued message %d", n))
	if err := h.chooseItem(item); err != nil {
		h.t.Fatalf("queue menu %d %q: %v", n, item, err)
	}
}

// describe lists what the window shows and the state of its controls.
func describe(tt *ui.Tester) []string {
	out := slices.Clone(tt.Texts())
	for _, a := range tt.AccessAll() {
		out = append(out, fmt.Sprintf("%v %q %q disabled=%v checked=%v selected=%v expanded=%v", a.Role, a.Name, a.Value, a.Disabled, a.Checked, a.Selected, a.Expanded))
	}
	return out
}

func without(a, b []string) []string {
	return slices.DeleteFunc(slices.Clone(a), func(s string) bool { return slices.Contains(b, s) })
}

func (h *harness) click(label string) {
	h.t.Helper()
	if err := h.tt.Click(label); err != nil {
		h.t.Fatalf("click %q: %v; texts %q", label, err, h.tt.Texts())
	}
	h.settle()
}

func (h *harness) shell(projects []state.Project, threads []state.ThreadSummary, seq int) {
	h.b.push(h.t, state.SubscribeShellRPC, map[string]any{
		"kind": "snapshot",
		"snapshot": map[string]any{
			"snapshotSequence": seq, "projects": projects, "threads": threads,
		},
	})
	h.settle()
}

type threadSnap struct {
	runs     []state.Run
	items    []any // state.TurnItem drops fields it does not know, so items are maps
	requests []map[string]any
	model    *state.ModelSelection
	extra    map[string]any // more projection fields
}

func (h *harness) thread(id string, snap threadSnap) {
	rows := make([]map[string]any, len(snap.items))
	for i, it := range snap.items {
		m := asMap(it)
		rows[i] = map[string]any{"position": i, "visibility": "local", "sourceThreadId": id, "sourceItemId": m["id"], "item": m}
	}
	projection := map[string]any{
		"thread": map[string]any{"id": id, "title": "Fix the bug", "modelSelection": snap.model}, "runs": snap.runs,
		"attempts": []any{}, "runtimeRequests": snap.requests, "turnItems": snap.items, "visibleTurnItems": rows,
	}
	maps.Copy(projection, snap.extra)
	h.b.push(h.t, state.SubscribeThreadRPC, map[string]any{"kind": "snapshot", "snapshotSequence": 1, "projection": projection})
	h.settle()
}

// snapshot writes the frame to testdata/out for looking at the layout.
func (h *harness) snapshot(name string) {
	dir := filepath.Join("testdata", "out")
	_ = os.MkdirAll(dir, 0o755)
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		h.t.Fatal(err)
	}
	_ = png.Encode(f, h.tt.Image())
	f.Close()
	h.tt.SetDark(true)
	h.tt.Frame()
	if f, err = os.Create(filepath.Join(dir, name+"-dark.png")); err != nil {
		h.t.Fatal(err)
	}
	_ = png.Encode(f, h.tt.Image())
	f.Close()
	h.tt.SetDark(false)
	h.tt.Frame()
}

var project = state.Project{ID: "p1", Title: "App", WorkspaceRoot: "/home/u/app"}

func TestPairingNamesTheServerALinkConnectsTo(t *testing.T) {
	h := newHarness(t, false, nil)
	h.a.pair.link.Set("http://pair.example/pair?host=//trusted.example@evil.example#token=t")
	h.tt.Frame()
	if !h.tt.HasText("Connects to http://evil.example/") {
		t.Fatalf("server not named: %q", h.tt.Texts())
	}
}

func TestPairingShowsWhyItFailed(t *testing.T) {
	var gotErr error
	h := newHarness(t, false, func(context.Context, auth.Target) (auth.Credential, error) {
		return auth.Credential{}, gotErr
	})
	if !h.tt.HasText("Connect to a Lokal server") {
		t.Fatalf("no pairing screen: %q", h.tt.Texts())
	}
	h.a.pair.host.Set("box:3773")
	h.a.pair.code.Set("ABCD1234EFGH")
	for _, tc := range []struct {
		err  error
		want string
	}{
		{auth.ErrCodeRejected, "expired or was already used"},
		{auth.ErrNotLokalServer, "not a Lokal server"},
		{rpc.ErrVersionMismatch, "different protocol versions"},
	} {
		gotErr = tc.err
		h.click("Connect")
		if !h.tt.HasText(tc.want) {
			t.Errorf("after %v: want %q in %q", tc.err, tc.want, h.tt.Texts())
		}
	}
	h.snapshot("pair-error")
	h.click("Code")
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if !h.tt.Focused("Code") {
		t.Error("the code lost the focus, so it cannot be corrected by typing on")
	}

	gotErr = nil
	h.click("Connect")
	if len(h.a.envs) != 1 || h.a.page != pageNone {
		t.Fatalf("paired: envs %d, page %d", len(h.a.envs), h.a.page)
	}
}

func TestEnterSendsAndQueuesWhileRunning(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix the bug", Status: "idle"}}, 1)
	h.click("Fix the bug")
	h.thread("t1", threadSnap{items: []any{
		state.TurnItem{ID: "i1", Type: "user_message", Text: "Why does it crash?"},
		state.TurnItem{ID: "i2", Type: "assistant_message", Text: "Because **nil**."},
	}})
	h.snapshot("thread")

	h.tt.Type("hello")
	h.tt.Key(ui.Shift, ui.KeyEnter)
	h.tt.Type("there")
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	cmd := h.b.last("dispatch")
	if cmd == nil || cmd["type"] != "message.dispatch" || cmd["text"] != "hello\nthere" || cmd["threadId"] != "t1" {
		t.Fatalf("dispatch %v", cmd)
	}
	if mode := cmd["dispatchMode"].(map[string]any)["type"]; mode != "start_immediately" {
		t.Fatalf("mode %v while idle", mode)
	}
	if d := h.a.draftText(envID + "/t1"); d != "" {
		t.Fatalf("draft kept %q after send", d)
	}

	h.thread("t1", threadSnap{runs: []state.Run{{ID: "r1", Ordinal: 1, Status: "running"}}})
	h.tt.Type("next")
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if mode := h.b.last("dispatch")["dispatchMode"].(map[string]any)["type"]; mode != "queue_after_active" {
		t.Fatalf("mode %v while running", mode)
	}
}

func TestFailedSendKeepsTheDraft(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix the bug"}}, 1)
	h.click("Fix the bug")
	h.thread("t1", threadSnap{})
	h.b.reply["dispatch"] = func(map[string]any) (any, error) {
		return nil, &rpc.FailError{Tag: "OrchestrationError", Message: "thread is archived"}
	}
	h.tt.Type("hello")
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if !h.tt.HasText("Not sent: thread is archived") || h.a.draftText(envID+"/t1") != "hello" {
		t.Fatalf("texts %q, draft %q", h.tt.Texts(), h.a.draftText(envID+"/t1"))
	}
	h.tt.Type("!")
	h.settle()
	if got := h.a.draftText(envID + "/t1"); got != "hello!" {
		t.Fatalf("writing on gives %q", got)
	}
}

// The user can write on while a message is on its way; if that fails, neither
// text may be lost.
func TestFailedSendKeepsWhatWasWrittenSince(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix the bug"}}, 1)
	h.click("Fix the bug")
	h.thread("t1", threadSnap{})
	h.b.reply["dispatch"] = func(map[string]any) (any, error) {
		h.a.post(func() { h.a.draft(envID + "/t1").Set("and this") }) // before the answer is dealt with
		return nil, &rpc.FailError{Tag: "OrchestrationError", Message: "thread is archived"}
	}
	h.tt.Type("hello")
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if got := h.a.draftText(envID + "/t1"); got != "hello\n\nand this" {
		t.Fatalf("draft %q", got)
	}
}

func TestNewThreadLaunchesAndOpensIt(t *testing.T) {
	h := newHarness(t, true, nil)
	h.b.opts.OnConfig(json.RawMessage(`{"type":"snapshot","config":{"providers":[{"instanceId":"claude","enabled":true,"status":"ready","models":[{"slug":"haiku","isDefault":true}]}],"settings":{}}}`))
	h.shell([]state.Project{project}, nil, 1)
	h.b.reply["orchestration.launchThread"] = func(map[string]any) (any, error) {
		return map[string]any{"threadId": "t9"}, nil
	}
	h.click("New thread")
	h.tt.Type("Add a login page")
	h.tt.Key(0, ui.KeyEnter)
	h.settle()

	p := h.b.last("orchestration.launchThread")
	if p == nil || p["projectId"] != "p1" || p["initialMessage"].(map[string]any)["text"] != "Add a login page" {
		t.Fatalf("launch %v", p)
	}
	if m := p["modelSelection"].(map[string]any); m["instanceId"] != "claude" || m["model"] != "haiku" {
		t.Fatalf("model %v", m)
	}
	if h.a.page != pageThread || h.a.threadID != "t9" {
		t.Fatalf("page %d thread %q after launch", h.a.page, h.a.threadID)
	}
}

func TestNewThreadWithoutProviderSaysSo(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, nil, 1)
	h.click("New thread")
	h.tt.Type("hi")
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if h.b.last("orchestration.launchThread") != nil || !h.tt.HasText("no provider is ready") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
}

func (h *harness) openAddProject(parent string) {
	h.b.reply["filesystem.browse"] = func(p map[string]any) (any, error) {
		return map[string]any{"parentPath": parent, "entries": []any{}}, nil
	}
	h.click("Add project")
	if h.a.page != pageAddProject {
		h.t.Fatalf("page %d", h.a.page)
	}
}

func TestAddProjectRefusesAKnownFolder(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, nil, 1)
	h.openAddProject("/home/u/app")
	h.tt.Type("app")
	h.settle()
	if h.a.project.path.Peek() != "~/app" {
		t.Fatalf("path %q", h.a.project.path.Peek())
	}
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if h.b.last("projects.mutate") != nil || !h.tt.HasText("already the project App") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
	if p := h.b.last("filesystem.browse"); p["partialPath"] != "~/app/" {
		t.Fatalf("resolved with %v", p)
	}
	if !h.tt.Focused("Folder") {
		t.Error("the folder lost the focus, so it cannot be corrected by typing on")
	}
	h.snapshot("add-project-duplicate")
}

func TestAddProjectReportsAMissingFolder(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell(nil, nil, 1)
	h.openAddProject("/home/u")
	h.b.reply["filesystem.browse"] = func(map[string]any) (any, error) {
		return nil, &rpc.FailError{Tag: "FilesystemBrowseError", Message: "Failed to read", Raw: json.RawMessage(`{"_tag":"FilesystemBrowseError","pathMissing":true}`)}
	}
	h.tt.Type("nope")
	h.settle()
	if h.b.last("projects.mutate") != nil || !h.tt.HasText("This folder is not on box") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
	foundMain := false
	for _, info := range h.tt.AccessAll() {
		if info.Name == "Add project" && info.Bounds.X > h.a.sidebarWidth.Peek() {
			foundMain = true
			if !info.Disabled {
				t.Fatal("Add project button in form should be disabled when folder is missing")
			}
		}
	}
	if !foundMain {
		t.Fatal("missing Add project main button in form")
	}
	h.snapshot("add-project-not-found")
}

func TestAddProjectSelectsItOnceTheShellHasIt(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, nil, 1)
	h.openAddProject("/home/u/web")
	h.tt.Type("web")
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	m := h.b.last("projects.mutate")
	if m == nil || m["type"] != "project.create" || m["workspaceRoot"] != "/home/u/web" || m["title"] != "web" || m["createWorkspaceRootIfMissing"] != false {
		t.Fatalf("mutate %v", m)
	}
	id := m["projectId"].(string)
	if h.a.page != pageAddProject {
		t.Fatalf("left the form before the shell had the project")
	}
	h.shell([]state.Project{project, {ID: id, Title: "web", WorkspaceRoot: "/home/u/web"}}, nil, 2)
	h.settle()
	if h.a.page != pageNewThread || h.a.projectID != id {
		t.Fatalf("page %d project %q", h.a.page, h.a.projectID)
	}
}

func TestSuggestionsKeepTheTypedForm(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell(nil, nil, 1)
	h.b.reply["filesystem.browse"] = func(p map[string]any) (any, error) {
		if !strings.HasPrefix(p["partialPath"].(string), "~/co") {
			return map[string]any{"parentPath": "/home/u", "entries": []any{}}, nil
		}
		return map[string]any{"parentPath": "/home/u", "entries": []any{
			map[string]any{"name": "code", "fullPath": "/home/u/code"},
			map[string]any{"name": "configs", "fullPath": "/home/u/configs"},
		}}, nil
	}
	h.click("Add project")
	h.stale = true // suggestions open as the user types, so a new view has none
	h.tt.Type("co")
	h.settle()
	if got := strings.Join(h.a.project.suggestions, ","); got != "~/code/,~/configs/" {
		t.Fatalf("suggestions %q", got)
	}
	if !h.tt.HasText("code") || !h.tt.HasText("configs") {
		t.Fatalf("suggestions not shown: %q", h.tt.Texts())
	}
	if !h.tt.HasText("Press Enter to open code") {
		t.Fatalf("expected highlight hint for code, got %q", h.tt.Texts())
	}
	h.snapshot("add-project-suggestions")
	h.tt.Key(0, ui.KeyDown)
	h.settle()
	if !h.tt.HasText("Press Enter to open configs") {
		t.Fatalf("expected Down to highlight configs, got %q", h.tt.Texts())
	}
	h.tt.Key(0, ui.KeyUp)
	h.settle()
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if got := h.a.project.path.Peek(); got != "~/code/" {
		t.Fatalf("Enter opened %q, want ~/code/", got)
	}
}

func TestAddProjectOpenExistingAndHomeSubtitle(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, nil, 1)
	h.b.reply["filesystem.browse"] = func(p map[string]any) (any, error) {
		switch p["partialPath"] {
		case "~/":
			return map[string]any{"parentPath": "/home/u", "entries": []any{map[string]any{"name": "app"}}}, nil
		case "~/app/":
			return map[string]any{"parentPath": "/home/u/app", "entries": []any{}}, nil
		default:
			return map[string]any{"parentPath": "/home/u", "entries": []any{}}, nil
		}
	}
	h.click("Add project")
	h.settle()
	tildeCount := 0
	for _, txt := range h.tt.Texts() {
		if txt == "~" {
			tildeCount++
		}
	}
	if tildeCount > 1 {
		t.Fatalf("duplicate ~ in footer: %q", h.tt.Texts())
	}
	if !h.tt.HasText("/home/u") {
		t.Fatalf("expected resolved home path /home/u in footer, got %q", h.tt.Texts())
	}
	h.click("Open folder app")
	h.shows("Already added as the project App", "Open App")
	h.click("Open App")
	if h.a.page != pageNewThread || h.a.projectID != project.ID {
		t.Fatalf("page %d project %q, want new thread for %q", h.a.page, h.a.projectID, project.ID)
	}
}

func TestAddProjectKeepFocusOnNamedButton(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, nil, 1)
	h.b.reply["filesystem.browse"] = func(p map[string]any) (any, error) {
		return map[string]any{"parentPath": "/home/u/code", "entries": []any{}}, nil
	}
	h.b.reply["projects.mutate"] = func(p map[string]any) (any, error) {
		return nil, &rpc.FailError{Tag: "ProjectCreateError", Message: "boom"}
	}
	h.openAddProject("/home/u/code")
	h.a.project.path.Set("~/code/")
	h.a.browse()
	h.settle()
	h.shows("Add code")
	// Tab to "Add code" so it has keyboard focus before submitting.
	for range 12 {
		if h.tt.Focused("Add code") {
			break
		}
		h.tt.Key(0, ui.KeyTab)
		h.tt.Frame()
	}
	if !h.tt.Focused("Add code") {
		t.Fatal("could not focus Add code with Tab")
	}
	h.tt.Key(0, ui.KeyEnter)
	h.tt.Frame()
	if !h.a.project.busy {
		t.Fatal("expected submit to enter busy state")
	}
	h.flush()
	h.settle()
	if !h.tt.Focused("Add code") {
		t.Fatal("focus did not return to Add code after submit failed")
	}
}
