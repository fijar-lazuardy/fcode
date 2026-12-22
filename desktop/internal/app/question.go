package app

import (
	"encoding/json"
	"strings"

	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

type question struct {
	ID          string           `json:"id"`
	Header      string           `json:"header"`
	Question    string           `json:"question"`
	Options     []questionOption `json:"options"`
	MultiSelect bool             `json:"multiSelect"`
}

type questionOption struct {
	Label       string `json:"label"`
	Description string `json:"description"`
	Value       string `json:"value"`
	Preview     string `json:"preview"`
}

func (o questionOption) resolvedValue() string {
	if o.Value != "" {
		return o.Value
	}
	return o.Label
}

type questionDraft struct {
	selected map[string]map[string]bool // question id → selected option values
	custom   map[string]string          // question id → custom text
}

func (d *questionDraft) isSelected(qID, value string) bool {
	if d.selected == nil {
		return false
	}
	return d.selected[qID][value]
}

func (d *questionDraft) toggle(q question, value string) {
	if d.selected == nil {
		d.selected = map[string]map[string]bool{}
	}
	sel := d.selected[q.ID]
	if sel == nil {
		sel = map[string]bool{}
		d.selected[q.ID] = sel
	}
	if q.MultiSelect {
		sel[value] = !sel[value]
		if !sel[value] {
			delete(sel, value)
		}
	} else {
		for k := range sel {
			delete(sel, k)
		}
		sel[value] = true
		d.setCustom(q.ID, "")
	}
}

func (d *questionDraft) customPtr(qID string) *string {
	if d.custom == nil {
		d.custom = map[string]string{}
	}
	if _, ok := d.custom[qID]; !ok {
		d.custom[qID] = ""
	}
	v := d.custom[qID]
	return &v
}

func (d *questionDraft) setCustom(qID, text string) {
	if d.custom == nil {
		d.custom = map[string]string{}
	}
	d.custom[qID] = text
	if text != "" && d.selected != nil {
		delete(d.selected, qID)
	}
}

func (d *questionDraft) customText(qID string) string {
	if d.custom == nil {
		return ""
	}
	return d.custom[qID]
}

func (d *questionDraft) answer(q question) any {
	custom := strings.TrimSpace(d.customText(q.ID))
	if custom != "" {
		return custom
	}
	sel := d.selected[q.ID]
	if len(sel) == 0 {
		return nil
	}
	if q.MultiSelect {
		var values []string
		for _, o := range q.Options {
			v := o.resolvedValue()
			if sel[v] {
				values = append(values, v)
			}
		}
		return values
	}
	for _, o := range q.Options {
		v := o.resolvedValue()
		if sel[v] {
			return v
		}
	}
	return nil
}

func (d *questionDraft) answers(questions []question) map[string]any {
	out := map[string]any{}
	for _, q := range questions {
		a := d.answer(q)
		if a == nil {
			return nil
		}
		out[q.ID] = a
	}
	return out
}

func parseQuestions(it state.TurnItem) []question {
	var fields struct {
		Questions []question `json:"questions"`
	}
	_ = json.Unmarshal(it.Raw, &fields)
	return fields.Questions
}

func (a *App) questionCard(q question, draft *questionDraft) {
	// PORT: questionCard waits for its port to MyGo 1.0.
}

func optionRow(o questionOption, selected, multi bool, onClick func()) {
	// PORT: optionRow waits for its port to MyGo 1.0.
}
