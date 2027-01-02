package app

import (
	"context"
	"path"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

const (
	projectIconSize = 16
	// projectIconPixels is the side a favicon is kept at, enough for sharp
	// edges on a dense screen.
	projectIconPixels = 64

	// noFavicon is PROJECT_FAVICON_FALLBACK_MARKER in
	// packages/shared/src/projectFavicon.ts, what an asset URL ends in when the
	// project has none.
	noFavicon = "project-favicon-missing"
)

// projectPicture is a project's favicon, asked for once per run of the app.
type projectPicture struct {
	src    ui.ImageSource // nil while loading and when there is none
	failed bool           // asked again once the server is back
}

func projectPictureKey(e *Env, p state.Project) string {
	key := e.ID() + "|" + p.WorkspaceRoot
	if p.FaviconPath != nil {
		key += "|" + *p.FaviconPath
	}
	return key
}

// loadProjectIcons fetches the favicons not asked for yet.
func (a *App) loadProjectIcons() {
	if a.opts.HTTP == nil {
		return
	}
	for _, e := range a.envs {
		e.lock()
		ready := e.conn.Kind == session.Ready
		for _, p := range e.shell.Projects {
			key := projectPictureKey(e, p)
			if got := a.projectIcons[key]; got != nil && got.failed && !ready {
				delete(a.projectIcons, key)
			}
			if ready && p.Icon == nil && a.projectIcons[key] == nil {
				a.loadFavicon(e, p, key)
			}
		}
		e.unlock()
	}
}

func (a *App) loadFavicon(e *Env, p state.Project, key string) {
	pic := &projectPicture{}
	a.projectIcons[key] = pic
	resource := map[string]any{"_tag": "project-favicon", "cwd": p.WorkspaceRoot}
	if p.FaviconPath != nil {
		resource["path"] = *p.FaviconPath
	}
	later(a, func(ctx context.Context) (ui.ImageSource, error) {
		url, err := assetURL(ctx, e, resource)
		if err != nil || path.Base(url) == noFavicon {
			return nil, err
		}
		data, err := a.fetchAssetURL(ctx, e, url)
		if err != nil {
			return nil, err
		}
		return decodeFavicon(data)
	}, func(src ui.ImageSource, err error) {
		pic.src, pic.failed = src, err != nil
	})
}

// projectIcon is the icon of a project: the one picked for it, its favicon, or
// a folder.
func (a *App) projectIcon(e *Env, projectID string) {
	type shown struct {
		icon state.ProjectIcon
		src  ui.ImageSource
	}
	ui.DynamicOn(live(a, func() shown {
		p, _ := e.project(projectID)
		if p.Icon != nil {
			return shown{icon: *p.Icon}
		}
		if pic := a.projectIcons[projectPictureKey(e, p)]; pic != nil {
			return shown{src: pic.src}
		}
		return shown{}
	}), func(v shown) {
		color, colored := projectColors[v.icon.Color]
		if !colored {
			color = style.Palette.TextMuted
		}
		box := ui.Row().Style(style.Width(scaled(projectIconSize)), style.Height(scaled(projectIconSize)), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center))
		switch {
		case v.src != nil:
			box.Children(func() {
				ui.Image(func() ui.ImageSource { return v.src }).Fit(ui.Contain).Style(style.Width(scaled(projectIconSize)), style.Height(scaled(projectIconSize)), style.Radius(4), style.Overflow(style.Clip))
			})
		case v.icon.Kind == "emoji":
			box.Children(func() { ui.Text(v.icon.Emoji).Style(textControl, style.NoWrap(true)) })
		case v.icon.Kind == "monogram":
			box.Style(style.Radius(4), style.Background(color.Alpha(0.15))).Children(func() {
				ui.Text(v.icon.Text).Style(style.FontSize(scaled(8.5)), style.FontWeight(700), style.TextColor(color), style.NoWrap(true))
			})
		default:
			box.Children(func() { ui.Icon(iconFolder).Style(iconSize(16), style.TextColor(color)) })
		}
	})
}

// projectCheck is the tick shown on a project color swatch.
var projectCheck = style.Hex("#ffffff")

// projectColors are the ProjectIconColor names, in Tailwind's 600 and 400 as
// the web app showed them.
var projectColors = map[string]style.Color{
	"gray":    style.LightDark(style.Hex("#4b5563"), style.Hex("#9ca3af")),
	"red":     style.LightDark(style.Hex("#dc2626"), style.Hex("#f87171")),
	"orange":  style.LightDark(style.Hex("#ea580c"), style.Hex("#fb923c")),
	"amber":   style.LightDark(style.Hex("#d97706"), style.Hex("#fbbf24")),
	"yellow":  style.LightDark(style.Hex("#ca8a04"), style.Hex("#facc15")),
	"lime":    style.LightDark(style.Hex("#65a30d"), style.Hex("#a3e635")),
	"green":   style.LightDark(style.Hex("#16a34a"), style.Hex("#4ade80")),
	"emerald": style.LightDark(style.Hex("#059669"), style.Hex("#34d399")),
	"teal":    style.LightDark(style.Hex("#0d9488"), style.Hex("#2dd4bf")),
	"cyan":    style.LightDark(style.Hex("#0891b2"), style.Hex("#22d3ee")),
	"sky":     style.LightDark(style.Hex("#0284c7"), style.Hex("#38bdf8")),
	"blue":    style.LightDark(style.Hex("#2563eb"), style.Hex("#60a5fa")),
	"indigo":  style.LightDark(style.Hex("#4f46e5"), style.Hex("#818cf8")),
	"violet":  style.LightDark(style.Hex("#7c3aed"), style.Hex("#a78bfa")),
	"purple":  style.LightDark(style.Hex("#9333ea"), style.Hex("#c084fc")),
	"fuchsia": style.LightDark(style.Hex("#c026d3"), style.Hex("#e879f9")),
	"pink":    style.LightDark(style.Hex("#db2777"), style.Hex("#f472b6")),
	"rose":    style.LightDark(style.Hex("#e11d48"), style.Hex("#fb7185")),
}
