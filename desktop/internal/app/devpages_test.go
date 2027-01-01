package app

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/auth"
	"github.com/fijar-lazuardy/lokal/desktop/internal/forward"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// devHarness opens a thread whose agent wrote reply, on a server that dial
// reaches the ports of.
func devHarness(t *testing.T, reply string, dial forward.Dialer) *harness {
	h := scriptsHarness(t, nil)
	h.a.opts.tunnel = func(auth.Credential) forward.Dialer { return dial }
	h.thread("t1", threadSnap{items: []any{state.TurnItem{ID: "i1", Type: "assistant_message", Text: reply}}})
	t.Cleanup(h.a.Stop)
	return h
}

// remoteSite is a page on another machine, and the port it has there, which is
// taken on this computer.
func remoteSite(t *testing.T) (forward.Dialer, int) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "hello from there ", r.URL) }))
	t.Cleanup(srv.Close)
	port := srv.Listener.Addr().(*net.TCPAddr).Port
	return func(_ context.Context, p int) (net.Conn, error) {
		if p != port {
			return nil, forward.ErrPortRefused
		}
		return net.Dial("tcp", srv.Listener.Addr().String())
	}, port
}

func (h *harness) lastOpened() *url.URL {
	h.t.Helper()
	all := h.tt.OpenedURLs()
	if len(all) == 0 {
		h.t.Fatalf("the browser opened nothing; texts %q", h.tt.Texts())
	}
	u, err := url.Parse(all[len(all)-1])
	if err != nil {
		h.t.Fatal(err)
	}
	return u
}

// clickLink clicks a paragraph that is one link, by its text.
func (h *harness) clickLink(text string) {
	h.t.Helper()
	r, ok := h.tt.Find(text)
	if !ok {
		h.t.Fatalf("no %q in %q", text, h.tt.Texts())
	}
	h.tt.ClickAt(ui.Point{X: r.X + 12, Y: r.Y + r.H/2})
	h.settle()
}

func devServersMsg(port int, thread string) map[string]any {
	return map[string]any{"scannedAt": "x", "servers": []any{
		map[string]any{"host": "localhost", "port": port, "url": fmt.Sprintf("http://localhost:%d", port), "processName": "vite", "pid": 7, "terminal": nil, "agent": map[string]any{"threadId": thread}},
		map[string]any{"host": "localhost", "port": 9999, "url": "http://localhost:9999", "processName": "other", "pid": 8, "terminal": map[string]any{"threadId": "t2", "terminalId": "x"}},
	}}
}

func TestALinkToTheServersLocalhostOpensItsPage(t *testing.T) {
	dial, port := remoteSite(t)
	h := devHarness(t, fmt.Sprintf("The dev server runs. Its page:\n\n[the page](http://localhost:%d/app?x=1)\n\n`localhost:%d`", port, port), dial)
	h.stale = true // the toast
	h.clickLink("the page")
	u := h.lastOpened()
	if u.Port() == strconv.Itoa(port) || u.Path != "/app" || u.RawQuery != "x=1" {
		t.Fatalf("opened %s, which is this computer's own page", u)
	}
	resp, err := http.Get(u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if body, _ := io.ReadAll(resp.Body); string(body) != "hello from there /app?x=1" {
		t.Fatalf("got %q", body)
	}
	h.snapshot("dev-page-toast")

	local := u.Port()
	h.clickLink(fmt.Sprintf("localhost:%d", port))
	if u := h.lastOpened(); u.Port() != local || len(h.a.envs[0].forwards) != 1 {
		t.Fatalf("a second click opened %s, with %d forwards", u, len(h.a.envs[0].forwards))
	}

	h.click("Thread actions")
	h.click("Thread details")
	h.b.push(t, devServersRPC, devServersMsg(port, "t1"))
	h.settle()
	h.shows("Web pages", "open as localhost:"+local)
	h.hides("localhost:9999") // another thread's
	h.snapshot("dev-pages")
	h.click(fmt.Sprintf("Stop opening localhost:%d on this computer", port))
	if _, err := net.Dial("tcp", "127.0.0.1:"+local); err == nil {
		t.Fatal("still open after it was stopped")
	}
	h.shows("Web pages", "vite") // it still runs there
}

func TestOnTheSameMachineTheLinkIsLeftAlone(t *testing.T) {
	h := devHarness(t, "http://127.0.0.1:5173/\n\nhttps://example.com/a", func(_ context.Context, port int) (net.Conn, error) {
		return net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	})
	h.clickLink("http://127.0.0.1:5173/")
	if u := h.lastOpened(); u.String() != "http://127.0.0.1:5173/" || len(h.a.envs[0].forwards) != 0 {
		t.Fatalf("opened %s with %d forwards", u, len(h.a.envs[0].forwards))
	}
	h.clickLink("https://example.com/a")
	if u := h.lastOpened(); u.String() != "https://example.com/a" {
		t.Fatalf("opened %s", u)
	}
}

func TestAPageThatCannotBeOpenedSaysWhy(t *testing.T) {
	for want, refusal := range map[string]error{
		"nothing answers there on box":                      forward.ErrPortRefused,
		"box does not let this computer open its web pages": forward.ErrNotOffered,
	} {
		h := devHarness(t, "http://localhost:5173", func(context.Context, int) (net.Conn, error) { return nil, refusal })
		h.stale = true
		h.clickLink("http://localhost:5173")
		h.shows(want)
		if got := h.tt.OpenedURLs(); len(got) != 0 {
			t.Errorf("opened %q, this computer's own page", got)
		}
	}
}

func TestAddressesInScriptOutputOpen(t *testing.T) {
	dial, port := remoteSite(t)
	h := devHarness(t, "", dial)
	h.stale = true
	h.runMenu("Run Dev")
	h.terminal("script-dev", true)
	h.b.push(t, observeTerminalRPC, map[string]any{"type": "snapshot", "snapshot": map[string]any{"cols": 120, "rows": 40,
		"history": fmt.Sprintf("$ vp run dev\r\n\r\n  VITE v8.0.0  ready in 212 ms\r\n\r\n  ➜  Local:   http://localhost:%d/\r\n  ➜  press h to show help\r\n", port)}})
	h.settle()
	h.snapshot("dev-page-output")
	h.click(fmt.Sprintf("http://localhost:%d/", port))
	if u := h.lastOpened(); u.Port() == strconv.Itoa(port) {
		t.Fatalf("opened %s", u)
	}
}

func TestPaletteOpensAndStopsPages(t *testing.T) {
	dial, port := remoteSite(t)
	h := devHarness(t, "", dial)
	h.stale = true
	if h.b.last(devServersRPC) != nil || h.open(devServersRPC) {
		t.Fatal("the server scans its ports for nothing")
	}
	h.tt.Key(ui.Cmd, ui.KeyK)
	h.settle()
	h.b.push(t, devServersRPC, devServersMsg(port, "t1"))
	h.settle()
	h.tt.Type(fmt.Sprintf("open localhost:%d", port))
	h.settle()
	h.snapshot("dev-page-palette")
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	h.lastOpened()
	if h.open(devServersRPC) {
		t.Fatal("the server still scans its ports with the palette closed")
	}

	h.click("Other") // a page stays open away from its thread
	h.tt.Key(ui.Cmd, ui.KeyK)
	h.settle()
	h.tt.Type("stop opening")
	h.settle()
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	if n := len(h.a.envs[0].forwards); n != 0 {
		t.Fatalf("%d pages still open", n)
	}
}

func TestRemovingAServerClosesItsPages(t *testing.T) {
	dial, port := remoteSite(t)
	h := devHarness(t, fmt.Sprintf("http://localhost:%d", port), dial)
	h.stale = true
	h.clickLink(fmt.Sprintf("http://localhost:%d", port))
	local := h.lastOpened().Host
	h.a.envs[0].stop()
	if _, err := net.Dial("tcp", strings.Replace(local, "localhost", "127.0.0.1", 1)); err == nil {
		t.Fatal("still open")
	}
}

func TestLinksToThisMachineAreTold(t *testing.T) {
	for link, want := range map[string]int{
		"http://localhost:5173": 5173, "https://LOCALHOST/x": 443, "http://app.localhost:80": 80, "http://0.0.0.0:8000/": 8000, "http://[::1]:3000": 3000, "http://127.0.0.2": 80,
		"http://localhost.example:5173": 0, "http://192.168.1.5:5173": 0, "ftp://localhost": 0, "localhost:5173": 0, "http://localhost:99999": 0, "file:///etc/passwd": 0,
	} {
		if _, port, ok := devLink(link); ok != (want != 0) || ok && port != want {
			t.Errorf("%s: %d %v", link, port, ok)
		}
	}
	u, port, _ := devLink("http://app.localhost:3000/a?b#c")
	if got := atLocalPort(u, port+1); got != "http://app.localhost:3001/a?b#c" {
		t.Errorf("got %s", got)
	}
	u, _, _ = devLink("http://0.0.0.0:3000/")
	if got := atLocalPort(u, 3000); got != "http://localhost:3000/" {
		t.Errorf("got %s", got)
	}
}

// open reports a stream of tag that has not been closed.
func (h *harness) open(tag string) bool {
	for _, s := range h.b.subs {
		if s.tag == tag && !s.closed {
			return true
		}
	}
	return false
}
