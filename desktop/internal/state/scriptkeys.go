package state

import (
	"encoding/json"
	"runtime"
	"strings"
)

// ScriptKey is the key that runs a script, from the server's keybindings
// (ResolvedKeybindingRule in packages/contracts/src/keybindings.ts).
type ScriptKey struct {
	Script string // id
	Key    string `json:"key"`
	Meta   bool   `json:"metaKey"`
	Ctrl   bool   `json:"ctrlKey"`
	Shift  bool   `json:"shiftKey"`
	Alt    bool   `json:"altKey"`
	Mod    bool   `json:"modKey"` // Cmd on macOS, Ctrl elsewhere
}

// scriptKeys picks the scripts' keys out of the server's rules, whose other
// commands are not this client's.
func scriptKeys(raw json.RawMessage) []ScriptKey {
	var rules []json.RawMessage
	_ = json.Unmarshal(raw, &rules)
	var out []ScriptKey
	for _, raw := range rules {
		var rule struct {
			Command  string    `json:"command"`
			Shortcut ScriptKey `json:"shortcut"`
			When     *keyWhen  `json:"whenAst"`
		}
		if json.Unmarshal(raw, &rule) != nil {
			continue
		}
		id, script := strings.CutPrefix(rule.Command, "script.")
		id, run := strings.CutSuffix(id, ".run")
		if script && run && (rule.When == nil || rule.When.holds()) {
			rule.Shortcut.Script = id
			out = append(out, rule.Shortcut)
		}
	}
	return out
}

// keyWhen is KeybindingWhenNode. It names parts of the old web app, such as
// its terminal, that are never in focus here.
type keyWhen struct {
	Type  string   `json:"type"`
	Name  string   `json:"name"`
	Node  *keyWhen `json:"node"`
	Left  *keyWhen `json:"left"`
	Right *keyWhen `json:"right"`
}

func (w *keyWhen) holds() bool {
	switch {
	case w == nil:
		return false
	case w.Type == "identifier":
		return w.Name == "isDesktop" || w.Name == "isMac" && runtime.GOOS == "darwin"
	case w.Type == "not":
		return !w.Node.holds()
	case w.Type == "and":
		return w.Left.holds() && w.Right.holds()
	case w.Type == "or":
		return w.Left.holds() || w.Right.holds()
	}
	return false
}
