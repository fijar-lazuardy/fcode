package state

import (
	"math"
	"slices"
	"strings"
)

// Pinned threads are ordered by keys: strings of a-z that sort as strings, so a
// thread moves by taking a key between those of its neighbours. Every client
// makes them alike: this is packages/shared/src/pinOrderKey.ts, and PlanPinMove
// is planPinnedReorder in packages/client-runtime/src/state/threadSort.ts.

const pinDigits = "abcdefghijklmnopqrstuvwxyz"

// leadingTier starts keys that sort before every plain one.
const leadingTier = "0"

func validPinKey(key string) bool {
	key = strings.TrimPrefix(key, leadingTier)
	// Nothing fits right before a key that ends in the lowest digit.
	return key != "" && strings.Trim(key, pinDigits) == "" && !strings.HasSuffix(key, "a")
}

// pinMidpoint is halfway between two keys read as fractions, with "" for an
// open end. It requires a < b.
func pinMidpoint(a, b string) string {
	if b != "" {
		n := 0
		for n < len(b) && (n < len(a) && a[n] == b[n] || n >= len(a) && b[n] == pinDigits[0]) {
			n++
		}
		if n > 0 {
			return b[:n] + pinMidpoint(a[min(n, len(a)):], b[n:])
		}
	}
	low, high := 0, len(pinDigits)
	if a != "" {
		low = strings.IndexByte(pinDigits, a[0])
	}
	if b != "" {
		high = strings.IndexByte(pinDigits, b[0])
	}
	if high-low > 1 {
		return pinDigits[(low+high+1)/2:][:1]
	}
	if len(b) > 1 {
		return b[:1]
	}
	return pinDigits[low:][:1] + pinMidpoint(a[min(1, len(a)):], "")
}

// PinKeyBetween is a key that sorts between two others, "" being the top or the
// bottom. It is "" when the keys are broken or out of order.
func PinKeyBetween(before, after string) string {
	if before != "" && !validPinKey(before) || after != "" && (!validPinKey(after) || before >= after) {
		return ""
	}
	if strings.HasPrefix(before, leadingTier) || strings.HasPrefix(after, leadingTier) {
		if !strings.HasPrefix(after, leadingTier) {
			after = ""
		}
		return leadingTier + pinMidpoint(strings.TrimPrefix(before, leadingTier), strings.TrimPrefix(after, leadingTier))
	}
	return pinMidpoint(before, after)
}

// spreadPinKeys makes count keys with room between them.
func spreadPinKeys(count int) []string {
	base := len(pinDigits)
	width, space := 2, base*base
	for space <= (count+1)*2 {
		width++
		space *= base
	}
	step := float64(space) / float64(count+1)
	keys := make([]string, count)
	for i := range keys {
		value := int(math.Floor(step*float64(i+1) + 0.5))
		if value%base == 0 {
			value++
		}
		key := make([]byte, width)
		for d := width - 1; d >= 0; d-- {
			key[d] = pinDigits[value%base]
			value /= base
		}
		keys[i] = string(key)
	}
	return keys
}

// PlanPinMove gives the keys to write, by place in keys, so that the threads
// stand as keys lists them after the one at moved was put there. A thread
// without a key has "". That is one key where the neighbours leave room, and
// new keys for all otherwise. Reserved keys belong to pinned threads that are
// out of view and are not taken.
func PlanPinMove(keys []string, moved int, reserved []string) map[int]string {
	before, after := "", ""
	room := true
	if moved > 0 {
		before = keys[moved-1]
		room = before != ""
	}
	if moved < len(keys)-1 {
		after = keys[moved+1]
		room = room && after != ""
	}
	if room {
		key := PinKeyBetween(before, after)
		for key != "" && slices.Contains(reserved, key) {
			key = PinKeyBetween(key, after)
		}
		if key != "" {
			return map[int]string{moved: key}
		}
	}
	spread := slices.DeleteFunc(spreadPinKeys(len(keys)+len(reserved)), func(k string) bool { return slices.Contains(reserved, k) })
	out := map[int]string{}
	for i, key := range keys {
		if key != spread[i] {
			out[i] = spread[i]
		}
	}
	return out
}
