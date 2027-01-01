package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
)

// branch is one the thread's folder can switch to (VcsRef in
// packages/contracts/src/git.ts).
type branch struct {
	Name         string `json:"name"`
	IsRemote     bool   `json:"isRemote"`
	Current      bool   `json:"current"`
	WorktreePath string `json:"worktreePath"` // where it is checked out
}

// branchPicker is the branch popup of the header.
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
		gp.refName, gp.result, gp.resultURL, gp.actionErr, gp.err = now, "", "", "", ""
		a.toast = "Switched to " + now
		b.open.Set(false)
		b.query.Set("")
		b.list = nil
		a.selectDiff(gp, "")
		gp.bases.forget()
		gp.loading = false
		// Else the thread's row and other clients keep naming the old one.
		a.threadCommand(e, "thread.metadata.update", threadID, map[string]any{"branch": now}, "", nil)
		if a.rightPanelOpen[e.ID()+"/"+threadID+"/git"] && a.threadID == threadID {
			a.refreshChanges(e, cwd)
			if gp.source != "working" {
				a.loadGitStatus(e, cwd)
			}
			if gp.view == panelFiles {
				a.refreshFiles(e, cwd)
			}
			return
		}
		if a.threadID == threadID {
			a.loadGitStatus(e, cwd)
		}
	})
}

// branchButton names the branch in the header and opens the branch popup.
// Narrow, it is the icon alone.
func (a *App) branchButton(e *Env, cwd string, narrow func() bool) {
	gp := a.getGitPanel(e)
	b := &gp.branches
	name := live(a, func() string { return firstNonEmpty(gp.refName, "No branch") })
	changed := live(a, func() bool { return gp.hasChanges })
	says := func() string {
		out := "Branch " + name()
		if changed() {
			out += ", uncommitted changes"
		}
		return out
	}
	ink := func() s.Color {
		if b.open.Get() {
			return s.Palette.Text
		}
		return s.Palette.TextMuted
	}
	ui.Show(live(a, func() bool { return gp.isRepo || gp.loading }), func() {
		anchor := ui.ButtonBase().Label("Switch branch").Tooltip(says).
			Style(s.Height(scaled(28)), s.Radius(8), s.Gap(6), s.Align(s.Center), s.Justify(s.Center), s.MinWidth(scaled(28)),
				lit(b.open.Get, s.Palette.SurfacePressed, s.Palette.SurfaceHover),
				s.Dynamic(func() s.Attr {
					if narrow() {
						return s.Of(s.Width(scaled(28)), s.NoShrink(true))
					}
					return s.Of(s.Padding(0, 8), s.Shrink(1), s.MaxWidth(scaled(200)))
				})).
			Children(func() {
				ui.Icon(iconGitBranch).Style(fontSize(16), s.TextColor(ink), s.NoShrink(true))
				ui.Show(narrow, func() {
					ui.Show(changed, attentionDot)
				}, func() {
					ui.Text(name).Style(fontSize(12), s.LineHeight(16.0/12), s.TextColor(ink), s.SingleLine(true), s.MinWidth(0), s.Shrink(1)).TruncateMiddle()
					ui.Show(changed, func() {
						ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.NoShrink(true), s.Background(s.Palette.Warning))
					})
				})
			}).
			OnClick(a.do(func() {
				b.open.Set(!b.open.Peek())
				if b.open.Peek() {
					b.query.Set("")
					b.err = ""
					a.loadBranches(e, gp, cwd, "")
					a.loadGitStatus(e, cwd)
				}
			}))
		a.branchPopup(e, gp, cwd, anchor)
	})
}

// syncText says what is to push and to pull.
func syncText(hasUpstream bool, ahead, behind int) string {
	commits := func(n int) string { return fmt.Sprintf("%d commit%s", n, plural(n)) }
	switch {
	case !hasUpstream:
		return "This branch is not pushed yet."
	case ahead > 0 && behind > 0:
		return fmt.Sprintf("%s to push, %d to pull", commits(ahead), behind)
	case ahead > 0:
		return commits(ahead) + " to push, none to pull"
	case behind > 0:
		return "None to push, " + commits(behind) + " to pull"
	}
	return "Nothing to push or pull"
}

// branchPopup switches branches and says how this one compares to its remote.
func (a *App) branchPopup(e *Env, gp *gitPanel, cwd string, anchor ui.Element) {
	b := &gp.branches
	window := ui.Current().Size()
	busy := live(a, func() bool { return e.folderBusy(cwd) })
	off := live(a, func() bool { return b.switching || e.conn.Kind != session.Ready || e.folderBusy(cwd) })
	matching := live(a, func() []branch { list, _ := b.matching(b.query.Get()); return list })
	fresh := live(a, func() string {
		if _, isNew := b.matching(b.query.Get()); isNew && !b.loading {
			return newBranchName(b.query.Get())
		}
		return ""
	})
	note := func(color s.Color, text string) {
		ui.Text(text).Style(fontSize(12), s.TextColor(color), s.Padding(4, 8))
	}
	row := func(key, label string) ui.Element {
		return ui.ButtonBase().Key(key).Label(label).
			Style(s.Height(scaled(32)), s.NoShrink(true), s.Padding(0, 8), s.Radius(8), s.Gap(8), s.Align(s.Center), s.Justify(s.Start), s.Hover(s.Background(s.Palette.SurfaceHover)))
	}
	ui.PopoverBase(anchor, b.open, func(panel ui.Element) {
		popupPanel(panel, 320)
		card().Style(s.Padding(6), s.Gap(2)).Children(func() {
			ui.Row().Style(s.Height(scaled(32)), s.Padding(0, 8), s.Gap(8), s.Align(s.Center), s.Radius(8), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
				ui.Icon(iconSearch).Style(fontSize(16), s.TextColor(s.Palette.TextMuted))
				in := ui.TextInputBase(b.query)
				in.Placeholder("Find a branch, or name a new one").Label("Find a branch").AutoFocus().Style(caret, s.Grow(1), s.MinWidth(0), fontSize(13))
				in.OnChange(a.do(func() {
					b.err = ""
					if b.more || b.query.Peek() == "" {
						a.loadBranches(e, gp, cwd, newBranchName(b.query.Peek()))
					}
				}))
				ui.Show(live(a, func() bool { return b.loading || b.switching }), func() { ui.Spinner() })
			})
			ui.Show(busy, func() {
				note(s.Palette.Warning, "An agent is working in this folder. Switch once it is done.")
			}, func() {
				ui.Show(live(a, func() bool { return gp.hasChanges }), func() {
					note(s.Palette.TextMuted, "Uncommitted changes come along. Git refuses to switch if it would overwrite one.")
				})
			})
			problem := live(a, func() string { return b.err })
			ui.Show(func() bool { return problem() != "" }, func() {
				ui.Text(problem).Selectable().Style(fontSize(12), s.TextColor(s.Palette.Danger), s.Padding(4, 8))
			})
			ui.ScrollView().Style(s.MaxHeight(func() float32 { return max(64, min(240, window.Get().Height-260)) })).Children(func() {
				ui.Column().Style(s.Gap(2)).Children(func() {
					ui.For(matching, func(r branch) string { return r.Name }, func(r branch) {
						elsewhere := r.WorktreePath != "" && r.WorktreePath != cwd && !r.Current
						line := row("branch-"+r.Name, r.Name).Disabled(func() bool { return off() || elsewhere })
						line.Children(func() {
							fg := s.Palette.Text
							if elsewhere {
								fg = s.Palette.TextMuted
							}
							ui.Text(r.Name).Style(fontSize(13), s.SingleLine(true), s.MinWidth(0), s.Shrink(1), s.TextColor(fg)).TruncateMiddle()
							ui.Spacer()
							side := func(text string) {
								ui.Text(text).Style(fontSize(12), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
							}
							switch {
							case r.Current:
								ui.Icon(iconCheck).Style(fontSize(16), s.TextColor(s.Palette.Text))
							case elsewhere:
								side("In another worktree")
							case r.IsRemote:
								side("Remote")
							}
						}).OnClick(a.do(func() {
							if r.Current { // nothing to switch to
								b.open.Set(false)
								return
							}
							a.switchBranch(e, gp, cwd, r.Name, false)
						}))
					})
					ui.Show(func() bool { return fresh() != "" }, func() {
						label := func() string { return "Create “" + fresh() + "”" }
						row("branch-create", "").Label(label).Disabled(off).Children(func() {
							ui.Text(label).Style(fontSize(13), s.SingleLine(true), s.MinWidth(0))
						}).OnClick(a.do(func() {
							if name := ui.Untrack(fresh); name != "" {
								a.switchBranch(e, gp, cwd, name, true)
							}
						}))
					})
					ui.Show(live(a, func() bool {
						list, isNew := b.matching(b.query.Get())
						return len(list) == 0 && !isNew && !b.loading && b.err == ""
					}), func() { note(s.Palette.TextMuted, "No branches.") })
				})
			})
			ui.Box().Style(s.Height(1), s.Margin(4, 0), s.Background(s.Palette.Border), s.NoShrink(true))
			ui.Text(live(a, func() string { return syncText(gp.hasUpstream, gp.aheadCount, gp.behindCount) })).
				Style(fontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(4, 8))
		})
	}, ui.Placement{Align: s.End, Offset: 6})
}

func newBranchPicker() branchPicker {
	return branchPicker{open: ui.NewSignal(false), query: ui.NewSignal("")}
}
