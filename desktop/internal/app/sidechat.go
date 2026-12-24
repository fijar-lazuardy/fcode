package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

const sideChatText = "The agent knows that thread up to your first message here. What you ask is not added to it. Both work in the same folder."

// sideChats is what the app knows of the side chats started in it.
type sideChats struct {
	starting bool
	made     string // sidebar item id of one the server made, until the shell lists it
	from     place  // where the user asked for it
	quote    state.Citation
	fresh    map[string]bool // item ids of those opened that may still be unused
}

// canSideChat reports whether the server would start a side chat from th. A
// server too old for side chats makes a listed thread instead. Called with e locked.
func (a *App) canSideChat(e *Env, th state.ThreadSummary) bool {
	return e.config.SideChats && th.TakesSideChats() && !th.IsArchived()
}

// startSideChat has the server make a side chat of a thread, whatever the thread
// is doing, and opens it with quote, if any, in its message box. The side chat
// takes the thread's modes, so a change of those goes first.
func (a *App) startSideChat(e *Env, threadID string, quote state.Citation) {
	sc := &a.sides
	if sc.starting {
		return
	}
	sc.starting = true
	a.sendErr, a.sidebarErr = "", ""
	from := a.place()
	id := session.NewID()
	done := func(err error) {
		sc.starting = false
		if err == nil {
			sc.made, sc.from, sc.quote = itemID("thread", e.ID(), id), from, quote
			return
		}
		text := "Side chat not started: " + friendly(err)
		if a.page == pageThread && a.envID == e.ID() && a.threadID == threadID {
			a.sendErr = text
		} else {
			a.sidebarErr = text
		}
	}
	a.afterModeChange(e.ID()+"/"+threadID, func(err error) {
		if err != nil {
			done(err)
			return
		}
		a.command(e, map[string]any{
			"type": "thread.fork", "sourceThreadId": threadID, "targetThreadId": id,
			"sourcePoint": map[string]any{"type": "latest_stable"}, "sideChat": true, "title": "Side chat",
			"createdBy": "user", "creationSource": "web",
		}, "", done)
	})
}

// syncSideChats opens a side chat once the shell lists it, unless the user went
// elsewhere, and deletes those the user left without writing anything. The
// server keeps one that has a message.
func (a *App) syncSideChats() {
	sc := &a.sides
	if sc.made != "" {
		if e, th := a.threadAt(sc.made); e == nil {
			sc.made = ""
		} else if th.Lineage.SideChat {
			id, quote := sc.made, sc.quote
			sc.made, sc.quote = "", state.Citation{}
			sc.fresh[id] = true
			if a.place() == sc.from {
				a.choose(id)
				if quote.Text != "" {
					a.addQuote(e, quote)
					a.quoteFocus = 0 // the question goes in the message
				}
			}
		}
	}
	if len(sc.fresh) == 0 || a.sending {
		return
	}
	drafts := a.currentDrafts()
	for id := range sc.fresh {
		if a.page == pageThread && a.selected == id {
			continue
		}
		e, th := a.threadAt(id)
		if e != nil {
			if _, written := drafts[e.ID()+"/"+th.ID]; written {
				continue
			}
			a.command(e, map[string]any{"type": "thread.delete", "threadId": th.ID, "onlyIfUnused": true}, "", nil)
		}
		delete(sc.fresh, id)
	}
}

// inEmptySideChat reports that the open thread is a side chat nobody wrote in.
// Called with e locked.
func (a *App) inEmptySideChat(e *Env) bool {
	th := a.loaded(e)
	if th == nil || len(th.Visible) > 0 {
		return false
	}
	t, _ := e.summary(a.threadID)
	return t.Lineage.SideChat
}

// sideChatIntro takes the place of an empty side chat's timeline.
func (a *App) sideChatIntro(e *Env) {
	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Overflow(s.Clip), s.Align(s.Center), s.Justify(s.Center), s.Padding(12, 20), s.Gap(8)).Children(func() {
		ui.Text(live(a, func() string {
			t, _ := e.summary(a.threadID)
			if p, ok := e.summary(t.Lineage.ParentThreadID); ok {
				return "Side chat of “" + threadTitle(p) + "”"
			}
			return "Side chat"
		})).Style(s.FontWeight(600), s.MaxWidth(420), s.MaxLines(2), s.TextAlign(s.Center))
		ui.Text(sideChatText).
			Style(s.TextColor(s.Palette.TextMuted), s.MaxWidth(420), s.TextAlign(s.Center))
	})
}
