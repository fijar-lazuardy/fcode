package app

import (
	"context"
	"encoding/json"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
)

// branch is one the thread's folder can switch to (VcsRef in
// packages/contracts/src/git.ts).
type branch struct {
	Name         string `json:"name"`
	IsRemote     bool   `json:"isRemote"`
	Current      bool   `json:"current"`
	WorktreePath string `json:"worktreePath"` // where it is checked out
}

// branchPicker is the list of branches in the git popover.
type branchPicker struct {
	open      *ui.Signal[bool]
	query     *ui.Signal[string]
	list      []branch
	more      bool // the server has others, which a search finds
	seq       int  // the latest load; replies to earlier ones are dropped
	loading   bool
	switching bool
	err       string
}

const (
	loadedBranches = 200
	shownBranches  = 60
)

func (a *App) loadBranches(e *Env, gp *gitPanel, cwd, query string) {
	b := &gp.branches
	b.seq++
	seq := b.seq
	b.loading, b.err = true, ""
	input := map[string]any{"cwd": cwd, "limit": loadedBranches}
	if query != "" {
		input["query"] = query
	}
	later(a, func(ctx context.Context) (json.RawMessage, error) {
		return e.backend.Call(ctx, "vcs.listRefs", input)
	}, func(raw json.RawMessage, err error) {
		if seq != b.seq {
			return
		}
		b.loading = false
		var res struct {
			Refs       []branch `json:"refs"`
			NextCursor *int     `json:"nextCursor"`
		}
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		if err != nil {
			b.err = "Could not list branches: " + friendly(err)
			return
		}
		b.list, b.more = res.Refs, res.NextCursor != nil
	})
}

// newBranchName is what a typed name becomes, as sanitizeNewRefName in
// packages/shared/src/git.ts has it.
func newBranchName(query string) string { return strings.Join(strings.Fields(query), "-") }

// matching lists the branches for what is typed, and whether it names a new one.
func (b *branchPicker) matching(query string) (list []branch, isNew bool) {
	name := newBranchName(query)
	low := strings.ToLower(name)
	isNew = name != ""
	for _, r := range b.list {
		if strings.Contains(strings.ToLower(r.Name), low) && len(list) < shownBranches {
			list = append(list, r)
		}
		if r.Name == name {
			isNew = false
		}
	}
	return list, isNew
}

// folderBusy reports an agent at work in a folder, whose files a switch would
// change under it. Called with e locked.
func (e *Env) folderBusy(cwd string) bool {
	for _, th := range e.shell.Threads {
		if th.ActiveRunID != nil {
			if at, _ := e.workFolder(th.ID); at == cwd {
				return true
			}
		}
	}
	return false
}

// switchBranch checks a branch out in the thread's folder, making it first if
// it is new. The server runs a plain git checkout: uncommitted changes come
// along, and Git refuses where it would overwrite one.
func (a *App) switchBranch(e *Env, gp *gitPanel, cwd, name string, create bool) {
	b := &gp.branches
	if b.switching {
		return
	}
	b.switching, b.err = true, ""
	threadID := a.threadID
	tag, input := "vcs.switchRef", map[string]any{"cwd": cwd, "refName": name}
	if create {
		tag, input["switchRef"] = "vcs.createRef", true
	}
	later(a, func(ctx context.Context) (string, error) {
		raw, err := e.backend.Call(ctx, tag, input)
		var res struct {
			RefName string `json:"refName"`
		}
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		return firstNonEmpty(res.RefName, name), err
	}, func(now string, err error) {
		b.switching = false
		if err != nil {
			b.err = "Not switched: " + friendly(err)
			return
		}
		gp.refName, gp.result, gp.err = now, "Switched to "+now, ""
		b.open.Set(false)
		b.query.Set("")
		b.list = nil
		gp.branchRefs, gp.selectedFile = nil, ""
		gp.loading = false
		// Else the thread's row and other clients keep naming the old one.
		a.threadCommand(e, "thread.metadata.update", threadID, map[string]any{"branch": now}, "", nil)
		if a.rightPanelOpen[e.ID()+"/"+threadID+"/git"] && a.threadID == threadID {
			a.refreshChanges(e, cwd)
			if gp.source != "working" {
				a.loadGitStatus(e, cwd)
			}
			if gp.view == 1 {
				a.refreshFiles(e, cwd)
			}
			return
		}
		if a.threadID == threadID {
			a.loadGitStatus(e, cwd)
		}
	})
}

// branchButton names the branch and opens the picker below it.
func (a *App) branchButton(e *Env, gp *gitPanel, cwd string) {
	b := &gp.branches
	ui.ButtonBase().Label(func() string { return "Switch branch" }).Tooltip("Switch branch").Expanded(b.open.Get).
		Style(s.Padding(3, 6), s.Radius(6), s.Gap(4), s.Align(s.Center), s.MinWidth(0), s.Shrink(1), lit(b.open.Get, s.Palette.SurfacePressed, s.Palette.SurfaceHover)).
		Children(func() {
			ui.Text(live(a, func() string { return firstNonEmpty(gp.refName, "No branch") })).Style(s.FontWeight(600), s.FontSize(13), s.SingleLine(true))
			ui.Icon(iconChevron).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		}).
		OnClick(a.do(func() {
			b.open.Set(!b.open.Peek())
			if b.open.Peek() {
				b.query.Set("")
				a.loadBranches(e, gp, cwd, "")
			}
		}))
}

func (a *App) branchList(e *Env, gp *gitPanel, cwd string) {
	b := &gp.branches
	busy := live(a, func() bool { return e.folderBusy(cwd) })
	off := live(a, func() bool { return b.switching || e.conn.Kind != session.Ready || e.folderBusy(cwd) })
	small := func(color s.Color) s.Attr { return s.Of(s.FontSize(12), s.TextColor(color)) }
	matching := live(a, func() []branch { list, _ := b.matching(b.query.Get()); return list })
	fresh := live(a, func() string {
		if _, isNew := b.matching(b.query.Get()); isNew && !b.loading {
			return newBranchName(b.query.Get())
		}
		return ""
	})
	ui.Show(b.open.Get, func() {
		ui.Column().Style(s.Gap(6), s.Padding(8), s.Radius(8), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Icon(iconSearch).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
				in := ui.TextInputBase(b.query)
				in.Placeholder("Find a branch, or name a new one").Label("Find a branch").AutoFocus().Style(caret, s.Grow(1), s.FontSize(13))
				in.OnChange(a.do(func() {
					b.err = ""
					if b.more || b.query.Peek() == "" {
						a.loadBranches(e, gp, cwd, newBranchName(b.query.Peek()))
					}
				}))
				ui.Show(live(a, func() bool { return b.loading || b.switching }), func() { ui.Spinner() })
			})
			ui.Show(busy, func() {
				ui.Text("An agent is working in this folder. Switch once it is done.").Style(small(s.Palette.Warning))
			}, func() {
				ui.Show(live(a, func() bool { return gp.hasChanges }), func() {
					ui.Text("Uncommitted changes come along. Git refuses to switch if it would overwrite one.").Style(small(s.Palette.TextMuted))
				})
			})
			problem := live(a, func() string { return b.err })
			ui.Show(func() bool { return problem() != "" }, func() { ui.Text(problem).Selectable().Style(small(s.Palette.Danger)) })
			ui.ScrollView().Style(s.MaxHeight(240)).Children(func() {
				ui.Column().Style(s.Gap(2)).Children(func() {
					ui.For(matching, func(r branch) string { return r.Name }, func(r branch) {
						elsewhere := r.WorktreePath != "" && r.WorktreePath != cwd && !r.Current
						row := menuRow("branch-"+r.Name, r.Name).Disabled(func() bool { return off() || r.Current || elsewhere })
						row.Children(func() {
							fg := s.Palette.Text
							if elsewhere {
								fg = s.Palette.TextMuted
							}
							ui.Text(r.Name).Style(s.FontSize(13), s.SingleLine(true), s.MinWidth(0), s.Shrink(1), s.TextColor(fg))
							ui.Spacer()
							switch {
							case r.Current:
								ui.Icon(iconCheck).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
							case elsewhere:
								ui.Text("In another worktree").Style(small(s.Palette.TextMuted), s.NoWrap(true))
							case r.IsRemote:
								ui.Text("Remote").Style(small(s.Palette.TextMuted), s.NoWrap(true))
							}
						}).OnClick(a.do(func() { a.switchBranch(e, gp, cwd, r.Name, false) }))
					})
					ui.Show(func() bool { return fresh() != "" }, func() {
						textButtonRow(func() string { return "Create “" + fresh() + "”" }, off).OnClick(a.do(func() {
							if name := ui.Untrack(fresh); name != "" {
								a.switchBranch(e, gp, cwd, name, true)
							}
						}))
					})
					ui.Show(live(a, func() bool {
						list, isNew := b.matching(b.query.Get())
						return len(list) == 0 && !isNew && !b.loading && b.err == ""
					}), func() { ui.Text("No branches.").Style(small(s.Palette.TextMuted), s.Padding(6, 8)) })
				})
			})
		})
	})
}

func textButtonRow(label func() string, off func() bool) ui.Element {
	return ui.ButtonBase().Label(label).Disabled(off).
		Style(s.Padding(6, 8), s.Radius(8), s.Justify(s.Start), s.Hover(s.Background(s.Palette.SurfaceHover))).
		Children(func() { ui.Text(label).Style(s.FontSize(13), s.SingleLine(true)) })
}

func newBranchPicker() branchPicker {
	return branchPicker{open: ui.NewSignal(false), query: ui.NewSignal("")}
}
