package state

import (
	"cmp"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"
)

// UsageLimits is what a provider's account has left of its subscription
// (packages/contracts/src/providerUsageLimits.ts ServerProviderUsageLimits).
type UsageLimits struct {
	CheckedAt             string        `json:"checkedAt"`
	Windows               []UsageWindow `json:"windows"`
	CredentialFingerprint string        `json:"credentialFingerprint"`
	ResetCredits          *struct {
		AvailableCount int `json:"availableCount"`
	} `json:"resetCredits"`
	ExternalUsage *struct {
		Label string `json:"label"`
		URL   string `json:"url"`
	} `json:"externalUsage"`
	Unavailable *struct {
		Reason  string `json:"reason"` // unsupported or probeFailed
		Message string `json:"message"`
	} `json:"unavailable"`
}

// UsageWindow is one allowance that refills on a clock, such as a session or a week.
type UsageWindow struct {
	ID                 string  `json:"id"`
	Kind               string  `json:"kind"` // session, weekly, monthly or other
	Label              string  `json:"label"`
	UsedPercent        float64 `json:"usedPercent"`
	ResetsAt           string  `json:"resetsAt"`
	WindowDurationMins float64 `json:"windowDurationMins"`

	// The models it applies to; all of the account's when empty.
	ModelIDs    []string `json:"modelIds"`
	ProviderIDs []string `json:"providerIds"`
}

// ReportsLimits reports a provider the usage page has something to say about.
// A bare "unsupported" only means the account has no limits.
func (p Provider) ReportsLimits() bool {
	l := p.UsageLimits
	if !p.Enabled || !p.Installed || p.Availability == "unavailable" || l == nil {
		return false
	}
	return l.Unavailable == nil || l.Unavailable.Reason != "unsupported" || l.Unavailable.Message != "" || l.ExternalUsage != nil
}

// AccountKey names the subscription behind a provider, so two servers signed in
// to one account count once. It is "" when the server cannot tell.
func (p Provider) AccountKey() string {
	id := strings.ToLower(strings.TrimSpace(p.Auth.Email))
	if id == "" && p.UsageLimits != nil {
		id = p.UsageLimits.CredentialFingerprint
	}
	if id == "" {
		return ""
	}
	return p.Driver + "|" + id + "|" + p.Auth.WorkspaceID
}

var (
	notInToken        = regexp.MustCompile(`[^a-z0-9]+`)
	cursorAutoModel   = regexp.MustCompile(`^(auto|default|grok|composer)`)
	antigravityModel  = regexp.MustCompile(`^(gemini|claude|gpt)-`)
	antigravityWindow = regexp.MustCompile(`^(gemini|claude|gpt|3p)-`)
)

// limits reports a window that spending on the model counts against. It
// follows exhaustedUsageWindow in packages/shared/src/usageLimits.ts and
// windowLimitsModel in apps/server/src/provider/claudeUsageLimits.ts.
func (w UsageWindow) limits(driver, model string, all []UsageWindow) bool {
	routed, _, _ := strings.Cut(model, "/")
	if len(w.ModelIDs) > 0 && !slices.Contains(w.ModelIDs, model) || len(w.ProviderIDs) > 0 && !slices.Contains(w.ProviderIDs, routed) {
		return false
	}
	switch driver {
	case "claudeAgent": // seven_day_opus counts Opus alone
		scope, scoped := strings.CutPrefix(w.ID, "seven_day_")
		return !scoped || strings.Contains(notInToken.ReplaceAllString(strings.ToLower(model), "_"), scope)
	case "codex": // the credit cap matters only to plans without windows
		return w.ID != "individual" || !slices.ContainsFunc(all, func(o UsageWindow) bool { return o.ID == "primary" || o.ID == "secondary" })
	case "opencode":
		return !strings.HasPrefix(w.ID, "go_") || strings.HasPrefix(model, "opencode-go/")
	case "antigravity":
		family, pool := antigravityModel.FindStringSubmatch(model), antigravityWindow.FindStringSubmatch(w.ID)
		return family == nil || pool == nil || pool[1] == family[1] || pool[1] == "3p" && family[1] != "gemini"
	case "cursor":
		return w.ID == "apiPercentUsed" || w.ID == "autoPercentUsed" && cursorAutoModel.MatchString(model)
	}
	return true
}

// TightestWindow is the allowance that will stop the model first. One that has
// refilled since the server looked does not count.
func (p Provider) TightestWindow(model string, now time.Time) (UsageWindow, bool) {
	var out UsageWindow
	found := false
	if p.UsageLimits == nil || p.UsageLimits.Unavailable != nil {
		return out, false
	}
	for _, w := range p.UsageLimits.Windows {
		if !p.counts(w, model, now) {
			continue
		}
		// Cursor's auto models go on with either pool, so the fuller one counts.
		fuller := w.UsedPercent > out.UsedPercent
		if p.Driver == "cursor" {
			fuller = w.UsedPercent < out.UsedPercent
		}
		if !found || fuller {
			out, found = w, true
		}
	}
	return out, found
}

// ModelWindows are the allowances spending on the model counts against, but for
// those that have refilled since the server looked.
func (p Provider) ModelWindows(model string, now time.Time) []UsageWindow {
	if p.UsageLimits == nil || p.UsageLimits.Unavailable != nil {
		return nil
	}
	return slices.DeleteFunc(p.UsageLimits.DisplayWindows(p.Driver, now), func(w UsageWindow) bool { return !p.counts(w, model, now) })
}

func (p Provider) counts(w UsageWindow, model string, now time.Time) bool {
	at, ok := w.resetTime()
	return (!ok || at.After(now)) && w.limits(p.Driver, model, p.UsageLimits.Windows)
}

// Notice says why there are no windows to show, or "".
func (l *UsageLimits) Notice() string {
	switch {
	case l.Unavailable != nil && l.Unavailable.Message != "":
		return l.Unavailable.Message
	case l.Unavailable != nil && l.Unavailable.Reason == "unsupported":
		return "This account has no subscription limits."
	case l.Unavailable != nil:
		return "Could not read limits."
	case len(l.Windows) == 0:
		return "No limits reported."
	}
	return ""
}

// Credits is how many banked resets the account holds.
func (l *UsageLimits) Credits() int {
	if l.ResetCredits == nil {
		return 0
	}
	return l.ResetCredits.AvailableCount
}

// DisplayWindows orders the driver's windows for reading and closes a session
// that a spent week blocks, as packages/shared/src/usageLimits.ts does.
func (l *UsageLimits) DisplayWindows(driver string, now time.Time) []UsageWindow {
	windows := slices.Clone(l.Windows)
	if i := slices.IndexFunc(l.Windows, func(w UsageWindow) bool {
		// One past its reset no longer blocks anything.
		if at, ok := w.resetTime(); w.UsedPercent < 100 || ok && !at.After(now) {
			return false
		}
		return driver == "claudeAgent" && w.ID == "seven_day" || driver == "codex" && w.Kind == "weekly"
	}); i >= 0 {
		for j := range windows {
			if windows[j].Kind == "session" {
				windows[j] = blockedSession(windows[j], l.Windows[i], now)
			}
		}
	}
	kinds := []string{"session", "weekly", "monthly", "other"}
	slices.SortStableFunc(windows, func(x, y UsageWindow) int {
		if driver == "antigravity" { // keep each model family's windows together, its own first
			fx, fy := antigravityFamily(x.ID), antigravityFamily(y.ID)
			if fx != fy {
				if fx == "gemini" {
					return -1
				}
				if fy == "gemini" {
					return 1
				}
				return strings.Compare(fx, fy)
			}
		}
		return cmp.Compare(slices.Index(kinds, x.Kind), slices.Index(kinds, y.Kind))
	})
	return windows
}

// blockedSession has nothing left until both clocks allow it. It keeps no
// duration: the block is not session spending, so it has no pace.
func blockedSession(session, week UsageWindow, now time.Time) UsageWindow {
	s, okS := session.resetTime()
	w, okW := week.resetTime()
	reset := ""
	if okS && okW && s.After(now) && w.After(now) {
		reset = week.ResetsAt
		if s.After(w) && session.UsedPercent >= 100 {
			reset = session.ResetsAt
		}
	}
	session.UsedPercent, session.ResetsAt, session.WindowDurationMins = 100, reset, 0
	return session
}

func antigravityFamily(id string) string {
	for _, suffix := range []string{"-5h", "-weekly", "-quota"} {
		id = strings.TrimSuffix(id, suffix)
	}
	return id
}

func (w UsageWindow) resetTime() (time.Time, bool) {
	at, err := time.Parse(time.RFC3339, w.ResetsAt)
	return at, err == nil
}

// Remaining is the whole percentage left.
func (w UsageWindow) Remaining() int {
	return int(math.Round(100 - min(max(w.UsedPercent, 0), 100)))
}

// TimeLeft is the percentage of the window still to come, which is also what
// even spending would have left. ok is false for a window without a clock.
func (w UsageWindow) TimeLeft(now time.Time) (percent float64, ok bool) {
	at, ok := w.resetTime()
	if !ok || w.WindowDurationMins <= 0 {
		return 0, false
	}
	return min(max(at.Sub(now).Minutes()/w.WindowDurationMins*100, 0), 100), true
}

// Pace compares spending with the clock: "ahead", "on" or "under", "" without one.
func (w UsageWindow) Pace(now time.Time) string {
	left, ok := w.TimeLeft(now)
	if !ok {
		return ""
	}
	switch gap := w.UsedPercent - (100 - left); {
	case gap > 5:
		return "ahead"
	case gap < -5:
		return "under"
	}
	return "on"
}

// ResetsIn is the compact time until the window refills, "" when unknown.
func (w UsageWindow) ResetsIn(now time.Time) string {
	at, ok := w.resetTime()
	if !ok {
		return ""
	}
	d := at.Sub(now)
	days, hours, minutes := int(d.Hours())/24, int(d.Hours())%24, int(d.Minutes())%60
	switch {
	case d < time.Minute:
		return "now"
	case days > 0:
		return fmt.Sprintf("%dd %dh", days, hours)
	case hours > 0:
		return fmt.Sprintf("%dh %dm", hours, minutes)
	}
	return fmt.Sprintf("%dm", minutes)
}
