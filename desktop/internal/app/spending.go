package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"

	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// Views of the usage page, in the order of its switch.
const (
	usageCost = iota
	usageTokens
	usageLimits
)

// spendingDays are the windows of the usage page's switch.
var spendingDays = []int{1, 7, 30}

// spendingMaxAge is how old a summary may be when its view opens. Each one has
// the server look through every provider's history for changes.
const spendingMaxAge = time.Minute

// spendRead is the usage of one server over one window.
type spendRead struct {
	summary *state.SpendSummary // the last good one, nil before it
	window  state.SpendWindow   // of summary
	at      time.Time           // when the last read ended
	loading bool
	err     string
}

func (u *usagePage) spending() bool { return u.view.Peek() != usageLimits }

func (u *usagePage) read(e *Env) *spendRead {
	return u.reads[spendKey{e.ID(), spendingDays[u.window.Peek()]}]
}

type spendKey struct {
	env  string
	days int
}

// showUsage loads what the page's view needs, unless it was read just now.
func (a *App) showUsage() {
	u := &a.usage
	for _, e := range a.envs {
		if !u.spending() {
			if time.Since(u.refreshed[e.ID()]) > usageAutoRefresh {
				a.refreshUsage(e)
			}
		} else if r := u.read(e); r == nil || time.Since(r.at) > spendingMaxAge {
			a.loadSpending(e, false)
		}
	}
}

// loadMissingSpending reads servers that connected while the page was open.
func (a *App) loadMissingSpending() {
	if a.page != pageUsage || !a.usage.spending() {
		return
	}
	for _, e := range a.envs {
		if a.usage.read(e) == nil {
			a.loadSpending(e, false)
		}
	}
}

// loadSpending asks a server for the usage of the window picked. The server
// may first answer from its last scan; it is then asked again for the new one.
// prices has it also fetch current model prices.
func (a *App) loadSpending(e *Env, prices bool) {
	u := &a.usage
	e.lock()
	ready, filter := e.conn.Kind == session.Ready, e.config.UsageModelFilter
	e.unlock()
	key := spendKey{e.ID(), spendingDays[u.window.Peek()]}
	r := u.reads[key]
	if !ready || r != nil && r.loading {
		return
	}
	if r == nil {
		r = &spendRead{}
		u.reads[key] = r
	}
	r.loading = true
	window := state.NewSpendWindow(key.days, time.Now())

	var ask func(option string)
	ask = func(option string) {
		later(a, func(ctx context.Context) (*state.SpendSummary, error) {
			if prices && option == "" {
				// Without new prices the server still has the ones it holds.
				_, _ = e.backend.Call(ctx, "server.refreshUsageRates", map[string]any{})
			}
			payload := window.Payload(timeZone(), filter)
			if option != "" {
				payload[option] = true
			}
			raw, err := e.backend.Call(ctx, "server.getUsageSummary", payload)
			if err != nil {
				return nil, err
			}
			sum := &state.SpendSummary{}
			return sum, json.Unmarshal(raw, sum)
		}, func(sum *state.SpendSummary, err error) {
			if err != nil && option == "provisional" {
				ask("") // the saved answer only speeds things up
				return
			}
			r.err = friendly(err)
			if err == nil {
				r.summary, r.window = sum, window
				if sum.Refreshing() && option != "awaitRefresh" {
					ask(map[string]string{"provisional": "", "": "awaitRefresh"}[option])
					return
				}
			}
			r.loading, r.at = false, time.Now()
		})
	}
	if r.summary == nil && !prices {
		ask("provisional")
	} else {
		ask("")
	}
}

// timeZone is the name of the desktop's time zone, by which servers tell days
// apart. Go knows the zone's rules but mostly not its name.
func timeZone() string {
	if name := time.Local.String(); name != "Local" && name != "" {
		return name
	}
	if path, err := filepath.EvalSymlinks("/etc/localtime"); err == nil {
		if _, name, ok := strings.Cut(path, "zoneinfo/"); ok {
			return name
		}
	}
	if raw, err := os.ReadFile("/etc/timezone"); err == nil {
		if name := strings.TrimSpace(string(raw)); name != "" {
			return name
		}
	}
	return time.Now().Format("-07:00")
}

func spendDriver(kind string) string {
	if kind == "claude" {
		return "claudeAgent"
	}
	return kind
}

func spendName(kind string) string {
	switch kind {
	case "claude":
		return "Claude Code"
	case "codex":
		return "Codex"
	case "grok":
		return "Grok Build"
	case "cursor":
		return "Cursor"
	case "opencode":
		return "OpenCode"
	case "antigravity":
		return "Antigravity"
	case "pi":
		return "Pi"
	case "muse":
		return "Muse Code"
	}
	return kind
}

// spendReport adds up the servers the filters let through.
func (a *App) spendReport(provider string) state.SpendReport {
	window := state.NewSpendWindow(spendingDays[a.usage.window.Get()], time.Now())
	var reads []state.SpendRead
	server := a.usage.server.Get()
	for _, e := range a.envs {
		r := a.usage.read(e)
		if r == nil || r.summary == nil || server != allServers && server != e.Label() {
			continue
		}
		reads = append(reads, state.SpendRead{Server: e.Label(), Window: r.window, Summary: r.summary})
	}
	// The chart ends where the newest summary does, not now.
	for i, r := range reads {
		if i == 0 || r.Window.Until.After(window.Until) {
			window = r.Window
		}
	}
	return state.MergeSpending(window, reads, func(kind string) bool {
		return provider == allProviders || provider == spendName(kind)
	})
}

// spendProviders lists the provider filter's options. The one picked stays,
// even when the window has nothing of it.
func (a *App) spendProviders() []string {
	names := []string{allProviders}
	for _, p := range a.spendReport(allProviders).Providers {
		names = append(names, spendName(p.Provider))
	}
	if picked := a.usage.provider.Get(); !slices.Contains(names, picked) {
		names = append(names, picked)
	}
	return names
}

// spendStatus is why the page has nothing to show, or what it shows is not whole.
type spendStatus struct {
	loading, answered bool
	errors            string
}

func (a *App) spendStatus() spendStatus {
	var out spendStatus
	var errs []string
	server := a.usage.server.Get()
	a.usage.window.Get()
	for _, e := range a.envs {
		if server != allServers && server != e.Label() {
			continue
		}
		r := a.usage.read(e)
		switch {
		case r == nil && e.conn.Kind != session.Ready:
			errs = append(errs, e.Label()+" is not connected.")
			continue
		case r == nil:
			out.loading = true
			continue
		case r.err != "":
			errs = append(errs, "Could not read usage from "+e.Label()+": "+r.err)
		}
		out.loading = out.loading || r.loading
		out.answered = out.answered || r.summary != nil
	}
	out.errors = strings.Join(errs, "\n")
	return out
}

// spendingView is the page's Cost and Tokens views.
func (a *App) spendingView(metric int) {
	status := ui.NewMemo(live(a, a.spendStatus))
	report := ui.NewMemoFunc(live(a, func() state.SpendReport { return a.spendReport(a.usage.provider.Get()) }),
		func(x, y state.SpendReport) bool { return reflect.DeepEqual(x, y) })
	muted := s.TextColor(s.Palette.TextMuted)

	ui.Show(func() bool { return status.Get().errors != "" }, func() {
		ui.Text(func() string { return status.Get().errors }).Style(s.TextColor(s.Palette.Danger))
	})
	ui.Show(func() bool { return !status.Get().answered }, func() {
		ui.Show(func() bool { return status.Get().loading }, func() {
			ui.Text("Reading your providers' history. The first time can take a while.").Style(muted)
		})
	}, func() {
		ui.Dynamic(func() {
			r := report.Get()
			for _, note := range r.Notes {
				ui.Text(note).Style(muted, s.FontSize(12))
			}
			if r.Tokens == 0 && r.Cost == 0 {
				ui.Text("No usage in this time.").Style(muted)
				return
			}
			v := spendView{r, metric}
			ui.Row().Style(s.Wrap(true), s.GapX(24), s.GapY(24), s.Align(s.Start)).Children(func() {
				v.summary()
				v.chart()
			})
			v.totals()
			v.split()
			v.breakdown(a.usage.breakdown)
		})
	})
}

// spendView is a report as shown by cost or by tokens.
type spendView struct {
	r      state.SpendReport
	metric int
}

func (v spendView) of(x state.SpendAmount) float64 {
	if v.metric == usageCost {
		return x.Cost
	}
	return float64(x.Tokens)
}

func (v spendView) format(n float64) string {
	if v.metric == usageCost {
		return state.FormatUSD(n)
	}
	return state.FormatTokens(n)
}

func (v spendView) share(x state.SpendAmount) string {
	return state.FormatShare(v.of(x), v.of(v.r.SpendAmount))
}

func sessionCount(n int) string { return fmt.Sprintf("%d session%s", n, plural(n)) }

func (v spendView) summary() {
	muted := s.TextColor(s.Palette.TextMuted)
	ui.Column().Style(s.Basis(260), s.Grow(1), s.MinWidth(0), s.MaxWidth(320), s.Gap(16)).Children(func() {
		ui.Column().Style(s.Gap(4)).Children(func() {
			ui.Text(v.format(v.of(v.r.SpendAmount))).Style(s.FontSize(36), s.FontWeight(600))
			sub := sessionCount(v.r.Sessions)
			if v.metric == usageCost {
				sub += " · API estimate"
			}
			ui.Text(sub).Style(s.FontSize(12), muted)
		})
		for _, p := range v.r.Providers {
			driver, name := spendDriver(p.Provider), spendName(p.Provider)
			value := p.CostText()
			detail := v.share(p.SpendAmount) + " of cost · " + state.FormatTokens(float64(p.Tokens)) + " tokens"
			if v.metric == usageTokens {
				detail = v.share(p.SpendAmount) + " of tokens · " + p.CostText()
				value = state.FormatTokens(float64(p.Tokens))
			}
			ui.Column().Style(s.Gap(4)).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(usageColor(driver)))
					providerIcon(driver, name, 16)
					ui.Text(name).Style(s.SingleLine(true), s.Grow(1), s.MinWidth(0))
					ui.Text(value).Style(s.NoWrap(true))
				})
				ui.Row().Style(s.Wrap(true), s.GapX(8), s.GapY(2), s.Align(s.Center)).Children(func() {
					ui.Text(sessionCount(p.Sessions)).Style(s.FontSize(12), muted, s.NoWrap(true))
					ui.Text(detail).Style(s.FontSize(12), muted)
				})
			})
		}
	})
}

func (v spendView) pointLabel(at time.Time) string {
	if v.r.Window.Hourly {
		return state.Hour(at)
	}
	return at.Format("Jan 2")
}

func (v spendView) chart() {
	per, what := "Daily ", "cost"
	if v.r.Window.Hourly {
		per = "Hourly "
	}
	if v.metric == usageTokens {
		what = "processed tokens"
	}
	points := v.r.Points
	xs := make([]float32, len(points))
	hi := 0.0
	for i, p := range points {
		xs[i] = float32(i) / float32(len(points)-1)
		for _, by := range p.By {
			hi = max(hi, v.of(by))
		}
	}
	if hi <= 0 {
		hi = 1
	}
	y := chart.NewLinear(0, hi).Nice(3)
	y.Format = func(n float64) string {
		if n == 0 {
			return "0"
		}
		if v.metric == usageCost && y.Hi < 0.1 {
			return fmt.Sprintf("$%.4g", n)
		}
		return v.format(n)
	}
	type line struct {
		provider string
		color    s.Color
		ys       []float32
	}
	var lines []line
	for _, p := range v.r.Providers {
		l := line{p.Provider, usageColor(spendDriver(p.Provider)), make([]float32, len(points))}
		for i := range points {
			l.ys[i] = y.At(v.of(points[i].By[p.Provider]))
		}
		if slices.Max(l.ys) > 0 {
			lines = append(lines, l)
		}
	}
	yt := y.Ticks(3)
	last := len(points) - 1
	var xt []chart.Tick
	for _, i := range []int{0, len(points) / 2, last} {
		xt = append(xt, chart.Tick{At: xs[i], Label: v.pointLabel(points[i].At)})
	}
	describe := func(i int) string {
		parts := []string{v.pointLabel(points[i].At) + ": " + v.format(v.of(points[i].SpendAmount))}
		for _, l := range lines {
			if by := v.of(points[i].By[l.provider]); by > 0 {
				parts = append(parts, spendName(l.provider)+" "+v.format(by))
			}
		}
		return strings.Join(parts, ", ")
	}

	ui.Column().Style(s.Basis(420), s.Grow(2), s.MinWidth(0), s.Gap(16)).Children(func() {
		ui.Text(per + what).Style(s.FontWeight(500))
		axis := func(_ chart.Side, t chart.Tick) {
			ui.Text(t.Label).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
		}
		chart.Plot(chart.Axes{Left: yt, Bottom: xt, Label: axis, Gap: 8}, func(area ui.Element) {
			area.Draw(func(p *ui.Painter, r ui.Rect) {
				t := p.Theme()
				for _, tick := range yt {
					p.Line(r.X, chart.Y(r, tick.At), r.X+r.W, chart.Y(r, tick.At), 1, t.Border)
				}
				for _, l := range lines {
					color := t.Resolve(l.color)
					p.FillPath(chart.Area(r, xs, nil, l.ys, chart.CurveMonotone), color.Alpha(0.14))
					p.StrokePath(chart.Line(r, xs, l.ys, chart.CurveMonotone), 2, color)
				}
			})
			selected := ui.NewSignal(-1)
			chart.Select(area, chart.Selection{Index: selected, Xs: func() []float32 { return xs }, Label: per + what, Describe: describe})
			ui.DynamicOn(selected.Get, func(i int) {
				if i < 0 || i > last {
					return
				}
				chart.RuleX(xs[i], 1).Style(s.Background(s.Palette.TextMuted))
				for _, l := range lines {
					chart.Point(xs[i], l.ys[i], 7, 7).Style(s.Radius(4), s.Background(l.color))
				}
				side := s.Start
				if i > last/2 {
					side = s.End
				}
				chart.Anchor(xs[i], 1, side, s.Start, func() { v.pointCard(points[i]) })
			})
		}).Style(s.Height(240), s.Padding(0, 20, 0, 0)) // half of the last label
	})
}

// pointCard is what the chart says about the hour or day under the pointer.
func (v spendView) pointCard(p state.SpendPoint) {
	card().Style(s.Margin(0, 8), s.Padding(8, 10), s.Gap(4), s.Radius(8)).Children(func() {
		row := func(name, value string, dot func()) {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				dot()
				ui.Text(name).Style(s.FontSize(12), s.Grow(1), s.NoWrap(true), s.Margin(0, 12, 0, 0))
				ui.Text(value).Style(s.FontSize(12), s.NoWrap(true))
			})
		}
		at := p.At.Format("Mon, Jan 2")
		if v.r.Window.Hourly {
			at = state.DateClock(p.At)
		}
		row(at, v.format(v.of(p.SpendAmount)), func() {})
		for _, r := range v.r.Providers {
			if by := v.of(p.By[r.Provider]); by > 0 {
				row(spendName(r.Provider), v.format(by), func() {
					ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Background(usageColor(spendDriver(r.Provider))))
				})
			}
		}
	})
}

func spendHeading(text string) { ui.Text(text).Style(s.FontWeight(500)) }

func (v spendView) totals() {
	ui.Column().Style(s.Gap(14)).Children(func() {
		spendHeading("Totals")
		ui.Row().Style(s.Wrap(true), s.GapX(16), s.GapY(14)).Children(func() {
			for _, t := range []struct{ label, value string }{
				{"Processed tokens", state.FormatTokens(float64(v.r.Tokens))},
				{"Cached input", state.FormatTokens(v.r.TokenSplit.CacheRead)},
				{"Uncached input", state.FormatTokens(v.r.TokenSplit.Input)},
				{"Output", state.FormatTokens(v.r.TokenSplit.Output)},
				{"Cache savings", state.FormatUSD(v.r.Savings)},
			} {
				ui.Column().Style(s.Basis(130), s.Grow(1), s.Gap(4)).Children(func() {
					ui.Text(t.label).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					ui.Text(t.value).Style(s.FontSize(16), s.FontWeight(500))
				})
			}
		})
	})
}

func (v spendView) split() {
	title, by := "Cost by type", v.r.CostSplit
	if v.metric == usageTokens {
		title, by = "Tokens by type", v.r.TokenSplit
	}
	type part struct {
		label string
		value float64
		color s.Color
	}
	parts := []part{
		{"Input", by.Input, s.LightDark(s.Hex("#848484"), s.Hex("#737373"))},
		{"Cache read", by.CacheRead, s.LightDark(s.Hex("#c0c0c0"), s.Hex("#383838"))},
		{"Cache write", by.CacheWrite, s.LightDark(s.Hex("#6d6d6d"), s.Hex("#949494"))},
		{"Output", by.Output, s.LightDark(s.Hex("#3c3c43"), s.Hex("#f5f5f5"))},
		{"Other", by.Other, s.LightDark(s.Hex("#a3a3a3"), s.Hex("#565656"))},
	}
	parts = slices.DeleteFunc(parts, func(p part) bool { return p.value <= 0 })
	if len(parts) == 0 {
		return
	}
	total := 0.0
	for _, p := range parts {
		total += p.value
	}
	ui.Column().Style(s.Gap(12), s.MaxWidth(464)).Children(func() {
		spendHeading(title)
		ui.Box().Style(s.Height(8)).Draw(func(p *ui.Painter, r ui.Rect) {
			p.Clip(r, 4, func() {
				x := r.X
				for _, part := range parts {
					w := r.W * float32(part.value/total)
					p.Fill(ui.Rect{X: x, Y: r.Y, W: max(w-1, 1), H: r.H}, p.Theme().Resolve(part.color), 0)
					x += w
				}
			})
		})
		ui.Row().Style(s.Wrap(true), s.GapX(16), s.GapY(6)).Children(func() {
			for _, part := range parts {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Box().Style(s.Width(8), s.Height(8), s.Radius(2), s.Background(part.color))
					ui.Text(part.label).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
					ui.Text(v.format(part.value)).Style(s.FontSize(12), s.NoWrap(true))
				})
			}
		})
	})
}

func (v spendView) breakdown(selected *ui.Signal[int]) {
	unit := "Day"
	if v.r.Window.Hourly {
		unit = "Hour"
	}
	ui.Column().Style(s.Gap(8)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			spendHeading("Breakdown")
			segmented(selected, "Model", unit).Label("Breakdown by")
		})
		ui.DynamicOn(selected.Get, func(by int) {
			if by == 0 {
				v.modelRows()
			} else {
				v.pointRows(unit)
			}
		})
	})
}

func (v spendView) modelRows() {
	models := v.r.Models
	if v.metric == usageTokens {
		models = slices.Clone(models)
		slices.SortStableFunc(models, func(a, b state.SpendRow) int { return int(min(max(b.Tokens-a.Tokens, -1), 1)) })
	}
	spendRow("#", func() { ui.Text("Model").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted)) }, "Cost", "Share", "Tokens", true)
	top := v.of(models[0].SpendAmount)
	for i, m := range models {
		driver := spendDriver(m.Provider)
		spendRow(fmt.Sprint(i+1), func() {
			ui.Column().Style(s.Gap(6)).Children(func() {
				ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
					providerIcon(driver, spendName(m.Provider), 14)
					ui.Text(m.Model).Style(s.SingleLine(true), s.Shrink(1), s.MinWidth(0)).Tooltip(m.Model)
				})
				if w := v.of(m.SpendAmount); w > 0 {
					ui.Box().Style(s.Width(max(192*float32(w/top), 2)), s.MaxWidth(s.Percent(100)), s.Height(2), s.Radius(1), s.Background(usageColor(driver)))
				}
			})
		}, m.CostText(), v.share(m.SpendAmount), state.FormatTokens(float64(m.Tokens)), false)
	}
}

// pointRows lists the hours or days that have usage, newest first.
func (v spendView) pointRows(unit string) {
	spendRow("", func() { ui.Text(unit).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted)) }, "Cost", "Share", "Tokens", true)
	for _, p := range slices.Backward(v.r.Points) {
		if p.Tokens == 0 && p.Cost == 0 {
			continue
		}
		label := p.At.Format("Mon, Jan 2")
		if v.r.Window.Hourly {
			label = state.DateClock(p.At)
		}
		spendRow("", func() { ui.Text(label).Style(s.SingleLine(true)) },
			state.FormatUSD(p.Cost), v.share(p.SpendAmount), state.FormatTokens(float64(p.Tokens)), false)
	}
}

// spendRow is a row of the breakdown. The numbers drop below the name when the
// window is narrow.
func spendRow(number string, name func(), cost, share, tokens string, head bool) {
	muted := s.TextColor(s.Palette.TextMuted)
	ui.Row().Style(s.Wrap(true), s.GapX(8), s.GapY(6), s.Padding(10, 0), s.Align(s.Center), s.BorderColor(s.Palette.Border), s.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.Row().Style(s.Grow(1), s.Basis(150), s.MinWidth(0), s.Gap(8), s.Align(s.Center)).Children(func() {
			if number != "" {
				ui.Text(number).Style(s.Width(16), s.Shrink(0), s.FontSize(12), muted)
			}
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(name)
		})
		ui.Row().Style(s.Gap(6)).Children(func() {
			cell := func(text string, w float32, look ...s.Attr) {
				size := float32(13)
				if head {
					size, look = 12, []s.Attr{muted}
				}
				ui.Text(text).Style(s.Width(w), s.Shrink(0), s.TextAlign(s.End), s.NoWrap(true), s.FontSize(size), s.Of(look...))
			}
			cell(cost, 74)
			cell(share, 50, muted)
			cell(tokens, 50, muted)
		})
	})
}
