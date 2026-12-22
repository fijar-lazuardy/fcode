package app

import (
	"context"
	"encoding/json"
	"errors"
	"path"
	"strings"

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
	// PORT: addProjectView waits for its port to MyGo 1.0.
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
