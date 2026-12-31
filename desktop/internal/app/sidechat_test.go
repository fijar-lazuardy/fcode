package app

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

var sideChatConfig = json.RawMessage(strings.Replace(twoModels, `"settings":{}`, `"settings":{},"environment":{"capabilities":{"sideChats":true}}`, 1))

func sideChat(id string) state.ThreadSummary {
	return state.ThreadSummary{ID: id, ProjectID: "p1", Title: "Side chat", Status: "idle",
		Lineage: state.Lineage{ParentThreadID: "t1", RelationshipToParent: "fork", SideChat: true}}
}

func openForSideChat(t *testing.T, snap threadSnap) *harness {
	h := newHarness(t, true, nil)
	h.b.opts.OnConfig(sideChatConfig)
	h.children(1)
	h.click("Fix the bug")
	h.thread("t1", snap)
	return h
}

// opened is the id of the side chat asked for, once the server lists it.
func (h *harness) opened() string {
	h.t.Helper()
	fork := h.b.lastOfType("thread.fork")
	if fork == nil {
		h.t.Fatal("no side chat was asked for")
	}
	id := fork["targetThreadId"].(string)
	h.children(2, sideChat(id))
	return id
}

func (h *harness) count(typ string) int {
	n := 0
	for _, s := range h.b.sent {
		if s.payload["type"] == typ {
			n++
		}
	}
	return n
}

// The answer to a fork can come before the shell lists it: opened then, the
// page would close at the next change, as if the thread were deleted.
func TestASideChatOpensFromARunningThreadAndLeadsBack(t *testing.T) {
	h := openForSideChat(t, threadSnap{runs: running, items: replyItems("On it.")})
	h.write("half a thought")
	h.menu("Fix the bug", "Start Side Chat")
	fork := h.b.lastOfType("thread.fork")
	if fork["sourceThreadId"] != "t1" || fork["sideChat"] != true || fork["sourcePoint"].(map[string]any)["type"] != "latest_stable" ||
		fork["createdBy"] != "user" || fork["creationSource"] != "web" || fork["commandId"] == "" {
		t.Fatalf("sent %v", fork)
	}
	if h.a.threadID != "t1" {
		t.Fatal("left before the side chat exists here")
	}
	id := h.opened()
	if h.a.threadID != id {
		t.Fatalf("on %q", h.a.threadID)
	}
	h.childStream(id, threadSnap{})
	h.shows("Side chat of “Fix the bug”", "is not added to it")
	h.snapshot("side-chat")
	h.resize(480, 360)
	h.snapshot("side-chat-small")
	box, ok := h.tt.Find("Message")
	if intro, found := h.tt.Find(sideChatText); !ok || !found || intro.Y+intro.H > box.Y || box.Y+box.H > 360 {
		t.Errorf("intro at %+v, message box at %+v", intro, box)
	}
	h.resize(1100, 760)
	h.write("What does clamp do?")
	h.key(0, ui.KeyEnter)
	if m := h.b.lastOfType("message.dispatch"); m["threadId"] != id || m["titleSeed"] != "What does clamp do?" {
		t.Fatalf("sent %v", m)
	}
	h.click("Back to Fix the bug")
	if h.a.threadID != "t1" || h.a.draftText(envID+"/t1") != "half a thought" {
		t.Fatalf("back on %q with %q written", h.a.threadID, h.a.draftText(envID+"/t1"))
	}
	h.snapshot("side-chat-parent")
}

func TestASelectionIsAskedAboutInASideChat(t *testing.T) {
	h := openForSideChat(t, threadSnap{items: replyItems("I would use clamp here.")})
	h.selectText("I would use clamp here.")
	h.snapshot("side-chat-selection")
	h.resize(480, 360)
	h.snapshot("side-chat-selection-small")
	h.resize(1100, 760)
	h.click("Ask in a side chat")
	id := h.opened()
	h.childStream(id, threadSnap{})
	h.tt.Type("Why?")
	h.settle()
	h.snapshot("side-chat-quote")
	h.resize(480, 360)
	h.snapshot("side-chat-quote-small")
	h.resize(1100, 760)
	if len(h.a.quotes[envID+"/t1"]) != 0 {
		t.Fatal("the quote is on the parent's draft too")
	}
	h.key(0, ui.KeyEnter)
	quotes, rest := state.Citations(h.b.lastOfType("message.dispatch")["text"].(string))
	if len(quotes) != 1 || quotes[0].ThreadID != "t1" || quotes[0].Text != "I would use clamp here." || rest != "Why?" {
		t.Fatalf("sent %+v and %q", quotes, rest)
	}
}

func TestAFailedSideChatSaysSoAndLosesNothing(t *testing.T) {
	h := openForSideChat(t, threadSnap{items: replyItems("I would use clamp here.")})
	h.write("half a thought")
	h.b.reply["dispatch"] = func(map[string]any) (any, error) { return nil, errors.New("offline") }
	h.selectText("I would use clamp here.")
	h.click("Ask in a side chat")
	h.shows("Side chat not started: offline", "Ask in a side chat")
	if h.a.threadID != "t1" || h.a.draftText(envID+"/t1") != "half a thought" {
		t.Fatalf("on %q with %q written", h.a.threadID, h.a.draftText(envID+"/t1"))
	}
	delete(h.b.reply, "dispatch")
	h.click("Ask in a side chat")
	h.hides("not started")
	if h.opened() != h.a.threadID {
		t.Fatal("cannot be tried again")
	}
}

// Each look at an empty side chat would leave one more in the parent's list.
func TestASideChatLeftEmptyIsDeletedButNotOneWithADraft(t *testing.T) {
	h := openForSideChat(t, threadSnap{})
	h.menu("Fix the bug", "Start Side Chat")
	id := h.opened()
	h.write("Why")
	h.click("Back to Fix the bug")
	if h.count("thread.delete") != 0 {
		t.Fatal("deleted with a draft in it")
	}
	h.a.choose(itemID("thread", envID, id))
	h.a.draft(envID + "/" + id).Set("")
	h.a.choose(itemID("thread", envID, id)) // to where one already is
	h.settle()
	if h.count("thread.delete") != 0 {
		t.Fatal("deleted while open")
	}
	h.click("Back to Fix the bug")
	h.settle()
	if d := h.b.lastOfType("thread.delete"); d["threadId"] != id || d["onlyIfUnused"] != true || h.count("thread.delete") != 1 {
		t.Fatalf("sent %v, %d in all", d, h.count("thread.delete"))
	}
}

// Work the user went on to must not be taken off the screen.
func TestASideChatDoesNotOpenOverAnotherPage(t *testing.T) {
	h := openForSideChat(t, threadSnap{})
	h.menu("Fix the bug", "Start Side Chat")
	h.a.openSettings()
	id := h.opened()
	if h.a.page != pageSettings {
		t.Fatalf("on page %d", h.a.page)
	}
	if d := h.b.lastOfType("thread.delete"); d == nil || d["threadId"] != id {
		t.Fatal("the unseen side chat stays behind")
	}
}

func TestSideChatsAreOfferedOnlyWhereTheServerMakesThem(t *testing.T) {
	sub := childOf("t1", "c1", "Helper", "completed", nil)
	far := parentThread
	far.DelegatedFrom = &struct{}{}
	old := parentThread
	old.ArchivedAt = ptr("2026-11-28T10:00:00Z")
	h := newHarness(t, true, nil)
	h.children(1, sideChat("s1"), sub)
	e := h.a.env(envID)
	if h.a.canSideChat(e, parentThread) {
		t.Error("offered on a server without them")
	}
	h.b.opts.OnConfig(sideChatConfig)
	h.settle()
	for name, th := range map[string]state.ThreadSummary{"side chat": sideChat("s1"), "subagent": sub, "remote task": far, "archived": old} {
		if h.a.canSideChat(e, th) {
			t.Errorf("offered on a %s", name)
		}
	}
	h.click("Fix the bug")
	entries := live(h.a, h.a.paletteEntries)()
	i := slices.IndexFunc(entries, func(p paletteEntry) bool { return p.ID == "side-chat" })
	if i < 0 {
		t.Fatal("not in the palette")
	}
	h.a.do(entries[i].run)()
	h.settle()
	if h.b.lastOfType("thread.fork")["sourceThreadId"] != "t1" {
		t.Fatal("the palette does not start one")
	}
}

// Quitting inside a side chat, or losing the connection, leaves no way to
// delete it there and then.
func TestAnEmptySideChatLeftByQuittingIsDeletedOnTheNextStart(t *testing.T) {
	again := func(h *harness, list ...state.ThreadSummary) {
		h.a.Stop()
		h.b, h.w = &fakeBackend{reply: h.b.reply}, &fakeWin{}
		h.start(nil)
		h.children(1, list...)
	}
	h := openForSideChat(t, threadSnap{})
	h.drafts = filepath.Join(t.TempDir(), "drafts")
	again(h)
	h.b.opts.OnConfig(sideChatConfig)
	h.click("Fix the bug")
	h.thread("t1", threadSnap{})
	h.menu("Fix the bug", "Start Side Chat")
	id := h.opened()
	h.write("Why")
	again(h, sideChat(id))
	if h.count("thread.delete") != 0 {
		t.Fatal("deleted with a draft in it")
	}

	h.a.draft(envID + "/" + id).Set("")
	h.a.choose(itemID("thread", envID, id))
	h.settle()
	h.b.opts.OnState(session.State{Kind: session.Offline})
	h.a.choose(itemID("thread", envID, "t1"))
	h.settle()
	if h.count("thread.delete") != 0 {
		t.Fatal("sent while offline")
	}
	h.b.reply["dispatch"] = func(map[string]any) (any, error) { return nil, session.ErrNotConnected }
	h.b.opts.OnState(session.State{Kind: session.Ready})
	h.settle()
	if h.count("thread.delete") != 1 {
		t.Fatalf("sent %d times", h.count("thread.delete"))
	}
	delete(h.b.reply, "dispatch")
	again(h, sideChat(id))
	if d := h.b.lastOfType("thread.delete"); d == nil || d["threadId"] != id || d["onlyIfUnused"] != true {
		t.Fatalf("sent %v", d)
	}
	again(h)
	if h.count("thread.delete") != 0 {
		t.Fatal("asked again after it was done")
	}
}
