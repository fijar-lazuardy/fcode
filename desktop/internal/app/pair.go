package app

import (
	"context"
	"errors"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/auth"
	"github.com/fijar-lazuardy/fcode/desktop/internal/rpc"
)

type pairForm struct {
	link, host, code string
	err              string
	busy             bool
}

// OpenLink shows a pairing link the system opened the app with, filled in
// for the user to confirm, since any web page can open one. Main thread; it
// may come before Start.
func (a *App) OpenLink(link string) {
	if a.win == nil {
		a.startLink = link
		return
	}
	a.win.Update(func() { a.showLink(link) })
}

func (a *App) showLink(link string) {
	if a.pair.busy {
		return
	}
	a.openPair("")
	a.pair.link = link
}

func (a *App) pairView(c *ui.Context) {
	t := c.Theme()
	f := &a.pair
	ui.Column(c).Width(420).Gap(14).Padding(24).Children(func() {
		ui.Text(c, "Pair with an fcode server").FontSize(20).Bold()
		ui.Text(c, "On the server, run `fcode pair` and paste the link it prints. Codes expire after 5 minutes.").
			Wrap().TextColor(t.TextMuted)
		submitted := ui.TextInput(c.Key("link"), &f.link).Label("Pairing link").
			Placeholder("http://100.64.0.1:3773/pair#token=…").Disabled(f.busy).Submitted()
		ui.Text(c, "Or enter the server's address and the code.").TextColor(t.TextMuted)
		ui.Row(c).Gap(8).Children(func() {
			ui.TextInput(c.Key("host"), &f.host).Label("Server address").Placeholder("100.64.0.1:3773").Grow(1).Disabled(f.busy)
			if ui.TextInput(c.Key("code"), &f.code).Label("Code").Placeholder("ABCD1234EFGH").Width(140).Disabled(f.busy).Submitted() {
				submitted = true
			}
		})
		if f.err != "" {
			ui.Text(c, f.err).Wrap().TextColor(t.Danger)
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if ui.PrimaryButton(c, "Pair").Disabled(f.busy).Clicked() {
				submitted = true
			}
			if len(a.envs) > 0 && ui.Button(c, "Cancel").Disabled(f.busy).Clicked() {
				a.pair = pairForm{}
				a.page = pageNone
			}
			if f.busy {
				ui.Spinner(c)
			}
		})
		if submitted && !f.busy {
			a.startPairing()
		}
	})
}

func (a *App) startPairing() {
	f := &a.pair
	var target auth.Target
	var err error
	if f.link != "" {
		target, err = auth.ParseLink(f.link)
	} else {
		target, err = auth.ParseHostCode(f.host, f.code)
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
		a.pair = pairForm{}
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
