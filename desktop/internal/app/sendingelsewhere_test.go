package app

import (
	"path/filepath"
	"testing"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// uploadingInT1 has the message "look" with a file on its way from thread t1,
// and thread t2 open.
func uploadingInT1(t *testing.T, more string) (h *harness, let chan struct{}, wait func()) {
	h = newHarness(t, true, nil)
	h.drafts = filepath.Join(t.TempDir(), "drafts")
	h.relaunch()
	h.shell([]state.Project{project}, []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "Fix the bug"}, {ID: "t2", ProjectID: "p1", Title: "Other"}}, 2)
	h.picked = []string{writeFile(t, "a.pdf", 1)}
	h.click("Attach files")
	h.write("look")
	started, let := h.holdUploads()
	wait = h.background()
	h.click("Send")
	<-started
	h.settle()
	h.a.opts.spawn = func(fn func()) { fn() }
	if more != "" {
		h.write(more)
	}
	h.a.choose(itemID("thread", envID, "t2"))
	h.settle()
	h.thread("t2", threadSnap{})
	return h, let, wait
}

func TestAnotherThreadSendsWhileOneUploads(t *testing.T) {
	h, let, wait := uploadingInT1(t, "")
	h.write("hello")
	h.click("Send")
	if sent := h.b.lastOfType("message.dispatch"); sent == nil || sent["threadId"] != "t2" || sent["text"] != "hello" {
		t.Fatalf("sent %v", sent)
	}
	let <- struct{}{}
	wait()
	if sent := h.b.lastOfType("message.dispatch"); sent["threadId"] != "t1" || sent["text"] != "look" || h.a.currentDrafts()[draftKeyT1].Text != "" {
		t.Fatalf("sent %v, drafts %v", sent, h.a.currentDrafts())
	}
}

func TestAMessageThatFailsElsewhereGoesBackToItsDraft(t *testing.T) {
	h, _, wait := uploadingInT1(t, "and more")
	h.write("mine")
	// Whatever is typed meanwhile, a crash loses neither text.
	if d, err := readDrafts(h.drafts); err != nil || d[draftKeyT1].Text != "look\n\nand more" || len(d[draftKeyT1].Files) != 1 {
		t.Fatalf("on disk %v, %v", d, err)
	}
	h.a.uploads[draftKeyT1].stop()
	wait()
	if got := h.a.draftText(draftKeyT1); got != "look\n\nand more" || len(h.attached(draftKeyT1)) != 1 {
		t.Fatalf("back in the draft: %q, %q", got, h.attached(draftKeyT1))
	}
	if got := h.a.draftText(envID + "/t2"); got != "mine" || h.a.sendErr != "" {
		t.Fatalf("the open thread has %q, says %q", got, h.a.sendErr)
	}
}

func TestADeletedThreadsMessageDoesNotComeBack(t *testing.T) {
	h, _, wait := uploadingInT1(t, "")
	stop := h.a.uploads[draftKeyT1].stop
	h.a.forgetDrafts(func(key string) bool { return key == draftKeyT1 })
	stop()
	wait()
	if d := h.a.currentDrafts(); len(d) != 0 {
		t.Fatalf("drafts %v", d)
	}
}
