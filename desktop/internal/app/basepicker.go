package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf16"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/rpc"
)

// fetchAllTimeout outlasts a few slow remotes; the server gives each 5 minutes.
const fetchAllTimeout = 20 * time.Minute

// basePicker chooses what the Branch source compares with.
type basePicker struct {
	open  *ui.Signal[bool]
	query *ui.Signal[string]

	refs    []branch // local and remote, as the server ranks them
	loaded  bool
	more    bool // the server has others, which a search finds
	notRepo bool
	seq     int // the latest load; replies to earlier ones are dropped
	loading bool
	err     string

	fetching    bool
	fetchStatus string // how the last fetch went
	fetchFailed bool

	pick *ui.Signal[int] // the row Enter picks
	list *ui.ListElement[baseRow, string]
}

// baseRow is a branch to compare with, or the server's default for "".
type baseRow struct {
	ref, name string // the full ref and the short name
	remote    bool
}

func newBasePicker() basePicker {
	return basePicker{open: ui.NewSignal(false), query: ui.NewSignal(""), pick: ui.NewSignal(0)}
}

func fullRef(b branch) string {
	if b.IsRemote {
		return "refs/remotes/" + b.Name
	}
	return "refs/heads/" + b.Name
}

func shortRef(ref string) string {
	if name, ok := strings.CutPrefix(ref, "refs/heads/"); ok {
		return name
	}
	return strings.TrimPrefix(ref, "refs/remotes/")
}

// rows are what the picker offers: the default, then the branches.
func (p *basePicker) rows() []baseRow {
	rows := []baseRow{{name: "Default"}}
	for _, r := range p.refs {
		rows = append(rows, baseRow{fullRef(r), r.Name, r.IsRemote})
	}
	return rows
}

// forget drops the branches, which are stale. The picker reads them as it opens.
func (p *basePicker) forget() {
	p.open.Set(false)
	p.seq++
	p.refs, p.loaded, p.loading, p.more, p.err = nil, false, false, false, ""
}

// listRefs asks for the folder's local and remote branches that match query.
func listRefs(ctx context.Context, e *Env, cwd, query string, refresh bool) (res struct {
	IsRepo     bool     `json:"isRepo"`
	Refs       []branch `json:"refs"`
	NextCursor *int     `json:"nextCursor"`
}, err error) {
	input := map[string]any{"cwd": cwd, "limit": loadedBranches, "includeMatchingRemoteRefs": true}
	if query = strings.TrimSpace(query); query != "" {
		input["query"] = query
	}
	if refresh {
		input["refresh"] = true
	}
	raw, err := e.backend.Call(ctx, "vcs.listRefs", input)
	if err == nil {
		err = json.Unmarshal(raw, &res)
	}
	return res, err
}

func (a *App) loadBaseRefs(e *Env, gp *gitPanel, cwd string, refresh bool) {
	p := &gp.bases
	p.seq++
	seq, query := p.seq, p.query.Peek()
	if len(utf16.Encode([]rune(strings.TrimSpace(query)))) > fileSearchMax {
		p.loading, p.refs, p.more, p.err = false, nil, false, fmt.Sprintf("Search for %d characters at most.", fileSearchMax)
		p.pick.Set(0)
		return
	}
	p.loading, p.err = true, ""
	later(a, func(ctx context.Context) (struct {
		refs    []branch
		repo    bool
		hasMore bool
	}, error) {
		res, err := listRefs(ctx, e, cwd, query, refresh)
		return struct {
			refs    []branch
			repo    bool
			hasMore bool
		}{res.Refs, res.IsRepo, res.NextCursor != nil}, err
	}, func(res struct {
		refs    []branch
		repo    bool
		hasMore bool
	}, err error) {
		if seq != p.seq {
			return
		}
		p.loading = false
		if err != nil {
			p.err = "Could not list branches: " + friendly(err)
			return
		}
		p.refs, p.loaded, p.more, p.notRepo = res.refs, true, res.hasMore, !res.repo
		first := 0 // a search is for a branch, not for the default
		if !blank(query) && len(res.refs) > 0 {
			first = 1
		}
		p.pick.Set(first)
		if p.list != nil && p.list.Valid() {
			p.list.ScrollTo(0, s.Start)
		}
	})
}

// typeBaseQuery searches once the user stops typing.
func (a *App) typeBaseQuery(e *Env, gp *gitPanel, cwd string) {
	p := &gp.bases
	p.seq++
	p.loading = true
	seq := p.seq
	a.opts.after(fileSearchDelay, func() {
		a.post(func() {
			if p.seq == seq && p.open.Peek() {
				a.loadBaseRefs(e, gp, cwd, false)
			}
		})
	})
}

// chooseBase compares with ref, the server's default for "".
func (a *App) chooseBase(e *Env, gp *gitPanel, cwd, ref string) {
	gp.bases.open.Set(false)
	if ref == gp.baseRef {
		return
	}
	gp.baseRef, gp.resolvedBaseRef = ref, ""
	a.selectDiff(gp, "")
	gp.clearBranchDiff()
	a.loadBranchDiffInto(e, gp, cwd)
	a.changed()
}

// checkBaseGone says so plainly when the comparison failed because the picked
// branch is no more, as after a fetch that pruned it.
func (a *App) checkBaseGone(e *Env, gp *gitPanel, cwd string, seq int) {
	ref := gp.baseRef
	name := shortRef(ref)
	if ref == "" || len(utf16.Encode([]rune(name))) > fileSearchMax {
		return
	}
	later(a, func(ctx context.Context) (bool, error) {
		res, err := listRefs(ctx, e, cwd, name, true)
		if err != nil || !res.IsRepo || res.NextCursor != nil {
			return false, err
		}
		for _, r := range res.Refs {
			if fullRef(r) == ref {
				return false, nil
			}
		}
		return true, nil
	}, func(gone bool, err error) {
		if gone && seq == gp.branchDiffSeq {
			gp.baseGone = true
			gp.branchDiffErr = name + " no longer exists. Pick another base, or Default."
		}
	})
}

// fetchRemotes fetches every remote on the server, dropping the remote branches
// that are gone, then reads the branches and the diff again.
func (a *App) fetchRemotes(e *Env, gp *gitPanel, cwd string) {
	p := &gp.bases
	if p.fetching {
		return
	}
	p.fetching, p.fetchStatus, p.fetchFailed = true, "", false
	key, threadID := a.gitPanelKey(e), a.threadID
	type result struct {
		Fetched []string `json:"fetchedRemotes"`
		Failed  []struct {
			Name   string `json:"remoteName"`
			Detail string `json:"detail"`
		} `json:"failedRemotes"`
	}
	laterWithin(a, fetchAllTimeout, func(ctx context.Context) (result, error) {
		var res result
		raw, err := e.backend.Call(ctx, "vcs.fetchAll", map[string]any{"cwd": cwd})
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		return res, err
	}, func(res result, err error) {
		p.fetching = false
		if a.gitPanels[key] != gp || a.threadCwd(e, threadID) != cwd {
			return // the panel is about another folder now
		}
		var defect *rpc.DefectError
		switch {
		case errors.As(err, &defect) && strings.Contains(string(defect.Raw), "Unknown request tag"):
			p.fetchStatus, p.fetchFailed = "Update the server to fetch from here.", true
			return
		case err != nil:
			p.fetchStatus, p.fetchFailed = "Fetch failed: "+friendly(err), true
			return
		case len(res.Failed) > 0:
			lines := make([]string, len(res.Failed))
			for i, f := range res.Failed {
				lines[i] = fmt.Sprintf("Could not fetch %s: %s", f.Name, f.Detail)
			}
			p.fetchStatus, p.fetchFailed = strings.Join(lines, "\n"), true
		case len(res.Fetched) == 0:
			p.fetchStatus = "This repository has no remotes."
		default:
			p.fetchStatus = "Fetched " + strings.Join(res.Fetched, ", ") + "."
		}
		a.loadBaseRefs(e, gp, cwd, true)
		if gp.source == "branch" {
			a.loadBranchDiffInto(e, gp, cwd)
		}
	})
}

// baseLabel names the picked base. Called while drawing.
func (gp *gitPanel) baseLabel() string {
	switch {
	case gp.baseRef != "":
		return shortRef(gp.baseRef)
	case gp.resolvedBaseRef != "":
		return "Default (" + shortRef(gp.resolvedBaseRef) + ")"
	}
	return "Default"
}

// step moves the pick, wrapping round.
func (p *basePicker) step(by int) {
	n := len(p.refs) + 1
	i := (p.pick.Peek() + by + n) % n
	p.pick.Set(i)
	if p.list != nil && p.list.Valid() {
		p.list.ScrollTo(i, 0)
	}
}

// branchCompareRow picks the base branch of the Branch source.
func (a *App) branchCompareRow(e *Env, gp *gitPanel, cwd string) {
	p := &gp.bases
	muted := s.TextColor(s.Palette.TextMuted)
	ui.Row().Style(s.Gap(8), s.Padding(8, 12, 0, 12), s.Align(s.Center)).Children(func() {
		ui.Text("Compare with").Style(fontSize(12), muted, s.NoShrink(true))
		label := live(a, gp.baseLabel)
		b := ui.ButtonBase().Label("Base branch").Tooltip("Base branch").Expanded(p.open.Get).
			Style(s.Padding(4, 8), s.Radius(6), s.Gap(4), s.Align(s.Center), s.MinWidth(0), s.Shrink(1), s.BorderWidth(1), s.BorderColor(s.Palette.Border), lit(p.open.Get, s.Palette.SurfacePressed, s.Palette.SurfaceHover)).
			Children(func() {
				ui.Text(label).Style(fontSize(12), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
				ui.Icon(iconChevron).Style(fontSize(11), muted, s.NoShrink(true))
			}).
			OnClick(a.do(func() {
				p.open.Set(!p.open.Peek())
				if p.open.Peek() {
					p.query.Set("")
					p.pick.Set(0)
					a.loadBaseRefs(e, gp, cwd, false)
				}
			}))
		ui.PopoverBase(b, p.open, func(panel ui.Element) {
			panel.Style(panelLook, s.Width(fitWindow(360)))
			a.basePopover(e, gp, cwd)
		}, ui.Placement{Align: s.Start, Offset: 6})
	})
}

func (a *App) basePopover(e *Env, gp *gitPanel, cwd string) {
	p := &gp.bases
	muted := s.TextColor(s.Palette.TextMuted)
	// line is a line of small text, there while it says something.
	line := func(color func() s.Color, text func() string) {
		text = live(a, text)
		ui.Show(func() bool { return text() != "" }, func() {
			ui.Text(text).Selectable().Style(fontSize(12), s.TextColor(color), s.Padding(0, 4), s.NoShrink(true))
		})
	}
	ui.Column().Style(s.Gap(6), s.Padding(8)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			field := ui.SearchField(p.query)
			field.AutoFocus()
			field.Placeholder("Find a branch").
				OnChange(a.do(func() { a.typeBaseQuery(e, gp, cwd) })).
				OnTextKey(func(k ui.TextKey) bool {
					if k.Mods != 0 {
						return false
					}
					switch k.Key {
					case ui.KeyDown:
						p.step(1)
					case ui.KeyUp:
						p.step(-1)
					case ui.KeyEnter:
						// While it loads, the rows are of another search.
						if rows, i := p.rows(), p.pick.Peek(); !p.loading && i < len(rows) {
							a.do(func() { a.chooseBase(e, gp, cwd, rows[i].ref) })()
						}
					default:
						return false
					}
					return true
				}).
				Label("Find a base branch").Style(s.Grow(1), s.MinWidth(80), fontSize(12))
			busy := live(a, func() bool { return p.fetching })
			ui.ButtonBase().Label("Fetch").Tooltip("Fetch all remotes and drop deleted remote branches").Disabled(busy).
				Style(s.Padding(5, 10), s.Radius(8), s.Gap(6), s.Align(s.Center), s.NoShrink(true), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Hover(s.Background(s.Palette.SurfaceHover))).
				Children(func() {
					ui.Show(busy, func() { ui.Spinner() })
					ui.Text("Fetch").Style(fontSize(12))
				}).
				OnClick(a.do(func() { a.fetchRemotes(e, gp, cwd) }))
		})
		line(func() s.Color {
			if p.fetchFailed {
				return s.Palette.Danger
			}
			return s.Palette.TextMuted
		}, func() string { return p.fetchStatus })
		line(func() s.Color { return s.Palette.Danger }, func() string {
			if gp.baseGone {
				return gp.branchDiffErr
			}
			return p.err
		})
		line(func() s.Color { return s.Palette.TextMuted }, func() string {
			switch {
			case p.notRepo:
				return "Not a Git repository."
			case p.more:
				return "Not every branch is listed. Type more of the name."
			case p.loaded && len(p.refs) == 0:
				return "No branches match."
			case !p.loaded && p.loading:
				return "Loading branches…"
			}
			return ""
		})
		list := ui.List(live(a, p.rows), func(r baseRow) string { return r.ref }, func(r baseRow, row ui.ListRow) {
			picked := func() bool { return p.pick.Get() == row.Index() }
			current := live(a, func() bool { return gp.baseRef == r.ref })
			label := r.name
			if r.remote {
				label += " (remote)"
			}
			ui.ButtonBase().Label("Compare with "+label).
				Style(s.Gap(8), s.Padding(5, 8), s.Radius(6), s.Align(s.Center), s.Justify(s.Start), s.Width(s.Fill), lit(picked, s.Palette.SurfacePressed, s.Palette.SurfaceHover)).
				Children(func() {
					ui.Text(r.name).Style(fontSize(12), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
					ui.Spacer()
					if r.remote {
						ui.Text("Remote").Style(fontSize(11), muted, s.NoShrink(true))
					}
					ui.Show(current, func() { ui.Icon(iconCheck).Style(fontSize(13), muted, s.NoShrink(true)) })
				}).
				OnClick(a.do(func() { a.chooseBase(e, gp, cwd, r.ref) }))
		})
		p.list = list
		list.Style(s.MaxHeight(280)).FocusGroup(ui.Vertical)
	})
}
