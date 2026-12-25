package app

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// threadDetails is the card about the open thread.
type threadDetails struct {
	open *ui.Signal[bool]
	link *ui.Signal[string] // the pull request being linked
	busy bool
	err  string
}

// pullRequestPath is a pull request's address on GitHub, Forgejo or GitLab.
var pullRequestPath = regexp.MustCompile(`^/(.+?)(?:/-)?/(?:pull|pulls|merge_requests)/(\d+)(?:/|$)`)

// pullRequestAt reads the address of a pull request.
func pullRequestAt(address string) (state.LinkedPR, bool) {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" {
		return state.LinkedPR{}, false
	}
	m := pullRequestPath.FindStringSubmatch(u.Path)
	if m == nil || !strings.Contains(m[1], "/") {
		return state.LinkedPR{}, false
	}
	n, err := strconv.Atoi(m[2])
	if err != nil || n <= 0 {
		return state.LinkedPR{}, false
	}
	u.RawQuery, u.Fragment = "", ""
	return state.LinkedPR{Host: strings.ToLower(u.Host), Repository: m[1], Number: n, URL: u.String()}, true
}

func prKey(pr state.LinkedPR) map[string]any {
	return map[string]any{"host": pr.Host, "repository": pr.Repository, "number": pr.Number}
}

// detailCommand changes what is linked to the open thread.
func (a *App) detailCommand(e *Env, typ string, fields map[string]any, done func()) {
	d := &a.details
	if d.busy {
		return
	}
	d.busy, d.err = true, ""
	a.threadCommand(e, typ, a.threadID, fields, "", func(err error) {
		d.busy = false
		if err != nil {
			d.err = friendly(err)
			return
		}
		if done != nil {
			done()
		}
	})
}

func (a *App) linkPullRequest(e *Env) {
	pr, ok := pullRequestAt(a.details.link.Peek())
	if !ok {
		a.details.err = "That is not the address of a pull request."
		return
	}
	fields := prKey(pr)
	fields["url"], fields["source"] = pr.URL, "manual"
	a.detailCommand(e, "thread.pull-request.link", fields, func() { a.details.link.Set("") })
}

// relatedThread is a thread that came from the open one, or that it came from.
type relatedThread struct{ id, title, relation string }

// relatedThreads lists the parent, then forks, newest first. Subagents and side
// chats are listed above the message box. Called with e locked.
func (a *App) relatedThreads(e *Env) []relatedThread {
	me, _ := e.summary(a.threadID)
	var out []relatedThread
	if parent, ok := e.summary(me.Lineage.ParentThreadID); ok && me.Lineage.ParentThreadID != "" {
		relation := "Started this thread"
		if me.Lineage.RelationshipToParent == "fork" && !me.Lineage.SideChat {
			relation = "Forked from"
		}
		out = append(out, relatedThread{parent.ID, threadTitle(parent), relation})
	}
	var from []state.ThreadSummary
	for _, t := range e.shell.Threads {
		if t.Lineage.ParentThreadID == a.threadID && t.IsListed() && !t.IsArchived() {
			from = append(from, t)
		}
	}
	slices.SortStableFunc(from, func(x, y state.ThreadSummary) int { return strings.Compare(y.UpdatedAt, x.UpdatedAt) })
	for _, t := range from {
		out = append(out, relatedThread{t.ID, threadTitle(t), "Fork"})
	}
	return out
}

func (a *App) detailsButton(e *Env) {
	d := &a.details
	b := toggleIconButton(iconInfo, "Thread details", d.open.Get).OnClick(a.do(func() {
		d.open.Set(!d.open.Peek())
		d.err = ""
	}))
	ui.PopoverBase(b, d.open, func(panel ui.Element) {
		panel.Style(s.Width(fitWindow(400)), caret)
		card().Children(func() {
			ui.ScrollView().Style(s.MaxHeight(560)).Children(func() {
				ui.Column().Style(s.Gap(16), s.Padding(14, 16)).Children(func() { a.detailsContent(e) })
			})
		})
	}, ui.Placement{Align: s.End, Offset: 6})
}

func detailHeading(text string) {
	ui.Text(text).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(s.Palette.TextMuted))
}

// meter is a thin bar with a label and a value.
func meter(label, value func() string, percent func() int, color func() s.Color, tip func() string) {
	ui.Column().Style(s.Gap(4)).Label(tip).Tooltip(tip).Children(func() {
		ui.Row().Style(s.Gap(8)).Children(func() {
			ui.Text(label).Style(s.FontSize(13))
			ui.Spacer()
			ui.Text(value).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
		})
		ui.Show(func() bool { return percent() >= 0 }, func() {
			ui.Row().Style(s.Height(5), s.Radius(3), s.Overflow(s.Clip), s.Background(s.Palette.SurfaceHover)).Children(func() {
				ui.Box().Style(s.Height(5), s.Radius(3), s.Background(color), s.Width(func() s.Length { return s.Percent(float32(percent())) }))
			})
		})
	})
}

func (a *App) detailsContent(e *Env) {
	d := &a.details
	small := s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	warn := func(bad, low bool) s.Color {
		switch {
		case bad:
			return s.Palette.Danger
		case low:
			return s.Palette.Warning
		}
		return s.Palette.Accent
	}

	// How full the conversation is.
	usage := live(a, func() state.TokenUsage {
		if th := a.loaded(e); th != nil {
			if u, ok := th.ContextUsage(); ok {
				return u
			}
		}
		return state.TokenUsage{}
	})
	ui.Show(func() bool { return usage().UpdatedAt != "" }, func() {
		meter(func() string { return "Context" }, func() string {
			u := usage()
			if u.MaxTokens <= 0 {
				return state.ShortTokens(u.UsedTokens) + " tokens"
			}
			return fmt.Sprintf("%s of %s", state.ShortTokens(u.UsedTokens), state.ShortTokens(u.MaxTokens))
		}, func() int { return usage().Percent() }, func() s.Color { return warn(usage().Percent() >= 90, usage().Percent() >= 80) }, func() string {
			u := usage()
			tip := fmt.Sprintf("%s tokens of the conversation's context are used", state.ShortTokens(u.UsedTokens))
			if u.AutoCompactThreshold > 0 {
				tip += fmt.Sprintf(". It is compacted at %s", state.ShortTokens(u.AutoCompactThreshold))
			}
			return tip
		})
	})

	// What is left of the limits the model counts against.
	limits := live(a, func() []state.UsageWindow {
		sel, p, _ := a.pageModel(e)
		return p.ModelWindows(sel.Model, time.Now())
	})
	ui.Show(func() bool { return len(limits()) > 0 }, func() {
		ui.Column().Style(s.Gap(10)).Children(func() {
			ui.Row().Style(s.Align(s.Center)).Children(func() {
				detailHeading("Usage limits")
				ui.Spacer()
				ui.ButtonBase().Label("Open usage").Style(s.Padding(2, 4), s.Radius(4), s.Hover(s.Background(s.Palette.SurfaceHover))).
					Children(func() { ui.Text("All usage").Style(small) }).
					OnClick(a.do(func() { d.open.Set(false); a.openUsage() }))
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
				meter(func() string { return w().Label }, func() string {
					out := fmt.Sprintf("%d%% left", w().Remaining())
					if in := w().ResetsIn(time.Now()); in != "" {
						out += " · resets in " + in
					}
					return strings.Replace(out, "in now", "now", 1)
				}, func() int { return w().Remaining() }, func() s.Color { return warn(w().Remaining() <= 10, w().Remaining() <= 20) }, func() string {
					return fmt.Sprintf("%s: %d%% left", w().Label, w().Remaining())
				})
			})
		})
	})

	a.teamPlanDetails(e)

	// Where it runs.
	ui.Column().Style(s.Gap(6)).Children(func() {
		detailHeading("Workspace")
		fact := func(label string, value func() string) {
			value = live(a, value)
			ui.Show(func() bool { return value() != "" }, func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Start)).Children(func() {
					ui.Text(label).Style(small, s.Width(64), s.NoShrink(true))
					ui.Text(value).Selectable().Style(s.FontSize(12), s.Grow(1), s.Basis(0), s.MinWidth(0))
				})
			})
		}
		fact("Folder", func() string { cwd, _ := e.workFolder(a.threadID); return cwd })
		fact("Branch", func() string {
			if th, _ := e.summary(a.threadID); th.Branch != nil {
				return *th.Branch
			}
			return ""
		})
		fact("Server", func() string { return e.Label() })
		fact("Started", func() string {
			th, _ := e.summary(a.threadID)
			if at, err := time.Parse(time.RFC3339, th.CreatedAt); err == nil {
				return at.Local().Format("Jan 2, 2006, ") + state.Clock(at.Local())
			}
			return ""
		})
	})

	off := live(a, func() bool { return d.busy || e.conn.Kind != session.Ready })
	// row is a line that opens something, with a button that unlinks it.
	row := func(label string, icon func(), title, note string, open, unlink func()) {
		ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
			ui.ButtonBase().Label(label).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Padding(4, 6), s.Radius(6), s.Gap(8), s.Align(s.Center), s.Justify(s.Start), s.Hover(s.Background(s.Palette.SurfaceHover))).
				Children(func() {
					icon()
					ui.Text(title).Style(s.FontSize(13), s.SingleLine(true), s.Grow(1), s.Basis(0), s.MinWidth(0))
					ui.Text(note).Style(small, s.NoWrap(true))
				}).OnClick(open)
			if unlink != nil {
				iconButton(iconX, "Unlink "+title).Disabled(off).OnClick(unlink)
			}
		})
	}

	pages := live(a, func() []devPage { return a.devPages(e) })
	ui.Show(func() bool { return len(pages()) > 0 }, func() {
		ui.Column().Style(s.Gap(4)).Children(func() {
			detailHeading("Web pages")
			ui.For(pages, func(p devPage) string { return p.url }, func(p devPage) {
				ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
					ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
						row("Open "+p.title, func() {
							ui.Icon(iconServer).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
						}, p.title, p.note, func() { a.openDevLink(p.url) }, nil)
					})
					if p.local != 0 {
						iconButton(iconX, "Stop opening "+p.title+" on this computer").OnClick(a.do(func() { e.stopForward(p.port) }))
					}
				})
			})
		})
	})

	ui.Column().Style(s.Gap(4)).Children(func() {
		detailHeading("Pull requests")
		type prRow struct {
			pr           state.LinkedPR
			title, state string
			linked       bool
		}
		prs := live(a, func() []prRow {
			th, _ := e.summary(a.threadID)
			var out []prRow
			for _, pr := range th.PullRequests {
				if pr.Source != "stack-dismissed" {
					key := pr
					key.Snapshot = nil
					out = append(out, prRow{key, pr.Title(), pr.State(), true})
				}
			}
			if pr := th.BranchPullRequest; pr != nil && !slices.ContainsFunc(out, func(o prRow) bool {
				return o.pr.Number == pr.Number && strings.EqualFold(o.pr.Repository, pr.Repository)
			}) {
				key := *pr
				key.Snapshot = nil
				out = append(out, prRow{key, pr.Title(), pr.State(), false})
			}
			return out
		})
		ui.For(prs, func(r prRow) string { return r.pr.URL }, func(r prRow) {
			name := fmt.Sprintf("#%d", r.pr.Number)
			var unlink func()
			if r.linked { // the branch's own goes with the branch
				unlink = a.do(func() { a.detailCommand(e, "thread.pull-request.unlink", prKey(r.pr), nil) })
			}
			row("Open "+name, func() {
				ui.Icon(iconGitPullRequest).Style(s.FontSize(14), s.TextColor(prStateColor(r.state)), s.NoShrink(true))
			}, strings.TrimSpace(name+" "+r.title), r.state, func() { ui.Current().OpenURL(r.pr.URL) }, unlink)
		})
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(4, 0)).Children(func() {
			ui.TextInput(d.link).OnSubmit(a.do(func() { a.linkPullRequest(e) })).Placeholder("Paste a pull request's address").Label("Pull request address").
				Style(s.Grow(1), s.FontSize(13))
			ui.Button("Link").Disabled(func() bool { return off() || strings.TrimSpace(d.link.Get()) == "" }).OnClick(a.do(func() { a.linkPullRequest(e) }))
		})
	})

	issues := live(a, func() []state.LinkedIssue { th, _ := e.summary(a.threadID); return th.Issues })
	ui.Show(func() bool { return len(issues()) > 0 }, func() {
		ui.Column().Style(s.Gap(4)).Children(func() {
			detailHeading("Issues")
			ui.For(issues, func(i state.LinkedIssue) string { return i.URL }, func(i state.LinkedIssue) {
				row("Open "+i.DisplayKey, func() {
					ui.Icon(iconCircleDot).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				}, i.DisplayKey+" "+i.Title, "", func() { ui.Current().OpenURL(i.URL) }, a.do(func() {
					a.detailCommand(e, "thread.issue.unlink", map[string]any{"tracker": i.Tracker, "host": i.Host, "scope": i.Scope, "key": i.Key}, nil)
				}))
			})
		})
	})

	related := live(a, func() []relatedThread { return a.relatedThreads(e) })
	ui.Show(func() bool { return len(related()) > 0 }, func() {
		ui.Column().Style(s.Gap(4)).Children(func() {
			detailHeading("Related threads")
			ui.For(related, func(r relatedThread) string { return r.id }, func(r relatedThread) {
				row("Open "+r.title, func() {
					ui.Icon(iconMessage).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				}, r.title, r.relation, a.do(func() {
					d.open.Set(false)
					a.choose(itemID("thread", e.ID(), r.id))
				}), nil)
			})
		})
	})
	problem := live(a, func() string { return d.err })
	ui.Show(func() bool { return problem() != "" }, func() {
		ui.Text(problem).Selectable().Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
	})
}
