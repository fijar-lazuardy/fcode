package forward

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coder/websocket"

	"github.com/fijar-lazuardy/fcode/desktop/internal/auth"
	"github.com/fijar-lazuardy/fcode/desktop/internal/rpc"
)

// fcodeServer answers as apps/server/src/preview/PreviewTunnel.ts does. ports
// has the loopback of its machine, by port, as addresses here.
func fcodeServer(t *testing.T, ports map[string]string) auth.Credential {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer token" || strings.Contains(r.URL.String(), "token") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		up, err := net.Dial("tcp", ports[r.URL.Query().Get("port")])
		if r.URL.Path != "/api/preview/tunnel" || err != nil {
			w.Header().Set("x-t3-tunnel-port-refused", "1")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		down := websocket.NetConn(context.Background(), ws, websocket.MessageBinary)
		go func() { _, _ = io.Copy(up, down); up.Close() }()
		_, _ = io.Copy(down, up)
		down.Close()
	}))
	t.Cleanup(srv.Close)
	return auth.Credential{WSBase: "ws" + strings.TrimPrefix(srv.URL, "http") + "/", AccessToken: "token"}
}

// devSite is a page with hot reload over a websocket, as Vite serves it.
func devSite(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/hmr" {
			ws, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			_, msg, _ := ws.Read(r.Context())
			_ = ws.Write(r.Context(), websocket.MessageText, append([]byte("got "), msg...))
			_, _, _ = ws.Read(r.Context())
			return
		}
		fmt.Fprint(w, strings.Repeat("page ", 100_000))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func freePort(t *testing.T) int {
	ln, err := listen(0)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range ln {
		l.Close()
	}
	return ln[0].Addr().(*net.TCPAddr).Port
}

func start(t *testing.T, port int) *Forward {
	site := devSite(t)
	dial := Tunnel(fcodeServer(t, map[string]string{fmt.Sprint(port): site.Listener.Addr().String()}))
	f, err := Start(dial, port)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	return f
}

func TestAPageAndItsHotReloadComeThrough(t *testing.T) {
	port := freePort(t)
	f := start(t, port)
	if f.Local != port {
		t.Fatalf("on port %d, not %d, so sign-ins that return to it fail", f.Local, port)
	}
	resp, err := http.Get(fmt.Sprintf("http://localhost:%d/", f.Local))
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || len(body) != 500_000 {
		t.Fatalf("read %d bytes, %v", len(body), err)
	}
	ws, _, err := websocket.Dial(t.Context(), fmt.Sprintf("ws://localhost:%d/hmr", f.Local), nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = ws.Write(t.Context(), websocket.MessageText, []byte("hello"))
	if _, msg, err := ws.Read(t.Context()); string(msg) != "got hello" {
		t.Fatalf("hot reload said %q, %v", msg, err)
	}

	f.Close()
	if _, _, err := ws.Read(t.Context()); err == nil {
		t.Fatal("a stopped forward still carries its connections")
	}
	if _, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", f.Local)); err == nil {
		t.Fatal("a stopped forward still listens")
	}
}

// A browser asks ::1 before 127.0.0.1, and would show what is there instead.
func TestAPortTakenOnEitherAddressIsNotShared(t *testing.T) {
	for _, address := range []string{"127.0.0.1:0", "[::1]:0"} {
		taken, err := net.Listen("tcp", address)
		if err != nil {
			t.Logf("no %s here", address)
			continue
		}
		port := taken.Addr().(*net.TCPAddr).Port
		if f := start(t, port); f.Local == port {
			t.Errorf("shares port %d with what listens on %s", port, address)
		}
		taken.Close()
	}
}

func ask(t *testing.T, f *Forward, request string) (status int, body string) {
	c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", f.Local))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	fmt.Fprint(c, request)
	resp, err := http.ReadResponse(bufio.NewReader(c), nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

func TestASiteThatRenamesItselfToThisComputerGetsNothing(t *testing.T) {
	f := start(t, freePort(t))
	for host, want := range map[string]int{
		"localhost": 200, "app.localhost:5173": 200, "127.0.0.1:5173": 200, "[::1]:5173": 200,
		"evil.example": 403, "localhost.evil.example:5173": 403, "192.168.1.5": 403, "": 403,
	} {
		if got, _ := ask(t, f, "GET / HTTP/1.1\r\nHost: "+host+"\r\nConnection: close\r\n\r\n"); got != want {
			t.Errorf("%q: %d, want %d", host, got, want)
		}
	}
	if got, _ := ask(t, f, "EHLO localhost\r\n\r\n"); got != 403 {
		t.Errorf("carries what is not a web page: %d", got)
	}
}

func TestAPageThatWentAwaySaysSo(t *testing.T) {
	f, err := Start(Tunnel(fcodeServer(t, nil)), freePort(t))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	status, body := ask(t, f, "GET / HTTP/1.1\r\nHost: localhost\r\n\r\n")
	if status != 502 || !strings.Contains(body, "nothing answers") {
		t.Fatalf("%d %s", status, body)
	}
}

func TestOnlyThisUsersConnectionsAreServed(t *testing.T) {
	addr := func(s string) *net.TCPAddr { a, _ := net.ResolveTCPAddr("tcp", s); return a }
	const table = `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 0100007F:1435 0100007F:A000 01 00000000:00000000 00:00000000 00000000  1000        0 1
   1: 0100007F:A000 0100007F:1435 01 00000000:00000000 00:00000000 00000000  1001        0 2
   2: 0000000000000000FFFF00000100007F:A001 0000000000000000FFFF00000100007F:1435 01 00000000:00000000 00:00000000 00000000  1002        0 3
   3: 00000000000000000000000001000000:A002 00000000000000000000000001000000:1435 01 00000000:00000000 00:00000000 00000000  1003        0 4`
	four, six := addr("127.0.0.1:5173"), addr("[::1]:5173")
	for _, tc := range []struct {
		client, server *net.TCPAddr
		want           int
	}{
		{addr("127.0.0.1:40960"), four, 1001}, // the client's end, not ours
		{addr("127.0.0.1:40961"), four, 1002},
		{addr("[::1]:40962"), six, 1003},
		{addr("127.0.0.1:40963"), four, -1},
	} {
		if got := procOwner(table, tc.client, tc.server); got != tc.want {
			t.Errorf("%v: %d, want %d", tc.client, got, tc.want)
		}
	}
	const lsof = "p10\nu501\nf5\nn127.0.0.1:5173->127.0.0.1:40960\np11\nu502\nf6\nn127.0.0.1:40960->127.0.0.1:5173\nn[::1]:40962->[::1]:5173\n"
	for client, server := range map[*net.TCPAddr]*net.TCPAddr{addr("127.0.0.1:40960"): four, addr("[::1]:40962"): six} {
		if got := lsofOwner(lsof, client, server); got != 502 {
			t.Errorf("lsof %v: %d", client, got)
		}
	}
	if got := lsofOwner(lsof, addr("127.0.0.1:1"), four); got != -1 {
		t.Errorf("lsof made up %d", got)
	}
}

func TestTheServersMachineIsToldApart(t *testing.T) {
	direct := func(ctx context.Context, port int) (net.Conn, error) {
		return net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	}
	if same, err := SameMachine(t.Context(), direct); !same || err != nil {
		t.Errorf("this computer: %v, %v", same, err)
	}
	if same, err := SameMachine(t.Context(), Tunnel(fcodeServer(t, nil))); same || err != nil {
		t.Errorf("a machine without that port: %v, %v", same, err)
	}
	busy := func(context.Context, int) (net.Conn, error) {
		c, s := net.Pipe()
		go func() { _, _ = s.Read(make([]byte, 100)); s.Close() }()
		return c, nil
	}
	if same, err := SameMachine(t.Context(), busy); same || err != nil {
		t.Errorf("a machine with something else on that port: %v, %v", same, err)
	}
	bad := fcodeServer(t, nil)
	bad.AccessToken = "old"
	if _, err := SameMachine(t.Context(), Tunnel(bad)); !errors.Is(err, rpc.ErrUnauthorized) {
		t.Errorf("signed out: %v", err)
	}
	site := httptest.NewServer(http.NotFoundHandler())
	defer site.Close()
	old := auth.Credential{WSBase: "ws" + strings.TrimPrefix(site.URL, "http") + "/"}
	if _, err := SameMachine(t.Context(), Tunnel(old)); !errors.Is(err, ErrNotOffered) {
		t.Errorf("a server without tunnels: %v", err)
	}
}
