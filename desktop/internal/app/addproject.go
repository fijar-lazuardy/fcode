package app

import (
	"context"
	"encoding/json"
	"errors"
	"path"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/rpc"
	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

type projectForm struct {
	env         *ui.Signal[int] // index into a.envs
	path        *ui.Signal[string]
	browsed     string // the path suggestions were fetched for
	parentPath  string // resolved directory returned by filesystem.browse
	entries     []string
	suggestions []string
	active      int  // highlighted row in entries while typing/navigating
	missing     bool // server reported the folder does not exist
	err         string
	busy        bool
	created     string // project id we wait to see in the shell
}

type foundProject struct {
	p  state.Project
	ok bool
}

func newProjectForm() projectForm {
	return projectForm{env: ui.NewSignal(0), path: ui.NewSignal("")}
}

// reset starts the form over, keeping the signals its fields show.
func (f *projectForm) reset(p string) {
	f.env.Set(0)
	f.path.Set(p)
	*f = projectForm{env: f.env, path: f.path}
}

type browseResult struct {
	ParentPath string `json:"parentPath"`
	Entries    []struct {
		Name string `json:"name"`
	} `json:"entries"`
}

func (a *App) openAddProject() {
	a.leavePage()
	a.project.reset("~/")
	for i, e := range a.envs {
		if e.ID() == a.envID {
			a.project.env.Set(i)
		}
	}
	a.page, a.selected = pageAddProject, ""
	a.browse()
}

func (a *App) addProjectView() {
	ui.Show(live(a, func() bool { return a.project.env.Get() < len(a.envs) }), a.projectFormView, a.emptyView)
}

func folderParent(raw, resolved string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "~" || trimmed == "~/" {
		if resolved != "" && resolved != "/" {
			return path.Dir(path.Clean(resolved)) + "/"
		}
		return "/"
	}
	if trimmed == "/" {
		return "/"
	}
	clean := strings.TrimRight(trimmed, "/")
	if clean == "" {
		return "/"
	}
	if strings.HasPrefix(clean, "~/") {
		rest := strings.TrimPrefix(clean, "~/")
		dir := path.Dir(rest)
		if dir == "." || dir == "/" {
			return "~/"
		}
		return "~/" + dir + "/"
	}
	dir := path.Dir(clean)
	if dir == "/" {
		return "/"
	}
	return dir + "/"
}

func folderDisplayPath(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if trimmed == "/" || trimmed == "~" || trimmed == "~/" {
		return strings.TrimRight(trimmed, "/")
	}
	return strings.TrimRight(trimmed, "/")
}

func folderBaseName(display string) string {
	if display == "" {
		return ""
	}
	if display == "~" || display == "/" {
		return display
	}
	return path.Base(display)
}

func (a *App) existingProjectFor(e *Env, raw, resolved string) foundProject {
	if e == nil {
		return foundProject{}
	}
	e.lock()
	defer e.unlock()
	check := ""
	trimmed := strings.TrimSpace(raw)
	if strings.HasSuffix(trimmed, "/") || trimmed == "~" {
		check = path.Clean(resolved)
	} else if strings.HasPrefix(trimmed, "/") {
		check = path.Clean(trimmed)
	}
	if check == "" || check == "." {
		return foundProject{}
	}
	for _, p := range e.shell.Projects {
		if path.Clean(p.WorkspaceRoot) == check {
			return foundProject{p: p, ok: true}
		}
	}
	return foundProject{}
}

func pathOpenDir(raw string) bool {
	q := strings.TrimSpace(raw)
	return q != "" && (strings.HasSuffix(q, "/") || q == "~")
}

func dirPrefixFor(raw string) string {
	q := strings.TrimSpace(raw)
	if q == "~" {
		return "~/"
	}
	return q[:strings.LastIndex(q, "/")+1]
}

func (a *App) projectFormView() {
	f := &a.project
	busy := live(a, func() bool { return f.busy })
	failure := live(a, func() string { return f.err })
	missing := live(a, func() bool { return f.missing })
	entries := live(a, func() []string { return f.entries })
	active := live(a, func() int { return f.active })
	parentPath := live(a, func() string { return f.parentPath })
	curEnv := live(a, func() *Env {
		if i := f.env.Get(); i < len(a.envs) {
			return a.envs[i]
		}
		return nil
	})
	var input, add ui.Element
	var hold func()
	setPath := func(next string) {
		f.path.Set(next)
		f.err, f.missing, f.active = "", false, 0
		a.browse()
		input.Focus()
	}
	goUp := func() {
		if f.busy {
			return
		}
		setPath(folderParent(f.path.Peek(), f.parentPath))
	}
	openHighlighted := func() bool {
		if pathOpenDir(f.path.Peek()) || f.missing || len(f.entries) == 0 {
			return false
		}
		idx := min(max(f.active, 0), len(f.entries)-1)
		setPath(dirPrefixFor(f.path.Peek()) + f.entries[idx] + "/")
		return true
	}
	submit := a.do(func() {
		if f.busy || f.env.Peek() >= len(a.envs) {
			return
		}
		if openHighlighted() {
			return
		}
		hold()
		a.createProject(a.envs[f.env.Peek()])
	})
	serverLabels := live(a, func() string {
		labels := make([]string, len(a.envs))
		for i, env := range a.envs {
			labels[i] = env.Label()
		}
		return strings.Join(labels, "\n")
	})

	a.pageColumn(settingsWidth, func() {
		pageHeader("Add a project", "Choose the folder the agent works in.", func() {
			ui.DynamicOn(serverLabels, func(labels string) {
				if !strings.Contains(labels, "\n") {
					return
				}
				names := strings.Split(labels, "\n")
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text("Server").Style(textControl, s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
					dropdown("Server", func() []string { return names }, f.env.Get, func(i int) {
						if f.env.Peek() != i {
							a.do(func() {
								f.env.Set(i)
								f.err, f.missing, f.browsed, f.parentPath, f.entries, f.suggestions, f.active = "", false, "", "", nil, nil, 0
								a.browse()
							})()
						}
					})
				})
			})
		})

		card().Style(s.Margin(24, 0, 0, 0), s.Overflow(s.Clip)).Children(func() {
			// Path bar.
			ui.Row().Style(s.Padding(12, 16), s.Gap(8), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
				iconButton(iconArrowUp, "Go up one folder").Disabled(busy).OnClick(a.do(goUp))
				ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(4)).Children(func() {
					input = textField(f.path).
						Placeholder("~/code/my-app").OnSubmit(submit).
						OnChange(a.do(func() {
							f.err, f.missing, f.active = "", false, 0
							a.browse()
						})).
						OnKey(func(k ui.KeyEvent) bool {
							if k.Mods != 0 || len(f.entries) == 0 {
								return false
							}
							switch k.Key {
							case ui.KeyDown:
								a.do(func() {
									f.active = min(f.active+1, len(f.entries)-1)
								})()
								return true
							case ui.KeyUp:
								a.do(func() {
									f.active = max(f.active-1, 0)
								})()
								return true
							}
							return false
						}).
						Label("Folder").Disabled(busy).AutoFocus().
						Invalid(func() bool { return missing() || failure() != "" }).
						Style(s.Font(monoFont))
				})
			})

			// Folder browser area.
			ui.Column().Style(s.MinHeight(240), s.MaxHeight(360)).Children(func() {
				ui.Show(missing, func() {
					serverName := func() string {
						if e := curEnv(); e != nil {
							return e.Label()
						}
						return "the server"
					}
					ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Align(s.Center), s.Justify(s.Center), s.Gap(8), s.Padding(24)).Children(func() {
						ui.Icon(iconFolder).Style(iconSize(16), s.TextColor(s.Palette.TextMuted))
						ui.Text(func() string { return "This folder is not on " + serverName() }).Style(semibold, s.TextAlign(s.Center))
						ui.Text("Check the spelling, or go up one folder and choose from the list.").Style(textControl, s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center))
					})
				}, func() {
					ui.ScrollView().Style(s.Grow(1)).Children(func() {
						ui.Column().Style(s.Padding(8), s.Gap(listGap)).Children(func() {
							dirPrefix := func() string { return dirPrefixFor(f.path.Get()) }
							ui.For(entries, func(name string) string { return name }, func(name string) {
								next := func() string { return dirPrefix() + name + "/" }
								highlighted := func() bool {
									if pathOpenDir(f.path.Get()) {
										return false
									}
									all := entries()
									idx := min(max(active(), 0), len(all)-1)
									return idx >= 0 && idx < len(all) && all[idx] == name
								}
								listRow("Open folder "+name, highlighted).Key(name).Style(tall(40), s.Padding(0, 8)).Children(func() {
									ui.Icon(iconFolder).Style(iconSize(16), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
									ui.Text(name).Style(textBody, s.Grow(1), s.Basis(0), s.MinWidth(0), s.SingleLine(true))
									ui.Icon(iconChevron).Style(iconSize(12), s.Rotate(-90), s.TextColor(pal.textFaint), s.NoShrink(true))
								}).OnClick(a.do(func() {
									setPath(next())
								}))
							})
						})
					})
				})
			})

			// Inline error text when not simply the missing-folder empty state.
			ui.Show(func() bool { return failure() != "" }, func() {
				ui.Row().Style(s.Padding(0, 16, 12, 16)).Children(func() {
					ui.Text(failure).Role(ui.RoleAlert).Style(textSmall, s.TextColor(s.Palette.Danger))
				})
			})

			// Card footer.
			ui.Row().Style(s.Wrap(true), s.Padding(12, 16), s.GapX(16), s.GapY(8), s.Align(s.Center),
				s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border)).Children(func() {
				existing := live(a, func() foundProject {
					return a.existingProjectFor(curEnv(), f.path.Get(), parentPath())
				})
				raw := func() string { return strings.TrimSpace(f.path.Get()) }
				openDir := func() bool { return pathOpenDir(raw()) }
				hasMatch := func() bool { return !openDir() && !missing() && len(entries()) > 0 }
				display := func() string { return folderDisplayPath(raw()) }
				base := func() string { return folderBaseName(display()) }

				ui.Column().Style(s.Grow(1), s.Basis(140), s.MinWidth(0), s.Gap(4)).Children(func() {
					title := func() string {
						if missing() {
							return "Nothing to add yet"
						}
						if ex := existing(); ex.ok {
							return path.Base(path.Clean(ex.p.WorkspaceRoot))
						}
						if !openDir() || base() == "" {
							return "No folder open yet"
						}
						return base()
					}
					sub := func() string {
						if missing() {
							return "Choose a folder first"
						}
						if ex := existing(); ex.ok {
							return "Already added as the project " + ex.p.Title
						}
						if !openDir() {
							if all := entries(); len(all) > 0 {
								idx := min(max(active(), 0), len(all)-1)
								return "Press Enter to open " + all[idx]
							}
							return "Press Enter to add this folder"
						}
						if display() == title() {
							if p := parentPath(); p != "" && p != display() {
								return p
							}
							return ""
						}
						return display()
					}
					ui.Text(title).Style(textBody, semibold, s.SingleLine(true))
					ui.Show(func() bool { return sub() != "" }, func() {
						ui.Text(sub).Style(textSmall, s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					})
				})

				buttonRow(func() {
					quietButton("Cancel").Disabled(busy).OnClick(a.do(func() {
						f.reset("")
						a.page = pageNone
					}))
					ui.Show(func() bool { return existing().ok && !missing() }, func() {
						label := func() string { return "Open " + existing().p.Title }
						mainButton(label).OnClick(a.do(func() {
							i := f.env.Peek()
							if i >= len(a.envs) {
								return
							}
							e := a.envs[i]
							if ex := a.existingProjectFor(e, f.path.Peek(), f.parentPath); ex.ok {
								a.choose(itemID("new", e.ID(), ex.p.ID))
							}
						}))
					}, func() {
						useGeneric := func() bool {
							return missing() || !openDir() || base() == "" || base() == "~" || base() == "/"
						}
						disabled := func() bool { return busy() || missing() || hasMatch() || raw() == "" }
						ui.Show(useGeneric, func() {
							add = mainButton("Add project", busyWhile(busy)).Disabled(disabled).OnClick(submit)
						}, func() {
							add = mainButton(func() string { return "Add " + base() }, busyWhile(busy)).Disabled(disabled).OnClick(submit)
						})
					})
				})
			})
		})
		hold = keepFocus(busy, &input, &add)
	})
}

// openCreated opens the project the form made once the shell has it.
func (a *App) openCreated() {
	f := &a.project
	if a.page != pageAddProject || f.created == "" || f.env.Peek() >= len(a.envs) {
		return
	}
	if e := a.envs[f.env.Peek()]; a.hasProject(e, f.created) {
		a.choose(itemID("new", e.ID(), f.created))
	}
}

func (a *App) hasProject(e *Env, id string) bool {
	e.lock()
	defer e.unlock()
	_, ok := e.project(id)
	return ok
}

// browse refreshes suggestions for what is typed. Suggestions keep the typed
// form (so "~/co" offers "~/code/").
func (a *App) browse() {
	f := &a.project
	query := strings.TrimSpace(f.path.Peek())
	if query == "" || query == f.browsed || f.env.Peek() >= len(a.envs) {
		return
	}
	f.browsed = query
	e := a.envs[f.env.Peek()]
	dir := query[:strings.LastIndex(query, "/")+1]
	if query == "~" {
		dir = "~/"
	}
	later(a, func(ctx context.Context) (browseResult, error) {
		return browseDir(ctx, e, query)
	}, func(res browseResult, err error) {
		if f.browsed != query || a.page != pageAddProject {
			return
		}
		f.suggestions, f.entries, f.active = nil, nil, 0
		if err != nil {
			f.parentPath = ""
			f.missing = errors.Is(folderError(err), errMissingFolder)
			return
		}
		f.missing = false
		f.parentPath = res.ParentPath
		for _, entry := range res.Entries {
			f.entries = append(f.entries, entry.Name)
			f.suggestions = append(f.suggestions, dir+entry.Name+"/")
		}
	})
}

func browseDir(ctx context.Context, e *Env, partial string) (browseResult, error) {
	var res browseResult
	raw, err := e.backend.Call(ctx, "filesystem.browse", map[string]any{"partialPath": partial})
	if err != nil {
		return res, err
	}
	err = json.Unmarshal(raw, &res)
	return res, err
}

func (a *App) createProject(e *Env) {
	f := &a.project
	typed := strings.TrimRight(strings.TrimSpace(f.path.Peek()), "/")
	if typed == "" && strings.HasPrefix(strings.TrimSpace(f.path.Peek()), "/") {
		typed = "/"
	}
	if !strings.HasPrefix(typed, "/") && typed != "~" && !strings.HasPrefix(typed, "~/") {
		f.err = "Enter a full path, starting with / or ~."
		return
	}
	f.busy, f.err, f.missing = true, "", false
	e.lock()
	roots := map[string]string{}
	for _, p := range e.shell.Projects {
		roots[path.Clean(p.WorkspaceRoot)] = p.Title
	}
	e.unlock()
	projectID := session.NewID()
	later(a, func(ctx context.Context) (string, error) {
		// Browsing the folder itself resolves ~ on the server and fails if it is missing.
		dir, err := browseDir(ctx, e, strings.TrimSuffix(typed, "/")+"/")
		if err != nil {
			return "", folderError(err)
		}
		root := path.Clean(dir.ParentPath)
		if title, ok := roots[root]; ok {
			return "", errors.New(root + " is already the project " + title + ".")
		}
		_, err = e.backend.Call(ctx, "projects.mutate", map[string]any{
			"type": "project.create", "commandId": session.NewID(), "projectId": projectID,
			"title": path.Base(root), "workspaceRoot": root, "createWorkspaceRootIfMissing": false,
		})
		return root, err
	}, func(_ string, err error) {
		f.busy = false
		if err != nil {
			f.missing = errors.Is(err, errMissingFolder)
			f.err = friendly(err)
			return
		}
		f.created = projectID
	})
}

var errMissingFolder = errors.New("That folder does not exist on the server.")

func folderError(err error) error {
	var fail *rpc.FailError
	if errors.As(err, &fail) && fail.Tag == "FilesystemBrowseError" {
		var detail struct {
			PathMissing bool `json:"pathMissing"`
		}
		_ = json.Unmarshal(fail.Raw, &detail)
		if detail.PathMissing {
			return errMissingFolder
		}
	}
	return err
}
