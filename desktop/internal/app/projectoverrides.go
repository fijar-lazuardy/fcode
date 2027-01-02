package app

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

const (
	worktreeCleanupKey   = "worktreeCleanup"
	projectDropdownWidth = 180
)

const sameAsServerLabel = "Same as server"

// updateProjectSetting saves a project-scoped ServerSettingsPatch on pg,
// keeping changes serialized with scripts and other mutations on the page.
func (a *App) updateProjectSetting(e *Env, id string, patch map[string]any, errSlot *string, done func(error)) {
	pg := a.projectPage
	if pg.busy {
		if done != nil {
			done(nil)
		}
		return
	}
	e.lock()
	seq := e.config.SettingsSeq
	e.unlock()
	if seq == 0 {
		return
	}
	pg.busy, *errSlot = true, ""
	later(a, func(ctx context.Context) (json.RawMessage, error) {
		return e.backend.Call(ctx, "server.updateSettings", map[string]any{"patch": patch})
	}, func(raw json.RawMessage, err error) {
		pg.busy = false
		if err != nil {
			a.projectFailed(pg, errSlot, "Not saved: "+friendly(err))
		} else {
			e.lock()
			e.config.ApplySettings(raw, seq)
			e.unlock()
		}
		if done != nil {
			done(err)
		}
	})
}

func (a *App) projectOverridesSection(e *Env, id string, off func() bool) {
	pg := a.projectPage
	failure := func(msg *string) {
		text := live(a, func() string { return *msg })
		ui.Show(func() bool { return text() != "" }, func() {
			ui.Text(text).Role(ui.RoleAlert).Style(textSmall, s.TextColor(s.Palette.Danger), s.Margin(8, 0, 0, 0))
		})
	}

	sectionHeading("New threads", nil)
	settingsCard(func() {
		a.projectModelRow(e, id, off)
		divided(func() { a.projectModeRow(e, id, off) })
		ui.Show(live(a, func() bool { return len(e.config.AgentTeams()) > 0 }), func() {
			divided(func() { a.projectTeamRow(e, id, off) })
		})
	})
	failure(&pg.defaultsErr)

	sectionHeading("Worktree cleanup", nil)
	settingsCard(func() { a.projectCleanupRows(e, id, off) })
	failure(&pg.cleanupErr)

	ids := live(a, func() []string { return e.config.InstanceIDs() })
	ui.Show(func() bool { return len(ids()) > 0 }, func() {
		sectionHeading("Providers", nil)
		settingsCard(func() {
			ui.For(ids, func(instanceID string) string { return instanceID }, func(instanceID string) {
				first := func() bool { all := ids(); return len(all) > 0 && all[0] == instanceID }
				dividedUnlessFirst(first, func() {
					a.projectProviderRow(e, id, instanceID, off)
				})
			})
		})
		failure(&pg.providersErr)
	})
}

func projectDropdownTrigger[V ui.StringValue](label V, open *ui.Signal[bool], off func() bool, body func()) ui.Element {
	return chooserButton(label, open.Get).Disabled(off).
		Style(s.Width(scaled(projectDropdownWidth)), s.MaxWidth(s.Percent(100)), s.Shrink(1)).
		Children(func() {
			body()
			ui.Spacer()
			dropdownArrow()
		}).
		OnClick(func() { open.Set(!open.Peek()) })
}

func (a *App) projectProviderRow(e *Env, projectID, instanceID string, off func() bool) {
	pg := a.projectPage
	locked := live(a, func() bool { return e.config.Policy.Locks("providerInstances") })
	disabled := func() bool { return off() || locked() }
	get := func() state.Instance { return e.config.Instance(instanceID) }
	driver := ui.Untrack(live(a, func() string { return get().Driver }))
	name := live(a, func() string { return instanceName(get()) })
	overrideIdx := live(a, func() int {
		switch on := e.config.ProjectProviderOverride(projectID, instanceID); {
		case on == nil:
			return 0
		case *on:
			return 1
		default:
			return 2
		}
	})
	labels := []string{"Same as server", "On", "Off"}
	open := pg.cleanupMenus["provider/"+instanceID]
	if open == nil {
		open = ui.NewSignal(false)
		pg.cleanupMenus["provider/"+instanceID] = open
	}
	detail := live(a, func() string {
		if e.config.ProjectProviderOverride(projectID, instanceID) != nil {
			return "Only for this project."
		}
		if get().Enabled {
			return "Same as the server: on."
		}
		return "Same as the server: off."
	})
	ui.Row().Style(s.Wrap(true), s.GapX(16), s.GapY(8), s.Padding(12, 0), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Basis(140), s.MinWidth(0), s.Gap(4)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				providerIcon(driver, driverName(driver), 16)
				ui.Text(name).Style(textBody, s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
			})
			ui.Text(detail).Style(textSmall, s.TextColor(s.Palette.TextMuted))
			a.projectLockNote(e, "providerInstances")
		})
		b := projectDropdownTrigger(func() string { return "Project provider: " + name() + ": " + labels[overrideIdx()] }, open, disabled, func() {
			ui.Text(func() string { return labels[overrideIdx()] }).Style(textControl, s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
		})
		choicePanel(b, open, projectDropdownWidth, ui.Placement{Align: s.End, Offset: 6}, "", func() []choice {
			var out []choice
			for i, label := range labels {
				out = append(out, choice{
					key:    "provider-override-" + strconv.Itoa(i),
					label:  label,
					chosen: func() bool { return overrideIdx() == i },
					pick: a.do(func() {
						open.Set(false)
						if i == ui.Untrack(overrideIdx) {
							return
						}
						var want *bool
						if i == 1 {
							on := true
							want = &on
						} else if i == 2 {
							offVal := false
							want = &offVal
						}
						e.lock()
						patch := e.config.ProjectProviderPatch(projectID, instanceID, want)
						e.unlock()
						a.updateProjectSetting(e, projectID, patch, &pg.providersErr, nil)
					}),
				})
			}
			return out
		})
	})
}

func (a *App) projectLockNote(e *Env, key string) {
	text := live(a, func() string {
		if e.config.Policy.Locks(key) {
			return "Set by " + e.config.Policy.Organization + ". You can't change it here."
		}
		return ""
	})
	ui.Show(func() bool { return text() != "" }, func() {
		ui.Text(text).Style(textSmall, s.TextColor(s.Palette.TextMuted))
	})
}

func (a *App) projectModelRow(e *Env, id string, off func() bool) {
	pg := a.projectPage
	own := live(a, func() bool { return e.config.HasOwn(id, defaultModelKey) })
	locked := live(a, func() bool { return e.config.Policy.Locks(defaultModelKey) })
	disabled := func() bool { return off() || locked() }
	m := modelSetting{
		key: defaultModelKey, label: "Default model", off: disabled,
		selected:  func(c *state.Config) *state.ModelSelection { return c.ProjectModel(id) },
		offers:    func(state.Provider) bool { return true },
		automatic: "the first provider that works",
		gone:      ", but new threads still use it",
		save: func(value any) {
			e.lock()
			patch := e.config.ProjectPatch(id, defaultModelKey, value)
			e.unlock()
			a.updateProjectSetting(e, id, patch, &pg.defaultsErr, nil)
		},
	}
	shown := a.shownModel(e, m)
	serverModel := a.shownModel(e, modelSetting{
		key: defaultModelKey, label: "Default model",
		selected:  func(c *state.Config) *state.ModelSelection { return c.DefaultModel },
		offers:    func(state.Provider) bool { return true },
		automatic: "the first provider that works",
	})
	detail := func() string {
		if own() {
			if !shown().usable && shown().detail != "" {
				return "Only for this project · " + shown().detail
			}
			return "Only for this project."
		}
		sm := serverModel()
		if sm.instance == "" {
			return "Same as the server: the first provider that works."
		}
		return "Same as the server: " + sm.name + "."
	}
	detailColor := func() s.Color {
		if !shown().usable {
			return s.Palette.Warning
		}
		return s.Palette.TextMuted
	}
	ui.Row().Style(s.Wrap(true), s.GapX(16), s.GapY(8), s.Padding(12, 0), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Basis(140), s.MinWidth(0), s.Gap(4)).Children(func() {
			ui.Text("Model").Style(textBody)
			ui.Text(detail).Style(textSmall, s.TextColor(detailColor))
			a.projectLockNote(e, defaultModelKey)
		})
		a.projectModelButton(e, id, m, shown, disabled, own)
	})
}

func (a *App) projectModelButton(e *Env, id string, m modelSetting, shown func() shownModel, off, own func() bool) {
	pg := a.projectPage
	open, query := pg.modelOpen, pg.modelQuery
	triggerLabel := func() string {
		if !own() {
			return sameAsServerLabel
		}
		return shown().name
	}
	b := chooserButton(func() string { return "Default model: " + triggerLabel() }, open.Get).Disabled(off).
		Style(s.Width(scaled(projectDropdownWidth)), s.MaxWidth(s.Percent(100)), s.Shrink(1)).
		Children(func() {
			ui.Show(own, func() {
				ui.DynamicOn(func() pickerProvider {
					cur := shown()
					return pickerProvider{cur.instance, cur.driver, firstNonEmpty(cur.instance, cur.name)}
				}, func(p pickerProvider) {
					if p.instance == "" {
						ui.Icon(iconSparkles).Style(iconSize(16), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
						return
					}
					providerIcon(p.driver, p.name, 16)
				})
			})
			ui.Text(triggerLabel).Style(textControl, s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
			ui.Spacer()
			dropdownArrow()
		}).
		OnClick(a.do(func() {
			query.Set("")
			open.Set(!open.Peek())
		}))
	models := ui.NewMemoFunc(live(a, func() []pickerModel {
		var out []pickerModel
		for _, p := range usableProviders(&e.config, id) {
			out = append(out, pickerModels([]state.Provider{p}, p.InstanceID, query.Get())...)
		}
		return out
	}), slices.Equal)
	current := live(a, func() [2]string {
		if sel := m.selected(&e.config); sel != nil {
			return [2]string{sel.InstanceID, sel.Model}
		}
		return [2]string{}
	})
	pick := func(key [2]string, value any) func() {
		return a.do(func() {
			open.Set(false)
			if !ui.Untrack(own) || ui.Untrack(current) != key {
				m.save(value)
			}
		})
	}
	framedPopover(b, open, 320, s.Of(s.Padding(8), s.Gap(8)), ui.Placement{Align: s.End, Offset: 6}, func() {
		findField(query).Placeholder("Search models…").Label("Search models").AutoFocus()
		ui.ScrollView().Style(s.MaxHeight(320)).Children(func() {
			ui.Column().Style(s.Gap(listGap)).Children(func() {
				ui.Show(func() bool { return query.Get() == "" }, func() {
					defaultModelRow("same-as-server", "Same as server", "", func() { ui.Icon(iconServer).Style(iconSize(16), s.TextColor(s.Palette.TextMuted)) },
						func() bool { return !own() }).OnClick(a.do(func() {
						open.Set(false)
						if ui.Untrack(own) {
							e.lock()
							patch := e.config.ProjectReset(id, defaultModelKey)
							e.unlock()
							a.updateProjectSetting(e, id, patch, &pg.defaultsErr, nil)
						}
					}))
					defaultModelRow("", "Automatic", "", func() { ui.Icon(iconSparkles).Style(iconSize(16), s.TextColor(s.Palette.TextMuted)) },
						func() bool { return own() && current() == [2]string{} }).OnClick(pick([2]string{}, nil))
				}, func() {
					ui.Show(func() bool { return len(models.Get()) == 0 }, func() {
						ui.Text("No models match.").Style(textSmall, s.TextColor(s.Palette.TextMuted), s.Padding(8))
					})
				})
				ui.For(models, func(pm pickerModel) string { return pm.provider.instance + "/" + pm.slug }, func(pm pickerModel) {
					key := [2]string{pm.provider.instance, pm.slug}
					defaultModelRow(key[0]+"/"+key[1], pm.name, pm.provider.name, func() { providerIcon(pm.provider.driver, pm.provider.name, 16) },
						func() bool { return own() && current() == key }).
						OnClick(pick(key, state.ModelSelection{InstanceID: key[0], Model: key[1]}))
				})
			})
		})
	})
}

func (a *App) projectModeRow(e *Env, id string, off func() bool) {
	pg := a.projectPage
	own := live(a, func() bool { return e.config.HasOwn(id, defaultModeKey) })
	locked := live(a, func() bool { return e.config.Policy.Locks(defaultModeKey) })
	disabled := func() bool { return off() || locked() }
	mode := live(a, func() string { return e.config.NewThreadRuntimeMode("", id, state.Provider{}) })
	serverMode := live(a, func() string { return e.config.NewThreadRuntimeMode("", "", state.Provider{}) })
	open := pg.modeOpen
	detail := func() string {
		if own() {
			return "Only for this project."
		}
		return "Same as the server: " + permission(serverMode()).label + "."
	}
	triggerLabel := func() string {
		if !own() {
			return sameAsServerLabel
		}
		return permission(mode()).label
	}
	ui.Row().Style(s.Wrap(true), s.GapX(16), s.GapY(8), s.Padding(12, 0), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Basis(140), s.MinWidth(0), s.Gap(4)).Children(func() {
			ui.Text("Permission").Style(textBody)
			ui.Text(detail).Style(textSmall, s.TextColor(s.Palette.TextMuted))
			a.projectLockNote(e, defaultModeKey)
		})
		fg := s.TextColor(func() s.Color { return permissionColor(mode()) })
		b := chooserButton(func() string { return "Default permissions: " + triggerLabel() }, open.Get).Disabled(disabled).
			Style(s.Width(scaled(projectDropdownWidth)), s.MaxWidth(s.Percent(100)), s.Shrink(1)).
			Children(func() {
				ui.Show(own, func() {
					ui.Icon(func() *ui.SVG { return permission(mode()).icon }).Style(iconSize(16), fg, s.NoShrink(true))
				})
				ui.Text(triggerLabel).Style(textControl, s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
				ui.Spacer()
				dropdownArrow()
			}).
			OnClick(a.do(func() { open.Set(!open.Peek()) }))
		popover(b, open, 320, ui.Placement{Align: s.End, Offset: 6}, func() {
			listRow("Same as server", func() bool { return !own() }).Key("permission-same-as-server").
				Style(tall(32), s.Padding(0, 8)).
				Children(func() {
					ui.Icon(iconServer).Style(iconSize(16), s.TextColor(s.Palette.TextMuted))
					ui.Text("Same as server").Style(textControl, s.Grow(1), s.MinWidth(0), s.SingleLine(true))
					checkMark(func() bool { return !own() })
				}).OnClick(a.do(func() {
				open.Set(false)
				if ui.Untrack(own) {
					e.lock()
					patch := e.config.ProjectReset(id, defaultModeKey)
					e.unlock()
					a.updateProjectSetting(e, id, patch, &pg.defaultsErr, nil)
				}
			}))
			for _, m := range state.RuntimeModes {
				a.permissionRow(e, m, disabled, func() bool { return own() && mode() == m }).OnClick(a.do(func() {
					open.Set(false)
					if !ui.Untrack(own) || ui.Untrack(mode) != m {
						e.lock()
						patch := e.config.ProjectPatch(id, defaultModeKey, m)
						e.unlock()
						a.updateProjectSetting(e, id, patch, &pg.defaultsErr, nil)
					}
				}))
			}
		})
	})
}

var cleanupModes = []string{"", "off", "custom"}
var cleanupLabels = []string{"Same as server", "Off", "Custom"}

func (a *App) projectCleanupRows(e *Env, id string, off func() bool) {
	pg := a.projectPage
	locked := live(a, func() bool { return e.config.Policy.Locks(worktreeCleanupKey) })
	disabled := func() bool { return off() || locked() }
	mode := live(a, func() string { return e.config.ProjectCleanup(id) })
	idx := func() int { return max(0, slices.Index(cleanupModes, mode())) }
	open := pg.cleanupMenus["policy"]
	if open == nil {
		open = ui.NewSignal(false)
		pg.cleanupMenus["policy"] = open
	}
	muted := s.TextColor(s.Palette.TextMuted)

	ui.Row().Style(s.Wrap(true), s.GapX(16), s.GapY(8), s.Padding(12, 0), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Basis(140), s.MinWidth(0), s.Gap(4)).Children(func() {
			ui.Text("Delete old worktrees").Style(textBody)
			ui.Text(live(a, func() string {
				if e.config.ProjectCleanup(id) != "" {
					return "Only for this project."
				}
				if rules := e.config.CleanupRulesFor(""); rules.Any() {
					return "Same as the server: deletes worktrees of a thread that " + strings.TrimSuffix(rulesText(rules), ".") + "."
				}
				return "Same as the server: off."
			})).Style(textSmall, muted)
			a.projectLockNote(e, worktreeCleanupKey)
		})
		b := projectDropdownTrigger(func() string { return "Worktree cleanup policy: " + cleanupLabels[idx()] }, open, disabled, func() {
			ui.Text(func() string { return cleanupLabels[idx()] }).Style(textControl, s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
		})
		choicePanel(b, open, projectDropdownWidth, ui.Placement{Align: s.End, Offset: 6}, "", func() []choice {
			var out []choice
			for i, label := range cleanupLabels {
				want := cleanupModes[i]
				out = append(out, choice{
					key:    "cleanup-mode-" + label,
					label:  label,
					chosen: func() bool { return mode() == want },
					pick: a.do(func() {
						open.Set(false)
						if want == ui.Untrack(mode) {
							return
						}
						e.lock()
						var patch map[string]any
						if want == "" {
							patch = e.config.ProjectReset(id, worktreeCleanupKey)
						} else {
							patch = e.config.ProjectCleanupPatch(id, want)
						}
						e.unlock()
						a.updateProjectSetting(e, id, patch, &pg.cleanupErr, nil)
					}),
				})
			}
			return out
		})
	})

	ui.Show(func() bool { return mode() == "custom" }, func() {
		rulePatch := func(name string, value any) {
			e.lock()
			patch := e.config.ProjectCleanupRulePatch(id, name, value)
			e.unlock()
			a.updateProjectSetting(e, id, patch, &pg.cleanupErr, nil)
		}
		choiceRow := func(name, title string, detail func() string, options []settingOption, value func(state.CleanupRules) string) {
			divided(func() {
				open := pg.cleanupMenus[name]
				if open == nil {
					open = ui.NewSignal(false)
					pg.cleanupMenus[name] = open
				}
				current := live(a, func() string { return value(e.config.CleanupRulesFor(id)) })
				label := func() string {
					if i := slices.IndexFunc(options, func(o settingOption) bool { return o.value == current() }); i >= 0 {
						return options[i].label
					}
					return current()
				}
				ui.Row().Style(s.Wrap(true), s.GapX(16), s.GapY(8), s.Padding(12, 0), s.Align(s.Center)).Children(func() {
					ui.Column().Style(s.Grow(1), s.Basis(110), s.MinWidth(0), s.Gap(4)).Children(func() {
						ui.Text(title).Style(textBody)
						if detail != nil {
							ui.Text(detail).Style(textSmall, muted)
						}
					})
					b := projectDropdownTrigger(func() string { return title + ": " + label() }, open, disabled, func() {
						ui.Text(label).Style(textControl, s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
					})
					width := float32(320)
					if options[0].detail == "" {
						width = projectDropdownWidth
					}
					choicePanel(b, open, width, ui.Placement{Align: s.End, Offset: 6}, "", func() []choice {
						var out []choice
						for _, o := range options {
							out = append(out, choice{key: "project-option-" + o.value, label: o.label, note: o.detail, chosen: live(a, func() bool { return current() == o.value }), pick: a.do(func() {
								open.Set(false)
								if ui.Untrack(current) != o.value {
									if name == "worktreeKeepWhen" {
										rulePatch(name, o.value)
									} else if d, err := strconv.ParseFloat(o.value, 64); err == nil {
										rulePatch(name, d)
									} else {
										rulePatch(name, nil)
									}
								}
							})})
						}
						return out
					})
				})
			})
		}
		toggleRow := func(name, title, detail string, value func(state.CleanupRules) bool) {
			divided(func() {
				on := ui.NewSignal(false)
				ui.Watch(live(a, func() bool { return value(e.config.CleanupRulesFor(id)) }), func(now, _ bool) { on.Set(now) })
				ui.Row().Style(s.Wrap(true), s.GapX(16), s.GapY(8), s.Padding(12, 0), s.Align(s.Center)).Children(func() {
					ui.Column().Style(s.Grow(1), s.Basis(110), s.MinWidth(0), s.Gap(4)).Children(func() {
						ui.Text(title).Style(textBody)
						if detail != "" {
							ui.Text(detail).Style(textSmall, muted)
						}
					})
					toggle(on).Label("Project: " + title).Disabled(disabled).OnChange(a.do(func() {
						val := on.Peek()
						e.lock()
						patch := e.config.ProjectCleanupRulePatch(id, name, val)
						e.unlock()
						a.updateProjectSetting(e, id, patch, &pg.cleanupErr, func(error) {
							e.lock()
							defer e.unlock()
							on.Set(value(e.config.CleanupRulesFor(id)))
						})
					}))
				})
			})
		}
		days := func(name, title, detail string, values []float64, value func(state.CleanupRules) *float64) {
			options := []settingOption{{label: "Never"}}
			for _, d := range values {
				options = append(options, settingOption{value: daysValue(&d), label: daysLabel(d)})
			}
			var detailFn func() string
			if detail != "" {
				detailFn = plain(detail)
			}
			choiceRow(name, title, detailFn, options, func(r state.CleanupRules) string {
				d := value(r)
				if d != nil && !slices.Contains(values, *d) {
					return daysLabel(*d)
				}
				return daysValue(d)
			})
		}

		keepDetail := live(a, func() string {
			now := e.config.CleanupRulesFor(id).KeepWhen
			for _, o := range keepOptions {
				if o.value == now {
					return o.detail
				}
			}
			return ""
		})
		choiceRow("worktreeKeepWhen", "Never delete one with", keepDetail, keepOptions, func(r state.CleanupRules) string { return r.KeepWhen })
		toggleRow("worktreeOnDelete", "When the thread is deleted", "", func(r state.CleanupRules) bool { return r.OnDelete })
		toggleRow("worktreeOnMerge", "When the pull request is merged", "", func(r state.CleanupRules) bool { return r.OnMerge })
		days("worktreeSettledAfterDays", "After the thread is settled", "", []float64{0, 1, 3, 7, 14, 30, 90}, func(r state.CleanupRules) *float64 { return r.SettledAfter })
		days("worktreeAfterDays", "When inactive for", "Also of threads that are not settled.", []float64{1, 3, 7, 14, 30, 60, 90}, func(r state.CleanupRules) *float64 { return r.AfterDays })
		toggleRow("worktreeUnchanged", "When it has no new commits", "Once the thread is settled or archived.", func(r state.CleanupRules) bool { return r.Unchanged })
	})
}
