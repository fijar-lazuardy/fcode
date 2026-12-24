package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

func (h *harness) at(want string) {
	h.t.Helper()
	got := map[int]string{pageNone: "nothing", pageThread: h.a.threadID, pageNewThread: "new " + h.a.projectID,
		pageSettings: h.a.settings.page, pageUsage: "usage", pageAddProject: "add project"}[h.a.page]
	if got != want {
		h.t.Fatalf("at %q, want %q", got, want)
	}
}

func historyHarness(t *testing.T) *harness {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "One"}, {ID: "t2", ProjectID: "p1", Title: "Two"}, {ID: "t3", ProjectID: "p1", Title: "Three"},
	}, 1)
	return h
}

func TestBackAndForward(t *testing.T) {
	h := historyHarness(t)
	h.key(ui.Cmd, ui.KeyBracketLeft)
	h.at("nothing")
	h.click("One")
	h.click("Two")
	h.openSettingsPage("Servers")
	h.key(ui.Cmd, ui.KeyBracketLeft)
	h.key(ui.Cmd, ui.KeyBracketLeft)
	h.at("t2")
	h.key(0, ui.KeyBack) // a mouse's side button
	h.at("t1")
	h.key(ui.Cmd, ui.KeyBracketLeft)
	h.at("t1")
	for _, want := range []string{"t2", "Appearance", "Servers", "Servers"} {
		h.key(0, ui.KeyForward)
		h.at(want)
	}

	h.key(ui.Cmd, ui.KeyBracketLeft)
	h.key(ui.Cmd, ui.KeyBracketLeft)
	h.at("t2")
	h.click("Three") // a new way forward
	h.key(ui.Cmd, ui.KeyBracketRight)
	h.at("t3")
	h.key(ui.Cmd, ui.KeyBracketLeft)
	h.at("t2")
}

// Adding a project is not a place to return to, but Back leaves it.
func TestBackFromAPassingPage(t *testing.T) {
	h := historyHarness(t)
	h.click("One")
	h.click("Two")
	h.click("Add project")
	h.at("add project")
	h.key(ui.Cmd, ui.KeyBracketLeft)
	h.at("t2")
	h.key(ui.Cmd, ui.KeyBracketRight)
	h.at("t2")
}

func TestBackSkipsWhatIsGone(t *testing.T) {
	h := historyHarness(t)
	h.click("One")
	h.click("Two")
	h.click("Three")
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "One"}, {ID: "t3", ProjectID: "p1", Title: "Three"}}, 2)
	h.key(ui.Cmd, ui.KeyBracketLeft)
	h.at("t1")
	// The open one goes too: Back from nothing has nowhere left but there.
	h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t3", ProjectID: "p1", Title: "Three"}}, 3)
	h.at("nothing")
	h.key(ui.Cmd, ui.KeyBracketLeft)
	h.at("nothing")
	h.key(ui.Cmd, ui.KeyBracketRight)
	h.at("t3")
}
