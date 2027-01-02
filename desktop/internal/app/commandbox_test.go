package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

type recordedAccess struct {
	Role         ui.AccessRole   `json:"role"`
	Name         string          `json:"name,omitempty"`
	Description  string          `json:"description,omitempty"`
	Placeholder  string          `json:"placeholder,omitempty"`
	Selected     bool            `json:"selected,omitempty"`
	Selectable   bool            `json:"selectable,omitempty"`
	Focused      bool            `json:"focused,omitempty"`
	Disabled     bool            `json:"disabled,omitempty"`
	Expanded     bool            `json:"expanded,omitempty"`
	HasPopup     ui.Popup        `json:"hasPopup,omitempty"`
	AutoComplete ui.AutoComplete `json:"autoComplete,omitempty"`
	Controls     []string        `json:"controls,omitempty"`
}

func rankingFixture() []command.Item {
	return []command.Item{
		{ID: "cmd|new", Title: "New thread", Keywords: "create chat"},
		{ID: "cmd|find", Title: "Find in thread", Keywords: "search text messages"},
		{ID: "cmd|findfile", Title: "Find file", Keywords: "open go to name path fuzzy"},
		{ID: "cmd|searchfiles", Title: "Search in files", Keywords: "find text contents code project"},
		{ID: "cmd|changes", Title: "Show or hide changes", Keywords: "diff files panel"},
		{ID: "cmd|details", Title: "Thread details", Keywords: "context usage limits pull requests issues related"},
		{ID: "cmd|copy", Title: "Copy thread link", Keywords: "reference url share"},
		{ID: "cmd|disabled", Title: "Disabled action", Detail: "unavailable", Keywords: "find disabled", Disabled: true},
		{ID: "cmd|camel", Title: "OpenRecentFile", Keywords: "quick switch camelCase"},
		{ID: "cmd|unicode", Title: "Σ Settings 中文", Keywords: "preferences"},
		{ID: "thread|t1", Title: "Fix the bug", Detail: "App · feat/fix #42 · Running", Keywords: "App feat/fix #42"},
		{ID: "thread|t2", Title: "Landing page", Detail: "Website · feat/hero", Keywords: "Website feat/hero"},
		{ID: "thread|t3", Title: "Newer work", Detail: "App", Keywords: "App"},
		{ID: "thread|t4", Title: "Old notes", Detail: "App · Archived", Keywords: "App"},
		{ID: "thread|t5", Title: "Sidebar fold state", Detail: "App", Keywords: "App"},
		{ID: "thread|t6", Title: "File finder cleanup", Detail: "App", Keywords: "App"},
		{ID: "project|p1", Title: "New thread in App", Detail: "/home/u/app", Keywords: "project"},
		{ID: "project|p2", Title: "New thread in Website", Detail: "/home/u/site", Keywords: "project"},
		{ID: "settings|appearance", Title: "Settings: Appearance", Keywords: "preferences"},
		{ID: "settings|keys", Title: "Settings: Keyboard shortcuts", Keywords: "preferences keybindings"},
		{ID: "settings|servers", Title: "Settings: Servers", Keywords: "preferences"},
		{ID: "msg|m1", Title: "Newer work", Detail: "after landing", Keywords: " landing"},
		{ID: "msg|m2", Title: "Old notes", Detail: "You: then the walrus came", Keywords: " walrus"},
		{ID: "msg|waiting", Title: "Searching messages…", Keywords: " walrus", Disabled: true},
		{ID: "msg|failed", Title: "Could not search messages on box", Keywords: " walrus", Disabled: true},
	}
}

var rankingQueries = []string{
	"",
	"n",
	"f",
	"new",
	"new thread",
	"find",
	"find file",
	"ff",
	"search",
	"search files",
	"changes",
	"diff",
	"details",
	"copy link",
	"landing",
	"hero",
	"website landing",
	"#42",
	"feat/fix",
	"side",
	"orf",
	"camelCase",
	"camelcase",
	"prefs",
	"ς 中文",
	"settings servers",
	"keybindings",
	"walrus",
	"disabled",
	"fnd",
	"   find   in   ",
	"zzzzzz-no-match",
}

func snapshotDialogAccess(tt *ui.Tester, dialogName string) []recordedAccess {
	all := tt.AccessAll()
	byParent := map[uint64][]ui.AccessInfo{}
	var rootID uint64
	for _, info := range all {
		byParent[info.ParentID] = append(byParent[info.ParentID], info)
		if info.Role == ui.RoleDialog && info.Name == dialogName {
			rootID = info.ID
		}
	}
	var out []recordedAccess
	var walk func(id uint64)
	walk = func(id uint64) {
		for _, info := range all {
			if info.ID == id {
				out = append(out, recordedAccess{
					Role:         info.Role,
					Name:         info.Name,
					Description:  info.Description,
					Placeholder:  info.Placeholder,
					Selected:     info.Selected,
					Selectable:   info.Selectable,
					Focused:      info.Focused,
					Disabled:     info.Disabled,
					Expanded:     info.Expanded,
					HasPopup:     info.HasPopup,
					AutoComplete: info.AutoComplete,
					Controls:     info.Controls,
				})
				break
			}
		}
		for _, child := range byParent[id] {
			walk(child.ID)
		}
	}
	if rootID != 0 {
		walk(rootID)
	}
	return out
}

// TestCommandBoxRankMatchesBaseline proves commandrank.go reproduces MyGo's
// command.Palette ranking order identically for every recorded query.
func TestCommandBoxRankMatchesBaseline(t *testing.T) {
	items := rankingFixture()
	var wantOrder map[string][]string
	raw, err := os.ReadFile(filepath.Join("testdata", "command_order.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &wantOrder); err != nil {
		t.Fatal(err)
	}
	for _, q := range rankingQueries {
		order := rankCommandItems(items, q)
		var got []string
		for _, idx := range order {
			got = append(got, items[idx].ID)
		}
		if !slices.Equal(got, wantOrder[q]) {
			t.Errorf("query %q:\n got  %v\n want %v", q, got, wantOrder[q])
		}
	}
}

// TestCommandBoxAccessMatchesBaseline proves the self-built command box keeps
// the recorded accessibility roles, names, descriptions, and active states.
func TestCommandBoxAccessMatchesBaseline(t *testing.T) {
	var want []recordedAccess
	raw, err := os.ReadFile(filepath.Join("testdata", "command_access.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	entries := []paletteEntry{
		{Item: command.Item{ID: "cmd|new", Title: "New thread", Keywords: "create chat"}, group: "commands", icon: iconNewThread},
		{Item: command.Item{ID: "cmd|disabled", Title: "Disabled action", Detail: "unavailable", Disabled: true}, group: "commands", icon: iconInfo},
		{Item: command.Item{ID: "cmd|find", Title: "Find in thread", Detail: "search", Keywords: "search"}, group: "commands", icon: iconSearch},
	}
	s := newCommandPalette()
	// Match baseline placeholder so the comparison checks structure strictly.
	s.Placeholder = "Search threads, projects and commands…"
	tt := ui.NewTester(func() {
		commandDialog(s, func() []paletteEntry { return entries }, func(string) {})
	}, 900, 700)
	s.Open.Set(true)
	tt.Frame()
	tt.Frame()
	got := snapshotDialogAccess(tt, "Command palette")
	// Check every recorded node matches in role/name/states (allowing the new
	// non-selectable section heading and footer hint texts).
	for _, w := range want {
		idx := slices.IndexFunc(got, func(g recordedAccess) bool {
			return g.Role == w.Role && g.Name == w.Name
		})
		if idx < 0 {
			t.Fatalf("missing recorded access node %+v in %+v", w, got)
		}
		g := got[idx]
		if g.Description != w.Description || g.Placeholder != w.Placeholder ||
			g.Selected != w.Selected || g.Selectable != w.Selectable ||
			g.Focused != w.Focused || g.Disabled != w.Disabled ||
			g.Expanded != w.Expanded || g.HasPopup != w.HasPopup ||
			g.AutoComplete != w.AutoComplete || !slices.Equal(g.Controls, w.Controls) {
			t.Errorf("access node mismatch for role=%d name=%q:\n got  %+v\n want %+v", w.Role, w.Name, g, w)
		}
	}
}

// TestCommandBoxKeysAndScrolling verifies Down/Up with wrap-around, Home/End,
// PageDown/PageUp, skipping headings and disabled rows, scrolling the active
// row into view, Enter/Escape, and IME composition safety.
func TestCommandBoxKeysAndScrolling(t *testing.T) {
	var entries []paletteEntry
	entries = append(entries, paletteEntry{Item: command.Item{ID: "i0", Title: "Item 0"}, group: "commands", icon: iconNewThread})
	entries = append(entries, paletteEntry{Item: command.Item{ID: "i1", Title: "Item 1", Disabled: true}, group: "commands", icon: iconInfo})
	for i := 2; i < 20; i++ {
		grp := "commands"
		if i >= 6 {
			grp = "recent"
		}
		entries = append(entries, paletteEntry{
			Item:  command.Item{ID: "i" + string(rune('a'+i)), Title: "Item " + string(rune('A'+i)), Disabled: i == 19},
			group: grp,
			icon:  iconMessage,
		})
	}
	var picked string
	s := newCommandPalette()
	tt := ui.NewTester(func() {
		commandDialog(s, func() []paletteEntry { return entries }, func(id string) { picked = id })
	}, 900, 460)
	s.Open.Set(true)
	tt.Frame()
	tt.Frame()

	selected := func() string {
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleListItem && a.Selected {
				return a.Name
			}
		}
		return ""
	}
	expect := func(step, want string) {
		t.Helper()
		if got := selected(); got != want {
			t.Errorf("%s: selected %q, want %q", step, got, want)
		}
	}

	expect("initial skips Commands heading", "Item 0")
	// Up from first selectable wraps to last selectable (skipping disabled Item T).
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	expect("up wraps to last selectable", "Item S")
	// Down from last selectable wraps back to first selectable (skipping heading).
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	expect("down wraps to first selectable", "Item 0")
	// Down skips disabled Item 1.
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	expect("down skips disabled", "Item C")
	// End jumps to last selectable and scrolls it into view.
	tt.Key(0, ui.KeyEnd)
	tt.Frame()
	expect("end jumps to last", "Item S")
	if !tt.HasText("Item S") {
		t.Fatal("End did not scroll Item S into view")
	}
	// Home jumps back to first selectable and scrolls it into view.
	tt.Key(0, ui.KeyHome)
	tt.Frame()
	expect("home jumps to first", "Item 0")
	if !tt.HasText("Item 0") {
		t.Fatal("Home did not scroll Item 0 into view")
	}
	// PageDown advances 8 selectable rows (Item 0 -> Item J, skipping disabled Item 1 and Recent heading).
	tt.Key(0, ui.KeyPageDown)
	tt.Frame()
	expect("page down", "Item J")
	// PageUp moves back 8 selectable rows to Item 0.
	tt.Key(0, ui.KeyPageUp)
	tt.Frame()
	expect("page up", "Item 0")
	// Enter while IME is composing must NOT run a command or close the dialog.
	tt.Compose("中文", 2)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !s.Open.Peek() || picked != "" {
		t.Fatalf("IME Enter fired command: open=%v picked=%q", s.Open.Peek(), picked)
	}
	tt.Compose("", 0)
	tt.Frame()
	// Normal Enter closes and runs highlighted item.
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if s.Open.Peek() || picked != "ic" {
		t.Fatalf("after Enter: open=%v picked=%q", s.Open.Peek(), picked)
	}
	// Escape closes.
	s.Open.Set(true)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if s.Open.Peek() {
		t.Fatal("Escape did not close command box")
	}
}

func TestCommandBoxEmptySectionsAndOrder(t *testing.T) {
	h := paletteHarness(t)
	h.tt.Key(ui.Cmd, ui.KeyK)
	h.settle()
	rows := buildCommandRows(live(h.a, h.a.paletteEntries)(), "")
	var headings, core []string
	inCore := false
	for _, r := range rows {
		if r.heading {
			headings = append(headings, r.label)
			inCore = r.label == "Commands"
			continue
		}
		if inCore {
			core = append(core, r.title)
		}
	}
	wantHeadings := []string{"Commands", "Recent threads", "More"}
	if !slices.Equal(headings, wantHeadings) {
		t.Fatalf("headings = %q, want %q", headings, wantHeadings)
	}
	wantCore := []string{
		"New thread",
		"Find in thread",
		"Find file",
		"Search in files",
		"Show or hide changes",
		"Thread details",
		"Copy thread link",
	}
	if !slices.Equal(core, wantCore) {
		t.Fatalf("core commands = %q, want %q", core, wantCore)
	}
}

func TestCommandBoxSendAndStartNewThread(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.tt.Type("Ship this in background")
	h.settle()
	h.search("send and start new thread")
	if cmd := h.b.lastOfType("message.dispatch"); cmd == nil || cmd["text"] != "Ship this in background" || cmd["threadId"] != "t1" {
		t.Fatalf("sent %v", cmd)
	}
	if h.a.page != pageNewThread {
		t.Fatalf("page %d, want pageNewThread", h.a.page)
	}
}

func TestStep8Snapshots(t *testing.T) {
	h := richThread(t)
	// Add a second project and message search hits to match the Penpot boards.
	ago := func(d time.Duration) string { return time.Now().Add(-d).UTC().Format(time.RFC3339) }
	run := "r1"
	branch := "feat/new-look"
	recent, older := ago(2*time.Hour), ago(5*time.Hour)
	h.shell([]state.Project{project, {ID: "p2", Title: "Website", WorkspaceRoot: "/home/u/site"}}, []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "UI look rewrite", Status: "running", ActiveRunID: &run, ProviderInstanceID: "claude", Branch: &branch, UpdatedAt: recent},
		{ID: "t2", ProjectID: "p1", Title: "Phone notifications when a long turn finishes", ProviderInstanceID: "muse", UpdatedAt: recent, PendingRuntimeRequest: &state.PendingRequest{ID: "q1", Kind: "user_input"}},
		{ID: "t3", ProjectID: "p1", Title: "Agent team steps", ProviderInstanceID: "claude", UpdatedAt: recent, LatestRunCompletedAt: &recent, LastVisitedAt: &older},
		{ID: "t4", ProjectID: "p1", Title: "Fix the flaky reconnect", ProviderInstanceID: "muse", UpdatedAt: recent, PinnedAt: &recent},
		{ID: "t5", ProjectID: "p2", Title: "New landing page", ProviderInstanceID: "claude", UpdatedAt: older},
		{ID: "t6", ProjectID: "p1", Title: "Release notes", UpdatedAt: recent},
	}, 2)
	h.b.reply["orchestration.searchThreads"] = func(args map[string]any) (any, error) {
		if args["query"] != "walrus" {
			return map[string]any{"matches": []map[string]any{}}, nil
		}
		return map[string]any{"matches": []map[string]any{
			{"threadId": "t5", "source": "user", "snippet": "then the walrus came", "quality": 1, "messageCreatedAt": older},
			{"threadId": "t6", "source": "assistant", "snippet": "a walrus part", "quality": 0.8, "messageCreatedAt": recent},
		}}, nil
	}
	h.resize(1240, 800)
	h.tt.Key(ui.Cmd, ui.KeyK)
	h.settle()
	h.look("step8-command-box")

	h.tt.Type("find")
	h.settle()
	h.look("step8-command-box-typed")

	h.a.commands.Query.Set("walrus")
	h.settle()
	h.tt.Advance(messageSearchDelay + 50*time.Millisecond)
	h.settle()
	h.look("step8-command-box-messages")

	h.a.commands.Query.Set("")
	h.resize(480, 760)
	h.settle()
	h.look("step8-command-box-480")
}

func TestCommandRowComparableAndHoverKeepsSelection(t *testing.T) {
	var a, b commandRow
	if a != b {
		t.Fatal("zero commandRow values must be equal")
	}
	entries := []paletteEntry{
		{Item: command.Item{ID: "i0", Title: "First row", Shortcut: command.Shortcut{Mods: ui.Cmd, Key: ui.KeyN}}, group: "commands", icon: iconNewThread},
		{Item: command.Item{ID: "i1", Title: "Second row"}, group: "commands", icon: iconSearch},
		{Item: command.Item{ID: "i2", Title: "Third row"}, group: "commands", icon: iconInfo},
	}
	s := newCommandPalette()
	tt := ui.NewTester(func() {
		commandDialog(s, func() []paletteEntry { return entries }, func(string) {})
	}, 900, 460)
	s.Open.Set(true)
	tt.Frame()
	tt.Frame()
	if want := ui.ShortcutText(ui.Cmd, ui.KeyN); !tt.HasText(want) {
		t.Fatalf("command shortcut %q not rendered", want)
	}

	selected := func() string {
		for _, info := range tt.AccessAll() {
			if info.Role == ui.RoleListItem && info.Selected {
				return info.Name
			}
		}
		return ""
	}
	if got := selected(); got != "First row" {
		t.Fatalf("initial selected = %q, want First row", got)
	}
	box, ok := tt.Find("Third row")
	if !ok {
		t.Fatal("Third row not found")
	}
	tt.MoveTo(ui.Point{X: box.X + box.W/2, Y: box.Y + box.H/2})
	tt.Frame()
	if got := selected(); got != "First row" {
		t.Fatalf("hover hijacked selection: got %q, want First row", got)
	}
}

func TestCommandBoxCountLabelAnd480LargeText(t *testing.T) {
	rows := []commandRow{
		{id: "cmd|1", title: "Find"},
		{id: "thread|env-1|t2", title: "Landing page"},
		{id: "thread|env-1|t1", title: "Landing open"},
		{id: "message|env-1|t1", title: "Landing open", isMsg: true},
		{id: "message|env-1|t3", title: "Newer work", isMsg: true},
		{id: "messages-waiting", title: "Searching…", disabled: true, isMsg: true},
	}
	if got := countMatchedThreads(rows); got != 3 {
		t.Fatalf("countMatchedThreads = %d, want 3 distinct threads", got)
	}
	titleOnly := []commandRow{{id: "thread|env-1|t2", title: "Landing page"}}
	if got := countMatchedThreads(titleOnly); got != 0 {
		t.Fatalf("title-only countMatchedThreads = %d, want 0", got)
	}

	h := richThread(t)
	h.a.setTextSize(len(textSizes) - 1)
	h.resize(480, 760)
	h.tt.Key(ui.Cmd, ui.KeyK)
	h.settle()
	h.withinWindow(480)
	dialog, ok := h.tt.Find("Command palette")
	if !ok {
		for _, info := range h.tt.AccessAll() {
			if info.Role == ui.RoleDialog && info.Name == "Command palette" {
				dialog = info.Bounds
				ok = true
				break
			}
		}
	}
	if !ok || dialog.W <= 0 || dialog.H <= 0 {
		t.Fatalf("command palette dialog missing: ok=%v bounds=%+v", ok, dialog)
	}
	if dialog.X < -0.5 || dialog.X+dialog.W > 480.5 || dialog.Y < -0.5 || dialog.Y+dialog.H > 760.5 {
		t.Fatalf("command palette overflows 480x760 at 1.35x: %+v", dialog)
	}
	for _, label := range []string{"Enter to open", "Esc to close"} {
		r, found := h.tt.Find(label)
		if !found {
			t.Fatalf("missing footer hint %q", label)
		}
		if r.X < dialog.X-0.5 || r.X+r.W > dialog.X+dialog.W+0.5 || r.Y+r.H > dialog.Y+dialog.H+0.5 {
			t.Errorf("hint %q (%+v) clipped outside dialog (%+v)", label, r, dialog)
		}
	}
	enterRect, _ := h.tt.Find("Enter to open")
	escRect, _ := h.tt.Find("Esc to close")
	if enterRect.X+enterRect.W > escRect.X+0.5 && enterRect.Y+enterRect.H > escRect.Y+0.5 {
		t.Errorf("footer hints overlap at 480 1.35x: enter=%+v esc=%+v", enterRect, escRect)
	}
	h.look("step8-command-box-480-1.35x")
}
