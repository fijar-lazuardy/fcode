package app

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

const olderModels = `{"type":"snapshot","config":{"providers":[
	{"instanceId":"codex","driver":"codex","displayName":"Codex","enabled":true,"status":"ready","models":[
		{"slug":"old","name":"GPT-4","isLegacy":true},{"slug":"new","name":"GPT-6"},{"slug":"mini","name":"GPT-6 Mini"},
		{"slug":"gone","name":"GPT-Hidden"},{"slug":"liked","name":"GPT-5","isLegacy":true}]}],
	"settings":{"favorites":[{"provider":"codex","model":"liked"}],
		"providerModelPreferences":{"codex":{"hiddenModels":["gone"],"modelOrder":["mini"]}}}}}`

func olderHarness(t *testing.T, model string) *harness {
	h := openThread(t, threadSnap{model: &state.ModelSelection{InstanceID: "codex", Model: model}})
	h.config(json.RawMessage(olderModels))
	h.click("Model")
	return h
}

func TestOlderModelsAreFolded(t *testing.T) {
	h := olderHarness(t, "new")
	h.shows("GPT-6 Mini", "GPT-5", "Show more") // a starred one stays in view
	h.hides("GPT-4", "GPT-Hidden")
	if all := strings.Join(h.tt.Texts(), "|"); strings.Index(all, "GPT-6 Mini") > strings.LastIndex(all, "GPT-6|") {
		t.Errorf("not in the order set on the server: %q", all)
	}
	h.click("Show more")
	h.shows("GPT-4", "Show less")
	h.hides("GPT-Hidden")
	h.snapshot("model-older")
	// The shortcuts count what is on screen: Favourites (GPT-5) is Ctrl+1,
	// then GPT-6 Mini, GPT-6, GPT-4.
	h.key(ui.Cmd, ui.Key4)
	if sel := h.b.lastOfType("thread.model-selection.set")["modelSelection"].(map[string]any); sel["model"] != "old" {
		t.Fatalf("picked %v", sel)
	}
	h.click("Show less")
	h.hides("Show less")
}

func TestOlderModelInUseIsShown(t *testing.T) {
	olderHarness(t, "old").shows("Show less")
}

func TestSearchFindsOlderModelsButNotHiddenOnes(t *testing.T) {
	h := olderHarness(t, "new")
	h.click("Search models")
	h.tt.Type("gpt")
	h.settle()
	h.shows("GPT-4")
	h.hides("GPT-Hidden", "Show more")
}
