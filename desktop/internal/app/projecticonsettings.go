package app

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode/utf16"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// The kinds of project icon to pick, in the order shown.
const (
	pickAutomatic = iota
	pickEmoji
	pickLetters
	pickImage
)

const (
	iconImagesShown = 20
	iconTextLimit   = 32
)

// iconColorOrder is projectColors by hue, as T3 offers them.
var iconColorOrder = []string{"gray", "red", "orange", "amber", "yellow", "lime", "green", "emerald", "teal", "cyan", "sky", "blue", "indigo", "violet", "purple", "fuchsia", "pink", "rose"}

// monogramText is ProjectMonogramText of packages/contracts/src/project.ts.
var monogramText = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N}\p{M}\x{200c}\x{200d}]*$`)

// iconPicker is the icon being picked on the project's page.
type iconPicker struct {
	kind           *ui.Signal[int]
	has            int // the kind the project had when last looked at
	emoji, letters *ui.Signal[string]
	color          *ui.Signal[string]
	query          *ui.Signal[string]
	images         []string
	searched       string // the query images answers
	seq            int
	searching      bool
	err            string
}

func iconKind(p state.Project) int {
	switch {
	case p.Icon != nil && p.Icon.Kind == "emoji":
		return pickEmoji
	case p.Icon != nil && p.Icon.Kind == "monogram":
		return pickLetters
	case p.Icon == nil && p.FaviconPath != nil:
		return pickImage
	}
	return pickAutomatic
}

func newIconPicker(p state.Project) *iconPicker {
	i := &iconPicker{kind: ui.NewSignal(iconKind(p)), has: iconKind(p), emoji: ui.NewSignal(""), letters: ui.NewSignal(""), color: ui.NewSignal("blue"), query: ui.NewSignal("")}
	if p.Icon != nil {
		i.emoji.Set(p.Icon.Emoji)
		i.letters.Set(p.Icon.Text)
		if _, known := projectColors[p.Icon.Color]; known {
			i.color.Set(p.Icon.Color)
		}
	}
	return i
}

// setProjectIcon saves the picked icon and picked file, one of which is nil.
func (a *App) setProjectIcon(e *Env, id string, icon map[string]any, favicon any) {
	pg := a.projectPage
	if pg.busy {
		return
	}
	var value any
	if icon != nil {
		value = icon
	}
	pg.icon.err = ""
	a.mutateProject(e, id, "project.update", map[string]any{"projectIcon": value, "faviconPath": favicon}, func(err error) {
		if err != nil {
			a.projectFailed(pg, &pg.icon.err, "Icon not changed: "+friendly(err))
			e.lock()
			p, _ := e.project(id)
			e.unlock()
			pg.icon.kind.Set(iconKind(p))
		}
	})
}

func (a *App) searchIconImages(e *Env, id string) {
	i := a.projectPage.icon
	query := strings.TrimSpace(i.query.Peek())
	e.lock()
	p, _ := e.project(id)
	e.unlock()
	i.seq++
	seq := i.seq
	i.searching, i.searched, i.err = true, query, ""
	later(a, func(ctx context.Context) ([]fileEntry, error) {
		var res struct {
			Entries []fileEntry `json:"entries"`
		}
		raw, err := e.backend.Call(ctx, "projects.searchEntries", map[string]any{
			"cwd": p.WorkspaceRoot, "query": query, "limit": iconImagesShown, "kind": "file", "imageOnly": true,
		})
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		return res.Entries, err
	}, func(entries []fileEntry, err error) {
		if i.seq != seq {
			return
		}
		i.searching, i.images = false, nil
		if err != nil {
			i.err = "Could not look for images: " + friendly(err)
			return
		}
		for _, entry := range entries {
			i.images = append(i.images, entry.Path)
		}
	})
}

func (a *App) projectIconSection(e *Env, id string, off func() bool) {
	pg := a.projectPage
	i := pg.icon
	muted := s.TextColor(s.Palette.TextMuted)
	project := live(a, func() state.Project { p, _ := e.project(id); return p })

	ui.Watch(func() int { return iconKind(project()) }, func(now, _ int) {
		if i.has != now {
			i.has = now
			i.kind.Set(now) // changed by this page or elsewhere
		}
	})

	sectionLabel("Icon").Style(s.Margin(12, 0, 0, 0))
	card().Style(s.Gap(8), s.Padding(12, 16)).Children(func() {
		ui.Row().Style(s.Wrap(true), s.Gap(12), s.Align(s.Center)).Children(func() {
			a.projectIcon(e, id)
			segmented(i.kind, "Automatic", "Emoji", "Letters", "Image").Label("Project icon").Disabled(off).OnChange(a.do(func() {
				i.err = ""
				switch kind := i.kind.Peek(); {
				case kind == pickImage:
					a.searchIconImages(e, id)
				case kind == pickAutomatic:
					e.lock()
					p, _ := e.project(id)
					e.unlock()
					if p.Icon != nil || p.FaviconPath != nil {
						a.setProjectIcon(e, id, nil, nil)
					}
				}
			}))
		})
		ui.DynamicOn(i.kind.Get, func(kind int) {
			switch kind {
			case pickEmoji:
				save := a.do(func() {
					emoji := strings.TrimSpace(i.emoji.Peek())
					if emoji == "" || len(utf16.Encode([]rune(emoji))) > iconTextLimit {
						i.err = "Enter one emoji."
						return
					}
					a.setProjectIcon(e, id, map[string]any{"kind": "emoji", "emoji": emoji}, nil)
				})
				ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.TextInput(i.emoji).Placeholder("🚀").OnSubmit(save).Label("Emoji to show").Disabled(off).Style(s.Grow(1), s.Basis(100), s.MinWidth(0))
					ui.Button("Use emoji").Disabled(off).OnClick(save)
				})
			case pickLetters:
				save := a.do(func() {
					text := strings.TrimSpace(i.letters.Peek())
					if !monogramText.MatchString(text) || len(utf16.Encode([]rune(text))) > iconTextLimit {
						i.err = "Enter letters or digits, without spaces."
						return
					}
					a.setProjectIcon(e, id, map[string]any{"kind": "monogram", "text": text, "color": i.color.Peek()}, nil)
				})
				ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.TextInput(i.letters).Placeholder("AB").OnSubmit(save).Label("Letters to show").Disabled(off).Style(s.Grow(1), s.Basis(100), s.MinWidth(0))
					ui.Button("Use letters").Disabled(off).OnClick(save)
				})
				a.iconColors(i, off)
			case pickImage:
				a.iconImageList(e, id, off)
			default:
				// An icon picked on another app may be of a kind this one cannot make.
				ui.Show(func() bool { p := project(); return p.Icon != nil && iconKind(p) == pickAutomatic }, func() {
					ui.Text("This project has an icon picked in another app.").Style(fontSize(12), muted)
					ui.Row().Children(func() {
						ui.Button("Use the automatic icon").Disabled(off).OnClick(a.do(func() { a.setProjectIcon(e, id, nil, nil) }))
					})
				}, func() {
					ui.Text("The favicon found in the project, or a folder.").Style(fontSize(12), muted)
				})
			}
		})
		failed := live(a, func() string { return i.err })
		ui.Show(func() bool { return failed() != "" }, func() {
			ui.Text(failed).Role(ui.RoleAlert).Style(fontSize(12), s.TextColor(s.Palette.Danger))
		})
	})
}

func (a *App) iconColors(i *iconPicker, off func() bool) {
	ui.Row().Style(s.Wrap(true), s.Gap(4)).Children(func() {
		for _, name := range iconColorOrder {
			color := projectColors[name]
			ui.ButtonBase().Label("Color "+name).Tooltip(name).Disabled(off).
				Style(s.Width(24), s.Height(24), s.Radius(12), s.Align(s.Center), s.Justify(s.Center), s.Background(color)).
				Children(func() {
					ui.Show(func() bool { return i.color.Get() == name }, func() {
						ui.Icon(iconCheck).Style(fontSize(13), s.TextColor(s.Hex("#ffffff")))
					})
				}).
				OnClick(a.do(func() { i.color.Set(name) }))
		}
	})
}

func (a *App) iconImageList(e *Env, id string, off func() bool) {
	i := a.projectPage.icon
	muted := s.TextColor(s.Palette.TextMuted)
	current := live(a, func() string {
		if p, _ := e.project(id); p.Icon == nil && p.FaviconPath != nil {
			return *p.FaviconPath
		}
		return ""
	})
	ui.Show(func() bool { return current() != "" }, func() {
		ui.Text(func() string { return "Now: " + current() }).Style(fontSize(12), muted, s.SingleLine(true))
	})
	field := ui.SearchField(i.query).Placeholder("Find an image in the project")
	field.Label("Find an image").OnChange(a.do(func() { a.searchIconImages(e, id) }))
	images := live(a, func() []string { return slices.Clone(i.images) })
	ui.Show(live(a, func() bool { return len(i.images) == 0 }), func() {
		ui.Text(live(a, func() string {
			switch {
			case i.searching:
				return "Looking…"
			case i.seq == 0:
				return "Type to find an image."
			}
			return "No image found."
		})).Style(fontSize(12), muted)
	})
	ui.For(images, func(path string) string { return path }, func(path string) {
		menuRow(path, "Use "+path).Disabled(off).Children(func() {
			ui.Text(path).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.SingleLine(true))
			ui.Show(func() bool { return current() == path }, func() { ui.Icon(iconCheck).Style(fontSize(14)) })
		}).OnClick(a.do(func() { a.setProjectIcon(e, id, nil, path) }))
	})
}
