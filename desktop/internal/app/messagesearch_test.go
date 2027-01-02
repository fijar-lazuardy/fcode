package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/auth"
	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

func messageReply(id string, at int, messageID, text string) map[string]any {
	m := asMap(reply(id, at, text, false))
	m["messageId"] = messageID
	return m
}

// messageHarness has a server that finds matches for any query.
func messageHarness(t *testing.T, matches ...map[string]any) *harness {
	h := paletteHarness(t)
	h.b.reply["orchestration.searchThreads"] = func(map[string]any) (any, error) { return map[string]any{"matches": matches}, nil }
	return h
}

func (h *harness) openPalette(query string) {
	h.t.Helper()
	h.tt.Key(ui.Cmd, ui.KeyK)
	h.settle()
	h.tt.Type(query)
	h.settle()
}

func (h *harness) messageRows() []string {
	var out []string
	for _, e := range live(h.a, h.a.paletteMessages)() {
		out = append(out, e.Title+": "+e.Detail)
	}
	return out
}

func walrusThread() []any {
	var items []any
	for i := range 40 {
		items = append(items, messageReply(fmt.Sprintf("i%d", i), i, fmt.Sprintf("m%d", i), fmt.Sprintf("Row %d mentions the walrus", i)))
	}
	return items
}

// The match is what the user looked for, so the thread opens there rather than
// at its end, with the words marked.
func TestMessageSearchOpensTheThreadAtTheMatch(t *testing.T) {
	h := messageHarness(t, map[string]any{"threadId": "t2", "messageId": "m5", "source": "assistant", "snippet": "Row 5 mentions the walrus", "quality": 1})
	h.stale = true // a view made anew is not scrolled
	h.openPalette("the walrus")
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if h.a.threadID != "t2" {
		t.Fatalf("opened %q", h.a.threadID)
	}
	h.thread("t2", threadSnap{items: walrusThread()})
	h.wantCount("6 of 40")
	h.wantInView("Row 5 mentions the walrus")
	if got := h.b.last("orchestration.searchThreads")["query"]; got != "the walrus" {
		t.Fatalf("searched for %q", got)
	}
}

func TestMessageSearchInTheOpenThread(t *testing.T) {
	h := messageHarness(t, map[string]any{"threadId": "t1", "messageId": "m5", "source": "assistant", "snippet": "Row 5 mentions the walrus"})
	h.stale = true
	h.thread("t1", threadSnap{items: walrusThread()})
	h.openPalette("walrus")
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	h.wantCount("6 of 40")
	h.wantInView("Row 5 mentions the walrus")
}

// The server searches a message as written. Words it does not show, such as a
// link's address, still lead to it, without a find bar that says "No matches".
func TestMessageSearchForWhatIsNotShown(t *testing.T) {
	items := walrusThread()
	items[5] = messageReply("i5", 5, "m5", "See [the page](https://example.com/zebra)")
	h := messageHarness(t, map[string]any{"threadId": "t2", "messageId": "m5", "source": "assistant", "snippet": "See https://example.com/zebra"})
	h.stale = true
	h.openPalette("zebra")
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	h.thread("t2", threadSnap{items: items})
	if h.a.find.open {
		t.Fatal("the find bar is open with nothing to find")
	}
	h.wantInView("See the page")
}

func TestMessageSearchRows(t *testing.T) {
	h := messageHarness(t,
		map[string]any{"threadId": "t3", "source": "assistant", "snippet": "a rewalrused part", "quality": 0.3, "messageCreatedAt": "2026-12-22T00:00:00Z"},
		map[string]any{"threadId": "t2", "source": "user", "snippet": strings.Repeat("filler ", 20) + "then the walrus came", "quality": 1, "messageCreatedAt": "2026-12-01T00:00:00Z"},
		map[string]any{"threadId": "gone", "source": "user", "snippet": "walrus", "quality": 1},
	)
	h.openPalette("walrus")
	want := []string{"Landing page: You: …filler filler then the walrus came", "Newer work: a rewalrused part"}
	if got := h.messageRows(); !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	if !h.tt.HasText("then the walrus came") {
		t.Fatalf("not shown: %q", h.tt.Texts())
	}
	h.snapshot("message-search")
}

// A thread found by its name is listed once, and before those only their
// messages find: Enter goes to it.
func TestMessageSearchComesAfterNames(t *testing.T) {
	h := messageHarness(t,
		map[string]any{"threadId": "t2", "source": "assistant", "snippet": "the landing", "quality": 1},
		map[string]any{"threadId": "t3", "source": "assistant", "snippet": "after landing", "quality": 1},
	)
	h.openPalette("landing")
	if got := h.messageRows(); len(got) != 1 || !strings.HasPrefix(got[0], "Newer work") {
		t.Fatalf("rows %q", got)
	}
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if h.a.threadID != "t2" || h.a.find.open {
		t.Fatalf("opened %q, find %v", h.a.threadID, h.a.find.open)
	}
}

func TestMessageSearchSaysWhenItFails(t *testing.T) {
	h := paletteHarness(t)
	h.b.reply["orchestration.searchThreads"] = func(map[string]any) (any, error) { return nil, errors.New("busy") }
	h.openPalette("walrus")
	if !h.tt.HasText("Could not search messages on box") {
		t.Fatalf("not said: %q", h.tt.Texts())
	}
}

// The server refuses a single character, and an empty palette asks nothing.
func TestMessageSearchNeedsTwoCharacters(t *testing.T) {
	h := messageHarness(t)
	h.openPalette("w")
	if h.b.last("orchestration.searchThreads") != nil {
		t.Fatal("searched for one character")
	}
}

func TestMultiServerMessageSearchShowsServerOnce(t *testing.T) {
	h := messageHarness(t, map[string]any{"threadId": "t2", "messageId": "m1", "source": "assistant", "snippet": "found the walrus", "quality": 1})
	box := h.b
	h.b = &fakeBackend{reply: map[string]func(map[string]any) (any, error){
		"orchestration.searchThreads": func(map[string]any) (any, error) { return map[string]any{"matches": []any{}}, nil },
	}}
	h.a.addEnv(auth.Credential{EnvironmentID: "env-2", Label: "laptop", HTTPBase: "http://laptop:3773"})
	h.b.opts.OnState(session.State{Kind: session.Ready})
	h.shell([]state.Project{{ID: "p1", Title: "Site"}}, nil, 1)
	h.b = box

	h.openPalette("walrus")
	entries := live(h.a, h.a.paletteMessages)()
	if len(entries) != 1 {
		t.Fatalf("got %d entries, want 1", len(entries))
	}
	e := entries[0]
	if strings.Contains(e.snippet, "box") {
		t.Fatalf("snippet duplicated server label: %q", e.snippet)
	}
	if !strings.Contains(e.right, "box") {
		t.Fatalf("right label missing server name: %q", e.right)
	}
	if got := strings.Count(e.snippet+"|"+e.right, "box"); got != 1 {
		t.Fatalf("expected server label once across snippet+right, got %d (%q / %q)", got, e.snippet, e.right)
	}
}
