package app

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// featureRenames lists features that were renamed or moved on purpose after the
// list in testdata/features.txt was recorded: old line -> current line. Nothing
// else may make a missing feature pass, so a lost feature fails the test.
var featureRenames = map[string]string{
	// The archived threads are turned on and off in the filter menu.
	"button sidebar: Show archived":       "menu-item filter: Show archived",
	"button selection bar: Hide archived": "menu-item filter: Hide archived",
	// Step 9: Font size and Thread size are sliders again, matching features.txt.
	// Page renames and askDelete dialogs from the 19 Settings boards.
	"page Keybindings":                                                  "page Keyboard shortcuts",
	"page Source control & issues":                                      "page Source control and issues",
	"palette settings|Keybindings":                                      "palette settings|Keyboard shortcuts",
	"palette settings|Source control & issues":                          "palette settings|Source control and issues",
	"button settings Appearance: Keybindings":                           "button settings Appearance: Keyboard shortcuts",
	"button settings Appearance: Source control & issues":               "button settings Appearance: Source control and issues",
	"button settings Keybindings: Actual size":                          "button settings Keyboard shortcuts: Actual size",
	"button settings Keybindings: Archive or unarchive thread":          "button settings Keyboard shortcuts: Archive or unarchive thread",
	"button settings Keybindings: Clear":                                "button settings Keyboard shortcuts: Clear",
	"button settings Keybindings: Command palette":                      "button settings Keyboard shortcuts: Command palette",
	"button settings Keybindings: Copy link to thread":                  "button settings Keyboard shortcuts: Copy link to thread",
	"button settings Keybindings: Find file":                            "button settings Keyboard shortcuts: Find file",
	"button settings Keybindings: Find in thread":                       "button settings Keyboard shortcuts: Find in thread",
	"button settings Keybindings: Go back":                              "button settings Keyboard shortcuts: Go back",
	"button settings Keybindings: Go forward":                           "button settings Keyboard shortcuts: Go forward",
	"button settings Keybindings: Go to the message box":                "button settings Keyboard shortcuts: Go to the message box",
	"button settings Keybindings: Next thread":                          "button settings Keyboard shortcuts: Next thread",
	"button settings Keybindings: Next thread that needs you":           "button settings Keyboard shortcuts: Next thread that needs you",
	"button settings Keybindings: Pin or unpin thread":                  "button settings Keyboard shortcuts: Pin or unpin thread",
	"button settings Keybindings: Previous thread":                      "button settings Keyboard shortcuts: Previous thread",
	"button settings Keybindings: Rename thread":                        "button settings Keyboard shortcuts: Rename thread",
	"button settings Keybindings: Search in files":                      "button settings Keyboard shortcuts: Search in files",
	"button settings Keybindings: Select threads":                       "button settings Keyboard shortcuts: Select threads",
	"button settings Keybindings: Show or hide changes":                 "button settings Keyboard shortcuts: Show or hide changes",
	"button settings Keybindings: Stash the message, or bring one back": "button settings Keyboard shortcuts: Stash the message, or bring one back",
	"button settings Keybindings: Stop the running turn":                "button settings Keyboard shortcuts: Stop the running turn",
	"button settings Keybindings: Zoom in":                              "button settings Keyboard shortcuts: Zoom in",
	"button settings Keybindings: Zoom out":                             "button settings Keyboard shortcuts: Zoom out",
	"button-label settings.go: Keep it":                                 "button-label surfaces.go: Cancel",
	"button-label toolsettings.go: Keep it":                             "button-label surfaces.go: Cancel",
	"button-label shortcutkeys.go: Keep mine":                           "button-label surfaces.go: Cancel",
	"button-label toolsettings.go: Edit":                                "button-label toolsettings.go: Edit ",
	"button-label toolsettings.go: Remove":                              "button-label toolsettings.go: Remove ",
	"row Provider CLIs":                                                 "row Provider programs",
	"row Issue trackers":                                                "row Source control and issues",
	"row Projects":                                                      "row The ",
	// Menu labels are in sentence case, and a group's colours are in a dialog.
	"menu Mark %s as Read":                                                  "menu Mark %s as read",
	"menu Mark %s as Unread":                                                "menu Mark %s as unread",
	"menu Regenerate Title":                                                 "menu Regenerate title",
	"menu New Group…":                                                       "menu New group…",
	"menu Remove from Group":                                                "menu Remove from group",
	"menu Move Up":                                                          "menu Move up",
	"menu Move Down":                                                        "menu Move down",
	"menu Mark as Unread":                                                   "menu Mark as unread",
	"menu Start Side Chat":                                                  "menu Start side chat",
	"menu Copy PR Link":                                                     "menu Copy PR link",
	"menu Copy Thread Link":                                                 "menu Copy thread link",
	"menu New Thread":                                                       "menu New thread",
	"menu Project Settings…":                                                "menu Project settings…",
	"menu Sort Projects By":                                                 "menu Sort projects by",
	"menu Latest Activity":                                                  "menu Latest activity",
	"menu Manual Order":                                                     "menu Manual order",
	"menu All Threads":                                                      "menu All threads",
	"menu No Scripts in This Project":                                       "menu No scripts in this project",
	"menu Show Output":                                                      "menu Show output",
	"menu Edit Scripts…":                                                    "menu Edit scripts…",
	"menu Send and Start New Thread":                                        "menu Send and start new thread",
	"menu Start in Background":                                              "menu Start in background",
	"menu Copy Image":                                                       "menu Copy image",
	"menu Save Image…":                                                      "menu Save image…",
	"menu Rename Group…":                                                    "menu Rename group…",
	"menu Color":                                                            "menu Color…",
	"menu Ungroup All":                                                      "menu Ungroup all",
	"menu Pick a Time…":                                                     "menu Pick a time…",
	"menu-item archived thread: Copy Thread Link":                           "menu-item archived thread: Copy thread link",
	"menu-item archived thread: Group › New Group…":                         "menu-item archived thread: Group › New group…",
	"menu-item archived thread: Mark as Unread":                             "menu-item archived thread: Mark as unread",
	"menu-item archived thread: Regenerate Title":                           "menu-item archived thread: Regenerate title",
	"menu-item archived thread: Snooze › Pick a Time…":                      "menu-item archived thread: Snooze › Pick a time…",
	"menu-item diagram file: Copy Image":                                    "menu-item diagram file: Copy image",
	"menu-item diagram file: Save Image…":                                   "menu-item diagram file: Save image…",
	"menu-item diagram: Copy Image":                                         "menu-item diagram: Copy image",
	"menu-item diagram: Save Image…":                                        "menu-item diagram: Save image…",
	"menu-item file preview: Copy Image":                                    "menu-item file preview: Copy image",
	"menu-item file preview: Save Image…":                                   "menu-item file preview: Save image…",
	"menu-item filter: All Threads":                                         "menu-item filter: All threads",
	"menu-item group: Color":                                                "menu-item group: Color…",
	"menu-item group: Color › Amber":                                        "button group dialog: Color amber",
	"menu-item group: Color › Blue":                                         "button group dialog: Color blue",
	"menu-item group: Color › Cyan":                                         "button group dialog: Color cyan",
	"menu-item group: Color › Emerald":                                      "button group dialog: Color emerald",
	"menu-item group: Color › Fuchsia":                                      "button group dialog: Color fuchsia",
	"menu-item group: Color › Gray":                                         "button group dialog: Color gray",
	"menu-item group: Color › Green":                                        "button group dialog: Color green",
	"menu-item group: Color › Indigo":                                       "button group dialog: Color indigo",
	"menu-item group: Color › Lime":                                         "button group dialog: Color lime",
	"menu-item group: Color › Orange":                                       "button group dialog: Color orange",
	"menu-item group: Color › Pink":                                         "button group dialog: Color pink",
	"menu-item group: Color › Purple":                                       "button group dialog: Color purple",
	"menu-item group: Color › Red":                                          "button group dialog: Color red",
	"menu-item group: Color › Rose":                                         "button group dialog: Color rose",
	"menu-item group: Color › Sky":                                          "button group dialog: Color sky",
	"menu-item group: Color › Teal":                                         "button group dialog: Color teal",
	"menu-item group: Color › Violet":                                       "button group dialog: Color violet",
	"menu-item group: Color › Yellow":                                       "button group dialog: Color yellow",
	"menu-item group: Rename Group…":                                        "menu-item group: Rename group…",
	"menu-item group: Ungroup All":                                          "menu-item group: Ungroup all",
	"menu-item grouped thread: Copy Thread Link":                            "menu-item grouped thread: Copy thread link",
	"menu-item grouped thread: Group › New Group…":                          "menu-item grouped thread: Group › New group…",
	"menu-item grouped thread: Group › Remove from Group":                   "menu-item grouped thread: Group › Remove from group",
	"menu-item grouped thread: Mark as Unread":                              "menu-item grouped thread: Mark as unread",
	"menu-item grouped thread: Regenerate Title":                            "menu-item grouped thread: Regenerate title",
	"menu-item grouped thread: Snooze › Pick a Time…":                       "menu-item grouped thread: Snooze › Pick a time…",
	"menu-item grouped thread: Start Side Chat":                             "menu-item grouped thread: Start side chat",
	"menu-item header of a pushed branch: Copy Thread Link":                 "menu-item header of a pushed branch: Copy thread link",
	"menu-item header of a pushed branch: Group › New Group…":               "menu-item header of a pushed branch: Group › New group…",
	"menu-item header of a pushed branch: Mark as Unread":                   "menu-item header of a pushed branch: Mark as unread",
	"menu-item header of a pushed branch: Regenerate Title":                 "menu-item header of a pushed branch: Regenerate title",
	"menu-item header of a pushed branch: Snooze › Pick a Time…":            "menu-item header of a pushed branch: Snooze › Pick a time…",
	"menu-item header of a pushed branch: Start Side Chat":                  "menu-item header of a pushed branch: Start side chat",
	"menu-item header: Copy Thread Link":                                    "menu-item header: Copy thread link",
	"menu-item header: Group › New Group…":                                  "menu-item header: Group › New group…",
	"menu-item header: Mark as Unread":                                      "menu-item header: Mark as unread",
	"menu-item header: Regenerate Title":                                    "menu-item header: Regenerate title",
	"menu-item header: Snooze › Pick a Time…":                               "menu-item header: Snooze › Pick a time…",
	"menu-item header: Start Side Chat":                                     "menu-item header: Start side chat",
	"menu-item image viewer: Copy Image":                                    "menu-item image viewer: Copy image",
	"menu-item image viewer: Save Image…":                                   "menu-item image viewer: Save image…",
	"menu-item image: Copy Image":                                           "menu-item image: Copy image",
	"menu-item image: Save Image…":                                          "menu-item image: Save image…",
	"menu-item notebook output: Copy Image":                                 "menu-item notebook output: Copy image",
	"menu-item notebook output: Save Image…":                                "menu-item notebook output: Save image…",
	"menu-item pinned thread: Copy Thread Link":                             "menu-item pinned thread: Copy thread link",
	"menu-item pinned thread: Group › New Group…":                           "menu-item pinned thread: Group › New group…",
	"menu-item pinned thread: Mark as Unread":                               "menu-item pinned thread: Mark as unread",
	"menu-item pinned thread: Move Down":                                    "menu-item pinned thread: Move down",
	"menu-item pinned thread: Move Up":                                      "menu-item pinned thread: Move up",
	"menu-item pinned thread: Regenerate Title":                             "menu-item pinned thread: Regenerate title",
	"menu-item pinned thread: Snooze › Pick a Time…":                        "menu-item pinned thread: Snooze › Pick a time…",
	"menu-item pinned thread: Start Side Chat":                              "menu-item pinned thread: Start side chat",
	"menu-item project script: Move Down":                                   "menu-item project script: Move down",
	"menu-item project script: Move Up":                                     "menu-item project script: Move up",
	"menu-item project: Move Down":                                          "menu-item project: Move down",
	"menu-item project: Move Up":                                            "menu-item project: Move up",
	"menu-item project: New Thread":                                         "menu-item project: New thread",
	"menu-item project: Project Settings…":                                  "menu-item project: Project settings…",
	"menu-item project: Sort Projects By":                                   "menu-item project: Sort projects by",
	"menu-item project: Sort Projects By › Latest Activity":                 "menu-item project: Sort projects by › Latest activity",
	"menu-item project: Sort Projects By › Manual Order":                    "menu-item project: Sort projects by › Manual order",
	"menu-item project: Sort Projects By › Name":                            "menu-item project: Sort projects by › Name",
	"menu-item script of a project without any: Edit Scripts…":              "menu-item script of a project without any: Edit scripts…",
	"menu-item script of a project without any: No Scripts in This Project": "menu-item script of a project without any: No scripts in this project",
	"menu-item script of a project without any: Show Output":                "menu-item script of a project without any: Show output",
	"menu-item script: Edit Scripts…":                                       "menu-item script: Edit scripts…",
	"menu-item script: Show Output":                                         "menu-item script: Show output",
	"menu-item selected row: Archive 5 Threads":                             "menu-item selected row: Archive 5 threads",
	"menu-item selected row: Delete 6 Threads…":                             "menu-item selected row: Delete 6 threads…",
	"menu-item selected row: Group › New Group…":                            "menu-item selected row: Group › New group…",
	"menu-item selected row: Mark 1 Thread as Read":                         "menu-item selected row: Mark 1 thread as read",
	"menu-item selected row: Mark 1 Thread as Unread":                       "menu-item selected row: Mark 1 thread as unread",
	"menu-item selected row: Pin 5 Threads":                                 "menu-item selected row: Pin 5 threads",
	"menu-item selected row: Reopen 1 Thread":                               "menu-item selected row: Reopen 1 thread",
	"menu-item selected row: Settle 5 Threads":                              "menu-item selected row: Settle 5 threads",
	"menu-item selected row: Snooze 5 Threads":                              "menu-item selected row: Snooze 5 threads",
	"menu-item selected row: Snooze 5 Threads › In 1 hour":                  "menu-item selected row: Snooze 5 threads › In 1 hour",
	"menu-item selected row: Snooze 5 Threads › In 2 days":                  "menu-item selected row: Snooze 5 threads › In 2 days",
	"menu-item selected row: Snooze 5 Threads › Pick a Time…":               "menu-item selected row: Snooze 5 threads › Pick a time…",
	"menu-item selected row: Unarchive 1 Thread":                            "menu-item selected row: Unarchive 1 thread",
	"menu-item selected row: Unpin 1 Thread":                                "menu-item selected row: Unpin 1 thread",
	"menu-item selected row: Unsnooze 1 Thread":                             "menu-item selected row: Unsnooze 1 thread",
	"menu-item selection: Archive 5 Threads":                                "menu-item selection: Archive 5 threads",
	"menu-item selection: Delete 6 Threads…":                                "menu-item selection: Delete 6 threads…",
	"menu-item selection: Group › New Group…":                               "menu-item selection: Group › New group…",
	"menu-item selection: Mark 1 Thread as Read":                            "menu-item selection: Mark 1 thread as read",
	"menu-item selection: Mark 1 Thread as Unread":                          "menu-item selection: Mark 1 thread as unread",
	"menu-item selection: Pin 5 Threads":                                    "menu-item selection: Pin 5 threads",
	"menu-item selection: Reopen 1 Thread":                                  "menu-item selection: Reopen 1 thread",
	"menu-item selection: Settle 5 Threads":                                 "menu-item selection: Settle 5 threads",
	"menu-item selection: Snooze 5 Threads":                                 "menu-item selection: Snooze 5 threads",
	"menu-item selection: Snooze 5 Threads › In 1 hour":                     "menu-item selection: Snooze 5 threads › In 1 hour",
	"menu-item selection: Snooze 5 Threads › In 2 days":                     "menu-item selection: Snooze 5 threads › In 2 days",
	"menu-item selection: Snooze 5 Threads › Pick a Time…":                  "menu-item selection: Snooze 5 threads › Pick a time…",
	"menu-item selection: Unarchive 1 Thread":                               "menu-item selection: Unarchive 1 thread",
	"menu-item selection: Unpin 1 Thread":                                   "menu-item selection: Unpin 1 thread",
	"menu-item selection: Unsnooze 1 Thread":                                "menu-item selection: Unsnooze 1 thread",
	"menu-item send in a new thread: Start in Background":                   "menu-item send in a new thread: Start in background",
	"menu-item send: Send and Start New Thread":                             "menu-item send: Send and start new thread",
	"menu-item settled thread: Copy Thread Link":                            "menu-item settled thread: Copy thread link",
	"menu-item settled thread: Group › New Group…":                          "menu-item settled thread: Group › New group…",
	"menu-item settled thread: Mark as Unread":                              "menu-item settled thread: Mark as unread",
	"menu-item settled thread: Regenerate Title":                            "menu-item settled thread: Regenerate title",
	"menu-item settled thread: Snooze › Pick a Time…":                       "menu-item settled thread: Snooze › Pick a time…",
	"menu-item settled thread: Start Side Chat":                             "menu-item settled thread: Start side chat",
	"menu-item snoozed thread: Copy Thread Link":                            "menu-item snoozed thread: Copy thread link",
	"menu-item snoozed thread: Group › New Group…":                          "menu-item snoozed thread: Group › New group…",
	"menu-item snoozed thread: Mark as Unread":                              "menu-item snoozed thread: Mark as unread",
	"menu-item snoozed thread: Regenerate Title":                            "menu-item snoozed thread: Regenerate title",
	"menu-item snoozed thread: Start Side Chat":                             "menu-item snoozed thread: Start side chat",
	"menu-item thread with a pull request: Copy PR Link":                    "menu-item thread with a pull request: Copy PR link",
	"menu-item thread with a pull request: Group › New Group…":              "menu-item thread with a pull request: Group › New group…",
	"menu-item thread with a pull request: Mark as Unread":                  "menu-item thread with a pull request: Mark as unread",
	"menu-item thread with a pull request: Regenerate Title":                "menu-item thread with a pull request: Regenerate title",
	"menu-item thread with a pull request: Snooze › Pick a Time…":           "menu-item thread with a pull request: Snooze › Pick a time…",
	"menu-item thread with a pull request: Start Side Chat":                 "menu-item thread with a pull request: Start side chat",
	"menu-item thread: Copy Thread Link":                                    "menu-item thread: Copy thread link",
	"menu-item thread: Group › New Group…":                                  "menu-item thread: Group › New group…",
	"menu-item thread: Mark as Unread":                                      "menu-item thread: Mark as unread",
	"menu-item thread: Regenerate Title":                                    "menu-item thread: Regenerate title",
	"menu-item thread: Snooze › Pick a Time…":                               "menu-item thread: Snooze › Pick a time…",
	"menu-item thread: Start Side Chat":                                     "menu-item thread: Start side chat",
	// Buttons that ask first end in "…".
	"button settings Keybindings: Reset all":  "button settings Keyboard shortcuts: Reset all…",
	"button settings Servers: Remove":         "button settings Servers: Remove…",
	"button-label settings.go: Remove":        "button-label settings.go: Remove…",
	"button-label shortcutkeys.go: Reset all": "button-label shortcutkeys.go: Reset all…",
	"button-label providerextras.go: Clear":   "button-label providerextras.go: Clear…",
	// Deleting these asks in a dialog, which has one Cancel.
	"button-label scheduledtasks.go: Keep it":  "button-label surfaces.go: Cancel",
	"button-label teams.go: Keep it":           "button-label surfaces.go: Cancel",
	"button-label projectsettings.go: Keep it": "button-label surfaces.go: Cancel",
	// Step 7: composer controls moved into the + menu, and question card buttons renamed.
	"button new thread: Turn plan mode on":              "menu-item plus: Plan mode",
	"button thread: Attach files":                       "menu-item plus: Attach file",
	"button thread: Toggle Markdown preview":            "menu-item plus: Preview",
	"button-label composer.go: Attach files":            "button-label composer.go: Attach file",
	"button-label composer.go: Toggle Markdown preview": "button-label composer.go: Preview",
	"button-label turncontrol.go: Submit":               "button-label turncontrol.go: Answer",
	// Step 9b: Connect, Same as server dropdowns, and Remove… button labels.
	"button-label pair.go: Pair":                       "button-label pair.go: Connect",
	"button-label projectoverrides.go: Follow server":  "button-label projectoverrides.go: Same as server",
	"button-label projectsettings.go: Remove project…": "button-label projectsettings.go: Remove…",
	"button-label teampicker.go: Follow server":        "button-label teampicker.go: Same as server",
	"button usage: Close usage":                        "key usage: Escape",
	// Step 10: Files search switched from dropdown to joined buttons.
	"button panel Files: Search by: Names": "button panel Files: File names",
	// Phase B: New thread folder choice moved into the "where it runs" strip's Folder menu.
	"button new thread: New worktree": "button new thread folder menu: New worktree",
}

type featureList map[string][]string

func readFeatures(t *testing.T) featureList {
	t.Helper()
	raw, err := os.ReadFile("testdata/features.txt")
	if err != nil {
		t.Fatal(err)
	}
	out := featureList{}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		kind, value, ok := strings.Cut(line, " ")
		if !ok {
			t.Fatalf("bad feature line %q", line)
		}
		out[kind] = append(out[kind], value)
	}
	return out
}

// current is the name a feature has now. A menu-item or button line may move to
// another menu or screen, every other feature keeps its kind.
func (f featureList) current(kind, name string) string {
	if renamed, ok := featureRenames[kind+" "+name]; ok {
		_, name, _ = strings.Cut(renamed, " ")
	}
	return name
}

// goLiterals collects every string literal in the non-test Go files of the
// desktop module, so features that no test opens, such as the menu bar's, can
// be checked.
func goLiterals(t *testing.T) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	for _, root := range []string{"../.."} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if name := d.Name(); name == ".git" || name == ".repos" || name == "spike" || name == "testdata" || name == "node_modules" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				return err
			}
			ast.Inspect(f, func(n ast.Node) bool {
				if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					if s, err := strconv.Unquote(lit.Value); err == nil {
						out[s] = true
					}
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// commandConsts returns every Command constant in shortcuts.go.
func commandConsts(t *testing.T) map[string]bool {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), "shortcuts.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, decl := range f.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		commandBlock := false
		for _, spec := range gen.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			if ident, ok := vs.Type.(*ast.Ident); ok && ident.Name == "Command" {
				commandBlock = true
			}
			if commandBlock {
				for _, name := range vs.Names {
					out[name.Name] = true
				}
			}
		}
	}
	if len(out) == 0 {
		t.Fatal("no Command constants found in shortcuts.go")
	}
	return out
}

// paletteIDs opens the command palette over a harness with every thread state
// a command palette entry depends on, and returns the ids offered.
func paletteIDs(t *testing.T) map[string]bool {
	t.Helper()
	h := newHarness(t, true, nil)
	h.b.opts.OnConfig(json.RawMessage(`{"type":"snapshot","config":{"providers":[],"settings":{
		"defaultProjectScripts":[{"id":"test","name":"Test","command":"go test ./...","icon":"test","runOnWorktreeCreate":false}]},
		"environment":{"capabilities":{"threadGroups":true,"sideChats":true}}}}`))
	recent := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	older := time.Now().Add(-2 * time.Hour).UTC().Format(time.RFC3339)
	run := "r1"
	threads := []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "Alpha", Status: "running", ActiveRunID: &run, UpdatedAt: recent, Group: billing},
		{ID: "t2", ProjectID: "p1", Title: "Beta", UpdatedAt: recent, PendingRuntimeRequest: &state.PendingRequest{ID: "q1", Kind: "user_input"}},
		{ID: "t3", ProjectID: "p1", Title: "Gamma", Status: "completed", UpdatedAt: recent, LatestRunCompletedAt: &recent, LastVisitedAt: &older},
		{ID: "t4", ProjectID: "p1", Title: "Delta", UpdatedAt: recent, PinnedAt: &older, LatestRunCompletedAt: &older, LastVisitedAt: &recent},
		{ID: "t5", ProjectID: "p1", Title: "Epsilon", UpdatedAt: recent, SettledAt: &older},
		{ID: "t6", ProjectID: "p1", Title: "Zeta", UpdatedAt: recent, SnoozedUntil: ptr("2099-01-01T00:00:00Z")},
		{ID: "t7", ProjectID: "p1", Title: "Eta", UpdatedAt: recent, ArchivedAt: &older},
	}
	h.shell([]state.Project{project, {ID: "p2", Title: "Website", WorkspaceRoot: "/home/u/site"}}, threads, 1)
	h.click("Alpha")
	h.thread("t1", threadSnap{runs: running})
	h.click("Delta")
	h.click("Beta")
	h.click("Alpha")
	h.thread("t1", threadSnap{runs: running})
	h.a.draft(h.a.draftKey(h.a.env(envID))).Set("Ship it")
	h.a.showArchived = true
	h.a.picks = threadPicks{ids: []string{
		itemID("thread", envID, "t1"), itemID("thread", envID, "t3"), itemID("thread", envID, "t4"),
		itemID("thread", envID, "t5"), itemID("thread", envID, "t6"), itemID("thread", envID, "t7"),
	}}
	h.settle()
	// Put history in the middle so both Back and Forward are offered.
	if n := len(h.a.history.entries); n >= 3 {
		h.a.history.at = 1
	}
	collect := func() map[string]bool {
		out := map[string]bool{}
		for _, e := range live(h.a, h.a.paletteEntries)() {
			out[e.ID] = true
		}
		return out
	}
	out := collect()
	// The "Show all threads" entry appears only while a filter is on.
	h.a.filter = threadFilters[0]
	h.a.filterKept = ""
	h.settle()
	for id := range collect() {
		out[id] = true
	}
	// Unsnooze is offered on a thread that is snoozed.
	h.a.filter = nil
	h.click("Zeta")
	h.settle()
	for id := range collect() {
		out[id] = true
	}
	return out
}

func TestFeaturesAreReachable(t *testing.T) {
	features := readFeatures(t)
	literals := goLiterals(t)

	// Command constants: every one listed, and every listed one exists.
	commands := commandConsts(t)
	listed := map[string]bool{}
	for _, name := range features["command"] {
		want := features.current("command", name)
		listed[want] = true
		if !commands[want] {
			t.Errorf("command %q is gone", want)
		}
	}
	for name := range commands {
		if !listed[name] {
			t.Errorf("command %q is not in features.txt", name)
		}
	}

	// What the menus and main screens offer is found by opening them.
	walked := walkFeatures(t, 1100)
	wantWalked(t, features, walked)

	// Every menu label is in some menu, or on the button that opens one. A "%s"
	// stands for the number of threads selected.
	var offered []string
	for line := range walked.found {
		if rest, ok := strings.CutPrefix(line, "menu-item "); ok {
			_, path, _ := strings.Cut(rest, ": ")
			offered = append(offered, strings.Split(path, " › ")...)
		} else if rest, ok := strings.CutPrefix(line, "button "); ok {
			_, label, _ := strings.Cut(rest, ": ")
			offered = append(offered, label)
		}
	}
	for _, name := range features["menu"] {
		want := features.current("menu", name)
		match := regexp.MustCompile("^" + strings.ReplaceAll(regexp.QuoteMeta(want), "%s", `\d+ threads?`) + "$")
		if !slices.ContainsFunc(offered, match.MatchString) {
			t.Errorf("menu item %q is in no menu", want)
		}
	}

	// The menu bar, settings rows and fixed shortcut rows are checked against
	// the source strings that build them.
	for _, kind := range []string{"menu-bar", "row", "shortcut-fixed"} {
		for _, name := range features[kind] {
			want := features.current(kind, name)
			if !literals[want] {
				t.Errorf("%s %q is gone", kind, want)
			}
		}
	}

	// Settings pages: the runtime list must match the recorded list exactly
	// (apart from pages recorded elsewhere: Project settings and Usage).
	pageSet := map[string]bool{}
	for _, g := range settingsGroups {
		for _, p := range g.pages {
			pageSet[p.title] = true
		}
	}
	listedPages := map[string]bool{}
	for _, name := range features["page"] {
		want := features.current("page", name)
		listedPages[want] = true
		if pageSet[want] {
			continue
		}
		if want != "Project settings" && want != "Usage" {
			t.Errorf("settings page %q is gone", want)
		}
	}
	for title := range pageSet {
		if !listedPages[title] {
			t.Errorf("settings page %q is not in features.txt", title)
		}
	}

	// Shortcuts: ids and titles of every user-changeable command shortcut.
	shortcuts := map[string]string{}
	for _, c := range shortcutCommands {
		shortcuts[c.id] = c.title
	}
	listedShortcuts := map[string]string{}
	for _, name := range features["shortcut"] {
		want := features.current("shortcut", name)
		id, title, ok := strings.Cut(want, " ")
		if !ok {
			t.Fatalf("bad shortcut feature %q", name)
		}
		listedShortcuts[id] = title
		if got, ok := shortcuts[id]; !ok || got != title {
			t.Errorf("shortcut %q %q is gone (now %q)", id, title, got)
		}
	}
	for id, title := range shortcuts {
		if listedShortcuts[id] != title {
			t.Errorf("shortcut %q %q is not in features.txt", id, title)
		}
	}

	// Palette ids, normalised for ids that contain an instance id.
	ids := paletteIDs(t)
	have := map[string]bool{}
	for id := range ids {
		have[id] = true
		for _, prefix := range []string{"new|", "thread|", "project|", "page|", "page-stop|", "script|", "snooze|", "group|"} {
			if strings.HasPrefix(id, prefix) {
				have[prefix+"*"] = true
			}
		}
	}
	for _, name := range features["palette"] {
		want := features.current("palette", name)
		if have[want] {
			continue
		}
		if strings.HasSuffix(want, "*") {
			prefix := strings.TrimSuffix(want, "*")
			matched := false
			for id := range ids {
				if strings.HasPrefix(id, prefix) {
					matched = true
					break
				}
			}
			// Dev-page entries need a live forwarded port, so accept the
			// source literal that builds them.
			if matched || literals[prefix] {
				continue
			}
		}
		t.Errorf("palette entry %q is gone", want)
	}
}

// wantWalked checks the menu items and buttons listed against what walked found.
func wantWalked(t *testing.T, features featureList, walked *walk) {
	t.Helper()
	for _, kind := range []string{"menu-item", "button"} {
		if len(features[kind]) == 0 {
			t.Errorf("features.txt lists no %s", kind)
		}
		for _, name := range features[kind] {
			line := kind + " " + name
			if renamed, ok := featureRenames[line]; ok {
				line = renamed
			}
			if !walked.found[line] {
				t.Errorf("%q is gone", line)
			}
		}
	}
}

// The same with the sidebar folded away, which the walk opens before using it.
func TestFeaturesAreReachableWithTheSidebarFolded(t *testing.T) {
	wantWalked(t, readFeatures(t), walkFeatures(t, foldBelow-20))
}

// TestButtonLabelsAreKept covers the buttons that only show in states
// walkFeatures does not reach: each label of the original app is still given to
// a call in the file it was in, or where featureRenames says it went.
func TestButtonLabelsAreKept(t *testing.T) {
	given := map[string]map[string]bool{}
	in := func(file string) map[string]bool {
		if labels, ok := given[file]; ok {
			return labels
		}
		labels := map[string]bool{}
		given[file] = labels
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Errorf("%v (list a moved button in featureRenames)", err)
			return labels
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				for _, arg := range call.Args {
					// A label can begin with fixed words: "Remove " + name.
					for sum, ok := arg.(*ast.BinaryExpr); ok; sum, ok = arg.(*ast.BinaryExpr) {
						arg = sum.X
					}
					if lit, ok := arg.(*ast.BasicLit); ok && lit.Kind == token.STRING {
						if s, err := strconv.Unquote(lit.Value); err == nil {
							labels[s] = true
						}
					}
				}
			}
			return true
		})
		return labels
	}
	features := readFeatures(t)
	if len(features["button-label"]) == 0 {
		t.Fatal("features.txt lists no button-label")
	}
	for _, name := range features["button-label"] {
		file, label, _ := strings.Cut(features.current("button-label", name), ": ")
		if !in(file)[label] {
			t.Errorf("button %q is gone from %s", label, file)
		}
	}
}
