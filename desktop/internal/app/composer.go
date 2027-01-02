package app

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// composer is where the user writes. Its text area is made once per page, so
// it keeps the focus, the caret and what an input method composes while the
// thread changes around it.
func (a *App) composer(e *Env) {
	key := a.draftKey(e)
	draft := a.draft(key)
	inThread := a.page == pageThread
	ready := live(a, func() bool { return e.conn.Kind == session.Ready })
	sending := live(a, func() bool { return a.isSending(key) })
	// activeRun is the id of the running turn, "" while there is none.
	activeRun := live(a, func() string {
		if th := a.loaded(e); th != nil {
			if run := th.ActiveRun(); run != nil {
				return run.ID
			}
		}
		return ""
	})
	typed := func() bool { return strings.TrimSpace(draft.Get()) != "" }
	quoted := live(a, func() bool { return len(a.quotes[key]) > 0 })
	commented := live(a, func() bool { return hasWritten(a.comments[key]) })
	attached := live(a, func() bool { return len(a.attachments[key]) > 0 })
	over := live(a, func() string { return a.overLimit(key, draft.Get()) })
	canSend := func() bool {
		return ready() && !sending() && (typed() || quoted() || commented() || attached()) && over() == ""
	}
	// away leaves the message's thread to run and shows an empty new thread.
	submit := func(away bool) {
		if !canSend() {
			return
		}
		text := strings.TrimSpace(draft.Peek())
		draft.Set("")
		a.send(e, text, activeRun() != "", away)
	}
	placeholder := live(a, func() string {
		th := a.loaded(e)
		if th != nil && th.ActiveRun() != nil {
			return "Add a message for after this"
		}
		if modes, _, ok := a.currentModes(e, th); ok && modes.InteractionMode == state.PlanMode {
			if th != nil {
				if _, open := th.OpenPlan(); open {
					return "Say what to change in the plan"
				}
			}
			return "Describe what to plan"
		}
		return "Ask anything"
	})

	outerPad := style.Padding(4, 0, 16, 0)
	if !inThread {
		outerPad = style.Padding(0)
	}
	ui.Column().Style(style.Gap(8), outerPad).Children(func() {
		a.sendError()
		ui.Show(func() bool { return over() != "" }, func() { ui.Text(over).Style(style.TextColor(style.Palette.Danger)) })
		note := live(a, func() string { return a.modeNote(e) })
		ui.Show(func() bool { return note() != "" }, func() {
			ui.Text(note).Style(textSmall, style.TextColor(style.Palette.Warning))
		})
		focused := ui.NewSignal(false)
		box := card().Style(style.Position(style.Relative), style.Gap(0), style.Padding(0), style.Radius(12), style.Overflow(style.Clip), style.BorderColor(func() style.Color {
			if a.filesOver.Get() || focused.Get() {
				return style.Palette.Accent
			}
			return pal.fieldBorder()
		}))
		size, shared := box.Size(), a.refs.box
		boxNarrow := func() bool {
			w := size.Get().Width
			return w > 0 && w < 480
		}
		ui.Watch(func() float32 { return size.Get().Height },
			func(h, _ float32) { shared.Set(messageBox{size, h}) })
		ui.OnCleanup(func() {
			if shared.Peek().of == size {
				shared.Set(messageBox{})
			}
		})
		var area *ui.TextAreaElement
		box.Children(func() {
			ui.Column().Style(style.Gap(12), style.Padding(12, 16)).Children(func() {
				a.draftQuotes(key)
				a.draftComments(e, key)
				a.activeModeChips(e)
				a.attachmentChips(key)
				a.uploadRow(key)
				a.codeFrame(draft, func() *ui.TextAreaElement {
					area = composerArea(draft)
					area.Style(breakLong(draft.Get))
					area.Placeholder(placeholder).Lines(2, 10).
						OnChange(a.autosaveDrafts).
						OnPaste(func(text string) bool {
							defer a.changed()
							return a.pasteFiles(key, text)
						}).
						OnTextKey(func(k ui.TextKey) bool {
							took := a.mentionKey(e, key, area, k)
							if !took {
								took = editMarkdown(area, draft.Peek(), k)
							}
							if !took && k.Key == ui.KeyEnter {
								switch {
								case k.Mods == 0:
									submit(false)
									took = true
								case k.Mods == ui.Cmd|ui.Alt, k.Mods == ui.Cmd && !inThread:
									submit(true)
									took = true
								}
							}
							if took {
								a.changed()
							}
							return took
						}).
						Label("Message").AutoFocus().Ref(&a.refs.composer)
					area.OnFocus(func(on bool) { focused.Set(on) })
					return area
				})
				a.refs.message = area
				a.mentionMenu(e, key, area)

				preview := live(a, func() bool { return a.showPreview })
				ui.Show(func() bool { return preview() && typed() }, func() { a.draftPreview(draft) })
				ui.Row().Style(style.Wrap(false), style.Gap(4), style.Align(style.Center), style.MinWidth(0)).Children(func() {
					a.plusButton(e, key, area)
					a.permissionButton(e, boxNarrow)
					ui.Spacer()
					a.modelButton(e, boxNarrow)
					ui.DynamicOn(activeRun, func(runID string) {
						if runID == "" {
							send := roundButton(iconArrowUp, "Send", style.Palette.Accent, style.Palette.AccentText, canSend, sending).
								OnClick(a.do(func() { submit(false) }))
							contextMenu(send, func(m *menu) {
								m.item(iconNewThread, awayLabel(inThread)).disabled(!canSend()).onClick(a.do(func() { submit(true) }))
							})
							return
						}
						stopping := live(a, func() bool { return a.stopping[runID] })
						roundButton(iconStop, "Stop", style.Palette.Text, style.Palette.Background, func() bool { return ready() && !stopping() }, stopping).
							OnClick(a.do(func() { a.stop(e, a.threadID, runID) }))
					})
				})
			})
			if !inThread {
				a.whereStrip(e, boxNarrow)
			}
			a.dropMark()
		})
	})
}

// plusButton opens the menu of composer additions and anchors the Saved drafts
// and Team popovers.
func (a *App) plusButton(e *Env, key string, area *ui.TextAreaElement) {
	var stashAnchor ui.Element
	teamAnchor := ui.Box().Style(style.NoShrink(true)).Children(func() {
		stashAnchor = ui.Box().Style(style.NoShrink(true)).Children(func() {
			plus := toggleIconButton(iconPlus, "Add", a.plusOpen.Get)
			menuButton(plus, style.Start, a.plusOpen, func(m *menu) {
				e.lock()
				modes, p, modesOK := a.currentModes(e, a.loaded(e))
				offered := a.modesOffered(e)
				offersTeams := a.offersTeams(e)
				draftCount := len(a.stashed())
				draftNotEmpty := !a.draftEmpty(key) || a.draft(key).Peek() != ""
				e.unlock()
				m.item(iconPaperclip, "Attach file").onClick(a.do(func() { a.attach(key, a.opts.PickFiles) }))
				m.item(iconFile, "Mention a file").onClick(a.do(func() { a.insertMention(e, key, area) }))
				m.item(iconEye, "Preview").chosen(a.showPreview).onClick(a.do(func() { a.showPreview = !a.showPreview }))
				m.separator()
				draftsLabel := "Saved drafts"
				if draftCount > 0 {
					draftsLabel = "Saved drafts (" + strconv.Itoa(draftCount) + ")"
				}
				m.item(iconInbox, draftsLabel).disabled(draftCount == 0).onClick(a.do(func() {
					a.post(func() { a.stashOpen.Set(true) })
				}))
				if draftNotEmpty {
					m.item(iconArchive, "Stash this message").onClick(a.do(a.stashHere))
				}
				if offersTeams || (modesOK && (modes.InteractionMode == state.PlanMode || p.OffersPlanMode())) {
					m.separator()
				}
				if offersTeams {
					m.item(iconUsers, "Team").disabled(!offered).onClick(a.do(func() {
						a.post(func() { a.teamMenu.Set(true) })
					}))
				}
				if modesOK && (modes.InteractionMode == state.PlanMode || p.OffersPlanMode()) {
					planOn := modes.InteractionMode == state.PlanMode
					m.item(iconListTodo, "Plan mode").chosen(planOn).disabled(!offered).onClick(a.do(func() {
						next := state.PlanMode
						if planOn {
							next = state.BuildMode
						}
						a.setPlanMode(e, next)
					}))
				}
			})
		})
		a.stashPopover(key, stashAnchor)
	})
	a.teamPopover(e, teamAnchor)
}

// activeModeChips shows Plan mode and Team as removable chips above the text
// input when either is active.
func (a *App) activeModeChips(e *Env) {
	planOn := live(a, func() bool {
		modes, _, ok := a.currentModes(e, a.loaded(e))
		return ok && modes.InteractionMode == state.PlanMode
	})
	teamName := live(a, func() string {
		if t, ok := a.currentTeam(e, a.loaded(e)); ok {
			return t.Name
		}
		return ""
	})
	ui.Show(func() bool { return planOn() || teamName() != "" }, func() {
		ui.Row().Style(style.Wrap(true), style.Gap(8)).Children(func() {
			ui.Show(planOn, func() { a.planChip(e) })
			ui.Show(func() bool { return teamName() != "" }, func() { a.teamChip(e, teamName) })
		})
	})
}

// awayLabel names sending without following the thread.
func awayLabel(inThread bool) string {
	if inThread {
		return "Send and start new thread"
	}
	return "Start in background"
}

func (a *App) sendError() {
	sendErr := live(a, func() string { return a.sendErr })
	ui.Show(func() bool { return sendErr() != "" }, func() {
		ui.Text(sendErr).Style(style.TextColor(style.Palette.Danger))
	})
}

// putBack gives the composer a text the server did not take, ready to go on
// writing if it is on screen.
func (a *App) putBack(key, text string) {
	a.draft(key).Set(text)
	e := a.env(a.envID)
	if e == nil || (a.page != pageThread && a.page != pageNewThread) || a.draftKey(e) != key || a.refs.message == nil {
		return
	}
	end := utf8.RuneCountInString(text)
	a.refs.message.SetTextSelection(end, end)
	a.refs.composer.Focus()
}

// draftPreview renders the draft as Markdown below the input, so code fences
// and other formatting show the way they will once sent.
func (a *App) draftPreview(draft *ui.Signal[string]) {
	ui.Column().Style(style.Gap(8), style.Padding(8, 4, 4, 4), style.Margin(4, 0, 0, 0), style.BorderColor(style.Palette.Border), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		sectionLabel("Preview")
		a.markdownView(draft.Get, &a.md, func(v *markdown.ViewElement) { v.Style(breakLong(draft.Get)) })
	})
}

// reconcileComposer drops what the server has caught up with, and closes the
// menus that no longer apply.
func (a *App) reconcileComposer() {
	e := a.env(a.envID)
	if e == nil || (a.page != pageThread && a.page != pageNewThread) {
		return
	}
	e.lock()
	defer e.unlock()
	key, th := a.draftKey(e), a.loaded(e)
	if th != nil {
		if a.modelCaughtUp(key, th) {
			delete(a.models, key)
		}
		if a.modeChanges[key] != nil && !a.changingMode(e, th) {
			delete(a.modeChanges, key)
		}
		a.rescueQueueEdit(key, th.QueuedMessages())
	}
	if !a.modesOffered(e) {
		a.permissions.Set(false)
		a.teamMenu.Set(false)
	}
	if m := &a.mention; m.index >= len(a.menuItems(e)) {
		m.index = 0
	}
	a.mention.open.Set(a.mentionVisible(e))
}
