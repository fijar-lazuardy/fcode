package app

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"

	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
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

// Choices of the breakdown's switch.
const (
	breakModel = iota
	breakProject
	breakThread
	breakTime // by hour or day
)

// spendTopRows is how many threads or projects show before "Show all".
const spendTopRows = 10

const partialTip = "At least this much. Some of this usage has no known price."

// spendRead is the usage of one server over one window.
type spendRead struct {
	summary *state.SpendSummary // the last good one, nil before it
	window  state.SpendWindow   // of summary
	at      time.Time           // when the last read ended
	loading bool
	err     string
	titled  *state.SpendSummary // whose missing titles were asked for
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
			payload["threadBreakdown"] = true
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
		reads = append(reads, state.SpendRead{Env: e.ID(), Server: e.Label(), Window: r.window, Summary: r.summary, Loading: r.loading})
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

// syncSpendTitles asks, once per thread, for the titles of those with usage
// that the thread list does not hold.
func (a *App) syncSpendTitles() {
	if a.page != pageUsage || !a.usage.spending() {
		return
	}
	for _, e := range a.envs {
		r := a.usage.read(e)
		if r == nil || r.summary == nil || r.titled == r.summary {
			continue
		}
		e.lock()
		loaded := e.shell.HasSnapshot
		var ask []string
		titles := a.usage.titles[e.ID()]
		for _, t := range r.summary.Threads {
			if _, asked := titles[t.ThreadID]; t.ThreadID == "" || t.Deleted || asked || slices.Contains(ask, t.ThreadID) {
				continue
			}
			if _, held := e.summary(t.ThreadID); !held {
				ask = append(ask, t.ThreadID)
			}
		}
		e.unlock()
		if !loaded {
			continue
		}
		r.titled = r.summary
		if len(ask) > 0 {
			a.loadSpendTitles(e, ask)
		}
	}
}

func (a *App) loadSpendTitles(e *Env, ids []string) {
	if a.usage.titles[e.ID()] == nil {
		a.usage.titles[e.ID()] = map[string]string{}
	}
	titles := a.usage.titles[e.ID()]
	for _, id := range ids {
		titles[id] = ""
	}
	later(a, func(ctx context.Context) (out map[string]string, err error) {
		raw, err := e.backend.Call(ctx, "orchestration.getThreadTitles", map[string]any{"threadIds": ids})
		if err != nil {
			return nil, err
		}
		return out, json.Unmarshal(raw, &out)
	}, func(out map[string]string, err error) {
		if err != nil {
			for _, id := range ids { // the next summary asks again
				delete(titles, id)
			}
			return
		}
		maps.Copy(titles, out)
	})
}

// openSpendThread opens a thread of the breakdown. The thread list leaves
// archived threads out until they are asked for, so one it lacks is fetched.
func (a *App) openSpendThread(envID, threadID string) {
	e := a.env(envID)
	if e == nil {
		a.openThreadTarget(envID, threadID)
		return
	}
	e.lock()
	_, held := e.summary(threadID)
	loaded := e.shell.HasSnapshot
	e.unlock()
	if held || !loaded {
		a.openThreadTarget(envID, threadID)
		return
	}
	later(a, func(ctx context.Context) ([]state.ThreadSummary, error) {
		raw, err := e.backend.Call(ctx, "orchestration.getArchivedShellSnapshot", map[string]any{})
		if err != nil {
			return nil, err
		}
		var res struct {
			Threads []state.ThreadSummary `json:"threads"`
		}
		err = json.Unmarshal(raw, &res)
		return res.Threads, err
	}, func(archived []state.ThreadSummary, err error) {
		if a.page != pageUsage {
			return // the user went elsewhere meanwhile
		}
		if err != nil {
			a.fail("Thread not opened: " + friendly(err))
			return
		}
		if i := slices.IndexFunc(archived, func(t state.ThreadSummary) bool { return t.ID == threadID }); i >= 0 {
			e.lock()
			e.shell.Add(archived[i])
			e.unlock()
		}
		a.openThreadTarget(envID, threadID)
	})
}

// spendData is a report with its threads and projects named.
type spendData struct {
	state.SpendReport
	threads, projects []spendItem
}

// spendItem is a thread or a project as the breakdown shows it.
type spendItem struct {
	key, title, sub string
	env, thread     string // of a row that opens its thread
	amount          state.SpendAmount
}

// spendData names what the report's rows are. Called with every env locked.
func (a *App) spendData(r state.SpendReport) spendData {
	out := spendData{SpendReport: r}
	server := func(label string) string {
		if len(a.envs) > 1 {
			return label
		}
		return ""
	}
	project := func(env, id string) string {
		if id == "" {
			return ""
		}
		if e := a.env(env); e != nil {
			if p, ok := e.project(id); ok {
				return p.Title
			}
		}
		return "Removed project"
	}
	for _, t := range r.Threads {
		item := spendItem{key: fmt.Sprint(t.Env, "|", t.ThreadID, "|", t.ProjectID, t.NotSplit), amount: t.SpendAmount}
		switch {
		case t.NotSplit:
			item.title = "Not split"
		case t.ThreadID == "":
			item.title = "Outside Lokal"
		case t.Deleted:
			item.title = "Deleted thread"
		default:
			item.env, item.thread = t.Env, t.ThreadID
			item.title = a.usage.titles[t.Env][t.ThreadID]
			if e := a.env(t.Env); e != nil {
				if sum, ok := e.summary(t.ThreadID); ok {
					item.title = sum.Title
				}
			}
			item.title = firstNonEmpty(item.title, "Untitled thread")
		}
		item.sub = strings.Trim(project(t.Env, t.ProjectID)+" · "+server(t.Server), " ·")
		out.threads = append(out.threads, item)
	}
	for _, p := range r.Projects {
		item := spendItem{key: fmt.Sprint(p.Env, "|", p.ProjectID, p.Outside, p.NotSplit), sub: server(p.Server), amount: p.SpendAmount}
		switch {
		case p.NotSplit:
			item.title = "Not split"
		case p.Outside:
			item.title = "Outside Lokal"
		default:
			item.title = firstNonEmpty(project(p.Env, p.ProjectID), "Removed project")
		}
		out.projects = append(out.projects, item)
	}
	return out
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
	report := ui.NewMemoFunc(live(a, func() spendData { return a.spendData(a.spendReport(a.usage.provider.Get())) }),
		func(x, y spendData) bool { return reflect.DeepEqual(x, y) })
	muted := s.TextColor(s.Palette.TextMuted)

	ui.Show(func() bool { return status.Get().errors != "" }, func() {
		ui.Text(func() string { return status.Get().errors }).Style(textSmall, s.TextColor(s.Palette.Danger), s.Margin(16, 0, 0, 0))
	})
	ui.Show(func() bool { return !status.Get().answered }, func() {
		ui.Show(func() bool { return status.Get().loading }, func() {
			ui.Text("Reading your providers' history. The first time can take a while.").Style(textBody, muted, s.Margin(24, 0, 0, 0))
		})
	}, func() {
		ui.Dynamic(func() {
			d := report.Get()
			r := d.SpendReport
			for _, note := range r.Notes {
				ui.Text(note).Style(muted, textSmall, s.Margin(16, 0, 0, 0))
			}
			v := spendView{a: a, r: r, data: d, metric: metric}
			if r.Tokens == 0 && r.Cost == 0 {
				v.emptyChart()
				return
			}
			v.chartCard()
			v.providers()
			v.totals()
			v.split()
			v.breakdown(a.usage.breakdown)
		})
	})
}

// spendView is a report as shown by cost or by tokens.
type spendView struct {
	a      *App
	r      state.SpendReport
	data   spendData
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

// text is an amount as the view's metric has it. Every cost on the page goes
// through it, so that none without a price reads as $0.00.
func (v spendView) text(x state.SpendAmount) string {
	if v.metric == usageCost {
		return x.CostText()
	}
	return state.FormatTokens(float64(x.Tokens))
}

// has reports an amount worth naming in the view.
func (v spendView) has(x state.SpendAmount) bool {
	return v.of(x) > 0 || v.metric == usageCost && x.Unpriced > 0
}

func (v spendView) share(x state.SpendAmount) string {
	if v.metric == usageCost && x.NoPrice() {
		return "—"
	}
	return state.FormatShare(v.of(x), v.of(v.r.SpendAmount))
}

// cost is a text with a cost, which says on hover why it is only a minimum.
func cost(text string, x state.SpendAmount) ui.Element {
	e := ui.Text(text)
	if x.Partial() {
		e.Tooltip(partialTip)
	}
	return e
}

func sessionCount(n int) string { return fmt.Sprintf("%d session%s", n, plural(n)) }

func (v spendView) windowSwitch() {
	joined("Time", v.a.usage.window, "24 hours", "7 days", "30 days").OnChange(v.a.do(v.a.showUsage))
}

// spendSeries assigns stacked-bar theme colours (accent, text-muted, text-faint)
// to providers that have measurable usage in the current view. Providers with
// no price on the Cost view get no bar and no legend square.
func (v spendView) series() (order []string, colors map[string]func() s.Color) {
	ranked := slices.Clone(v.r.Providers)
	slices.SortStableFunc(ranked, func(a, b state.SpendRow) int {
		return cmp.Compare(v.of(b.SpendAmount), v.of(a.SpendAmount))
	})
	colors = map[string]func() s.Color{}
	for _, p := range ranked {
		if v.metric == usageCost && p.NoPrice() {
			continue
		}
		if v.of(p.SpendAmount) <= 0 {
			continue
		}
		idx := len(order)
		order = append(order, p.Provider)
		colors[p.Provider] = seriesColor(idx)
	}
	return order, colors
}

func seriesColor(rank int) func() s.Color {
	switch rank {
	case 0:
		return func() s.Color { return s.Palette.Accent }
	case 1:
		return func() s.Color { return s.Palette.TextMuted }
	}
	return pal.textFaint
}

func (v spendView) emptyChart() {
	card().Style(s.Margin(24, 0, 0, 0), s.Padding(16), s.Gap(16)).Children(func() {
		ui.Row().Style(s.Wrap(true), s.GapX(16), s.GapY(8), s.Align(s.Center)).Children(func() {
			ui.Text("No usage in this time.").Style(textBody, s.TextColor(s.Palette.TextMuted), s.Grow(1), s.Basis(140), s.MinWidth(0))
			v.windowSwitch()
		})
	})
}

func (v spendView) providers() {
	muted := s.TextColor(s.Palette.TextMuted)
	_, colors := v.series()
	sectionHeading("Providers", nil)
	settingsCard(func() {
		for i, p := range v.r.Providers {
			if i > 0 {
				ui.Box().Style(s.Height(1), s.Background(s.Palette.Border))
			}
			driver, name := spendDriver(p.Provider), spendName(p.Provider)
			value := v.text(p.SpendAmount)
			detail := sessionCount(p.Sessions) + " · " + v.share(p.SpendAmount) + " of cost · " + state.FormatTokens(float64(p.Tokens)) + " tokens"
			if v.metric == usageCost && p.NoPrice() {
				detail = sessionCount(p.Sessions) + " · " + state.FormatTokens(float64(p.Tokens)) + " tokens"
			}
			if v.metric == usageTokens {
				detail = sessionCount(p.Sessions) + " · " + v.share(p.SpendAmount) + " of tokens · " + p.CostText()
			}
			color, hasBar := colors[p.Provider]
			ui.Row().Style(s.Wrap(true), s.GapX(12), s.GapY(4), s.Padding(12, 0), s.Align(s.Center)).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					if hasBar {
						ui.Box().Style(s.Width(8), s.Height(8), s.Background(color))
					} else {
						ui.Box().Style(s.Width(8), s.Height(8))
					}
					providerIcon(driver, name, 16)
				})
				ui.Column().Style(s.Grow(1), s.Basis(140), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Text(name).Style(textBody, semibold, s.SingleLine(true))
					if v.metric == usageTokens {
						cost(detail, p.SpendAmount).Style(textSmall, muted)
					} else {
						ui.Text(detail).Style(textSmall, muted)
					}
				})
				valColor := s.TextColor(s.Palette.Text)
				if v.metric == usageCost && p.NoPrice() {
					valColor = muted
				}
				if v.metric == usageCost {
					cost(value, p.SpendAmount).Style(textBody, semibold, valColor, s.NoWrap(true))
				} else {
					ui.Text(value).Style(textBody, semibold, valColor, s.NoWrap(true))
				}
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

func (v spendView) chartTopLabel(hi float64) string {
	if v.metric == usageCost && hi < 0.1 {
		return fmt.Sprintf("$%.4g", hi)
	}
	if v.metric == usageCost && hi >= 1 && hi == float64(int(hi)) {
		return fmt.Sprintf("$%d", int(hi))
	}
	return v.format(hi)
}

func (v spendView) chartCard() {
	muted := s.TextColor(s.Palette.TextMuted)
	faint := s.TextColor(pal.textFaint)
	per, what := "Daily ", "cost"
	if v.r.Window.Hourly {
		per = "Hourly "
	}
	if v.metric == usageTokens {
		what = "processed tokens"
	}
	points := v.r.Points
	order, colors := v.series()
	xs := make([]float32, len(points))
	hi := 0.0
	for i, p := range points {
		xs[i] = (float32(i) + 0.5) / float32(len(points))
		sum := 0.0
		for _, prov := range order {
			sum += v.of(p.By[prov])
		}
		hi = max(hi, sum)
	}
	if hi <= 0 {
		hi = 1
	}
	y := chart.NewLinear(0, hi).Nice(2)
	top := y.Hi
	if top <= 0 {
		top = hi
	}
	last := len(points) - 1
	timeIndices := []int{0}
	if len(points) > 4 {
		timeIndices = []int{0, len(points) / 4, len(points) / 2, (3 * len(points)) / 4, last}
	} else if last > 0 {
		timeIndices = []int{0, last}
	}
	describe := func(i int) string {
		parts := []string{v.pointLabel(points[i].At) + ": " + v.text(points[i].SpendAmount)}
		for _, prov := range order {
			if by := points[i].By[prov]; v.has(by) {
				parts = append(parts, spendName(prov)+" "+v.text(by))
			}
		}
		return strings.Join(parts, ", ")
	}

	card().Style(s.Margin(24, 0, 0, 0), s.Padding(16), s.Gap(16)).Children(func() {
		ui.Row().Style(s.Wrap(true), s.GapX(16), s.GapY(8), s.Align(s.Start)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Basis(160), s.MinWidth(0), s.Gap(4)).Children(func() {
				head := ui.Text(v.text(v.r.SpendAmount)).Style(textBig, semibold)
				if v.metric == usageCost && v.r.Partial() {
					head.Tooltip(partialTip)
				}
				sub := sessionCount(v.r.Sessions)
				if v.metric == usageCost && !v.r.NoPrice() {
					sub += " · API estimate"
				}
				ui.Text(sub).Style(textSmall, muted)
			})
			v.windowSwitch()
		})
		if v.metric == usageCost && v.r.NoPrice() {
			ui.Text(per+what).Style(textSmall, faint)
			// An axis of prices would be made up.
			ui.Text("No price is known for this usage, so there is no cost to chart. Tokens shows it.").Style(textBody, muted)
			return
		}
		ui.Column().Style(s.Gap(4)).Children(func() {
			ui.Row().Style(s.Align(s.Center)).Children(func() {
				ui.Text(per+what).Style(textSmall, faint, s.Grow(1), s.MinWidth(0), s.SingleLine(true))
				ui.Text(v.chartTopLabel(top)).Style(textSmall, faint, s.NoWrap(true))
			})
			selected := ui.NewSignal(-1)
			ui.Box().Style(s.Height(200), s.Position(s.Relative), s.BorderWidth(1, 0, 1, 0), s.BorderColor(s.Palette.Border)).Children(func() {
				area := ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill))
				area.Draw(func(p *ui.Painter, r ui.Rect) {
					if len(points) == 0 {
						return
					}
					t := p.Theme()
					slotW := r.W / float32(len(points))
					barW := min(max(slotW*0.62, 2), 28)
					sel := selected.Peek()
					for i, pt := range points {
						cx := r.X + (float32(i)+0.5)*slotW
						if i == sel {
							p.Fill(ui.Rect{X: cx - slotW/2, Y: r.Y, W: slotW, H: r.H}, t.Resolve(t.SurfaceHover), 0)
						}
						yBottom := r.Y + r.H
						for _, prov := range order {
							val := v.of(pt.By[prov])
							if val <= 0 {
								continue
							}
							h := float32(val/top) * r.H
							if h < 1 {
								h = 1
							}
							if yBottom-h < r.Y {
								h = yBottom - r.Y
							}
							col := t.Resolve(colors[prov]())
							p.Fill(ui.Rect{X: cx - barW/2, Y: yBottom - h, W: barW, H: h}, col, 0)
							yBottom -= h
						}
					}
				})
				ui.Effect(func() { selected.Get(); area.Repaint() })
				chart.Select(area, chart.Selection{Index: selected, Xs: func() []float32 { return xs }, Label: per + what, Describe: describe})
				ui.DynamicOn(selected.Get, func(i int) {
					if i < 0 || i > last {
						return
					}
					side := s.Start
					if i > last/2 {
						side = s.End
					}
					chart.Anchor(xs[i], 1, side, s.Start, func() { v.pointCard(points[i], order, colors) })
				})
			})
			ui.Row().Style(s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
				for _, idx := range timeIndices {
					ui.Text(v.pointLabel(points[idx].At)).Style(textSmall, faint, s.NoWrap(true))
				}
			})
		})
	})
}

// pointCard is what the chart says about the hour or day under the pointer.
func (v spendView) pointCard(p state.SpendPoint, order []string, colors map[string]func() s.Color) {
	popupCard().Style(s.Margin(0, 8), s.Padding(8, 12), s.Gap(4)).Children(func() {
		row := func(name, value string, dot func()) {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				dot()
				ui.Text(name).Style(textSmall, s.Grow(1), s.NoWrap(true), s.Margin(0, 12, 0, 0))
				ui.Text(value).Style(textSmall, s.NoWrap(true))
			})
		}
		at := p.At.Format("Mon, Jan 2")
		if v.r.Window.Hourly {
			at = state.DateClock(p.At)
		}
		row(at, v.text(p.SpendAmount), func() {})
		for _, prov := range order {
			if by := p.By[prov]; v.has(by) {
				c := colors[prov]
				row(spendName(prov), v.text(by), func() {
					ui.Box().Style(s.Width(8), s.Height(8), s.Background(c))
				})
			}
		}
	})
}

func (v spendView) totals() {
	sectionHeading("Totals", nil)
	card().Style(s.Padding(16)).Children(func() {
		ui.Row().Style(s.Wrap(true), s.GapX(24), s.GapY(12)).Children(func() {
			savings := v.r.SpendAmount
			savings.Cost = v.r.Savings
			for _, t := range []struct {
				label, value string
				priced       state.SpendAmount // of a value in dollars
			}{
				{label: "Processed tokens", value: state.FormatTokens(float64(v.r.Tokens))},
				{label: "Cached input", value: state.FormatTokens(v.r.TokenSplit.CacheRead)},
				{label: "Uncached input", value: state.FormatTokens(v.r.TokenSplit.Input)},
				{label: "Output", value: state.FormatTokens(v.r.TokenSplit.Output)},
				{label: "Cache savings", value: savings.CostText(), priced: savings},
			} {
				ui.Column().Style(s.Basis(100), s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
					cost(t.value, t.priced).Style(textBody, semibold, s.NoWrap(true))
					ui.Text(t.label).Style(textSmall, s.TextColor(s.Palette.TextMuted))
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
		{"Input", by.Input, s.Palette.Text.Alpha(0.7)},
		{"Cache read", by.CacheRead, s.Palette.Text.Alpha(0.45)},
		{"Cache write", by.CacheWrite, s.Palette.Text.Alpha(0.55)},
		{"Output", by.Output, s.Palette.Text.Alpha(1)},
		{"Other", by.Other, s.Palette.Text.Alpha(0.35)},
	}
	parts = slices.DeleteFunc(parts, func(p part) bool { return p.value <= 0 })
	if len(parts) == 0 {
		return
	}
	total := 0.0
	for _, p := range parts {
		total += p.value
	}
	sectionHeading(title, nil)
	card().Style(s.Padding(16), s.Gap(12)).Children(func() {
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
		ui.Row().Style(s.Wrap(true), s.GapX(16), s.GapY(8)).Children(func() {
			for _, part := range parts {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Box().Style(s.Width(8), s.Height(8), s.Background(part.color))
					ui.Text(part.label).Style(textSmall, s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
					amount, text := v.r.SpendAmount, v.format(part.value)
					if v.metric == usageCost {
						amount.Cost = part.value
						text = amount.CostText()
					} else {
						amount.Unpriced = 0
					}
					cost(text, amount).Style(textSmall, s.NoWrap(true))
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
	sectionHeading("Breakdown", func() {
		joined("Breakdown by", selected, "Model", "Project", "Thread", unit).Style(s.MinWidth(0), s.MaxWidth(s.Percent(100)))
	})
	settingsCard(func() {
		ui.DynamicOn(selected.Get, func(by int) {
			switch by {
			case breakModel:
				v.modelRows()
			case breakProject:
				v.itemRows("Project", v.data.projects)
			case breakThread:
				v.itemRows("Thread", v.data.threads)
			default:
				v.pointRows(unit)
			}
		})
	})
}

// itemRows lists projects or threads, the top ones until all are asked for.
func (v spendView) itemRows(kind string, items []spendItem) {
	muted := s.TextColor(s.Palette.TextMuted)
	if len(v.r.NotSplit) > 0 {
		ui.Text("Usage from "+strings.Join(v.r.NotSplit, " and ")+" is not split by thread.").Style(textSmall, muted, s.Padding(8, 0))
	}
	if v.metric == usageTokens {
		items = slices.Clone(items)
		slices.SortStableFunc(items, func(x, y spendItem) int { return cmp.Compare(y.amount.Tokens, x.amount.Tokens) })
	}
	spendRow("#", func() { ui.Text(kind).Style(textSmall, muted) }, spendCells{head: true})
	top := 0.0
	if len(items) > 0 {
		top = v.of(items[0].amount)
	}
	ui.DynamicOn(v.a.usage.all.Get, func(all bool) {
		shown, hidden := items, []spendItem(nil)
		if !all && len(items) > spendTopRows+1 { // a single hidden row would save nothing
			shown, hidden = items[:spendTopRows], items[spendTopRows:]
		}
		for i, item := range shown {
			var open func()
			if item.thread != "" {
				open = v.a.do(func() { v.a.openSpendThread(item.env, item.thread) })
			}
			spendRow(fmt.Sprint(i+1), func() {
				ui.Column().Style(s.Gap(4)).Children(func() {
					ui.Text(item.title).Style(textControl, s.SingleLine(true), s.MinWidth(0)).Tooltip(item.title)
					if item.sub != "" {
						ui.Text(item.sub).Style(s.SingleLine(true), s.MinWidth(0), textSmall, muted)
					}
					v.bar(item.amount, top, s.Palette.Accent)
				})
			}, v.cells(item.amount), spendOpen{open, "Open thread " + item.title})
		}
		if len(hidden) > 0 {
			var rest state.SpendAmount
			for _, item := range hidden {
				rest.Add(item.amount)
			}
			spendRow(" ", func() {
				ui.Text(fmt.Sprintf("%d more %ss", len(hidden), strings.ToLower(kind))).Style(textControl, muted)
			}, v.cells(rest))
		}
		if len(items) > spendTopRows+1 {
			label := fmt.Sprintf("Show all %d %ss", len(items), strings.ToLower(kind))
			if all {
				label = "Show fewer"
			}
			ui.Row().Style(s.Padding(8, 0)).Children(func() {
				linkButton(label).
					Children(func() { ui.Text(label).Style(textSmall, s.TextColor(s.Palette.Accent)) }).
					OnClick(v.a.do(func() { v.a.usage.all.Set(!all) }))
			})
		}
	})
}

// bar shows an amount beside the largest one of its list.
func (v spendView) bar(x state.SpendAmount, top float64, color s.Color) {
	if w := v.of(x); w > 0 && top > 0 {
		// Parts of at most 192, not a fixed width, which a narrow window could not hold.
		ui.Row().Style(s.MaxWidth(192), s.MinWidth(0)).Children(func() {
			ui.Box().Style(s.Width(s.Percent(float32(w/top)*100)), s.MinWidth(2), s.Height(4), s.Radius(4), s.Background(color))
		})
	}
}

func (v spendView) modelRows() {
	models := v.r.Models
	if v.metric == usageTokens {
		models = slices.Clone(models)
		slices.SortStableFunc(models, func(a, b state.SpendRow) int { return int(min(max(b.Tokens-a.Tokens, -1), 1)) })
	}
	spendRow("#", func() { ui.Text("Model").Style(textSmall, s.TextColor(s.Palette.TextMuted)) }, spendCells{head: true})
	top := v.of(models[0].SpendAmount)
	for i, m := range models {
		driver := spendDriver(m.Provider)
		spendRow(fmt.Sprint(i+1), func() {
			ui.Column().Style(s.Gap(4)).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					providerIcon(driver, spendName(m.Provider), 16)
					ui.Text(m.Model).Style(textControl, s.SingleLine(true), s.Shrink(1), s.MinWidth(0)).Tooltip(m.Model)
				})
				v.bar(m.SpendAmount, top, s.Palette.Accent)
			})
		}, v.cells(m.SpendAmount))
	}
}

// pointRows lists the hours or days that have usage, newest first.
func (v spendView) pointRows(unit string) {
	spendRow("", func() { ui.Text(unit).Style(textSmall, s.TextColor(s.Palette.TextMuted)) }, spendCells{head: true})
	for _, p := range slices.Backward(v.r.Points) {
		if p.Tokens == 0 && p.Cost == 0 {
			continue
		}
		label := p.At.Format("Mon, Jan 2")
		if v.r.Window.Hourly {
			label = state.DateClock(p.At)
		}
		spendRow("", func() { ui.Text(label).Style(textControl, s.SingleLine(true)) }, v.cells(p.SpendAmount))
	}
}

// spendCells are the numbers of a row of the breakdown, or their headings.
type spendCells struct {
	amount state.SpendAmount
	share  string
	head   bool
}

func (v spendView) cells(x state.SpendAmount) spendCells {
	return spendCells{amount: x, share: v.share(x)}
}

// spendOpen makes a row a button.
type spendOpen struct {
	do    func()
	label string
}

// spendRow is a row of the breakdown. The numbers drop below the name when the
// window is narrow.
func spendRow(number string, name func(), c spendCells, open ...spendOpen) {
	muted := s.TextColor(s.Palette.TextMuted)
	border := s.BorderWidth(0, 0, 1, 0)
	if c.head {
		border = s.BorderWidth(0, 0, 1, 0)
	}
	look := s.Of(s.Wrap(true), s.GapX(8), s.GapY(8), s.Padding(12, 0), s.Align(s.Center), s.Justify(s.Start), s.BorderColor(s.Palette.Border), border)
	if c.head {
		look = s.Of(s.Wrap(true), s.GapX(8), s.GapY(4), s.Padding(8, 0), s.Align(s.Center), s.Justify(s.Start), s.BorderColor(s.Palette.Border), border)
	}
	var row ui.Element
	if len(open) > 0 && open[0].do != nil {
		row = listRow(open[0].label).Style(look, s.Shrink(1), s.MinWidth(0))
		row.OnClick(open[0].do)
	} else {
		row = ui.Row().Style(look)
	}
	row.Children(func() {
		ui.Row().Style(s.Grow(1), s.Basis(150), s.MinWidth(0), s.Gap(8), s.Align(s.Center)).Children(func() {
			if number != "" {
				ui.Text(number).Style(s.Width(scaled(16)), s.Shrink(0), textSmall, s.TextColor(pal.textFaint))
			}
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(name)
		})
		ui.Row().Style(s.Gap(8)).Children(func() {
			cell := func(e ui.Element, w float32, color ...s.Attr) {
				size := textControl
				if c.head {
					size, color = textSmall, []s.Attr{muted}
				}
				e.Style(s.Width(scaled(w)), s.Shrink(0), s.TextAlign(s.End), s.NoWrap(true), size, s.Of(color...))
			}
			amount, share, tokens := c.amount.CostText(), c.share, state.FormatTokens(float64(c.amount.Tokens))
			if c.head {
				amount, share, tokens = "Cost", "Share", "Tokens"
			}
			cell(cost(amount, c.amount), 80)
			cell(ui.Text(share), 50, muted)
			cell(ui.Text(tokens), 46, muted)
		})
	})
}
