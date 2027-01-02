package app

import (
	"errors"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

func replyItems(texts ...string) []any {
	items := []any{map[string]any{"id": "u1", "type": "user_message", "messageId": "m0", "text": "Go", "status": "completed"}}
	for i, text := range texts {
		id := string(rune('1' + i))
		items = append(items, map[string]any{"id": "a" + id, "type": "assistant_message", "messageId": "m" + id, "threadId": "t1", "text": text, "status": "completed"})
	}
	return items
}

// selectText drags over all of a text.
func (h *harness) selectText(text string) {
	h.t.Helper()
	r, ok := h.tt.Find(text)
	if !ok {
		h.t.Fatalf("no %q in %q", text, h.tt.Texts())
	}
	h.tt.Drag(ui.Point{X: r.X + 1, Y: r.Y + r.H/2}, ui.Point{X: r.X + r.W - 2, Y: r.Y + r.H/2})
	h.stale = true // a new view has no selection
	h.settle()
}

const quoteButton = "Quote in your message"

func TestQuoteAReplyWithAComment(t *testing.T) {
	h := openThread(t, threadSnap{items: replyItems("I would use **clamp** here.", "Another reply.")})
	h.hides(quoteButton)
	h.selectText("Go") // the user's own words are not a reply
	h.hides(quoteButton)
	h.selectText("I would use clamp here.")
	h.click(quoteButton)
	h.hides(quoteButton)
	if !h.tt.Focused("Comment on the quote") {
		t.Fatal("the comment does not have the focus")
	}
	h.tt.Type("Why not min?")
	h.key(0, ui.KeyEnter)
	if !h.tt.Focused("Message") {
		t.Fatal("Enter does not go on to the message")
	}
	h.snapshot("quote-draft")
	h.tt.Type("Explain, please.")
	h.key(0, ui.KeyEnter)

	text := h.b.lastOfType("message.dispatch")["text"].(string)
	quotes, rest := state.Citations(text)
	want := state.Citation{EnvironmentID: envID, ThreadID: "t1", MessageID: "m1", Text: "I would use clamp here.", Comment: "Why not min?"}
	if len(quotes) != 1 || quotes[0] != want || rest != "Explain, please." {
		t.Fatalf("sent %+v and %q", quotes, rest)
	}
	if h.tt.HasText("Why not min?") || len(h.a.quotes) > 0 {
		t.Fatal("the quote stayed in the composer")
	}

	items := append(replyItems("I would use **clamp** here."), map[string]any{"id": "u2", "type": "user_message", "messageId": "m9", "text": text, "status": "completed"})
	h.thread("t1", threadSnap{items: items})
	h.shows("Why not min?", "Explain, please.")
	h.hides("t3-citation", "Assistant quote")
	h.snapshot("quote-sent")
}

func TestAQuoteAloneCanBeSentAndSurvivesAFailure(t *testing.T) {
	h := openThread(t, threadSnap{items: replyItems("Only this.")})
	h.selectText("Only this.")
	h.click(quoteButton)
	h.b.reply["dispatch"] = func(map[string]any) (any, error) { return nil, errors.New("offline") }
	h.click("Send")
	h.shows("Not sent: offline")
	if len(h.a.quotes) != 1 {
		t.Fatal("the quote is lost")
	}
	delete(h.b.reply, "dispatch")
	h.click("Send")
	if text := h.b.lastOfType("message.dispatch")["text"].(string); !strings.HasPrefix(text, "[Assistant quote](") || len(h.a.quotes) != 0 {
		t.Fatalf("sent %q", text)
	}
	h.selectText("Only this.")
	h.click(quoteButton)
	h.click("Remove the quote")
	if len(h.a.quotes) != 0 {
		t.Fatal("still quoted")
	}
}

func TestQuotesSurviveARestart(t *testing.T) {
	h := newHarness(t, true, nil)
	h.drafts = t.TempDir()
	h.relaunch()
	h.thread("t1", threadSnap{items: replyItems("Keep me.")})
	h.selectText("Keep me.")
	h.click(quoteButton)
	h.tt.Type("Later")
	h.settle()
	h.a.Stop()
	h.relaunch()
	if q := h.a.quotes[envID+"/t1"]; len(q) != 1 || q[0].citation().Text != "Keep me." || q[0].citation().Comment != "Later" {
		t.Fatalf("restored %+v", q)
	}
}

func TestSelectingTextDoesNotShiftTimeline(t *testing.T) {
	h := openThread(t, threadSnap{items: replyItems("I would use **clamp** here.", "Another reply.")})
	before, ok := h.tt.Find("I would use clamp here.")
	if !ok {
		t.Fatal("reply text not found")
	}
	listBefore := h.a.refs.timeline.Bounds()
	h.selectText("I would use clamp here.")
	h.shows(quoteButton)
	after, ok := h.tt.Find("I would use clamp here.")
	if !ok {
		t.Fatal("reply text missing after selection")
	}
	listAfter := h.a.refs.timeline.Bounds()
	if after.Y != before.Y || listAfter.H != listBefore.H {
		t.Fatalf("selection shifted timeline: text Y %v -> %v, list H %v -> %v", before.Y, after.Y, listBefore.H, listAfter.H)
	}
	h.click(quoteButton)
	h.hides(quoteButton)
}
