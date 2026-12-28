package app

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
)

// fuzzyFilter keeps the files whose path has every word of query as a
// subsequence, best matches first, else in the order they came.
func fuzzyFilter(files []changedFile, query string) []changedFile {
	words := strings.Fields(query)
	if len(words) == 0 {
		return files
	}
	type hit struct {
		file  changedFile
		score int
	}
	for i, w := range words {
		words[i] = strings.ToLower(w)
	}
	var hits []hit
next:
	for _, f := range files {
		for _, w := range words {
			if !hasInOrder(f.Path, w) {
				continue next
			}
		}
		total := 0
		for _, w := range words {
			total += fuzzyScore(f.Path, w)
		}
		hits = append(hits, hit{f, total})
	}
	slices.SortStableFunc(hits, func(a, b hit) int { return cmp.Compare(b.score, a.score) })
	out := make([]changedFile, len(hits))
	for i, h := range hits {
		out[i] = h.file
	}
	return out
}

// hasInOrder reports whether path has the characters of word, which is in lower
// case, in order. It spares most files the scoring.
func hasInOrder(path, word string) bool {
	w := []rune(word)
	for _, r := range path {
		if len(w) == 0 {
			break
		}
		if unicode.ToLower(r) == w[0] {
			w = w[1:]
		}
	}
	return len(w) == 0
}

// fuzzyScore rates the best way to find word's characters in order in path,
// which has them. Case is ignored; word is in lower case. Matches in the file's name, at the start of its parts and next
// to each other count for more; a gap costs a little.
func fuzzyScore(path, word string) int {
	const (
		match, inName, atStart, adjacent, gap = 2, 4, 8, 6, 3
		none                                  = -1 << 30
	)
	p, w := []rune(path), []rune(word)
	name := 0
	for i, r := range p {
		if r == '/' {
			name = i + 1
		}
	}
	// prev[j] is the best score with the word so far ending at p[j].
	prev, row := make([]int, len(p)), make([]int, len(p))
	for i, r := range w {
		earlier := none // the best of prev before j-1
		for j, c := range p {
			if j >= 2 {
				earlier = max(earlier, prev[j-2])
			}
			row[j] = none
			if unicode.ToLower(c) != r {
				continue
			}
			score := match
			if j >= name {
				score += inName
			}
			if j == 0 || strings.ContainsRune("/_-. ", p[j-1]) || unicode.IsUpper(c) && unicode.IsLower(p[j-1]) {
				score += atStart
			}
			switch {
			case i == 0:
				row[j] = score
			case j > 0:
				from := earlier - gap
				from = max(from, prev[j-1]+adjacent)
				if from > none/2 {
					row[j] = score + from
				}
			}
		}
		prev, row = row, prev
	}
	return slices.Max(prev)
}
