package app

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// prPicker is the list behind the pencil beside a pull request's labels or
// reviewers. A click on a row adds or removes it at once.
type prPicker struct {
	open      *ui.Signal[bool]
	query     *ui.Signal[string]
	items     []prChoice
	loading   bool
	err       string
	truncated bool
}

type prChoice struct {
	id, name, login string
	kind            string // of a reviewer: "user" or "team"
	on              bool
}

func newPRPicker() *prPicker {
	return &prPicker{open: ui.NewSignal(false), query: ui.NewSignal("")}
}

// loadPRChoices fills a picker as it opens; tag is the RPC that lists them.
func (a *App) loadPRChoices(e *Env, pp *prPanel, pk *prPicker, tag string) {
	if pk.loading {
		return
	}
	pk.loading, pk.err = true, ""
	ref := prRef(pp.selected)
	later(a, func(ctx context.Context) (json.RawMessage, error) { return e.backend.Call(ctx, tag, ref) }, func(raw json.RawMessage, err error) {
		pk.loading = false
		var res struct {
			Candidates []struct {
				prActor
				ID          string `json:"id"`
				Kind        string `json:"kind"`
				IsRequested bool   `json:"isRequested"`
				IsApplied   bool   `json:"isApplied"`
			} `json:"candidates"`
			Truncated bool `json:"truncated"`
		}
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		if err != nil {
			pk.err = friendly(err)
			return
		}
		pk.items, pk.truncated = nil, res.Truncated
		for _, c := range res.Candidates {
			it := prChoice{id: c.ID, name: c.label(), login: c.Login, kind: c.Kind, on: c.IsRequested || c.IsApplied}
			if it.id == "" { // a label is known by its name
				it.id = it.name
			}
			pk.items = append(pk.items, it)
		}
	})
}

func (pk *prPicker) set(id string, on bool) {
	pk.items = slices.Clone(pk.items)
	for i := range pk.items {
		if pk.items[i].id == id {
			pk.items[i].on = on
		}
	}
}

// prLabels shows the labels, with a pencil where the user may change them.
func (a *App) prLabels(e *Env, pp *prPanel, projectID string, d func() *prDetail) {
	can := func() bool { return d().canLabel() }
	ui.Show(func() bool { return len(d().Labels) > 0 || can() }, func() {
		a.prDetailFactRow("Labels", func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true), style.Grow(1), style.MinWidth(0)).Children(func() {
				ui.Show(func() bool { return len(d().Labels) > 0 }, func() {
					ui.For(func() []prLabel { return d().Labels }, func(l prLabel) string { return l.Name }, prLabelChip)
				}, func() { prNote("None") })
				ui.Show(can, func() {
					a.prPickerTrigger(pp, pp.labels, "Edit labels", func() { a.loadPRChoices(e, pp, pp.labels, "pullRequests.labelCandidates") }, func(it prChoice) {
						pk := pp.labels
						a.postPR(e, projectID, prPost{tag: "pullRequests.setLabels", fields: map[string]any{"labels": []string{it.id}, "applied": !it.on}, done: func() { pk.set(it.id, !it.on) }})
					})
				})
			})
		})
	})
}

// prReviewers shows who was asked for a review, with a pencil where the user
// may ask others.
func (a *App) prReviewers(e *Env, pp *prPanel, projectID string, d func() *prDetail) {
	can := func() bool { return d().canAskReviewers() }
	ui.Show(func() bool { return len(d().Reviewers) > 0 || can() }, func() {
		a.prDetailFactRow("Reviewers", func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true), style.Grow(1), style.MinWidth(0)).Children(func() {
				ui.Show(func() bool { return len(d().Reviewers) > 0 }, func() {
					ui.For(func() []prActor { return d().Reviewers }, func(r prActor) string { return r.Login }, func(r prActor) {
						ui.Text(r.label()).Style(textSmall, style.TextColor(style.Palette.Text), style.NoWrap(true))
					})
				}, func() { prNote("None") })
				ui.Show(can, func() {
					a.prPickerTrigger(pp, pp.reviewers, "Edit reviewers", func() { a.loadPRChoices(e, pp, pp.reviewers, "pullRequests.reviewerCandidates") }, func(it prChoice) {
						pk := pp.reviewers
						a.postPR(e, projectID, prPost{tag: "pullRequests.requestReviewers", fields: map[string]any{
							"reviewers": []any{map[string]any{"id": it.id, "kind": it.kind}}, "requested": !it.on,
						}, done: func() { pk.set(it.id, !it.on) }})
					})
				})
			})
		})
	})
}

// prDetailFactRow lays out a 96-wide fact label beside its value.
func (a *App) prDetailFactRow(label string, body func()) {
	ui.Row().Style(style.Gap(8), style.Align(style.Start)).Children(func() {
		ui.Text(label).Style(textSmall, style.TextColor(style.Palette.TextMuted), style.Width(scaled(96)), style.NoShrink(true), style.PaddingY(4))
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(4)).Children(body)
	})
}

// prPickerTrigger renders the edit pencil and its framed popover.
func (a *App) prPickerTrigger(pp *prPanel, pk *prPicker, edit string, load func(), toggle func(prChoice)) {
	pencil := iconButton(iconPencil, edit).
		OnClick(a.do(func() {
			pk.open.Set(!pk.open.Peek())
			if pk.open.Peek() {
				pk.query.Set("")
				load()
			}
		}))
	framedPopover(pencil, pk.open, 260, style.Of(style.Padding(4), style.Gap(listGap)), ui.Placement{Offset: 4}, func() {
		a.prPickerList(pp, pk, toggle)
	})
}

func (a *App) prPickerList(pp *prPanel, pk *prPicker, toggle func(prChoice)) {
	findField(pk.query).Placeholder("Filter…").Label("Filter").AutoFocus()
	ui.Show(live(a, func() bool { return pk.loading && len(pk.items) == 0 }), func() { prNote("Loading…") })
	failure := live(a, func() string { return firstNonEmpty(pk.err, pp.writeErr) })
	ui.Show(func() bool { return failure() != "" }, func() {
		ui.Text(failure).Style(textSmall, style.TextColor(style.Palette.Danger))
	})
	shown := live(a, func() []prChoice {
		query := strings.ToLower(strings.TrimSpace(pk.query.Get()))
		var out []prChoice
		for _, it := range pk.items {
			if strings.Contains(strings.ToLower(it.name+" "+it.login+" "+it.id), query) {
				out = append(out, it)
			}
		}
		return out
	})
	ui.List(shown, func(it prChoice) string { return it.id }, func(it prChoice, _ ui.ListRow) {
		listRow(it.name, func() bool { return it.on }).Checked(it.on).Disabled(live(a, func() bool { return pp.writing })).Children(func() {
			ui.Text(it.name).Style(textControl, style.SingleLine(true), style.Grow(1))
			if it.on {
				ui.Icon(iconCheck).Style(iconSize(16))
			}
		}).OnClick(a.do(func() { toggle(it) }))
	}).Style(style.MaxHeight(220))
	ui.Show(live(a, func() bool { return !pk.loading && pk.err == "" }), func() {
		ui.Show(func() bool { return len(shown()) == 0 }, func() {
			ui.Column().Style(style.Padding(4, 8)).Children(func() { prNote("Nothing found.") })
		})
		ui.Show(live(a, func() bool { return pk.truncated }), func() {
			ui.Column().Style(style.Padding(4, 8)).Children(func() { prNote("There are more than are listed here.") })
		})
	})
}

func (d *prDetail) canLabel() bool {
	return d.Capabilities.Labels && (d.ViewerPerms.Labels == nil || *d.ViewerPerms.Labels)
}

func (d *prDetail) canAskReviewers() bool {
	return d.Capabilities.Reviewers.Request && d.Capabilities.Reviewers.ListCandidates && d.ViewerPerms.RequestReviewers
}
