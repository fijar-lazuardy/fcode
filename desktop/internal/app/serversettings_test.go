package app

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

const settingsNow = `"snoozePresets":[{"kind":"after","minutes":60},{"kind":"after","minutes":180},{"kind":"at","day":"today","time":"18:00"},{"kind":"at","day":"tomorrow","time":"09:00"},{"kind":"at","day":"monday","time":"09:00"}],
	"sidebarAutoSettleAfterDays":7,"sidebarAutoSettleOnMerge":true,"sidebarAutoSettleKeepPullRequests":false,
	"textGenerationModelSelection":{"instanceId":"codex","model":"gpt"},"threadTitleInstructions":"",
	"branchNamingMode":"static","branchNamePrefix":"t3","branchNameInstructions":"","worktreeCleanup":null,
	"storageCleanup":{"worktreeKeepWhen":"uncommitted-changes","worktreeAfterDays":null,"worktreeSettledAfterDays":null,"worktreeOnMerge":false,"worktreeOnDelete":false,"worktreeUnchanged":false,"browserArtifactsAfterDays":null,"logsAfterDays":null}`

const none = "Never delete one with: Changed or new files"

func serverSettings(t *testing.T, page, settings, rest string) *harness {
	config := string(withSettings(twoModels, settings))
	h := openThreadDefaults(t, json.RawMessage(config[:len(config)-2]+rest+"}}"))
	h.resize(900, 1500)
	h.click(page)
	return h
}

func replaced(settings string, pairs ...string) string {
	return strings.NewReplacer(pairs...).Replace(settings)
}

type jsonMap = map[string]any

func (h *harness) replySettings(settings string) {
	h.b.reply["server.updateSettings"] = func(jsonMap) (any, error) { return json.RawMessage("{" + settings + "}"), nil }
}

func (h *harness) refuseSettings(why string) {
	h.b.reply["server.updateSettings"] = func(jsonMap) (any, error) { return nil, errors.New(why) }
}

// control is the switch, button or field called name, not the text beside it.
func (h *harness) control(name string) ui.AccessInfo {
	h.t.Helper()
	for _, info := range h.tt.AccessAll() {
		if info.Name == name && info.Role != ui.RoleText {
			return info
		}
	}
	h.t.Fatalf("no control %q in %q", name, h.tt.Texts())
	return ui.AccessInfo{}
}

func (h *harness) checked(name string) bool {
	h.t.Helper()
	return h.control(name).Checked
}

func TestThreadSettingsPage(t *testing.T) {
	h := serverSettings(t, "Threads", settingsNow, "")
	h.shows("In 3 hours", "Today at 18:00", "Monday at 09:00", "7 days", "GPT-6")
	h.snapshot("settings-threads")
}

// Each change goes alone: anything else sent along could undo what another
// client, or a newer server, has.
func TestServerSettingsAreSentAlone(t *testing.T) {
	h := serverSettings(t, "Threads", settingsNow, "")
	h.replySettings(replaced(settingsNow, `AfterDays":7`, `AfterDays":null`))
	h.click("When inactive for: 7 days")
	h.click("Never")
	want := []any{jsonMap{"sidebarAutoSettleAfterDays": nil}}
	h.wantPatches(want...)
	h.wantControl("When inactive for: Never") // before the stream has it
	if h.tt.HasText("Except threads with a pull request") {
		t.Fatal("an exception to what is off")
	}

	h.replySettings(settingsNow)
	h.click("When their pull request is merged")
	want = append(want, jsonMap{"sidebarAutoSettleOnMerge": false})
	h.wantPatches(want...)

	h.click("Title model: GPT-6")
	h.click("Claude Haiku")
	want = append(want, jsonMap{"textGenerationModelSelection": jsonMap{"instanceId": "claude", "model": "haiku"}})
	h.wantPatches(want...)

	h.click("Worktrees")
	h.click("When the thread is deleted")
	want = append(want, jsonMap{"storageCleanup": jsonMap{"worktreeOnDelete": true}})
	h.click("After the thread is settled: Never")
	h.click("Right away")
	want = append(want, jsonMap{"storageCleanup": jsonMap{"worktreeSettledAfterDays": 0.0}})
	h.wantPatches(want...)
}

func TestFailedSettingGoesBackAndSaysWhy(t *testing.T) {
	h := serverSettings(t, "Worktrees", settingsNow, "")
	h.refuseSettings("disk full")
	h.click("When the thread is deleted")
	h.shows("Not saved: disk full")
	if h.checked("When the thread is deleted") {
		t.Fatal("the switch shows what was not saved")
	}
	h.click("Names: Fixed prefix")
	h.click("Prefix by kind of work")
	h.wantControl("Names: Fixed prefix")
	h.replySettings(replaced(settingsNow, `OnDelete":false`, `OnDelete":true`))
	h.click("When the thread is deleted")
	if !h.checked("When the thread is deleted") {
		t.Fatal("not on after it was saved")
	}
}

func TestFailureIsToldAfterLeavingThePage(t *testing.T) {
	h := serverSettings(t, "Worktrees", settingsNow, "")
	h.refuseSettings("disk full")
	h.stale = true // a new view does not have the toast
	h.press("When the thread is deleted")
	h.press("About")
	h.settle()
	h.shows("“When the thread is deleted” for box not saved: disk full")
}

func TestLockedSettingsSayWhoSetThem(t *testing.T) {
	h := serverSettings(t, "Worktrees", settingsNow, `,"managedPolicy":{"organization":"Acme","lockedSettings":["storageCleanup","branchNamePrefix"]}`)
	h.shows("Set by Acme. You can't change it here.")
	h.snapshot("settings-worktrees-locked")
	for _, name := range []string{none, "When the thread is deleted", "When inactive for: Never", "Prefix"} {
		if !h.control(name).Disabled {
			t.Errorf("%q can be changed", name)
		}
	}
	h.wantControl("Names: Fixed prefix")
}

func TestCleanupSaysWhatIsLost(t *testing.T) {
	h := serverSettings(t, "Worktrees", settingsNow, "")
	h.shows("Files Git ignores, such as .env, are deleted for good.")
	h.snapshot("settings-worktrees")
	h.click(none)
	h.shows("So is the whole folder of a thread without a project.")
	h.snapshot("settings-worktrees-keep")
	h.replySettings(replaced(settingsNow, "uncommitted-changes", "tracked-changes"))
	h.click("Changed files only")
	h.wantPatches(jsonMap{"storageCleanup": jsonMap{"worktreeKeepWhen": "tracked-changes"}})
	h.shows("New files not added to Git")
}

// With cleanup off as a whole, rules kept in storageCleanup are still there,
// and the server would fill them in.
func TestTurningOneRuleOnLeavesTheOthersOff(t *testing.T) {
	h := serverSettings(t, "Worktrees", replaced(settingsNow, `"worktreeCleanup":null`, `"worktreeCleanup":{"mode":"off"}`, `OnDelete":false`, `OnDelete":true`), "")
	if h.checked("When the thread is deleted") {
		t.Fatal("a rule shows as on while cleanup is off")
	}
	h.click("When the pull request is merged")
	h.wantPatches(jsonMap{"worktreeCleanup": jsonMap{"mode": "custom", "rules": jsonMap{
		"worktreeKeepWhen": "uncommitted-changes", "worktreeAfterDays": nil, "worktreeSettledAfterDays": nil,
		"worktreeOnMerge": true, "worktreeOnDelete": false, "worktreeUnchanged": false,
	}}})
}

func TestTextSettingsKeepWhatWasWritten(t *testing.T) {
	h := serverSettings(t, "Worktrees", settingsNow, "")
	if h.tt.HasText("Undo") {
		t.Fatal("nothing was written yet")
	}
	h.refuseSettings("disk full")
	field := h.control("Prefix").Bounds
	h.tt.ClickAt(ui.Point{X: field.X + field.W - 4, Y: field.Y + field.H/2})
	h.tt.Type("/ada ")
	h.settle()
	h.click("Threads")
	h.click("Worktrees")
	h.click("Save: Prefix")
	h.wantPatches(jsonMap{"branchNamePrefix": "t3/ada"})
	h.shows("Not saved: disk full", "Undo")
	h.snapshot("settings-worktrees-failed")
	h.click("Undo: Prefix")
	if h.tt.HasText("Undo") || h.tt.HasText("disk full") {
		t.Fatalf("texts %q", h.tt.Texts())
	}
	h.settingsUpdated(replaced(settingsNow, `Prefix":"t3"`, `Prefix":"bo"`)) // on another device
	if h.tt.HasText("Undo") {
		t.Fatal("an old value stands as an unsaved change")
	}
}

func TestSnoozePresetIsAddedEditedAndRemoved(t *testing.T) {
	const strange = `{"kind":"event","name":"standup"}`
	h := serverSettings(t, "Threads", `"snoozePresets":[{"kind":"after","minutes":2880},`+strange+`,{"kind":"at","day":"friday","time":"08:30"}]`, "")
	unknown := jsonMap{"kind": "event", "name": "standup"}
	days, friday := jsonMap{"kind": "after", "minutes": 2880.0}, jsonMap{"kind": "at", "day": "friday", "time": "08:30"}
	list := func(presets ...any) any { return jsonMap{"snoozePresets": presets} }

	h.click("Add choice")
	h.click("Save choice") // 2 hours
	want := []any{list(days, unknown, friday, jsonMap{"kind": "after", "minutes": 120.0})}
	h.wantPatches(want...)

	h.settingsUpdated(`"snoozePresets":[{"kind":"after","minutes":2880},` + strange + `,{"kind":"at","day":"friday","time":"08:30"}]`)
	h.click("Edit In 2 days")
	h.snapshot("settings-snooze-edit")
	h.a.settings.snooze.amount.Set(31)
	h.click("Save choice")
	h.shows("At most 30 days.")
	h.a.settings.snooze.when.Set("friday")
	h.a.settings.snooze.clock.Set(h.a.settings.snooze.clock.Peek().Add(-30 * 60 * 1e9))
	h.click("Save choice")
	h.shows("This choice is already in the list.")
	h.a.settings.snooze.when.Set("sunday")
	h.refuseSettings("disk full")
	h.click("Save choice")
	want = append(want, list(jsonMap{"kind": "at", "day": "sunday", "time": "08:30"}, unknown, friday))
	h.wantPatches(want...)
	h.shows("Not saved: disk full", "Save choice")
	h.click("Cancel")

	h.replySettings(`"snoozePresets":[{"kind":"after","minutes":2880},` + strange + `]`)
	h.click("Remove Friday at 08:30")
	want = append(want, list(days, unknown))
	h.click("Back to defaults")
	h.wantPatches(append(want, list(jsonMap{"kind": "after", "minutes": 60.0}, jsonMap{"kind": "after", "minutes": 180.0},
		jsonMap{"kind": "at", "day": "today", "time": "18:00"}, jsonMap{"kind": "at", "day": "tomorrow", "time": "09:00"}, jsonMap{"kind": "at", "day": "monday", "time": "09:00"}))...)
}

func TestNoMoreThanEightSnoozePresets(t *testing.T) {
	h := serverSettings(t, "Threads", `"snoozePresets":[`+strings.TrimSuffix(strings.Repeat(`{"kind":"after","minutes":60},`, 7), ",")+`,{"kind":"after","minutes":61}]`, "")
	if info, _ := h.tt.AccessNamed("Add choice"); !info.Disabled {
		t.Fatal("a ninth can be added")
	}
}

// Someone else may remove the preset while it is edited; the form must not
// vanish and leave the page blocked.
func TestEditedPresetRemovedElsewhereCanStillBeSaved(t *testing.T) {
	h := serverSettings(t, "Threads", settingsNow, "")
	h.click("Edit In 1 hour")
	h.settingsUpdated(`"snoozePresets":[]`)
	h.a.settings.snooze.amount.Set(4)
	h.click("Save choice")
	h.wantPatches(jsonMap{"snoozePresets": []any{jsonMap{"kind": "after", "minutes": 240.0}}})
	h.settingsUpdated(`"snoozePresets":[]`)
	h.shows("None. The menu still has Pick a Time.")
	h.wantControl("Add choice")
}

func TestServerSettingsOfADisconnectedServerAreNotOffered(t *testing.T) {
	h := serverSettings(t, "Threads", settingsNow, "")
	h.b.opts.OnState(session.State{Kind: session.Offline})
	h.settle()
	h.shows("Offline · These settings are on the server.")
	if h.tt.HasText("Add choice") {
		t.Fatal("offered while offline")
	}
}

func TestServerSettingsFitASmallWindow(t *testing.T) {
	for _, page := range []string{"Threads", "Worktrees"} {
		h := newHarness(t, true, nil)
		h.b.opts.OnConfig(withSettings(twoModels, settingsNow))
		h.shell([]state.Project{project}, nil, 1)
		h.openSettingsPage(page)
		h.resize(480, 360)
		h.snapshot("small-settings-" + strings.ToLower(page))
		h.withinWindow(480)
	}
}

func TestAChangeGoesToTheServerItIsUnder(t *testing.T) {
	h, laptop := twoServers(t)
	h.b.opts.OnConfig(withSettings(twoModels, settingsNow))
	laptop.opts.OnConfig(withSettings(twoModels, replaced(settingsNow, `AfterDays":7`, `AfterDays":3`)))
	h.settle()
	h.resize(900, 1900)
	h.openSettingsPage("Threads")
	h.snapshot("settings-threads-two-servers")
	h.click("When inactive for: 3 days")
	h.click("14 days")
	h.wantPatches()
	if got := laptop.last("server.updateSettings")["patch"].(jsonMap); got["sidebarAutoSettleAfterDays"] != 14.0 {
		t.Fatalf("sent %v", got)
	}
}
