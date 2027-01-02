package app

import (
	"context"
	"errors"
	"net/url"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/auth"
	"github.com/fijar-lazuardy/lokal/desktop/internal/rpc"
)

type pairForm struct {
	link, host, code *ui.Signal[string]
	err              string
	busy             bool
}

func newPairForm() pairForm {
	return pairForm{link: ui.NewSignal(""), host: ui.NewSignal(""), code: ui.NewSignal("")}
}

// clear empties the form, keeping the signals its fields show.
func (f *pairForm) clear() {
	f.link.Set("")
	f.host.Set("")
	f.code.Set("")
	f.err, f.busy = "", false
}

// OpenLink handles a link the system opened the app with: a thread link opens
// its thread, and a pairing link is filled in for the user to confirm, since
// any web page can open one. Main thread; it may come before Start.
func (a *App) OpenLink(link string) {
	if a.win == nil {
		a.startLink = link
		return
	}
	a.post(func() { a.showLink(link) })
}

func (a *App) showLink(link string) {
	if envID, threadID, ok := threadLink(link); ok {
		a.openThreadTarget(envID, threadID)
		return
	}
	if a.pair.busy {
		return
	}
	a.openPair("")
	a.pair.link.Set(link)
}

// threadLink reads a copied thread link, lokal://threads/<environment>/<thread>
// (and legacy fcode:// or t3code:// channel variants).
func threadLink(link string) (envID, threadID string, ok bool) {
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || !auth.IsAppLinkScheme(u.Scheme) || strings.ToLower(u.Host) != "threads" {
		return "", "", false
	}
	env, thread, _ := strings.Cut(strings.Trim(u.EscapedPath(), "/"), "/")
	envID, envErr := url.PathUnescape(env)
	threadID, threadErr := url.PathUnescape(thread)
	if envErr != nil || threadErr != nil || envID == "" || threadID == "" || strings.Contains(thread, "/") {
		return "", "", false
	}
	return envID, threadID, true
}

func (a *App) pairView() {
	f := &a.pair
	busy := live(a, func() bool { return f.busy })
	failure := live(a, func() string { return f.err })
	window := ui.Current().Size()
	var link, code, connect ui.Element
	var hold func()
	submit := a.do(func() {
		if !f.busy {
			hold()
			a.startPairing()
		}
	})
	ready := func() bool {
		if strings.TrimSpace(f.link.Get()) != "" {
			return true
		}
		return strings.TrimSpace(f.host.Get()) != "" && strings.TrimSpace(f.code.Get()) != ""
	}
	cardW := func() s.Length { return s.Length(min(dialogWidth*textScale.Get(), max(window.Get().Width-24, 0))) }

	card().Style(s.Width(cardW), s.Padding(24), s.Gap(16), s.Margin(12)).Children(func() {
		ui.Column().Style(s.Gap(4)).Children(func() {
			ui.Text("Connect to a Lokal server").Style(textPage)
			ui.Text("Run this on the server, then paste the link it shows. The link works for 5 minutes.").
				Style(textBody, s.TextColor(s.Palette.TextMuted))
		})
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), tall(32), s.Background(s.Palette.SurfaceHover), s.Radius(8), s.Padding(0, 12), s.Align(s.Center)).Children(func() {
				ui.Text("lokal pair").Selectable().Style(s.Font(monoFont), textControl, s.Grow(1), s.Basis(0), s.MinWidth(0), s.SingleLine(true))
			})
			iconButton(iconCopy, "Copy command").OnClick(a.do(func() {
				a.refs.window.WriteClipboard("lokal pair")
				a.say("Copied")
			}))
		})
		ui.Column().Style(s.Gap(4)).Children(func() {
			ui.Text("Pairing link").Style(textBody, semibold)
			textField(f.link).Placeholder("http://server:3773/pair#token=…").OnSubmit(submit).
				Label("Pairing link").Disabled(busy).Ref(&link)
			// A link can carry a name the request never goes to.
			ui.Show(func() bool { return linkServer(f.link.Get()) != "" }, func() {
				ui.Text(func() string { return "Connects to " + linkServer(f.link.Get()) }).Style(textSmall, s.TextColor(s.Palette.TextMuted))
			})
		})
		ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Grow(1), s.Height(1), s.Background(s.Palette.Border))
			ui.Text("or type them in").Style(textSmall, s.TextColor(pal.textFaint), s.NoWrap(true))
			ui.Box().Style(s.Grow(1), s.Height(1), s.Background(s.Palette.Border))
		})
		ui.Row().Style(s.Wrap(true), s.GapX(12), s.GapY(12)).Children(func() {
			ui.Column().Style(s.Grow(3), s.Basis(160), s.MinWidth(0), s.Gap(4)).Children(func() {
				ui.Text("Server address").Style(textBody, semibold)
				textField(f.host).Placeholder("100.64.0.1:3773").Label("Server address").Disabled(busy)
			})
			ui.Column().Style(s.Grow(2), s.Basis(120), s.MinWidth(0), s.Gap(4)).Children(func() {
				ui.Text("Code").Style(textBody, semibold)
				textField(f.code).Placeholder("ABCD1234EFGH").OnSubmit(submit).
					Label("Code").Disabled(busy).Ref(&code).Style(s.Font(monoFont))
			})
		})
		ui.DynamicOn(failure, func(msg string) {
			if msg == "" {
				return
			}
			title, detail := splitPairError(msg)
			ui.Row().Style(s.Gap(8), s.Align(s.Start)).Children(func() {
				ui.Column().Style(s.AlignSelf(s.Start), s.NoShrink(true)).Children(func() {
					ui.Icon(iconTriangleAlert).Style(iconSize(16), s.TextColor(s.Palette.Danger))
				})
				ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Text(title).Role(ui.RoleAlert).Style(textSmall, s.TextColor(s.Palette.Danger))
					if detail != "" {
						ui.Text(detail).Style(textSmall, s.TextColor(s.Palette.TextMuted))
					}
				})
			})
		})
		buttonRow(func() {
			ui.Show(live(a, func() bool { return len(a.envs) > 0 }), func() {
				quietButton("Cancel").Disabled(busy).OnClick(a.do(func() {
					f.clear()
					a.page = pageNone
				}))
			})
			connect = mainButton("Connect", busyWhile(busy)).Disabled(func() bool { return busy() || !ready() }).OnClick(submit)
		})
		hold = keepFocus(busy, &link, &code, &connect)
	})
}

func splitPairError(msg string) (string, string) {
	if title, detail, ok := strings.Cut(msg, "\n"); ok {
		return title, detail
	}
	return msg, ""
}

func linkServer(link string) string {
	target, err := auth.ParseLink(link)
	if err != nil {
		return ""
	}
	return target.HTTPBase
}

func (a *App) startPairing() {
	f := &a.pair
	link := f.link.Peek()
	var target auth.Target
	var err error
	if link != "" {
		target, err = auth.ParseLink(link)
	} else {
		target, err = auth.ParseHostCode(f.host.Peek(), f.code.Peek())
	}
	if err != nil {
		f.err = pairError(err)
		return
	}
	f.busy, f.err = true, ""
	later(a, func(ctx context.Context) (auth.Credential, error) {
		cred, err := a.opts.Pair(ctx, target)
		if err != nil {
			return cred, err
		}
		return cred, a.opts.Store.Put(cred)
	}, func(cred auth.Credential, err error) {
		f.busy = false
		if err != nil {
			f.err = pairError(err)
			return
		}
		f.clear()
		a.addEnv(cred)
		a.page, a.envID = pageNone, cred.EnvironmentID
	})
}

func pairError(err error) string {
	switch {
	case errors.Is(err, auth.ErrNotLokalServer):
		return "That address answered, but it is not a Lokal server.\nCheck the address and port, then try again."
	case errors.Is(err, auth.ErrCodeRejected):
		return "The server refused the code: it expired or was already used.\nRun `lokal pair` again for a new one."
	case errors.Is(err, rpc.ErrVersionMismatch):
		return "This app and the server speak different protocol versions.\nUpdate one of them, then connect again. (" + err.Error() + ")"
	case errors.Is(err, context.DeadlineExceeded):
		return "The server did not answer.\nCheck the address and that Tailscale is connected."
	}
	return err.Error()
}
