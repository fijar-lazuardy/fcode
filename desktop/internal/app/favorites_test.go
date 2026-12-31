package app

import (
	"testing"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

func TestFavoriteModels(t *testing.T) {
	h := openThread(t, threadSnap{model: &state.ModelSelection{InstanceID: "claude", Model: "haiku"}})
	h.click("Model")
	h.click("Favorites")
	h.shows("No favorites yet.")
	h.click("Codex")
	h.click("Add GPT-6 to favorites")
	h.wantPatches(map[string]any{"setModelFavorites": []any{map[string]any{"provider": "codex", "model": "gpt", "favorite": true}}})
	h.settingsUpdated(`"favorites":[{"provider":"codex","model":"gpt"},{"provider":"gone","model":"x"}]`)
	h.wantControl("Remove GPT-6 from favorites")

	h.press("Model") // closed, then opened at the favorites
	h.settle()
	h.click("Model")
	h.shows("GPT-6")
	h.hides("Claude Haiku", "Claude Sonnet")
	h.snapshot("model-favorites")
	h.click("GPT-6")
	if sel := h.b.lastOfType("thread.model-selection.set")["modelSelection"].(map[string]any); sel["model"] != "gpt" {
		t.Fatalf("picked %v", sel)
	}
	h.click("Remove GPT-6 from favorites")
	if got := asMap(h.patches()[1])["setModelFavorites"].([]any)[0].(map[string]any)["favorite"]; got != false {
		t.Fatalf("sent favorite=%v", got)
	}
}
