package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// prThread is a review thread, on a line of the diff or on the whole pull
// request (PullRequestReviewThread and PullRequestOverviewThread in
// packages/contracts/src/pullRequest.ts).
type prThread struct {
	ID         string            `json:"id"`
	Path       string            `json:"path"` // "" for the whole pull request
	Line       int               `json:"line"` // 0 when it is no longer in the diff
	Side       string            `json:"side"` // "left" for the old text
	IsResolved bool              `json:"isResolved"`
	IsOutdated bool              `json:"isOutdated"`
	Comments   []prThreadComment `json:"comments"`
	Next       string            `json:"nextCommentsCursor"` // more replies are on the server
	CanResolve *bool             `json:"canResolve"`         // allowed unless false
}

type prThreadComment struct {
	ID     string   `json:"id"`
	Author *prActor `json:"author"`
	Body   string   `json:"body"`
}

func (act *prActivity) threads() []prThread {
	return slices.Concat(act.ReviewThreads, act.OverviewThreads)
}

// threadComments are the ids of the threads' comments, which the conversation
// has too.
func (act *prActivity) threadComments() map[string]bool {
	ids := map[string]bool{}
	for _, t := range act.threads() {
		for _, cm := range t.Comments {
			ids[cm.ID] = true
		}
	}
	return ids
}

// thread is the loaded thread with an id, or nil.
func (pp *prPanel) thread(id string) *prThread {
	if pp.activity == nil {
		return nil
	}
	for _, list := range [][]prThread{pp.activity.ReviewThreads, pp.activity.OverviewThreads} {
		for i := range list {
			if list[i].ID == id {
				return &list[i]
			}
		}
	}
	return nil
}

// where names the thread's place.
func (t *prThread) where() string {
	switch {
	case t.Path == "":
		return "On the pull request"
	case t.Line == 0:
		return t.Path
	}
	return linePlace(t.Path, t.Line, t.Side)
}

func linePlace(path string, line int, side string) string {
	if side == "left" {
		return fmt.Sprintf("%s:%d (before)", path, line)
	}
	return fmt.Sprintf("%s:%d", path, line)
}

func (a *App) replyToPRThread(e *Env, projectID, threadID string) {
	pp := a.getPRPanel(e, projectID)
	draft := pp.draft.reply(threadID)
	body := draft.Peek()
	a.postPR(e, projectID, prPost{
		tag: "pullRequests.replyToThread", fields: map[string]any{"threadId": threadID, "body": body},
		count: func(act *prActivity) int {
			return act.countReplies(pp.viewer(), func(t prThread) bool { return t.ID == threadID }, body)
		},
		done: func() {
			draft.Set("")
			if pp.replying == threadID {
				pp.replying = ""
			}
		},
	})
}

func (a *App) resolvePRThread(e *Env, projectID, threadID string, resolved bool) {
	a.postPR(e, projectID, prPost{
		tag: "pullRequests.setThreadResolution", fields: map[string]any{"threadId": threadID, "resolved": resolved},
		done: func() {
			pp := a.getPRPanel(e, projectID)
			delete(pp.unfolded, threadID)
			if t := pp.thread(threadID); t != nil { // shown before the refresh lands
				t.IsResolved = resolved
			}
		},
	})
}

// loadPRReplies fetches the next replies of a long thread.
func (a *App) loadPRReplies(e *Env, projectID, threadID string) {
	pp := a.getPRPanel(e, projectID)
	t := pp.thread(threadID)
	if t == nil || t.Next == "" {
		return
	}
	payload := prRef(pp.selected)
	payload["threadId"], payload["cursor"] = threadID, t.Next
	cursor := t.Next
	t.Next = "" // its button goes meanwhile
	later(a, func(ctx context.Context) (json.RawMessage, error) {
		return e.backend.Call(ctx, "pullRequests.threadComments", payload)
	}, func(raw json.RawMessage, err error) {
		var res struct {
			Comments []prThreadComment `json:"comments"`
			Next     string            `json:"nextCursor"`
		}
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		if pp.thread(threadID) != t { // read again since
			return
		}
		if err != nil {
			t.Next, pp.writeErr = cursor, "The replies could not be loaded: "+friendly(err)
			return
		}
		t.Comments, t.Next = append(t.Comments, res.Comments...), res.Next
	})
}

// prThreads lists the review threads in the overview.
func (a *App) prThreads(e *Env, pp *prPanel, projectID string, d func() *prDetail) {
	ids := live(a, func() []string {
		var ids []string
		if pp.activity != nil {
			for _, t := range pp.activity.threads() {
				ids = append(ids, t.ID)
			}
		}
		return ids
	})
	open := live(a, func() int {
		n := 0
		if pp.activity != nil {
			for _, t := range pp.activity.threads() {
				if !t.IsResolved {
					n++
				}
			}
		}
		return n
	})
	ui.Show(func() bool { return len(ids()) > 0 }, func() {
		ui.Column().Style(style.Gap(6)).Children(func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.DynamicOn(open, func(n int) {
					if n == 0 {
						sectionLabel("Review threads, all resolved")
						return
					}
					sectionLabel(fmt.Sprintf("Review threads (%d open)", n))
				})
				ui.Spacer()
				ui.Show(func() bool { return open() > 1 }, func() {
					a.prFixMenu(e, pp, projectID, "Fix all…", "Fix all open threads", func() []string {
						var items []string
						if pp.activity != nil {
							for _, t := range pp.activity.threads() {
								if !t.IsResolved {
									items = append(items, t.prompt())
								}
							}
						}
						return items
					})
				})
			})
			ui.For(ids, func(id string) string { return id }, func(id string) { a.prThreadCard(e, pp, projectID, d, id, false) })
		})
	})
}

// prThreadCard shows a thread with what can be done about it, in the overview
// or under its line of the diff.
func (a *App) prThreadCard(e *Env, pp *prPanel, projectID string, d func() *prDetail, id string, inDiff bool) {
	last := &prThread{ID: id}
	t := live(a, func() *prThread {
		if now := pp.thread(id); now != nil {
			last = now
		}
		return last
	})
	is := func(what func(*prThread) bool) func() bool { return live(a, func() bool { return what(t()) }) }
	resolved := is(func(t *prThread) bool { return t.IsResolved })
	folded := is(func(t *prThread) bool { return t.IsResolved && !pp.unfolded[id] })
	writing := live(a, func() bool { return pp.writing })

	ui.Column().Style(style.Gap(6), style.Padding(8, 10), style.Radius(8), style.Background(style.Palette.SurfaceHover)).Children(func() {
		tags := is(func(t *prThread) bool { return t.IsResolved || t.IsOutdated })
		ui.Show(func() bool { return !inDiff || tags() }, func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				if !inDiff {
					where := live(a, func() string { return t().where() })
					place := ui.ButtonBase().Label(func() string { return "Show " + where() + " in the diff" }).
						Style(style.Shrink(1), style.MinWidth(0), style.Radius(4), style.Hover(style.Background(style.Palette.SurfacePressed)))
					place.Children(func() {
						ui.Text(where).Style(style.FontSize(11), style.FontWeight(500), style.SingleLine(true))
					}).Disabled(live(a, func() bool { return t().Path == "" || !d().Capabilities.Diff })).
						OnClick(a.do(func() { a.showInPRDiff(e, projectID, t()) }))
				}
				ui.Show(resolved, func() { prNote("Resolved") }, func() {
					ui.Show(is(func(t *prThread) bool { return t.IsOutdated }), func() { prNote("Outdated") })
				})
				ui.Spacer()
				ui.Show(resolved, func() {
					prTextButton(func() string {
						if folded() {
							return "Show"
						}
						return "Hide"
					}, "Show or hide the resolved thread").OnClick(a.do(func() { pp.unfolded[id] = !pp.unfolded[id] }))
				})
			})
		})
		ui.Show(folded, func() {}, func() {
			comments := live(a, func() []commentLine {
				var lines []commentLine
				for _, cm := range t().Comments {
					lines = append(lines, commentLine{id: cm.ID, author: cm.Author.label(), body: cm.Body})
				}
				return lines
			})
			ui.For(comments, func(cm commentLine) string { return cm.id }, func(cm commentLine) {
				ui.Column().Style(style.Gap(2)).Children(func() {
					if cm.author != "" {
						ui.Text(cm.author).Style(style.FontSize(11), style.FontWeight(600))
					}
					markdown.View(cm.body, &a.md)
				})
			})
			ui.Show(is(func(t *prThread) bool { return t.Next != "" }), func() {
				ui.Row().Style(style.Margin(0, -7)).Children(func() {
					prTextButton("Show more replies", "Show more replies").OnClick(a.do(func() { a.loadPRReplies(e, projectID, id) }))
				})
			})
			ui.Show(live(a, func() bool { return pp.replying == id && d().canReply() }), func() {
				draft := pp.draft.reply(id)
				ui.TextAreaBase(draft).Placeholder("Write a reply…").Lines(2, 8).Label("Reply").AutoFocus().Disabled(writing)
				ui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
					ui.Button("Cancel").Disabled(writing).OnClick(a.do(func() { pp.replying = "" }))
					ui.PrimaryButton("Send reply").Disabled(func() bool { return writing() || blank(draft.Get()) }).
						OnClick(a.do(func() { a.replyToPRThread(e, projectID, id) }))
				})
			}, func() {
				ui.Row().Style(style.Gap(2), style.Align(style.Center), style.Margin(0, -7)).Children(func() {
					ui.Show(live(a, func() bool { return d().canReply() }), func() {
						prTextButton("Reply", "Reply").OnClick(a.do(func() { pp.replying = id }))
					})
					ui.Show(live(a, func() bool { return d().canResolve(t()) }), func() {
						name := func() string {
							if resolved() {
								return "Reopen"
							}
							return "Resolve"
						}
						prTextButton(name, "Resolve or reopen the thread").Disabled(writing).
							OnClick(a.do(func() { a.resolvePRThread(e, projectID, id, !t().IsResolved) }))
					})
					ui.Spacer()
					a.prFixMenu(e, pp, projectID, "Fix…", "Fix this thread", func() []string { return []string{t().prompt()} })
				})
			})
		})
	})
}

func (d *prDetail) canReply() bool { return d.Capabilities.Review.Reply && d.ViewerPerms.Comment }

func (d *prDetail) canResolve(t *prThread) bool {
	return d.Capabilities.Review.Resolve && d.ViewerPerms.Resolve && (t.CanResolve == nil || *t.CanResolve)
}
