package app

import (
	"context"
	"errors"
	"net/url"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/auth"
	"github.com/fijar-lazuardy/fcode/desktop/internal/rpc"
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
		if a.env(envID) == nil {
			a.toast = "That thread is on a server this computer is not paired with."
		} else {
			a.choose(itemID("thread", envID, threadID))
		}
		return
	}
	if a.pair.busy {
		return
	}
	a.openPair("")
	a.pair.link.Set(link)
}

// threadLink reads a copied thread link, fcode://threads/<environment>/<thread>.
func threadLink(link string) (envID, threadID string, ok bool) {
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || u.Scheme != "fcode" || u.Host != "threads" {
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
	var link, code, pair ui.Element
	var hold func()
	submit := a.do(func() {
		if !f.busy {
			hold()
			a.startPairing()
		}
	})
	ui.Column().Style(s.Width(420), s.Gap(14), s.Padding(24)).Children(func() {
		ui.Text("Pair with an fcode server").Style(fontSize(20), s.FontWeight(s.Bold))
		ui.Text("On the server, run `fcode pair` and paste the link it prints. Codes expire after 5 minutes.").
			Style(s.TextColor(s.Palette.TextMuted))
		ui.TextInput(f.link).Placeholder("http://100.64.0.1:3773/pair#token=…").OnSubmit(submit).
			Label("Pairing link").Disabled(busy).Ref(&link)
		// A link can carry a name the request never goes to.
		ui.Show(func() bool { return linkServer(f.link.Get()) != "" }, func() {
			ui.Text(func() string { return "Connects to " + linkServer(f.link.Get()) })
		})
		ui.Text("Or enter the server's address and the code.").Style(s.TextColor(s.Palette.TextMuted))
		ui.Row().Style(s.Gap(8)).Children(func() {
			ui.TextInput(f.host).Placeholder("100.64.0.1:3773").Label("Server address").Disabled(busy).Style(s.Grow(1))
			ui.TextInput(f.code).Placeholder("ABCD1234EFGH").OnSubmit(submit).
				Label("Code").Disabled(busy).Ref(&code).Style(s.Width(scaled(140)))
		})
		ui.Show(func() bool { return failure() != "" }, func() {
			ui.Text(failure).Style(s.TextColor(s.Palette.Danger))
		})
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.PrimaryButton("Pair").Disabled(busy).OnClick(submit).Ref(&pair)
			ui.Show(live(a, func() bool { return len(a.envs) > 0 }), func() {
				ui.Button("Cancel").Disabled(busy).OnClick(a.do(func() {
					f.clear()
					a.page = pageNone
				}))
			})
			ui.Show(busy, func() { ui.Spinner() })
		})
		hold = keepFocus(busy, link, code, pair)
	})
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
	case errors.Is(err, auth.ErrNotFcodeServer):
		return "That address answered, but it is not an fcode server."
	case errors.Is(err, auth.ErrCodeRejected):
		return "The server refused the code: it expired or was already used. Run `fcode pair` again for a new one."
	case errors.Is(err, rpc.ErrVersionMismatch):
		return "This app and the server speak different protocol versions. Update one of them. (" + err.Error() + ")"
	case errors.Is(err, context.DeadlineExceeded):
		return "The server did not answer. Check the address and that Tailscale is connected."
	}
	return err.Error()
}
