package state

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Script is a command saved for a project (ProjectScript in
// packages/contracts/src/project.ts).
type Script struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Command      string `json:"command"`
	OnCreate     bool   `json:"runOnWorktreeCreate"`
	Async        *bool  `json:"async"` // false has the agent wait for one run on creation
	OnSettle     bool   `json:"runOnSettle"`
	StopOnSettle bool   `json:"stopOnSettle"`
	PreviewURL   string `json:"previewUrl"` // the web page it serves
	OpensPreview bool   `json:"autoOpenPreview"`

	fields map[string]json.RawMessage // as the server sent it, with what this client does not know
}

func (s *Script) UnmarshalJSON(raw []byte) error {
	type plain Script
	var p plain
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	if err := json.Unmarshal(raw, &p.fields); err != nil {
		return err
	}
	*s = Script(p)
	return nil
}

func (s Script) MarshalJSON() ([]byte, error) {
	out := map[string]any{"icon": "play"}
	for k, v := range s.fields {
		out[k] = v
	}
	out["id"], out["name"], out["command"], out["runOnWorktreeCreate"] = s.ID, s.Name, s.Command, s.OnCreate
	for k, on := range map[string]bool{"runOnSettle": s.OnSettle, "stopOnSettle": s.StopOnSettle, "autoOpenPreview": s.OpensPreview} {
		if _, sent := out[k]; on || sent {
			out[k] = on
		}
	}
	delete(out, "previewUrl")
	if s.PreviewURL != "" {
		out["previewUrl"] = s.PreviewURL
	}
	delete(out, "async")
	if s.Async != nil {
		out["async"] = *s.Async
	}
	return json.Marshal(out)
}

// WaitForIt reports a script that a new thread's agent waits for.
func (s Script) WaitForIt() bool { return s.OnCreate && s.Async != nil && !*s.Async }

// SaveScript puts sc in the list, in place of the one with its id or at the
// end. Only one script can run on each occasion, so sc takes that over.
func SaveScript(list []Script, sc Script) []Script {
	out := slices.Clone(list)
	for i := range out {
		out[i].OnCreate = out[i].OnCreate && !sc.OnCreate
		out[i].OnSettle = out[i].OnSettle && !sc.OnSettle
	}
	if i := slices.IndexFunc(out, func(o Script) bool { return o.ID == sc.ID }); i >= 0 {
		out[i] = sc
		return out
	}
	return append(out, sc)
}

var scriptIcons = []string{"play", "test", "lint", "configure", "build", "debug"} // ProjectScriptIcon

// ScriptIcons lists the icon names the server accepts for a script.
func ScriptIcons() []string { return slices.Clone(scriptIcons) }

// Icon is the script's icon name, defaulting to "play".
func (s Script) Icon() string {
	var name string
	if json.Unmarshal(s.fields["icon"], &name) == nil && slices.Contains(scriptIcons, name) {
		return name
	}
	return "play"
}

// SetIcon sets the script's icon, falling back to "play" for unknown names.
func (s *Script) SetIcon(name string) {
	if !slices.Contains(scriptIcons, name) {
		name = "play"
	}
	if s.fields == nil {
		s.fields = map[string]json.RawMessage{}
	}
	s.fields["icon"] = json.RawMessage(strconv.Quote(name))
}

// Imported is a script of a repository's t3.json as one of the project's own.
func (s Script) Imported(id string) Script {
	s.ID, s.Name, s.Command, s.PreviewURL = id, strings.TrimSpace(s.Name), strings.TrimSpace(s.Command), strings.TrimSpace(s.PreviewURL)
	icon := s.fields["icon"]
	s.fields = nil
	if slices.ContainsFunc(scriptIcons, func(name string) bool { return string(icon) == strconv.Quote(name) }) {
		s.fields = map[string]json.RawMessage{"icon": icon}
	}
	return s
}

const maxScriptID = 24 // MAX_SCRIPT_ID_LENGTH in packages/contracts/src/keybindings.ts

var notInScriptID = regexp.MustCompile(`[^a-z0-9]+`)

// NewScriptID makes an id from a script's name. It is new to the whole server,
// as a shortcut runs the scripts of every project with its id.
func (c *Config) NewScriptID(name string, projects []Project) string {
	taken := map[string]bool{}
	add := func(list []Script) {
		for _, s := range list {
			taken[s.ID] = true
		}
	}
	for _, k := range c.ScriptKeys {
		taken[k.Script] = true // a rule left from a script that is gone
	}
	add(c.scripts)
	for _, own := range c.projectModels {
		if own.Scripts != nil {
			add(*own.Scripts)
		}
	}
	for _, p := range projects {
		add(p.Scripts)
		add(c.ScriptsFor(p))
	}
	base := strings.Trim(notInScriptID.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if base == "" {
		base = "script"
	}
	id := strings.TrimRight(base[:min(len(base), maxScriptID)], "-")
	for n := 2; taken[id]; n++ {
		suffix := "-" + strconv.Itoa(n)
		id = base[:min(len(base), maxScriptID-len(suffix))] + suffix
	}
	return id
}

// ScriptsFor lists a project's scripts, as resolveProjectScripts in
// packages/shared/src/projectScripts.ts does.
func (c *Config) ScriptsFor(p Project) []Script {
	list, _ := c.projectScripts(p)
	return list
}

// OwnScripts reports a project with a list of its own, even an empty one,
// rather than the server's.
func (c *Config) OwnScripts(p Project) bool {
	_, own := c.projectScripts(p)
	return own
}

// ServerScripts are those of every project without its own.
func (c *Config) ServerScripts() []Script { return c.scripts }

// ScriptInUse reports that the server or any of the projects has a script with
// the id. They share its shortcut.
func (c *Config) ScriptInUse(id string, projects []Project) bool {
	has := func(list []Script) bool {
		return slices.ContainsFunc(list, func(s Script) bool { return s.ID == id })
	}
	return has(c.scripts) || slices.ContainsFunc(projects, func(p Project) bool { return has(c.ScriptsFor(p)) })
}

func (c *Config) projectScripts(p Project) (list []Script, own bool) {
	if own := c.projectModels[p.ID].Scripts; own != nil {
		return *own, true
	}
	if c.projectsFolded {
		return c.scripts, false
	}
	if raw, ok := c.scriptOverrides[p.ID]; ok {
		var own *[]Script
		if json.Unmarshal(raw, &own) == nil && own != nil {
			return *own, true
		}
		return c.scripts, false
	}
	if len(p.Scripts) > 0 {
		return p.Scripts, true
	}
	return c.scripts, false
}

// ScriptsPatch is the change of the server's settings (ServerSettingsPatch in
// packages/contracts/src/settings.ts) that gives a project these scripts, or
// the server's for nil. It uses the older of two fields: the server then puts
// the scripts into the project's settings as it has them, where the newer one
// replaces them all with what this client last saw.
func ScriptsPatch(projectID string, list []Script) map[string]any {
	var value any
	if list != nil {
		value = list
	}
	return map[string]any{"projectScriptOverrides": map[string]any{projectID: value}}
}

// ServerScriptsPatch is the same for the server's own scripts.
func ServerScriptsPatch(list []Script) map[string]any {
	return map[string]any{"defaultProjectScripts": append([]Script{}, list...)}
}
