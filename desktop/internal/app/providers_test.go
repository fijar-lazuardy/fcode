package app

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

const providersNow = `{"type":"snapshot","config":{"providers":[
	{"instanceId":"codex","driver":"codex","displayName":"Codex","enabled":true,"installed":true,"version":"0.98.0","status":"error","auth":{"status":"unauthenticated"},
		"message":"Codex CLI is not authenticated. Run ` + "`codex login`" + ` and try again.","models":[{"slug":"gpt","name":"GPT-6"},{"slug":"gpt-mini","name":"GPT-6 mini"},{"slug":"mine","name":"Mine","isCustom":true}]},
	{"instanceId":"claudeAgent","driver":"claudeAgent","displayName":"Claude","enabled":true,"installed":true,"version":"2.1.0","status":"ready","auth":{"status":"authenticated","email":"ada@acme.dev","label":"Claude Max"},"models":[{"slug":"opus","name":"Claude Opus"}]},
	{"instanceId":"cursor","driver":"cursor","displayName":"Cursor","enabled":true,"installed":true,"version":"3.2","status":"error","auth":{"status":"unauthenticated"},"message":"Sign in to Cursor.","setup":{"canAuthenticate":true,"canInstall":false},"models":[]},
	{"instanceId":"grok","driver":"grok","displayName":"Grok","enabled":false,"installed":false,"version":null,"status":"disabled","auth":{"status":"unknown"},"models":[]}
	],"settings":{` + providerSettingsNow + `}}}`

const (
	codexInstance = `{"driver":"codex","displayName":"Codex","accentColor":"#abc","futureField":{"a":1.50},
		"environment":[{"name":"OPENAI_API_KEY","value":"","sensitive":true,"valueRedacted":true}],
		"config":{"homePath":"~/my codex","apiKey":"••••••","customModels":["mine"]}}`
	providerSettingsNow = `"providerInstances":{"codex":` + codexInstance + `,"cursor":{"driver":"cursor","enabled":true}},
		"providerModelPreferences":{"codex":{"hiddenModels":["gpt-mini"],"modelOrder":[]}}`
)

func openProviders(t *testing.T, config string, threads ...state.ThreadSummary) *harness {
	h := newHarness(t, true, nil)
	h.b.opts.OnConfig(json.RawMessage(config))
	h.shell([]state.Project{project}, threads, 1)
	h.resize(900, 1100)
	h.openSettingsPage("Providers")
	h.replySettings(providerSettingsNow)
	return h
}

func working(id string) state.ThreadSummary {
	run := "r1"
	return state.ThreadSummary{ID: "t1", ProjectID: "p1", Title: "Busy", ActiveRunID: &run, ProviderInstanceID: id}
}

// wantInstance checks the last change of a provider.
func (h *harness) wantInstance(want string) {
	h.t.Helper()
	var w any
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		h.t.Fatal(err)
	}
	sent := h.b.last("server.updateSettings")
	if got := sent["providerInstanceMutation"]; !reflect.DeepEqual(got, w) {
		h.t.Fatalf("sent %v\nwant %v", got, w)
	}
	if patch, ok := sent["patch"].(jsonMap); !ok || len(patch) != 0 {
		h.t.Fatalf("a patch went along: %v", sent["patch"])
	}
}

func (h *harness) writeIn(field, text string) {
	h.t.Helper()
	b := h.control(field).Bounds
	h.tt.ClickAt(ui.Point{X: b.X + b.W - 4, Y: b.Y + b.H/2})
	h.tt.Type(text)
	h.settle()
}

func (h *harness) openProvider(name string) {
	h.t.Helper()
	for _, info := range h.tt.AccessAll() {
		if info.Role == ui.RoleButton && strings.HasPrefix(info.Name, name+", ") {
			h.click(info.Name)
			return
		}
	}
	h.t.Fatalf("no provider %q in %q", name, h.tt.Texts())
}

func TestProvidersSayWhatIsWrongAndHowToFixIt(t *testing.T) {
	h := openProviders(t, providersNow)
	h.snapshot("providers")
	h.shows("Signed out · v0.98.0", "Signed in · v2.1.0")
	if h.tt.HasText("Grok") || h.tt.HasText("ada@acme.dev") || h.tt.HasText("codex login") {
		t.Fatalf("more than asked for: %q", h.tt.Texts())
	}
	h.openProvider("Codex")
	h.shows("Codex CLI is not authenticated.", "CODEX_HOME=~/'my codex' codex login", "OPENAI_API_KEY")
	if h.tt.HasText("••••••") {
		t.Fatal("a secret's mark shows")
	}
	h.snapshot("providers-open")
	h.openProvider("Claude")
	h.shows("ada@acme.dev · Claude Max")
	if h.tt.HasText("OPENAI_API_KEY") {
		t.Fatal("two are open")
	}
}

// The server replaces a provider whole: what this client leaves out is lost.
func TestChangingAProviderKeepsSecretsAndUnknownFields(t *testing.T) {
	h := openProviders(t, providersNow)
	h.openProvider("Codex")
	h.writeIn("Name", " work")
	h.click("Save: Name")
	keep := func(pairs ...string) string {
		return `{"operation":"upsert","instanceId":"codex","instance":` + replaced(codexInstance, pairs...) + `}`
	}
	h.wantInstance(keep(`"displayName":"Codex"`, `"displayName":"Codex work"`))
	h.writeIn("Program", "/opt/codex")
	h.click("Save: Program")
	h.wantInstance(keep(`"apiKey"`, `"binaryPath":"/opt/codex","apiKey"`))
	h.click("Use Codex")
	h.wantInstance(keep(`"driver":"codex"`, `"driver":"codex","enabled":false`))
}

func TestTurningOnClearsAnOldOffSwitch(t *testing.T) {
	h := openProviders(t, replaced(providersNow, codexInstance, `{"driver":"codex","config":{"enabled":false,"launchArgs":"-v"}}`))
	h.shows("Turned off")
	h.replySettings(`"providerInstances":{"codex":{"driver":"codex","enabled":true,"config":{"launchArgs":"-v"}}}`)
	h.click("Use Codex")
	h.wantInstance(`{"operation":"upsert","instanceId":"codex","instance":{"driver":"codex","enabled":true,"config":{"launchArgs":"-v"}}}`)
	if !h.checked("Use Codex") {
		t.Fatal("still off")
	}
}

func TestStoppingRunningThreadsIsAskedFirst(t *testing.T) {
	h := openProviders(t, providersNow, working("claudeAgent"))
	h.click("Use Claude")
	h.shows("1 thread is working with it now, which this stops.")
	h.snapshot("providers-turn-off")
	if h.b.last("server.updateSettings") != nil || !h.checked("Use Claude") {
		t.Fatal("turned off without asking")
	}
	h.click("Keep it on")
	h.click("Use Claude")
	h.replySettings(`"providerInstances":{"claudeAgent":{"driver":"claudeAgent","enabled":false}}`)
	h.click("Turn off")
	h.wantInstance(`{"operation":"upsert","instanceId":"claudeAgent","instance":{"driver":"claudeAgent","enabled":false}}`)
	if h.checked("Use Claude") {
		t.Fatal("still on")
	}
}

func TestFailedProviderChangeGoesBackAndSaysWhy(t *testing.T) {
	h := openProviders(t, providersNow)
	h.refuseSettings("disk full")
	h.click("Use Codex")
	h.shows("Not saved: disk full")
	if !h.checked("Use Codex") {
		t.Fatal("the switch shows what was not saved")
	}
	h.openProvider("Codex")
	h.click("Reset Codex")
	h.click("Reset")
	h.shows("Codex was not changed: disk full")
}

func TestProviderIsAddedAndRemoved(t *testing.T) {
	h := openProviders(t, providersNow)
	h.click("Add provider to box")
	h.snapshot("providers-add")
	h.writeIn("Name of the new provider", "Work ☕ 2")
	h.b.reply["server.updateSettings"] = func(jsonMap) (any, error) { return nil, errors.New("disk full") }
	h.click("Add")
	h.wantInstance(`{"operation":"create","instanceId":"codex_work_2","instance":{"driver":"codex","enabled":true,"displayName":"Work ☕ 2","config":{"setupMode":"existing"}}}`)
	h.shows("Not added: disk full")
	h.replySettings(strings.Replace(providerSettingsNow, `"cursor":{`, `"codex_work_2":{"driver":"codex","enabled":true,"displayName":"Work ☕ 2","config":{"setupMode":"existing"}},"cursor":{`, 1))
	h.click("Add")
	h.shows("Checking…", "Home folder") // open, for its folder to be set
	h.replySettings(providerSettingsNow)
	h.click("Remove Work ☕ 2")
	h.click("Remove")
	h.wantInstance(`{"operation":"remove","instanceId":"codex_work_2"}`)
	if h.tt.HasText("Work ☕ 2") {
		t.Fatal("still listed")
	}

	h.click("Add provider to box")
	h.a.settings.providers.add.driver.Set("grok")
	h.click("Add")
	h.wantInstance(`{"operation":"create","instanceId":"grok","instance":{"driver":"grok","enabled":true,"displayName":"Grok"}}`)
	h.click("Add provider to box")
	h.click("Add")
	h.wantInstance(`{"operation":"create","instanceId":"codex_2","instance":{"driver":"codex","enabled":true,"displayName":"Codex 2","config":{"setupMode":"existing"}}}`)
}

func TestModelsAreHiddenAndOrderedOneByOne(t *testing.T) {
	h := openProviders(t, providersNow)
	h.openProvider("Codex")
	h.click("Models · 2 of 3 shown")
	h.snapshot("providers-models")
	h.click("Show GPT-6")
	h.click("Move GPT-6 mini up")
	h.wantPatches(
		jsonMap{"setModelsHidden": []any{jsonMap{"provider": "codex", "model": "gpt", "hidden": true}}},
		jsonMap{"setProviderModelOrder": jsonMap{"provider": "codex", "modelOrder": []any{"gpt-mini", "gpt", "mine"}}},
	)
	if !h.control("Move GPT-6 up").Disabled || !h.control("Move Mine down").Disabled {
		t.Fatal("a model can leave the list")
	}
}

func TestPolicyLocksProviders(t *testing.T) {
	h := openProviders(t, strings.TrimSuffix(providersNow, "}}")+`,"managedPolicy":{"organization":"Acme","lockedSettings":[],
		"limits":{"providers":{"allowedDrivers":["codex","claudeAgent"],"lockedInstanceFields":{"codex":["config.binaryPath"]}}}}}}`)
	h.openProvider("Codex")
	h.shows("Set by Acme. You can't change it here.")
	if !h.control("Program").Disabled || h.control("Home folder").Disabled {
		t.Fatal("the lock is on the wrong field")
	}
	h.openProvider("Cursor")
	h.shows("Acme does not allow Cursor on this server.")
	h.click("Add provider to box")
	if got := h.a.settings.providers.add.e.config.AddableDrivers(); !reflect.DeepEqual(got, []string{"codex", "claudeAgent"}) {
		t.Fatalf("offers %q", got)
	}
}

func (h *harness) signIn(state string) {
	h.b.push(h.t, subscribeProviderAuthRPC, json.RawMessage(state))
	h.settle()
}

func TestSignInWorksFromAnotherMachine(t *testing.T) {
	h := openProviders(t, providersNow)
	h.openProvider("Cursor")
	h.signIn(`{"instanceId":"cursor","phase":"idle","flowId":null,"authorizationUrl":null,"expiresAt":null,"message":null,"methods":[{"id":"browser","name":"Sign in with Cursor","description":null,"type":"agent"}],"interaction":null}`)
	h.click("Sign in: Cursor")
	if got := h.b.last("provider.auth.start"); !reflect.DeepEqual(got, jsonMap{"instanceId": "cursor"}) {
		t.Fatalf("sent %v", got)
	}
	const waiting = `{"phase":"waiting","flowId":"f1","authorizationUrl":"https://cursor.com/go","message":"","interaction":`
	h.signIn(waiting + `{"type":"browser","id":"i1","url":"https://cursor.com/go","requiresConsent":true,"acceptsCallback":true}}`)
	h.snapshot("providers-sign-in")
	h.click("Open sign-in page")
	if got := h.b.last("provider.auth.respond"); !reflect.DeepEqual(got, jsonMap{"instanceId": "cursor", "flowId": "f1", "interactionId": "i1", "response": jsonMap{"type": "browser", "action": "accept"}}) {
		t.Fatalf("sent %v", got)
	}
	h.writeIn("If the last page does not load, paste its address here:", "http://127.0.0.1:9/cb?code=1")
	h.click("Continue")
	if got := h.b.last("provider.auth.complete"); !reflect.DeepEqual(got, jsonMap{"instanceId": "cursor", "flowId": "f1", "callbackUrl": "http://127.0.0.1:9/cb?code=1"}) {
		t.Fatalf("sent %v", got)
	}
	h.signIn(waiting + `{"type":"credentials","id":"i2","fields":[{"name":"code","label":"Code from the page","secret":false}]}}`)
	h.writeIn("Code from the page", "abc")
	h.click("Continue")
	if got := h.b.last("provider.auth.respond")["response"]; !reflect.DeepEqual(got, jsonMap{"type": "credentials", "values": jsonMap{"code": "abc"}}) {
		t.Fatalf("sent %v", got)
	}
	h.signIn(waiting + `{"type":"deviceCode","id":"i3","url":"https://cursor.com/go","userCode":"WXYZ-1234"}}`)
	h.shows("WXYZ-1234")
	h.click("Cancel sign-in")
	if got := h.b.last("provider.auth.cancel"); !reflect.DeepEqual(got, jsonMap{"instanceId": "cursor", "flowId": "f1"}) {
		t.Fatalf("sent %v", got)
	}
	h.click("Threads")
	if last := h.b.subs[len(h.b.subs)-1]; last.tag != subscribeProviderAuthRPC || !last.closed {
		t.Fatal("still following a sign-in nobody sees")
	}
}

func TestProvidersAreCheckedOnTheServerTheyAreOn(t *testing.T) {
	h, laptop := twoServers(t)
	h.b.opts.OnConfig(json.RawMessage(providersNow))
	laptop.opts.OnConfig(json.RawMessage(providersNow))
	h.settle()
	h.resize(900, 1100)
	h.openSettingsPage("Providers")
	h.click("Check the providers of laptop again")
	if h.b.last("server.refreshProviders") != nil || laptop.last("server.refreshProviders")["omitProviders"] != true {
		t.Fatal("asked the wrong server")
	}
}

func TestProvidersFitASmallWindow(t *testing.T) {
	h := openProviders(t, providersNow, working("codex"))
	h.openProvider("Codex")
	h.click("Models · 2 of 3 shown")
	h.resize(480, 360)
	h.snapshot("small-providers")
	h.withinWindow(480)
}
