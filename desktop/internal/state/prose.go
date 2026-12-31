package state

import (
	"bytes"
	"encoding/json"
)

// withoutProse copies a JSON object without its text and markdown members, the
// rest byte for byte. b must be valid JSON, as the decoder has checked.
func withoutProse(b []byte) json.RawMessage {
	i := skipSpace(b, 0)
	if i >= len(b) || b[i] != '{' {
		return bytes.Clone(b)
	}
	// Members are collected as spans first, to allocate the result once.
	var spans [][2]int
	size := 2
	for i = skipSpace(b, i+1); i < len(b) && b[i] != '}'; {
		start := i
		i = skipString(b, i)
		key := b[start:i]
		i = skipSpace(b, skipSpace(b, i)+1) // the colon
		i = skipValue(b, i)
		if string(key) != `"text"` && string(key) != `"markdown"` {
			spans = append(spans, [2]int{start, i})
			size += i - start + 1
		}
		if i = skipSpace(b, i); i < len(b) && b[i] == ',' {
			i = skipSpace(b, i+1)
		}
	}
	out := append(make(json.RawMessage, 0, size), '{')
	for n, s := range spans {
		if n > 0 {
			out = append(out, ',')
		}
		out = append(out, b[s[0]:s[1]]...)
	}
	return append(out, '}')
}

func skipSpace(b []byte, i int) int {
	for i < len(b) && (b[i] == ' ' || b[i] == '\t' || b[i] == '\n' || b[i] == '\r') {
		i++
	}
	return i
}

// skipString returns the index after the string that starts at i.
func skipString(b []byte, i int) int {
	for i++; i < len(b); i++ {
		switch b[i] {
		case '\\':
			i++
		case '"':
			return i + 1
		}
	}
	return len(b)
}

// skipValue returns the index after the value that starts at i.
func skipValue(b []byte, i int) int {
	depth := 0
	for i < len(b) {
		switch b[i] {
		case '"':
			if i = skipString(b, i); depth == 0 {
				return i
			}
			continue
		case '{', '[':
			depth++
		case '}', ']':
			if depth == 0 {
				return i // the end of what holds a number or a word
			}
			if depth--; depth == 0 {
				return i + 1
			}
		case ',', ' ', '\t', '\n', '\r':
			if depth == 0 {
				return i
			}
		}
		i++
	}
	return i
}
