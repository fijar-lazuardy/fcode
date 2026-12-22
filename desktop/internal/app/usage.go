package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// usageAutoRefresh is how long opening the page trusts the last refresh. Each
// one makes the server probe every provider, so it is not done on every visit.
const usageAutoRefresh = 5 * time.Minute

const (
	allServers   = "All servers"
	allProviders = "All providers"
)

type usagePage struct {
	back       string // sidebar item to return to
	server     string // label picked in the filter
	provider   string
	refreshing map[string]bool // env ids being refreshed
	refreshed  map[string]time.Time
	failed     map[string]string // env id to why its last refresh failed
}

// usageAccount is one subscription, with every server signed in to it.
type usageAccount struct {
	provider state.Provider
	servers  []string
}

func (a *App) openUsage() {
	back := a.selected
	a.leavePage()
	a.page, a.selected = pageUsage, ""
	u := &a.usage
	u.back, u.server, u.provider = back, allServers, allProviders
	if u.refreshing == nil {
		u.refreshing, u.refreshed, u.failed = map[string]bool{}, map[string]time.Time{}, map[string]string{}
	}
	for _, e := range a.envs {
		if time.Since(u.refreshed[e.ID()]) > usageAutoRefresh {
			a.refreshUsage(e)
		}
	}
}

func (a *App) closeUsage() {
	if a.usage.back != "" {
		a.choose(a.usage.back)
		return
	}
	a.leavePage()
	a.page = pageNone
}

// refreshUsage has the server probe its providers; the results come back on the
// config stream, not in the reply.
func (a *App) refreshUsage(e *Env) {
	u, id := &a.usage, e.ID()
	e.mu.Lock()
	ready := e.conn.Kind == session.Ready
	e.mu.Unlock()
	if !ready || u.refreshing[id] {
		return
	}
	u.refreshing[id] = true
	later(a, func(ctx context.Context) (struct{}, error) {
		_, err := e.backend.Call(ctx, "server.refreshProviders", map[string]any{"omitProviders": true})
		return struct{}{}, err
	}, func(_ struct{}, err error) {
		delete(u.refreshing, id)
		delete(u.failed, id)
		if err != nil {
			u.failed[id] = friendly(err)
			return
		}
		u.refreshed[id] = time.Now()
	})
}

// usageAccounts merges the servers' providers by subscription, keeping the
// freshest reading of each.
func (a *App) usageAccounts() []usageAccount {
	var out []usageAccount
	at := map[string]int{}
	for _, e := range a.envs {
		if a.usage.server != allServers && a.usage.server != e.Label() {
			continue
		}
		e.mu.Lock()
		providers := slices.Clone(e.config.Providers)
		e.mu.Unlock()
		for _, p := range providers {
			if !p.ReportsLimits() {
				continue
			}
			key := p.AccountKey()
			i, seen := at[key]
			if key == "" || !seen {
				if key != "" {
					at[key] = len(out)
				}
				out = append(out, usageAccount{p, []string{e.Label()}})
				continue
			}
			if !slices.Contains(out[i].servers, e.Label()) {
				out[i].servers = append(out[i].servers, e.Label())
			}
			// ISO timestamps sort as strings. A failed probe never hides a good reading.
			held, failed := out[i].provider.UsageLimits, p.UsageLimits.Notice() != ""
			if heldFailed := held.Notice() != ""; heldFailed && !failed || heldFailed == failed && p.UsageLimits.CheckedAt > held.CheckedAt {
				out[i].provider = p
			}
		}
	}
	return out
}

func (a *App) usageView() {
	c := ui.Current()
	t, u := c.Theme(), &a.usage
	now := time.Now()
	// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
	c.After(time.Minute) // keep the countdowns current

	servers := []string{allServers}
	for _, e := range a.envs {
		servers = append(servers, e.Label())
	}
	if !slices.Contains(servers, u.server) {
		u.server = allServers // it was removed
	}
	accounts := a.usageAccounts()
	names := []string{allProviders}
	count := map[string]int{}
	for _, acc := range accounts {
		name := acc.provider.Name()
		if count[name]++; count[name] == 1 {
			names = append(names, name)
		}
	}
	if !slices.Contains(names, u.provider) {
		u.provider = allProviders
	}

	ui.Row().Style(s.Wrap(true), s.Gap(8), s.Padding(10, 16), s.Align(s.Center), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.Text("Usage").Style(s.FontSize(15), s.FontWeight(600), s.Margin(0, 6, 0, 0))
		if len(servers) > 2 {
			// TODO(mygo 1.0): ui.Select takes a signal in 1.0, not a pointer: keep u.server in a *ui.Signal and pass it
			ui.Select(&u.server, servers).Key("server").Label("Server")
		}
		if len(names) > 2 {
			// TODO(mygo 1.0): ui.Select takes a signal in 1.0, not a pointer: keep u.provider in a *ui.Signal and pass it
			ui.Select(&u.provider, names).Key("provider").Label("Provider")
		}
		ui.Row().Style(s.Grow(1), s.Gap(8), s.Align(s.Center), s.Justify(s.End)).Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if len(u.refreshing) > 0 {
				ui.Spinner()
			} else if usageButton(iconRefresh, "Refresh usage") {
				for _, e := range a.envs {
					a.refreshUsage(e)
				}
			}
			if usageButton(iconX, "Close usage") {
				a.closeUsage()
			}
		})
	})
	if a.page != pageUsage {
		return
	}

	ui.ScrollView().Style(s.Grow(1)).Children(func() {
		ui.Row().Style(s.Justify(s.Center), s.Padding(24, 12)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MaxWidth(976), s.Gap(28)).Children(func() {
				// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				for _, e := range a.envs {
					if msg := u.failed[e.ID()]; msg != "" {
						ui.Text("Could not refresh " + e.Label() + ": " + msg).Style(s.TextColor(s.Palette.Danger))
					}
				}
				shown := false
				// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				for i, acc := range accounts {
					name := acc.provider.Name()
					if u.provider != allProviders && u.provider != name {
						continue
					}
					shown = true
					detail := ""
					if len(a.envs) > 1 {
						detail = strings.Join(acc.servers, ", ")
					}
					if count[name] > 1 { // same name twice: tell them apart by instance
						detail = strings.TrimPrefix(detail+" · "+acc.provider.InstanceID, " · ")
					}
					ui.Column().Key(i).Style(s.Gap(12)).Children(func() { usageSection(acc.provider, detail, now) })
				}
				if !shown {
					ui.Text("No provider reports subscription limits yet.").Style(s.TextColor(s.Palette.TextMuted))
				}
			})
		})
	})
}

func usageButton(icon *ui.SVG, label string) bool {
	b := ui.ButtonBase().Key(label).Label(label).Tooltip(label).Style(s.Padding(6), s.Radius(6))
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if b.Hovered() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(s.Palette.SurfaceHover)
	}
	b.Children(func() { ui.Icon(icon).Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted)) })
	// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
	return b.Clicked()
}

func usageSection(p state.Provider, detail string, now time.Time) {
	c := ui.Current()
	t, limits := c.Theme(), p.UsageLimits
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		providerIcon(p.Driver, p.Name(), 17)
		ui.Text(p.Name()).Style(s.FontWeight(600))
		if detail != "" {
			ui.Text(detail).Style(s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Shrink(1))
		}
	})
	if notice := limits.Notice(); notice != "" {
		ui.Text(notice).Style(s.TextColor(s.Palette.TextMuted))
	} else {
		for _, w := range limits.DisplayWindows(p.Driver, now) {
			usageCard(w, usageColor(p.Driver), limits.Credits(), now)
		}
	}
	if ext := limits.ExternalUsage; ext != nil && strings.HasPrefix(ext.URL, "https://") {
		ui.Link(ext.Label, ext.URL)
	}
}

func usageCard(w state.UsageWindow, color s.Color, credits int, now time.Time) {
	// The bar drops below the numbers when the window is narrow.
	ui.Row().Key(w.Kind+"|"+w.ID).Style(s.Wrap(true), s.GapX(24), s.GapY(12), s.Padding(14), s.Align(s.Center), s.Radius(10), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
		ui.Column().Style(s.Width(164), s.Gap(4)).Children(func() {
			ui.Text(w.Label).Style(s.FontWeight(500))
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Textf("%d%%", w.Remaining()).Style(s.FontSize(30), s.FontWeight(600))
				ui.Text("left").Style(s.TextColor(s.Palette.TextMuted))
				icon, tip := iconGauge, "On pace with the window"
				switch w.Pace(now) {
				case "":
					return
				case "ahead":
					icon, tip = iconTrendingUp, "Ahead of pace: spending faster than the window elapses"
				case "under":
					icon, tip = iconTrendingDown, "Under pace: headroom left for the rest of the window"
				}
				ui.Icon(icon).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted)).Label(tip).Tooltip(tip)
			})
		})
		usageBar(w, color, credits, now)
	})
}

// usageBar fills what is left. The tick is where even spending would be, and
// the hatched part comes back at the reset.
func usageBar(w state.UsageWindow, color s.Color, credits int, now time.Time) {
	left, timed := w.TimeLeft(now)
	resets := w.ResetsIn(now)
	summary := fmt.Sprintf("%s: %d%% left", w.Label, w.Remaining())
	if timed {
		summary += fmt.Sprintf(", %.0f%% of the window left", left)
	}
	switch resets {
	case "":
	case "now":
		summary += ", resets now"
	default:
		summary += ", resets in " + resets
	}
	creditText := ""
	if credits > 0 {
		creditText = fmt.Sprintf("%d banked reset", credits)
		if credits > 1 {
			creditText += "s"
		}
		summary += ", " + creditText
	}
	track, page := s.Palette.SurfaceHover, s.Palette.Background
	ui.Row().Style(s.Grow(1), s.Basis(160), s.Height(32), s.Padding(0, 8), s.Align(s.Center), s.Justify(s.End)).Label(summary).Tooltip(summary).
		Draw(func(p *ui.Painter, r ui.Rect) {
			p.Clip(r, 6, func() {
				p.Fill(r, track, 0)
				fill := r
				fill.W = r.W * float32(w.Remaining()) / 100
				if resets != "" {
					rest := ui.Rect{X: r.X + fill.W, Y: r.Y, W: r.W - fill.W, H: r.H}
					p.Clip(rest, 0, func() {
						for x := rest.X - r.H; x < rest.X+rest.W; x += 7 {
							p.StrokePolyline([][2]float32{{x, r.Y + r.H}, {x + r.H, r.Y}}, 1, color.Alpha(0.3))
						}
					})
				}
				p.Fill(fill, color.Alpha(0.35).Over(track), 6)
			})
			if timed && r.W >= 6 {
				at := r.X + min(max(r.W*float32(left)/100, 3), r.W-3)
				p.Fill(ui.Rect{X: at - 3, Y: r.Y, W: 6, H: r.H}, page, 0)
				p.Fill(ui.Rect{X: at - 1, Y: r.Y + 2, W: 2, H: r.H - 4}, s.Palette.Text, 1)
			}
		}).Children(func() {
		if resets == "" && credits == 0 {
			return
		}
		// TODO(mygo 1.0): .Background(page.Alpha(0.85)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(s.Gap(5), s.Padding(3, 7), s.Radius(4), s.Align(s.Center), s.Background(page.Alpha(0.85))).Children(func() {
			if resets != "" {
				ui.Icon(iconRefresh).Style(s.FontSize(10), s.TextColor(s.Palette.Text))
				ui.Text(resets).Style(s.FontSize(11), s.NoWrap(true))
			}
			if credits > 0 {
				if resets != "" {
					ui.Text("·").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				}
				ui.Icon(iconTicket).Style(s.FontSize(12), s.TextColor(s.Palette.Text)).Label(creditText)
				ui.Text(fmt.Sprint(credits)).Style(s.FontSize(11), s.FontWeight(600))
			}
		})
	})
}

// usageColor is the provider's color in T3's usage charts.
func usageColor(driver string) s.Color {
	switch driver {
	case "claudeAgent":
		return claudeOrange
	case "antigravity":
		return s.Hex("#8c7bd1")
	case "cursor":
		return s.Hex("#8b8b8b")
	case "opencode":
		return s.Hex("#5b9bbd")
	case "pi":
		return s.Hex("#4d9f8a")
	case "muse":
		return s.Hex("#0866ff")
	}
	return s.Palette.Text
}
