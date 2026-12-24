package state

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Script is a command saved for a project (ProjectScript in
// packages/contracts/src/project.ts).
type Script struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Command      string `json:"command"`
	StopOnSettle bool   `json:"stopOnSettle"`
}

// ScriptsFor lists a project's scripts, as resolveProjectScripts in
// packages/shared/src/projectScripts.ts does.
func (c *Config) ScriptsFor(p Project) []Script {
	if own := c.projectModels[p.ID].Scripts; own != nil {
		return *own
	}
	if c.projectsFolded {
		return c.scripts
	}
	if raw, ok := c.scriptOverrides[p.ID]; ok {
		var own *[]Script
		if json.Unmarshal(raw, &own) == nil && own != nil {
			return *own
		}
		return c.scripts
	}
	if len(p.Scripts) > 0 {
		return p.Scripts
	}
	return c.scripts
}

var (
	jsonComment = regexp.MustCompile(`(?m)^\s*//.*$`)
	jsonComma   = regexp.MustCompile(`,(\s*[}\]])`)
)

// FileScripts reads the scripts a repository suggests in its t3.json. They
// have no ids of their own.
func FileScripts(contents string) []Script {
	var file struct {
		Scripts []Script `json:"scripts"`
	}
	if json.Unmarshal([]byte(contents), &file) != nil {
		lenient := jsonComma.ReplaceAllString(jsonComment.ReplaceAllString(contents, ""), "$1")
		file.Scripts = nil
		if json.Unmarshal([]byte(lenient), &file) != nil {
			return nil
		}
	}
	return slices.DeleteFunc(file.Scripts, func(s Script) bool { return strings.TrimSpace(s.Name) == "" || strings.TrimSpace(s.Command) == "" })
}

// Terminal is a terminal of a thread on the server (TerminalSummary in
// packages/contracts/src/terminal.ts).
type Terminal struct {
	ThreadID  string `json:"threadId"`
	ID        string `json:"terminalId"`
	Status    string `json:"status"` // starting, running, exited or error
	ExitCode  *int   `json:"exitCode"`
	Busy      bool   `json:"hasRunningSubprocess"`
	Label     string `json:"label"`
	UpdatedAt string `json:"updatedAt"`
}

// Running reports a command under way, rather than a shell that waits.
func (t Terminal) Running() bool { return t.Status == "starting" || t.Status == "running" && t.Busy }

// Terminals are the server's, kept by its metadata stream.
type Terminals []Terminal

func (ts *Terminals) Apply(raw json.RawMessage) error {
	var ev struct {
		Type       string     `json:"type"`
		Terminals  []Terminal `json:"terminals"`
		Terminal   Terminal   `json:"terminal"`
		ThreadID   string     `json:"threadId"`
		TerminalID string     `json:"terminalId"`
	}
	if err := json.Unmarshal(raw, &ev); err != nil {
		return err
	}
	at := func(thread, id string) int {
		return slices.IndexFunc(*ts, func(t Terminal) bool { return t.ThreadID == thread && t.ID == id })
	}
	switch ev.Type {
	case "snapshot":
		*ts = ev.Terminals
	case "upsert":
		if i := at(ev.Terminal.ThreadID, ev.Terminal.ID); i >= 0 {
			(*ts)[i] = ev.Terminal
		} else {
			*ts = append(*ts, ev.Terminal)
		}
	case "remove":
		if i := at(ev.ThreadID, ev.TerminalID); i >= 0 {
			*ts = slices.Delete(*ts, i, i+1)
		}
	}
	return nil
}

// Of lists a thread's terminals.
func (ts Terminals) Of(threadID string) []Terminal {
	var out []Terminal
	for _, t := range ts {
		if t.ThreadID == threadID {
			out = append(out, t)
		}
	}
	return out
}

// Line is a line of a terminal's output; N counts from the first ever.
type Line struct {
	N    int
	Text string
}

// ShellState is what the shell of a terminal says of itself: shells that take
// pastes whole switch that on (mode 2004) for their prompt, and off as a
// command starts. sh says nothing.
type ShellState int

const (
	ShellUnknown ShellState = iota
	ShellPrompt
	ShellBusy
)

const (
	maxScreenLines = 5000
	screenRows     = 40
	screenCols     = 120
	maxEscape      = 64 << 10 // an unfinished sequence longer than this is not one
)

// Screen turns a terminal's output into plain lines: it follows the cursor, so
// that a progress bar or a redrawn prompt reads as it would in a terminal, and
// leaves colours out.
type Screen struct {
	cols, height int
	rows         [][]rune
	dropped      int // rows gone from the front
	top          int // where the visible screen starts in rows
	r, c         int
	savedR       int // from top
	savedC       int
	wrap         bool   // the next character starts a new row
	rest         string // an escape sequence whose end has yet to come
	shell        ShellState
	lines        []Line // of rows; nil once they changed
}

// Reset empties the screen and takes on the terminal's size, 0 for unknown.
func (s *Screen) Reset(cols, rows int) {
	*s = Screen{cols: cols, height: rows}
	if cols <= 0 {
		s.cols = screenCols
	}
	if rows <= 0 {
		s.height = screenRows
	}
}

// Clear empties the screen of a shell that goes on.
func (s *Screen) Clear() {
	shell := s.shell
	s.Reset(s.cols, s.height)
	s.shell = shell
}

// Shell is what the shell last said of itself.
func (s *Screen) Shell() ShellState { return s.shell }

// Lines are the output so far without the blank rows below it. The caller must
// not change them.
func (s *Screen) Lines() []Line {
	if s.lines == nil {
		s.lines = make([]Line, 0, len(s.rows))
		for i, row := range s.rows {
			s.lines = append(s.lines, Line{s.dropped + i, strings.TrimRight(string(row), " ")})
		}
		for len(s.lines) > 0 && s.lines[len(s.lines)-1].Text == "" {
			s.lines = s.lines[:len(s.lines)-1]
		}
	}
	return s.lines
}

func (s *Screen) Write(data string) {
	if s.cols == 0 {
		s.Reset(0, 0)
	}
	s.lines = nil
	data, s.rest = s.rest+data, ""
	for i := 0; i < len(data); {
		if data[i] == 0x1b {
			n := s.escape(data[i:])
			if n == 0 {
				if len(data)-i < maxEscape {
					s.rest = data[i:]
				}
				return
			}
			i += n
			continue
		}
		end := i + 1
		for end < len(data) && data[end] != 0x1b {
			end++
		}
		for _, r := range data[i:end] {
			s.char(r)
		}
		i = end
	}
}

func (s *Screen) char(r rune) {
	switch {
	case r == '\n' || r == '\v' || r == '\f':
		s.move(s.r+1, s.c)
	case r == '\r':
		s.move(s.r, 0)
	case r == '\b':
		s.move(s.r, s.c-1)
	case r == '\t':
		s.move(s.r, min((s.c/8+1)*8, s.cols-1))
	case r < 0x20 || r >= 0x7f && r < 0xa0:
	default:
		if s.wrap {
			s.move(s.r+1, 0)
		}
		s.fill(s.c + 1)
		s.rows[s.r][s.c] = r
		if s.c+1 < s.cols {
			s.c++
		} else {
			s.wrap = true
		}
	}
}

// move puts the cursor at a row and a column, scrolling as far as it takes.
func (s *Screen) move(r, c int) {
	s.wrap = false
	s.r, s.c = max(r, s.top), min(max(c, 0), s.cols-1)
	s.top = max(s.top, s.r-s.height+1)
	s.fill(0)
	if over := len(s.rows) - maxScreenLines; over > 0 {
		s.rows = slices.Delete(s.rows, 0, over)
		s.dropped, s.r, s.top = s.dropped+over, s.r-over, s.top-over
	}
}

// fill makes the cursor's row, at least n wide.
func (s *Screen) fill(n int) {
	for len(s.rows) <= s.r {
		s.rows = append(s.rows, nil)
	}
	for len(s.rows[s.r]) < n {
		s.rows[s.r] = append(s.rows[s.r], ' ')
	}
}

// escape follows the sequence data starts with and returns its length, 0 while
// its end is missing.
func (s *Screen) escape(data string) int {
	if len(data) < 2 {
		return 0
	}
	switch data[1] {
	case '[':
		for i := 2; i < len(data); i++ {
			if data[i] >= 0x40 && data[i] <= 0x7e {
				s.control(data[2:i], data[i])
				return i + 1
			}
			if data[i] < 0x20 {
				return i // cut off by a control character
			}
		}
		return 0
	case ']', 'P', 'X', '^', '_': // titles, links and other text not to show
		for i := 2; i < len(data); i++ {
			if data[i] == 0x07 {
				return i + 1
			}
			if data[i] == 0x1b {
				if i+1 == len(data) {
					return 0
				}
				if data[i+1] == '\\' {
					return i + 2
				}
				return i
			}
		}
		return 0
	case '7':
		s.savedR, s.savedC = s.r-s.top, s.c
	case '8':
		s.move(s.top+s.savedR, s.savedC)
	case 'M':
		s.move(s.r-1, s.c)
	case 'c':
		s.Reset(s.cols, s.height)
	case '(', ')', '*', '+', '#', '%', ' ':
		if len(data) < 3 {
			return 0
		}
		return 3
	}
	return 2
}

func (s *Screen) control(params string, final byte) {
	if params == "?2004" && (final == 'h' || final == 'l') {
		s.shell = ShellPrompt
		if final == 'l' {
			s.shell = ShellBusy
		}
		return
	}
	if strings.ContainsAny(params, "?<=>!$ ") {
		return // modes and queries
	}
	var args []int
	for p := range strings.SplitSeq(params, ";") {
		n, _ := strconv.Atoi(p)
		args = append(args, min(n, 10_000))
	}
	arg := func(i, least int) int {
		if i < len(args) {
			return max(args[i], least)
		}
		return least
	}
	bottom := s.top + s.height - 1
	switch final {
	case 'A':
		s.move(s.r-arg(0, 1), s.c)
	case 'B':
		s.move(min(s.r+arg(0, 1), bottom), s.c)
	case 'C':
		s.move(s.r, s.c+arg(0, 1))
	case 'D':
		s.move(s.r, s.c-arg(0, 1))
	case 'E':
		s.move(min(s.r+arg(0, 1), bottom), 0)
	case 'F':
		s.move(s.r-arg(0, 1), 0)
	case 'G':
		s.move(s.r, arg(0, 1)-1)
	case 'd':
		s.move(min(s.top+arg(0, 1)-1, bottom), s.c)
	case 'H', 'f':
		s.move(min(s.top+arg(0, 1)-1, bottom), arg(1, 1)-1)
	case 's':
		s.savedR, s.savedC = s.r-s.top, s.c
	case 'u':
		s.move(s.top+s.savedR, s.savedC)
	case 'J':
		s.fill(0)
		switch arg(0, 0) {
		case 0:
			s.erase(s.c, s.cols)
			s.rows = s.rows[:s.r+1]
		case 1:
			for i := s.top; i < s.r; i++ {
				s.rows[i] = nil
			}
			s.erase(0, s.c+1)
		case 2:
			for i := s.top; i < len(s.rows); i++ {
				s.rows[i] = nil
			}
		}
	case 'K':
		s.fill(0)
		switch arg(0, 0) {
		case 0:
			s.erase(s.c, s.cols)
		case 1:
			s.erase(0, s.c+1)
		case 2:
			s.erase(0, s.cols)
		}
	case 'X':
		s.fill(0)
		s.erase(s.c, s.c+arg(0, 1))
	case 'P':
		s.fill(s.c)
		if row := s.rows[s.r]; s.c < len(row) {
			s.rows[s.r] = slices.Delete(row, s.c, min(s.c+arg(0, 1), len(row)))
		}
	case '@':
		s.fill(s.c)
		s.rows[s.r] = slices.Insert(s.rows[s.r], s.c, []rune(strings.Repeat(" ", min(arg(0, 1), s.cols)))...)
		s.rows[s.r] = s.rows[s.r][:min(len(s.rows[s.r]), s.cols)]
	}
}

// erase blanks columns of the cursor's row.
func (s *Screen) erase(from, to int) {
	row := s.rows[s.r]
	if to >= len(row) {
		s.rows[s.r] = row[:min(from, len(row))]
		return
	}
	for i := from; i < to; i++ {
		row[i] = ' '
	}
}
