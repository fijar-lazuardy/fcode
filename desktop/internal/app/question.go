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
	Custom      *bool            `json:"allowCustomAnswer"` // nil allows one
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

// questionDraft is an answer in progress, by question id. It outlives its card.
type questionDraft map[string]*questionAnswer

// questionAnswer is the options picked or the text typed: using one drops the
// other, except that text wins over options ticked after it.
type questionAnswer struct {
	selected *ui.Set[string] // option values
	custom   *ui.Signal[string]
}

func newQuestionDraft(questions []question) questionDraft {
	d := questionDraft{}
	for _, q := range questions {
		d[q.ID] = &questionAnswer{selected: ui.NewSet[string](), custom: ui.NewSignal("")}
	}
	return d
}

func (d questionDraft) clear() {
	for _, answer := range d {
		answer.selected.Clear()
		answer.custom.Set("")
	}
}

func (d *questionAnswer) toggle(q question, value string) {
	if q.MultiSelect {
		d.selected.Toggle(value)
		return
	}
	d.selected.Replace(value)
	d.custom.Set("")
}

func (d *questionAnswer) answer(q question) any {
	if custom := strings.TrimSpace(d.custom.Get()); custom != "" {
		return custom
	}
	var values []string
	for _, o := range q.Options {
		if v := o.resolvedValue(); d.selected.Has(v) {
			values = append(values, v)
		}
	}
	switch {
	case len(values) == 0:
		return nil
	case q.MultiSelect:
		return values
	}
	return values[0]
}

// answers is nil until every question has one.
func (d questionDraft) answers(questions []question, hasFiles func(id string) bool) map[string]any {
	out := map[string]any{}
	for _, q := range questions {
		a := d[q.ID].answer(q)
		if a == nil && hasFiles(q.ID) {
			a = ""
		}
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

func (a *App) questionCard(requestID string, q question, draft *questionAnswer) {
	ui.Column().Style(s.Gap(8)).Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Text(q.Header).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(s.Palette.TextMuted))
		})
		ui.Text(q.Question).Style(breakLong(func() string { return q.Question }), s.FontWeight(500))
		for _, o := range q.Options {
			v := o.resolvedValue()
			optionRow(o, func() bool { return draft.selected.Has(v) }, q.MultiSelect, func() { draft.toggle(q, v) })
		}
		if q.Custom != nil && !*q.Custom {
			return
		}
		key := questionKey(requestID, q.ID)
		ui.Row().Style(s.Wrap(true), s.GapX(8), s.GapY(4), s.Align(s.Center)).Children(func() {
			ui.Text("Other:").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			ui.Row().Style(s.Grow(1), s.Basis(160), s.MinWidth(0), s.Gap(4), s.Align(s.Center)).Children(func() {
				ui.TextInput(draft.custom).Placeholder("Type a custom answer…").Style(s.FontSize(13), s.Grow(1), s.MinWidth(0)).
					OnChange(func() {
						if draft.custom.Peek() != "" {
							draft.selected.Clear()
						}
					})
				iconButton(iconPaperclip, "Attach files to this answer").OnClick(a.do(func() { a.attach(key, a.opts.PickFiles) }))
			})
		})
		a.attachmentChips(key)
	})
}

func optionRow(o questionOption, selected func() bool, multi bool, onClick func()) {
	off, on := "○", "●"
	if multi {
		off, on = "☐", "☑"
	}
	ui.ButtonBase().Label(o.Label).
		Style(s.Padding(8, 12), s.Radius(8), s.Gap(8), s.Align(s.Start), s.Justify(s.Start), s.BorderWidth(1),
			s.BorderColor(func() s.Color {
				if selected() {
					return s.Palette.Accent
				}
				return s.Palette.Border
			}), lit(selected, s.Palette.SurfaceHover, s.Palette.SurfaceHover)).
		Children(func() {
			ui.Row().Style(s.Gap(10), s.Align(s.Start)).Children(func() {
				ui.Text(func() string {
					if selected() {
						return on
					}
					return off
				}).Style(s.FontSize(14), s.TextColor(s.Palette.Accent), s.MinWidth(18))
				ui.Column().Style(s.Gap(2), s.Grow(1)).Children(func() {
					ui.Text(o.Label).Style(s.FontWeight(500))
					if o.Description != "" {
						ui.Text(o.Description).Style(s.FontSize(12), s.TextColor(pal.subtle))
					}
				})
			})
		}).
		OnClick(onClick)
}
