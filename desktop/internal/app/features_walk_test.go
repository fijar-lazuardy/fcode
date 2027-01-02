package app

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// This file drives the app and notes what its menus and main screens offer:
// "menu-item <menu>: <item>" and "button <screen>: <name>". It uses only what
// the app had before the redesign, so that it records the list there:
//
//	RECORD_FEATURES=out.txt go test ./internal/app -run TestRecordFeatures

type walk struct {
	t     *testing.T
	width float32 // of the window; below foldBelow the sidebar is folded
	found map[string]bool
	lines []string // in the order found
	named map[string]bool
}

func (w *walk) add(line string) {
	if !w.found[line] {
		w.found[line] = true
		w.lines = append(w.lines, line)
	}
}

// snoozeWhen is the time a snooze choice names, which the clock decides.
var snoozeWhen = regexp.MustCompile(`, [^›]*$`)

func (w *walk) item(menu, path string) {
	if strings.Contains(menu+": "+path, "Snooze") {
		path = snoozeWhen.ReplaceAllString(path, "")
	}
	w.add("menu-item " + menu + ": " + path)
}

// drawnItems are the items of the menus drawn in the window.
func drawnItems(h *harness) []string {
	var out []string
	for _, a := range h.tt.AccessAll() {
		switch a.Role {
		case ui.RoleMenuItem, ui.RoleMenuItemCheckBox, ui.RoleMenuItemRadio:
			out = append(out, a.Name)
		}
	}
	return out
}

// menu notes the items of the menu that shows, submenus included, and closes it.
func (w *walk) menu(h *harness, name string) {
	h.t.Helper()
	h.settle()
	if m := h.tt.SystemMenu(); m != nil {
		for _, it := range m.Items {
			if it.Label == "" {
				continue
			}
			w.item(name, it.Label)
			if it.Submenu != nil {
				for _, sub := range it.Submenu.Items {
					if sub.Label != "" {
						w.item(name, it.Label+" › "+sub.Label)
					}
				}
			}
		}
		h.tt.CloseMenu()
		h.settle()
		return
	}
	items := drawnItems(h)
	if len(items) == 0 {
		h.t.Fatalf("menu %s did not open: %q", name, h.tt.Texts())
	}
	for _, it := range items {
		w.item(name, it)
	}
	for _, it := range items {
		if err := h.tt.Hover(it); err != nil {
			continue
		}
		h.tt.Advance(time.Second)
		for _, sub := range drawnItems(h) {
			if !slices.Contains(items, sub) {
				w.item(name, it+" › "+sub)
			}
		}
	}
	// No more than closes it: Escape clears a selection of threads too.
	for i := 0; i < 3 && len(drawnItems(h)) > 0; i++ {
		h.keys(0, ui.KeyEscape)
	}
	if left := drawnItems(h); len(left) > 0 {
		h.t.Fatalf("menu %s stays open: %q", name, left)
	}
}

func (w *walk) rightClick(h *harness, on, name string) {
	h.t.Helper()
	if err := h.tt.RightClick(on); err != nil {
		h.t.Fatalf("right-click %q: %v; texts %q", on, err, h.tt.Texts())
	}
	w.menu(h, name)
}

// rightClickOn opens the menu of the element with a role, where a text of the
// same name comes first.
func (w *walk) rightClickOn(h *harness, role ui.AccessRole, on, name string) {
	h.t.Helper()
	at, ok := h.tt.AccessByRole(role, on)
	if !ok {
		h.t.Fatalf("no %q; texts %q", on, h.tt.Texts())
	}
	h.tt.RightClickAt(ui.Point{X: at.Bounds.X + at.Bounds.W/2, Y: at.Bounds.Y + at.Bounds.H/2})
	w.menu(h, name)
}

func (w *walk) press(h *harness, on, name string) {
	h.t.Helper()
	h.press(on)
	w.menu(h, name)
}

// controls notes the controls a screen has. One that an earlier screen has
// too, such as a sidebar row, is recorded once only.
func (w *walk) controls(h *harness, screen string) {
	h.t.Helper()
	h.settle()
	for _, a := range h.tt.AccessAll() {
		switch a.Role {
		case ui.RoleButton, ui.RoleMenuButton, ui.RoleTab, ui.RoleSwitch, ui.RoleCheckBox, ui.RoleRadio,
			ui.RoleComboBox, ui.RoleSlider, ui.RoleTextField, ui.RoleLink:
		default:
			continue
		}
		name := strings.Join(strings.Fields(a.Name), " ")
		// The licenses list what the module depends on, which changes with it.
		if name == "" || strings.Contains(name, "github.com/") {
			continue
		}
		w.found["button "+screen+": "+name] = true
		if !w.named[name] {
			w.named[name] = true
			w.lines = append(w.lines, "button "+screen+": "+name)
		}
	}
}

// foldedSidebar notes what the folded sidebar has, as controls of the screen
// it stands beside when there is room.
func (w *walk) foldedSidebar(h *harness, screen string) {
	h.t.Helper()
	if !h.a.folded() {
		return
	}
	h.openSidebar()
	w.controls(h, screen)
	h.keys(0, ui.KeyEscape)
}

// tab opens a tab of the right panel.
func (w *walk) tab(h *harness, name string) {
	h.t.Helper()
	at, ok := h.tt.AccessByRole(ui.RoleTab, name)
	if !ok {
		h.t.Fatalf("no tab %q", name)
	}
	h.tt.ClickAt(ui.Point{X: at.Bounds.X + at.Bounds.W/2, Y: at.Bounds.Y + at.Bounds.H/2})
	h.settle()
}

// anyCase is the name on screen that differs from name in case at most, as the
// status words of a step did before.
func anyCase(h *harness, name string) string {
	for _, a := range h.tt.AccessAll() {
		if strings.EqualFold(a.Name, name) {
			return a.Name
		}
	}
	return name
}

func walkThreads() []state.ThreadSummary {
	ago := func(d time.Duration) string { return time.Now().Add(-d).UTC().Format(time.RFC3339) }
	recent, older, run, branch := ago(time.Hour), ago(50*time.Hour), "r1", "feat/x"
	row := func(id, title string) state.ThreadSummary {
		return state.ThreadSummary{ID: id, ProjectID: "p1", Title: title, UpdatedAt: recent, ProviderInstanceID: "claude"}
	}
	t := []state.ThreadSummary{
		row("t1", "Alpha"), row("t2", "Delta"), row("t3", "Epsilon"), row("t4", "Zeta"),
		row("t5", "Eta"), row("t6", "Theta"), row("t7", "Iota"), row("t8", "Kappa"),
	}
	t[0].Status, t[0].ActiveRunID, t[0].Branch = "running", &run, &branch
	t[1].PinnedAt = &older
	t[2].SettledAt = &older
	t[2].Status, t[2].LatestRunCompletedAt, t[2].LastVisitedAt = "completed", &older, &recent
	t[3].SnoozedUntil = ptr("2099-01-01T00:00:00Z")
	t[4].ArchivedAt = &older
	t[5].Group = billing
	t[6].PinnedAt = &recent
	t[7].Status, t[7].LatestRunCompletedAt, t[7].LastVisitedAt = "completed", &recent, &older
	t[7].BranchPullRequest = &state.LinkedPR{Repository: "acme/app", Number: 9, URL: "https://x/9"}
	return t
}

const walkSettings = `{"type":"snapshot","config":{"providers":[{"instanceId":"claude","driver":"claudeAgent","displayName":"Claude","enabled":true,"status":"ready",
	"models":[{"slug":"sonnet","name":"Sonnet"},{"slug":"opus","name":"Opus"}]}],
	"settings":{"snoozePresets":[{"kind":"after","minutes":60},{"kind":"after","minutes":2880}],
		"defaultProjectScripts":[{"id":"test","name":"Test","command":"go test ./...","icon":"test","runOnWorktreeCreate":false}]},
	"environment":{"capabilities":{"threadGroups":true,"sideChats":true}}}}`

// walkSidebar is a sidebar with a thread of every kind.
func walkSidebar(t *testing.T, width float32) *harness {
	h := newHarness(t, true, nil)
	h.config(json.RawMessage(walkSettings))
	threads := walkThreads()
	h.resize(width, 1400)
	h.shell([]state.Project{project, {ID: "p2", Title: "Website", WorkspaceRoot: "/home/u/site"}}, threads, 1)
	return h
}

func walkMenus(w *walk) {
	t := w.t
	h := walkSidebar(t, w.width)
	h.openSidebar()
	w.rightClick(h, "Alpha", "thread")
	w.rightClick(h, "Delta", "pinned thread")
	w.rightClick(h, "Theta", "grouped thread")
	h.click("Settled")
	w.rightClick(h, "Epsilon", "settled thread")
	w.rightClick(h, "Zeta", "snoozed thread")
	w.press(h, "Filter threads", "filter") // offers the archived threads
	h.a.showArchived = true
	h.settle()
	w.rightClick(h, "Eta", "archived thread")
	w.rightClickOn(h, ui.RoleButton, "App", "project")
	w.rightClick(h, "Kappa", "thread with a pull request")
	w.rightClick(h, "Group Billing", "group")
	// The eighteen colours are too many for a menu; a dialog holds them.
	h.menu("Group Billing", "Color…")
	w.controls(h, "group dialog")
	h.keys(0, ui.KeyEscape)
	h.settle()
	w.press(h, "Filter threads", "filter")

	clickWith(h, ui.Cmd, "Alpha")
	clickWith(h, ui.Cmd, "Delta")
	clickWith(h, ui.Cmd, "Epsilon")
	clickWith(h, ui.Cmd, "Zeta")
	clickWith(h, ui.Cmd, "Eta")
	clickWith(h, ui.Cmd, "Kappa")
	w.controls(h, "selection bar")
	w.press(h, "Actions", "selection")
	w.rightClick(h, "Alpha", "selected row")
	h.keys(0, ui.KeyEscape)

	// The send button, and the header of an open thread.
	h.openSidebar()
	h.click("Alpha")
	h.thread("t1", threadSnap{})
	h.a.draft(h.a.draftKey(h.a.env(envID))).Set("Ship it")
	h.settle()
	w.rightClick(h, "Send", "send")
	w.press(h, "Thread actions", "header")
	w.press(h, "Run a script", "script")
	h.openSidebar()
	h.click("New thread")
	w.press(h, "Add", "plus")
	h.a.draft(h.a.draftKey(h.a.env(envID))).Set("Ship it")
	h.settle()
	w.rightClick(h, "Send", "send in a new thread")

	h = projectHarness(t, "", "")
	h.click("Fix the bug")
	h.thread("t1", threadSnap{})
	w.press(h, "Run a script", "script of a project without any")

	h = scriptsHarness(t, nil)
	w.press(h, "Run a script", "script")
	h = commitThread(t, map[string]any{"isRepo": true, "refName": "feature", "hasWorkingTreeChanges": true, "hasUpstream": true,
		"aheadCount": 1, "sourceControlProvider": map[string]any{"kind": "github"},
		"workingTree": map[string]any{"insertions": 1, "deletions": 0, "files": []any{map[string]any{"path": "a.go", "insertions": 1, "deletions": 0}}}})
	w.press(h, "More commit actions", "commit")
	// With nothing left to commit or push, the pull request is in the header.
	h = openThread(t, threadSnap{})
	h.config(json.RawMessage(walkSettings))
	h.b.reply["vcs.refreshStatus"] = commitStatus(map[string]any{"aheadOfDefaultCount": 1})
	h.a.loadGitStatus(h.a.env(envID), project.WorkspaceRoot)
	h.settle()
	w.press(h, "Thread actions", "header of a pushed branch")

	h = projectHarness(t, ownScripts, "")
	w.press(h, "More for Dev", "project script")

	h = imageHarness(t, plotPNG(1600, 900))
	h.thread("t1", threadSnap{items: replyItems("![The plot](/w/out/my%20plot.png)")})
	h.settle()
	w.rightClick(h, "Open The plot", "image")
	h.click("Open The plot")
	h.tt.RightClickAt(ui.Point{X: h.width / 2, Y: h.height / 2})
	w.menu(h, "image viewer")
	h = openThread(t, threadSnap{})
	h.thread("t1", threadSnap{items: replyItems(fencedDiagram(sampleDiagram(t, "flowchart")))})
	h.settle()
	w.rightClick(h, "Open diagram", "diagram")

	h, _ = openFiles(t, map[string][]byte{"plot.png": plotPNG(40, 30)}, "plot.png")
	w.rightClick(h, "Preview of plot.png", "file preview")
	h, _ = openFiles(t, map[string][]byte{"plot.ipynb": sampleNotebook()}, "plot.ipynb")
	h.click("plot.ipynb")
	w.rightClickOn(h, ui.RoleImage, "Output image", "notebook output")
	h, _ = openFiles(t, map[string][]byte{"arch.mmd": []byte(sampleDiagram(t, "flowchart"))}, "arch.mmd")
	w.rightClick(h, "Open arch.mmd", "diagram file")

	progress := jsonMap{"steps": everyState, "rounds": nil}
	h = openLead(t, &progress, teamSnap())
	w.press(h, anyCase(h, "Review: To do"), "team step")
	w.press(h, anyCase(h, "Planning: Skipped"), "skipped team step")
}

func walkScreens(w *walk) {
	t := w.t
	h := repoThread(t)
	h.resize(w.width, 1400)
	w.controls(h, "thread")
	w.foldedSidebar(h, "thread")
	h.click("Show changes panel")
	for _, name := range panelTabNames {
		w.tab(h, name)
		w.controls(h, "panel "+name)
	}

	h = walkSidebar(t, w.width)
	h.openSidebar()
	w.controls(h, "sidebar")
	h.click("Alpha")
	h.thread("t1", threadSnap{runs: running})
	w.controls(h, "running thread")
	h.openSidebar()
	h.b.reply["vcs.refreshStatus"] = func(map[string]any) (any, error) {
		return map[string]any{"isRepo": true, "refName": "main", "hasWorkingTreeChanges": false}, nil
	}
	h.b.reply["vcs.listRefs"] = func(map[string]any) (any, error) {
		return map[string]any{"isRepo": true, "refs": []any{map[string]any{"name": "main", "current": true, "isDefault": true}}, "nextCursor": nil}, nil
	}
	h.click("New thread")
	w.controls(h, "new thread")
	h.click("Project folder")
	w.controls(h, "new thread folder menu")
	h.keys(0, ui.KeyEscape)
	h.openSidebar()
	h.click("Usage")
	w.controls(h, "usage")
	h.keys(0, ui.KeyEscape)
	if h.a.page != pageUsage {
		w.found["key usage: Escape"] = true
	}
	h.openSettings()
	w.foldedSidebar(h, "settings "+settingsGroups[0].pages[0].title)
	for _, group := range settingsGroups {
		for _, page := range group.pages {
			h.openSidebar()
			h.click(page.title)
			w.controls(h, "settings "+page.title)
			if page.title == shortcutsPage {
				was := h.stale
				h.stale = true
				h.click("Command palette")
				w.controls(h, "settings "+page.title)
				h.keys(0, ui.KeyEscape)
				h.stale = was
			}
		}
	}
}

// walkFeatures is everything the menus and the main screens offer.
func walkFeatures(t *testing.T, width float32) *walk {
	t.Helper()
	w := &walk{t: t, width: width, found: map[string]bool{}, named: map[string]bool{}}
	// The screens come first, so that a control is recorded where it is usually seen.
	walkScreens(w)
	walkMenus(w)
	return w
}

func TestRecordFeatures(t *testing.T) {
	path := os.Getenv("RECORD_FEATURES")
	if path == "" {
		return // TestFeaturesAreReachable walks the app against the record
	}
	w := walkFeatures(t, 1100)
	slices.Sort(w.lines)
	if err := os.WriteFile(path, []byte(fmt.Sprintln(strings.Join(w.lines, "\n"))), 0o644); err != nil {
		t.Fatal(err)
	}
}
