package app

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"

	"github.com/fijar-lazuardy/fcode/desktop/internal/forward"
	"github.com/fijar-lazuardy/fcode/desktop/internal/rpc"
	"github.com/fijar-lazuardy/fcode/desktop/internal/session"
)

// A link to localhost in a thread means the server's machine, which this
// computer reaches through a forward unless they are the same.

const devServersRPC = "subscribeDiscoveredLocalServers"

// devServer is DiscoveredLocalServer in packages/contracts/src/preview.ts: a web
// server on the server's machine, with the thread whose terminal or agent runs it.
type devServer struct {
	Port        int    `json:"port"`
	URL         string `json:"url"`
	ProcessName string `json:"processName"`
	Terminal    struct {
		ThreadID string `json:"threadId"`
	} `json:"terminal"`
	Agent struct {
		ThreadID string `json:"threadId"`
	} `json:"agent"`
}

// devServers are those of an environment, while something lists them. Guarded by Env.mu.
type devServers struct {
	list []devServer
	sub  subscription
}

// openForward is a forward and the page it was started for.
type openForward struct {
	*forward.Forward
	url string
}

// syncDevServers follows the open thread's dev servers while the palette or the
// thread's details can show them, as the server scans its ports for it.
func (a *App) syncDevServers() {
	shown := a.page == pageThread && (a.details.open.Peek() || a.commands.Open.Peek())
	for _, e := range a.envs {
		e.lock()
		here := shown && a.envID == e.ID()
		if here && e.dev.sub == nil {
			e.dev.sub = e.backend.Subscribe(devServersRPC, func() any { return map[string]any{} }, func(v json.RawMessage) error {
				var msg struct {
					Servers []devServer `json:"servers"`
				}
				err := json.Unmarshal(v, &msg)
				e.mu.Lock()
				e.dev.list = msg.Servers
				e.mu.Unlock()
				e.redraw()
				return err
			})
		} else if !here && e.dev.sub != nil {
			e.dev.sub.Close()
			e.dev = devServers{}
		}
		e.unlock()
	}
}

// devLink reads a link to a web page on the machine it was written on.
func devLink(link string) (u *url.URL, port int, ok bool) {
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || !isLocalHost(u.Hostname()) {
		return nil, 0, false
	}
	text := u.Port()
	if text == "" {
		text = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	port, err = strconv.Atoi(text)
	return u, port, err == nil && port > 0 && port < 1<<16
}

func isLocalHost(host string) bool {
	host = strings.ToLower(host)
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && (ip.Unmap().IsLoopback() || ip.IsUnspecified())
}

// atLocalPort is the address of a page through a forward. Names such as
// app.localhost stay, as a server can tell its sites apart by them.
func atLocalPort(u *url.URL, port int) string {
	host := u.Hostname()
	if _, err := netip.ParseAddr(host); err == nil {
		host = "localhost"
	}
	out := *u
	out.Host = net.JoinHostPort(host, strconv.Itoa(port))
	return out.String()
}

var devURL = regexp.MustCompile(`(?i)https?://(?:localhost|[a-z0-9.-]+\.localhost|127\.\d+\.\d+\.\d+|0\.0\.0\.0|\[::1?\])(?::\d+)?(?:[/?#][^\s"'<>` + "`" + `]*)?`)

// devPageCode makes `http://localhost:5173`, which agents tend to write as code,
// a link, also without its scheme.
func devPageCode(code string) (string, bool) {
	if strings.HasPrefix(code, "localhost:") || strings.HasPrefix(code, "127.0.0.1:") {
		code = "http://" + code
	}
	_, _, ok := devLink(code)
	return code, ok && !strings.ContainsAny(code, " \t\n")
}

// outputLine shows a line of a terminal, whose localhost addresses can be opened.
func (a *App) outputLine(line string) ui.Element {
	found := devURL.FindAllStringIndex(line, -1)
	if len(found) == 0 {
		return ui.Text(line)
	}
	return ui.RichText(func() {
		done := 0
		for _, at := range found {
			link := strings.TrimRight(line[at[0]:at[1]], ".,;:!?)")
			ui.Text(line[done:at[0]])
			ui.Link(link, "").OnClick(func() { a.openDevLink(link) })
			done = at[0] + len(link)
		}
		ui.Text(line[done:])
	})
}

// openDevLink opens a link to localhost in the browser, as the open page's
// server means it. It reports false for any other link.
func (a *App) openDevLink(link string) bool {
	u, port, ok := devLink(link)
	e := a.env(a.envID)
	if !ok || e == nil {
		return false
	}
	a.do(func() { a.openDevPage(e, u, port) })()
	return true
}

func (a *App) openDevPage(e *Env, u *url.URL, port int) {
	if f, ok := e.forwarded(port); ok {
		a.refs.window.OpenURL(atLocalPort(u, f.Local))
		return
	}
	// Through an SSH tunnel the server itself is at a port of this computer.
	base, basePort, baseLocal := devLink(e.cred.HTTPBase)
	if baseLocal && base.Scheme == u.Scheme && basePort == port {
		a.refs.window.OpenURL(u.String())
		return
	}
	key := e.ID() + "/" + strconv.Itoa(port)
	if a.devPagesOpening[key] {
		return
	}
	a.devPagesOpening[key] = true
	dial := a.opts.tunnel(e.cred)
	later(a, func(ctx context.Context) (*forward.Forward, error) {
		same, err := forward.SameMachine(ctx, dial)
		if same || baseLocal && errors.Is(err, forward.ErrNotOffered) {
			return nil, nil // the link is right as it is
		}
		if err != nil {
			return nil, err
		}
		// A page that is not there is better said here than by the browser.
		c, err := dial(ctx, port)
		if err != nil {
			return nil, err
		}
		_ = c.Close()
		return forward.Start(dial, port)
	}, func(f *forward.Forward, err error) {
		delete(a.devPagesOpening, key)
		name := "localhost:" + strconv.Itoa(port)
		switch {
		case err != nil:
			a.toast = "Could not open " + name + ": " + devPageProblem(e, err)
		case f == nil:
			a.refs.window.OpenURL(u.String())
		case a.env(e.ID()) != e: // removed, or paired again, in the meantime
			f.Close()
		default:
			e.forwards = append(e.forwards, openForward{f, u.String()})
			a.refs.window.OpenURL(atLocalPort(u, f.Local))
			a.toast = "Port " + strconv.Itoa(port) + " of " + e.Label() + " is now open on this computer as localhost:" + strconv.Itoa(f.Local) + ". Stop it in Thread details."
		}
	})
}

func devPageProblem(e *Env, err error) string {
	switch {
	case errors.Is(err, forward.ErrPortRefused):
		return "nothing answers there on " + e.Label() + "."
	case errors.Is(err, forward.ErrNotOffered):
		return e.Label() + " does not let this computer open its web pages."
	case errors.Is(err, rpc.ErrUnauthorized):
		return "pair with " + e.Label() + " again first."
	}
	return friendly(err)
}

func (e *Env) forwarded(port int) (openForward, bool) {
	i := slices.IndexFunc(e.forwards, func(f openForward) bool { return f.Port == port })
	if i < 0 {
		return openForward{}, false
	}
	return e.forwards[i], true
}

func (e *Env) stopForward(port int) {
	if f, ok := e.forwarded(port); ok {
		f.Close()
		e.forwards = slices.DeleteFunc(e.forwards, func(o openForward) bool { return o == f })
	}
}

// devPage is a page of the server's machine that can be opened. local is its
// port on this computer, 0 while it has none.
type devPage struct {
	port, local      int
	url, title, note string
}

// devPages lists the open thread's dev servers, then what else of the server is
// open to this computer. Called with e locked.
func (a *App) devPages(e *Env) []devPage {
	var out []devPage
	add := func(port int, url, note string) {
		p := devPage{port: port, url: url, title: "localhost:" + strconv.Itoa(port), note: note}
		if f, ok := e.forwarded(port); ok {
			p.local, p.note = f.Local, "open here"
			if f.Local != port {
				p.note = "open as localhost:" + strconv.Itoa(f.Local)
			}
		}
		out = append(out, p)
	}
	listed := func(port int) bool { return slices.ContainsFunc(out, func(p devPage) bool { return p.port == port }) }
	for _, d := range e.dev.list {
		if _, port, ok := devLink(d.URL); ok && port == d.Port && !listed(port) && a.page == pageThread &&
			(d.Terminal.ThreadID == a.threadID || d.Agent.ThreadID == a.threadID) {
			add(port, d.URL, d.ProcessName)
		}
	}
	for _, f := range e.forwards {
		if !listed(f.Port) {
			add(f.Port, f.url, "")
		}
	}
	return out
}

// paletteDevPages offers the open thread's web pages, and to stop those of any
// server that are open to this computer. Called with every env locked.
func (a *App) paletteDevPages(add func(id, title, detail, keywords string, run func()) *command.Item) {
	for _, e := range a.envs {
		here := a.page == pageThread && a.envID == e.ID() && e.conn.Kind == session.Ready
		for _, p := range a.devPages(e) {
			key := e.ID() + "|" + strconv.Itoa(p.port)
			if here {
				add("page|"+key, "Open "+p.title, p.note, "web page browser dev server port preview", func() { a.openDevLink(p.url) })
			}
			if p.local != 0 {
				add("page-stop|"+key, "Stop opening "+p.title, "From "+e.Label(), "web page port forward close", func() { e.stopForward(p.port) })
			}
		}
	}
}
