package state

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"
)

// TokenUsage is how full a conversation's context is, as its provider reports
// it (OrchestrationV2ProviderTurnTokenUsage in
// packages/contracts/src/orchestrationV2.ts).
type TokenUsage struct {
	UsedTokens           int    `json:"usedTokens"`
	MaxTokens            int    `json:"maxTokens"` // 0 when unknown
	AutoCompactThreshold int    `json:"autoCompactThreshold"`
	UpdatedAt            string `json:"updatedAt"`
}

// ContextUsage is the latest report on the thread's running conversation, as
// packages/client-runtime/src/state/contextWindow.ts derives it. A compaction
// after it says what is left.
func (t *Thread) ContextUsage() (TokenUsage, bool) {
	var out TokenUsage
	var at time.Time
	found := false
	active := t.Info.ActiveProviderThreadID
	for _, turn := range t.ProviderTurns {
		if turn.TokenUsage == nil || active != nil && turn.ProviderThreadID != *active {
			continue
		}
		reported, _ := time.Parse(time.RFC3339, turn.TokenUsage.UpdatedAt)
		if !found || !reported.Before(at) {
			out, at, found = *turn.TokenUsage, reported, true
		}
	}
	for i := len(t.TurnItems) - 1; i >= 0; i-- {
		it := t.TurnItems[i]
		if it.Type != "compaction" || it.Status != "completed" || it.CompletedAt == nil {
			continue
		}
		var c struct {
			After            *int    `json:"afterTokenCount"`
			ProviderThreadID *string `json:"providerThreadId"`
		}
		if json.Unmarshal(it.Raw, &c) != nil || active != nil && c.ProviderThreadID != nil && *c.ProviderThreadID != *active {
			continue
		}
		if done, err := time.Parse(time.RFC3339, *it.CompletedAt); err == nil && done.After(at) {
			if c.After == nil {
				return TokenUsage{}, false // it says nothing about what is left
			}
			out.UsedTokens, out.UpdatedAt, found = *c.After, *it.CompletedAt, true
		}
		break
	}
	return out, found
}

// Percent is how full the context is, -1 when its size is unknown.
func (u TokenUsage) Percent() int {
	if u.MaxTokens <= 0 {
		return -1
	}
	return int(math.Round(min(100, float64(u.UsedTokens)/float64(u.MaxTokens)*100)))
}

// ShortTokens is formatContextWindowTokens in packages/shared.
func ShortTokens(n int) string {
	trim := func(v float64, unit string) string {
		return strings.TrimSuffix(fmt.Sprintf("%.1f", v), ".0") + unit
	}
	switch {
	case n < 1000:
		return fmt.Sprint(n)
	case n < 10_000:
		return trim(float64(n)/1000, "k")
	case n < 999_500:
		return fmt.Sprintf("%.0fk", float64(n)/1000)
	}
	return trim(float64(n)/1_000_000, "m")
}
