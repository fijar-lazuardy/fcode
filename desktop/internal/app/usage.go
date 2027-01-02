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
	subtitle := func() string {
		switch u.view.Get() {
		case usageCost:
			return "What your agents cost, at API prices."
		case usageTokens:
			return "Tokens used by your agents."
		default:
			return "How much of each plan you have used."
		}
	}

	ui.Shortcut(0, ui.KeyEscape, a.do(func() {
		if a.page == pageUsage && !a.commands.Open.Peek() && !a.deleting.Peek() && !a.asking.open.Peek() && !a.sidebarOpen.Peek() {
			a.closeUsage()
		}
	}))

	a.pageColumn(usageWidth, func() {
		ui.Row().Style(s.Wrap(true), s.GapX(16), s.GapY(8), s.Align(s.Center)).Children(func() {
			ui.Row().Style(s.Grow(1), s.Basis(180), s.MinWidth(0), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Show(live(a, func() bool { return u.settings != nil }), func() {
					iconButton(iconArrowLeft, "Close usage").OnClick(a.do(a.closeUsage))
				})
				ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Text("Usage").Style(textPage, s.MinWidth(0))
					ui.Text(subtitle).Style(textBody, s.TextColor(s.Palette.TextMuted))
				})
			})
			ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center), s.Shrink(0), s.MaxWidth(s.Percent(100))).Children(func() {
				ui.Show(func() bool { return len(servers()) > 2 }, func() {
					selectBox(u.server, servers).Label("Server").OnChange(a.changed)
				})
				ui.Show(func() bool { return len(names()) > 2 }, func() {
					selectBox(u.provider, names).Label("Provider").OnChange(a.changed)
				})
				shown := u.view.Peek()
				joined("View", u.view, "Cost", "Tokens", "Limits").OnChange(a.do(func() {
					// Limits names providers its own way, so a pick does not carry over.
					if v := u.view.Peek(); (v == usageLimits) != (shown == usageLimits) {
						u.provider.Set(allProviders)
					}
					shown = u.view.Peek()
					a.showUsage()
				}))
				ui.Show(busy, func() {
					ui.Box().Style(s.Width(scaled(28)), high(28), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Spinner().Style(s.Width(scaled(16)), high(16))
					})
				}, func() {
					iconButton(iconRefresh, "Refresh usage").OnClick(a.do(func() {
						for _, e := range a.envs {
							if u.spending() {
								a.loadSpending(e, true)
							} else {
								a.refreshUsage(e)
							}
						}
					}))
				})
			})
		})

		ui.DynamicOn(u.view.Get, func(view int) {
			if view == usageLimits {
				a.limitsView()
			} else {
				a.spendingView(view)
			}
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
			ui.Text(func() string { return "Could not refresh " + e.Label() + ": " + failed() }).
				Style(textSmall, s.TextColor(s.Palette.Danger), s.Margin(16, 0, 0, 0))
		})
	})
	ui.For(func() []int { return slices.Sorted(maps.Keys(sections.Get())) }, func(i int) int { return i }, func(i int) {
		a.usageSection(func() usageSection { return sections.Get()[i] })
	})
	ui.Show(func() bool { return len(sections.Get()) == 0 }, func() {
		ui.Column().Style(s.Margin(24, 0, 0, 0)).Children(func() {
			emptyPage(iconGauge, "No provider reports subscription limits yet.", "", nil)
		})
	})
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

	ui.Column().Style(s.Margin(24, 0, 0, 0), s.Gap(8)).Children(func() {
		ui.DynamicOn(func() heading {
			sec := section()
			return heading{sec.provider.Driver, sec.provider.Name(), sec.detail}
		}, func(h heading) {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				providerIcon(h.driver, h.name, 20)
				ui.Text(h.name).Style(textSection, semibold, s.MinWidth(0), s.Shrink(1))
				if h.detail != "" {
					ui.Text(h.detail).Style(textSmall, s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Shrink(1))
				}
			})
		})
		ui.Show(func() bool { return limits().Notice() != "" }, func() {
			settingsCard(func() {
				ui.Text(func() string { return limits().Notice() }).Style(textBody, s.TextColor(s.Palette.TextMuted), s.Padding(12, 0))
			})
		}, func() {
			settingsCard(func() {
				keys := func() []string {
					var out []string
					for _, w := range windows() {
						out = append(out, key(w))
					}
					return out
				}
				ui.For(keys, func(k string) string { return k }, func(k string) {
					first := func() bool { all := keys(); return len(all) > 0 && all[0] == k }
					dividedUnlessFirst(first, func() {
						a.usageWindowRow(func() usageReading {
							for _, w := range windows() {
								if key(w) == k {
									return readUsage(w, section().provider.Driver, limits().Credits(), time.Now())
								}
							}
							return usageReading{}
						})
					})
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
	percent       int     // used, 0 for a window past its reset
	elapsed       float64 // percentage of the window gone by
	timed         bool    // the window has a clock, so elapsed counts
	pace, resets  string
	credits       int
}

func readUsage(w state.UsageWindow, driver string, credits int, now time.Time) usageReading {
	r := usageReading{label: w.Label, driver: driver, pace: w.Pace(now), resets: w.ResetsIn(now), credits: credits}
	if left, ok := w.TimeLeft(now); ok {
		r.elapsed, r.timed = 100-left, true
	}
	// A window that refilled since the server looked warns of nothing.
	if at, err := time.Parse(time.RFC3339, w.ResetsAt); err != nil || at.After(now) {
		r.percent = w.Used()
	}
	return r
}

// warning says that a limit is nearly used up, "" otherwise.
func (r usageReading) warning() string {
	switch {
	case r.percent >= 100:
		return "Used up"
	case r.percent >= limitWarning:
		return "Nearly used up"
	}
	return ""
}

func (r usageReading) warningColor() s.Color { return meterColor(r.percent) }

// outlook says whether the allowance lasts, where its window has a clock.
func (r usageReading) outlook() string {
	switch {
	case r.percent >= 100:
	case r.pace == "ahead":
		return "May run out early"
	case r.pace != "":
		return "Will last until the reset"
	}
	return ""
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

func (a *App) usageWindowRow(read func() usageReading) {
	r := ui.NewMemo(read)
	percentInk := s.Dynamic(func() s.Attr {
		if r.Get().percent >= 100 {
			return s.TextColor(s.Palette.Danger)
		}
		return s.TextColor(s.Palette.Text)
	})
	ui.Column().Style(s.Gap(12), s.Padding(16, 0)).Children(func() {
		// What resets the limit goes below where a narrow window has no room.
		ui.Row().Style(s.Wrap(true), s.GapX(16), s.GapY(8), s.Align(s.Center)).Children(func() {
			ui.Text(func() string { return fmt.Sprintf("%d%%", r.Get().percent) }).Style(textBig, semibold, percentInk, s.NoWrap(true))
			ui.Column().Style(s.Grow(1), s.Basis(120), s.MinWidth(0), s.Gap(4)).Children(func() {
				ui.Text(func() string { return r.Get().label }).Style(textBody, semibold)
				color := s.Dynamic(func() s.Attr { return s.TextColor(r.Get().warningColor()) })
				outlook := func() string { return r.Get().outlook() }
				// Only the bad outlook takes the color of the limit.
				ink := s.Dynamic(func() s.Attr {
					if u := r.Get(); u.pace == "ahead" {
						return s.TextColor(u.warningColor())
					}
					return s.TextColor(s.Palette.TextMuted)
				})
				ui.Show(func() bool { return outlook() != "" }, func() { ui.Text(outlook).Style(textSmall, ink) })
				warning := func() string { return r.Get().warning() }
				ui.Show(func() bool { return warning() != "" }, func() {
					ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
						ui.Icon(iconTriangleAlert).Style(iconSize(16), color)
						ui.Text(warning).Style(textSmall, semibold, color)
					})
				})
			})
			usageResets(r)
		})
		summary := func() string { return r.Get().summary() }
		meter(func() int { return r.Get().percent }).Label(summary).Tooltip(summary)
	})
}

// usageResets says when the window starts over and what can reset it sooner.
func usageResets(reading *ui.Memo[usageReading]) {
	muted := s.TextColor(s.Palette.TextMuted)
	faint := s.TextColor(pal.textFaint)
	resets := func() string {
		switch in := reading.Get().resets; in {
		case "":
			return ""
		case "now":
			return "Resets now"
		default:
			return "Resets in " + in
		}
	}
	ui.Column().Style(s.Gap(4), s.Align(s.End)).Children(func() {
		ui.Show(func() bool { return resets() != "" }, func() { ui.Text(resets).Style(textSmall, faint, s.NoWrap(true)) })
		ui.Show(func() bool { return reading.Get().credits > 0 }, func() {
			ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
				ui.Icon(iconTicket).Style(iconSize(12), muted)
				ui.Text(func() string { return reading.Get().creditText() }).Style(textSmall, muted, s.NoWrap(true))
			})
		})
	})
}
