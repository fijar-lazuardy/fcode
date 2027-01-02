package app

import (
	"embed"
	"path"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// licenseFiles are written by scripts/licenses.sh.
//
//go:embed licenses/*.txt
var licenseFiles embed.FS

type license struct{ name, text string }

// licenses lists what the client is made of, itself first.
func licenses() []license {
	entries, _ := licenseFiles.ReadDir("licenses")
	var out []license
	for _, f := range entries {
		text, _ := licenseFiles.ReadFile(path.Join("licenses", f.Name()))
		name := strings.TrimSuffix(f.Name(), ".txt")
		if name == "lokal" {
			name = "Lokal"
		} else if strings.Contains(name, ".") { // a module's path
			name = strings.ReplaceAll(name, "_", "/")
		}
		out = append(out, license{strings.ReplaceAll(name, "_", " "), strings.TrimSpace(string(text))})
	}
	slices.SortStableFunc(out, func(x, y license) int {
		if (x.name == "Lokal") != (y.name == "Lokal") {
			return boolOrder(x.name == "Lokal")
		}
		return strings.Compare(strings.ToLower(x.name), strings.ToLower(y.name))
	})
	return out
}

// kind is a license's name, as its text tells.
func (l license) kind() string {
	switch {
	// Before MIT, whose grant the font licence begins with.
	case strings.Contains(l.text, "SIL Open Font License, Version 1.1"):
		return "OFL 1.1"
	case strings.Contains(l.text, "Permission is hereby granted, free of charge"):
		return "MIT"
	case strings.Contains(l.text, "Apache License"):
		return "Apache 2.0"
	case strings.Contains(l.text, "ISC License") || strings.Contains(l.text, "with or without fee is hereby granted"):
		return "ISC"
	case strings.Contains(l.text, "Redistribution and use in source and binary forms"):
		return "BSD"
	}
	return ""
}

// buildName is the version and, where the build knows it, the commit.
func buildName(version string) string {
	name := firstNonEmpty(version, "development build")
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return name
	}
	revision, changed := "", false
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			revision = s.Value
		case "vcs.modified":
			changed = s.Value == "true"
		}
	}
	if len(revision) >= 10 {
		name += " (" + revision[:10]
		if changed {
			name += ", with local changes"
		}
		name += ")"
	}
	return name
}

func (a *App) aboutSettings() {
	muted := style.Of(style.TextColor(style.Palette.TextMuted), textSmall)
	build := buildName(a.opts.Version)
	sectionHeading("Versions", func() {
		normalButton("Copy", withIcon(iconCopy)).OnClick(a.do(func() {
			var lines []string
			lines = append(lines, "This app: "+build)
			lines = append(lines, "System: "+runtime.GOOS+"/"+runtime.GOARCH)
			for _, e := range a.envs {
				e.lock()
				v := firstNonEmpty(e.config.ServerVersion, "Not connected")
				label := e.Label()
				e.unlock()
				lines = append(lines, "Server "+label+": "+v)
			}
			a.copyText(strings.Join(lines, "\n"))
		}))
	})
	settingsCard(func() {
		row := func(first bool, label string, value func() string) {
			content := func() {
				ui.Row().Style(style.Gap(12), style.Padding(12, 0), style.Align(style.Center)).Children(func() {
					ui.Text(label).Style(textBody)
					ui.Spacer()
					ui.Text(value).Selectable().Style(style.Font(monoFont), textSmall, style.TextColor(style.Palette.TextMuted), style.TextAlign(style.End))
				})
			}
			if first {
				content()
			} else {
				divided(content)
			}
		}
		row(true, "This app", func() string { return build })
		row(false, "System", func() string { return runtime.GOOS + "/" + runtime.GOARCH })
		type server struct{ id, label, version string }
		ui.For(live(a, func() []server {
			var out []server
			for _, e := range a.envs {
				out = append(out, server{e.ID(), e.Label(), e.config.ServerVersion})
			}
			return out
		}), func(s server) string { return s.id }, func(s server) {
			row(false, "Server: "+s.label, func() string { return firstNonEmpty(s.version, "Not connected") })
		})
	})
	sectionHeading("Open-source licenses", nil)
	ui.Text("Lokal's desktop client is built with these.").Style(muted, style.Margin(0, 0, 8, 0))
	settingsCard(func() {
		for i, l := range licenses() {
			open := ui.NewSignal(false)
			item := func() {
				listRow(l.name).Expanded(open.Get).
					Style(style.Padding(8, 0)).
					Children(func() {
						ui.Text(l.name).Style(textBody, style.SingleLine(true), style.MinWidth(0), style.Shrink(1))
						ui.Spacer()
						ui.Text(l.kind()).Style(muted, style.NoWrap(true))
						ui.Icon(iconChevron).Style(iconSize(12), style.TextColor(style.Palette.TextMuted), style.Rotate(func() float32 { return chevronRotation(!open.Get()) }))
					}).
					OnClick(func() { open.Set(!open.Peek()) })
				ui.Show(open.Get, func() {
					ui.Text(l.text).Selectable().Style(textSmall, style.TextColor(style.Palette.TextMuted), style.Padding(0, 0, 12, 0))
				})
			}
			if i > 0 {
				divided(item)
			} else {
				item()
			}
		}
	})
}
