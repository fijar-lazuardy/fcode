package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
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
	h.resize(900, 1300)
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

func TestProviderAddEscapeDismissesAndReopens(t *testing.T) {
	h := openProviders(t, providersNow)
	h.click("Add provider to box")
	h.shows("Add")
	if h.a.settings.providers.add == nil {
		t.Fatal("provider add form should be set while the dialog is open")
	}
	h.tt.Key(0, ui.KeyEscape)
	h.tt.Frame()
	h.flush()
	if h.a.settings.providers.add != nil {
		t.Fatal("provider add form stayed set after Escape")
	}
	if h.control("Add provider to box").Disabled {
		t.Fatal("Add provider button stayed disabled after Escape")
	}
	h.click("Add provider to box")
	h.shows("Add")
	if h.a.settings.providers.add == nil {
		t.Fatal("provider add dialog did not reopen on second click")
	}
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

func TestProviderEnvironmentVariablesPreserveSecrets(t *testing.T) {
	const cfg = `{"type":"snapshot","config":{"providers":[
		{"instanceId":"codex","driver":"codex","displayName":"Codex","enabled":true,"installed":true,"status":"ready","auth":{"status":"authenticated"},"models":[]}
	],"settings":{"providerInstances":{"codex":{"driver":"codex","enabled":true,"environment":[
		{"name":"OPENAI_API_KEY","value":"","sensitive":true,"valueRedacted":true},
		{"name":"OP_TOKEN","value":"","sensitive":true,"secret":{"provider":"op","reference":"op://vault/item/key"}}
	]}}}}}`
	h := openProviders(t, cfg)
	h.openProvider("Codex")
	h.shows("OPENAI_API_KEY", "OP_TOKEN", "Secret · saved on server")
	if h.tt.HasText("••••••") {
		t.Fatal("a secret's mark shows")
	}

	// Reject invalid and duplicate names before hitting the server.
	h.click("Add variable")
	h.writeIn("Variable name", "1BAD")
	h.click("Save variable")
	h.shows("Use letters, numbers, and underscores")
	if h.b.last("server.updateSettings") != nil {
		t.Fatal("invalid variable name was sent")
	}
	h.a.settings.providers.envForm.name.Set("OPENAI_API_KEY")
	h.click("Save variable")
	h.shows("OPENAI_API_KEY is already set.")

	// Add a plain variable while keeping both redacted/reference secrets intact.
	h.a.settings.providers.envForm.name.Set("LOG_LEVEL")
	h.click("Store as secret")
	h.writeIn("Variable value", "debug")
	h.replySettings(`"providerInstances":{"codex":{"driver":"codex","enabled":true,"environment":[
		{"name":"OPENAI_API_KEY","value":"","sensitive":true,"valueRedacted":true},
		{"name":"OP_TOKEN","value":"","sensitive":true,"secret":{"provider":"op","reference":"op://vault/item/key"}},
		{"name":"LOG_LEVEL","value":"debug","sensitive":false}
	]}}`)
	h.click("Save variable")
	h.wantInstance(`{"operation":"upsert","instanceId":"codex","instance":{"driver":"codex","enabled":true,"environment":[
		{"name":"OPENAI_API_KEY","value":"","sensitive":true,"valueRedacted":true},
		{"name":"OP_TOKEN","value":"","sensitive":true,"secret":{"provider":"op","reference":"op://vault/item/key"}},
		{"name":"LOG_LEVEL","value":"debug","sensitive":false}
	]}}`)
	h.shows("LOG_LEVEL", "debug")

	// Replace the redacted secret with a new value; OP_TOKEN stays verbatim.
	h.click("Replace OPENAI_API_KEY")
	h.writeIn("Variable value", "sk-new")
	h.replySettings(`"providerInstances":{"codex":{"driver":"codex","enabled":true,"environment":[
		{"name":"OPENAI_API_KEY","value":"","sensitive":true,"valueRedacted":true},
		{"name":"OP_TOKEN","value":"","sensitive":true,"secret":{"provider":"op","reference":"op://vault/item/key"}},
		{"name":"LOG_LEVEL","value":"debug","sensitive":false}
	]}}`)
	h.click("Save variable")
	h.wantInstance(`{"operation":"upsert","instanceId":"codex","instance":{"driver":"codex","enabled":true,"environment":[
		{"name":"OPENAI_API_KEY","value":"sk-new","sensitive":true},
		{"name":"OP_TOKEN","value":"","sensitive":true,"secret":{"provider":"op","reference":"op://vault/item/key"}},
		{"name":"LOG_LEVEL","value":"debug","sensitive":false}
	]}}`)

	// Remove variables; removing the last omits "environment" entirely.
	h.replySettings(`"providerInstances":{"codex":{"driver":"codex","enabled":true,"environment":[
		{"name":"OP_TOKEN","value":"","sensitive":true,"secret":{"provider":"op","reference":"op://vault/item/key"}},
		{"name":"LOG_LEVEL","value":"debug","sensitive":false}
	]}}`)
	calls := len(h.b.sent)
	h.click("Remove OPENAI_API_KEY…")
	if len(h.b.sent) != calls {
		t.Fatal("removed a saved secret without asking")
	}
	h.click("Delete")
	h.replySettings(`"providerInstances":{"codex":{"driver":"codex","enabled":true,"environment":[
		{"name":"LOG_LEVEL","value":"debug","sensitive":false}
	]}}`)
	h.click("Remove OP_TOKEN…")
	h.click("Delete")
	h.replySettings(`"providerInstances":{"codex":{"driver":"codex","enabled":true}}`)
	h.click("Remove LOG_LEVEL")
	h.wantInstance(`{"operation":"upsert","instanceId":"codex","instance":{"driver":"codex","enabled":true}}`)
}

func TestProviderCustomModelsAddAndRemove(t *testing.T) {
	const cfg = `{"type":"snapshot","config":{"providers":[
		{"instanceId":"codex","driver":"codex","displayName":"Codex","enabled":true,"installed":true,"status":"ready","auth":{"status":"authenticated"},"models":[]}
	],"settings":{"providerInstances":{"codex":{"driver":"codex","enabled":true,"config":{"customModels":[{"slug":"cap-model","name":"Cap Model","capabilities":{"optionDescriptors":[{"id":"effort","label":"Effort","type":"select","options":[]}]}}]}}}}}}`
	h := openProviders(t, cfg)
	h.openProvider("Codex")
	h.click("Models · 1")
	h.shows("Cap Model")

	// Add a bare slug; existing object entry with capabilities stays untouched.
	h.click("Add custom model")
	h.writeIn("Custom model ID", "bare-slug")
	h.replySettings(`"providerInstances":{"codex":{"driver":"codex","enabled":true,"config":{"customModels":[{"slug":"cap-model","name":"Cap Model","capabilities":{"optionDescriptors":[{"id":"effort","label":"Effort","type":"select","options":[]}]}},"bare-slug"]}}}`)
	h.click("Add model")
	h.wantInstance(`{"operation":"upsert","instanceId":"codex","instance":{"driver":"codex","enabled":true,"config":{"customModels":[{"slug":"cap-model","name":"Cap Model","capabilities":{"optionDescriptors":[{"id":"effort","label":"Effort","type":"select","options":[]}]}},"bare-slug"]}}}`)
	h.shows("bare-slug")

	// Add a named entry.
	h.click("Add custom model")
	h.writeIn("Custom model ID", "named-id")
	h.writeIn("Custom model name", "Named Model")
	h.replySettings(`"providerInstances":{"codex":{"driver":"codex","enabled":true,"config":{"customModels":[{"slug":"cap-model","name":"Cap Model","capabilities":{"optionDescriptors":[{"id":"effort","label":"Effort","type":"select","options":[]}]}},"bare-slug",{"slug":"named-id","name":"Named Model"}]}}}`)
	h.click("Add model")
	h.wantInstance(`{"operation":"upsert","instanceId":"codex","instance":{"driver":"codex","enabled":true,"config":{"customModels":[{"slug":"cap-model","name":"Cap Model","capabilities":{"optionDescriptors":[{"id":"effort","label":"Effort","type":"select","options":[]}]}},"bare-slug",{"slug":"named-id","name":"Named Model"}]}}}`)
	h.shows("Named Model")

	// Remove all three; removing the last omits customModels and config.
	h.replySettings(`"providerInstances":{"codex":{"driver":"codex","enabled":true,"config":{"customModels":["bare-slug",{"slug":"named-id","name":"Named Model"}]}}}`)
	h.click("Remove Cap Model")
	h.replySettings(`"providerInstances":{"codex":{"driver":"codex","enabled":true,"config":{"customModels":[{"slug":"named-id","name":"Named Model"}]}}}`)
	h.click("Remove bare-slug")
	h.replySettings(`"providerInstances":{"codex":{"driver":"codex","enabled":true}}`)
	h.click("Remove Named Model")
	h.wantInstance(`{"operation":"upsert","instanceId":"codex","instance":{"driver":"codex","enabled":true}}`)
}

func TestProviderDriverSpecificOptions(t *testing.T) {
	const cfg = `{"type":"snapshot","config":{"providers":[
		{"instanceId":"claudeAgent","driver":"claudeAgent","displayName":"Claude","enabled":true,"installed":true,"status":"ready","auth":{"status":"authenticated"},"models":[]},
		{"instanceId":"antigravity","driver":"antigravity","displayName":"Antigravity","enabled":true,"installed":true,"status":"ready","auth":{"status":"authenticated"},"models":[]},
		{"instanceId":"opencode","driver":"opencode","displayName":"OpenCode","enabled":true,"installed":true,"status":"ready","auth":{"status":"authenticated"},"models":[]}
	],"settings":{"providerInstances":{
		"claudeAgent":{"driver":"claudeAgent","enabled":true},
		"antigravity":{"driver":"antigravity","enabled":true,"config":{"apiKey":"••••••"}},
		"opencode":{"driver":"opencode","enabled":true}
	}}}}`
	h := openProviders(t, cfg)

	// Claude idleCompaction and launchArgs.
	h.openProvider("Claude")
	h.click("Compact idle threads: Use default")
	h.replySettings(`"providerInstances":{"claudeAgent":{"driver":"claudeAgent","enabled":true,"config":{"idleCompaction":"onReturn"}},"antigravity":{"driver":"antigravity","enabled":true,"config":{"apiKey":"••••••"}},"opencode":{"driver":"opencode","enabled":true}}`)
	h.click("When you return")
	h.wantInstance(`{"operation":"upsert","instanceId":"claudeAgent","instance":{"driver":"claudeAgent","enabled":true,"config":{"idleCompaction":"onReturn"}}}`)
	h.writeIn("Launch arguments", "--chrome")
	h.replySettings(`"providerInstances":{"claudeAgent":{"driver":"claudeAgent","enabled":true,"config":{"idleCompaction":"onReturn","launchArgs":"--chrome"}},"antigravity":{"driver":"antigravity","enabled":true,"config":{"apiKey":"••••••"}},"opencode":{"driver":"opencode","enabled":true}}`)
	h.click("Save: Launch arguments")
	h.wantInstance(`{"operation":"upsert","instanceId":"claudeAgent","instance":{"driver":"claudeAgent","enabled":true,"config":{"idleCompaction":"onReturn","launchArgs":"--chrome"}}}`)
	h.click("Compact idle threads: When you return")
	h.replySettings(`"providerInstances":{"claudeAgent":{"driver":"claudeAgent","enabled":true,"config":{"launchArgs":"--chrome"}},"antigravity":{"driver":"antigravity","enabled":true,"config":{"apiKey":"••••••"}},"opencode":{"driver":"opencode","enabled":true}}`)
	h.click("Use default")
	h.wantInstance(`{"operation":"upsert","instanceId":"claudeAgent","instance":{"driver":"claudeAgent","enabled":true,"config":{"launchArgs":"--chrome"}}}`)

	// Antigravity authMethod and secret apiKey.
	h.openProvider("Antigravity")
	h.shows("Saved on server")
	if h.tt.HasText("••••••") {
		t.Fatal("antigravity secret placeholder shown")
	}
	h.click("Sign-in method: Google account")
	h.replySettings(`"providerInstances":{"claudeAgent":{"driver":"claudeAgent","enabled":true,"config":{"launchArgs":"--chrome"}},"antigravity":{"driver":"antigravity","enabled":true,"config":{"apiKey":"••••••","authMethod":"gemini-api-key"}},"opencode":{"driver":"opencode","enabled":true}}`)
	h.click("Gemini API key")
	h.wantInstance(`{"operation":"upsert","instanceId":"antigravity","instance":{"driver":"antigravity","enabled":true,"config":{"apiKey":"••••••","authMethod":"gemini-api-key"}}}`)
	h.writeIn("API key", "AIza-secret")
	h.replySettings(`"providerInstances":{"claudeAgent":{"driver":"claudeAgent","enabled":true,"config":{"launchArgs":"--chrome"}},"antigravity":{"driver":"antigravity","enabled":true,"config":{"apiKey":"••••••","authMethod":"gemini-api-key"}},"opencode":{"driver":"opencode","enabled":true}}`)
	h.click("Save: API key")
	h.wantInstance(`{"operation":"upsert","instanceId":"antigravity","instance":{"driver":"antigravity","enabled":true,"config":{"apiKey":"AIza-secret","authMethod":"gemini-api-key"}}}`)
	h.replySettings(`"providerInstances":{"claudeAgent":{"driver":"claudeAgent","enabled":true,"config":{"launchArgs":"--chrome"}},"antigravity":{"driver":"antigravity","enabled":true,"config":{"authMethod":"gemini-api-key"}},"opencode":{"driver":"opencode","enabled":true}}`)
	h.click("Clear API key…")
	if sent := fmt.Sprint(h.b.last("server.updateSettings")); strings.Contains(sent, "apiKey:<nil>") {
		t.Fatalf("cleared without asking: %s", sent)
	}
	h.click("Delete")
	h.wantInstance(`{"operation":"upsert","instanceId":"antigravity","instance":{"driver":"antigravity","enabled":true,"config":{"authMethod":"gemini-api-key"}}}`)

	// OpenCode serverUrl.
	h.openProvider("OpenCode")
	h.writeIn("Server URL", "http://127.0.0.1:4096")
	h.replySettings(`"providerInstances":{"claudeAgent":{"driver":"claudeAgent","enabled":true,"config":{"launchArgs":"--chrome"}},"antigravity":{"driver":"antigravity","enabled":true,"config":{"authMethod":"gemini-api-key"}},"opencode":{"driver":"opencode","enabled":true,"config":{"serverUrl":"http://127.0.0.1:4096"}}}`)
	h.click("Save: Server URL")
	h.wantInstance(`{"operation":"upsert","instanceId":"opencode","instance":{"driver":"opencode","enabled":true,"config":{"serverUrl":"http://127.0.0.1:4096"}}}`)
}

func TestAcpRegistryBrowsePrepareAndCreate(t *testing.T) {
	h := openProviders(t, providersNow)
	var searchParams, prepareParams jsonMap
	h.b.reply["server.searchAcpRegistry"] = func(p jsonMap) (any, error) {
		searchParams = p
		return map[string]any{
			"agents": []map[string]any{{
				"id":           "devin",
				"name":         "Devin",
				"version":      "1.2.0",
				"description":  "Autonomous software engineer",
				"distribution": "npx",
			}},
		}, nil
	}
	h.b.reply["server.prepareAcpRegistryAgent"] = func(p jsonMap) (any, error) {
		prepareParams = p
		return map[string]any{
			"agentId":      "devin",
			"version":      "1.2.0",
			"distribution": "npx",
			"prepared":     true,
		}, nil
	}

	h.click("Browse ACP registry on box")
	if !reflect.DeepEqual(searchParams, jsonMap{"query": "", "limit": float64(40)}) {
		t.Fatalf("search sent %v", searchParams)
	}
	h.shows("Devin", "devin · v1.2.0 · npx", "Autonomous software engineer")

	h.writeIn("Search ACP registry", "dev")
	h.click("Search")
	if !reflect.DeepEqual(searchParams, jsonMap{"query": "dev", "limit": float64(40)}) {
		t.Fatalf("re-search sent %v", searchParams)
	}

	h.replySettings(strings.Replace(providerSettingsNow, `"cursor":{`, `"acpRegistry_devin":{"driver":"acpRegistry","enabled":true,"displayName":"Devin","config":{"source":"registry","agentId":"devin"}},"cursor":{`, 1))
	h.click("Add ACP agent Devin")
	if !reflect.DeepEqual(prepareParams, jsonMap{"agentId": "devin"}) {
		t.Fatalf("prepare sent %v", prepareParams)
	}
	h.wantInstance(`{"operation":"create","instanceId":"acpRegistry_devin","instance":{"driver":"acpRegistry","enabled":true,"displayName":"Devin","config":{"source":"registry","agentId":"devin"}}}`)
	h.shows("Registry agent ID", "Prepare agent")
	if h.tt.HasText("Autonomous software engineer") {
		t.Fatal("ACP browser stayed open after installing")
	}
}

func TestAntigravityUsageLimitsAreTurnedOnAndOff(t *testing.T) {
	const instance = `"antigravity":{"driver":"antigravity","enabled":true}`
	const on = `"antigravity":{"driver":"antigravity","enabled":true,"config":{"showUsageLimits":true}}`
	h := openProviders(t, `{"type":"snapshot","config":{"providers":[
		{"instanceId":"antigravity","driver":"antigravity","displayName":"Antigravity","enabled":true,"installed":true,"status":"ready","auth":{"status":"authenticated"},"models":[]}
	],"settings":{"providerInstances":{`+instance+`}}}}`)
	h.replySettings(`"providerInstances":{` + instance + `}`)
	h.openProvider("Antigravity")
	h.shows("could get your Antigravity access suspended")
	if h.checked("Show usage limits") {
		t.Fatal("on without being asked")
	}
	h.replySettings(`"providerInstances":{` + on + `}`)
	h.click("Show usage limits")
	h.wantInstance(`{"operation":"upsert","instanceId":"antigravity","instance":{"driver":"antigravity","enabled":true,"config":{"showUsageLimits":true}}}`)
	if !h.checked("Show usage limits") {
		t.Fatal("still off")
	}
	h.replySettings(`"providerInstances":{` + instance + `}`)
	h.click("Show usage limits")
	h.wantInstance(`{"operation":"upsert","instanceId":"antigravity","instance":{"driver":"antigravity","enabled":true}}`)
	if h.checked("Show usage limits") {
		t.Fatal("still on")
	}
}
