package app

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// threadPicks are the threads selected in the sidebar to act on together, by
// sidebar item id. App.selected is another thing: the page that is open.
type threadPicks struct {
	ids    []string
	before []string // of ids, those from before the range that is being made
	anchor string   // where that range starts
}

func (a *App) isPicked(id string) bool { return slices.Contains(a.picks.ids, id) }

func (a *App) clearPicks() { a.picks = threadPicks{} }

// syncPicks drops selected threads that left the sidebar, as when another
// client deletes one: nothing is done to a thread the user cannot see.
func (a *App) syncPicks() {
	if len(a.picks.ids) == 0 {
		return
	}
	shown := a.threadOrder()
	gone := func(id string) bool { return !slices.Contains(shown, id) }
	a.picks.ids = slices.DeleteFunc(a.picks.ids, gone)
	a.picks.before = slices.DeleteFunc(a.picks.before, gone)
}

func (a *App) togglePick(id string) {
	ids := dropKeys(a.picks.ids, []string{id})
	if len(ids) == len(a.picks.ids) {
		ids = append(ids, id)
	}
	a.picks = threadPicks{ids, slices.Clone(ids), id}
}

// pickTo selects the rows shown from the last one picked to id. It takes the
// place of the last such range, so that one can be made shorter again. The
// first range starts at from.
func (a *App) pickTo(from, id string) {
	if len(a.picks.ids) == 0 {
		a.picks.anchor = from
	}
	order := a.threadOrder()
	to := slices.Index(order, id)
	if to < 0 {
		return
	}
	at := slices.Index(order, a.picks.anchor)
	if at < 0 {
		at, a.picks.anchor = to, id
	}
	span := order[min(at, to) : max(at, to)+1]
	a.picks.ids = append(dropKeys(a.picks.before, span), span...)
}

// clickThread opens a thread, or selects it when Ctrl/Cmd or Shift is held.
func (a *App) clickThread(id string) {
	switch mods := ui.Current().Modifiers(); {
	case mods&ui.Shift != 0:
		a.pickTo(a.openRow, id)
	case mods&ui.Cmd != 0:
		a.togglePick(id)
	default:
		a.clearPicks()
		a.choose(id)
	}
}

// threadKey is a key pressed on a thread's row: the arrows go to the next row,
// with Shift selecting on the way. Space selects once a selection is there.
func (a *App) threadKey(id string, k ui.KeyEvent) bool {
	switch {
	case (k.Key == ui.KeyUp || k.Key == ui.KeyDown) && k.Mods&^ui.Shift == 0:
		order, by := a.threadOrder(), 1
		if k.Key == ui.KeyUp {
			by = -1
		}
		to := slices.Index(order, id) + by
		if to < 0 || to >= len(order) {
			return true
		}
		if k.Mods == ui.Shift {
			a.pickTo(id, order[to])
		}
		a.focusThread(order[to])
	case k.Key == ui.KeySpace && k.Mods == 0 && len(a.picks.ids) > 0:
		a.togglePick(id)
	default:
		return false
	}
	a.changed()
	return true
}

func (a *App) focusThread(id string) {
	if row, ok := a.refs.threads[id]; ok {
		row.Focus()
	}
}

// selectThreads starts a selection for the keyboard, at the open thread.
func (a *App) selectThreads() {
	order := a.threadOrder()
	if len(order) == 0 || a.page == pageSettings { // which has no sidebar
		return
	}
	id := a.openRow
	if !slices.Contains(order, id) {
		id = order[0]
	}
	if len(a.picks.ids) == 0 {
		a.togglePick(id)
	}
	if a.folded() && !a.sidebarOpen.Peek() {
		a.focusRow = id
		a.showSidebar()
		return
	}
	a.focusThread(id)
}

// pickBar stands below the threads while some are selected. Above them it
// would move the rows from under the pointer.
func (a *App) pickBar() {
	ui.Show(live(a, func() bool { return len(a.picks.ids) > 0 }), func() {
		ui.Shortcut(0, ui.KeyEscape, a.do(a.clearPicks))
		ui.Row().Style(style.Gap(4), style.Padding(8, 8, 8, 24), style.Align(style.Center), style.BorderColor(style.Palette.Border), style.BorderWidth(1, 0, 0, 0)).Children(func() {
			ui.Text(live(a, func() string { return fmt.Sprintf("%d selected", len(a.picks.ids)) })).
				Style(semibold, style.SingleLine(true), style.Grow(1))
			actionsOpen := ui.NewSignal(false)
			actions := normalButton("Actions").Style(lit(actionsOpen.Get, style.Palette.SurfacePressed, style.Palette.SurfaceHover))
			menuButton(actions, style.End, actionsOpen, a.pickMenu)
			iconButton(iconX, "Clear selection").OnClick(a.do(a.clearPicks))
		})
	})
}

// lotAction is something to do to several threads at once.
type lotAction struct {
	label string // with %s for how many threads
	past  string // for those it failed on
	typ   string // the command
	extra map[string]any
	fits  func(state.ThreadSummary) bool
	line  bool // the menu has a line above it
}

var byUser = map[string]any{"reason": "user"}

var lotActions = []lotAction{
	{label: "Pin %s", past: "pinned", typ: "thread.pin", fits: func(t state.ThreadSummary) bool { return !t.IsPinned() }},
	{label: "Unpin %s", past: "unpinned", typ: "thread.unpin", fits: state.ThreadSummary.IsPinned},
	{label: "Mark %s as read", past: "marked as read", typ: "thread.visit", fits: state.ThreadSummary.IsUnread},
	// The server refuses a thread without a finished run.
	{label: "Mark %s as unread", past: "marked as unread", typ: "thread.mark-unread", fits: func(t state.ThreadSummary) bool { return !t.IsUnread() && t.LatestRunCompletedAt != nil }},
	{label: "Settle %s", past: "settled", typ: "thread.settle", fits: func(t state.ThreadSummary) bool { return !t.IsSettled() }, line: true},
	{label: "Reopen %s", past: "reopened", typ: "thread.unsettle", extra: byUser, fits: state.ThreadSummary.IsSettled},
	{label: "Snooze %s", past: "snoozed", typ: "thread.snooze", fits: func(t state.ThreadSummary) bool { return !t.IsSnoozed(time.Now()) }},
	{label: "Unsnooze %s", past: "unsnoozed", typ: "thread.unsnooze", extra: byUser, fits: func(t state.ThreadSummary) bool { return t.IsSnoozed(time.Now()) }},
	{label: "Archive %s", past: "archived", typ: "thread.archive", fits: func(t state.ThreadSummary) bool { return !t.IsArchived() }},
	{label: "Unarchive %s", past: "unarchived", typ: "thread.unarchive", fits: state.ThreadSummary.IsArchived},
	{label: "Delete %s…", past: "deleted", typ: "thread.delete", fits: func(state.ThreadSummary) bool { return true }, line: true},
}

var snoozeLot = lotActions[slices.IndexFunc(lotActions, func(act lotAction) bool { return act.typ == "thread.snooze" })]

// eachPickAction calls fn with the actions that fit selected threads, and
// those threads from top to bottom. Called with every env locked.
func (a *App) eachPickAction(fn func(act lotAction, ids []string)) {
	var picked []sideRow
	for _, r := range a.sidebarRows() {
		if r.kind == threadItem && a.isPicked(r.key) {
			picked = append(picked, r)
		}
	}
	for _, act := range lotActions {
		var ids []string
		for _, r := range picked {
			if t, ok := r.env.summary(r.id); ok && act.fits(t) {
				ids = append(ids, r.key)
			}
		}
		if len(ids) > 0 {
			fn(act, ids)
		}
	}
}

// pickMenu fills the menu of the selection.
func (a *App) pickMenu(m *menu) {
	type entry struct {
		act lotAction
		ids []string
	}
	if a.groupSubmenu(m, a.pickedIDs()) {
		m.separator()
	}
	for _, en := range live(a, func() (out []entry) {
		a.eachPickAction(func(act lotAction, ids []string) { out = append(out, entry{act, ids}) })
		return out
	})() {
		if en.act.line {
			m.separator()
		}
		label := fmt.Sprintf(en.act.label, count(len(en.ids), "thread"))
		icon := lotIcons[en.act.typ]
		if en.act.typ == "thread.snooze" {
			m.submenu(icon, label, func(m *menu) { a.snoozeLotMenu(m, en.ids) })
			continue
		}
		item := m.item(icon, label).onClick(a.do(func() { a.startLot(en.act, en.ids) }))
		if en.act.typ == "thread.delete" {
			item.danger()
		}
	}
}

// lotIcons are the icons of the selection's actions, as the thread menu has them.
var lotIcons = map[string]*ui.SVG{
	"thread.pin": iconPin, "thread.unpin": iconPin, "thread.visit": iconEye, "thread.mark-unread": iconCircleDot,
	"thread.settle": iconCheck, "thread.unsettle": iconInbox, "thread.snooze": iconClock, "thread.unsnooze": iconClock,
	"thread.archive": iconArchive, "thread.unarchive": iconArchive, "thread.delete": iconTrash,
}

func (a *App) palettePicks(add func(id, title, detail, keywords string, run func()) *command.Item) {
	if len(a.picks.ids) > 0 {
		a.paletteGroups(a.pickedIDs(), "selected threads", add)
	}
	a.eachPickAction(func(act lotAction, ids []string) {
		title := strings.ToLower(fmt.Sprintf(act.label, count(len(ids), "selected thread")))
		add("picks|"+act.typ, strings.ToUpper(title[:1])+title[1:], "", "bulk all", func() {
			if act.typ == "thread.snooze" {
				a.openSnooze(ids...)
				return
			}
			a.startLot(act, ids)
		})
	})
}

func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return strconv.Itoa(n) + " " + noun + "s"
}

// snoozeLotMenu offers the times of the first thread's server for all.
func (a *App) snoozeLotMenu(m *menu, ids []string) {
	e, _ := a.threadAt(ids[0])
	if e == nil {
		return
	}
	a.snoozeTimes(m, e, func(c state.SnoozeChoice) {
		if until, ok := a.snoozeUntil(c); ok {
			a.snoozeAll(ids, until)
		}
	}, func() { a.openSnooze(ids...) })
}

func (a *App) snoozeAll(ids []string, until time.Time) {
	act := snoozeLot
	act.extra = map[string]any{"snoozedUntil": isoTime(until)}
	a.runLot(act, ids)
}

func (a *App) startLot(act lotAction, ids []string) {
	if act.typ == "thread.delete" {
		a.confirmDelete = ids
		a.deleting.Set(true)
		return
	}
	a.runLot(act, ids)
}

// lotThread is a thread as it was before an action.
type lotThread struct {
	env *Env
	state.ThreadSummary
}

// runLot does act to each of ids and then says once how it went. Those it
// failed on are selected again, to be seen and tried again.
func (a *App) runLot(act lotAction, ids []string) {
	a.sidebarErr = ""
	a.clearPicks()
	var threads []lotThread
	for _, id := range ids {
		if e, th := a.threadAt(id); e != nil {
			threads = append(threads, lotThread{e, th})
		}
	}
	open := a.openRow
	if a.page != pageThread {
		open = ""
	}
	extras := make([]map[string]any, len(threads))
	pinBefore := a.firstPin()
	for i, t := range slices.Backward(threads) {
		extras[i] = act.extra
		switch act.typ {
		case "thread.visit":
			extras[i] = map[string]any{"visitedAt": t.UpdatedAt, "opened": false}
		case "thread.pin": // each above the one below it, so that they keep their order
			if key := state.PinKeyBetween("", pinBefore); key != "" {
				extras[i], pinBefore = map[string]any{"orderKey": key}, key
			}
		}
		a.dropUndo(t.env, act.typ, t.ID)
	}
	a.eachOf(threads, func(i int, done func(error)) {
		a.threadCommand(threads[i].env, act.typ, threads[i].ID, extras[i], "", func(err error) {
			if err == nil && act.typ == "thread.delete" {
				a.threadDeleted(threads[i].env, threads[i].ID)
			}
			done(err)
		})
	}, func(done []lotThread, failed []lotFailure) {
		a.offerLotUndo(act.typ, done, open)
		if len(failed) == 0 {
			return
		}
		a.sidebarErr = lotFailureText("Not "+act.past, failed)
		if len(a.picks.ids) == 0 {
			for _, f := range failed {
				a.picks.ids = append(a.picks.ids, itemID("thread", f.env.ID(), f.ID))
			}
			a.picks.before = slices.Clone(a.picks.ids)
		}
	})
}

type lotFailure struct {
	lotThread
	why string
}

// eachOf runs do for every thread at once and end after the last one.
func (a *App) eachOf(threads []lotThread, do func(i int, done func(error)), end func(done []lotThread, failed []lotFailure)) {
	errs, left := make([]error, len(threads)), len(threads)
	for i := range threads {
		do(i, func(err error) {
			errs[i] = err
			if left--; left > 0 {
				return
			}
			var done []lotThread
			var failed []lotFailure
			for i, t := range threads {
				if errs[i] == nil {
					done = append(done, t)
				} else {
					failed = append(failed, lotFailure{t, friendly(errs[i])})
				}
			}
			end(done, failed)
		})
	}
}

// lotFailureText names the threads each reason is about, a line for each reason.
func lotFailureText(what string, failed []lotFailure) string {
	var reasons, lines []string
	titles := map[string][]string{}
	for _, f := range failed {
		if titles[f.why] == nil {
			reasons = append(reasons, f.why)
		}
		titles[f.why] = append(titles[f.why], threadTitle(f.ThreadSummary))
	}
	for _, why := range reasons {
		lines = append(lines, what+": "+titleList(titles[why])+". "+why)
	}
	return strings.Join(lines, "\n")
}

// titleList names the first few of titles and counts the rest.
func titleList(titles []string) string {
	const most = 3
	var out []string
	for _, t := range titles[:min(most, len(titles))] {
		out = append(out, "“"+t+"”")
	}
	if more := len(titles) - most; more > 0 {
		out = append(out, strconv.Itoa(more)+" more")
	}
	if len(out) == 1 {
		return out[0]
	}
	return strings.Join(out[:len(out)-1], ", ") + " and " + out[len(out)-1]
}

// offerLotUndo is offerUndo for several threads, with one way back for all.
func (a *App) offerLotUndo(typ string, threads []lotThread, open string) {
	if len(threads) == 0 {
		return
	}
	said, _, ok := threadUndo(typ, threads[0].ThreadSummary)
	if !ok {
		return
	}
	a.lots++
	toast := "undo|lot|" + strconv.Itoa(a.lots)
	what := count(len(threads), "thread")
	if len(threads) == 1 {
		what = titleList([]string{threadTitle(threads[0].ThreadSummary)})
	}
	for _, t := range threads {
		a.lotUndos[undoToastID(t.env, t.ID)] = toast
	}
	a.showMessage(ui.Toast{
		ID: toast, Title: said + " " + what, Type: messageDone, Timeout: undoTime,
		OnClose: func() {
			for _, t := range threads {
				if id := undoToastID(t.env, t.ID); a.lotUndos[id] == toast {
					delete(a.lotUndos, id)
				}
			}
		},
		Action: "Undo", OnAction: a.do(func() {
			a.sidebarErr = ""
			if slices.ContainsFunc(threads, func(t lotThread) bool { return itemID("thread", t.env.ID(), t.ID) == open }) {
				a.reopen = open
			}
			a.eachOf(threads, func(i int, done func(error)) {
				_, steps, _ := threadUndo(typ, threads[i].ThreadSummary)
				a.runThreadSteps(threads[i].env, threads[i].ID, steps, done)
			}, func(_ []lotThread, failed []lotFailure) {
				if len(failed) > 0 {
					a.sidebarErr = lotFailureText("Not undone", failed)
				}
			})
		}),
	})
}
