package app

import (
	"encoding/json"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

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
	ui.Column().Key(q.ID).Style(s.Gap(8)).Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Text(q.Header).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(s.Palette.TextMuted))
		})
		ui.Text(q.Question).Style(s.FontWeight(500))
		for i, o := range q.Options {
			v := o.resolvedValue()
			selected := draft.isSelected(q.ID, v)
			// TODO(mygo 1.0): optionRow no longer takes a context: give the key to the element it makes with .Key
			optionRow(o, selected, q.MultiSelect, func() {
				draft.toggle(q, v)
			})
		}
		customText := draft.customText(q.ID)
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text("Other:").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep customText in a *ui.Signal and pass it
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.TextInput(&customText).Placeholder("Type a custom answer…").Key("custom").Style(s.FontSize(13), s.Grow(1)).Changed() {
				draft.setCustom(q.ID, customText)
			}
		})
	})
}

func optionRow(o questionOption, selected, multi bool, onClick func()) {
	p := pal()
	b := ui.ButtonBase().Label(o.Label).Style(s.Padding(8, 12), s.Radius(8), s.Gap(8), s.Align(s.Start), s.Justify(s.Start))
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if selected {
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(s.Palette.SurfaceHover).Border(1, s.Palette.Accent)
	} else if b.Hovered() {
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(s.Palette.SurfaceHover).Border(1, s.Palette.Border)
	} else {
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		b.Border(1, s.Palette.Border)
	}
	b.Children(func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Start)).Children(func() {
			indicator := "○"
			if multi {
				indicator = "☐"
			}
			if selected {
				indicator = "●"
				if multi {
					indicator = "☑"
				}
			}
			ui.Text(indicator).Style(s.FontSize(14), s.TextColor(s.Palette.Accent), s.MinWidth(18))
			ui.Column().Style(s.Gap(2), s.Grow(1)).Children(func() {
				ui.Text(o.Label).Style(s.FontWeight(500))
				if o.Description != "" {
					// TODO(mygo 1.0): .TextColor(p.subtle) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(o.Description).Style(s.FontSize(12), s.TextColor(p.subtle))
				}
			})
		})
	})
	b.OnClick(func() {
		onClick()
	})
}
