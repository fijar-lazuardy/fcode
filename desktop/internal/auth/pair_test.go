package auth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fijar-lazuardy/fcode/desktop/internal/rpc"
)

type fakeServer struct {
	protocol     int
	tokenStatus  int
	noTicketRPC  bool
	tokenCalls   int
	tokenForm    url.Values
	ticketPaths  []string
	ticketBearer string
}

func (f *fakeServer) start(t *testing.T) Target {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/t3/environment", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"environmentId":"env-1","label":"gaming-pc","serverVersion":"0.9.0","orchestrationProtocolVersion":%d,"platform":{"os":"linux","arch":"x64"},"capabilities":{}}`, f.protocol)
	})
	mux.HandleFunc("POST /oauth/token", func(w http.ResponseWriter, r *http.Request) {
		f.tokenCalls++
		_ = r.ParseForm()
		f.tokenForm = r.PostForm
		if f.tokenStatus != 0 {
			w.WriteHeader(f.tokenStatus)
			fmt.Fprint(w, `{"_tag":"EnvironmentAuthInvalidError","code":"auth_invalid","reason":"invalid_credential","traceId":"x"}`)
			return
		}
		fmt.Fprint(w, `{"access_token":"session-token","issued_token_type":"urn:ietf:params:oauth:token-type:access_token","token_type":"Bearer","expires_in":2592000,"scope":"rpc"}`)
	})
	ticket := func(w http.ResponseWriter, r *http.Request) {
		f.ticketPaths = append(f.ticketPaths, r.URL.Path)
		f.ticketBearer = r.Header.Get("Authorization")
		if f.noTicketRPC && strings.HasSuffix(r.URL.Path, "/rpc") {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"ticket":"tick et","expiresAt":"2026-11-28T00:00:00.000Z"}`)
	}
	mux.HandleFunc("POST /api/auth/websocket-ticket/rpc", ticket)
	mux.HandleFunc("POST /api/auth/websocket-ticket", ticket)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	target, err := ParseLink(srv.URL + "/pair#token=ABC123")
	if err != nil {
		t.Fatal(err)
	}
	return target
}

func TestPairRedeemsCodeAndMintsTicket(t *testing.T) {
	f := &fakeServer{protocol: 2}
	target := f.start(t)

	cred, err := Pair(context.Background(), nil, target, Device{Label: "laptop", OS: "Linux"})
	if err != nil {
		t.Fatal(err)
	}
	if cred.EnvironmentID != "env-1" || cred.Label != "gaming-pc" || cred.AccessToken != "session-token" {
		t.Fatalf("credential = %+v", cred)
	}
	want := url.Values{
		"grant_type":           {"urn:ietf:params:oauth:grant-type:token-exchange"},
		"subject_token":        {"ABC123"},
		"subject_token_type":   {"urn:t3:params:oauth:token-type:environment-bootstrap"},
		"requested_token_type": {"urn:ietf:params:oauth:token-type:access_token"},
		"client_device_type":   {"desktop"},
		"client_label":         {"laptop"},
		"client_os":            {"Linux"},
	}
	if f.tokenForm.Encode() != want.Encode() {
		t.Fatalf("token form = %s\nwant %s", f.tokenForm.Encode(), want.Encode())
	}

	socket, err := SocketURL(context.Background(), nil, cred)
	if err != nil {
		t.Fatal(err)
	}
	if want := cred.WSBase + "ws?wsTicket=tick+et"; socket != want {
		t.Fatalf("socket url = %s, want %s", socket, want)
	}
	if f.ticketBearer != "Bearer session-token" || len(f.ticketPaths) != 1 {
		t.Fatalf("ticket requests %v with %q", f.ticketPaths, f.ticketBearer)
	}
}

func TestPairChecksServerBeforeUsingTheCode(t *testing.T) {
	f := &fakeServer{protocol: 3}
	target := f.start(t)

	_, err := Pair(context.Background(), nil, target, Device{})
	if !errors.Is(err, rpc.ErrVersionMismatch) {
		t.Fatalf("err = %v, want ErrVersionMismatch", err)
	}
	if f.tokenCalls != 0 {
		t.Fatal("an incompatible server consumed the pairing code")
	}

	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "<!doctype html><title>router</title>")
	}))
	defer other.Close()
	wrong, _ := ParseHostCode(other.URL, "ABC123")
	if _, err := Pair(context.Background(), nil, wrong, Device{}); !errors.Is(err, ErrNotFcodeServer) {
		t.Fatalf("err = %v, want ErrNotFcodeServer", err)
	}
}

func TestPairReportsRejectedCode(t *testing.T) {
	f := &fakeServer{protocol: 2, tokenStatus: http.StatusUnauthorized}
	if _, err := Pair(context.Background(), nil, f.start(t), Device{}); !errors.Is(err, ErrCodeRejected) {
		t.Fatalf("err = %v, want ErrCodeRejected", err)
	}
}

func TestTicketFallsBackToBareRouteOn404(t *testing.T) {
	f := &fakeServer{protocol: 2, noTicketRPC: true}
	target := f.start(t)
	cred := Credential{HTTPBase: target.HTTPBase, WSBase: target.WSBase, AccessToken: "session-token"}

	if _, err := SocketURL(context.Background(), nil, cred); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(f.ticketPaths, ","); got != "/api/auth/websocket-ticket/rpc,/api/auth/websocket-ticket" {
		t.Fatalf("ticket paths = %s", got)
	}
}

func TestSocketURLReportsRevokedSession(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	target, _ := ParseHostCode(srv.URL, "x")
	_, err := SocketURL(context.Background(), nil, Credential{HTTPBase: target.HTTPBase, WSBase: target.WSBase})
	if !errors.Is(err, rpc.ErrUnauthorized) {
		t.Fatalf("err = %v, want rpc.ErrUnauthorized", err)
	}
}

func TestStoreKeepsOneCredentialPerEnvironment(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "credentials.json")
	s := NewStore(path)

	if creds, err := s.Load(); err != nil || len(creds) != 0 {
		t.Fatalf("empty store = %v, %v", creds, err)
	}
	must(t, s.Put(Credential{EnvironmentID: "a", AccessToken: "1"}))
	must(t, s.Put(Credential{EnvironmentID: "b", AccessToken: "2"}))
	must(t, s.Put(Credential{EnvironmentID: "a", AccessToken: "3"})) // re-pair

	creds, err := NewStore(path).Load()
	must(t, err)
	if len(creds) != 2 || creds[0].AccessToken != "3" || creds[1].EnvironmentID != "b" {
		t.Fatalf("credentials = %+v", creds)
	}
	info, err := os.Stat(path)
	must(t, err)
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("credentials file mode = %v, want 0600", info.Mode().Perm())
	}

	must(t, s.Remove("a"))
	creds, _ = s.Load()
	if len(creds) != 1 || creds[0].EnvironmentID != "b" {
		t.Fatalf("after remove = %+v", creds)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestRevokeClientPostsTheSessionAsJSON(t *testing.T) {
	var gotType, gotBearer, gotBody string
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/auth/clients/revoke" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		gotType, gotBearer = r.Header.Get("Content-Type"), r.Header.Get("Authorization")
		body, _ := io.ReadAll(r.Body)
		gotBody = string(body)
		w.WriteHeader(status)
		fmt.Fprint(w, `{"revoked":true}`)
	}))
	t.Cleanup(srv.Close)
	cred := Credential{HTTPBase: srv.URL + "/", AccessToken: "tok"}
	if err := RevokeClient(context.Background(), srv.Client(), cred, "s-2"); err != nil {
		t.Fatal(err)
	}
	if gotType != "application/json" || gotBearer != "Bearer tok" || gotBody != `{"sessionId":"s-2"}` {
		t.Fatalf("sent %q %q %q", gotType, gotBearer, gotBody)
	}
	status = http.StatusUnauthorized
	if err := RevokeClient(context.Background(), srv.Client(), cred, "s-2"); !errors.Is(err, rpc.ErrUnauthorized) {
		t.Fatalf("401 gave %v", err)
	}
}
