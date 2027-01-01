package app

import (
	"fmt"
	"math"
	"time"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

const (
	topBarH = 48
	// projectNeededW is the sidebar width under which its rows no longer say
	// which project a thread is in, so the bar does.
	projectNeededW = 80
	// What the project and a long title keep beside each other.
	projectKeepsW = 54
	titleKeepsW   = 60
)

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
	ui.Row().Style(s.Gap(pick(16, 12)), s.PaddingLeft(pick(16, 12)), s.PaddingRight(8), s.MinHeight(topBarH), s.Align(s.Center), s.NoShrink(true), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
		cell := ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Center), s.Overflow(s.Clip))
		size := cell.Size()
		cell.Children(func() {
			a.barTitle(e, inThread, narrow, func() float32 { return size.Get().Width })
		})
		ui.DynamicOn(at, func(w workplace) {
			if w.cwd == "" || !inThread {
				return
			}
			ui.Row().Style(s.Gap(4), s.Align(s.Center), s.MinWidth(0)).Children(func() {
				a.branchButton(e, w.cwd, narrow)
				a.prBadge(e, w.projectID)
				a.issueBadge(e, w.projectID)
			})
		})
		if !inThread {
			return
		}
		summary := live(a, func() state.ThreadSummary { th, _ := e.summary(a.threadID); return th })
		ui.Show(func() bool { return summary().ID != "" }, func() { a.ringButton(e) })
		threadID := a.threadID
		ui.Row().Style(s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			a.childHeaderStop(e, narrow)
			ui.Show(func() bool { return at().cwd != "" }, func() {
				a.scriptMenu(e)
				ui.DynamicOn(panelOpen, func(open bool) {
					label := "Show changes panel"
					if open {
						label = "Hide changes panel"
					}
					toggleIconButton(iconPanelRight, label, func() bool { return open }).
						OnClick(a.do(func() { a.toggleChangesPanel(e, a.threadCwd(e, a.threadID)) }))
				})
			})
			ui.Show(func() bool { return summary().ID != "" }, func() { a.moreButton(e, threadID) })
		})
	})
}

// panelTabButton opens the panel on a tab, filled while the tab shows.
func (a *App) panelTabButton(e *Env, icon *ui.SVG, label string, view panelView) {
	shown := live(a, func() bool { return a.rightPanelOpen[a.gitPanelKey(e)] && a.getGitPanel(e).view == view })
	toggleIconButton(icon, label, shown).OnClick(a.do(func() { a.togglePanelTab(e, view) }))
}

// barTitle is the parent of a child thread, the project, the title and the
// status, which keeps beside the title rather than the far end. width is the
// room they share.
func (a *App) barTitle(e *Env, inThread bool, narrow func() bool, width func() float32) {
	a.parentLink(e, narrow)
	heading := live(a, func() string { return a.threadHeading(e) })
	project := live(a, func() string {
		if p := a.pageProject(e); inThread && p != nil && a.sidebarRoom() <= projectNeededW {
			return p.Title
		}
		return ""
	})
	child := live(a, func() bool { th, ok := e.summary(a.threadID); return inThread && ok && !th.IsListed() })
	word := live(a, func() string { th, _ := e.summary(a.threadID); return statusOf(th).word })
	// The prefix goes, gap and all, where it and the title could not both be
	// read. A narrow child thread has its back link there, and room for no more.
	prefixed := func() bool {
		if project() == "" || narrow() && child() {
			return false
		}
		need := float32(projectKeepsW + 6 + titleKeepsW)
		switch {
		case word() == "":
		case narrow():
			need += 6 + 8
		default:
			need += 12 + 8 + 6 + 6.5*float32(len(word()))
		}
		if child() {
			need += 36 // the back link
		}
		w := width()
		return w == 0 || w >= need*textScale.Get()
	}
	// keeps is how a text gives way: a short one not at all, a long one down to
	// least.
	keeps := func(text string, least, shrink float32) s.Attr {
		if utf8.RuneCountInString(text) <= int(least/8) {
			return s.Shrink(0)
		}
		return s.Of(s.Shrink(shrink), s.MinWidth(least*textScale.Get()))
	}
	if inThread {
		ui.Show(prefixed, func() {
			ui.Row().Label(func() string { return project() + " /" }).Style(s.Gap(4), s.Align(s.Center), s.MarginRight(6), s.Dynamic(func() s.Attr { return keeps(project(), projectKeepsW, 1) })).Children(func() {
				muted := s.Of(fontSize(14), s.LineHeight(20.0/14), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				ui.Text(project).Style(muted, s.MinWidth(0), s.Shrink(1))
				ui.Text("/").Style(muted, s.NoShrink(true))
			})
		})
	}
	// The title is cut first.
	ui.Text(heading).Style(fontSize(14), s.LineHeight(20.0/14), s.FontWeight(600), s.SingleLine(true), s.Dynamic(func() s.Attr {
		if !prefixed() {
			return s.Of(s.Shrink(1), s.MinWidth(0))
		}
		return keeps(heading(), titleKeepsW, 1000)
	}))
	if !inThread {
		return
	}
	ui.DynamicOn(live(a, func() threadState {
		th, _ := e.summary(a.threadID)
		return statusOf(th)
	}), func(st threadState) {
		if st.word == "" {
			return
		}
		ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true), s.Dynamic(func() s.Attr {
			if narrow() {
				return s.MarginLeft(6)
			}
			return s.MarginLeft(12)
		})).Children(func() {
			dot := ui.Box().Style(s.Width(scaled(8)), s.Height(scaled(8)), s.Radius(999), s.Background(st.color), s.NoShrink(true))
			ui.Show(narrow, func() {}, func() {
				ui.Text(st.word).Style(fontSize(12), s.LineHeight(16.0/12), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
			})
			// Without the word, the dot has to say it.
			ui.Watch(narrow, func(on, _ bool) { labelDot(dot, on, st.word) })
			labelDot(dot, ui.Untrack(narrow), st.word)
		})
	})
}

func labelDot(dot ui.Element, on bool, word string) {
	if !on {
		word = ""
	}
	dot.Label(word).Tooltip(word)
}

// threadState is what the bar says of a thread's latest run; no word while idle.
type threadState struct {
	word  string
	color s.Color
}

func statusOf(th state.ThreadSummary) threadState {
	if th.NeedsUser() {
		return threadState{"Waiting for you", s.Palette.Warning}
	}
	switch th.Status {
	case "preparing", "queued", "starting", "running", "waiting":
		return threadState{"Running", s.Palette.Accent}
	case "completed":
		return threadState{"Completed", s.Palette.Success}
	case "failed":
		return threadState{"Failed", s.Palette.Danger}
	case "interrupted":
		return threadState{"Interrupted", s.Palette.TextMuted}
	case "cancelled":
		return threadState{"Cancelled", s.Palette.TextMuted}
	case "rolled_back":
		return threadState{"Rolled back", s.Palette.TextMuted}
	}
	return threadState{}
}

// attentionDot marks the corner of the button it is a child of.
func attentionDot() {
	ui.Box().Style(s.Position(s.Absolute), s.Top(3), s.Right(3), s.Width(6), s.Height(6), s.Radius(3), s.Background(s.Palette.Warning))
}

// meterColor is the color of the ring and of the meters: they fill as used.
func meterColor(percent int) s.Color {
	switch {
	case percent >= 95:
		return s.Palette.Danger
	case percent >= 80:
		return s.Palette.Warning
	}
	return s.Palette.Accent
}

// limitNearly is the percentage of a usage limit that marks the ring.
const limitNearly = 90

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
	nearly  bool
	says    string
}

// ringButton shows how full the context is and opens the ring popup.
func (a *App) ringButton(e *Env) {
	usage, limits := a.contextUsage(e), a.modelLimits(e)
	now := func() ringState {
		u := usage()
		st := ringState{percent: -1, says: "Context window: " + contextSays(u)}
		if u.UpdatedAt != "" {
			st.percent = u.Percent()
		}
		for _, w := range limits() {
			st.nearly = st.nearly || w.Used() >= limitNearly
		}
		if st.nearly {
			st.says += ", a usage limit is nearly reached"
		}
		return st
	}
	open := a.ring.open
	b := ui.ButtonBase().Label(func() string { return now().says }).Tooltip(func() string { return now().says }).
		Style(s.Width(scaled(28)), s.Height(scaled(28)), s.NoShrink(true), s.Radius(8), s.Align(s.Center), s.Justify(s.Center),
			lit(open.Get, s.Palette.SurfacePressed, s.Palette.SurfaceHover)).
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
	if st.nearly {
		p.FillPath(new(ui.Path).Circle(r.X+r.W-k, r.Y+k, 3*k), s.Palette.Warning)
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
	ui.Column().Style(s.Gap(6)).Label(tip).Tooltip(tip).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(label).Style(fontSize(13), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
			ui.Spacer()
			ui.Text(value).Style(fontSize(12), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
		})
		ui.Show(func() bool { return percent() >= 0 }, func() {
			ui.Row().Style(s.Height(6), s.Radius(3), s.Overflow(s.Clip), s.Background(s.Palette.Text.Alpha(0.12))).Children(func() {
				ui.Box().Style(s.Height(6), s.Radius(3), s.Background(func() s.Color { return meterColor(percent()) }),
					s.Width(func() s.Length { return s.Percent(float32(percent())) }))
			})
		})
	})
}

// popupPanel is the look of the bar's popups, which keep inside the window.
func popupPanel(panel ui.Element, width float32) {
	panel.Style(s.Width(fitWindow(width)), caret)
}

// ringPopup says what is used: the context, the model's limits, the team plan.
func (a *App) ringPopup(e *Env, anchor ui.Element) {
	window := ui.Current().Size()
	usage, limits := a.contextUsage(e), a.modelLimits(e)
	plan := a.teamPlanNow(e)
	hasUsage := func() bool { return usage().UpdatedAt != "" }
	hasLimits := func() bool { return len(limits()) > 0 }
	hasPlan := func() bool { return plan().revision != "" }
	ui.PopoverBase(anchor, a.ring.open, func(panel ui.Element) {
		popupPanel(panel, 320)
		card().Style(s.Overflow(s.Clip)).Children(func() {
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
						ui.Text("No context or limits reported yet.").Style(fontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(16))
					})
				})
			})
		})
	}, ui.Placement{Align: s.End, Offset: 6})
}

func (a *App) limitsSection(limits func() []state.UsageWindow) {
	ui.Row().Style(s.Align(s.Center)).Children(func() {
		detailHeading("Usage limits")
		ui.Spacer()
		ui.ButtonBase().Label("Open usage").Style(s.Padding(0, 4), s.Margin(0, -4), s.Radius(4), s.Hover(s.Background(s.Palette.SurfaceHover))).
			Children(func() { ui.Text("All usage").Style(fontSize(12), s.TextColor(s.Palette.TextMuted)) }).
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
func (a *App) moreButton(e *Env, threadID string) {
	open := a.menus.more
	toggleIconButton(iconMore, "Thread actions", open.Get).
		PopoverMenuButton(func(m *ui.Menu) {
			menuLook(m)
			a.threadMenuWith(m, e, threadID, func(m *ui.Menu) { a.headerItems(m, e) })
		}, menuAt(s.End, open))
}

// headerItems are what the header's menu has over the sidebar row's.
func (a *App) headerItems(m *ui.Menu, e *Env) {
	cwd := a.threadCwd(e, a.threadID)
	if cwd != "" {
		m.Item("Copy folder path").OnClick(func() { copyText(cwd) })
	}
	m.Item("Thread details").OnClick(a.do(func() {
		a.details.err = ""
		a.details.open.Set(true)
	}))
	if cwd != "" && a.canCreatePR(e) {
		m.Item("Create PR").OnClick(a.do(func() { a.runGitAction(e, cwd, "create_pr") }))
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
