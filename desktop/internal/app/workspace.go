package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// workspaceChoice is where a new thread runs: the project folder, or a fresh
// server-side worktree branched from base. It sticks per project.
type workspaceChoice struct {
	where *ui.Signal[int]    // 0 for the project folder, 1 for a new worktree
	base  *ui.Signal[string] // branch for a new worktree

	currentBranch string
	hasChanges    bool
	isRepo        bool
	statusLoaded  bool
	prNumber      int
	prURL         string
	prState       string
	prTitle       string
	prIsDraft     bool

	branches []branch
	more     bool
	notRepo  bool

	statusSeq int
	refsSeq   int

	serverOpen  *ui.Signal[bool]
	folderOpen  *ui.Signal[bool]
	branchOpen  *ui.Signal[bool]
	branchQuery *ui.Signal[string]

	loading       bool
	statusLoading bool
	switching     bool
	err           string
}

type refsResult struct {
	IsRepo     bool     `json:"isRepo"`
	Refs       []branch `json:"refs"`
	NextCursor *int     `json:"nextCursor"`
}

func (w *workspaceChoice) worktree() bool { return w.where.Peek() == 1 }

func (w *workspaceChoice) closePopovers() {
	w.serverOpen.Set(false)
	w.folderOpen.Set(false)
	w.branchOpen.Set(false)
}

func (a *App) workspace(key string) *workspaceChoice {
	w := a.workspaces[key]
	if w == nil {
		w = &workspaceChoice{
			where:       ui.NewSignal(0),
			base:        ui.NewSignal(""),
			serverOpen:  ui.NewSignal(false),
			folderOpen:  ui.NewSignal(false),
			branchOpen:  ui.NewSignal(false),
			branchQuery: ui.NewSignal(""),
		}
		a.workspaces[key] = w
	}
	return w
}

// isLocalServer reports whether e points to this computer.
func isLocalServer(e *Env) bool {
	u, err := url.Parse(e.cred.HTTPBase)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

func serverIcon(e *Env) *ui.SVG {
	if isLocalServer(e) {
		return iconMonitor
	}
	return iconServer
}

func slashBase(p string) string {
	return path.Base(strings.TrimRight(strings.ReplaceAll(p, "\\", "/"), "/"))
}

// matchingProjectOn finds the same project on target: first by non-empty
// RepoKey, falling back to case-insensitive title or folder basename only when
// the current project has no RepoKey.
func matchingProjectOn(target *Env, current state.Project) (state.Project, bool) {
	if target == nil {
		return state.Project{}, false
	}
	target.lock()
	defer target.unlock()
	if key := current.RepoKey(); key != "" {
		for _, p := range target.shell.Projects {
			if p.RepoKey() == key {
				return p, true
			}
		}
		return state.Project{}, false
	}
	base := slashBase(current.WorkspaceRoot)
	for _, p := range target.shell.Projects {
		if strings.EqualFold(p.Title, current.Title) || (base != "" && base != "." && base != "/" && strings.EqualFold(slashBase(p.WorkspaceRoot), base)) {
			return p, true
		}
	}
	return state.Project{}, false
}

// switchNewThreadServer moves to the new-thread page for targetProj on target,
// carrying over any typed draft text.
func (a *App) switchNewThreadServer(from, target *Env, targetProj state.Project) {
	w := a.workspace(a.draftKey(from))
	w.serverOpen.Set(false)
	if target.ID() == from.ID() && targetProj.ID == a.projectID {
		return
	}
	oldKey := a.draftKey(from)
	newKey := target.ID() + "/new/" + targetProj.ID
	if text := a.draftText(oldKey); text != "" {
		if prev := a.draftText(newKey); prev == "" {
			a.draft(newKey).Set(text)
		} else {
			a.draft(newKey).Set(prev + "\n\n" + text)
		}
		a.draft(oldKey).Set("")
		a.autosaveDrafts()
	}
	a.choose(itemID("new", target.ID(), targetProj.ID))
}

// refreshRefs reloads status and branches for the new-thread page regardless of
// whether Project folder or New worktree is selected.
func (a *App) refreshRefs() {
	e := a.env(a.envID)
	if e == nil || a.page != pageNewThread {
		return
	}
	e.lock()
	ready := e.conn.Kind == session.Ready
	root := a.projectRoot(e)
	e.unlock()
	if !ready || root == "" {
		return
	}
	w := a.workspace(a.draftKey(e))
	a.loadNewThreadStatusFor(e, w, root)
	a.loadRefsFor(e, w, root, "")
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

func (a *App) loadNewThreadStatusFor(e *Env, w *workspaceChoice, root string) {
	if root == "" {
		return
	}
	w.statusSeq++
	seq := w.statusSeq
	w.statusLoading = true
	later(a, func(ctx context.Context) (vcsStatusResult, error) {
		var res vcsStatusResult
		raw, err := e.backend.Call(ctx, "vcs.refreshStatus", map[string]any{"cwd": root, "localOnly": false})
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		return res, err
	}, func(res vcsStatusResult, err error) {
		if seq != w.statusSeq {
			return
		}
		w.statusLoading = false
		if err != nil {
			return
		}
		w.statusLoaded = true
		w.isRepo = res.IsRepo
		w.notRepo = !res.IsRepo
		w.hasChanges = res.HasWorkingTreeChanges
		if res.RefName != nil {
			w.currentBranch = *res.RefName
		} else {
			w.currentBranch = ""
		}
		w.prNumber, w.prURL, w.prState, w.prTitle, w.prIsDraft = 0, "", "", "", false
		if res.IsRepo && res.Pr != nil {
			w.prNumber = res.Pr.Number
			w.prURL = res.Pr.URL
			w.prState = res.Pr.State
			w.prTitle = res.Pr.Title
			w.prIsDraft = res.Pr.IsDraft
		}
	})
}

func (a *App) loadRefsFor(e *Env, w *workspaceChoice, root, query string) {
	if root == "" {
		return
	}
	w.refsSeq++
	seq := w.refsSeq
	w.loading, w.err = true, ""
	input := map[string]any{"cwd": root, "limit": loadedBranches, "includeMatchingRemoteRefs": true}
	if query != "" {
		input["query"] = query
	}
	later(a, func(ctx context.Context) (refsResult, error) {
		var res refsResult
		raw, err := e.backend.Call(ctx, "vcs.listRefs", input)
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		return res, err
	}, func(res refsResult, err error) {
		if seq != w.refsSeq {
			return
		}
		w.loading = false
		if err != nil {
			w.err = "Could not list branches: " + friendly(err)
			return
		}
		if !w.statusLoaded || res.IsRepo {
			w.notRepo = !res.IsRepo
			w.isRepo = res.IsRepo
		}
		w.branches = res.Refs
		w.more = res.NextCursor != nil
		// Pick a default base branch for New worktree mode.
		def, current, firstLocal, firstAny := "", "", "", ""
		for _, r := range res.Refs {
			if firstAny == "" {
				firstAny = r.Name
			}
			if !r.IsRemote && firstLocal == "" {
				firstLocal = r.Name
			}
			if r.IsDefault && def == "" {
				def = r.Name
			}
			if r.Current {
				current = r.Name
			}
		}
		if w.currentBranch == "" && current != "" {
			w.currentBranch = current
		}
		if query == "" && !slices.ContainsFunc(w.branches, func(r branch) bool { return r.Name == w.base.Peek() }) {
			w.base.Set(firstNonEmpty(def, current, firstLocal, firstAny))
		}
	})
}

func (w *workspaceChoice) matchingBranches(query string, allowCreate bool) (list []branch, isNew bool) {
	name := newBranchName(query)
	low := strings.ToLower(name)
	isNew = allowCreate && name != ""
	for _, r := range w.branches {
		if strings.Contains(strings.ToLower(r.Name), low) && len(list) < shownBranches {
			list = append(list, r)
		}
		if r.Name == name {
			isNew = false
		}
	}
	return list, isNew
}

// switchNewThreadBranch switches or creates a branch before any thread exists,
// so it does not call thread.metadata.update.
func (a *App) switchNewThreadBranch(e *Env, root, name string, create bool) {
	key := a.draftKey(e)
	w := a.workspace(key)
	if w.switching {
		return
	}
	w.switching, w.err = true, ""
	tag, input := "vcs.switchRef", map[string]any{"cwd": root, "refName": name}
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
		w.switching = false
		if err != nil {
			w.err = "Not switched: " + friendly(err)
			return
		}
		w.currentBranch = now
		w.err = ""
		w.branchOpen.Set(false)
		w.branchQuery.Set("")
		a.say("Switched to " + now)
		a.loadNewThreadStatusFor(e, w, root)
		a.loadRefsFor(e, w, root, "")
		if a.page == pageNewThread && a.envID == e.ID() && a.draftKey(e) == key {
			a.refs.composer.Focus()
		}
	})
}

// whereStrip is the 36-high bottom part of the New thread message box showing
// Server, Folder, Branch (or "from <branch>"), and the open PR.
func (a *App) whereStrip(e *Env, narrow func() bool) {
	w := a.workspace(a.draftKey(e))
	ready := live(a, func() bool { return e.conn.Kind == session.Ready })
	project := live(a, func() state.Project {
		if p := a.pageProject(e); p != nil {
			return *p
		}
		return state.Project{}
	})
	root := func() string { return project().WorkspaceRoot }
	busy := live(a, func() bool {
		r := project().WorkspaceRoot
		return r != "" && e.folderBusy(r)
	})
	isWorktree := func() bool { return w.where.Get() == 1 }
	notRepo := live(a, func() bool { return w.notRepo })
	multiServer := live(a, func() bool { return len(a.envs) > 1 })

	// Only refresh on an offline -> online transition; initial mount is already loaded by choose().
	lastReady := ui.Untrack(ready)
	ui.Watch(ready, func(now, _ bool) {
		if now && !lastReady {
			a.refreshRefs()
		}
		lastReady = now
	})

	stripArrow := func(ink func() s.Color) {
		ui.Icon(iconChevron).Style(iconSize(12), s.NoShrink(true), s.TextColor(ink))
	}

	ui.Row().Style(high(36), s.Background(pal.sidebar), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border),
		s.Padding(0, 4), s.Gap(4), s.Align(s.Center), s.Wrap(false), s.MinWidth(0)).Children(func() {
		// 1. Server
		serverInk := func() s.Color {
			if w.serverOpen.Get() {
				return s.Palette.Text
			}
			return s.Palette.TextMuted
		}
		serverMaxW := func() float32 {
			if narrow() {
				return 96
			}
			return scaled(160)()
		}
		serverContent := func() {
			ui.Icon(serverIcon(e)).Style(iconSize(16), s.NoShrink(true), s.TextColor(serverInk))
			ui.Text(e.Label()).Style(textControl, s.SingleLine(true), s.MinWidth(0), s.Shrink(1), s.MaxWidth(serverMaxW), s.TextColor(s.Palette.Text)).TruncateMiddle()
			ui.Show(func() bool { return !ready() }, func() {
				ui.Box().Style(s.Width(8), s.Height(8), s.Radius(999), s.NoShrink(true), s.Background(s.Palette.Danger))
				ui.Text("Offline").Style(textControl, s.NoWrap(true), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
			})
			ui.Show(multiServer, func() { stripArrow(serverInk) })
		}
		serverLabel := func() string {
			label := "Server: " + e.Label()
			if !ready() {
				label += ", Offline"
			}
			return label
		}
		serverBtn := ui.Box().Style(s.NoShrink(true)).Children(func() {
			ui.Show(multiServer, func() {
				chipButton(serverLabel, w.serverOpen.Get).
					Style(s.NoShrink(true)).
					Children(serverContent).
					OnClick(a.do(func() {
						next := !w.serverOpen.Peek()
						w.closePopovers()
						w.serverOpen.Set(next)
					}))
			}, func() {
				ui.Row().Label(serverLabel).Style(high(28), s.Padding(0, 8), s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(serverContent)
			})
		})
		a.serverMenuPopover(e, w, project, serverBtn)

		// 2. Folder
		folderLabel := func() string {
			if isWorktree() {
				return "New worktree"
			}
			return "Project folder"
		}
		folderDisabled := func() bool { return !ready() || notRepo() }
		folderInk := func() s.Color {
			if folderDisabled() {
				return pal.textFaint()
			}
			return s.Palette.Text
		}
		folderIconInk := func() s.Color {
			if folderDisabled() {
				return pal.textFaint()
			}
			if w.folderOpen.Get() {
				return s.Palette.Text
			}
			return s.Palette.TextMuted
		}
		folderBtn := chipButton(folderLabel, w.folderOpen.Get).
			Tooltip(folderLabel).
			Disabled(folderDisabled).
			Style(s.NoShrink(true), s.Disabled(s.Opacity(1))).
			Children(func() {
				ui.DynamicOn(isWorktree, func(wt bool) {
					icon := iconFolder
					if wt {
						icon = iconFolderGit2
					}
					ui.Icon(icon).Style(iconSize(16), s.NoShrink(true), s.TextColor(folderIconInk))
				})
				ui.Show(func() bool { return !narrow() }, func() {
					ui.Text(folderLabel).Style(textControl, s.NoWrap(true), s.TextColor(folderInk))
				})
				ui.Show(func() bool { return !folderDisabled() }, func() {
					stripArrow(folderIconInk)
				})
			}).
			OnClick(a.do(func() {
				next := !w.folderOpen.Peek()
				w.closePopovers()
				w.folderOpen.Set(next)
			}))
		a.folderMenuPopover(e, w, folderBtn)

		// 3. Branch (or "from <branch>" in worktree mode)
		branchName := live(a, func() string { return firstNonEmpty(w.currentBranch, "Branch") })
		baseName := func() string { return firstNonEmpty(w.base.Get(), "branch") }
		changed := live(a, func() bool { return w.hasChanges })
		branchCanOpen := func() bool {
			return ready() && !notRepo() && (isWorktree() || !busy())
		}
		branchMuted := func() bool { return !ready() || notRepo() }
		branchTextInk := func() s.Color {
			if branchMuted() {
				return pal.textFaint()
			}
			return s.Palette.Text
		}
		branchIconInk := func() s.Color {
			if branchMuted() {
				return pal.textFaint()
			}
			if w.branchOpen.Get() {
				return s.Palette.Text
			}
			return s.Palette.TextMuted
		}
		branchAria := func() string {
			switch {
			case notRepo():
				return "No git in this folder"
			case !ready():
				return "Branch " + branchName()
			case isWorktree():
				return "Branch from " + baseName()
			default:
				out := "Branch " + branchName()
				if changed() {
					out += ", uncommitted changes"
				}
				return out
			}
		}
		branchTip := func() string {
			if !isWorktree() && changed() && ready() && !notRepo() {
				return "Uncommitted changes"
			}
			return ""
		}
		branchContent := func() {
			ui.DynamicOn(func() string {
				switch {
				case notRepo():
					return "nogit"
				case isWorktree() && ready():
					return "worktree"
				default:
					return "root"
				}
			}, func(mode string) {
				switch mode {
				case "nogit":
					ui.Text("No git in this folder").Style(textControl, s.SingleLine(true), s.MinWidth(0), s.Shrink(1), s.TextColor(pal.textFaint))
				case "worktree":
					ui.Icon(iconGitBranchPlus).Style(iconSize(16), s.NoShrink(true), s.TextColor(branchIconInk))
					ui.Row().Style(s.Gap(4), s.Align(s.Center), s.MinWidth(0), s.Shrink(1)).Children(func() {
						ui.Text("from").Style(textControl, s.NoWrap(true), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
						ui.Text(baseName).Style(textControl, s.SingleLine(true), s.MinWidth(0), s.Shrink(1), s.TextColor(s.Palette.Text)).TruncateMiddle()
					})
				default:
					ui.Icon(iconGitBranch).Style(iconSize(16), s.NoShrink(true), s.TextColor(branchIconInk))
					ui.Text(branchName).Style(textControl, s.SingleLine(true), s.MinWidth(0), s.Shrink(1), s.TextColor(branchTextInk)).TruncateMiddle()
					ui.Show(func() bool { return ready() && changed() }, func() {
						ui.Box().Tooltip("Uncommitted changes").Style(s.Width(6), s.Height(6), s.Radius(999), s.NoShrink(true), s.Background(s.Palette.Warning))
					})
				}
			})
			ui.Show(branchCanOpen, func() { stripArrow(branchIconInk) })
		}
		branchBtn := ui.Box().Style(s.MinWidth(0), s.Shrink(1)).Children(func() {
			ui.Show(branchCanOpen, func() {
				chipButton(branchAria, w.branchOpen.Get).
					Tooltip(branchTip).
					Style(s.MinWidth(0), s.Shrink(1)).
					Children(branchContent).
					OnClick(a.do(func() {
						next := !w.branchOpen.Peek()
						w.closePopovers()
						w.branchOpen.Set(next)
						if next {
							w.branchQuery.Set("")
							w.err = ""
							a.loadRefsFor(e, w, root(), "")
							a.loadNewThreadStatusFor(e, w, root())
						}
					}))
			}, func() {
				// Non-interactive row keeps full contrast when busy (ntw-10) and faint when offline/non-git (ntw-09).
				ui.Row().Label(branchAria).Tooltip(branchTip).
					Style(high(28), s.Padding(0, 8), s.Gap(8), s.Align(s.Center), s.MinWidth(0), s.Shrink(1)).
					Children(branchContent)
			})
		})
		a.newThreadBranchPopover(e, w, root, isWorktree, branchBtn)

		// 4. Pull request (right-aligned, online + Project folder + open PR only)
		ui.Box().Style(s.Grow(1), s.MinWidth(0))
		prNum := live(a, func() int {
			if !ready() || isWorktree() || w.prNumber <= 0 || w.prState != "open" {
				return 0
			}
			return w.prNumber
		})
		ui.Show(func() bool { return prNum() > 0 }, func() {
			prLabel := func() string { return "#" + strconv.Itoa(prNum()) }
			prTip := live(a, func() string { return firstNonEmpty(w.prTitle, "Open pull request "+prLabel()) })
			prURL := live(a, func() string { return w.prURL })
			chipButton(func() string { return "Pull request " + prLabel() }, never).
				Tooltip(prTip).
				Style(s.NoShrink(true)).
				Children(func() {
					ui.Icon(iconGitPullRequest).Style(iconSize(16), s.NoShrink(true), s.TextColor(s.Palette.Success))
					ui.Text(prLabel).Style(textControl, s.NoWrap(true), s.TextColor(s.Palette.Text))
				}).
				OnClick(func() {
					if u := prURL(); u != "" {
						ui.Current().OpenURL(u)
					}
				})
		})
	})
}

func (a *App) serverMenuPopover(e *Env, w *workspaceChoice, current func() state.Project, anchor ui.Element) {
	framedPopover(anchor, w.serverOpen, 280, s.Of(s.Padding(4), s.Gap(listGap)), ui.Placement{Align: s.Start, Offset: 8}, func() {
		cur := ui.Untrack(current)
		for _, target := range a.envs {
			matched, ok := matchingProjectOn(target, cur)
			same := target.ID() == e.ID() && ok && matched.ID == cur.ID
			detail := cur.Title + " is not added here"
			if ok {
				detail = shortenPath(matched.WorkspaceRoot)
			}
			row := listRow(target.Label(), func() bool { return same }).
				Key("ntw-server-"+target.ID()).
				Disabled(!ok).
				Style(tall(48), s.NoShrink(true), s.Padding(4, 8), s.Gap(8)).
				Children(func() {
					ui.Icon(serverIcon(target)).Style(iconSize(16), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
					ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
						ui.Text(target.Label()).Style(textControl, semibold, s.SingleLine(true), s.TextColor(s.Palette.Text))
						ui.Text(detail).Style(textSmall, s.SingleLine(true), s.TextColor(s.Palette.TextMuted)).TruncateMiddle()
					})
					checkMark(func() bool { return same })
				})
			if ok {
				t, mp := target, matched
				row.OnClick(a.do(func() { a.switchNewThreadServer(e, t, mp) }))
			}
		}
	})
}

func (a *App) folderMenuPopover(e *Env, w *workspaceChoice, anchor ui.Element) {
	framedPopover(anchor, w.folderOpen, 336, s.Of(s.Padding(4), s.Gap(listGap)), ui.Placement{Align: s.Start, Offset: 8}, func() {
		option := func(idx int, icon *ui.SVG, title, desc string) {
			on := func() bool { return w.where.Get() == idx }
			listRow(title, on).
				Key("ntw-folder-"+strconv.Itoa(idx)).
				Style(tall(48), s.NoShrink(true), s.Padding(4, 8), s.Gap(8)).
				Children(func() {
					ui.Icon(icon).Style(iconSize(16), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
					ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
						ui.Text(title).Style(textControl, semibold, s.SingleLine(true), s.TextColor(s.Palette.Text))
						ui.Text(desc).Style(textSmall, s.SingleLine(true), s.TextColor(s.Palette.TextMuted))
					})
					checkMark(on)
				}).
				OnClick(a.do(func() {
					w.where.Set(idx)
					w.folderOpen.Set(false)
					a.refreshRefs()
					a.refs.composer.Focus()
				}))
		}
		option(0, iconFolder, "Project folder", "Works directly in your files")
		option(1, iconFolderGit2, "New worktree", "A separate copy, so your files stay untouched")
	})
}

func (a *App) newThreadBranchPopover(e *Env, w *workspaceChoice, root func() string, isWorktree func() bool, anchor ui.Element) {
	window := ui.Current().Size()
	ui.DynamicOn(isWorktree, func(wt bool) {
		width := float32(360)
		placeholder := "Find a branch, or name a new one"
		if wt {
			width = 320
			placeholder = "Find a branch"
		}
		matching := live(a, func() []branch {
			list, _ := w.matchingBranches(w.branchQuery.Get(), !wt)
			return list
		})
		fresh := live(a, func() string {
			if wt {
				return ""
			}
			if _, isNew := w.matchingBranches(w.branchQuery.Get(), true); isNew && !w.loading {
				return newBranchName(w.branchQuery.Get())
			}
			return ""
		})
		off := live(a, func() bool { return w.switching || e.conn.Kind != session.Ready })
		hasChanges := live(a, func() bool { return !wt && w.hasChanges })

		framedPopover(anchor, w.branchOpen, width, s.Of(s.Padding(4), s.Gap(4)), ui.Placement{Align: s.Start, Offset: 8}, func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				in := findField(w.branchQuery)
				in.Placeholder(placeholder).Label("Find a branch").AutoFocus().Style(s.Grow(1), s.MinWidth(0))
				in.OnChange(a.do(func() {
					w.err = ""
					if w.more || w.branchQuery.Peek() == "" {
						a.loadRefsFor(e, w, root(), newBranchName(w.branchQuery.Peek()))
					}
				}))
				ui.Show(live(a, func() bool { return w.loading || w.switching }), func() { ui.Spinner() })
			})
			problem := live(a, func() string { return w.err })
			ui.Show(func() bool { return problem() != "" }, func() {
				ui.Text(problem).Selectable().Style(textSmall, s.TextColor(s.Palette.Danger), s.Padding(4, 8))
			})
			ui.ScrollView().Style(s.MaxHeight(func() float32 { return max(64, min(240, window.Get().Height-260)) })).Children(func() {
				ui.Column().Style(s.Gap(listGap)).Children(func() {
					ui.For(matching, func(r branch) string { return r.Name }, func(r branch) {
						name := r.Name
						lookup := func() branch {
							for _, b := range w.branches {
								if b.Name == name {
									return b
								}
							}
							return r
						}
						entry := live(a, lookup)
						elsewhere := func() bool {
							b := entry()
							return !wt && b.WorktreePath != "" && b.WorktreePath != root() && !b.Current
						}
						on := func() bool {
							if wt {
								return w.base.Get() == name
							}
							return entry().Current
						}
						fg := func() s.Color {
							if elsewhere() {
								return s.Palette.TextMuted
							}
							return s.Palette.Text
						}
						subtitle := func() string {
							b := entry()
							switch {
							case elsewhere():
								return "In another worktree"
							case wt && b.Current:
								return "Current"
							case b.IsRemote:
								return "Remote"
							default:
								return ""
							}
						}
						line := listRow(name, on).Key("ntw-branch-" + name).Style(s.NoShrink(true)).Disabled(func() bool { return off() || elsewhere() })
						line.Children(func() {
							ui.Icon(iconGitBranch).Style(iconSize(16), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
							ui.Text(name).Style(textControl, s.SingleLine(true), s.MinWidth(0), s.Shrink(1), s.TextColor(fg)).TruncateMiddle()
							ui.Spacer()
							ui.Show(on, func() {
								ui.Icon(iconCheck).Style(iconSize(16), s.NoShrink(true), s.TextColor(s.Palette.Text))
							}, func() {
								ui.Show(func() bool { return subtitle() != "" }, func() {
									ui.Text(subtitle).Style(textSmall, s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
								})
							})
						}).OnClick(a.do(func() {
							if wt {
								w.base.Set(name)
								w.branchOpen.Set(false)
								w.branchQuery.Set("")
								a.refs.composer.Focus()
								return
							}
							if lookup().Current {
								w.branchOpen.Set(false)
								return
							}
							a.switchNewThreadBranch(e, ui.Untrack(root), name, false)
						}))
					})
					ui.Show(func() bool { return fresh() != "" }, func() {
						label := func() string { return "Create “" + fresh() + "”" }
						listRow(label).Key("ntw-branch-create").Style(s.NoShrink(true)).Disabled(off).Children(func() {
							ui.Text(label).Style(textControl, s.SingleLine(true), s.MinWidth(0))
						}).OnClick(a.do(func() {
							if name := ui.Untrack(fresh); name != "" {
								a.switchNewThreadBranch(e, root(), name, true)
							}
						}))
					})
					ui.Show(live(a, func() bool {
						list, isNew := w.matchingBranches(w.branchQuery.Get(), !wt)
						return len(list) == 0 && !isNew && !w.loading && w.err == ""
					}), func() {
						ui.Text("No branches.").Style(textSmall, s.TextColor(s.Palette.TextMuted), s.Padding(4, 8))
					})
				})
			})
			ui.Show(hasChanges, func() {
				ui.Box().Style(s.Height(1), s.Margin(4, 0), s.Background(s.Palette.Border), s.NoShrink(true))
				ui.Text("Uncommitted changes come along when you switch.").
					Style(textSmall, s.TextColor(s.Palette.TextMuted), s.Padding(4, 8))
			})
		})
	})
}

// newThreadNote sits 12 below the message box for offline servers or busy folders.
func (a *App) newThreadNote(e *Env) {
	w := a.workspace(a.draftKey(e))
	offline := live(a, func() bool { return e.conn.Kind != session.Ready })
	busy := live(a, func() bool {
		if e.conn.Kind != session.Ready || w.where.Get() == 1 {
			return false
		}
		p := a.pageProject(e)
		return p != nil && p.WorkspaceRoot != "" && e.folderBusy(p.WorkspaceRoot)
	})
	ui.Show(offline, func() {
		ui.Row().Style(s.Margin(12, 0, 0, 0), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Icon(iconCircleAlert).Style(iconSize(16), s.NoShrink(true), s.TextColor(s.Palette.Danger))
			ui.Text(e.Label()+" is not connected. Your text stays here until it is back.").
				Style(textControl, s.TextColor(s.Palette.TextMuted), s.MinWidth(0), s.Shrink(1))
		})
	})
	ui.Show(busy, func() {
		ui.Row().Style(s.Margin(12, 0, 0, 0), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Icon(iconCircleAlert).Style(iconSize(16), s.NoShrink(true), s.TextColor(s.Palette.Warning))
			ui.Text("An agent is already working in this folder.").
				Style(textControl, s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(0))
			normalButton("Use new worktree").OnClick(a.do(func() {
				w.where.Set(1)
				a.refreshRefs()
				a.refs.composer.Focus()
			}))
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
