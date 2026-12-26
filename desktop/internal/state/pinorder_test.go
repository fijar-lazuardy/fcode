package state

import (
	"slices"
	"strings"
	"testing"
)

// The keys go to every client, so they are the ones pinOrderKey.ts makes.
func TestPinKeysMatchTheOtherClients(t *testing.T) {
	for _, tc := range [][3]string{
		{"", "", "n"}, {"", "n", "h"}, {"n", "", "u"}, {"", "b", "an"}, {"z", "", "zn"}, {"b", "c", "bn"},
		{"b", "bb", "ban"}, {"ay", "b", "az"}, {"0cn", "", "0o"}, {"0cn", "d", "0o"}, {"", "0c", "0b"},
		{"c", "b", ""}, {"c", "c", ""}, {"ba", "", ""}, {"B", "", ""},
	} {
		if got := PinKeyBetween(tc[0], tc[1]); got != tc[2] {
			t.Errorf("between %q and %q: %q, want %q", tc[0], tc[1], got, tc[2])
		}
	}
	if got := strings.Join(spreadPinKeys(3), " "); got != "gn nb tn" {
		t.Errorf("spread %q", got)
	}
}

func TestPinMoveWritesOneKeyWhereItFits(t *testing.T) {
	// A pinned thread out of view already has the key halfway.
	got := PlanPinMove([]string{"f", "z", "t"}, 1, []string{PinKeyBetween("f", "t")})
	if len(got) != 1 || got[1] <= "f" || got[1] >= "t" || got[1] == PinKeyBetween("f", "t") {
		t.Fatalf("writes %v", got)
	}
}

// Threads pinned without a key, or with equal keys, would not move at all.
func TestPinMoveGivesAllANewKeyWhereNoneFits(t *testing.T) {
	for _, keys := range [][]string{{"", "", ""}, {"m", "m", "m"}, {"m", "", ""}} {
		reserved := spreadPinKeys(6)[:3]
		after := slices.Clone(keys)
		for i, key := range PlanPinMove(keys, 1, reserved) {
			after[i] = key
		}
		if !slices.IsSorted(after) || len(slices.Compact(slices.Clone(after))) != 3 || after[0] == "" {
			t.Errorf("%q became %q", keys, after)
		}
		if slices.ContainsFunc(after, func(k string) bool { return slices.Contains(reserved, k) }) {
			t.Errorf("%q became %q, over a key in use", keys, after)
		}
	}
}
