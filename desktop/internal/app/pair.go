package app

import (
	"context"
	"errors"

	s "github.com/egoist/mygo/style"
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

func (a *App) pairView() {
	f := &a.pair
	ui.Column().Style(s.Width(420), s.Gap(14), s.Padding(24)).Children(func() {
		ui.Text("Pair with an fcode server").Style(s.FontSize(20), s.FontWeight(s.Bold))
		ui.Text("On the server, run `fcode pair` and paste the link it prints. Codes expire after 5 minutes.").
			Style(s.TextColor(s.Palette.TextMuted))
		// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep f.link in a *ui.Signal and pass it
		// TODO(mygo 1.0): Submitted() is gone: run the code in .OnSubmit(func() { … })
		submitted := ui.TextInput(&f.link).
			Placeholder("http://100.64.0.1:3773/pair#token=…").Key("link").Label("Pairing link").
			Disabled(f.busy).Submitted()
		ui.Text("Or enter the server's address and the code.").Style(s.TextColor(s.Palette.TextMuted))
		ui.Row().Style(s.Gap(8)).Children(func() {
			// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep f.host in a *ui.Signal and pass it
			ui.TextInput(&f.host).Placeholder("100.64.0.1:3773").Key("host").Label("Server address").Style(s.Grow(1)).Disabled(f.busy)
			// TODO(mygo 1.0): this handler changes submitted, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
			// TODO(mygo 1.0): ui.TextInput takes a signal in 1.0, not a pointer: keep f.code in a *ui.Signal and pass it
			ui.TextInput(&f.code).Placeholder("ABCD1234EFGH").OnSubmit(func() {
				submitted = true
			}).Key("code").Label("Code").Style(s.Width(140)).Disabled(f.busy)

		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if f.err != "" {
			ui.Text(f.err).Style(s.TextColor(s.Palette.Danger))
		}
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.PrimaryButton("Pair").Disabled(f.busy).OnClick(func() {
				submitted = true
			})
			// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if len(a.envs) > 0 && ui.Button("Cancel").Disabled(f.busy).Clicked() {
				a.pair = pairForm{}
				a.page = pageNone
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if f.busy {
				ui.Spinner()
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
