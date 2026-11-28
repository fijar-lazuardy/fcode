package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSeededThreadAndSidebar(t *testing.T) {
	a := newApp(2000)
	tt := ui.NewTester(a.view, 1100, 760)
	if !tt.HasText("Thread 1") || !tt.HasText("Thread 5") {
		t.Fatalf("sidebar texts %q", tt.Texts())
	}
	if len(a.current().messages) != 2000 {
		t.Fatalf("seeded %d messages", len(a.current().messages))
	}
}

func TestEnterSendsShiftEnterBreaksLine(t *testing.T) {
	a := newApp(4)
	tt := ui.NewTester(a.view, 1100, 760)
	tt.Type("one")
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Type("two")
	if a.draft != "one\ntwo" {
		t.Fatalf("draft %q after Shift+Enter", a.draft)
	}
	tt.Key(0, ui.KeyEnter)
	th := a.current()
	sent := th.messages[len(th.messages)-2]
	if !sent.mine || sent.text != "one\ntwo" || a.draft != "" {
		t.Fatalf("sent %+v, draft %q", sent, a.draft)
	}
}
