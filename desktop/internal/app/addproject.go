package app

import (
	"context"
	"encoding/json"
	"errors"
	"path"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/rpc"
	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
)

type projectForm struct {
	env         *ui.Signal[int] // index into a.envs
	path        *ui.Signal[string]
	browsed     string // the path suggestions were fetched for
	suggestions []string
	err         string
	busy        bool
	created     string // project id we wait to see in the shell
}

func newProjectForm() projectForm {
	return projectForm{env: ui.NewSignal(0), path: ui.NewSignal("")}
}

// reset starts the form over, keeping the signals its fields show.
func (f *projectForm) reset(path string) {
	f.env.Set(0)
	f.path.Set(path)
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

func (a *App) projectFormView() {
	f := &a.project
	busy := live(a, func() bool { return f.busy })
	failure := live(a, func() string { return f.err })
	var input, add ui.Element
	var hold func()
	submit := a.do(func() {
		if !f.busy && f.env.Peek() < len(a.envs) {
			hold()
			a.createProject(a.envs[f.env.Peek()])
		}
	})
	ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.Column().Style(s.Width(520), s.Gap(14), s.Padding(24)).Children(func() {
			ui.Text("Add a project").Style(s.FontSize(20), s.FontWeight(s.Bold))
			ui.Text("Pick a folder on the server. The agent works inside it.").Style(s.TextColor(s.Palette.TextMuted))
			ui.DynamicOn(live(a, func() string {
				labels := make([]string, len(a.envs))
				for i, env := range a.envs {
					labels[i] = env.Label()
				}
				return strings.Join(labels, "\n")
			}), func(labels string) {
				if !strings.Contains(labels, "\n") {
					return
				}
				segmented(f.env, strings.Split(labels, "\n")...).OnChange(a.do(func() {
					f.err, f.browsed, f.suggestions = "", "", nil
					a.browse()
				}))
			})
			ui.Autocomplete(f.path, live(a, func() []string { return f.suggestions })).
				Placeholder("~/code/my-app").OnSubmit(submit).
				OnChange(a.do(func() {
					f.err = ""
					a.browse()
				})).
				Label("Folder").Disabled(busy).AutoFocus().Ref(&input)
			ui.Show(func() bool { return failure() != "" }, func() {
				ui.Text(failure).Style(s.TextColor(s.Palette.Danger))
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.PrimaryButton("Add project").
					Disabled(func() bool { return busy() || strings.TrimSpace(f.path.Get()) == "" }).OnClick(submit).Ref(&add)
				ui.Button("Cancel").Disabled(busy).OnClick(a.do(func() {
					f.reset("")
					a.page = pageNone
				}))
				ui.Show(busy, func() { ui.Spinner() })
			})
			hold = keepFocus(busy, input, add)
		})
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
	for _, p := range e.shell.Projects {
		if p.ID == id {
			return true
		}
	}
	return false
}

// browse refreshes suggestions for what is typed. Suggestions keep the typed
// form (so "~/co" offers "~/code/"), which is what Autocomplete matches on.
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
		f.suggestions = nil
		if err != nil {
			return // a folder that does not exist yet just has no suggestions
		}
		for _, entry := range res.Entries {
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
	f.busy, f.err = true, ""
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
