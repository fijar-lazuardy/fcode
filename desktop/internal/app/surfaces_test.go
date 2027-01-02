package app

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

func (h *harness) focusedName() string {
	for _, info := range h.tt.AccessAll() {
		if info.Focused {
			return info.Name
		}
	}
	return ""
}

// A failure without a row and a limit: the failure shows first, and the limit
// once the failure is dismissed.
func TestOnlyOneMessageStaysAtATime(t *testing.T) {
	h := failedThread(t, state.ThreadSummary{LastError: "Overloaded."})
	h.b.opts.OnConfig(limitsConfig(95))
	h.settle()
	h.shows("The last run failed")
	h.hides("of its session limit")
	h.snapshot("notice-failure")
	h.click("Dismiss")
	h.hides("The last run failed")
	h.shows("of its session limit")
	h.snapshot("notice-limit")
	h.click("Dismiss")
	h.hides("of its session limit")
}

// With a row in the chat, the failure is said there and not above it too.
func TestAFailureIsSaidOnce(t *testing.T) {
	why := state.ThreadSummary{LastError: "Overloaded.", LastErrorClass: "transport_error", LastErrorCode: "529"}
	h := failedThread(t, why, errorRow("r1", "Overloaded."))
	// A message above the chat could be dismissed, and would repeat the card.
	h.hides("Dismiss")
	if n := strings.Count(strings.Join(h.tt.Texts(), "\n"), "Error code: 529."); n != 1 {
		t.Fatalf("said %d times: %q", n, h.tt.Texts())
	}
	h.shows("The last run failed: no connection to the provider", "Overloaded.", "Error code: 529.")
	h.look("card-error") // once the list has scrolled to the end
}

func TestAShortMessageStaysClearOfTheMessageBox(t *testing.T) {
	const long = "A longer message, about something that did not work on the server, which takes more than one line."
	for _, tc := range []struct {
		name        string
		w, h        float32
		text, lines int
	}{{"wide", 1100, 760, 1, 1}, {"small", 480, 360, len(textSizes) - 1, 3}} {
		t.Run(tc.name, func(t *testing.T) {
			h := openThread(t, threadSnap{})
			h.a.setTextSize(tc.text)
			h.resize(tc.w, tc.h)
			h.tt.MoveTo(ui.Point{X: 2, Y: 2})
			h.stale = true // a new view does not have the message
			h.a.say("Thread link copied")
			h.a.changed()
			h.settle()
			h.a.fail(long)
			h.a.changed()
			h.settle()
			older := h.bounds("Thread link copied")
			newest, ok := h.tt.AccessByRole(ui.RoleStatus, long)
			// The small window has no room for the second yet.
			if ok != (tc.name == "wide") {
				t.Fatalf("the long message shows %v", ok)
			}
			if !ok {
				h.snapshot("message-short-small")
				h.tt.Advance(messageTime)
				h.flush()
				newest, ok = h.tt.AccessByRole(ui.RoleStatus, long)
				if !ok {
					t.Fatal("the long message never shows")
				}
			} else {
				if newest.Bounds.Y > older.Y {
					t.Fatalf("older message at %v, newest %v above it", older, newest.Bounds)
				}
				h.snapshot("message-short")
			}
			b, box := newest.Bounds, h.bounds("Message")
			if b.Y+b.H > box.Y || b.X < 0 || b.X+b.W > tc.w {
				t.Fatalf("message %v reaches the box %v or leaves the window", b, box)
			}
		})
	}
}

// messages returns those of added that show, which must be whole and clear of
// the top bar and the message box.
func (h *harness) messages(added ...ui.Toast) (shown []string) {
	h.t.Helper()
	box := h.bounds("Message")
	for _, toast := range added {
		at, ok := h.tt.AccessByRole(ui.RoleStatus, toast.Title)
		if !ok {
			continue
		}
		b := at.Bounds
		if b.H < 48*textScale.Peek()-0.5 || b.Y < 56*textScale.Peek()+8-0.5 || b.Y+b.H > box.Y+0.5 || b.X < 0 || b.X+b.W > h.width {
			h.t.Errorf("%q is cut: %v, message box %v", toast.Title, b, box)
		}
		shown = append(shown, toast.Title)
	}
	return shown
}

// show adds short messages one by one, as the app does.
func (h *harness) show(added ...ui.Toast) {
	h.t.Helper()
	for _, toast := range added {
		if toast.ID == "" {
			toast.ID = toast.Title
		}
		h.a.showMessage(toast)
		h.tt.Frame()
		h.messages(toast) // no strip in the first frame either
		h.settle()
	}
}

// watchMessages passes time until none shows, and returns the order in which
// they showed and how long each did.
func (h *harness) watchMessages(most int, added ...ui.Toast) (order []string, lasted map[string]time.Duration) {
	h.t.Helper()
	since := map[string]time.Time{}
	lasted = map[string]time.Duration{}
	for range 500 {
		now, showing := h.tt.Now(), h.messages(added...)
		if len(showing) > most {
			h.t.Fatalf("showing %q in the room for %d", showing, most)
		}
		for title, from := range since {
			if !slices.Contains(showing, title) {
				lasted[title] = now.Sub(from)
				delete(since, title)
			}
		}
		for _, title := range showing {
			if _, ok := since[title]; !ok {
				since[title] = now
				order = append(order, title)
			}
		}
		h.tt.Advance(100 * time.Millisecond)
	}
	return order, lasted
}

// smallThread is a thread in the smallest window with the largest text, with no
// pointer on a message to stop its time.
func smallThread(t *testing.T) *harness {
	h := openThread(t, threadSnap{})
	h.a.setTextSize(len(textSizes) - 1)
	h.resize(480, 360)
	h.tt.MoveTo(ui.Point{X: 2, Y: 2})
	h.stale = true // a new view does not have the messages
	return h
}

// Only as many show as there is room for. The others wait in order, and get all
// their time, an Undo's too, once they show.
func TestShortMessagesWaitForRoom(t *testing.T) {
	const long = "Could not start: a scheduled task with a rather long name, which the server did not take."
	for _, tc := range []struct {
		name  string
		added []ui.Toast // oldest first
	}{
		{"two", []ui.Toast{{Title: "Thread link copied", Timeout: messageTime}, {Title: long, Timeout: messageTime}}},
		{"undo first", []ui.Toast{{Title: "Settled “Fix the bug”", Action: "Undo", Timeout: undoTime}, {Title: "Copied", Timeout: messageTime}, {Title: long, Timeout: messageTime}}},
		{"undo between", []ui.Toast{{Title: "Copied", Timeout: messageTime}, {Title: "Settled “Fix the bug”", Action: "Undo", Timeout: undoTime}, {Title: "Thread link copied", Timeout: messageTime}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := smallThread(t)
			h.tt.UseScreenReader()
			h.show(tc.added...)
			h.tt.Advance(100 * time.Millisecond)
			h.snapshot("message-small-" + strings.ReplaceAll(tc.name, " ", "-"))
			order, lasted := h.watchMessages(1, tc.added...)
			var want []string
			for _, toast := range tc.added {
				want = append(want, toast.Title)
				if d := lasted[toast.Title]; d < toast.Timeout-300*time.Millisecond {
					t.Errorf("%q showed for %v of %v", toast.Title, d, toast.Timeout)
				}
			}
			if !slices.Equal(order, want) {
				t.Errorf("showed %q, want %q", order, want)
			}
			if said := h.tt.Announcements(); !slices.Equal(said, want) {
				t.Errorf("said %q, want %q", said, want)
			}
		})
	}
}

func numbered(n int) (added []ui.Toast, titles []string) {
	for i := range n {
		title := "Message " + strconv.Itoa(i+1)
		added = append(added, ui.Toast{Title: title, Timeout: messageTime})
		titles = append(titles, title)
	}
	return added, titles
}

func TestNoShortMessageIsLostInALargeWindow(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.tt.MoveTo(ui.Point{X: 2, Y: 2})
	h.stale = true
	added, want := numbered(5)
	h.show(added...)
	if got := h.messages(added...); !slices.Equal(got, want[:3]) {
		t.Fatalf("showing %q", got)
	}
	h.snapshot("message-three")
	order, lasted := h.watchMessages(3, added...)
	if !slices.Equal(order, want) {
		t.Errorf("showed %q", order)
	}
	for _, title := range want {
		if d := lasted[title]; d < messageTime-300*time.Millisecond {
			t.Errorf("%q showed for %v", title, d)
		}
	}
}

// A new message with the ID of another takes its place, shown or waiting.
func TestAShortMessageWithTheSameIDTakesItsPlace(t *testing.T) {
	h := smallThread(t)
	added := []ui.Toast{
		{ID: "a", Title: "First", Timeout: messageTime}, {ID: "b", Title: "Second", Timeout: messageTime},
		{ID: "c", Title: "Third", Timeout: messageTime},
		{ID: "b", Title: "Second again", Timeout: messageTime}, {ID: "a", Title: "First again", Timeout: messageTime},
	}
	h.show(added...)
	order, _ := h.watchMessages(1, added...)
	if want := []string{"First again", "Second again", "Third"}; !slices.Equal(order, want) {
		t.Errorf("showed %q, want %q", order, want)
	}
}

func TestAnUndoTakenBackNeverShows(t *testing.T) {
	h := smallThread(t)
	closed := 0
	added := []ui.Toast{
		{Title: "Copied", Timeout: messageTime},
		{ID: "undo|" + envID + "/t1", Title: "Settled", Action: "Undo", Timeout: undoTime, OnClose: func() { closed++ }},
		{Title: "Thread link copied", Timeout: messageTime},
	}
	h.show(added...)
	h.a.dropUndo(h.a.env(envID), "thread.archive", "t1")
	h.settle()
	order, _ := h.watchMessages(1, added...)
	if want := []string{"Copied", "Thread link copied"}; !slices.Equal(order, want) || closed != 1 {
		t.Errorf("showed %q, want %q; closed %d times", order, want, closed)
	}
}

func TestShortMessagesSurviveAShrinkingWindow(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.tt.MoveTo(ui.Point{X: 2, Y: 2})
	h.stale = true
	h.tt.UseScreenReader()
	added, want := numbered(3)
	added[2].Action, added[2].Timeout = "Undo", undoTime
	undone := 0
	added[2].OnAction = func() { undone++ }
	h.show(added...)
	h.a.setTextSize(len(textSizes) - 1)
	h.resize(480, 360)
	if got := h.messages(added...); !slices.Equal(got, want[:1]) {
		t.Fatalf("showing %q", got)
	}
	h.snapshot("message-shrunk")
	h.tt.Advance(2*messageTime + 100*time.Millisecond)
	h.flush()
	if got := h.messages(added...); !slices.Equal(got, want[2:]) {
		t.Fatalf("showing %q", got)
	}
	h.click("Undo")
	if undone != 1 || len(h.messages(added...)) != 0 {
		t.Fatalf("undone %d times, showing %q", undone, h.messages(added...))
	}
	if said := h.tt.Announcements(); !slices.Equal(said, want) {
		t.Errorf("said %q", said)
	}
}

// The pointer on a message stops its time, and the gaps between them let it
// through to what is under them.
func TestThePointerOnShortMessages(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.tt.MoveTo(ui.Point{X: 2, Y: 2})
	h.stale = true
	added, want := numbered(2)
	h.show(added...)
	at := h.bounds(want[0])
	h.tt.MoveTo(ui.Point{X: at.X + 4, Y: at.Y + 4})
	h.tt.Advance(3 * messageTime)
	h.flush()
	if got := h.messages(added...); len(got) != 2 {
		t.Fatalf("showing %q", got)
	}
	h.tt.MoveTo(ui.Point{X: at.X + 4, Y: at.Y - 4})
	h.tt.Advance(messageTime + time.Second)
	h.flush()
	if got := h.messages(added...); len(got) != 0 {
		t.Errorf("the gap stops the time of %q", got)
	}
}

func TestShortMessagesLeaveAfterFiveSeconds(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.stale = true // a new view does not have the message
	h.a.say("Thread link copied")
	h.a.changed()
	h.settle()
	h.shows("Thread link copied")
	h.tt.Advance(messageTime - time.Second)
	h.flush()
	h.shows("Thread link copied")
	h.tt.Advance(2 * time.Second)
	h.flush()
	h.hides("Thread link copied")
}

// Cancel has the first focus of a delete question, and both ways out give the
// focus back to what opened it.
func TestADeleteQuestionGivesTheFocusBack(t *testing.T) {
	for _, leave := range []string{"Enter", "Escape"} {
		h := openTasks(t, scheduled("a", "Triage", nil))
		h.click("Delete…")
		h.snapshot("dialog-delete")
		if got := h.focusedName(); got != "Cancel" {
			t.Fatalf("%s: focus on %q", leave, got)
		}
		if leave == "Enter" {
			h.key(0, ui.KeyEnter)
		} else {
			h.key(0, ui.KeyEscape)
		}
		if h.a.asking.open.Peek() || h.b.last("scheduledTasks.delete") != nil {
			t.Fatalf("%s: still asking, or deleted", leave)
		}
		if got := h.focusedName(); got != "Delete…" {
			t.Fatalf("%s: focus on %q", leave, got)
		}
	}
}

func TestEveryDeleteQuestionFitsASmallWindow(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.a.setTextSize(len(textSizes) - 1)
	h.resize(480, 360)
	h.a.askDelete("Remove project?", "Remove “"+longName+"”? This can't be undone.\n\nDeleted: all its threads, also archived ones, with their messages and attachments. Agents at work in them stop.\n\nKept: the folder and everything in it.", "Remove project", nil, func() {})
	h.a.changed()
	h.settle()
	h.withinWindow(480)
	for _, label := range []string{"Cancel", "Remove project"} {
		if b := h.bounds(label); b.Y < 0 || b.Y+b.H > 360 {
			t.Fatalf("%s is at %v", label, b)
		}
	}
	h.snapshot("dialog-delete-small")
}

func TestDisconnectingATrackerAsksFirst(t *testing.T) {
	h := newHarness(t, true, nil)
	h.b.reply["issueTrackers.list"] = func(map[string]any) (any, error) {
		return map[string]any{"trackers": []any{map[string]any{"tracker": "linear", "displayName": "Linear", "connected": true, "account": "a@b.c"}}}, nil
	}
	h.shell([]state.Project{project}, nil, 1)
	h.openSettingsPage(issueTrackerPage)
	h.click("Disconnect…")
	if h.b.last("issueTrackers.connect") != nil {
		t.Fatal("disconnected without asking")
	}
	h.click("Cancel")
	h.click("Disconnect…")
	h.click("Disconnect")
	if p := h.b.last("issueTrackers.connect"); p["tracker"] != "linear" || p["token"] != nil {
		t.Fatalf("sent %v", p)
	}
}

func TestMetersAndTheirWords(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, nil, 1)
	h.b.opts.OnConfig(usageConfig(limitsProvider("claude", "claudeAgent", "Claude", "a@b.c", map[string]any{
		"checkedAt": "2026-12-22T01:00:00Z", "windows": []any{
			usageWindow("low", "session", "Session", 42, 188*time.Minute, 300),
			usageWindow("high", "weekly", "Weekly", 84, 52*time.Hour, 10080),
			usageWindow("full", "weekly", "Weekly · Opus", 97, 12*time.Hour, 10080),
		}})))
	h.click("Usage")
	h.shows("Will last until the reset", "May run out early", "Resets in 3h 8m")
	h.look("meters")
}

func TestEmptyPageAndItsButton(t *testing.T) {
	h := newHarness(t, true, nil)
	h.shell([]state.Project{project}, nil, 1)
	h.shows("No thread open", "Pick a thread, or start one under a project.", "New thread")
	h.look("empty-thread")
}

func TestCardsInTheChat(t *testing.T) {
	h := openThread(t, approval("pending",
		map[string]any{"decision": "decline", "label": "Decline"},
		map[string]any{"decision": "acceptForSession", "label": "Allow for this session"},
		map[string]any{"decision": "accept", "label": "Allow once"}))
	h.look("card-approval")
	h = openThread(t, asks())
	h.look("card-question")
	h = openThread(t, threadSnap{items: []any{reply("m1", 1, "Read it:\n\n```go\nsize := threadSize.Get()\n```", false)}})
	h.look("card-code")
}

// An unpaired server is not locked, so what closes a question about one of its
// things must ask that before it reads anything of it.
func TestAQuestionAsksFirstWhetherItsServerIsStillPaired(t *testing.T) {
	found := 0
	files, _ := filepath.Glob("*.go")
	for _, name := range files {
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		n, early := serverQuestions(t, name, string(src))
		found += n
		for _, at := range early {
			t.Errorf("%s: reads the server before a.unpaired", at)
		}
	}
	if found < 7 {
		t.Fatalf("found %d questions", found)
	}
}

func TestTheServerIsKnownByWhatItIsNotByItsName(t *testing.T) {
	n, early := serverQuestions(t, "x.go", `package app
func (a *App) ask(q *deleteQuestion, host *Env) {
	q.closeWhen(func() bool { return a.unpaired(host) || host.gone() })
	q.closeWhen(func() bool { return host.gone() })
	srv := a.env("id")
	q.closeWhen(func() bool { return srv.gone() || a.unpaired(srv) })
	for _, one := range a.envs {
		q.closeWhen(func() bool { return one.gone() })
	}
}`)
	if n != 4 || len(early) != 3 {
		t.Fatalf("%d questions, early %v", n, early)
	}
}

// serverQuestions returns how many closeWhen functions of src read a server,
// and where those are that do so before asking a.unpaired about it.
func serverQuestions(t *testing.T, name, src string) (found int, early []token.Position) {
	t.Helper()
	fs := token.NewFileSet()
	file, err := parser.ParseFile(fs, name, src, 0)
	if err != nil {
		t.Fatal(err)
	}
	// A server is a variable declared *Env, or taken from a.env or a.envs.
	server := func(o *ast.Object) bool {
		if o == nil {
			return false
		}
		switch d := o.Decl.(type) {
		case *ast.Field:
			return types.ExprString(d.Type) == "*Env"
		case *ast.AssignStmt:
			if u, ok := d.Rhs[0].(*ast.UnaryExpr); ok && u.Op == token.RANGE {
				return types.ExprString(u.X) == "a.envs"
			}
			return strings.HasPrefix(types.ExprString(d.Rhs[0]), "a.env(")
		}
		return false
	}
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "closeWhen" {
			return true
		}
		fn, ok := call.Args[0].(*ast.FuncLit)
		if !ok {
			return true
		}
		// The first use of the server must be that very question.
		var asked, used token.Pos
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.CallExpr:
				if types.ExprString(x.Fun) == "a.unpaired" && !asked.IsValid() {
					asked = x.Args[0].Pos()
				}
			case *ast.Ident:
				if server(x.Obj) && !used.IsValid() {
					used = x.Pos()
				}
			}
			return true
		})
		if used.IsValid() {
			found++
			if used != asked {
				early = append(early, fs.Position(fn.Pos()))
			}
		}
		return true
	})
	return found, early
}

// threadWithAChild is a thread, one read only, and a window too low for three
// messages above a tall message box.
func threadWithAChild(t *testing.T) *harness {
	h := newHarness(t, true, nil)
	sub := childOf("t1", "c1", "Read the logs", "completed", nil)
	sub.CreationSource = "provider"
	h.shell([]state.Project{project}, []state.ThreadSummary{
		{ID: "t1", ProjectID: "p1", Title: "Fix the bug"}, {ID: "t2", ProjectID: "p1", Title: "Add a test"}, sub}, 1)
	h.resize(1100, 520)
	h.tt.MoveTo(ui.Point{X: 2, Y: 2})
	h.stale = true // a new view does not have the messages
	return h
}

var threeTall = []ui.Toast{
	{Title: strings.Repeat("A long message about what went wrong. ", 5) + "1", Timeout: -1},
	{Title: strings.Repeat("A long message about what went wrong. ", 5) + "2", Timeout: -1},
	{Title: strings.Repeat("A long message about what went wrong. ", 5) + "3", Timeout: -1},
}

func (h *harness) showThread(id string) {
	h.a.choose(itemID("thread", envID, id))
	h.settle()
	h.thread(id, threadSnap{})
}

// openAndType opens a thread, as a click does, and fills its message box with
// frames only: settle notes a change, which a frame and typing need not.
func (h *harness) openAndType(id string) {
	h.t.Helper()
	h.a.do(func() { h.a.choose(itemID("thread", envID, id)) })()
	h.tt.Frame()
	if err := h.tt.Click("Message"); err != nil {
		h.t.Fatal(err)
	}
	h.tt.Type(strings.Repeat("A long line of the message. ", 60))
	h.tt.Frame()
}

// showAll shows messages, with frames only.
func (h *harness) showAll(added []ui.Toast) {
	h.t.Helper()
	for _, toast := range added {
		toast.ID = toast.Title
		h.a.showMessage(toast)
		h.tt.Frame()
		h.tt.Frame()
	}
}

func TestShortMessagesFollowTheMessageBox(t *testing.T) {
	for _, from := range []string{"settings", "empty page", "another thread"} {
		t.Run(from, func(t *testing.T) {
			h := threadWithAChild(t)
			switch from {
			case "settings":
				h.a.openSettings()
				h.settle()
			case "another thread":
				h.showThread("t2")
			}
			h.openAndType("t1")
			h.showAll(threeTall)
			if got := h.messages(threeTall...); len(got) != 1 {
				t.Errorf("%d show above the tall box", len(got))
			}
		})
	}
}

// A box that grows sends back what no longer fits above it.
func TestAGrowingMessageBoxSendsMessagesBack(t *testing.T) {
	h := threadWithAChild(t)
	h.showThread("t1")
	h.show(threeTall...)
	short := len(h.messages(threeTall...))
	h.showThread("t2")
	h.openAndType("t1")
	h.tt.Frame()
	if got := h.messages(threeTall...); short < 2 || len(got) != 1 {
		t.Fatalf("%d showed, then %d above the tall box", short, len(got))
	}
}

func TestAThreadWithoutAMessageBoxHasAllTheRoom(t *testing.T) {
	h := threadWithAChild(t)
	h.openAndType("t1")
	h.showAll(threeTall)
	h.a.choose(itemID("thread", envID, "c1"))
	h.settle()
	h.thread("c1", threadSnap{})
	if _, ok := h.tt.AccessNamed("Message"); ok {
		t.Fatal("the read-only thread has a message box")
	}
	for _, toast := range threeTall {
		if _, ok := h.tt.AccessByRole(ui.RoleStatus, toast.Title); !ok {
			t.Errorf("%q waits for a box that is gone", toast.Title)
		}
	}
}

func TestAWaitingMessageIsSaidWhenItShows(t *testing.T) {
	h := smallThread(t)
	h.tt.UseScreenReader()
	h.show(ui.Toast{Title: "Copied", Timeout: messageTime}, ui.Toast{ID: "undo", Title: "Settled", Action: "Undo", Timeout: undoTime},
		ui.Toast{ID: "b", Title: "Draft", Timeout: messageTime}, ui.Toast{ID: "b", Title: "Final", Timeout: messageTime})
	if got := h.tt.Announcements(); !slices.Equal(got, []string{"Copied"}) {
		t.Fatalf("said %q while the others wait", got)
	}
	h.a.closeMessage("undo")
	h.tt.Advance(messageTime + 100*time.Millisecond)
	h.flush()
	if got := h.tt.Announcements(); !slices.Equal(got, []string{"Final"}) {
		t.Fatalf("said %q", got)
	}
}

func TestAMessageSentBeforeTheViewShowsOnceItMounts(t *testing.T) {
	h := newHarness(t, true, nil)
	closed := 0
	h.beforeStart = func(a *App) {
		a.showMessage(ui.Toast{ID: "early", Title: "Early", Timeout: -1})
		a.showMessage(ui.Toast{ID: "gone", Title: "Taken back", Timeout: -1, OnClose: func() { closed++ }})
		a.closeMessage("gone")
		a.say("Said early")
	}
	h.start(nil)
	h.flush()
	h.shows("Early", "Said early")
	h.hides("Taken back")
	if closed != 1 {
		t.Fatalf("closed %d times", closed)
	}

	// With nothing after it to note a change.
	a := New(h.a.opts)
	a.win = h.w
	a.say("Said and left")
	h.a, h.tt = a, ui.NewTester(a.View, h.width, h.height)
	h.tt.Frame()
	h.flush()
	h.shows("Said and left")
}

func TestShortMessagesWithoutAnID(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.stale = true
	h.a.showMessage(ui.Toast{Title: "One", Timeout: -1})
	h.a.showMessage(ui.Toast{Title: "Two", Timeout: -1})
	h.settle()
	h.a.closeMessage("")
	h.settle()
	h.shows("One", "Two")
}
