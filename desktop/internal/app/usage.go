package app

import (
	"context"
	"fmt"
	"slices"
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
	e.lock()
	ready := e.conn.Kind == session.Ready
	e.unlock()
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
		e.lock()
		providers := slices.Clone(e.config.Providers)
		e.unlock()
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
	// PORT: usageView waits for its port to MyGo 1.0.
}

func usageButton(icon *ui.SVG, label string) bool {
	// PORT: usageButton waits for its port to MyGo 1.0.
	var z0 bool
	return z0
}

func usageSection(p state.Provider, detail string, now time.Time) {
	// PORT: usageSection waits for its port to MyGo 1.0.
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
