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

// The git actions of the commit area and its menu, as git.runStackedAction
// names them. The menu has a line after gitCommitPushPR.
const (
	gitCommit       = "commit"
	gitCommitPush   = "commit_push"
	gitCommitPushPR = "commit_push_pr"
	gitPush         = "push"
	gitCreatePR     = "create_pr"
)

var gitChoices = []struct{ action, label string }{
	{gitCommitPush, "Commit & push"},
	{gitCommit, "Commit"},
	{gitCommitPushPR, "Commit, push & create PR"},
	{gitPush, "Push"},
	{gitCreatePR, "Create PR"},
}

// pushable reports that there is a branch and somewhere to push it: without an
// upstream the server publishes it to the primary remote.
func (gp *gitPanel) pushable() bool {
	return gp.refName != "" && (gp.hasUpstream || gp.hasRemote)
}

// mainAction is the next sensible step. It falls back to Commit where the
// push would be refused, as the mobile app does.
func (gp *gitPanel) mainAction() string {
	switch {
	case !gp.hasChanges:
		return gitPush
	case gp.pushable() && gp.behindCount == 0:
		return gitCommitPush
	}
	return gitCommit
}

// canGit reports that the action can run now. Called with e locked.
func (a *App) canGit(e *Env, gp *gitPanel, action string) bool {
	if e.conn.Kind != session.Ready || gp.running || !gp.isRepo {
		return false
	}
	push := gp.pushable() && gp.behindCount == 0
	openPR := gp.prURL != "" && (gp.prState == "" || gp.prState == "open")
	if th, ok := e.summary(a.threadID); ok {
		if pr := th.BranchPullRequest; pr != nil && (pr.Snapshot == nil || pr.Snapshot.State == "open") {
			openPR = true
		}
	}
	pr := gp.sourceProvider != "" && !openPR
	switch action {
	case gitCommit:
		return gp.hasChanges
	case gitCommitPush:
		return gp.hasChanges && push
	case gitCommitPushPR:
		return gp.hasChanges && push && pr
	case gitPush:
		return push && gp.aheadCount > 0
	case gitCreatePR:
		return push && pr && gp.aheadOfDefault > 0
	}
	return false
}

func (a *App) runGitAction(e *Env, cwd, action string) {
	gp := a.getGitPanel(e)
	if gp.running {
		return
	}
	key := a.gitPanelKey(e)
	gp.running, gp.runningAction = true, action
	gp.actionErr, gp.result, gp.resultURL, gp.resultSig = "", "", "", ""

	input := map[string]any{
		"actionId": session.NewID(),
		"cwd":      cwd,
		"action":   action,
	}
	if msg := strings.TrimSpace(gp.commitMsg.Peek()); msg != "" {
		input["commitMessage"] = msg
	}
	if a.threadID != "" {
		input["threadId"] = a.threadID
	}

	later(a, func(ctx context.Context) (gitRunResult, error) {
		var res gitRunResult
		raw, err := e.backend.Call(ctx, "git.runStackedAction", input)
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		return res, err
	}, func(res gitRunResult, err error) {
		gp.running = false
		// Without the commit area in sight a toast says how it went.
		report := func(text string) {
			if !a.rightPanelOpen[key] || a.gitPanelKey(e) != key || gp.view != panelChanges || gp.source != "working" {
				a.toast = text
			}
		}
		if err != nil {
			gp.actionErr = friendly(err)
			report(gp.actionErr)
			return
		}
		gp.result = res.Toast.Title
		if res.Toast.Description != "" {
			gp.result += " — " + res.Toast.Description
		}
		if res.Pr.URL != nil && (res.Pr.Status == "created" || res.Pr.Status == "opened_existing") {
			gp.resultURL = *res.Pr.URL
		}
		report(gp.result)
		if strings.Contains(action, "commit") && res.Commit.Status == "created" {
			gp.commitMsg.Set("")
		}
		gp.loading = false
		a.loadGitStatus(e, cwd)
	})
}

// commitState is what the commit area shows.
type commitState struct {
	shown, dirty, button bool
	main                 string
	mainOK, behind       bool
	running              string
	err, result, url     string
	modelErr             string
}

// commitStateNow is called with e locked.
func (a *App) commitStateNow(e *Env, gp *gitPanel) commitState {
	st := commitState{
		dirty: gp.hasChanges, main: gp.mainAction(), behind: gp.behindCount > 0,
		err: gp.actionErr, result: gp.result, url: gp.resultURL, modelErr: gp.modelErr,
	}
	if gp.running {
		st.running = gp.runningAction
	}
	st.mainOK = a.canGit(e, gp, st.main)
	st.button = gp.hasChanges || gp.aheadCount > 0 && gp.pushable() || gp.running
	st.shown = gp.isRepo && (st.button || st.err != "" || st.result != "")
	return st
}

func (st commitState) label() string {
	switch st.running {
	case "":
	case gitPush:
		return "Pushing…"
	case gitCreatePR:
		return "Creating PR…"
	default:
		return "Committing…"
	}
	for _, c := range gitChoices {
		if c.action == st.main {
			return c.label
		}
	}
	return ""
}

// commitArea commits, pushes and opens pull requests, below the working tree.
func (a *App) commitArea(e *Env, gp *gitPanel, cwd string) {
	now := live(a, func() commitState { return a.commitStateNow(e, gp) })
	ui.Show(func() bool { return now().shown }, func() {
		ui.Column().Style(s.Gap(8), s.Padding(12, 16), s.NoShrink(true), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border)).Children(func() {
			ui.Show(func() bool { return now().err != "" || now().result != "" }, func() { commitReport(now) })
			ui.Show(func() bool { return now().dirty && now().button }, func() {
				ui.TextAreaBase(gp.commitMsg).
					Placeholder("Message (empty = written for you)").
					Lines(1, 4).
					Label("Commit message").
					Style(fontSize(13), s.LineHeight(18.0/13), s.Padding(6, 12), s.Radius(8), s.NoShrink(true), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
			})
			ui.Show(func() bool { return now().button }, func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Row().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
						ui.Show(func() bool { return now().dirty }, func() { a.commitModel(e, gp) })
					})
					a.commitButton(e, gp, cwd, now)
				})
			})
			ui.Show(func() bool { return now().dirty && now().modelErr != "" }, func() {
				ui.Text(func() string { return now().modelErr }).Selectable().Style(fontSize(12), s.TextColor(s.Palette.Danger))
			})
		})
	})
}

// commitReport is why the last action failed, or what it did.
func commitReport(now func() commitState) {
	ui.ScrollView().Style(s.MaxHeight(scaled(96)), s.NoShrink(true)).Children(func() {
		ui.Column().Style(s.Gap(4), s.Align(s.Start)).Children(func() {
			ui.Show(func() bool { return now().err != "" }, func() {
				ui.Text(func() string { return now().err }).Selectable().Style(fontSize(12), s.TextColor(s.Palette.Danger))
			})
			ui.Show(func() bool { return now().result != "" }, func() {
				ui.Text(func() string { return now().result }).Selectable().Style(fontSize(12), s.TextColor(s.Palette.TextMuted))
			})
			ui.Show(func() bool { return now().url != "" }, func() {
				ui.ButtonBase().Label("Open pull request").Tooltip(func() string { return now().url }).
					Style(s.Padding(2, 0), s.Radius(4)).
					Children(func() { ui.Text("Open PR").Style(fontSize(12), s.TextColor(s.Palette.Accent)) }).
					OnClick(func() { ui.Current().OpenURL(now().url) })
			})
		})
	})
}

// commitModel names the model that writes the message, and picks another.
func (a *App) commitModel(e *Env, gp *gitPanel) {
	muted := s.TextColor(s.Palette.TextMuted)
	name := live(a, func() string { return gp.textGenModelLabel(e) })
	b := ui.ButtonBase().Label("Change model").
		Tooltip(func() string { return "Writes the commit message: " + name() }).
		Style(s.Height(scaled(28)), s.Padding(0, 8), s.Margin(0, 0, 0, -8), s.Gap(6), s.Radius(8), s.Align(s.Center), s.Shrink(1), s.MinWidth(0),
			lit(gp.textGenModelOpen.Get, s.Palette.SurfacePressed, s.Palette.SurfaceHover)).
		Children(func() {
			ui.Icon(iconSparkles).Style(fontSize(16), muted, s.NoShrink(true))
			ui.Text(name).Style(fontSize(12), muted, s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
			ui.Icon(iconChevron).Style(fontSize(12), muted, s.NoShrink(true))
		}).
		OnClick(func() { gp.textGenModelOpen.Set(!gp.textGenModelOpen.Peek()) })
	a.textGenModelPopover(e, gp, b)
}

// commitButton is the accent button: its main part does the next step, the
// arrow holds the others.
func (a *App) commitButton(e *Env, gp *gitPanel, cwd string, now func() commitState) {
	part := func(b ui.Element) ui.Element {
		return b.Style(s.Height(scaled(28)), s.Align(s.Center), s.Justify(s.Center), s.Background(s.Palette.Accent),
			s.Hover(s.Opacity(0.9)), s.Disabled(s.Opacity(0.5)))
	}
	ink := s.TextColor(s.Palette.AccentText)
	ui.Row().Style(s.NoShrink(true)).Children(func() {
		label := func() string { return now().label() }
		tip := func() string {
			if now().behind && now().main == gitPush {
				return "Push: pull the remote's commits first"
			}
			return label()
		}
		part(ui.ButtonBase().Label(label).Tooltip(tip)).Disabled(func() bool { return !now().mainOK }).
			Style(s.Padding(0, 8), s.Radius(8, 0, 0, 8)).
			Children(func() { ui.Text(label).Style(fontSize(13), s.FontWeight(600), s.NoWrap(true), ink) }).
			OnClick(a.do(func() { a.runGitAction(e, cwd, now().main) }))
		part(ui.ButtonBase().Label("More commit actions").Tooltip("More commit actions")).Disabled(func() bool { return now().running != "" }).
			Style(s.Width(scaled(28)), s.Radius(0, 8, 8, 0), s.BorderWidth(0, 0, 0, 1), s.BorderColor(s.Palette.AccentText.Alpha(0.3))).
			Children(func() { ui.Icon(iconChevron).Style(fontSize(12), ink) }).
			PopoverMenuButton(func(m *ui.Menu) {
				menuLook(m)
				e.lock()
				main := gp.mainAction()
				off := map[string]bool{}
				for _, c := range gitChoices {
					off[c.action] = !a.canGit(e, gp, c.action)
				}
				e.unlock()
				for _, c := range gitChoices {
					action := c.action
					m.Item(c.label).Checked(action == main).Disabled(off[action]).
						OnClick(a.do(func() { a.runGitAction(e, cwd, action) }))
					if action == gitCommitPushPR {
						m.Separator()
					}
				}
			}, menuAt(s.End, gp.commitMenu))
	})
}

// statusSig tells two statuses apart, to drop a result once the tree moved on.
func (gp *gitPanel) statusSig() string {
	return fmt.Sprint(gp.refName, gp.files, gp.aheadCount, gp.behindCount, gp.prURL)
}
