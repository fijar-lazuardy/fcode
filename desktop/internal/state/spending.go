package state

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Contract versions of server.getUsageSummary this client can add up
// (USAGE_MERGE_COMPATIBLE_SINCE and USAGE_CONTRACT_VERSION in packages/contracts/src/usage.ts).
const (
	spendingOldest = 4
	spendingNewest = 6
)

// SpendKinds are the providers that report spending, in the order they are shown.
var SpendKinds = []string{"codex", "claude", "grok", "cursor", "opencode", "antigravity", "pi", "muse"}

// SpendWindow is the time a usage summary covers: 24 rolling hours, or whole days up to today.
type SpendWindow struct {
	Since, Until time.Time
	Hourly       bool
	Days         int
}

func NewSpendWindow(days int, now time.Time) SpendWindow {
	if days == 1 {
		until := now.Truncate(time.Minute)
		return SpendWindow{Since: until.Add(-24 * time.Hour), Until: until, Hourly: true, Days: 1}
	}
	// Noon, so that a day that loses an hour stays the same date.
	today := time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, now.Location())
	return SpendWindow{Since: today.AddDate(0, 0, 1-days), Until: today, Days: days}
}

// Payload is the window as server.getUsageSummary takes it. filter is the
// server's own usageModelFilter setting, which clients pass along.
func (w SpendWindow) Payload(zone string, filter json.RawMessage) map[string]any {
	p := map[string]any{
		"sinceDay": w.Since.Format(time.DateOnly), "untilDay": w.Until.Format(time.DateOnly),
		"timeZone": zone, "resolution": "day",
	}
	if w.Hourly {
		p["resolution"] = "hour"
		p["sinceTime"], p["untilTime"] = w.Since.UTC().Format(time.RFC3339), w.Until.UTC().Format(time.RFC3339)
	}
	if len(filter) > 0 && string(filter) != "null" {
		p["modelFilter"] = filter
	}
	return p
}

func (w SpendWindow) points() []SpendPoint {
	n := w.Days
	if w.Hourly {
		n = 24
	}
	out := make([]SpendPoint, n)
	for i := range out {
		at := w.Since.AddDate(0, 0, i)
		if w.Hourly {
			at = w.Since.Add(time.Duration(i) * time.Hour)
		}
		out[i] = SpendPoint{At: at, By: map[string]SpendAmount{}}
	}
	return out
}

// index is the point a bucket belongs to, or -1.
func (w SpendWindow) index(b spendBucket) int {
	if w.Hourly {
		at, err := time.Parse(time.RFC3339, b.HourStart)
		if err != nil || at.Before(w.Since) || !at.Before(w.Until) {
			return -1
		}
		return int(at.Sub(w.Since) / time.Hour)
	}
	for i := range w.Days {
		if w.Since.AddDate(0, 0, i).Format(time.DateOnly) == b.Day {
			return i
		}
	}
	return -1
}

// SpendSummary is one server's reply to server.getUsageSummary.
type SpendSummary struct {
	ContractVersion float64       `json:"contractVersion"`
	ReadAt          string        `json:"readAt"`
	Buckets         []spendBucket `json:"buckets"`
	Sources         []spendSource `json:"sources"`
}

type spendBucket struct {
	Day        string `json:"day"`
	HourStart  string `json:"hourStart"`
	Provider   string `json:"provider"`
	Model      string `json:"model"`
	SourcePath string `json:"sourcePath"`
	Totals     struct {
		Input      int64 `json:"uncachedInputTokens"`
		CacheRead  int64 `json:"cachedInputTokens"`
		CacheWrite int64 `json:"cacheCreationTokens"`
		Output     int64 `json:"outputTokens"` // includes reasoning
	} `json:"totals"`
	Cost         float64 `json:"costUsd"`
	Savings      float64 `json:"cacheSavingsUsd"`
	CategoryCost struct {
		Input      float64 `json:"input"`
		CacheRead  float64 `json:"cacheRead"`
		CacheWrite float64 `json:"cacheWrite"`
		Output     float64 `json:"output"`
	} `json:"categoryCostUsd"`
	Records  int `json:"records"`
	Unpriced int `json:"unpricedRecords"`
}

// spendSource is a folder of provider history the server read.
type spendSource struct {
	Fingerprint struct {
		HostID           string `json:"hostId"`
		Provider         string `json:"provider"`
		ResolvedHomePath string `json:"resolvedHomePath"`
		VolumeID         string `json:"volumeId"`
		PhysicalSourceID string `json:"physicalSourceId"`
	} `json:"fingerprint"`
	Status     string `json:"status"` // ok, missing, partial or failed
	Sessions   int    `json:"distinctSessions"`
	Message    string `json:"message"`
	Refreshing bool   `json:"refreshing"`
}

// Refreshing reports a summary from an earlier scan, with a newer one on the way.
func (s *SpendSummary) Refreshing() bool {
	return slices.ContainsFunc(s.Sources, func(src spendSource) bool { return src.Refreshing })
}

// SpendRead is a summary with the server and the window it was asked for.
type SpendRead struct {
	Server  string
	Window  SpendWindow
	Summary *SpendSummary
}

type SpendAmount struct {
	Cost   float64
	Tokens int64
}

func (a *SpendAmount) add(cost float64, tokens int64) {
	a.Cost += cost
	a.Tokens += tokens
}

// SpendRow is what one provider, or one of its models, used.
type SpendRow struct {
	SpendAmount
	Provider, Model   string
	Sessions          int // of a provider; models do not count theirs
	records, unpriced int
}

// CostText is the cost in dollars, unless no price is known for any of it.
func (r SpendRow) CostText() string {
	if r.records > 0 && r.unpriced >= r.records {
		return "No price"
	}
	return FormatUSD(r.Cost)
}

// SpendPoint is an hour or a day of the chart.
type SpendPoint struct {
	SpendAmount
	At time.Time
	By map[string]SpendAmount // by provider
}

// SpendSplit is an amount by the type of token. Other is cost the server could not split.
type SpendSplit struct{ Input, CacheRead, CacheWrite, Output, Other float64 }

// SpendReport is the usage of every server together.
type SpendReport struct {
	SpendAmount
	Window     SpendWindow
	Savings    float64 // by reading from the cache
	Sessions   int
	CostSplit  SpendSplit
	TokenSplit SpendSplit
	Providers  []SpendRow // in SpendKinds order
	Models     []SpendRow // most expensive first
	Points     []SpendPoint
	Notes      []string // why numbers may be incomplete
}

// MergeSpending adds up the servers' summaries. keep picks the providers. A
// folder that several servers read counts once, from its best and newest scan,
// as mergeUsage in packages/shared/src/usageMerge.ts does.
func MergeSpending(w SpendWindow, reads []SpendRead, keep func(provider string) bool) SpendReport {
	out := SpendReport{Window: w, Points: w.points()}
	note := func(text string) {
		if text != "" && !slices.Contains(out.Notes, text) {
			out.Notes = append(out.Notes, text)
		}
	}
	reads = slices.DeleteFunc(slices.Clone(reads), func(r SpendRead) bool {
		switch v := r.Summary.ContractVersion; {
		case v < spendingOldest:
			note(r.Server + " is too old to report usage to this app. Update the server.")
		case v > spendingNewest:
			note(r.Server + " is newer than this app. Update the app to see its usage.")
		default:
			return false
		}
		return true
	})
	slices.SortStableFunc(reads, func(a, b SpendRead) int { return cmp.Compare(b.Summary.ReadAt, a.Summary.ReadAt) })

	type sourceRef struct {
		read           int
		provider, path string
	}
	claimed, counted := map[string]bool{}, map[sourceRef]bool{}
	providers, models := map[string]*SpendRow{}, map[[2]string]*SpendRow{}
	provider := func(kind string) *SpendRow {
		if providers[kind] == nil {
			providers[kind] = &SpendRow{Provider: kind}
		}
		return providers[kind]
	}
	for _, status := range []string{"ok", "partial", "failed"} {
		for i, r := range reads {
			for _, src := range r.Summary.Sources {
				f := src.Fingerprint
				if src.Status != status || !keep(f.Provider) {
					continue
				}
				if status != "ok" {
					note(src.Message)
				}
				keys := []string{strings.Join([]string{f.HostID, f.Provider, f.ResolvedHomePath, f.VolumeID}, "\x00")}
				if f.PhysicalSourceID != "" {
					keys = append(keys, f.Provider+"\x00"+f.PhysicalSourceID)
				}
				taken := slices.ContainsFunc(keys, func(k string) bool { return claimed[k] })
				for _, k := range keys {
					claimed[k] = true
				}
				if taken {
					continue
				}
				counted[sourceRef{i, f.Provider, f.ResolvedHomePath}] = true
				counted[sourceRef{i, f.Provider, ""}] = true // buckets of servers that do not name the folder
				if src.Sessions > 0 {
					provider(f.Provider).Sessions += src.Sessions
					out.Sessions += src.Sessions
				}
			}
		}
	}
	for i, r := range reads {
		for _, b := range r.Summary.Buckets {
			if !counted[sourceRef{i, b.Provider, b.SourcePath}] {
				continue
			}
			t, c := b.Totals, b.CategoryCost
			tokens := t.Input + t.CacheRead + t.CacheWrite + t.Output
			out.add(b.Cost, tokens)
			out.Savings += b.Savings
			out.TokenSplit.Input += float64(t.Input)
			out.TokenSplit.CacheRead += float64(t.CacheRead)
			out.TokenSplit.CacheWrite += float64(t.CacheWrite)
			out.TokenSplit.Output += float64(t.Output)
			out.CostSplit.Input += c.Input
			out.CostSplit.CacheRead += c.CacheRead
			out.CostSplit.CacheWrite += c.CacheWrite
			out.CostSplit.Output += c.Output

			row := provider(b.Provider)
			row.add(b.Cost, tokens)
			row.records += b.Records
			row.unpriced += b.Unpriced
			key := [2]string{b.Provider, b.Model}
			m := models[key]
			if m == nil {
				m = &SpendRow{Provider: b.Provider, Model: b.Model}
				models[key] = m
			}
			m.add(b.Cost, tokens)
			m.records += b.Records
			m.unpriced += b.Unpriced

			// Servers asked a minute apart count hours from different minutes, so hours go by the read's own window.
			window := w
			if w.Hourly {
				window = r.Window
			}
			at := window.index(b)
			if at < 0 || at >= len(out.Points) {
				continue
			}
			p := &out.Points[at]
			p.add(b.Cost, tokens)
			by := p.By[b.Provider]
			by.add(b.Cost, tokens)
			p.By[b.Provider] = by
		}
	}
	s := out.CostSplit
	// Less than a cent is rounding, not an amount without a type.
	if other := out.Cost - s.Input - s.CacheRead - s.CacheWrite - s.Output; other >= 0.005 {
		out.CostSplit.Other = other
	}
	for _, kind := range SpendKinds {
		if p := providers[kind]; p != nil && (p.Tokens > 0 || p.Cost > 0) {
			out.Providers = append(out.Providers, *p)
		}
	}
	for _, key := range slices.SortedFunc(maps.Keys(models), func(a, b [2]string) int {
		x, y := models[a], models[b]
		return cmp.Or(cmp.Compare(y.Cost, x.Cost), cmp.Compare(y.Tokens, x.Tokens), cmp.Compare(a[0]+a[1], b[0]+b[1]))
	}) {
		out.Models = append(out.Models, *models[key])
	}
	return out
}

// FormatUSD writes dollars and cents, "$1,234.50".
func FormatUSD(v float64) string {
	text := strconv.FormatFloat(math.Abs(v), 'f', 2, 64)
	for i := len(text) - 6; i > 0; i -= 3 {
		text = text[:i] + "," + text[i:]
	}
	if v <= -0.005 {
		return "-$" + text
	}
	return "$" + text
}

// FormatTokens shortens a count to three digits, "2.10M".
func FormatTokens(v float64) string {
	if v < 999.5 {
		return strconv.FormatFloat(v, 'f', 0, 64)
	}
	unit := -1
	text := ""
	// The unit follows from the rounded number, so 999,999 reads 1M and not 1000K.
	for text == "" || (len(text) >= 4 && !strings.Contains(text, ".") && unit < 3) {
		v /= 1000
		unit++
		digits := 2
		if v >= 100 {
			digits = 0
		} else if v >= 10 {
			digits = 1
		}
		text = strconv.FormatFloat(v, 'f', digits, 64)
	}
	if whole, rest, ok := strings.Cut(text, "."); ok && strings.Trim(rest, "0") == "" {
		text = whole
	}
	return text + "KMBT"[unit:unit+1]
}

// FormatShare writes part of whole as a percentage, "42.6%".
func FormatShare(part, whole float64) string {
	if whole <= 0 {
		return "0.0%"
	}
	if p := part / whole * 100; p <= 0 || p >= 0.1 {
		return fmt.Sprintf("%.1f%%", p)
	}
	return "<0.1%"
}
