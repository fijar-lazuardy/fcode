package app

// The shared surfaces: dialogs, short messages, the message that stays, empty
// pages, meters and the frame of a card in the chat.

import (
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	dialogWidth   = 440
	messageWidth  = 360
	settingsWidth = 640
	usageWidth    = 720
	messageTime   = 5 * time.Second
	// The kinds of a short message, which pick its icon. One without a kind
	// only informs.
	messageDone   = "success"
	messageFailed = "error"
)

// pageColumn is the scrolling, centered column shared by Settings, Usage and
// other non-thread pages.
func (a *App) pageColumn(width float32, children func()) {
	ui.ScrollView().Style(s.Grow(1)).Children(func() {
		ui.Row().Style(s.Justify(s.Center), s.Dynamic(func() s.Attr {
			if a.mainWidth() < 480 {
				return s.Padding(24, 12, 24, 12)
			}
			return s.Padding(40, 24, 24, 24)
		})).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.MaxWidth(width)).Children(children)
		})
	})
}

// pageHeader is part 1 of a page: the 20/600 title, one 14 muted line under it,
// and optional right-aligned controls that wrap cleanly below when narrow.
func pageHeader[V ui.StringValue](title string, line V, controls func()) {
	subtitle := stringValue(line)
	ui.Row().Style(s.Wrap(true), s.GapX(16), s.GapY(8), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Basis(180), s.MinWidth(0), s.Gap(4)).Children(func() {
			ui.Text(title).Style(textPage, s.MinWidth(0))
			ui.Show(func() bool { return subtitle() != "" }, func() {
				ui.Text(subtitle).Style(textBody, s.TextColor(s.Palette.TextMuted))
			})
		})
		if controls != nil {
			ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center), s.Shrink(0), s.MaxWidth(s.Percent(100))).Children(controls)
		}
	})
}

// sectionHeading is part 2 of a Settings page: 13/600 text-muted, 24 after the
// previous card and 8 above its own, with optional 28-high actions at the right.
func sectionHeading(title string, actions func()) {
	ui.Row().Style(s.Wrap(true), s.GapX(12), s.GapY(8), s.Margin(24, 0, 8, 0), s.Align(s.Center)).Children(func() {
		ui.Text(title).Style(textControl, semibold, s.TextColor(s.Palette.TextMuted), s.Grow(1), s.Basis(100), s.MinWidth(0))
		if actions != nil {
			ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center), s.Shrink(0), s.MaxWidth(s.Percent(100))).Children(actions)
		}
	})
}

// serverHeading is a sectionHeading whose title is a paired server's name.
func serverHeading(e *Env, actions func()) {
	sectionHeading(e.Label(), actions)
}

// settingsCard is part 3 of a Settings page: surface fill, border, corner 12,
// padding 4 top/bottom and 16 left/right so row dividers are inset 16.
func settingsCard(children func()) ui.Element {
	return card().Style(s.Padding(4, 16)).Children(children)
}

// footNote is part 5 of a Settings page: 12 text-faint, 8 under its card.
func footNote(text string) {
	ui.Text(text).Style(textSmall, s.TextColor(pal.textFaint), s.Margin(8, 0, 0, 0))
}

// dialog is a panel over the dimmed window: a title, a body that scrolls where
// the window is too low for it, and buttons at the bottom right.
func dialog(open *ui.Signal[bool], title func() string, body, buttons func()) {
	ui.Dialog(open, func(panel ui.Element) {
		window := ui.Current().Size()
		// The sides share the padding of 24 with what is in them, which leaves
		// the focus ring of a field room inside the scrolling body.
		panel.Label(title).Style(popupLook, s.Overflow(s.Clip), s.Padding(24, 16), s.Gap(16), caret, s.MinWidth(0),
			s.Width(func() s.Length { return s.Length(min(dialogWidth*textScale.Get(), window.Get().Width-48)) }),
			s.MaxHeight(func() float32 { return window.Get().Height - 32 }))
		ui.Text(title).Style(textSection, s.FontWeight(600), s.Padding(0, 8), s.NoShrink(true))
		if body != nil {
			ui.ScrollView().Style(s.Shrink(1), s.MinHeight(0)).Children(func() {
				ui.Column().Style(s.Gap(12), s.Padding(4, 8)).Children(body)
			})
		}
		if buttons != nil {
			ui.Column().Style(s.Padding(0, 8), s.NoShrink(true)).Children(func() { buttonRow(buttons) })
		}
	})
}

// deleteQuestion is what askDelete asks. It is the window's rather than the
// opener's, which may be in a popup that the dialog closes.
type deleteQuestion struct {
	open              *ui.Signal[bool]
	title, text, verb string
	off               func() bool // the answer cannot be given now
	gone              func() bool // what it asks about is no longer there
	do                func()
}

// askDelete asks before something that cannot be undone. text names the thing,
// and verb is Delete, Remove or Revoke with what it needs to be clear. off may
// be nil.
func (a *App) askDelete(title, text, verb string, off func() bool, do func()) *deleteQuestion {
	q := &a.asking
	if off == nil {
		off = never
	}
	q.title, q.text, q.verb, q.off, q.do, q.gone = title, text, verb, off, do, nil
	q.open.Set(true)
	return q
}

// closeWhen closes the question without an answer once gone holds. gone runs
// with every environment locked.
func (q *deleteQuestion) closeWhen(gone func() bool) { q.gone = gone }

// unpaired reports that e's server was removed from this computer.
func (a *App) unpaired(e *Env) bool { return !slices.Contains(a.envs, e) }

// answerAsk goes through with the question, once.
func (a *App) answerAsk() {
	q := &a.asking
	if !q.open.Peek() {
		return
	}
	do := q.do
	q.do, q.gone = nil, nil
	q.open.Set(false)
	if do != nil {
		do()
	}
}

// closeQuestions drops every question about deleting something, unanswered.
func (a *App) closeQuestions() {
	a.asking.open.Set(false)
	a.asking.do, a.asking.gone = nil, nil
	a.deleting.Set(false)
	a.confirmDelete = nil
}

// closeStaleQuestions drops a question whose subject is gone, as when another
// client removed it.
func (a *App) closeStaleQuestions() {
	if !a.asking.open.Peek() && !a.deleting.Peek() {
		return
	}
	for _, e := range a.envs {
		e.lock()
		defer e.unlock()
	}
	if q := &a.asking; q.open.Peek() && q.gone != nil && q.gone() {
		q.open.Set(false)
		q.do, q.gone = nil, nil
	}
	if !a.deleting.Peek() || len(a.confirmDelete) == 0 {
		return
	}
	a.confirmDelete = slices.DeleteFunc(slices.Clone(a.confirmDelete), func(id string) bool {
		parts := strings.SplitN(id, "|", 3)
		if len(parts) != 3 {
			return true
		}
		e := a.env(parts[1])
		if e == nil {
			return true
		}
		_, ok := e.summary(parts[2])
		return e.shell.HasSnapshot && !ok
	})
	if len(a.confirmDelete) == 0 {
		a.deleting.Set(false)
	}
}

func (a *App) askDialog() {
	q := &a.asking
	dialog(q.open, func() string { return q.title }, func() {
		ui.Text(q.text).Style(s.TextColor(s.Palette.TextMuted))
	}, func() {
		// Cancel has the focus, so that Enter deletes nothing.
		quietButton("Cancel").AutoFocus().OnClick(func() { q.open.Set(false) })
		finalDeleteButton(q.verb).Disabled(q.off).OnClick(a.do(a.answerAsk))
	})
}

// say tells that something was done.
func (a *App) say(text string) { a.toast, a.toastKind = text, messageDone }

// fail tells that something did not work.
func (a *App) fail(text string) { a.toast, a.toastKind = text, messageFailed }

// shortQueue is the short messages: those MyGo shows, and those waiting for
// room, both oldest first. A waiting one is not MyGo's yet, so its time has not
// started.
type shortQueue struct {
	shown, waiting []*shortMessage
	room           int // how many may show, 0 until the view knows
	made           int // IDs given to messages without one
}

type shortMessage struct {
	ui.Toast
	said bool // screen readers have read it out
}

// messageBox is the height of the message box on screen, and whose it is.
type messageBox struct {
	of     ui.Reader[ui.Size]
	height float32
}

// showMessage is the one way to show a short message. One with the ID of a
// message that shows or waits takes its place.
func (a *App) showMessage(t ui.Toast) {
	if t.Timeout == 0 {
		t.Timeout = messageTime
	}
	q := &a.shorts
	if t.ID == "" {
		q.made++
		t.ID = "message-" + strconv.Itoa(q.made)
	}
	m, same := &shortMessage{Toast: t}, func(o *shortMessage) bool { return o.ID == t.ID }
	// A replaced one's OnClose does not run, as in MyGo: the only messages with
	// one are a lot's Undo, whose ID is never used again.
	if i := slices.IndexFunc(q.shown, same); i >= 0 {
		q.shown[i] = m
		a.handMessage(m)
	} else if i := slices.IndexFunc(q.waiting, same); i >= 0 {
		q.waiting[i] = m
	} else {
		q.waiting = append(q.waiting, m)
		a.fillMessages()
	}
}

// queueToast makes a message of what say, fail or a handler left in toast.
func (a *App) queueToast() {
	if a.toast != "" {
		a.showMessage(ui.Toast{ID: a.toast, Title: a.toast, Type: a.toastKind, Timeout: messageTime})
		a.toast, a.toastKind = "", ""
	}
}

// closeMessage takes a message back, whether it shows or still waits.
func (a *App) closeMessage(id string) {
	q, same := &a.shorts, func(m *shortMessage) bool { return m.ID == id }
	if i := slices.IndexFunc(q.waiting, same); i >= 0 {
		m := q.waiting[i]
		q.waiting = slices.Delete(q.waiting, i, i+1)
		if m.OnClose != nil {
			m.OnClose()
		}
	} else if slices.ContainsFunc(q.shown, same) {
		a.refs.window.CloseToast(id)
	}
}

// fillMessages shows as many as there is room for. Where the room shrank, the
// newest go back to the head of the line, to show anew later.
func (a *App) fillMessages() {
	q := &a.shorts
	for len(q.shown) > q.room {
		m := q.shown[len(q.shown)-1]
		q.shown = q.shown[:len(q.shown)-1]
		q.waiting = slices.Insert(q.waiting, 0, m)
		a.refs.window.CloseToast(m.ID)
	}
	for len(q.shown) < q.room && len(q.waiting) > 0 {
		m := q.waiting[0]
		q.waiting = q.waiting[1:]
		q.shown = append(q.shown, m)
		a.handMessage(m)
	}
}

// handMessage gives MyGo a message to show.
func (a *App) handMessage(m *shortMessage) {
	t := m.Toast
	// MyGo reads a title out each time it gets one, and a message sent back for
	// room is handed to it again. The view takes the words from m.
	if m.said {
		t.Title = ""
	}
	m.said = true
	t.OnClose = func() {
		// One that was replaced or sent back is not among those shown.
		i := slices.Index(a.shorts.shown, m)
		if i < 0 {
			return
		}
		a.shorts.shown = slices.Delete(a.shorts.shown, i, i+1)
		if m.OnClose != nil {
			m.OnClose()
		}
		a.fillMessages()
	}
	a.refs.window.AddToast(t)
}

// shortMessages places the messages that leave by themselves, at the top right
// and clear of the message box.
func (a *App) shortMessages() {
	window := ui.Current().Size()
	// Below the top bar, whose buttons stay in reach while a message shows.
	top := func() float32 { return 56*textScale.Get() + 8 }
	c, box := ui.Current(), a.refs.box
	// The room is counted in messages of the tallest kind, four lines with their
	// padding and border, so that nothing needs measuring. One always shows.
	var room int
	ui.Watch(func() int {
		space := window.Get().Height - top()
		// The message box is at the bottom of its page, with 32 under it.
		if h := box.Get().height; h > 0 {
			space -= h + 32
		}
		tallest := max(4*18*textScale.Get()+18, 48*textScale.Get())
		return min(max(int((space+8)/(tallest+8)), 1), 3)
	}, func(n, _ int) {
		room = n
		// Posted, as the toasts must not change while the view is being made.
		c.Post(func() {
			a.shorts.room = room
			a.queueToast()
			a.fillMessages()
		})
	})
	ui.ToastViewportBase(func(v ui.Element) {
		// The newest is on top. Nothing is clipped, which would cut the shadows,
		// and the gaps let the pointer through.
		v.PassThrough(true).Style(s.Position(s.Absolute), s.Top(top), s.Right(12), s.Gap(8), s.Reverse(true),
			s.Width(func() s.Length { return s.Length(min(messageWidth*textScale.Get(), window.Get().Width-24)) }))
	}, func(t ui.ToastParts) {
		title := ""
		if i := slices.IndexFunc(a.shorts.shown, func(m *shortMessage) bool { return m.ID == t.ID }); i >= 0 {
			title = a.shorts.shown[i].Title
		}
		icon, ink := iconInfo, s.Palette.TextMuted
		switch t.Type {
		case messageDone:
			icon, ink = iconCircleCheck, s.Palette.Success
		case messageFailed:
			icon, ink = iconCircleAlert, s.Palette.Danger
		}
		// The panel takes the pointer itself, which stops the time while on it.
		t.Root.Label(title).OnHover(func(bool) {}).Style(popupLook, s.Direction(s.Horizontal), s.Overflow(s.Clip), s.Align(s.Center), s.Gap(8), s.Padding(8, 8, 8, 16), tall(48), s.NoShrink(true))
		ui.Icon(icon).Style(iconSize(16), s.TextColor(ink), s.NoShrink(true))
		ui.Text(title).Tooltip(title).Style(textControl, s.Grow(1), s.Basis(0), s.MinWidth(0), s.MaxLines(4))
		if t.Action != "" {
			t.ActionButton().Style(borderedLook(), high(28), s.NoShrink(true), s.Padding(0, 12), s.Radius(8), s.Align(s.Center), s.BorderWidth(1)).
				Children(func() { ui.Text(t.Action).Style(textControl, s.NoWrap(true)) })
		}
		t.CloseButton().Label("Close message").Tooltip("Close message").
			Style(s.Width(scaled(28)), high(28), s.NoShrink(true), s.Radius(8), s.Align(s.Center), s.Justify(s.Center), openLook()).
			Children(func() { ui.Icon(iconX).Style(iconSize(16), s.TextColor(s.Palette.TextMuted)) })
	})
}

// noticeFrame is the message that stays above the chat: an icon, what it says,
// and its buttons. A button goes below the text where they do not fit side by
// side.
func noticeFrame(label string, pad s.Attr, icon, text, buttons, dismiss func()) {
	ui.Column().Style(pad, s.PaddingY(8), s.Shrink(0)).Children(func() {
		centered(func() {
			card().Role(ui.RoleStatus).Label(label).
				Style(s.Direction(s.Horizontal), s.Gap(12), s.Padding(8, 8, 8, 16), s.Align(s.Start), tall(48)).
				Children(func() {
					ui.Column().Style(s.Padding(4, 0), s.NoShrink(true)).Children(icon)
					ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Wrap(true), s.GapX(8), s.GapY(8), s.Align(s.Center)).Children(func() {
						ui.Column().Style(s.Grow(1), s.Basis(220), s.MinWidth(0), s.Gap(4), s.Padding(4, 0)).Children(text)
						if buttons != nil {
							buttons()
						}
					})
					if dismiss != nil {
						dismiss()
					}
				})
		})
	})
}

// emptyPage is what a page or tab shows when there is nothing in it: an icon, a
// title, a line, and a button if one helps. line and button may be empty.
func emptyPage(icon *ui.SVG, title, line string, button func()) {
	ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Align(s.Center), s.Justify(s.Center), s.Gap(8), s.Padding(24)).Children(func() {
		ui.Icon(icon).Style(iconSize(16), s.TextColor(s.Palette.TextMuted))
		ui.Text(title).Style(semibold, s.TextAlign(s.Center))
		if line != "" {
			ui.Text(line).Style(textControl, s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center))
		}
		if button != nil {
			button()
		}
	})
}

// meterColor is the color of the ring and of the meters: they fill as used.
func meterColor(percent int) s.Color {
	switch {
	case percent >= 95:
		return s.Palette.Danger
	case percent >= 80:
		return s.Palette.Warning
	}
	return s.Palette.Accent
}

// meter is a bar that fills as it is used. What it counts is said beside it.
func meter(percent func() int) ui.Element {
	used := func() int { return min(max(percent(), 0), 100) }
	bar := ui.Row().Style(s.Height(8), s.Radius(4), s.Overflow(s.Clip), s.NoShrink(true), s.Background(s.Palette.SurfacePressed))
	bar.Children(func() {
		ui.Box().Style(s.Height(8), s.Radius(4), s.Background(func() s.Color { return meterColor(percent()) }),
			s.Width(func() s.Length { return s.Percent(float32(used())) }))
	})
	return bar
}

// chatCard is the frame of what the agent shows or asks in the chat.
func chatCard() ui.Element {
	return card().Style(s.Padding(16), s.Gap(12))
}

// cardTitle heads a card: a dot of the color of what it asks, and the words.
func cardTitle(dot s.Color, text string) {
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Box().Style(s.Width(8), s.Height(8), s.Radius(999), s.NoShrink(true), s.Background(dot))
		ui.Text(text).Style(semibold, s.Shrink(1), s.MinWidth(0))
	})
}

// lightboxDialog shows a full-window panel over backdrop for viewing a picture.
func lightboxDialog(open *ui.Signal[bool], backdrop s.Color, label func() string, body func(panel ui.Element, closeIt func())) {
	ui.DialogBase(open, func(back, panel ui.Element) {
		back.Style(s.Background(backdrop))
		panel.Label(label)
		body(panel, func() { open.Set(false) })
	})
}

// topDialog shows a panel of width aligned near the top of the dimmed window.
func topDialog(open *ui.Signal[bool], label string, width float32, body func(panel ui.Element)) {
	ui.DialogBase(open, func(back, panel ui.Element) {
		window := ui.Current().Size()
		panelW := func() float32 { return min(width*textScale.Get(), max(window.Get().Width-24, 0)) }
		top := func() float32 { return min(max(window.Get().Height*0.14, 16), 112) }
		left := func() float32 { return max((window.Get().Width-panelW())/2, 0) }
		back.Style(s.Background(dimmer), s.Align(s.Center), s.Justify(s.Start))
		panel.Label(label).Style(popupLook, s.Position(s.Absolute), s.Top(top), s.Left(left),
			s.Overflow(s.Clip), s.Padding(8), s.Gap(8), caret, s.MinWidth(0),
			s.Width(func() s.Length { return s.Length(panelW()) }),
			s.MaxHeight(func() float32 { return max(window.Get().Height-top()-16, 120) }))
		body(panel)
	})
}
