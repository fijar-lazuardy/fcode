package app

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// The single set of thread status words used everywhere in the client.
const (
	wordNeedsYou   = "Needs you"
	wordRunning    = "Running"
	wordFailed     = "Failed"
	wordDone       = "Done"
	wordSnoozed    = "Snoozed"
	wordStopped    = "Stopped"
	wordRolledBack = "Rolled back"
	wordArchived   = "Archived"
)

// threadStatus is the one status a thread shows: its word, the dot colour, and
// whether it has a dot at all.
type threadStatus struct {
	word  string
	color s.Color
	dot   bool
}

// statusOf picks a thread's status in the designer's priority order. unread is
// the thread's IsUnread() (false once opened), and now ends a snooze by the
// clock.
func statusOf(th state.ThreadSummary, unread bool, now time.Time) threadStatus {
	switch {
	case th.NeedsUser():
		return threadStatus{wordNeedsYou, s.Palette.Warning, true}
	case isRunning(th):
		return threadStatus{wordRunning, s.Palette.Accent, true}
	case th.IsArchived():
		return threadStatus{wordArchived, pal.textFaint(), false}
	case failedRun(th):
		return threadStatus{wordFailed, s.Palette.Danger, true}
	case unread:
		return threadStatus{wordDone, s.Palette.Success, true}
	case th.IsSnoozed(now):
		return threadStatus{snoozedWord(th, now), pal.textFaint(), true}
	case th.Status == "interrupted" || th.Status == "cancelled" || th.Status == "stopped":
		return threadStatus{wordStopped, pal.textFaint(), true}
	case th.Status == "rolled_back":
		return threadStatus{wordRolledBack, pal.textFaint(), false}
	}
	return threadStatus{}
}

// failedRun reports that a thread's last run stopped on an error.
func failedRun(th state.ThreadSummary) bool { return th.Status == "failed" }

// isRunning reports a thread that is shown as running. What may be done to its
// run is decided by ActiveRunID alone.
func isRunning(th state.ThreadSummary) bool {
	switch th.Status {
	case "preparing", "queued", "starting", "running", "waiting":
		return true
	}
	return th.ActiveRunID != nil
}

// addHidden merges a thread that a heading hides into what the heading says, in
// the order of statusOf.
func (sh *threadShown) addHidden(th state.ThreadSummary, unread bool) {
	sh.ChildNeedsUser = sh.ChildNeedsUser || th.NeedsUser()
	sh.unread = sh.unread || unread
	switch {
	case isRunning(th):
		sh.Status = "running"
	case unread && failedRun(th) && !isRunning(sh.ThreadSummary):
		sh.Status = "failed"
	}
}

func snoozedWord(th state.ThreadSummary, now time.Time) string {
	if th.SnoozedUntil == nil {
		return wordSnoozed
	}
	until, err := time.Parse(time.RFC3339, *th.SnoozedUntil)
	if err != nil {
		return wordSnoozed
	}
	at := until.Local()
	if at.Year() == now.Year() && at.YearDay() == now.YearDay() {
		return wordSnoozed + " until " + state.Clock(at)
	}
	return wordSnoozed + " until " + state.DateClock(at)
}

// sidebarStatus hides "Stopped" in the sidebar: the top bar and child rows
// still say it, but old stopped threads would otherwise each keep a second line.
func sidebarStatus(st threadStatus) threadStatus {
	if st.word == wordStopped {
		return threadStatus{}
	}
	return st
}

// statusDot is the coloured dot of a status, 8 wide at scale 1.
func statusDot(st threadStatus, scale float32) ui.Element {
	return ui.Box().Style(s.Width(scaled(8*scale)), s.Height(scaled(8*scale)), s.Radius(999), s.Background(st.color), s.NoShrink(true))
}

// statusMark draws a status as a dot and its word in muted text (or plain
// faint text for statuses without a dot). With dotOnly true, only the dot shows
// and carries the word as its tooltip. text is the word's size and scale the
// dot's: a thread row's follow the thread size.
func statusMark(st threadStatus, dotOnly func() bool, text s.Attr, scale float32) ui.Element {
	if st.word == "" {
		return ui.Row()
	}
	wordColor := s.Palette.TextMuted
	if !st.dot {
		wordColor = st.color
	}
	row := ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true))
	row.Children(func() {
		if st.dot {
			dot := statusDot(st, scale)
			label := func() string {
				if dotOnly() {
					return st.word
				}
				return ""
			}
			dot.Label(label).Tooltip(label)
		}
		ui.Show(func() bool { return !dotOnly() }, func() {
			ui.Text(st.word).Style(text, s.TextColor(wordColor), s.NoWrap(true))
		})
	})
	return row
}
