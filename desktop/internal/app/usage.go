package app

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// usageAutoRefresh is how long opening the page trusts the last refresh. Each
// one makes the server probe every provider, so it is not done on every visit.
const usageAutoRefresh = 5 * time.Minute

const (
	allServers   = "All servers"
	allProviders = "All providers"
)

type usagePage struct {
	back       string           // sidebar item to return to
	view       *ui.Signal[int]  // usageCost, usageTokens or usageLimits
	window     *ui.Signal[int]  // index into spendingDays
	breakdown  *ui.Signal[int]  // breakModel, breakProject, breakThread or breakTime
	all        *ui.Signal[bool] // every project or thread, not only the top ones
	reads      map[spendKey]*spendRead
	titles     map[string]map[string]string // env id to thread id to title, "" while asked
	settings   *settingsReturn              // the page of settings to close back to
	server     *ui.Signal[string]           // label picked in the filter
	provider   *ui.Signal[string]
	refreshing map[string]bool // env ids being refreshed
	refreshed  map[string]time.Time
	failed     map[string]string // env id to why its last refresh failed
}

func newUsagePage() usagePage {
	return usagePage{
		server: ui.NewSignal(allServers), provider: ui.NewSignal(allProviders),
		view: ui.NewSignal(usageLimits), window: ui.NewSignal(0), breakdown: ui.NewSignal(0),
		all: ui.NewSignal(false), reads: map[spendKey]*spendRead{}, titles: map[string]map[string]string{},
	}
}

// settingsReturn is where Settings were when they opened the usage page.
type settingsReturn struct{ page, returnTo string }

// usageAccount is one subscription, with every server signed in to it.
type usageAccount struct {
	provider state.Provider
	servers  []string
}

func (a *App) openUsage() {
	u := &a.usage
	if a.page != pageUsage {
		u.back, u.settings = a.selected, nil
		if a.page == pageSettings {
			u.settings = &settingsReturn{a.settings.page, a.settings.returnTo}
		}
	}
	a.leavePage()
	a.page, a.selected = pageUsage, ""
	u.all.Set(false)
	u.server.Set(allServers)
	u.provider.Set(allProviders)
	if u.refreshing == nil {
		u.refreshing, u.refreshed, u.failed = map[string]bool{}, map[string]time.Time{}, map[string]string{}
	}
	a.showUsage()
}

func (a *App) closeUsage() {
	if from := a.usage.settings; from != nil {
		a.openSettings()
		a.settings.returnTo = from.returnTo
		a.showSettingsPage(from.page)
		return
	}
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
	server := a.usage.server.Get()
	for _, e := range a.envs {
		if server != allServers && server != e.Label() {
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

// usageServers lists the server filter's options.
func (a *App) usageServers() []string {
	servers := []string{allServers}
	for _, e := range a.envs {
		servers = append(servers, e.Label())
	}
	return servers
}

// usageProviders lists the provider filter's options.
func usageProviders(accounts []usageAccount) []string {
	names := []string{allProviders}
	for _, acc := range accounts {
		if name := acc.provider.Name(); !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

// dropUsageFilters resets a filter whose server or provider is gone.
func (a *App) dropUsageFilters() {
	u := &a.usage
	if a.page != pageUsage {
		return
	}
	if !slices.Contains(a.usageServers(), u.server.Peek()) {
		u.server.Set(allServers)
	}
	// The other views keep the provider picked, see spendProviders.
	if !u.spending() && !slices.Contains(usageProviders(a.usageAccounts()), u.provider.Peek()) {
		u.provider.Set(allProviders)
	}
}

// usageSection is what the page shows of one account.
type usageSection struct {
	provider state.Provider
	detail   string // tells it from the others
}

// usageSections lists the accounts the filters let through, by their place
// among all of them.
func (a *App) usageSections() map[int]usageSection {
	accounts := a.usageAccounts()
	count := map[string]int{}
	for _, acc := range accounts {
		count[acc.provider.Name()]++
	}
	out := map[int]usageSection{}
	for i, acc := range accounts {
		name := acc.provider.Name()
		if picked := a.usage.provider.Get(); picked != allProviders && picked != name {
			continue
		}
		detail := ""
		if len(a.envs) > 1 {
			detail = strings.Join(acc.servers, ", ")
		}
		if count[name] > 1 { // same name twice: tell them apart by instance
			detail = strings.TrimPrefix(detail+" · "+acc.provider.InstanceID, " · ")
		}
		out[i] = usageSection{acc.provider, detail}
	}
	return out
}

func (a *App) usageView() {
	u := &a.usage
	servers := live(a, a.usageServers)
	limits := func() bool { return u.view.Get() == usageLimits }
	names := live(a, func() []string {
		if limits() {
			return usageProviders(a.usageAccounts())
		}
		return a.spendProviders()
	})
	busy := live(a, func() bool {
		if limits() {
			return len(u.refreshing) > 0
		}
		return a.spendStatus().loading
	})

	narrow := func() bool { return a.mainWidth() < 560 }
	filters := func() {
		ui.Show(func() bool { return len(servers()) > 2 }, func() {
			ui.Select(u.server, servers).Label("Server").OnChange(a.changed)
		})
		ui.Show(func() bool { return len(names()) > 2 }, func() {
			ui.Select(u.provider, names).Label("Provider").OnChange(a.changed)
		})
	}
	switches := func() {
		ui.Show(func() bool { return !limits() }, func() {
			segmented(u.window, "Past 24h", "7 days", "30 days").Label("Time").OnChange(a.do(a.showUsage))
		})
		shown := u.view.Peek()
		segmented(u.view, "Cost", "Tokens", "Limits").Label("View").OnChange(a.do(func() {
			// Limits names providers its own way, so a pick does not carry over.
			if v := u.view.Peek(); (v == usageLimits) != (shown == usageLimits) {
				u.provider.Set(allProviders)
			}
			shown = u.view.Peek()
			a.showUsage()
		}))
	}
	actions := func() {
		ui.Show(busy, func() { ui.Spinner() }, func() {
			usageButton(iconRefresh, "Refresh usage").OnClick(a.do(func() {
				for _, e := range a.envs {
					if u.spending() {
						a.loadSpending(e, true)
					} else {
						a.refreshUsage(e)
					}
				}
			}))
		})
		usageButton(iconX, "Close usage").OnClick(a.do(a.closeUsage))
	}

	ui.DynamicOn(narrow, func(compact bool) {
		if compact {
			ui.Column().Style(s.Gap(8), s.Padding(10, 12), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text("Usage").Style(fontSize(15), s.FontWeight(600), s.Grow(1))
					actions()
				})
				ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
					filters()
					switches()
				})
			})
			return
		}
		ui.Row().Style(s.Wrap(true), s.Gap(8), s.Padding(10, 16), s.Align(s.Center), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0)).Children(func() {
			ui.Text("Usage").Style(fontSize(15), s.FontWeight(600), s.Margin(0, 6, 0, 0))
			filters()
			ui.Box().Style(s.Grow(1))
			switches()
			actions()
		})
	})

	ui.ScrollView().Style(s.Grow(1)).Children(func() {
		ui.Row().Style(s.Justify(s.Center), s.Padding(24, 12)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MaxWidth(976), s.Gap(28)).Children(func() {
				ui.DynamicOn(u.view.Get, func(view int) {
					if view == usageLimits {
						a.limitsView()
					} else {
						a.spendingView(view)
					}
				})
			})
		})
	})
}

// limitsView is how much of each subscription is used.
func (a *App) limitsView() {
	u := &a.usage
	sections := ui.NewMemoFunc(live(a, a.usageSections), func(x, y map[int]usageSection) bool { return reflect.DeepEqual(x, y) })
	a.eachEnv(func(e *Env) {
		failed := live(a, func() string { return u.failed[e.ID()] })
		ui.Show(func() bool { return failed() != "" }, func() {
			ui.Text(func() string { return "Could not refresh " + e.Label() + ": " + failed() }).Style(s.TextColor(s.Palette.Danger))
		})
	})
	ui.For(func() []int { return slices.Sorted(maps.Keys(sections.Get())) }, func(i int) int { return i }, func(i int) {
		a.usageSection(func() usageSection { return sections.Get()[i] })
	})
	ui.Show(func() bool { return len(sections.Get()) == 0 }, func() {
		ui.Text("No provider reports subscription limits yet.").Style(s.TextColor(s.Palette.TextMuted))
	})
}

func usageButton(icon *ui.SVG, label string) ui.Element {
	return ui.ButtonBase().Label(label).Tooltip(label).Style(s.Padding(6), s.Radius(6), s.Hover(s.Background(s.Palette.SurfaceHover))).
		Children(func() { ui.Icon(icon).Style(fontSize(15), s.TextColor(s.Palette.TextMuted)) })
}

func (a *App) usageSection(section func() usageSection) {
	// A row about to go may still be read once its account is gone.
	limits := func() *state.UsageLimits {
		if l := section().provider.UsageLimits; l != nil {
			return l
		}
		return &state.UsageLimits{}
	}
	windows := live(a, func() []state.UsageWindow {
		return limits().DisplayWindows(section().provider.Driver, time.Now())
	})
	type link struct{ label, url string }
	key := func(w state.UsageWindow) string { return w.Kind + "|" + w.ID }
	type heading struct{ driver, name, detail string }

	ui.Column().Style(s.Gap(12)).Children(func() {
		ui.DynamicOn(func() heading {
			sec := section()
			return heading{sec.provider.Driver, sec.provider.Name(), sec.detail}
		}, func(h heading) {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				providerIcon(h.driver, h.name, 17)
				ui.Text(h.name).Style(s.FontWeight(600))
				if h.detail != "" {
					ui.Text(h.detail).Style(s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Shrink(1))
				}
			})
		})
		ui.Show(func() bool { return limits().Notice() != "" }, func() {
			ui.Text(func() string { return limits().Notice() }).Style(s.TextColor(s.Palette.TextMuted))
		}, func() {
			ui.For(func() []string {
				var keys []string
				for _, w := range windows() {
					keys = append(keys, key(w))
				}
				return keys
			}, func(k string) string { return k }, func(k string) {
				a.usageCard(func() usageReading {
					for _, w := range windows() {
						if key(w) == k {
							return readUsage(w, section().provider.Driver, limits().Credits(), time.Now())
						}
					}
					return usageReading{}
				})
			})
		})
		ui.DynamicOn(func() link {
			if ext := limits().ExternalUsage; ext != nil && strings.HasPrefix(ext.URL, "https://") {
				return link{ext.Label, ext.URL}
			}
			return link{}
		}, func(l link) {
			if l.url != "" {
				ui.Link(l.label, l.url)
			}
		})
	})
}

// usageReading is a window as a card shows it at one moment.
type usageReading struct {
	label, driver string
	used          float64 // percentage, 0 for a window past its reset
	percent       int     // used, as last reported
	elapsed       float64 // percentage of the window gone by
	timed         bool    // the window has a clock, so elapsed counts
	pace, resets  string
	credits       int
}

func readUsage(w state.UsageWindow, driver string, credits int, now time.Time) usageReading {
	r := usageReading{label: w.Label, driver: driver, percent: w.Used(), pace: w.Pace(now), resets: w.ResetsIn(now), credits: credits}
	if left, ok := w.TimeLeft(now); ok {
		r.elapsed, r.timed = 100-left, true
	}
	// A window that refilled since the server looked warns of nothing.
	if at, err := time.Parse(time.RFC3339, w.ResetsAt); err != nil || at.After(now) {
		r.used = w.UsedPercent
	}
	return r
}

// warning says that a limit is nearly used up, "" otherwise.
func (r usageReading) warning() string {
	switch {
	case r.used >= 100:
		return "Used up"
	case r.used >= limitWarning:
		return "Nearly used up"
	}
	return ""
}

func (r usageReading) warningColor() s.Color {
	if r.used >= 100 {
		return s.Palette.Danger
	}
	return s.Palette.Warning
}

func (r usageReading) creditText() string {
	if r.credits == 1 {
		return "1 banked reset"
	}
	return fmt.Sprintf("%d banked resets", r.credits)
}

func (r usageReading) summary() string {
	out := fmt.Sprintf("%s: %d%% used", r.label, r.percent)
	if r.timed {
		out += fmt.Sprintf(", %.0f%% of the window gone", r.elapsed)
	}
	switch r.resets {
	case "":
	case "now":
		out += ", resets now"
	default:
		out += ", resets in " + r.resets
	}
	if r.credits > 0 {
		out += ", " + r.creditText()
	}
	if w := r.warning(); w != "" {
		out += ", " + strings.ToLower(w)
	}
	return out
}

func (a *App) usageCard(read func() usageReading) {
	r := ui.NewMemo(read)
	// The bar drops below the numbers when the window is narrow.
	border := s.Dynamic(func() s.Attr {
		if r.Get().warning() != "" {
			return s.BorderColor(r.Get().warningColor())
		}
		return s.BorderColor(s.Palette.Border)
	})
	ui.Row().Style(s.Wrap(true), s.GapX(24), s.GapY(12), s.Padding(14), s.Align(s.Center), s.Radius(10), s.BorderWidth(1), border).Children(func() {
		ui.Column().Style(s.Width(scaled(164)), s.Gap(4)).Children(func() {
			ui.Text(func() string { return r.Get().label }).Style(s.FontWeight(500))
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(func() string { return fmt.Sprintf("%d%%", r.Get().percent) }).Style(fontSize(30), s.FontWeight(600))
				ui.Text("used").Style(s.TextColor(s.Palette.TextMuted))
				ui.DynamicOn(func() string { return r.Get().pace }, func(pace string) {
					icon, tip := iconGauge, "On pace with the window"
					switch pace {
					case "":
						return
					case "ahead":
						icon, tip = iconTrendingUp, "Ahead of pace: spending faster than the window elapses"
					case "under":
						icon, tip = iconTrendingDown, "Under pace: spending slower than the window elapses"
					}
					ui.Icon(icon).Style(fontSize(14), s.TextColor(s.Palette.TextMuted)).Label(tip).Tooltip(tip)
				})
			})
			ui.DynamicOn(func() string { return r.Get().warning() }, func(text string) {
				if text == "" {
					return
				}
				color := s.Dynamic(func() s.Attr { return s.TextColor(r.Get().warningColor()) })
				ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
					ui.Icon(iconTriangleAlert).Style(fontSize(13), color)
					ui.Text(text).Style(fontSize(12), s.FontWeight(600), color)
				})
			})
		})
		usageBar(r)
	})
}

// usageBar fills with what is used. The tick is where even spending would be,
// and the hatched part comes back at the reset.
func usageBar(reading *ui.Memo[usageReading]) {
	summary := func() string { return reading.Get().summary() }
	bar := ui.Row().Style(s.Grow(1), s.Basis(160), s.Height(32), s.Padding(0, 8), s.Align(s.Center), s.Justify(s.End)).Label(summary).Tooltip(summary).
		Draw(func(p *ui.Painter, r ui.Rect) {
			u, t := reading.Peek(), p.Theme()
			color := t.Resolve(usageColor(u.driver)) // Over blends a palette token as black
			p.Clip(r, 6, func() {
				p.Fill(r, t.SurfaceHover, 0)
				fill := r
				fill.W = r.W * float32(u.percent) / 100
				p.Fill(fill, color.Alpha(0.35).Over(t.SurfaceHover), 6)
				if u.resets != "" {
					p.Clip(fill, 6, func() {
						for x := fill.X - r.H; x < fill.X+fill.W; x += 7 {
							p.StrokePolyline([][2]float32{{x, r.Y + r.H}, {x + r.H, r.Y}}, 1, color.Alpha(0.3))
						}
					})
				}
			})
			if u.timed && r.W >= 6 {
				at := r.X + min(max(r.W*float32(u.elapsed)/100, 3), r.W-3)
				p.Fill(ui.Rect{X: at - 3, Y: r.Y, W: 6, H: r.H}, t.Background, 0)
				p.Fill(ui.Rect{X: at - 1, Y: r.Y + 2, W: 2, H: r.H - 4}, t.Text, 1)
			}
		})
	ui.Effect(func() {
		reading.Get()
		bar.Repaint()
	})
	type chip struct {
		resets, creditText string
		credits            int
	}
	bar.Children(func() {
		ui.DynamicOn(func() chip {
			r := reading.Get()
			return chip{r.resets, r.creditText(), r.credits}
		}, func(r chip) {
			if r.resets == "" && r.credits == 0 {
				return
			}
			ui.Row().Style(s.Gap(5), s.Padding(3, 7), s.Radius(4), s.Align(s.Center), s.Background(s.Palette.Background.Alpha(0.85))).Children(func() {
				if r.resets != "" {
					ui.Icon(iconRefresh).Style(fontSize(10), s.TextColor(s.Palette.Text))
					ui.Text(r.resets).Style(fontSize(11), s.NoWrap(true))
				}
				if r.credits > 0 {
					if r.resets != "" {
						ui.Text("·").Style(fontSize(11), s.TextColor(s.Palette.TextMuted))
					}
					ui.Icon(iconTicket).Style(fontSize(12), s.TextColor(s.Palette.Text)).Label(r.creditText)
					ui.Text(fmt.Sprint(r.credits)).Style(fontSize(11), s.FontWeight(600))
				}
			})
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
