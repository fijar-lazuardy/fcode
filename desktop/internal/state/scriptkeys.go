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

	When string // the condition of the rule, as the server writes it
	Off  bool   // the condition never holds in this client
}

// ScriptRules are the rules that run a script; the last one that is not Off wins.
func (c *Config) ScriptRules(id string) []ScriptKey {
	var out []ScriptKey
	for _, k := range c.ScriptKeys {
		if k.Script == id {
			out = append(out, k)
		}
	}
	return out
}

// ApplyScriptKeys takes the rules the server answers a change of them with.
func (c *Config) ApplyScriptKeys(raw json.RawMessage) {
	var res struct {
		Keybindings json.RawMessage `json:"keybindings"`
	}
	if json.Unmarshal(raw, &res) == nil && res.Keybindings != nil {
		c.ScriptKeys = scriptKeys(res.Keybindings)
	}
}

// Rule is the KeybindingRule the server reads back as k.
func (k ScriptKey) Rule() map[string]any {
	var keys []string
	for _, m := range []struct {
		on   bool
		name string
	}{{k.Mod, "mod"}, {k.Meta, "meta"}, {k.Ctrl, "ctrl"}, {k.Alt, "alt"}, {k.Shift, "shift"}} {
		if m.on {
			keys = append(keys, m.name)
		}
	}
	key := k.Key
	if key == " " {
		key = "space"
	}
	rule := map[string]any{"key": strings.Join(append(keys, key), "+"), "command": "script." + k.Script + ".run"}
	if k.When != "" {
		rule["when"] = k.When
	}
	return rule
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
		if script && run {
			k := rule.Shortcut
			k.Script = id
			if rule.When != nil {
				k.When, k.Off = rule.When.String(), !rule.When.holds()
			}
			out = append(out, k)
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

func (w *keyWhen) String() string {
	switch {
	case w == nil:
		return ""
	case w.Type == "not":
		return "!(" + w.Node.String() + ")"
	case w.Type == "and":
		return "(" + w.Left.String() + " && " + w.Right.String() + ")"
	case w.Type == "or":
		return "(" + w.Left.String() + " || " + w.Right.String() + ")"
	}
	return w.Name
}
