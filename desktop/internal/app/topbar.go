package app

import (
	"fmt"
	"math"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

const (
	// ringDotAt is how used a limit is when the ring says so with a dot.
	ringDotAt = 90
)

// tightSize keeps an icon button of a narrow bar at 28 while the text grows,
// so that all of them fit the smallest window.
func tightSize(narrow func() bool) s.Attr {
	return s.Dynamic(func() s.Attr {
		if !narrow() {
			return s.Attr{}
		}
		return s.Of(s.Width(28), s.Height(28))
	})
}

// topBar is the header of the thread and new thread pages.
func (a *App) topBar(e *Env, at func() workplace, inThread bool, narrow, panelOpen func() bool) {
	pick := func(wide, slim float32) func() float32 {
		return func() float32 {
			if narrow() {
				return slim
			}
			return wide
		}
	}
	// In the narrowest pages, a child thread's buttons need the smaller gap.
	gap := func() float32 {
		if a.mainWidth() < 500 {
			return 8
		}
		return pick(16, 12)()
	}
	a.windowBar(gap, func() {
		ui.Show(live(a, a.folded), func() { a.sidebarButton().Style(tightSize(narrow), a.barInk()) })
		child := live(a, func() bool { th, ok := e.summary(a.threadID); return inThread && ok && !th.IsListed() })
		cell := ui.Row().Style(s.Grow(1), s.Basis(0), s.Align(s.Center), s.Overflow(s.Clip), s.Dynamic(func() s.Attr {
			// The way back to the parent is never cut away.
			if child() {
				return s.MinWidth(28)
			}
			return s.MinWidth(0)
		}))
		cell.Children(func() { a.barTitle(e, inThread, narrow) })
		if inThread {
			a.folderWarning(e, narrow)
		}
		ui.DynamicOn(at, func(w workplace) {
			if w.cwd == "" || !inThread {
				return
			}
			// The branch gives way; the buttons beside it keep their size.
			ui.Row().Style(s.Gap(4), s.Align(s.Center), a.barInk()).Children(func() {
				a.branchButton(e, w.cwd, narrow)
				ui.Show(func() bool { return !a.barTight() }, func() {
					a.prBadge(e, w.projectID, narrow)
					a.issueBadge(e, w.projectID, narrow)
				})
			})
		})
		if !inThread {
			return
		}
		summary := live(a, func() state.ThreadSummary { th, _ := e.summary(a.threadID); return th })
		ui.Show(func() bool { return summary().ID != "" }, func() { a.ringButton(e, narrow) })
		threadID := a.threadID
		ui.Row().Style(s.Gap(4), s.Align(s.Center), s.NoShrink(true), a.barInk()).Children(func() {
			a.childHeaderStop(e, narrow)
			ui.Show(func() bool { return at().cwd != "" }, func() {
				a.scriptMenu(e, narrow)
				ui.DynamicOn(panelOpen, func(open bool) {
					label := "Show changes panel"
					if open {
						label = "Hide changes panel"
					}
					toggleIconButton(iconPanelRight, label, func() bool { return open }).Style(tightSize(narrow)).
						OnClick(a.do(func() { a.toggleChangesPanel(e, a.threadCwd(e, a.threadID)) }))
				})
			})
			ui.Show(func() bool { return summary().ID != "" }, func() { a.moreButton(e, threadID, narrow) })
		})
	})
}

// outsideFolder names the folder of a thread that works outside its project's,
// as parent/folder, and is "" inside it. Called with e locked.
func (a *App) outsideFolder(e *Env) string {
	cwd, root := e.workFolder(a.threadID)
	if cwd == "" || root == "" {
		return ""
	}
	slashed := func(s string) string { return strings.TrimRight(strings.ReplaceAll(s, "\\", "/"), "/") }
	dir, root := slashed(cwd), slashed(root)
	if dir == root || strings.HasPrefix(dir, root+"/") {
		return ""
	}
	parts := strings.Split(dir, "/")
	return strings.Join(parts[max(len(parts)-2, 0):], "/")
}

// folderWarning says that the thread works elsewhere than its project.
func (a *App) folderWarning(e *Env, narrow func() bool) {
	folder := live(a, func() string { return a.outsideFolder(e) })
	says := func() string { return "Working in " + folder() }
	ui.Show(func() bool { return folder() != "" }, func() {
		ui.Row().Role(ui.RoleStatus).Label(says).Tooltip(says).Style(s.Gap(8), s.Align(s.Center), s.MinWidth(0), s.Shrink(1)).Children(func() {
			ui.Icon(iconTriangleAlert).Style(iconSize(16), s.TextColor(s.Palette.Warning), s.NoShrink(true))
			ui.Show(func() bool { return !narrow() }, func() {
				ui.Text(says).Style(textSmall, s.TextColor(s.Palette.Warning), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
			})
		})
	})
}

// panelTabButton opens the panel on a tab, filled while the tab shows.
func (a *App) panelTabButton(e *Env, icon *ui.SVG, label string, view panelView, narrow func() bool) {
	shown := live(a, func() bool { return a.rightPanelOpen[a.gitPanelKey(e)] && a.getGitPanel(e).view == view })
	toggleIconButton(icon, label, shown).Style(tightSize(narrow)).OnClick(a.do(func() { a.togglePanelTab(e, view) }))
}

// barTitle is the parent of a child thread, the title and the status, which
// keeps beside the title rather than the far end. The title's tooltip says the
// project too.
func (a *App) barTitle(e *Env, inThread bool, narrow func() bool) {
	a.parentLink(e, narrow)
	heading := live(a, func() string { return a.threadHeading(e) })
	project := live(a, func() string {
		if p := a.pageProject(e); inThread && p != nil {
			return p.Title
		}
		return ""
	})
	// The title is cut first.
	ui.Show(func() bool { return project() != "" && a.sidebarHidden.Get() && !narrow() }, func() {
		ui.Text(func() string { return project() + " /" }).Style(textBody, s.TextColor(s.Palette.TextMuted), s.SingleLine(true),
			s.MaxWidth(scaled(160)), s.MinWidth(0), s.Shrink(1), s.Margin(0, 4, 0, 0), a.barInk())
	})
	title := ui.Text(heading).Style(a.barInk(), textBody, s.FontWeight(600), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
	if !inThread {
		return
	}
	title.Tooltip(func() string {
		if project() == "" {
			return ""
		}
		return project() + " / " + heading()
	})
	ui.DynamicOn(live(a, func() threadStatus {
		th, _ := e.summary(a.threadID)
		return statusOf(th, false, time.Now())
	}), func(st threadStatus) {
		if st.word == "" {
			return
		}
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true), s.Dynamic(func() s.Attr {
			if narrow() {
				return s.MarginLeft(8)
			}
			return s.MarginLeft(12)
		})).Children(func() {
			statusMark(st, narrow, textSmall, 1)
		})
	})
}

// attentionDot marks the corner of the button it is a child of.
func attentionDot() {
	ui.Box().Style(s.Position(s.Absolute), s.Top(3), s.Right(3), s.Width(6), s.Height(6), s.Radius(4), s.Background(s.Palette.Warning))
}

// contextUsage is the open thread's, zero while not reported.
func (a *App) contextUsage(e *Env) func() state.TokenUsage {
	return live(a, func() state.TokenUsage {
		if th := a.loaded(e); th != nil {
			if u, ok := th.ContextUsage(); ok {
				return u
			}
		}
		return state.TokenUsage{}
	})
}

// modelLimits are the allowances the open thread's model counts against.
func (a *App) modelLimits(e *Env) func() []state.UsageWindow {
	return live(a, func() []state.UsageWindow {
		sel, p, _ := a.pageModel(e)
		return p.ModelWindows(sel.Model, time.Now())
	})
}

// contextSays is the context window in words, as used.
func contextSays(u state.TokenUsage) string {
	switch {
	case u.UpdatedAt == "":
		return "not reported yet"
	case u.MaxTokens <= 0:
		return state.ShortTokens(u.UsedTokens) + " tokens used"
	}
	return fmt.Sprintf("%d%% used", u.Percent())
}

type ringState struct {
	percent int // -1 while unknown
	limit   int // the most used of the model's limits
	says    string
}

// ringButton shows how full the context is and opens the ring popup.
func (a *App) ringButton(e *Env, narrow func() bool) {
	usage, limits := a.contextUsage(e), a.modelLimits(e)
	now := func() ringState {
		u := usage()
		st := ringState{percent: -1, says: "Context window: " + contextSays(u)}
		if u.UpdatedAt != "" {
			st.percent = u.Percent()
		}
		for _, w := range limits() {
			st.limit = max(st.limit, w.Used())
		}
		if st.limit >= ringDotAt {
			st.says += ", a usage limit is nearly reached"
		}
		return st
	}
	open := a.ring.open
	b := plainIconButton(func() string { return now().says }).
		Style(lit(open.Get, s.Palette.SurfacePressed, s.Palette.SurfaceHover), tightSize(narrow)).
		Children(func() {
			ui.DynamicOn(now, func(st ringState) {
				ui.Box().Style(s.Width(scaled(16)), s.Height(scaled(16))).Draw(func(p *ui.Painter, r ui.Rect) {
					drawRing(p, r, st)
				})
			})
		}).
		OnClick(a.do(func() {
			a.ring.planOpen.Set(false)
			open.Set(!open.Peek())
		}))
	a.ringPopup(e, b)
}

// drawRing fills clockwise from the top.
func drawRing(p *ui.Painter, r ui.Rect, st ringState) {
	k := r.W / 16
	line := 2.5 * k
	cx, cy, radius := r.X+r.W/2, r.Y+r.H/2, (r.W-line)/2
	p.StrokePath(new(ui.Path).Circle(cx, cy, radius), line, s.Palette.Text.Alpha(0.18))
	if st.percent > 0 {
		p.StrokePath(arc(cx, cy, radius, min(float32(st.percent)/100, 1)), line, meterColor(st.percent))
	}
	if st.limit >= ringDotAt {
		p.FillPath(new(ui.Path).Circle(r.X+r.W-k, r.Y+k, 3*k), meterColor(st.limit))
	}
}

// arc is the part of a circle from its top, clockwise, in quarters.
func arc(cx, cy, r, part float32) *ui.Path {
	const handle = 0.5522847 // of the radius, for a cubic quarter circle
	path := new(ui.Path).MoveTo(cx, cy-r)
	at := func(turn float64) (x, y float32) {
		return float32(math.Sin(turn)), float32(-math.Cos(turn))
	}
	total := float64(part) * 2 * math.Pi
	for from := 0.0; from < total-1e-6; from += math.Pi / 2 {
		to := min(from+math.Pi/2, total)
		h := float32(handle)
		if step := to - from; step < math.Pi/2 {
			h = float32(4.0 / 3 * math.Tan(step/4))
		}
		x0, y0 := at(from)
		x1, y1 := at(to)
		// The tangent at a point of the circle is it turned a quarter on.
		path.CubeTo(cx+r*(x0-h*y0), cy+r*(y0+h*x0), cx+r*(x1+h*y1), cy+r*(y1-h*x1), cx+r*x1, cy+r*y1)
	}
	return path
}

// usageMeter is a labelled bar that fills as it is used.
func usageMeter(label, value func() string, percent func() int, tip func() string) {
	ui.Column().Style(s.Gap(8)).Label(tip).Tooltip(tip).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(label).Style(textControl, s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
			ui.Spacer()
			ui.Text(value).Style(textSmall, s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
		})
		ui.Show(func() bool { return percent() >= 0 }, func() {
			meter(percent)
		})
	})
}

// ringPopup says what is used: the context, the model's limits, the team plan.
func (a *App) ringPopup(e *Env, anchor ui.Element) {
	window := ui.Current().Size()
	usage, limits := a.contextUsage(e), a.modelLimits(e)
	plan := a.teamPlanNow(e)
	hasUsage := func() bool { return usage().UpdatedAt != "" }
	hasLimits := func() bool { return len(limits()) > 0 }
	hasPlan := func() bool { return plan().revision != "" }
	framedPopover(anchor, a.ring.open, 320, s.Attr{}, ui.Placement{Align: s.End, Offset: 6}, func() {
		ui.Column().Children(func() {
			ui.ScrollView().Style(s.MaxHeight(func() float32 { return window.Get().Height - 72 })).Children(func() {
				ui.Column().Children(func() {
					section := func(shown, above func() bool, body func()) {
						ui.Show(shown, func() {
							ui.Column().Style(s.Gap(12), s.Padding(16), s.BorderColor(s.Palette.Border), s.Dynamic(func() s.Attr {
								if above() {
									return s.BorderWidth(1, 0, 0, 0)
								}
								return s.BorderWidth(0)
							})).Children(body)
						})
					}
					section(hasUsage, never, func() {
						detailHeading("Context window")
						usageMeter(func() string { return "This thread" }, func() string { return contextSays(usage()) },
							func() int { return usage().Percent() }, func() string {
								u := usage()
								tip := fmt.Sprintf("%s tokens of the conversation's context are used", state.ShortTokens(u.UsedTokens))
								if u.MaxTokens > 0 {
									tip = fmt.Sprintf("%s of %s tokens of the conversation's context are used", state.ShortTokens(u.UsedTokens), state.ShortTokens(u.MaxTokens))
								}
								if u.AutoCompactThreshold > 0 {
									tip += fmt.Sprintf(". It is compacted at %s", state.ShortTokens(u.AutoCompactThreshold))
								}
								return tip
							})
					})
					section(hasLimits, hasUsage, func() { a.limitsSection(limits) })
					section(hasPlan, func() bool { return hasUsage() || hasLimits() }, func() { a.teamPlanSection(e, plan) })
					ui.Show(func() bool { return !hasUsage() && !hasLimits() && !hasPlan() }, func() {
						ui.Text("No context or limits reported yet.").Style(textSmall, s.TextColor(s.Palette.TextMuted), s.Padding(16))
					})
				})
			})
		})
	})
}

func (a *App) limitsSection(limits func() []state.UsageWindow) {
	ui.Row().Style(s.Align(s.Center)).Children(func() {
		detailHeading("Usage limits")
		ui.Spacer()
		linkButton("Open usage").
			Children(func() { ui.Text("All usage").Style(textSmall, s.TextColor(s.Palette.TextMuted)) }).
			OnClick(a.do(func() { a.ring.open.Set(false); a.openUsage() }))
	})
	ui.For(func() []string {
		var ids []string
		for _, w := range limits() {
			ids = append(ids, w.ID)
		}
		return ids
	}, func(id string) string { return id }, func(id string) {
		w := func() state.UsageWindow {
			for _, w := range limits() {
				if w.ID == id {
					return w
				}
			}
			return state.UsageWindow{}
		}
		usageMeter(func() string { return w().Label }, func() string {
			out := fmt.Sprintf("%d%% used", w().Used())
			switch in := w().ResetsIn(time.Now()); in {
			case "":
				return out
			case "now":
				return out + " · resets now"
			default:
				return out + " · resets in " + in
			}
		}, func() int { return w().Used() }, func() string { return fmt.Sprintf("%s: %d%% used", w().Label, w().Used()) })
	})
}

// moreButton opens the thread's menu, drawn in the window like the other ones.
func (a *App) moreButton(e *Env, threadID string, narrow func() bool) {
	open := a.menus.more
	more := toggleIconButton(iconMore, "Thread actions", open.Get).Style(tightSize(narrow))
	menuButton(more, s.End, open, func(m *menu) {
		a.threadMenuWith(m, e, threadID, func(m *menu) { a.headerItems(m, e) })
	})
}

// headerItems are what the header's menu has over the sidebar row's.
func (a *App) headerItems(m *menu, e *Env) {
	cwd := a.threadCwd(e, a.threadID)
	if p := a.pageProject(e); cwd != "" && p != nil && a.barTight() {
		m.item(iconGitPullRequest, "Pull requests").onClick(a.do(func() { a.togglePanelTab(e, panelPRs) }))
		m.item(iconCircleDot, "Issues").onClick(a.do(func() { a.togglePanelTab(e, panelIssues) }))
	}
	if cwd != "" {
		m.item(iconFolder, "Copy folder path").onClick(func() { a.copyText(cwd) })
	}
	m.item(iconInfo, "Thread details").onClick(a.do(func() {
		a.details.err = ""
		a.details.open.Set(true)
	}))
	if cwd != "" && a.canCreatePR(e) {
		m.item(iconGitPullRequest, "Create PR").onClick(a.do(func() { a.runGitAction(e, cwd, "create_pr") }))
	}
}

// canCreatePR reports that a pull request can be made and the commit area has
// no button to do it from.
func (a *App) canCreatePR(e *Env) bool {
	gp := a.getGitPanel(e)
	e.lock()
	defer e.unlock()
	return !a.commitStateNow(e, gp).button && a.canGit(e, gp, gitCreatePR)
}

// ringSignals are the ring popup and its expanded team plan.
type ringSignals struct{ open, planOpen *ui.Signal[bool] }

// barMenus are the header's drawn menus.
type barMenus struct{ more, run *ui.Signal[bool] }

// closeBarPopups closes the popups of the header and the panel, as for another
// thread.
func (a *App) closeBarPopups() {
	a.ring.open.Set(false)
	a.menus.more.Set(false)
	a.menus.run.Set(false)
	for _, gp := range a.gitPanels {
		gp.branches.open.Set(false)
		gp.textGenModelOpen.Set(false)
		gp.commitMenu.Set(false)
		gp.bases.open.Set(false)
	}
	for _, pp := range a.prPanels {
		pp.actionMenuOpen = false
		for _, open := range []*ui.Signal[bool]{pp.authorPickerOpen, pp.mergeMenuOpen, pp.labels.open, pp.reviewers.open} {
			open.Set(false)
		}
	}
	for _, ip := range a.issuePanels {
		for _, open := range []*ui.Signal[bool]{ip.statePickerOpen, ip.labelPickerOpen, ip.assigneePickerOpen, ip.scopePickOpen} {
			open.Set(false)
		}
	}
	for _, it := range a.issueTrackerUI {
		for _, open := range it.pickerOpen {
			open.Set(false)
		}
	}
}

// runSeen is what the open thread's runs were at the last change.
type runSeen struct{ key, active, latest string }

// syncRunEnd reads git again once a run of the open thread ends, as the agent
// may have changed the folder. Without a timer, and only for that thread.
func (a *App) syncRunEnd() {
	e := a.env(a.envID)
	if e == nil || a.page != pageThread {
		a.runSeen = runSeen{}
		return
	}
	e.lock()
	th, ok := e.summary(a.threadID)
	cwd, _ := e.workFolder(a.threadID)
	e.unlock()
	if !ok {
		return
	}
	now := runSeen{key: a.gitPanelKey(e), latest: th.LatestRunID}
	if th.ActiveRunID != nil {
		now.active = *th.ActiveRunID
	}
	prev := a.runSeen
	a.runSeen = now
	// A run too short to be seen active still changes the latest one.
	ended := prev.active != "" && now.active != prev.active ||
		prev.active == "" && now.active == "" && now.latest != prev.latest && th.LatestRunCompletedAt != nil
	if prev.key != now.key || !ended || cwd == "" {
		return
	}
	gp := a.getGitPanel(e)
	// What was asked before the run ended is out of date.
	gp.loading = false
	gp.dropDiffLoads()
	if !a.rightPanelOpen[now.key] || gp.view != panelChanges {
		gp.changesStale = true
		a.loadGitStatus(e, cwd)
		return
	}
	a.refreshChanges(e, cwd)
	if gp.source != "working" {
		a.loadGitStatus(e, cwd)
	}
}
