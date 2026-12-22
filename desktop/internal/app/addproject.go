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
	env         int // index into a.envs
	path        string
	browsed     string // the path suggestions were fetched for
	suggestions []string
	err         string
	busy        bool
	created     string // project id we wait to see in the shell
}

type browseResult struct {
	ParentPath string `json:"parentPath"`
	Entries    []struct {
		Name string `json:"name"`
	} `json:"entries"`
}

func (a *App) openAddProject() {
	a.leavePage()
	a.project = projectForm{path: "~/"}
	for i, e := range a.envs {
		if e.ID() == a.envID {
			a.project.env = i
		}
	}
	a.page, a.selected = pageAddProject, ""
	a.browse()
}

func (a *App) addProjectView() {
	f := &a.project
	if f.env >= len(a.envs) {
		a.emptyView()
		return
	}
	e := a.envs[f.env]
	if f.created != "" && a.hasProject(e, f.created) {
		a.choose(itemID("new", e.ID(), f.created))
		a.win.Invalidate()
		return
	}
	ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.Column().Style(s.Width(520), s.Gap(14), s.Padding(24)).Children(func() {
			ui.Text("Add a project").Style(s.FontSize(20), s.FontWeight(s.Bold))
			ui.Text("Pick a folder on the server. The agent works inside it.").Style(s.TextColor(s.Palette.TextMuted))
			if len(a.envs) > 1 {
				labels := make([]string, len(a.envs))
				for i, env := range a.envs {
					labels[i] = env.Label()
				}
				// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
				if segmented(&f.env, labels...).Changed() {
					f.err, f.browsed, f.suggestions = "", "", nil
					a.browse()
				}
			}
			// TODO(mygo 1.0): ui.Autocomplete takes a signal in 1.0, not a pointer: keep f.path in a *ui.Signal and pass it
			in := ui.Autocomplete(&f.path, f.suggestions).
				Placeholder("~/code/my-app").Key("path").Label("Folder").
				Disabled(f.busy).AutoFocus()
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			if in.Changed() {
				f.err = ""
				a.browse()
			}
			// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
			submitted := in.Submitted()
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if f.err != "" {
				ui.Text(f.err).Style(s.TextColor(s.Palette.Danger))
			}
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				// TODO(mygo 1.0): this handler changes submitted, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				ui.PrimaryButton("Add project").Disabled(f.busy || strings.TrimSpace(f.path) == "").OnClick(func() {
					submitted = true
				})
				// TODO(mygo 1.0): this handler changes a.project, a.page, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
				ui.Button("Cancel").Disabled(f.busy).OnClick(func() {
					a.project = projectForm{}
					a.page = pageNone
				})
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if f.busy {
					ui.Spinner()
				}
			})
			if submitted && !f.busy {
				a.createProject(e)
			}
		})
	})
}

func (a *App) hasProject(e *Env, id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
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
	query := strings.TrimSpace(f.path)
	if query == "" || query == f.browsed || f.env >= len(a.envs) {
		return
	}
	f.browsed = query
	e := a.envs[f.env]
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
		f.suggestions = f.suggestions[:0]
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
	typed := strings.TrimRight(strings.TrimSpace(f.path), "/")
	if typed == "" && strings.HasPrefix(strings.TrimSpace(f.path), "/") {
		typed = "/"
	}
	if !strings.HasPrefix(typed, "/") && typed != "~" && !strings.HasPrefix(typed, "~/") {
		f.err = "Enter a full path, starting with / or ~."
		return
	}
	f.busy, f.err = true, ""
	e.mu.Lock()
	roots := map[string]string{}
	for _, p := range e.shell.Projects {
		roots[path.Clean(p.WorkspaceRoot)] = p.Title
	}
	e.mu.Unlock()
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
