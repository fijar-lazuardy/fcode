package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/egoist/mygo/ui"
)

// workspaceChoice is where a new thread runs: the project folder, or a fresh
// server-side worktree branched from base. It sticks per project.
type workspaceChoice struct {
	worktree bool
	base     string
	refs     []string // local branches; nil until loaded
	notRepo  bool
	loading  bool
	err      string
}

type refsResult struct {
	IsRepo bool `json:"isRepo"`
	Refs   []struct {
		Name      string `json:"name"`
		Current   bool   `json:"current"`
		IsDefault bool   `json:"isDefault"`
	} `json:"refs"`
}

func (a *App) workspace(key string) *workspaceChoice {
	w := a.workspaces[key]
	if w == nil {
		w = &workspaceChoice{}
		a.workspaces[key] = w
	}
	return w
}

// refreshRefs reloads the branches when the new-thread page will offer them.
func (a *App) refreshRefs() {
	e := a.env(a.envID)
	if e == nil || a.page != pageNewThread {
		return
	}
	if w := a.workspaces[a.draftKey(e)]; w != nil && w.worktree {
		e.mu.Lock()
		root := a.projectRoot(e)
		e.mu.Unlock()
		a.loadRefs(e, root)
	}
}

// projectRoot is called with e.mu held.
func (a *App) projectRoot(e *Env) string {
	for _, p := range e.shell.Projects {
		if p.ID == a.projectID {
			return p.WorkspaceRoot
		}
	}
	return ""
}

// loadRefs never takes e.mu, so the view may call it while holding it.
func (a *App) loadRefs(e *Env, root string) {
	w := a.workspace(a.draftKey(e))
	if root == "" || w.loading {
		return
	}
	w.loading, w.err = true, ""
	later(a, func(ctx context.Context) (refsResult, error) {
		var res refsResult
		raw, err := e.backend.Call(ctx, "vcs.listRefs", map[string]any{"cwd": root, "refKind": "local", "limit": 200})
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		return res, err
	}, func(res refsResult, err error) {
		w.loading = false
		if err != nil {
			w.err = "Could not list branches: " + friendly(err)
			return
		}
		w.notRepo = !res.IsRepo
		w.refs = w.refs[:0]
		// The project's default branch, as client-runtime picks for scheduled tasks.
		def, current := "", ""
		for _, r := range res.Refs {
			w.refs = append(w.refs, r.Name)
			if r.IsDefault && def == "" {
				def = r.Name
			}
			if r.Current {
				current = r.Name
			}
		}
		if !slices.Contains(w.refs, w.base) {
			w.base = firstNonEmpty(def, current, firstOf(w.refs))
		}
	})
}

// workspacePicker sits in the composer toolbar of the new-thread page.
// Called with e.mu held.
func (a *App) workspacePicker(c *ui.Context, e *Env) {
	t := c.Theme()
	w := a.workspace(a.draftKey(e))
	where := 0
	if w.worktree {
		where = 1
	}
	if ui.Segmented(c.Key("where"), &where, "Project folder", "New worktree").Label("Run in").Changed() {
		w.worktree = where == 1
		if w.worktree {
			a.loadRefs(e, a.projectRoot(e))
		}
		a.composerFocus.Focus(c)
	}
	if !w.worktree {
		return
	}
	switch {
	case w.loading:
		ui.Spinner(c)
	case w.err != "":
		ui.Text(c, w.err).TextColor(t.Danger)
	case w.notRepo:
		ui.Text(c, "Not a Git repository").TextColor(t.TextMuted)
	case len(w.refs) > 0:
		if ui.Select(c.Key("base"), &w.base, w.refs).Label("Branch from").Changed() {
			a.composerFocus.Focus(c)
		}
	}
}

// workspaceStrategy is the launch's workspaceStrategy for the page's choice.
func (a *App) workspaceStrategy(key string) (map[string]any, error) {
	w := a.workspaces[key]
	if w == nil || !w.worktree {
		return map[string]any{"type": "root"}, nil
	}
	switch {
	case w.notRepo:
		return nil, errors.New("this project is not a Git repository, so it cannot have worktrees")
	case w.base == "":
		return nil, errors.New("pick a branch to start the worktree from")
	}
	return map[string]any{"type": "worktree", "baseRef": w.base}, nil
}

func firstOf(list []string) string {
	if len(list) == 0 {
		return ""
	}
	return list[0]
}
