package state

import "encoding/json"

// ThreadGroup is what a thread says about the group it is in: there is no list
// of groups, so a group is its member threads (packages/contracts
// orchestrationV2.ts ThreadGroup).
type ThreadGroup struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Passed back as it came, so that another client's icon survives a rename.
	Icon json.RawMessage `json:"icon,omitempty"`
}

// Color is the name of the icon's ProjectIconColor, "" without one.
func (g ThreadGroup) Color() string {
	var icon ProjectIcon
	_ = json.Unmarshal(g.Icon, &icon)
	return icon.Color
}

// ColoredGroupIcon is the icon that only says a group's color.
func ColoredGroupIcon(color string) json.RawMessage {
	icon, _ := json.Marshal(map[string]string{"kind": "lucide", "name": "folder", "color": color})
	return icon
}
