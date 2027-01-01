package app

import (
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

const (
	threadsPage   = "Threads"
	worktreesPage = "Worktrees"
)

// setting is one of the server's settings as a row of a page. Its change is
// saved at once, and one that fails leaves the row at what the server has.
type setting struct {
	e      *Env
	key    string // the path it has in the server's settings
	within string // another path whose lock covers it
	title  string
	detail func() string
	wide   bool // the control goes below the text
	roomy  bool // padded as the sections of a team
	bare   bool // the control alone, for a section that has its own heading

	fixed func(p *state.ManagedPolicy) bool // more that locks it; nil for nothing
	// check says what is wrong with a written text, or "".
	check func(text string) string
	// send saves a change of a setting that is not sent as a patch.
	send func(patch map[string]any, done func(error))
}

func (r setting) id() string { return r.e.ID() + "/" + r.key }

// locked is called with the environment locked, as from live.
func (r setting) locked() bool {
	p := r.e.config.Policy
	return p.Locks(r.key) || r.within != "" && p.Locks(r.within) || r.fixed != nil && r.fixed(p)
}

// settingOff holds while the setting cannot be changed: it is locked, or a change of
// it, or of another part of the same setting, is on its way.
func (a *App) settingOff(r setting) func() bool {
	group, _, _ := strings.Cut(r.key, ".")
	return live(a, func() bool {
		for key := range r.e.saving {
			if other, _, _ := strings.Cut(key, "."); other == group {
				return true
			}
		}
		return r.locked()
	})
}

func (a *App) saveSetting(r setting, patch map[string]any, done func(error)) {
	page := a.settings.page
	delete(a.settings.failed, r.id())
	send := r.send
	if send == nil {
		send = func(patch map[string]any, done func(error)) { a.changeSettings(r.e, r.key, patch, done) }
	}
	send(patch, func(err error) {
		if err != nil {
			if a.page == pageSettings && a.settings.page == page {
				a.settings.failed[r.id()] = "Not saved: " + friendly(err)
			} else {
				a.toast = "“" + r.title + "” for " + r.e.Label() + " not saved: " + friendly(err)
			}
		}
		if done != nil {
			done(err)
		}
	})
}

// settingNotes says who locked a setting and why its last change failed.
func (a *App) settingNotes(r setting) {
	lock := live(a, func() string {
		if r.locked() {
			return "Set by " + r.e.config.Policy.Organization + ". You can't change it here."
		}
		return ""
	})
	ui.Show(func() bool { return lock() != "" }, func() {
		ui.Text(lock).Style(fontSize(12), s.TextColor(s.Palette.TextMuted))
	})
	failed := live(a, func() string { return a.settings.failed[r.id()] })
	ui.Show(func() bool { return failed() != "" }, func() {
		ui.Text(failed).Role(ui.RoleAlert).Style(fontSize(12), s.TextColor(s.Palette.Danger))
	})
}

func (a *App) settingRow(r setting, control func()) {
	text := func() {
		title := ui.Text(r.title)
		size := fontSize(12)
		if r.roomy {
			title.Style(s.FontWeight(500))
			size = fontSize(13)
		}
		if r.detail != nil {
			ui.Text(r.detail).Style(size, s.TextColor(s.Palette.TextMuted))
		}
		a.settingNotes(r)
	}
	pad := s.Padding(12, 16)
	if r.roomy {
		pad = s.Padding(16)
	}
	if r.bare {
		ui.Column().Style(s.Gap(8)).Children(func() {
			control()
			a.settingNotes(r)
		})
		return
	}
	if r.wide {
		ui.Column().Style(s.Gap(8), pad).Children(func() {
			ui.Column().Style(s.Gap(2)).Children(text)
			control()
		})
		return
	}
	ui.Row().Style(s.Wrap(true), s.Gap(12), s.GapY(6), pad, s.Align(s.Center)).Children(func() {
		gap := float32(2)
		if r.roomy {
			gap = 0
		}
		ui.Column().Style(s.Grow(1), s.Basis(110), s.MinWidth(0), s.Gap(gap)).Children(text)
		control()
	})
}

// divided is a row of a card below another one.
func divided(row func()) {
	ui.Column().Style(s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border)).Children(row)
}

func (a *App) settingSwitch(r setting, value func(c *state.Config) bool, patch func(on bool) map[string]any) {
	a.settingRow(r, func() {
		on := ui.NewSignal(false)
		ui.Watch(live(a, func() bool { return value(&r.e.config) }), func(now, _ bool) { on.Set(now) })
		ui.Switch(on, "").Label(r.title).Disabled(a.settingOff(r)).OnChange(a.do(func() {
			a.saveSetting(r, patch(on.Peek()), func(error) {
				r.e.lock()
				defer r.e.unlock()
				on.Set(value(&r.e.config))
			})
		}))
	})
}

type settingOption struct{ value, label, detail string }

// settingChoice is a setting with a menu of options. A value that is not one
// of them, set elsewhere, shows as it is.
func (a *App) settingChoice(r setting, options []settingOption, value func(c *state.Config) string, save func(value string) map[string]any) {
	current := live(a, func() string { return value(&r.e.config) })
	label := func() string {
		if i := slices.IndexFunc(options, func(o settingOption) bool { return o.value == current() }); i >= 0 {
			return options[i].label
		}
		return current()
	}
	a.settingRow(r, func() {
		open := a.settingsMenu(r.e, r.key)
		b := a.defaultButton(r.e, r.key, open, a.settingOff(r), func() string { return r.title + ": " + label() }, func() {
			ui.Text(label).Style(s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
		})
		width := float32(320)
		if options[0].detail == "" {
			width = 180
		}
		fit := fitWindow(width)
		ui.PopoverBase(b, open, func(panel ui.Element) {
			panel.Style(panelLook, s.Width(fit))
			ui.ScrollView().Style(s.MaxHeight(320)).Children(func() {
				ui.Column().Style(s.Gap(2), s.Padding(8)).Children(func() {
					for _, o := range options {
						menuRow("option-"+o.value, o.label).Description(o.detail).Children(func() {
							ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
								ui.Text(o.label)
								if o.detail != "" {
									ui.Text(o.detail).Style(fontSize(12), s.TextColor(s.Palette.TextMuted))
								}
							})
							ui.Show(func() bool { return current() == o.value }, func() { ui.Icon(iconCheck).Style(fontSize(14)) })
						}).OnClick(a.do(func() {
							open.Set(false)
							if current() != o.value {
								a.saveSetting(r, save(o.value), nil)
							}
						}))
					}
				})
			})
		}, ui.Placement{Align: s.End, Offset: 6})
	})
}

// settingDays is a setting of a number of days, or never.
func (a *App) settingDays(r setting, days []float64, value func(c *state.Config) *float64, patch func(days any) map[string]any) {
	options := []settingOption{{label: "Never"}}
	for _, d := range days {
		options = append(options, settingOption{value: daysValue(&d), label: daysLabel(d)})
	}
	a.settingChoice(r, options, func(c *state.Config) string {
		d := value(c)
		if d != nil && !slices.Contains(days, *d) {
			return daysLabel(*d)
		}
		return daysValue(d)
	}, func(v string) map[string]any {
		if d, err := strconv.ParseFloat(v, 64); err == nil {
			return patch(d)
		}
		return patch(nil)
	})
}

func daysValue(d *float64) string {
	if d == nil {
		return ""
	}
	return strconv.FormatFloat(*d, 'f', -1, 64)
}

func daysLabel(d float64) string {
	switch d {
	case 0:
		return "Right away"
	case 1:
		return "1 day"
	}
	return daysValue(&d) + " days"
}

// settingDraft is the text of a setting as the user writes it. While it is
// what the server had, it follows the server.
type settingDraft struct {
	text  *ui.Signal[string]
	base  string
	saved func() string
}

// syncServerSettings follows what changed on the servers while texts and
// presets were being written.
func (a *App) syncServerSettings() {
	for _, d := range a.settings.drafts {
		saved := d.saved()
		if saved != d.base && d.text.Peek() == d.base {
			d.text.Set(saved)
		}
		d.base = saved
	}
	// A preset that is gone can still be added again.
	if f := a.settings.snooze; f != nil && f.old != nil {
		f.e.lock()
		if !slices.Contains(f.e.config.SnoozePresets(), *f.old) {
			f.old = nil
		}
		f.e.unlock()
	}
}

// settingText is a setting to write. Unlike the others it is saved by a
// button, and stays as written when that fails, so no text gets lost.
func (a *App) settingText(r setting, placeholder string, lines int, value func(c *state.Config) string) {
	r.wide = true
	saved := live(a, func() string { return value(&r.e.config) })
	d := a.settings.drafts[r.id()]
	if d == nil {
		now := ui.Untrack(saved)
		d = &settingDraft{text: ui.NewSignal(now), base: now, saved: func() string { return ui.Untrack(saved) }}
		a.settings.drafts[r.id()] = d
	}
	off := a.settingOff(r)
	changed := func() bool { return strings.TrimSpace(d.text.Get()) != saved() }
	save := a.do(func() {
		if text := strings.TrimSpace(d.text.Peek()); text != d.saved() {
			d.text.Set(text)
			if r.check != nil {
				if wrong := r.check(text); wrong != "" {
					a.settings.failed[r.id()] = wrong
					return
				}
			}
			a.saveSetting(r, map[string]any{r.key: text}, nil)
		}
	})
	a.settingRow(r, func() {
		if lines > 1 {
			ui.TextArea(d.text).Lines(lines, 8).Placeholder(placeholder).Label(r.title).Disabled(off)
		} else {
			ui.TextInput(d.text).Placeholder(placeholder).OnSubmit(save).Label(r.title).Disabled(off)
		}
		ui.Show(changed, func() {
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button("Undo").Label("Undo: " + r.title).Disabled(off).OnClick(a.do(func() {
					d.text.Set(d.saved())
					delete(a.settings.failed, r.id())
				}))
				ui.PrimaryButton("Save").Label("Save: " + r.title).Disabled(off).OnClick(save)
			})
		})
	})
}

// eachServer shows a part of the page for every paired server, once it is
// connected.
func (a *App) eachServer(view func(e *Env)) {
	muted := s.TextColor(s.Palette.TextMuted)
	a.eachEnv(func(e *Env) {
		ui.Column().Style(s.Gap(10), s.Padding(8, 0, 16, 0)).Children(func() {
			ui.Text(e.Label()).Style(fontSize(15), s.FontWeight(600))
			ui.Show(live(a, func() bool { return e.conn.Kind == session.Ready && e.config.SettingsSeq > 0 }), func() { view(e) }, func() {
				ui.Text(live(a, func() string {
					return connectionStatus(e.conn) + " · These settings are on the server. They show once it is connected."
				})).Style(muted)
			})
		})
	})
	ui.Text("Projects with their own settings for these keep using those.").Style(fontSize(12), muted)
}

func setKey(key string) func(value any) map[string]any {
	return func(value any) map[string]any { return map[string]any{key: value} }
}

func setOn(key string) func(on bool) map[string]any {
	return func(on bool) map[string]any { return map[string]any{key: on} }
}

func plain(t string) func() string { return func() string { return t } }

func (a *App) threadSettings() {
	ui.Text("How threads behave on each server, for all your devices.").Style(s.TextColor(s.Palette.TextMuted))
	a.eachServer(func(e *Env) {
		a.snoozePresets(e)

		sectionLabel("Settle automatically").Style(s.Margin(12, 0, 0, 0))
		card().Children(func() {
			days := setting{e: e, key: "sidebarAutoSettleAfterDays", title: "When inactive for", detail: plain("Pinned and snoozed threads stay as they are.")}
			a.settingDays(days, []float64{1, 2, 3, 7, 14, 30, 60, 90}, func(c *state.Config) *float64 { return c.ThreadSettings.SettleAfterDays }, setKey(days.key))
			ui.Show(live(a, func() bool { return e.config.ThreadSettings.SettleAfterDays != nil }), func() {
				divided(func() {
					keep := setting{e: e, key: "sidebarAutoSettleKeepPullRequests", title: "Except threads with a pull request"}
					a.settingSwitch(keep, func(c *state.Config) bool { return c.ThreadSettings.KeepPullRequests }, setOn(keep.key))
				})
			})
			divided(func() {
				merge := setting{e: e, key: "sidebarAutoSettleOnMerge", title: "When their pull request is merged"}
				a.settingSwitch(merge, func(c *state.Config) bool { return c.ThreadSettings.SettleOnMerge }, setOn(merge.key))
			})
		})

		sectionLabel("Thread titles").Style(s.Margin(12, 0, 0, 0))
		card().Children(func() {
			a.titleModel(e)
			divided(func() {
				how := setting{e: e, key: "threadTitleInstructions", title: "Title instructions", detail: plain("What to keep to when naming a thread.")}
				a.settingText(how, "Keep titles to a few words. Lead with the main subject.", 2, func(c *state.Config) string { return c.ThreadSettings.TitleInstructions })
			})
		})

		a.serverScriptsSection(e)
	})
}

func (a *App) titleModel(e *Env) {
	r := setting{e: e, key: "textGenerationModelSelection", title: "Model"}
	m := modelSetting{
		key: r.key, label: "Title model", off: a.settingOff(r),
		selected: func(c *state.Config) *state.ModelSelection { return c.ThreadSettings.TextModel },
		offers:   func(p state.Provider) bool { return p.SupportsTextGeneration == nil || *p.SupportsTextGeneration },
		save:     func(value any) { a.saveSetting(r, map[string]any{r.key: value}, nil) },
	}
	shown := a.shownModel(e, m)
	r.detail = func() string {
		return strings.TrimPrefix(shown().detail+"\n", "\n") + "Also names branches and writes commits and pull requests, unless those have a model of their own."
	}
	a.settingRow(r, func() { a.modelSettingButton(e, m, shown) })
}

func (a *App) worktreeSettings() {
	ui.Text("The worktrees each server makes for threads.").Style(s.TextColor(s.Palette.TextMuted))
	a.eachServer(func(e *Env) {
		a.worktreesFolder(e)
		sectionLabel("New branches")
		card().Children(func() {
			naming := live(a, func() string { return e.config.ThreadSettings.BranchNaming })
			mode := setting{e: e, key: "branchNamingMode", title: "Names", detail: plain("Made from your first message.")}
			a.settingChoice(mode, []settingOption{
				{"static", "Fixed prefix", "The same for every branch, as in t3/add-search."},
				{"semantic", "Prefix by kind of work", "As in feat/add-search or fix/login-timeout."},
				{"custom", "Your instructions", "The whole name follows what you write."},
			}, func(c *state.Config) string { return c.ThreadSettings.BranchNaming }, func(v string) map[string]any { return setKey(mode.key)(v) })
			ui.Show(func() bool { return naming() == "static" }, func() {
				divided(func() {
					a.settingText(setting{e: e, key: "branchNamePrefix", title: "Prefix"}, "No prefix", 1, func(c *state.Config) string { return c.ThreadSettings.BranchPrefix })
				})
			})
			ui.Show(func() bool { return naming() == "custom" }, func() {
				divided(func() {
					a.settingText(setting{e: e, key: "branchNameInstructions", title: "Branch instructions"}, "Use ada/ followed by the issue ID and a short description.", 2,
						func(c *state.Config) string { return c.ThreadSettings.BranchInstructions })
				})
			})
		})

		sectionLabel("Delete worktrees automatically").Style(s.Margin(12, 0, 0, 0))
		ui.Text("Deletes the worktree's folder. Commits and branches stay, and a thread you go on with gets its worktree back. The server checks once an hour, and right after a change here.").
			Style(s.TextColor(s.Palette.TextMuted))
		card().Children(func() { a.cleanupRules(e) })
	})
}

func (a *App) worktreesFolder(e *Env) {
	sectionLabel("Folder")
	ui.Show(live(a, func() bool { return e.config.WorktreesSetting }), func() {
		card().Children(func() {
			r := setting{e: e, key: "worktreesDirectory", title: "Make worktrees in", detail: plain("A folder on that server. Empty for its own. Worktrees made before stay where they are."),
				check: func(text string) string {
					e.lock()
					windows := e.config.Windows
					e.unlock()
					if text == "" || absoluteOrHome(text, windows) {
						return ""
					}
					return "Enter a full path, or one that starts with ~."
				}}
			a.settingText(r, "The server's own", 1, func(c *state.Config) string { return c.WorktreesDirectory })
		})
	}, func() {
		ui.Text(needsUpdate).Style(s.TextColor(s.Palette.TextMuted))
	})
}

func absoluteOrHome(path string, windows bool) bool {
	if path == "~" || strings.HasPrefix(path, "/") || strings.HasPrefix(path, "~/") {
		return true
	}
	if !windows {
		return false
	}
	drive := len(path) > 2 && path[1] == ':' && (path[2] == '\\' || path[2] == '/')
	return drive || strings.HasPrefix(path, `\\`) || strings.HasPrefix(path, `~\`)
}

// keepOptions say which files keep a worktree from being deleted, and which
// go with it for good.
var keepOptions = []settingOption{
	{"any-local-files", "Any file not in Git", "Only node_modules is deleted with a worktree."},
	{"uncommitted-changes", "Changed or new files", "Files Git ignores, such as .env, are deleted for good."},
	{"tracked-changes", "Changed files only", "New files not added to Git, and files Git ignores, such as .env, are deleted for good. So is the whole folder of a thread without a project."},
}

func (a *App) cleanupRules(e *Env) {
	rule := func(name, title, detail string) setting {
		r := setting{e: e, key: "storageCleanup." + name, within: "worktreeCleanup", title: title}
		if detail != "" {
			r.detail = plain(detail)
		}
		return r
	}
	patch := func(name string) func(value any) map[string]any {
		return func(value any) map[string]any {
			e.lock()
			defer e.unlock()
			return e.config.CleanupPatch(name, value)
		}
	}
	toggle := func(name, title, detail string, value func(state.CleanupRules) bool) {
		divided(func() {
			a.settingSwitch(rule(name, title, detail), func(c *state.Config) bool { return value(c.CleanupRulesFor("")) }, func(on bool) map[string]any { return patch(name)(on) })
		})
	}
	days := func(name, title, detail string, days []float64, value func(state.CleanupRules) *float64) {
		divided(func() {
			a.settingDays(rule(name, title, detail), days, func(c *state.Config) *float64 { return value(c.CleanupRulesFor("")) }, patch(name))
		})
	}

	keep := rule("worktreeKeepWhen", "Never delete one with", "")
	keep.detail = live(a, func() string {
		now := e.config.CleanupRulesFor("").KeepWhen
		for _, o := range keepOptions {
			if o.value == now {
				return o.detail
			}
		}
		return ""
	})
	a.settingChoice(keep, keepOptions, func(c *state.Config) string { return c.CleanupRulesFor("").KeepWhen }, func(v string) map[string]any { return patch("worktreeKeepWhen")(v) })
	toggle("worktreeOnDelete", "When the thread is deleted", "", func(r state.CleanupRules) bool { return r.OnDelete })
	toggle("worktreeOnMerge", "When the pull request is merged", "", func(r state.CleanupRules) bool { return r.OnMerge })
	days("worktreeSettledAfterDays", "After the thread is settled", "", []float64{0, 1, 3, 7, 14, 30, 90}, func(r state.CleanupRules) *float64 { return r.SettledAfter })
	days("worktreeAfterDays", "When inactive for", "Also of threads that are not settled.", []float64{1, 3, 7, 14, 30, 60, 90}, func(r state.CleanupRules) *float64 { return r.AfterDays })
	toggle("worktreeUnchanged", "When it has no new commits", "Once the thread is settled or archived.", func(r state.CleanupRules) bool { return r.Unchanged })
}
