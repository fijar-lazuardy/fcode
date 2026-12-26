package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// workspaceChoice is where a new thread runs: the project folder, or a fresh
// server-side worktree branched from base. It sticks per project.
type workspaceChoice struct {
	where   *ui.Signal[int]    // 0 for the project folder, 1 for a new worktree
	base    *ui.Signal[string] // branch
	refs    []string           // local branches; nil until loaded
	notRepo bool
	loading bool
	err     string
}

type refsResult struct {
	IsRepo bool `json:"isRepo"`
	Refs   []struct {
		Name      string `json:"name"`
		Current   bool   `json:"current"`
		IsDefault bool   `json:"isDefault"`
	} `json:"refs"`
}

func (w *workspaceChoice) worktree() bool { return w.where.Peek() == 1 }

func (a *App) workspace(key string) *workspaceChoice {
	w := a.workspaces[key]
	if w == nil {
		w = &workspaceChoice{where: ui.NewSignal(0), base: ui.NewSignal("")}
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
	if w := a.workspaces[a.draftKey(e)]; w != nil && w.worktree() {
		e.lock()
		root := a.projectRoot(e)
		e.unlock()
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
		if !slices.Contains(w.refs, w.base.Peek()) {
			w.base.Set(firstNonEmpty(def, current, firstOf(w.refs)))
		}
	})
}

// workspacePicker sits above the composer of the new-thread page.
func (a *App) workspacePicker(e *Env) {
	w := a.workspace(a.draftKey(e))
	segmented(w.where, "Project folder", "New worktree").Label("Run in").OnChange(a.do(func() {
		if w.worktree() {
			e.lock()
			root := a.projectRoot(e)
			e.unlock()
			a.loadRefs(e, root)
		}
		a.refs.composer.Focus()
	}))
	ui.Show(func() bool { return w.where.Get() == 1 }, func() {
		ui.DynamicOn(live(a, func() string {
			switch {
			case w.loading:
				return "loading"
			case w.err != "":
				return "error"
			case w.notRepo:
				return "none"
			case len(w.refs) > 0:
				return "refs"
			}
			return ""
		}), func(show string) {
			switch show {
			case "loading":
				ui.Spinner()
			case "error":
				ui.Text(live(a, func() string { return w.err })).Style(s.TextColor(s.Palette.Danger))
			case "none":
				ui.Text("Not a Git repository").Style(s.TextColor(s.Palette.TextMuted))
			case "refs":
				ui.Select(w.base, live(a, func() []string { return slices.Clone(w.refs) })).Label("Branch from").
					OnChange(a.do(func() { a.refs.composer.Focus() }))
			}
		})
	})
}

// workspaceStrategy is the launch's workspaceStrategy for the page's choice.
func (a *App) workspaceStrategy(key string) (map[string]any, error) {
	w := a.workspaces[key]
	if w == nil || !w.worktree() {
		return map[string]any{"type": "root"}, nil
	}
	switch {
	case w.notRepo:
		return nil, errors.New("this project is not a Git repository, so it cannot have worktrees")
	case w.base.Peek() == "":
		return nil, errors.New("pick a branch to start the worktree from")
	}
	return map[string]any{"type": "worktree", "baseRef": w.base.Peek()}, nil
}

func firstOf(list []string) string {
	if len(list) == 0 {
		return ""
	}
	return list[0]
}
