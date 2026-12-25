package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/rpc"
)

// prReview is what the view of the open pull request holds for reviewing it.
type prReview struct {
	tab       *ui.Signal[int]      // 0 overview, 1 changes
	drafts    map[string]*prDrafts // by pull request, until they are posted
	draft     *prDrafts            // those of the open one
	replying  string               // the thread being answered
	unfolded  map[string]bool      // resolved threads shown whole
	diff      prDiff
	labels    *prPicker
	reviewers *prPicker
}

// prDrafts is what the user wrote on a pull request and has not posted.
type prDrafts struct {
	comment, review *ui.Signal[string]
	replies         map[string]*ui.Signal[string] // by thread
	lines           []*lineDraft
	nextLine        int
}

// startReview is run as a pull request is opened. What was written on it
// before is still there.
func (pp *prPanel) startReview() {
	if pp.drafts == nil {
		pp.drafts = map[string]*prDrafts{}
		pp.tab = ui.NewSignal(0)
	} else {
		pp.tab.Set(0)
	}
	key := pp.selected.key()
	if pp.drafts[key] == nil {
		pp.drafts[key] = &prDrafts{comment: ui.NewSignal(""), review: ui.NewSignal(""), replies: map[string]*ui.Signal[string]{}}
	}
	pp.draft = pp.drafts[key]
	pp.commentDraft, pp.reviewBody = pp.draft.comment, pp.draft.review
	pp.replying, pp.unfolded = "", map[string]bool{}
	pp.diff = prDiff{seq: pp.diff.seq + 1}
	pp.labels, pp.reviewers = newPRPicker(), newPRPicker()
}

func (dr *prDrafts) reply(threadID string) *ui.Signal[string] {
	if dr.replies[threadID] == nil {
		dr.replies[threadID] = ui.NewSignal("")
	}
	return dr.replies[threadID]
}

func (pp *prPanel) viewer() string {
	if pp.detail == nil {
		return ""
	}
	return pp.detail.Viewer
}

// prPost is a change to the pull request where it is hosted.
type prPost struct {
	tag    string
	fields map[string]any // besides the pull request
	// count says how often the activity shows what is posted. A post whose
	// answer is lost may have arrived; the count tells, so that the user does
	// not post it twice. Nil where doing it twice changes nothing.
	count func(*prActivity) int
	done  func() // it was posted
}

func (a *App) postPR(e *Env, projectID string, p prPost) {
	pp := a.getPRPanel(e, projectID)
	if pp.selected == nil || pp.writing {
		return
	}
	pp.writing, pp.writeErr = true, ""
	opened, ref := *pp.selected, prRef(pp.selected)
	payload := maps.Clone(ref)
	maps.Copy(payload, p.fields)
	before := -1
	if p.count != nil && pp.activity != nil {
		before = p.count(pp.activity)
	}
	finish := func(failure error) {
		pp.writing = false
		here := pp.selected.key() == opened.key()
		switch {
		case failure == nil:
			p.done()
			if here {
				a.refreshPRDetail(e, projectID)
			}
		case here:
			pp.writeErr = "Not posted: " + friendly(failure)
		default:
			a.toast = fmt.Sprintf("Not posted on #%d: %s", opened.Number, friendly(failure))
		}
	}
	later(a, func(ctx context.Context) (struct{}, error) {
		_, err := e.backend.Call(ctx, p.tag, payload)
		return struct{}{}, err
	}, func(_ struct{}, err error) {
		if err == nil || p.count == nil {
			finish(err)
			return
		}
		later(a, func(ctx context.Context) (prActivity, error) { return a.freshActivity(ctx, e, ref) }, func(act prActivity, readErr error) {
			if readErr == nil && before >= 0 && p.count(&act) > before {
				finish(nil)
				return
			}
			var refused *rpc.FailError
			if !errors.As(err, &refused) {
				err = errors.New(strings.TrimSuffix(friendly(err), ".") + ". It may have arrived anyway, so refresh and look before you send it again.")
			}
			finish(err)
		})
	})
}

// freshActivity reads the conversation from the host, past the server's cache.
func (a *App) freshActivity(ctx context.Context, e *Env, ref map[string]any) (prActivity, error) {
	var res prActivity
	if _, err := e.backend.Call(ctx, "pullRequests.invalidate", map[string]any{"reference": ref}); err != nil {
		return res, err
	}
	raw, err := e.backend.Call(ctx, "pullRequests.activity", ref)
	if err == nil {
		err = json.Unmarshal(raw, &res)
	}
	return res, err
}

// rereadPR is the user's Refresh, which also asks the host again.
func (a *App) rereadPR(e *Env, projectID string) {
	pp := a.getPRPanel(e, projectID)
	if pp.selected == nil || pp.detailLoading {
		return
	}
	pp.detailLoading, pp.detailErr, pp.writeErr = true, "", ""
	key, ref := pp.selected.key(), prRef(pp.selected)
	later(a, func(ctx context.Context) (struct{}, error) {
		_, err := e.backend.Call(ctx, "pullRequests.invalidate", map[string]any{"reference": ref})
		return struct{}{}, err
	}, func(struct{}, error) { // reading says what is wrong, if anything
		if pp.selected.key() != key {
			return
		}
		a.refreshPRDetail(e, projectID)
		if pp.diff.file != "" || pp.diff.loaded || pp.diff.err != "" {
			a.loadPRDiff(e, projectID, false)
		}
	})
}

// by reports whether who wrote it may be viewer, "" when that is not known.
func (a *prActor) by(viewer string) bool {
	return viewer == "" || a != nil && strings.EqualFold(a.Login, viewer)
}

func (act *prActivity) countComments(viewer, kind, body string) int {
	n := 0
	for _, cm := range act.Comments {
		if cm.Kind == kind && cm.Author.by(viewer) && strings.TrimSpace(cm.Body) == strings.TrimSpace(body) {
			n++
		}
	}
	return n
}

func (act *prActivity) countReplies(viewer string, in func(prThread) bool, body string) int {
	n := 0
	for _, t := range act.threads() {
		if !in(t) {
			continue
		}
		for _, cm := range t.Comments {
			if cm.Author.by(viewer) && strings.TrimSpace(cm.Body) == strings.TrimSpace(body) {
				n++
			}
		}
	}
	return n
}

// reviewSays reports whether there is enough to submit as verdict: only an
// approval stands without a word. Forgejo wants a summary for its requests.
func (d *prDetail) reviewSays(verdict, body string, lines int) bool {
	if verdict == "approve" || !blank(body) {
		return true
	}
	return lines > 0 && !(verdict == "request-changes" && d.Provider == "forgejo")
}

func (d *prDetail) canCommentOnLines() bool {
	return d.Capabilities.Review.InlineComment && d.ViewerPerms.Comment && len(d.offeredVerdicts()) > 0
}

// prDetailTabs shows the loaded detail and, where the host has one, its diff.
func (a *App) prDetailTabs(e *Env, pp *prPanel, projectID string) {
	last := pp.detail // shown until the body of a closed detail goes
	d := live(a, func() *prDetail {
		if pp.detail != nil {
			last = pp.detail
		}
		return last
	})
	ui.Show(func() bool { return d().Capabilities.Diff }, func() {
		segmented(pp.tab, "Overview", "Changes").Label("Show").OnChange(a.do(func() { a.showPRTab(e, projectID) }))
	})
	ui.DynamicOn(pp.tab.Get, func(tab int) {
		if tab == 1 {
			a.prChanges(e, pp, projectID, d)
		} else {
			a.prDetailBody(e, pp, projectID, d)
		}
	})
}

func prNote[V ui.StringValue](text V) {
	ui.Text(text).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
}

// prTextButton is a quiet small button, for the actions on a comment.
func prTextButton[V ui.StringValue](text V, label string) ui.Element {
	return ui.ButtonBase().Label(label).
		Style(style.Padding(3, 7), style.Radius(6), style.Hover(style.Background(style.Palette.SurfacePressed))).
		Children(func() {
			ui.Text(text).Style(style.FontSize(11), style.FontWeight(500), style.TextColor(style.Palette.TextMuted), style.NoWrap(true))
		})
}

// roomFor is a height that leaves the panel's other parts room in the window.
func roomFor(h float32) func() float32 {
	size := ui.Current().Size()
	return func() float32 { return max(min(h, size.Get().Height-210), 140) }
}
