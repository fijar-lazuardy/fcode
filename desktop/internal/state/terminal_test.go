package state

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func screenText(s *Screen) string {
	var out []string
	for _, l := range s.Lines() {
		out = append(out, l.Text)
	}
	return strings.Join(out, "\n")
}

func TestScreenReadsAsATerminalWould(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"lines", "one\r\ntwo\r\n\r\nfour", "one\ntwo\n\nfour"},
		{"colours", "\x1b[1;32mok\x1b[0m done", "ok done"},
		{"progress", "10%\r50%\r100%\r\ndone", "100%\ndone"},
		{"shorter redraw", "building all\r\x1b[Kdone", "done"},
		{"spinner above", "a\r\nb\r\n\x1b[2A\x1b[2Kx\r\n", "x\nb"},
		{"erase below", "a\r\nb\r\nc\x1b[2A\r\x1b[J!", "!"},
		{"backspace", "abc\b\b_", "a_c"},
		{"tab", "a\tb", "a       b"},
		{"title and link", "\x1b]0;my title\x07a\x1b]8;;http://x\x1b\\link\x1b]8;;\x1b\\", "alink"},
		{"modes", "\x1b[?2004h\x1b[?25l$ ls\x1b[?2004l", "$ ls"},
		{"zsh's end-of-line mark", "out\r\n%" + strings.Repeat(" ", 19) + "\r \r\x1b[J$ ", "out\n$"},
		{"wrap", strings.Repeat("x", 25), strings.Repeat("x", 20) + "\nxxxxx"},
		{"home", "old\r\nold\x1b[H\x1b[2Jnew", "new"},
		{"letters beyond ASCII", "✓ naïve 日本", "✓ naïve 日本"},
		{"above the top", "a\x1b[99Ab", "ab"},
		{"delete and insert", "abcd\x1b[3D\x1b[P\x1b[@_", "a_cd"},
	} {
		// The stream may cut anywhere, also inside a sequence.
		for _, size := range []int{len(tc.in), 1} {
			var s Screen
			s.Reset(20, 5)
			if size == 1 {
				for _, r := range tc.in {
					s.Write(string(r))
				}
			} else {
				s.Write(tc.in)
			}
			if got := screenText(&s); got != tc.want {
				t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
			}
		}
	}
}

func TestScreenFollowsTheShell(t *testing.T) {
	var s Screen
	for _, step := range []struct {
		data string
		want ShellState
	}{{"hi", ShellUnknown}, {"% \x1b[?2004h", ShellPrompt}, {"make\x1b[?20", ShellPrompt}, {"04l\r\n", ShellBusy}, {"\x1b[?25l", ShellBusy}, {"% \x1b[?2004h", ShellPrompt}} {
		if s.Write(step.data); s.Shell() != step.want {
			t.Fatalf("after %q: %v, want %v", step.data, s.Shell(), step.want)
		}
	}
	if s.Clear(); s.Shell() != ShellPrompt || len(s.Lines()) > 0 {
		t.Fatal("clearing the screen lost the shell, or kept the text")
	}
}

func TestScreenKeepsTheLatestLines(t *testing.T) {
	var s Screen
	for i := range maxScreenLines + 100 {
		s.Write(fmt.Sprintf("%d\r\n", i))
	}
	lines := s.Lines()
	last := lines[len(lines)-1]
	if len(lines) >= maxScreenLines+1 || last.Text != fmt.Sprint(maxScreenLines+99) || last.N != maxScreenLines+99 || lines[0].Text != fmt.Sprint(lines[0].N) {
		t.Fatalf("%d lines from %v to %v", len(lines), lines[0], last)
	}
}

func FuzzScreen(f *testing.F) {
	f.Add("a\x1b[2;3H\x1b[J\x1b[5P\x1b[9999@\x1b7\x1b8\x1bM", "\x1b]x")
	f.Fuzz(func(_ *testing.T, a, b string) {
		var s Screen
		s.Reset(7, 3)
		s.Write(a)
		s.Write(b)
		s.Lines()
	})
}

func TestScriptsFollowTheProject(t *testing.T) {
	const own, shared = `[{"id":"a","name":"Own","command":"x"}]`, `"defaultProjectScripts":[{"id":"s","name":"Shared","command":"y"}]`
	for _, tc := range []struct {
		name, settings string
		field          []Script
		want           string
	}{
		{"shared", shared, nil, "Shared"},
		{"on the project", shared, []Script{{Name: "Field"}}, "Field"},
		{"own setting", shared + `,"projectSettingsOverrides":{"p1":{"defaultProjectScripts":` + own + `}}`, []Script{{Name: "Field"}}, "Own"},
		{"none of its own", shared + `,"projectSettingsOverrides":{"p1":{"defaultProjectScripts":[]}}`, nil, ""},
		{"older override", shared + `,"projectScriptOverrides":{"p1":` + own + `}`, []Script{{Name: "Field"}}, "Own"},
		{"older reset", shared + `,"projectScriptOverrides":{"p1":null}`, []Script{{Name: "Field"}}, "Shared"},
		{"stale field", shared + `,"projectSettingsFolded":true`, []Script{{Name: "Field"}}, "Shared"},
	} {
		var c Config
		if err := c.Apply(json.RawMessage(`{"type":"snapshot","config":{"settings":{` + tc.settings + `}}}`)); err != nil {
			t.Fatal(err)
		}
		got := ""
		for _, s := range c.ScriptsFor(Project{ID: "p1", Scripts: tc.field}) {
			got += s.Name
		}
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestFileScripts(t *testing.T) {
	got := FileScripts("{\n  // ours\n  \"scripts\": [{\"name\": \"Dev\", \"command\": \"vp run dev\", \"stopOnSettle\": true,}, {\"name\": \"\"},],\n}")
	if len(got) != 1 || got[0].Command != "vp run dev" || !got[0].StopOnSettle {
		t.Fatalf("%+v", got)
	}
	if FileScripts("not json") != nil {
		t.Fatal("scripts out of nothing")
	}
}
