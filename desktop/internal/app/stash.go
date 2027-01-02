package app

import (
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	// A stashed message is a draft without a composer: it is saved, with its
	// files and quotes, like the others.
	stashPrefix = "stash/"
	maxStashed  = 50
)

// stashed lists the stashed messages' draft keys, the newest first.
func (a *App) stashed() []string {
	var out []string
	for key := range a.drafts {
		if strings.HasPrefix(key, stashPrefix) {
			out = append(out, key)
		}
	}
	slices.Sort(out)
	slices.Reverse(out)
	return out
}

func (a *App) draftEmpty(key string) bool {
	return strings.TrimSpace(a.draftText(key)) == "" && len(a.attachments[key]) == 0 && len(a.quotes[key]) == 0 && len(a.comments[key]) == 0
}

// moveDraft adds what one draft holds to the end of another.
func (a *App) moveDraft(from, to string) {
	text := strings.TrimRight(a.draftText(to), "\n")
	if text != "" && a.draftText(from) != "" {
		text += "\n\n"
	}
	a.draft(to).Set(text + a.draftText(from))
	a.draft(from).Set("")
	if atts := a.attachments[from]; len(atts) > 0 {
		a.attachments[to] = append(slices.Clone(a.attachments[to]), atts...)
		delete(a.attachments, from)
	}
	if quotes := a.quotes[from]; len(quotes) > 0 {
		a.quotes[to] = append(slices.Clone(a.quotes[to]), quotes...)
		delete(a.quotes, from)
	}
	if comments := a.comments[from]; len(comments) > 0 {
		a.comments[to] = append(slices.Clone(a.comments[to]), comments...)
		delete(a.comments, from)
	}
}

// composing returns the draft key of the composer on screen.
func (a *App) composing() (string, bool) {
	e := a.env(a.envID)
	if e == nil || a.page != pageThread && a.page != pageNewThread {
		return "", false
	}
	return a.draftKey(e), true
}

// stashHere puts the message being written aside, or lists what was when there
// is none.
func (a *App) stashHere() {
	key, ok := a.composing()
	switch {
	case !ok || a.isSending(key):
		return
	case a.draftEmpty(key) && len(a.stashed()) == 0:
		a.toast = "Nothing is stashed. Write a message to put it aside."
		return
	case a.draftEmpty(key):
		a.stashOpen.Set(true)
		return
	case len(a.stashed()) >= maxStashed:
		a.toast = fmt.Sprintf("%d messages are stashed already. Delete one first.", maxStashed)
		return
	}
	at := time.Now().UnixMilli()
	to := func() string { return fmt.Sprintf("%s%014d", stashPrefix, at) }
	for a.drafts[to()] != nil {
		at++
	}
	a.moveDraft(key, to())
	a.refs.composer.Focus()
}

func (a *App) unstash(from string) {
	key, ok := a.composing()
	if !ok || a.isSending(key) || a.drafts[from] == nil {
		return
	}
	a.moveDraft(from, key)
	delete(a.drafts, from)
	a.stashOpen.Set(false)
	a.putBack(key, a.draftText(key))
}

func (a *App) dropStashed(key string) {
	a.forgetDrafts(func(k string) bool { return k == key })
	delete(a.drafts, key)
	if len(a.stashed()) == 0 {
		a.stashOpen.Set(false)
	}
}

// stashSummary is a stashed message as the list shows it.
func (a *App) stashSummary(key string) (title, note string) {
	title = firstLine(a.draftText(key))
	var parts []string
	count := func(n int, what string) {
		if n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s%s", n, what, plural(n)))
		}
	}
	count(len(a.quotes[key]), "quote")
	count(len(a.comments[key]), "comment")
	images := 0
	for _, at := range a.attachments[key] {
		if isChatImage(at.mimeType) {
			images++
		}
	}
	count(images, "image")
	count(len(a.attachments[key])-images, "file")
	if title == "" {
		return strings.Join(parts, ", "), ""
	}
	return title, strings.Join(parts, ", ")
}

func (a *App) stashButton(key string) {
	count := live(a, func() int { return len(a.stashed()) })
	written := live(a, func() bool { return !a.draftEmpty(key) })
	roomy := func() bool { return a.mainWidth() >= 480 } // the keys work without it
	ui.Show(func() bool { return roomy() && (count() > 0 || written() || a.draft(key).Get() != "") }, func() {
		label := func() string {
			if n := count(); n > 0 {
				return fmt.Sprintf("Stashed messages (%d)", n)
			}
			return "Stash this message"
		}
		b := chipButton(label, a.stashOpen.Get).Tooltip(live(a, func() string { return a.withKeys(label(), CmdStash) })).
			Style(s.Gap(4), s.Padding(0, 4)).
			Children(func() {
				ui.Icon(iconInbox).Style(iconSize(16), s.TextColor(s.Palette.TextMuted))
				ui.Show(func() bool { return count() > 0 }, func() {
					ui.Text(func() string { return fmt.Sprint(count()) }).Style(textSmall, s.TextColor(s.Palette.TextMuted))
				})
			}).
			OnClick(a.do(func() {
				if len(a.stashed()) == 0 {
					a.stashHere()
					return
				}
				a.stashOpen.Set(!a.stashOpen.Peek())
			}))
		ui.PopoverBase(b, a.stashOpen, func(panel ui.Element) {
			panel.Style(popupLook, s.Width(fitWindow(420)))
			ui.Column().Style(s.Gap(4), s.Padding(4)).Children(func() {
				ui.Show(func() bool { return a.draft(key).Get() != "" || written() }, func() {
					textRow("Stash this message").Key("stash-this").OnClick(a.do(func() { a.stashOpen.Set(false); a.stashHere() }))
				})
				ui.ScrollView().Style(s.MaxHeight(300)).Children(func() {
					ui.Column().Style(s.Gap(listGap)).Children(func() {
						ui.For(live(a, a.stashed), func(k string) string { return k }, func(k string) {
							title, note := a.stashSummary(k) // a stashed message does not change
							ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
								listRow("Bring back "+title).
									Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Padding(4, 8)).
									Children(func() {
										ui.Text(title).Style(s.SingleLine(true), s.Grow(1), s.Basis(0), s.MinWidth(0))
										if note != "" {
											ui.Text(note).Style(textSmall, s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
										}
									}).OnClick(a.do(func() { a.unstash(k) }))
								iconButton(iconX, "Delete "+title+"…").OnClick(a.do(func() {
									a.askDelete("Delete saved draft?", "Delete "+titleList([]string{title})+"? The message and anything attached to it are gone. This can't be undone.",
										"Delete", nil, func() { a.dropStashed(k) }).closeWhen(func() bool {
										_, ok := a.drafts[k]
										return !ok
									})
								}))
							})
						})
					})
				})
			})
		}, ui.Placement{Align: s.Start, Offset: 6})
	})
}
