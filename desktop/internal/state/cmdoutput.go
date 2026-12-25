package state

import (
	"strings"
	"unicode/utf8"
)

const (
	SubscribeCommandOutputRPC = "orchestration.subscribeCommandOutput"
	// CommandOutputTailBytes caps the kept command output tail in bytes.
	CommandOutputTailBytes = 64 * 1024

	liveLines        = 64
	maxPendingEscape = 64
	maxCursorCol     = 2 * CommandOutputTailBytes
)

// CommandOutputFrame is one frame of orchestration.subscribeCommandOutput.
type CommandOutputFrame struct {
	Kind      string `json:"kind"` // "replace" or "append"
	Text      string `json:"text"`
	Truncated bool   `json:"truncated"`
	Running   bool   `json:"running"`
}

// CommandOutput folds live command output frames into plain monospace text
// with a 64-line cursor-addressable window and a 64 KiB tail cap.
type CommandOutput struct {
	Truncated bool
	Running   bool

	pending  string
	settled  string
	lines    [][]rune
	row, col int
	savedRow int
	savedCol int
	hasSaved bool
}

// NewCommandOutput returns an empty running CommandOutput state.
func NewCommandOutput() CommandOutput {
	return CommandOutput{Running: true, lines: make([][]rune, 1)}
}

func (o *CommandOutput) reset() {
	o.pending = ""
	o.settled = ""
	o.lines = make([][]rune, 1)
	o.row, o.col = 0, 0
	o.savedRow, o.savedCol, o.hasSaved = 0, 0, false
}

// Apply folds a single server frame into o.
func (o *CommandOutput) Apply(f CommandOutputFrame) {
	var input string
	baseTrunc := f.Truncated
	if f.Kind == "replace" {
		o.reset()
		input = f.Text
	} else {
		if len(o.lines) == 0 {
			o.lines = make([][]rune, 1)
		}
		baseTrunc = o.Truncated || f.Truncated
		input = o.pending + f.Text
	}
	pending, dropped := o.feed(input)
	o.pending = pending
	if o.trimTail() {
		dropped = true
	}
	o.Truncated = baseTrunc || dropped
	o.Running = f.Running
}

// Text returns the combined settled scrollback and live window.
func (o CommandOutput) Text() string {
	if len(o.lines) == 0 {
		return o.settled
	}
	return o.settled + joinLines(o.lines)
}

func joinLines(lines [][]rune) string {
	if len(lines) == 0 {
		return ""
	}
	if len(lines) == 1 {
		return string(lines[0])
	}
	var b strings.Builder
	for i, line := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(string(line))
	}
	return b.String()
}

func runesByteLen(line []rune) int {
	n := 0
	for _, r := range line {
		n += utf8.RuneLen(r)
	}
	return n
}

func (o *CommandOutput) write(r rune) (dropped bool) {
	line := o.lines[o.row]
	if o.col == len(line) {
		line = append(line, r)
	} else if o.col > len(line) {
		pad := make([]rune, o.col-len(line))
		for i := range pad {
			pad[i] = ' '
		}
		line = append(append(line, pad...), r)
	} else {
		line[o.col] = r
	}
	o.col++
	if len(line) > CommandOutputTailBytes {
		removed := len(line) - CommandOutputTailBytes
		line = append([]rune(nil), line[removed:]...)
		o.col = max(0, o.col-removed)
		if o.hasSaved && o.savedRow == o.row {
			o.savedCol = max(0, o.savedCol-removed)
		}
		dropped = true
	}
	o.lines[o.row] = line
	return dropped
}

func (o *CommandOutput) newline() bool {
	o.row++
	o.col = 0
	if o.row == len(o.lines) {
		o.lines = append(o.lines, nil)
	}
	dropped := false
	for len(o.lines) > liveLines {
		if o.scrollOut() {
			dropped = true
		}
	}
	return dropped
}

func (o *CommandOutput) scrollOut() bool {
	first := o.lines[0]
	o.lines = o.lines[1:]
	o.settled += string(first) + "\n"
	o.row--
	if o.hasSaved && o.savedRow > 0 {
		o.savedRow--
	}
	if len(o.settled) > 2*CommandOutputTailBytes {
		o.settled = trimPrefixBytes(o.settled, len(o.settled)-CommandOutputTailBytes)
		return true
	}
	return false
}

func trimPrefixBytes(s string, drop int) string {
	if drop <= 0 {
		return s
	}
	if drop >= len(s) {
		return ""
	}
	if nl := strings.IndexByte(s[drop:], '\n'); nl >= 0 && nl < CommandOutputTailBytes/4 {
		return s[drop+nl+1:]
	}
	for drop < len(s) && !utf8.RuneStart(s[drop]) {
		drop++
	}
	return s[drop:]
}

func (o *CommandOutput) trimTail() bool {
	dropped := false
	lineBytes := make([]int, len(o.lines))
	windowBytes := max(0, len(o.lines)-1) // newline separators
	for i, line := range o.lines {
		n := runesByteLen(line)
		lineBytes[i] = n
		windowBytes += n
	}
	for windowBytes > CommandOutputTailBytes && o.row > 0 {
		windowBytes -= lineBytes[0] + 1
		lineBytes = lineBytes[1:]
		if o.scrollOut() {
			dropped = true
		}
	}
	// Lines below a cursor moved up cannot scroll out; trim from the front.
	if windowBytes > CommandOutputTailBytes {
		budget := CommandOutputTailBytes - max(0, len(o.lines)-1)
		for i := 0; i <= o.row; i++ {
			budget -= lineBytes[i]
		}
		if budget < 0 {
			over := -budget
			line := o.lines[o.row]
			cut, cutBytes := 0, 0
			for cut < len(line) && cutBytes < over {
				cutBytes += utf8.RuneLen(line[cut])
				cut++
			}
			o.lines[o.row] = append([]rune(nil), line[cut:]...)
			lineBytes[o.row] -= cutBytes
			o.col = max(0, o.col-cut)
			if o.hasSaved && o.savedRow == o.row {
				o.savedCol = max(0, o.savedCol-cut)
			}
			budget = 0
			dropped = true
		}
		for i := o.row + 1; i < len(o.lines); i++ {
			if lineBytes[i] <= budget {
				budget -= lineBytes[i]
				continue
			}
			over := lineBytes[i] - budget
			line := o.lines[i]
			cut, cutBytes := 0, 0
			for cut < len(line) && cutBytes < over {
				cutBytes += utf8.RuneLen(line[cut])
				cut++
			}
			o.lines[i] = append([]rune(nil), line[cut:]...)
			lineBytes[i] -= cutBytes
			if o.hasSaved && o.savedRow == i {
				o.savedCol = max(0, o.savedCol-cut)
			}
			budget = 0
			dropped = true
		}
		windowBytes = max(0, len(o.lines)-1)
		for _, n := range lineBytes {
			windowBytes += n
		}
	}
	if total := len(o.settled) + windowBytes; total > CommandOutputTailBytes {
		o.settled = trimPrefixBytes(o.settled, total-CommandOutputTailBytes)
		dropped = true
	}
	return dropped
}

func (o *CommandOutput) moveTo(row, col int) {
	o.row = min(max(row, 0), len(o.lines)-1)
	o.col = min(max(col, 0), maxCursorCol)
}

func eraseRunes(line []rune, col, mode int) []rune {
	switch mode {
	case 0:
		if col < len(line) {
			return line[:col]
		}
		return line
	case 1:
		end := min(col+1, len(line))
		out := append([]rune(nil), line...)
		for i := range end {
			out[i] = ' '
		}
		return out
	case 2:
		return nil
	default:
		return line
	}
}

func isStringIntroducer(b byte) bool {
	switch b {
	case ']', 'P', 'X', '_', '^':
		return true
	}
	return false
}

// escapeLength returns the length of the complete escape sequence at index, or -1 if unfinished.
func escapeLength(input string, index int) int {
	if index+1 >= len(input) {
		return -1
	}
	next := input[index+1]
	if next == 0x1b {
		return 1
	}
	if next == '[' {
		for cursor := index + 2; cursor < len(input); cursor++ {
			if c := input[cursor]; c >= 0x40 && c <= 0x7e {
				return cursor - index + 1
			}
		}
		return -1
	}
	if isStringIntroducer(next) {
		for cursor := index + 2; cursor < len(input); cursor++ {
			switch input[cursor] {
			case 0x07:
				return cursor - index + 1
			case '\n':
				return cursor - index
			case 0x1b:
				if cursor+1 >= len(input) {
					return -1
				}
				if input[cursor+1] == '\\' {
					return cursor - index + 2
				}
				return cursor - index
			}
		}
		return -1
	}
	cursor := index + 1
	for cursor < len(input) && input[cursor] >= 0x20 && input[cursor] <= 0x2f {
		cursor++
	}
	if cursor >= len(input) {
		return -1
	}
	if cursor > index+1 && (input[cursor] < 0x30 || input[cursor] > 0x7e) {
		return cursor - index
	}
	return cursor - index + 1
}

func parseCSIParams(params string) ([]int, bool) {
	if params == "" {
		return nil, true
	}
	var out []int
	cur := 0
	for i := range len(params) {
		c := params[i]
		switch {
		case c >= '0' && c <= '9':
			cur = cur*10 + int(c-'0')
			if cur > maxCursorCol {
				cur = maxCursorCol
			}
		case c == ';':
			out = append(out, cur)
			cur = 0
		default:
			return nil, false
		}
	}
	out = append(out, cur)
	return out, true
}

func (o *CommandOutput) escape(seq string) (dropped bool) {
	switch seq {
	case "\x1b7":
		o.savedRow, o.savedCol, o.hasSaved = o.row, o.col, true
		return false
	case "\x1b8":
		if o.hasSaved {
			o.moveTo(o.savedRow, o.savedCol)
		}
		return false
	case "\x1bM":
		o.moveTo(o.row-1, o.col)
		return false
	}
	if len(seq) < 3 || seq[1] != '[' {
		return false
	}
	final := seq[len(seq)-1]
	if final == 'm' {
		return false
	}
	nums, ok := parseCSIParams(seq[2 : len(seq)-1])
	if !ok {
		return false
	}
	count := 1
	if len(nums) > 0 && nums[0] > 0 {
		count = nums[0]
	}
	mode := 0
	if len(nums) > 0 {
		mode = nums[0]
	}
	switch final {
	case 'A':
		o.moveTo(o.row-count, o.col)
	case 'B':
		o.moveTo(o.row+count, o.col)
	case 'C':
		o.moveTo(o.row, o.col+count)
	case 'D':
		o.moveTo(o.row, o.col-count)
	case 'E':
		o.moveTo(o.row+count, 0)
	case 'F':
		o.moveTo(o.row-count, 0)
	case 'G':
		o.moveTo(o.row, count-1)
	case 'H', 'f':
		col := 1
		if len(nums) > 1 && nums[1] > 0 {
			col = nums[1]
		}
		o.moveTo(count-1, col-1)
	case 'K':
		o.lines[o.row] = eraseRunes(o.lines[o.row], o.col, mode)
	case 'J':
		switch mode {
		case 0:
			o.lines[o.row] = eraseRunes(o.lines[o.row], o.col, 0)
			o.lines = o.lines[:o.row+1]
		case 1:
			for r := range o.row {
				o.lines[r] = nil
			}
			o.lines[o.row] = eraseRunes(o.lines[o.row], o.col, 1)
		case 2:
			o.lines = make([][]rune, 1)
			o.row, o.col = 0, 0
		case 3:
			if o.settled != "" {
				dropped = true
				o.settled = ""
			}
		}
	case 's':
		o.savedRow, o.savedCol, o.hasSaved = o.row, o.col, true
	case 'u':
		if o.hasSaved {
			o.moveTo(o.savedRow, o.savedCol)
		}
	}
	return dropped
}

func (o *CommandOutput) feed(input string) (pending string, dropped bool) {
	for i := 0; i < len(input); {
		b := input[i]
		switch {
		case b == '\t' || (b >= 0x20 && b < 0x7f):
			if o.write(rune(b)) {
				dropped = true
			}
			i++
		case b >= 0x80:
			r, size := utf8.DecodeRuneInString(input[i:])
			if r < 0x80 || r > 0x9f {
				if o.write(r) {
					dropped = true
				}
			}
			i += size
		case b == '\n':
			if o.newline() {
				dropped = true
			}
			i++
		case b == '\r':
			o.col = 0
			i++
		case b == '\b':
			if o.col > 0 {
				o.col--
			}
			i++
		case b == 0x1b:
			n := escapeLength(input, i)
			if n == -1 {
				frag := input[i:]
				if len(frag) <= maxPendingEscape {
					return frag, dropped
				}
				if isStringIntroducer(frag[1]) {
					if strings.HasSuffix(frag, "\x1b") {
						return frag[:2] + "\x1b", dropped
					}
					return frag[:2], dropped
				}
				return "", dropped
			}
			if o.escape(input[i : i+n]) {
				dropped = true
			}
			i += n
		default:
			i++
		}
	}
	return "", dropped
}
