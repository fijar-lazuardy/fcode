package app

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

const worktreeCleanupKey = "worktreeCleanup"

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
			ui.Text(text).Role(ui.RoleAlert).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
		})
	}

	sectionLabel("Defaults").Style(s.Margin(12, 0, 0, 0))
	card().Children(func() {
		a.projectModelRow(e, id, off)
		divided(func() { a.projectModeRow(e, id, off) })
		ui.Show(live(a, func() bool { return len(e.config.AgentTeams()) > 0 }), func() {
			divided(func() { a.projectTeamRow(e, id, off) })
		})
	})
	failure(&pg.defaultsErr)

	sectionLabel("Worktree cleanup").Style(s.Margin(12, 0, 0, 0))
	card().Children(func() { a.projectCleanupRows(e, id, off) })
	failure(&pg.cleanupErr)

	ids := live(a, func() []string { return e.config.InstanceIDs() })
	ui.Show(func() bool { return len(ids()) > 0 }, func() {
		sectionLabel("Providers").Style(s.Margin(12, 0, 0, 0))
		card().Children(func() {
			ui.For(ids, func(instanceID string) string { return instanceID }, func(instanceID string) {
				first := func() bool { all := ids(); return len(all) > 0 && all[0] == instanceID }
				ui.Column().Style(s.BorderColor(s.Palette.Border), s.Dynamic(func() s.Attr {
					if first() {
						return s.Attr{}
					}
					return s.BorderWidth(1, 0, 0, 0)
				})).Children(func() { a.projectProviderRow(e, id, instanceID, off) })
			})
		})
		failure(&pg.providersErr)
	})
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
	idx := ui.NewSignal(0)
	ui.Watch(overrideIdx, func(now, _ int) { idx.Set(now) })
	detail := live(a, func() string {
		if on := e.config.ProjectProviderOverride(projectID, instanceID); on != nil {
			if *on {
				return "On for this project"
			}
			return "Off for this project"
		}
		if get().Enabled {
			return "Following server · on"
		}
		return "Following server · off"
	})
	ui.Row().Style(s.Wrap(true), s.Gap(12), s.GapY(6), s.Padding(12, 16), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Basis(140), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				providerIcon(driver, driverName(driver), 16)
				ui.Text(name).Style(s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
			})
			ui.Text(detail).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			a.projectLockNote(e, "providerInstances")
		})
		segmented(idx, "Follow server", "On", "Off").Label(func() string { return "Project provider: " + name() }).Disabled(disabled).OnChange(a.do(func() {
			wantIdx := idx.Peek()
			if wantIdx == ui.Untrack(overrideIdx) {
				return
			}
			var want *bool
			if wantIdx == 1 {
				on := true
				want = &on
			} else if wantIdx == 2 {
				offVal := false
				want = &offVal
			}
			e.lock()
			patch := e.config.ProjectProviderPatch(projectID, instanceID, want)
			e.unlock()
			a.updateProjectSetting(e, projectID, patch, &pg.providersErr, func(err error) {
				if err != nil {
					idx.Set(ui.Untrack(overrideIdx))
				}
			})
		}))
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
		ui.Text(text).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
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
		automatic: "The first available provider's own default.",
		gone:      ", but new threads still use it",
		save: func(value any) {
			e.lock()
			patch := e.config.ProjectPatch(id, defaultModelKey, value)
			e.unlock()
			a.updateProjectSetting(e, id, patch, &pg.defaultsErr, nil)
		},
	}
	shown := a.shownModel(e, m)
	detail := func() string {
		prefix := "Following server"
		if own() {
			prefix = "Custom for this project"
		}
		if d := shown().detail; d != "" {
			return prefix + " · " + d
		}
		return prefix
	}
	detailColor := func() s.Color {
		if shown().usable {
			return s.Palette.TextMuted
		}
		return s.Palette.Warning
	}
	ui.Row().Style(s.Wrap(true), s.Gap(12), s.GapY(6), s.Padding(12, 16), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Basis(140), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text("Model")
			ui.Text(detail).Style(s.FontSize(12), s.TextColor(detailColor))
			a.projectLockNote(e, defaultModelKey)
		})
		ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Show(func() bool { return own() && !locked() }, func() {
				ui.Button("Follow server").Label("Follow server: Default model").Disabled(disabled).OnClick(a.do(func() {
					e.lock()
					patch := e.config.ProjectReset(id, defaultModelKey)
					e.unlock()
					a.updateProjectSetting(e, id, patch, &pg.defaultsErr, nil)
				}))
			})
			a.projectModelButton(e, id, m, shown, disabled, own)
		})
	})
}

func (a *App) projectModelButton(e *Env, id string, m modelSetting, shown func() shownModel, off, own func() bool) {
	pg := a.projectPage
	open, query := pg.modelOpen, pg.modelQuery
	b := ui.ButtonBase().Label(func() string { return "Default model: " + shown().name }).Disabled(off).
		Style(s.Padding(6, 10), s.Radius(8), s.Gap(6), s.Align(s.Center), s.MinWidth(0), s.MaxWidth(280), s.Shrink(1),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border), lit(open.Get, s.Palette.SurfacePressed, s.Palette.SurfaceHover)).
		Children(func() {
			ui.DynamicOn(func() pickerProvider {
				cur := shown()
				return pickerProvider{cur.instance, cur.driver, firstNonEmpty(cur.instance, cur.name)}
			}, func(p pickerProvider) {
				if p.instance == "" {
					ui.Icon(iconSparkles).Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted))
					return
				}
				providerIcon(p.driver, p.name, 15)
			})
			ui.Text(func() string { return shown().name }).Style(s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
			ui.Icon(iconChevron).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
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
			if !own() || current() != key {
				m.save(value)
			}
		})
	}
	width := fitWindow(320)
	ui.PopoverBase(b, open, func(panel ui.Element) {
		panel.Style(panelLook, s.Width(width))
		ui.Column().Style(s.Gap(6), s.Padding(8)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Padding(4, 8), s.BorderColor(s.Palette.Accent), s.BorderWidth(0, 0, 1, 0)).Children(func() {
				ui.Icon(iconSearch).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
				ui.TextInputBase(query).Placeholder("Search models…").Label("Search models").AutoFocus().Style(caret, s.Grow(1))
			})
			ui.ScrollView().Style(s.MaxHeight(320)).Children(func() {
				ui.Column().Style(s.Gap(2)).Children(func() {
					ui.Show(func() bool { return query.Get() == "" }, func() {
						defaultModelRow("", "Automatic", "", func() { ui.Icon(iconSparkles).Style(s.FontSize(16), s.TextColor(s.Palette.TextMuted)) },
							func() bool { return current() == [2]string{} }).OnClick(pick([2]string{}, nil))
					}, func() {
						ui.Show(func() bool { return len(models.Get()) == 0 }, func() {
							ui.Text("No models match.").Style(s.TextColor(s.Palette.TextMuted), s.Padding(8))
						})
					})
					ui.For(models, func(pm pickerModel) string { return pm.provider.instance + "/" + pm.slug }, func(pm pickerModel) {
						key := [2]string{pm.provider.instance, pm.slug}
						defaultModelRow(key[0]+"/"+key[1], pm.name, pm.provider.name, func() { providerIcon(pm.provider.driver, pm.provider.name, 16) },
							func() bool { return current() == key }).
							OnClick(pick(key, state.ModelSelection{InstanceID: key[0], Model: key[1]}))
					})
				})
			})
		})
	}, ui.Placement{Align: s.End, Offset: 6})
}

func (a *App) projectModeRow(e *Env, id string, off func() bool) {
	pg := a.projectPage
	own := live(a, func() bool { return e.config.HasOwn(id, defaultModeKey) })
	locked := live(a, func() bool { return e.config.Policy.Locks(defaultModeKey) })
	disabled := func() bool { return off() || locked() }
	mode := live(a, func() string { return e.config.NewThreadRuntimeMode("", id, state.Provider{}) })
	open := pg.modeOpen
	detail := func() string {
		prefix := "Following server"
		if own() {
			prefix = "Custom for this project"
		}
		return prefix + " · " + permission(mode()).description
	}
	ui.Row().Style(s.Wrap(true), s.Gap(12), s.GapY(6), s.Padding(12, 16), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Basis(140), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text("Permissions")
			ui.Text(detail).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			a.projectLockNote(e, defaultModeKey)
		})
		ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Show(func() bool { return own() && !locked() }, func() {
				ui.Button("Follow server").Label("Follow server: Permissions").Disabled(disabled).OnClick(a.do(func() {
					e.lock()
					patch := e.config.ProjectReset(id, defaultModeKey)
					e.unlock()
					a.updateProjectSetting(e, id, patch, &pg.defaultsErr, nil)
				}))
			})
			fg := s.TextColor(func() s.Color { return permissionColor(mode()) })
			b := ui.ButtonBase().Label(func() string { return "Default permissions: " + permission(mode()).label }).Disabled(disabled).
				Style(s.Padding(6, 10), s.Radius(8), s.Gap(6), s.Align(s.Center), s.MinWidth(0), s.MaxWidth(280), s.Shrink(1),
					s.BorderWidth(1), s.BorderColor(s.Palette.Border), lit(open.Get, s.Palette.SurfacePressed, s.Palette.SurfaceHover)).
				Children(func() {
					ui.Icon(func() *ui.SVG { return permission(mode()).icon }).Style(s.FontSize(15), fg)
					ui.Text(func() string { return permission(mode()).label }).Style(s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
					ui.Icon(iconChevron).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
				}).
				OnClick(a.do(func() { open.Set(!open.Peek()) }))
			width := fitWindow(320)
			ui.PopoverBase(b, open, func(panel ui.Element) {
				panel.Style(panelLook, s.Width(width))
				ui.Column().Style(s.Gap(2), s.Padding(8)).Children(func() {
					for _, m := range state.RuntimeModes {
						a.permissionRow(e, m, disabled, func() bool { return mode() == m }).OnClick(a.do(func() {
							open.Set(false)
							if !own() || mode() != m {
								e.lock()
								patch := e.config.ProjectPatch(id, defaultModeKey, m)
								e.unlock()
								a.updateProjectSetting(e, id, patch, &pg.defaultsErr, nil)
							}
						}))
					}
				})
			}, ui.Placement{Align: s.End, Offset: 6})
		})
	})
}

var cleanupModes = []string{"", "off", "custom"}

func (a *App) projectCleanupRows(e *Env, id string, off func() bool) {
	pg := a.projectPage
	locked := live(a, func() bool { return e.config.Policy.Locks(worktreeCleanupKey) })
	disabled := func() bool { return off() || locked() }
	mode := live(a, func() string { return e.config.ProjectCleanup(id) })
	idx := ui.NewSignal(0)
	ui.Watch(mode, func(now, _ string) {
		idx.Set(max(0, slices.Index(cleanupModes, now)))
	})
	muted := s.TextColor(s.Palette.TextMuted)

	ui.Row().Style(s.Wrap(true), s.Gap(12), s.GapY(6), s.Padding(12, 16), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Basis(140), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text("Cleanup policy")
			ui.Text(live(a, func() string {
				switch e.config.ProjectCleanup(id) {
				case "off":
					return "Worktrees of this project are never deleted automatically."
				case "custom":
					return "This project uses its own cleanup rules."
				}
				if rules := e.config.CleanupRulesFor(""); rules.Any() {
					return "Following server · deletes worktrees of a thread that " + rulesText(rules)
				}
				return "Following server · off"
			})).Style(s.FontSize(12), muted)
			a.projectLockNote(e, worktreeCleanupKey)
		})
		segmented(idx, "Follow server", "Off", "Custom").Label("Worktree cleanup policy").Disabled(disabled).OnChange(a.do(func() {
			want := cleanupModes[idx.Peek()]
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
			a.updateProjectSetting(e, id, patch, &pg.cleanupErr, func(err error) {
				if err != nil {
					e.lock()
					cur := e.config.ProjectCleanup(id)
					e.unlock()
					idx.Set(max(0, slices.Index(cleanupModes, cur)))
				}
			})
		}))
	})

	ui.Show(func() bool { return mode() == "custom" }, func() {
		rulePatch := func(name string, value any) {
			e.lock()
			patch := e.config.ProjectCleanupRulePatch(id, name, value)
			e.unlock()
			a.updateProjectSetting(e, id, patch, &pg.cleanupErr, nil)
		}
		choice := func(name, title string, detail func() string, options []settingOption, value func(state.CleanupRules) string) {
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
				ui.Row().Style(s.Wrap(true), s.Gap(12), s.GapY(6), s.Padding(12, 16), s.Align(s.Center)).Children(func() {
					ui.Column().Style(s.Grow(1), s.Basis(110), s.MinWidth(0), s.Gap(2)).Children(func() {
						ui.Text(title)
						if detail != nil {
							ui.Text(detail).Style(s.FontSize(12), muted)
						}
					})
					b := ui.ButtonBase().Label(func() string { return title + ": " + label() }).Disabled(disabled).
						Style(s.Padding(6, 10), s.Radius(8), s.Gap(6), s.Align(s.Center), s.MinWidth(0), s.MaxWidth(280), s.Shrink(1),
							s.BorderWidth(1), s.BorderColor(s.Palette.Border), lit(open.Get, s.Palette.SurfacePressed, s.Palette.SurfaceHover)).
						Children(func() {
							ui.Text(label).Style(s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
							ui.Icon(iconChevron).Style(s.FontSize(14), muted)
						}).
						OnClick(a.do(func() { open.Set(!open.Peek()) }))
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
									menuRow("project-option-"+o.value, o.label).Description(o.detail).Children(func() {
										ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
											ui.Text(o.label)
											if o.detail != "" {
												ui.Text(o.detail).Style(s.FontSize(12), muted)
											}
										})
										ui.Show(func() bool { return current() == o.value }, func() { ui.Icon(iconCheck).Style(s.FontSize(14)) })
									}).OnClick(a.do(func() {
										open.Set(false)
										if current() != o.value {
											if name == "worktreeKeepWhen" {
												rulePatch(name, o.value)
											} else if d, err := strconv.ParseFloat(o.value, 64); err == nil {
												rulePatch(name, d)
											} else {
												rulePatch(name, nil)
											}
										}
									}))
								}
							})
						})
					}, ui.Placement{Align: s.End, Offset: 6})
				})
			})
		}
		toggle := func(name, title, detail string, value func(state.CleanupRules) bool) {
			divided(func() {
				on := ui.NewSignal(false)
				ui.Watch(live(a, func() bool { return value(e.config.CleanupRulesFor(id)) }), func(now, _ bool) { on.Set(now) })
				ui.Row().Style(s.Wrap(true), s.Gap(12), s.GapY(6), s.Padding(12, 16), s.Align(s.Center)).Children(func() {
					ui.Column().Style(s.Grow(1), s.Basis(110), s.MinWidth(0), s.Gap(2)).Children(func() {
						ui.Text(title)
						if detail != "" {
							ui.Text(detail).Style(s.FontSize(12), muted)
						}
					})
					ui.Switch(on, "").Label("Project: " + title).Disabled(disabled).OnChange(a.do(func() {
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
			choice(name, title, detailFn, options, func(r state.CleanupRules) string {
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
		choice("worktreeKeepWhen", "Never delete one with", keepDetail, keepOptions, func(r state.CleanupRules) string { return r.KeepWhen })
		toggle("worktreeOnDelete", "When the thread is deleted", "", func(r state.CleanupRules) bool { return r.OnDelete })
		toggle("worktreeOnMerge", "When the pull request is merged", "", func(r state.CleanupRules) bool { return r.OnMerge })
		days("worktreeSettledAfterDays", "After the thread is settled", "", []float64{0, 1, 3, 7, 14, 30, 90}, func(r state.CleanupRules) *float64 { return r.SettledAfter })
		days("worktreeAfterDays", "When inactive for", "Also of threads that are not settled.", []float64{1, 3, 7, 14, 30, 60, 90}, func(r state.CleanupRules) *float64 { return r.AfterDays })
		toggle("worktreeUnchanged", "When it has no new commits", "Once the thread is settled or archived.", func(r state.CleanupRules) bool { return r.Unchanged })
	})
}
