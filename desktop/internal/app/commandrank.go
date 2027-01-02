package app

// Fuzzy ranking copied from github.com/egoist/mygo@v1.0.0-beta.19/ui/command/command.go
// so the self-built command box preserves exact result ordering (including the
// leading-space keyword trick in messagesearch.go).
//
// MIT License
// Copyright (c) 2026 MyGo contributors
//
// Permission is hereby granted, free of charge, to any person obtaining a copy
// of this software and associated documentation files (the "Software"), to deal
// in the Software without restriction, including without limitation the rights
// to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
// copies of the Software, and to permit persons to whom the Software is
// furnished to do so, subject to the following conditions:
//
// The above copyright notice and this permission notice shall be included in all
// copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
// FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
// AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
// LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
// OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
// SOFTWARE.

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui/command"
)

type rankMatch struct{ index, score int }

// rankCommandItems returns the indices of items matching query, ordered by
// descending score while keeping ties in input order.
func rankCommandItems(items []command.Item, query string) []int {
	terms := strings.Fields(query)
	queries := make([][]rune, len(terms))
	for i, term := range terms {
		queries[i] = []rune(term)
	}
	matches := make([]rankMatch, 0, len(items))
	for i, it := range items {
		score, ok := itemScore(it, queries)
		if ok {
			matches = append(matches, rankMatch{i, score})
		}
	}
	slices.SortStableFunc(matches, func(a, b rankMatch) int { return cmp.Compare(b.score, a.score) })
	out := make([]int, len(matches))
	for i, m := range matches {
		out[i] = m.index
	}
	return out
}

func itemScore(it command.Item, terms [][]rune) (int, bool) {
	score := 0
	for _, q := range terms {
		a, okA := fuzzy(it.Title, q)
		b, okB := fuzzy(it.Keywords, q)
		if !okA && !okB {
			return 0, false
		}
		if okA {
			a += 500
		}
		if !okA {
			a = b
		} else if okB {
			a = max(a, b)
		}
		score += a
	}
	return score, true
}

// fuzzy favors contiguous matches and starts of words (including camel
// case). SimpleFold handles Unicode case equivalents without allocating
// a normalized copy of each command for every search term. The match is
// tried from every word start, not only the first letter it finds, so
// "side" reads the whole word "Sidebar" rather than the S of "Show".
func fuzzy(text string, query []rune) (int, bool) {
	if len(query) == 0 {
		return 0, true
	}
	best, found := 0, false
	var prev rune
	pos := 0
	for _, r := range text {
		if foldEqual(r, query[0]) && wordStart(prev, r, pos) {
			if score, ok := fuzzyFrom(text, query, pos); ok && (!found || score > best) {
				best, found = score, true
			}
		}
		prev, pos = r, pos+1
	}
	if found {
		return best, true
	}
	// No word starts with the query's first letter: a match inside a word
	// still counts, as it did before.
	return fuzzyFrom(text, query, 0)
}

// wordStart reports whether a match at pos starts a word: the start of the
// text, the run after something that is not a letter or digit, or a camel
// case hump.
func wordStart(prev, r rune, pos int) bool {
	return pos == 0 || !unicode.IsLetter(prev) && !unicode.IsDigit(prev) || unicode.IsLower(prev) && unicode.IsUpper(r)
}

// fuzzyFrom scores the best subsequence match starting at start.
func fuzzyFrom(text string, query []rune, start int) (int, bool) {
	n := utf8.RuneCountInString(text)
	score, at, last, first := -n/4, 0, -2, -1
	var prev rune
	pos := 0
	for _, r := range text {
		if pos < start {
			prev, pos = r, pos+1
			continue
		}
		if foldEqual(r, query[at]) {
			if first < 0 {
				first = pos
			}
			score += 10 - pos
			if wordStart(prev, r, pos) {
				score += 24
			}
			if pos == last+1 {
				score += 14
			}
			last = pos
			at++
			if at == len(query) {
				if first == 0 && last == len(query)-1 {
					score += 2000
					if n == len(query) {
						score += 2000
					}
				}
				return score, true
			}
		}
		prev = r
		pos++
	}
	return 0, false
}

func foldEqual(a, b rune) bool {
	if a == b {
		return true
	}
	if a < utf8.RuneSelf && b < utf8.RuneSelf {
		if a >= 'A' && a <= 'Z' {
			a += 'a' - 'A'
		}
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		return a == b
	}
	for r := unicode.SimpleFold(a); r != a; r = unicode.SimpleFold(r) {
		if r == b {
			return true
		}
	}
	return false
}
