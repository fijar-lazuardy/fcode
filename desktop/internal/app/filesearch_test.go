package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/fijar-lazuardy/lokal/desktop/internal/rpc"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

func line(path string, n int, text string, from, to int) map[string]any {
	return map[string]any{"path": path, "lineNumber": n, "lineContent": text, "matchRanges": []any{map[string]any{"start": from, "end": to}}}
}

func found(truncated bool, matches ...map[string]any) func(map[string]any) (any, error) {
	return func(map[string]any) (any, error) {
		return map[string]any{"matches": matches, "truncated": truncated}, nil
	}
}

func (h *harness) typeInto(field, text string) {
	h.t.Helper()
	if err := h.tt.Focus(field); err != nil {
		h.t.Fatal(err)
	}
	h.tt.Type(text)
	h.settle()
}

// searchContents shows the Files view searching in the text of files.
func (h *harness) searchContents() {
	h.t.Helper()
	h.click("Files")
	h.filter("Search by", "Contents")
}

// walrusFiles has a server that finds walruses, in files of 200 lines.
func walrusFiles(t *testing.T) (*harness, *gitPanel) {
	h, gp := panelThread(t)
	h.b.reply["projects.searchContents"] = found(false,
		line("src/zoo.go", 120, "\tfeed(walrus, fish)", 6, 12),
		line("docs/zoo.md", 3, "The walrus eats fish.", 4, 10),
		line("src/zoo.go", 150, strings.Repeat("filler ", 10)+"é walrus", 72, 78),
	)
	h.b.reply["projects.readFile"] = func(p map[string]any) (any, error) {
		var b strings.Builder
		for i := 1; i <= 200; i++ {
			switch {
			case i == 120:
				b.WriteString("\tfeed(walrus, fish)\n")
			case i == 150:
				b.WriteString(strings.Repeat("filler ", 10) + "é walrus\n")
			case i == 3:
				b.WriteString("The walrus eats fish.\n")
			default:
				fmt.Fprintf(&b, "// line %d\n", i)
			}
		}
		return map[string]any{"contents": b.String()}, nil
	}
	return h, gp
}

// The user looks for a line, so its file opens there, not at its start.
func TestFileSearchOpensTheFileAtTheLine(t *testing.T) {
	h, gp := walrusFiles(t)
	h.stale = true // the fresh view is not scrolled
	h.tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
	h.settle()
	h.tt.Type("walrus")
	h.settle()
	want := map[string]any{"cwd": "/home/u/app", "query": "walrus", "limit": 500.0, "caseSensitive": false, "wholeWord": false, "useRegex": false}
	if got := h.b.last("projects.searchContents"); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("asked %v, want %v", got, want)
	}
	h.shows("3 results in 2 files", "feed(walrus, fish)", "…filler filler filler é walrus")
	h.snapshot("file-search")

	h.tt.Key(0, ui.KeyDown) // over the heading of docs/zoo.md too
	h.tt.Key(0, ui.KeyDown)
	h.tt.Key(0, ui.KeyUp)
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	h.tt.Frame()
	first, last := gp.fileEditor.VisibleLines()
	if gp.fileView.Path != "src/zoo.go" || gp.fileEditor.SelectedText() != "walrus" || gp.fileEditor.CursorPos().Line != 149 || first > 149 || last < 149 {
		t.Fatalf("%s at %v, selected %q, shows %d to %d", gp.fileView.Path, gp.fileEditor.CursorPos(), gp.fileEditor.SelectedText(), first, last)
	}
	h.snapshot("file-search-opened")

	asked := len(h.b.sent)
	h.click("Back to results")
	h.shows("3 results in 2 files")
	if len(h.b.sent) != asked {
		t.Errorf("going back asked for %v", h.b.sent[asked:])
	}
	h.click("docs/zoo.md line 3") // its preview has no lines, so the source shows
	h.tt.Frame()
	if gp.fileViewState() != "text" || gp.fileEditor.CursorPos() != (editor.Pos{Line: 2, Col: 10}) {
		t.Fatalf("shows %q at %v", gp.fileViewState(), gp.fileEditor.CursorPos())
	}

	h.click("Back to results")
	h.click("Clear")
	h.shows("main.go") // the tree is back
	h.hides("3 results in 2 files")
}

// The palette is the way in for who knows no shortcut, and hands on the focus.
func TestFileSearchFromThePalette(t *testing.T) {
	h, gp := walrusFiles(t)
	h.click("Hide changes panel")
	h.search("search in files")
	h.tt.Type("walrus")
	h.settle()
	if gp.search.query.Peek() != "walrus" {
		t.Fatalf("the field holds %q", gp.search.query.Peek())
	}
	h.shows("3 results in 2 files")
	h.tt.Key(ui.Cmd|ui.Shift, ui.KeyF) // again: to type another
	h.settle()
	h.tt.Type("seal")
	h.settle()
	if gp.search.query.Peek() != "seal" {
		t.Fatalf("the field holds %q", gp.search.query.Peek())
	}
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	h.tt.Key(ui.Cmd|ui.Shift, ui.KeyF) // from a file back to the search
	h.settle()
	h.tt.Type("fish")
	h.settle()
	if gp.search.query.Peek() != "fish" {
		t.Fatalf("the field holds %q", gp.search.query.Peek())
	}
}

func TestFileSearchOptionsSearchAgain(t *testing.T) {
	h, _ := walrusFiles(t)
	h.searchContents()
	h.typeInto("Search in files", "wal.us")
	for label, field := range map[string]string{"Match case": "caseSensitive", "Match whole word": "wholeWord", "Use regular expression": "useRegex"} {
		h.click(label)
		if got := h.b.last("projects.searchContents"); got[field] != true {
			t.Errorf("%s: asked %v", label, got)
		}
	}
	h.resize(480, 360)
	h.withinWindow(480)
	h.snapshot("file-search-small")
}

func TestFileSearchSaysHowItWent(t *testing.T) {
	timedOut := &rpc.FailError{Tag: "ProjectSearchContentsError", Message: "x", Raw: json.RawMessage(`{"failure":"search_index_scan_timed_out"}`)}
	for _, tc := range []struct {
		name, query, want string
		reply             func(map[string]any) (any, error)
	}{
		{"none", "seal", "Nothing found.", found(false)},
		{"cut off", "e", "1 result in 1 file. There are more: search for something longer.", found(true, line("a.go", 1, "e", 0, 1))},
		{"failed", "e", "no disk", func(map[string]any) (any, error) { return nil, errors.New("no disk") }},
		{"scanning", "e", "The server is still reading this folder. Try again in a moment.", func(map[string]any) (any, error) { return nil, timedOut }},
		{"too long", strings.Repeat("e", 257), "Search for 256 characters at most.", nil},
		{"bad regex", "a(", "Not a valid regular expression, so this looks for the text as typed.", func(map[string]any) (any, error) {
			return map[string]any{"matches": []any{}, "truncated": false, "regexFallbackError": "missing )"}, nil
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, _ := panelThread(t)
			h.b.reply["projects.searchContents"] = tc.reply
			h.searchContents()
			h.typeInto("Search in files", tc.query)
			h.shows(tc.want)
			if tc.name == "too long" && h.b.last("projects.searchContents") != nil {
				t.Error("sent what the server refuses")
			}
			if tc.name == "bad regex" {
				h.snapshot("file-search-bad-regex")
			}
		})
	}
}

// The answer to the text in the field shows, whichever reply lands last.
func TestFileSearchIgnoresLateReplies(t *testing.T) {
	for _, newestFirst := range []bool{false, true} {
		h, gp := panelThread(t)
		h.b.reply["projects.searchContents"] = func(p map[string]any) (any, error) {
			return found(false, line(fmt.Sprint(p["query"], ".go"), 1, "x", 0, 1))(p)
		}
		h.searchContents()
		e := h.a.env(h.a.envID)
		gp.search.query.Set("old")
		h.a.searchFiles(e, gp, "/home/u/app") // its reply is on the way
		gp.search.query.Set("new")
		h.a.searchFiles(e, gp, "/home/u/app")
		h.deliver(newestFirst)
		h.shows("new.go")
		h.hides("old.go")
		if gp.search.loading {
			t.Error("still searching")
		}
	}
}

// While the next search runs, Enter would open a line of the last one.
func TestFileSearchEnterWaitsForTheReply(t *testing.T) {
	h, gp := walrusFiles(t)
	h.searchContents()
	h.typeInto("Search in files", "walrus")
	gp.search.loading = true
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if gp.fileView.Path != "" {
		t.Fatalf("opened %q", gp.fileView.Path)
	}
}

// A reply that lands after the user went to another thread belongs to the
// first, and what is found there waits for its return.
func TestFileSearchStaysWithItsThread(t *testing.T) {
	h, gp := walrusFiles(t)
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "Fix the bug"}, {ID: "t2", ProjectID: "p1", Title: "Other"}}, 2)
	h.searchContents()
	gp.search.query.Set("walrus")
	h.a.searchFiles(h.a.env(h.a.envID), gp, "/home/u/app")
	h.a.choose(itemID("thread", envID, "t2"))
	h.settle()
	h.click("Show changes panel")
	h.click("Files")
	h.hides("3 results in 2 files")
	if q := h.a.getGitPanel(h.a.env(h.a.envID)).search.query.Peek(); q != "" {
		t.Fatalf("the other thread searches for %q", q)
	}
	h.click("Fix the bug")
	h.shows("3 results in 2 files")
}

// Results from the project's folder would open files the agent never touched.
func TestFileSearchFollowsAThreadIntoItsWorktree(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, worktreeThread(nil), 1)
	h.click("Fix the bug")
	h.thread("t1", threadSnap{})
	h.click("Show changes panel")
	h.searchContents()
	h.typeInto("Search in files", "walrus")
	before := len(h.b.sent)
	h.b.reply["projects.searchContents"] = found(false, line("moved.go", 1, "walrus", 0, 6))
	h.shell([]state.Project{project}, worktreeThread(ptr("/w/fix")), 2)
	h.shows("moved.go")
	h.click("moved.go line 1")
	seen := h.folders(before, "/w/fix")
	if !seen["projects.searchContents"] || !seen["projects.readFile"] {
		t.Fatalf("asked %v", seen)
	}
}

// The server counts in UTF-16 units and may send ranges past a line it cut.
func TestFoundLineMarksTheMatch(t *testing.T) {
	show := func(m fileMatch) string {
		var b strings.Builder
		for _, p := range m.row().parts {
			if p.found {
				p.text = "[" + p.text + "]"
			}
			b.WriteString(p.text)
		}
		return b.String()
	}
	for want, m := range map[string]fileMatch{
		"😀 [ab] c [ab]": {Text: "  😀 ab c ab", Ranges: []matchRange{{5, 7}, {10, 12}}},
		"no ranges":     {Text: "\tno ranges"},
		"cut o":         {Text: "cut o", Ranges: []matchRange{{9, 12}}},
		"over[lap]":     {Text: "overlap", Ranges: []matchRange{{4, 7}, {5, 7}}},
	} {
		if got := show(m); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	if spot := (fileMatch{Line: 4, Text: "  😀 ab", Ranges: []matchRange{{5, 7}}}).row().spot; spot != (fileSpot{4, 7, 9}) {
		t.Errorf("spot %v", spot)
	}
}

// The server cuts a file off at 100 lines and does not say so.
func TestFileSearchSaysWhenAFileHasMore(t *testing.T) {
	f := newFileSearch()
	f.mode.Set(searchContents)
	for n, more := range map[int]bool{99: false, 100: true} {
		matches := make([]fileMatch, n)
		for i := range matches {
			matches[i] = fileMatch{Path: "big.log", Line: i + 1, Text: "hit", Ranges: []matchRange{{0, 3}}}
		}
		f.searched = true
		f.rows, f.files = foundLines(matches)
		if got := f.status(); strings.Contains(got, "Only the first 100") != more {
			t.Errorf("%d lines: %q", n, got)
		}
	}
}

// The Files view finds files by name unless asked to search their text; the
// server ranks them.
func TestFindingAFileByName(t *testing.T) {
	h, gp := walrusFiles(t)
	h.b.reply["projects.searchEntries"] = func(map[string]any) (any, error) {
		return map[string]any{"truncated": true, "entries": []any{
			map[string]any{"path": "src/zoo.go", "kind": "file"},
			map[string]any{"path": "docs/zoo.md", "kind": "file"},
		}}, nil
	}
	h.tt.Key(ui.Cmd, ui.KeyP)
	h.settle()
	h.tt.Type(" zoo")
	h.settle()
	want := map[string]any{"cwd": "/home/u/app", "query": "zoo", "limit": 200.0, "kind": "file"}
	if got := h.b.last("projects.searchEntries"); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("asked %v, want %v", got, want)
	}
	h.shows("2 files. There are more: type more of the name.", "zoo.md")
	h.hides("Match case")
	h.snapshot("file-names")

	h.tt.Key(0, ui.KeyDown)
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if gp.fileView.Path != "docs/zoo.md" {
		t.Fatalf("opened %q", gp.fileView.Path)
	}
	h.tt.Key(ui.Cmd, ui.KeyP) // from a file back to the field
	h.settle()
	if gp.fileView.Path != "" {
		t.Fatalf("%q still open", gp.fileView.Path)
	}
	h.click("src/zoo.go")
	if gp.fileView.Path != "src/zoo.go" {
		t.Fatalf("opened %q", gp.fileView.Path)
	}

	h.tt.Key(ui.Cmd|ui.Shift, ui.KeyF) // the same text, in contents
	h.settle()
	h.shows("Match case")
	if h.b.last("projects.searchContents")["query"] != " zoo" {
		t.Fatalf("asked %v", h.b.last("projects.searchContents"))
	}
	h.hides("zoo.md 2 files")
}

// Enter while the next search runs, or after the mode changed, would open a
// file of another search.
func TestFindingAFileDropsOldReplies(t *testing.T) {
	h, gp := walrusFiles(t)
	h.b.reply["projects.searchEntries"] = func(map[string]any) (any, error) {
		return map[string]any{"entries": []any{map[string]any{"path": "src/zoo.go", "kind": "file"}}}, nil
	}
	h.click("Files")
	h.typeInto("Find a file", "zoo")
	gp.search.loading = true
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if gp.fileView.Path != "" {
		t.Fatalf("opened %q", gp.fileView.Path)
	}
	e := h.a.env(h.a.envID)
	h.a.searchFiles(e, gp, "/home/u/app") // its reply is on the way
	gp.search.mode.Set(searchContents)
	h.a.switchFileSearch(e, gp, "/home/u/app")
	h.settle()
	if len(gp.search.names) != 0 {
		t.Fatalf("names %v", gp.search.names)
	}
}

// In a narrow window the panel and the thread's find bar share one place.
func TestFindingAFileReplacesFindInANarrowWindow(t *testing.T) {
	h, _ := walrusFiles(t)
	h.stale = true // a view made anew takes the panel for the one opened last
	h.click("Files")
	h.resize(500, 760)
	h.key(ui.Cmd, ui.KeyF)
	if !h.a.find.open {
		t.Fatal("find is not open")
	}
	h.key(ui.Cmd, ui.KeyP)
	if h.a.find.open || !h.tt.Focused("Find a file") {
		t.Fatalf("find open %v, field focused %v", h.a.find.open, h.tt.Focused("Find a file"))
	}
}
