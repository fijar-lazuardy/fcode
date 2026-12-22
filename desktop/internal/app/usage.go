package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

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

func (a *App) usageView(c *ui.Context) {
	t, u := c.Theme(), &a.usage
	now := time.Now()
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

	ui.Row(c).Wrap().Gap(8).Padding(10, 16).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
		ui.Text(c, "Usage").FontSize(15).FontWeight(600).Margin(0, 6, 0, 0)
		if len(servers) > 2 {
			ui.Select(c.Key("server"), &u.server, servers).Label("Server")
		}
		if len(names) > 2 {
			ui.Select(c.Key("provider"), &u.provider, names).Label("Provider")
		}
		ui.Row(c).Grow(1).Gap(8).AlignItems(ui.Center).Justify(ui.End).Children(func() {
			if len(u.refreshing) > 0 {
				ui.Spinner(c)
			} else if usageButton(c, iconRefresh, "Refresh usage") {
				for _, e := range a.envs {
					a.refreshUsage(e)
				}
			}
			if usageButton(c, iconX, "Close usage") {
				a.closeUsage()
			}
		})
	})
	if a.page != pageUsage {
		return
	}

	ui.Scroll(c).Grow(1).Children(func() {
		ui.Row(c).Justify(ui.Center).Padding(24, 12).Children(func() {
			ui.Column(c).Grow(1).MaxWidth(976).Gap(28).Children(func() {
				for _, e := range a.envs {
					if msg := u.failed[e.ID()]; msg != "" {
						ui.Text(c, "Could not refresh "+e.Label()+": "+msg).Wrap().TextColor(t.Danger)
					}
				}
				shown := false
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
					ui.Column(c.Key(i)).Gap(12).Children(func() { usageSection(c, acc.provider, detail, now) })
				}
				if !shown {
					ui.Text(c, "No provider reports subscription limits yet.").TextColor(t.TextMuted)
				}
			})
		})
	})
}

func usageButton(c *ui.Context, icon *ui.SVG, label string) bool {
	b := ui.ButtonBase(c.Key(label)).Label(label).Tooltip(label).Padding(6).Radius(6)
	if b.Hovered() {
		b.Background(c.Theme().SurfaceHover)
	}
	b.Children(func() { ui.Icon(c, icon).FontSize(15).TextColor(c.Theme().TextMuted) })
	return b.Clicked()
}

func usageSection(c *ui.Context, p state.Provider, detail string, now time.Time) {
	t, limits := c.Theme(), p.UsageLimits
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		providerIcon(c, p.Driver, p.Name(), 17)
		ui.Text(c, p.Name()).FontWeight(600)
		if detail != "" {
			ui.Text(c, detail).TextColor(t.TextMuted).NoWrap().Ellipsis("…").Shrink(1)
		}
	})
	if notice := limits.Notice(); notice != "" {
		ui.Text(c, notice).Wrap().TextColor(t.TextMuted)
	} else {
		for _, w := range limits.DisplayWindows(p.Driver, now) {
			usageCard(c, w, usageColor(c, p.Driver), limits.Credits(), now)
		}
	}
	if ext := limits.ExternalUsage; ext != nil && strings.HasPrefix(ext.URL, "https://") {
		ui.Link(c, ext.Label, ext.URL)
	}
}

func usageCard(c *ui.Context, w state.UsageWindow, color ui.Color, credits int, now time.Time) {
	t := c.Theme()
	// The bar drops below the numbers when the window is narrow.
	ui.Row(c.Key(w.Kind+"|"+w.ID)).Wrap().GapX(24).GapY(12).Padding(14).AlignItems(ui.Center).Radius(10).Border(1, t.Border).Children(func() {
		ui.Column(c).Width(164).Gap(4).Children(func() {
			ui.Text(c, w.Label).Wrap().FontWeight(500)
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, fmt.Sprintf("%d%%", w.Remaining())).FontSize(30).FontWeight(600)
				ui.Text(c, "left").TextColor(t.TextMuted)
				icon, tip := iconGauge, "On pace with the window"
				switch w.Pace(now) {
				case "":
					return
				case "ahead":
					icon, tip = iconTrendingUp, "Ahead of pace: spending faster than the window elapses"
				case "under":
					icon, tip = iconTrendingDown, "Under pace: headroom left for the rest of the window"
				}
				ui.Icon(c, icon).FontSize(14).TextColor(t.TextMuted).Label(tip).Tooltip(tip)
			})
		})
		usageBar(c, w, color, credits, now)
	})
}

// usageBar fills what is left. The tick is where even spending would be, and
// the hatched part comes back at the reset.
func usageBar(c *ui.Context, w state.UsageWindow, color ui.Color, credits int, now time.Time) {
	t := c.Theme()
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
	track, page := t.SurfaceHover, t.Background
	ui.Row(c).Grow(1).Basis(160).Height(32).Padding(0, 8).AlignItems(ui.Center).Justify(ui.End).Label(summary).Tooltip(summary).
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
				p.Fill(ui.Rect{X: at - 1, Y: r.Y + 2, W: 2, H: r.H - 4}, t.Text, 1)
			}
		}).Children(func() {
		if resets == "" && credits == 0 {
			return
		}
		ui.Row(c).Gap(5).Padding(3, 7).Radius(4).AlignItems(ui.Center).Background(page.Alpha(0.85)).Children(func() {
			if resets != "" {
				ui.Icon(c, iconRefresh).FontSize(10).TextColor(t.Text)
				ui.Text(c, resets).FontSize(11).NoWrap()
			}
			if credits > 0 {
				if resets != "" {
					ui.Text(c, "·").FontSize(11).TextColor(t.TextMuted)
				}
				ui.Icon(c, iconTicket).FontSize(12).TextColor(t.Text).Label(creditText)
				ui.Text(c, fmt.Sprint(credits)).FontSize(11).FontWeight(600)
			}
		})
	})
}

// usageColor is the provider's color in T3's usage charts.
func usageColor(c *ui.Context, driver string) ui.Color {
	switch driver {
	case "claudeAgent":
		return claudeOrange
	case "antigravity":
		return ui.Hex("#8c7bd1")
	case "cursor":
		return ui.Hex("#8b8b8b")
	case "opencode":
		return ui.Hex("#5b9bbd")
	case "pi":
		return ui.Hex("#4d9f8a")
	case "muse":
		return ui.Hex("#0866ff")
	}
	return c.Theme().Text
}
