package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/fijar-lazuardy/lokal/desktop/internal/rpc"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

func undoHarness(t *testing.T, th state.ThreadSummary) *harness {
	h := newHarness(t, true, nil)
	th.ID, th.ProjectID, th.Title = "t1", "p1", "Fix the bug"
	h.shell([]state.Project{project}, []state.ThreadSummary{th}, 1)
	h.stale = true // a new view does not have the toast
	return h
}

func TestUndoRestoresTheThread(t *testing.T) {
	later, past := "2999-01-01T00:00:00.000Z", "2020-01-01T00:00:00.000Z"
	for _, tc := range []struct {
		name   string
		thread state.ThreadSummary
		menu   []string
		toast  string
		want   []string
	}{
		{"archive", state.ThreadSummary{}, []string{"Archive"}, "Archived", []string{"thread.unarchive"}},
		{"snooze", state.ThreadSummary{}, []string{"Snooze", snoozeHour()}, "Snoozed", []string{"thread.unsnooze"}},
		{"unpin", state.ThreadSummary{PinnedAt: &past, SnoozedUntil: &later}, []string{"Unpin"}, "Unpinned", []string{"thread.pin", "thread.snooze"}},
		{"settle", state.ThreadSummary{ActiveOrderKey: ptr("a5")}, []string{"Settle"}, "Settled", []string{"thread.unsettle", "thread.active.reorder"}},
		{"settle pinned", state.ThreadSummary{PinnedAt: &past, PinOrderKey: ptr("k"), SnoozedUntil: &past}, []string{"Settle"}, "Settled", []string{"thread.unsettle", "thread.pin"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := undoHarness(t, tc.thread)
			h.menu("Fix the bug", tc.menu...)
			h.shows(tc.toast + " “Fix the bug”")
			before := len(h.commands())
			h.click("Undo")
			if got := h.commands()[before:]; !slices.Equal(got, tc.want) {
				t.Fatalf("sent %q, want %q", got, tc.want)
			}
			if pin := h.b.lastOfType("thread.pin"); tc.thread.PinOrderKey != nil && pin["orderKey"] != "k" {
				t.Fatalf("pinned elsewhere: %v", pin)
			}
			h.hides("Undo")
		})
	}
}

func TestALaterActionDropsTheUndo(t *testing.T) {
	h := undoHarness(t, state.ThreadSummary{})
	h.menu("Fix the bug", "Archive")
	h.menu("Fix the bug", "Pin")
	h.hides("Undo")
}

func TestAFailedActionOffersNoUndoAndAFailedUndoSaysSo(t *testing.T) {
	h := undoHarness(t, state.ThreadSummary{ActiveOrderKey: ptr("a5")})
	fail := func(map[string]any) (any, error) {
		return nil, &rpc.FailError{Tag: "OrchestrationError", Message: "Busy."}
	}
	h.b.reply["dispatch"] = fail
	h.menu("Fix the bug", "Settle")
	h.hides("Undo")
	delete(h.b.reply, "dispatch")
	h.menu("Fix the bug", "Settle")
	h.b.reply["dispatch"] = fail
	h.click("Undo")
	h.shows("Not undone: Busy.")
	if h.b.lastOfType("thread.active.reorder") != nil {
		t.Fatal("went on after a failed step")
	}
}

func TestCopyLink(t *testing.T) {
	h := undoHarness(t, state.ThreadSummary{})
	h.menu("Fix the bug", "Copy Thread Link")
	if got := h.tt.Clipboard(); got != "lokal://threads/env-1/t1" {
		t.Fatalf("copied %q", got)
	}
	if got := state.LinkSegment("thread:a.b"); got != "thread%3Aa%2Eb" {
		t.Fatalf("escaped as %q", got)
	}
	h = undoHarness(t, state.ThreadSummary{BranchPullRequest: &state.LinkedPR{Number: 7, URL: "https://github.com/o/r/pull/7"}})
	h.click("Fix the bug")
	h.a.RunCommand(CmdCopyReference)
	h.settle()
	if got := h.tt.Clipboard(); !strings.HasSuffix(got, "/pull/7") {
		t.Fatalf("copied %q", got)
	}
}

func TestUndoingAnArchiveOpensTheThreadAgain(t *testing.T) {
	for _, elsewhere := range []bool{false, true} {
		h := undoHarness(t, state.ThreadSummary{})
		th := state.ThreadSummary{ID: "t1", ProjectID: "p1", Title: "Fix the bug"}
		h.click("Fix the bug")
		h.menu("Fix the bug", "Archive")
		h.shell([]state.Project{project}, nil, 2)
		h.at("nothing")
		h.click("Undo")
		h.at("nothing") // until the server lists it
		want := "t1"
		if elsewhere {
			h.click("Usage")
			want = "usage"
		}
		h.shell([]state.Project{project}, []state.ThreadSummary{th}, 3)
		h.at(want)
	}
}

func TestOpenThreadLink(t *testing.T) {
	h := undoHarness(t, state.ThreadSummary{})
	for _, scheme := range []string{"lokal", "lokal-dev", "lokal-preview", "fcode", "fcode-dev", "fcode-preview", "t3code", "t3code-dev", "t3code-preview"} {
		h.a.threadID = ""
		h.a.page = pageNone
		h.a.OpenLink(scheme + "://threads/env%2D1/t1")
		h.settle()
		if h.a.threadID != "t1" || h.a.page != pageThread {
			t.Fatalf("%s: opened %q on page %v", scheme, h.a.threadID, h.a.page)
		}
	}
	h.a.OpenLink("lokal://threads/elsewhere/t9")
	h.settle()
	h.shows("That thread is on a server this computer is not paired with.")
	if h.a.threadID != "t1" || h.a.page != pageThread {
		t.Fatalf("an unknown server moved to %q on page %v", h.a.threadID, h.a.page)
	}
}
