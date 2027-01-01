package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/fijar-lazuardy/lokal/desktop/internal/auth"
	"github.com/fijar-lazuardy/lokal/desktop/internal/rpc"
)

const guard = 5 * time.Second

type clientMsg struct {
	Tag       string          `json:"_tag"`
	ID        json.RawMessage `json:"id"`
	RPC       string          `json:"tag"`
	Payload   json.RawMessage `json:"payload"`
	RequestID json.RawMessage `json:"requestId"`
}

type peer struct {
	t    *testing.T
	conn *websocket.Conn
	in   chan clientMsg
}

func (p *peer) send(frame string) {
	p.t.Helper()
	if err := p.conn.Write(context.Background(), websocket.MessageText, []byte(frame)); err != nil {
		p.t.Fatalf("server write: %v", err)
	}
}

// next returns the next Request or Interrupt, skipping acks and pings.
func (p *peer) next() clientMsg {
	p.t.Helper()
	for {
		select {
		case m := <-p.in:
			if m.Tag == "Request" || m.Tag == "Interrupt" {
				return m
			}
		case <-time.After(guard):
			p.t.Fatal("timed out waiting for a client request")
			return clientMsg{}
		}
	}
}

func (p *peer) request(rpc string) clientMsg {
	p.t.Helper()
	m := p.next()
	if m.Tag != "Request" || m.RPC != rpc {
		p.t.Fatalf("got %s %s, want Request %s", m.Tag, m.RPC, rpc)
	}
	return m
}

func (p *peer) chunk(id json.RawMessage, value string) {
	p.send(fmt.Sprintf(`{"_tag":"Chunk","requestId":%s,"values":[%s]}`, id, value))
}

// serveConfig answers the supervisor's config subscription with a snapshot.
func (p *peer) serveConfig() {
	p.t.Helper()
	p.chunk(p.request(serverConfigRPC).ID, `{"type":"snapshot","config":{}}`)
}

// fakeServer mints single-use tickets and only upgrades a ticket it minted and nobody used.
type fakeServer struct {
	t       *testing.T
	peers   chan *peer
	mu      sync.Mutex
	revoked bool
	minted  []string
	unused  map[string]bool
}

func startServer(t *testing.T) (*fakeServer, auth.Credential) {
	f := &fakeServer{t: t, peers: make(chan *peer, 4), unused: map[string]bool{}}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/auth/websocket-ticket/rpc", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.revoked || r.Header.Get("Authorization") != "Bearer session" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		ticket := fmt.Sprintf("ticket-%d", len(f.minted))
		f.minted = append(f.minted, ticket)
		f.unused[ticket] = true
		fmt.Fprintf(w, `{"ticket":%q,"expiresAt":"2026-11-28T00:00:00.000Z"}`, ticket)
	})
	mux.HandleFunc("GET /ws", func(w http.ResponseWriter, r *http.Request) {
		ticket := r.URL.Query().Get("wsTicket")
		f.mu.Lock()
		ok := f.unused[ticket]
		delete(f.unused, ticket)
		f.mu.Unlock()
		if !ok {
			t.Errorf("socket opened with reused or unknown ticket %q", ticket)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		p := &peer{t: t, conn: conn, in: make(chan clientMsg, 64)}
		f.peers <- p
		for {
			_, data, err := conn.Read(context.Background())
			if err != nil {
				return
			}
			var m clientMsg
			_ = json.Unmarshal(data, &m)
			p.in <- m
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return f, auth.Credential{
		HTTPBase:    srv.URL + "/",
		WSBase:      "ws" + strings.TrimPrefix(srv.URL, "http") + "/",
		AccessToken: "session",
	}
}

func (f *fakeServer) accept() *peer {
	f.t.Helper()
	select {
	case p := <-f.peers:
		return p
	case <-time.After(guard):
		f.t.Fatal("supervisor never connected")
		return nil
	}
}

func (f *fakeServer) mintedCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.minted)
}

type fakeClock struct {
	mu      sync.Mutex
	now     time.Time
	waiters []fakeWaiter
}

type fakeWaiter struct {
	at time.Time
	c  chan time.Time
}

func (f *fakeClock) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

func (f *fakeClock) After(d time.Duration) <-chan time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := make(chan time.Time, 1)
	f.waiters = append(f.waiters, fakeWaiter{f.now.Add(d), c})
	return c
}

func (f *fakeClock) Advance(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = f.now.Add(d)
	kept := f.waiters[:0]
	for _, w := range f.waiters {
		if w.at.After(f.now) {
			kept = append(kept, w)
		} else {
			w.c <- w.at
		}
	}
	f.waiters = kept
}

func (f *fakeClock) pending() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.waiters)
}

type harness struct {
	t      *testing.T
	sup    *Supervisor
	clock  *fakeClock
	states chan State
}

func supervise(t *testing.T, cred auth.Credential) *harness {
	h := &harness{t: t, clock: &fakeClock{now: time.Unix(0, 0)}, states: make(chan State, 64)}
	h.sup = New(Options{
		Dial:    Dialer(nil, cred),
		OnState: func(s State) { h.states <- s },
		Clock:   h.clock,
		Rand:    func() float64 { return 1 }, // always the ceiling
	})
	t.Cleanup(h.sup.Stop)
	return h
}

func (h *harness) waitFor(kind Kind) State {
	h.t.Helper()
	for {
		select {
		case s := <-h.states:
			if s.Kind == kind {
				return s
			}
		case <-time.After(guard):
			h.t.Fatalf("never reached %s; now %s", kind, h.sup.State().Kind)
			return State{}
		}
	}
}

func TestReadyOnlyAfterConfigSnapshot(t *testing.T) {
	f, cred := startServer(t)
	h := supervise(t, cred)
	shell := h.sup.Subscribe("orchestration.subscribeShell", func() any { return nil }, func(json.RawMessage) error { return nil })
	defer shell.Close()

	p := f.accept()
	config := p.request(serverConfigRPC)
	// The socket is open and the request is out, but the session is not usable yet.
	if k := h.sup.State().Kind; k != Connecting {
		t.Fatalf("state before snapshot = %s, want connecting", k)
	}
	if _, err := h.sup.Call(context.Background(), "x", nil); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("call before ready = %v, want ErrNotConnected", err)
	}
	p.chunk(config.ID, `{"type":"snapshot","config":{}}`)
	h.waitFor(Ready)
	p.request("orchestration.subscribeShell")
}

// The reconnect story: after a drop, durable subscriptions resume from the
// owner's cursor, on a fresh ticket.
func TestReconnectResumesSubscriptionsFromCursor(t *testing.T) {
	f, cred := startServer(t)
	h := supervise(t, cred)

	var mu sync.Mutex
	cursor := 0
	applied := make(chan int, 8)
	shell := h.sup.Subscribe("orchestration.subscribeShell",
		func() any {
			mu.Lock()
			defer mu.Unlock()
			if cursor == 0 {
				return map[string]any{}
			}
			return map[string]any{"afterSequence": cursor}
		},
		func(v json.RawMessage) error {
			var item struct{ Sequence int }
			_ = json.Unmarshal(v, &item)
			mu.Lock()
			cursor = item.Sequence
			mu.Unlock()
			applied <- item.Sequence
			return nil
		})
	defer shell.Close()

	p1 := f.accept()
	p1.serveConfig()
	h.waitFor(Ready)
	sub := p1.request("orchestration.subscribeShell")
	if string(sub.Payload) != "{}" {
		t.Fatalf("first subscribe payload = %s, want {}", sub.Payload)
	}
	p1.chunk(sub.ID, `{"kind":"event","sequence":5}`)
	if got := <-applied; got != 5 {
		t.Fatalf("applied %d", got)
	}

	_ = p1.conn.CloseNow() // server restart
	offline := h.waitFor(Offline)
	if want := h.clock.Now().Add(2 * time.Second); !offline.RetryAt.Equal(want) {
		t.Fatalf("retry at %v, want %v (first backoff ceiling)", offline.RetryAt, want)
	}
	h.clock.Advance(2 * time.Second)

	p2 := f.accept()
	p2.serveConfig()
	h.waitFor(Ready)
	if resumed := p2.request("orchestration.subscribeShell"); string(resumed.Payload) != `{"afterSequence":5}` {
		t.Fatalf("resubscribe payload = %s, want afterSequence 5", resumed.Payload)
	}
	if n := f.mintedCount(); n != 2 {
		t.Fatalf("minted %d tickets for 2 connects", n)
	}
}

func TestRestartReopensWithFreshPayload(t *testing.T) {
	f, cred := startServer(t)
	h := supervise(t, cred)
	var mu sync.Mutex
	after := 7
	thread := h.sup.Subscribe("orchestration.subscribeThread", func() any {
		mu.Lock()
		defer mu.Unlock()
		return map[string]any{"threadId": "t1", "afterSequence": after}
	}, func(json.RawMessage) error { return nil })
	defer thread.Close()

	p := f.accept()
	p.serveConfig()
	h.waitFor(Ready)
	first := p.request("orchestration.subscribeThread")

	// snapshot-required: the owner drops its cursor and restarts.
	mu.Lock()
	after = 0
	mu.Unlock()
	thread.Restart()

	if m := p.next(); m.Tag != "Interrupt" || string(m.RequestID) != string(first.ID) {
		t.Fatalf("got %s %s, want Interrupt of %s", m.Tag, m.RequestID, first.ID)
	}
	if again := p.request("orchestration.subscribeThread"); string(again.Payload) != `{"afterSequence":0,"threadId":"t1"}` {
		t.Fatalf("restart payload = %s", again.Payload)
	}
}

// An owner that cannot apply a value resets its cursor and returns an error;
// the stream reopens at once with the fresh payload, without a retry delay.
func TestApplyErrorReopensWithFreshPayload(t *testing.T) {
	f, cred := startServer(t)
	h := supervise(t, cred)
	var mu sync.Mutex
	after := 3
	shell := h.sup.Subscribe("orchestration.subscribeShell", func() any {
		mu.Lock()
		defer mu.Unlock()
		return map[string]any{"afterSequence": after}
	}, func(json.RawMessage) error {
		mu.Lock()
		defer mu.Unlock()
		after = 0
		return errors.New("gap")
	})
	defer shell.Close()

	p := f.accept()
	p.serveConfig()
	h.waitFor(Ready)
	first := p.request("orchestration.subscribeShell")
	p.chunk(first.ID, `{"kind":"snapshot-required"}`)

	// The interrupt of the old stream and the new subscribe race; either order is fine.
	interrupted, reopened := false, false
	for range 2 {
		switch m := p.next(); {
		case m.Tag == "Interrupt" && string(m.RequestID) == string(first.ID):
			interrupted = true
		case m.Tag == "Request" && m.RPC == "orchestration.subscribeShell" && string(m.Payload) == `{"afterSequence":0}`:
			reopened = true
		default:
			t.Fatalf("unexpected %s %s %s", m.Tag, m.RPC, m.Payload)
		}
	}
	if !interrupted || !reopened {
		t.Fatalf("interrupted %v, reopened %v", interrupted, reopened)
	}
	if n := h.clock.pending(); n != 0 {
		t.Fatalf("%d timers pending: the reopen waited on a backoff", n)
	}
}

func TestRevokedSessionParksWithoutRetrying(t *testing.T) {
	f, cred := startServer(t)
	f.revoked = true
	h := supervise(t, cred)

	st := h.waitFor(AuthRequired)
	if !errors.Is(st.Err, rpc.ErrUnauthorized) {
		t.Fatalf("auth-required error = %v", st.Err)
	}
	// A retry loop would have scheduled a timer before reporting the state.
	if n := h.clock.pending(); n != 0 {
		t.Fatalf("parked supervisor scheduled %d retries", n)
	}

	f.mu.Lock()
	f.revoked = false // re-paired on the server side
	f.mu.Unlock()
	h.sup.Retry()
	f.accept().serveConfig()
	h.waitFor(Ready)
}

func TestMutationsAreNeverReplayed(t *testing.T) {
	f, cred := startServer(t)
	h := supervise(t, cred)
	p1 := f.accept()
	p1.serveConfig()
	h.waitFor(Ready)

	failed := make(chan error, 1)
	go func() {
		_, err := h.sup.Dispatch(context.Background(), map[string]any{"type": "thread.stop", "threadId": "t1"})
		failed <- err
	}()
	var first struct{ CommandID string }
	_ = json.Unmarshal(p1.request(dispatchCommandRPC).Payload, &first)
	_ = p1.conn.CloseNow()
	select {
	case err := <-failed:
		if !errors.Is(err, rpc.ErrClosed) {
			t.Fatalf("in-flight dispatch error = %v, want rpc.ErrClosed", err)
		}
	case <-time.After(guard):
		t.Fatal("in-flight dispatch never failed")
	}

	h.waitFor(Offline)
	if _, err := h.sup.Dispatch(context.Background(), map[string]any{"type": "thread.stop"}); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("offline dispatch = %v, want ErrNotConnected", err)
	}
	h.clock.Advance(2 * time.Second)
	p2 := f.accept()
	p2.serveConfig()
	h.waitFor(Ready)

	// The first thing on the new socket after config is the new command, not a replay.
	go h.sup.Dispatch(context.Background(), map[string]any{"type": "thread.stop", "threadId": "t1"})
	var second struct{ CommandID string }
	_ = json.Unmarshal(p2.request(dispatchCommandRPC).Payload, &second)
	if first.CommandID == "" || first.CommandID == second.CommandID {
		t.Fatalf("command ids %q then %q, want two distinct ids", first.CommandID, second.CommandID)
	}
}

func TestBackoff(t *testing.T) {
	cases := []struct {
		failures int
		min, max time.Duration
	}{
		{0, time.Second, 2 * time.Second},
		{1, 2 * time.Second, 4 * time.Second},
		{4, 16 * time.Second, 32 * time.Second},
		{8, 150 * time.Second, 5 * time.Minute},
		{100, 150 * time.Second, 5 * time.Minute},
	}
	for _, c := range cases {
		if lo, hi := retryDelay(c.failures, 0), retryDelay(c.failures, 1); lo != c.min || hi != c.max {
			t.Errorf("failures=%d: delay range [%v, %v], want [%v, %v]", c.failures, lo, hi, c.min, c.max)
		}
	}
}

// Backoff resets only after a connection stays up; a flapping server keeps growing it.
func TestBackoffResetsOnlyAfterStableConnection(t *testing.T) {
	f, cred := startServer(t)
	h := supervise(t, cred)
	drop := func(upFor time.Duration) time.Duration {
		p := f.accept()
		p.serveConfig()
		h.waitFor(Ready)
		h.clock.Advance(upFor)
		_ = p.conn.CloseNow()
		st := h.waitFor(Offline)
		delay := st.RetryAt.Sub(h.clock.Now())
		h.clock.Advance(delay)
		return delay
	}
	if d := drop(time.Second); d != 2*time.Second {
		t.Fatalf("first drop backoff %v", d)
	}
	if d := drop(time.Second); d != 4*time.Second {
		t.Fatalf("flapping drop backoff %v, want it to grow to 4s", d)
	}
	if d := drop(stableAfter); d != 2*time.Second {
		t.Fatalf("drop after a stable connection backoff %v, want reset to 2s", d)
	}
}

// Call drops a stream's values and never acks them, so a streamed method needs
// Stream.
func TestStreamDeliversEveryValue(t *testing.T) {
	f, cred := startServer(t)
	h := supervise(t, cred)
	p := f.accept()
	p.serveConfig()
	h.waitFor(Ready)
	s := h.sup
	var got []string
	done := make(chan error, 1)
	go func() {
		done <- s.Stream(context.Background(), "git.runStackedAction", nil, func(v json.RawMessage) { got = append(got, string(v)) })
	}()
	req := p.request("git.runStackedAction")
	p.chunk(req.ID, `{"n":1}`)
	p.chunk(req.ID, `{"n":2}`)
	p.send(fmt.Sprintf(`{"_tag":"Exit","requestId":%s,"exit":{"_tag":"Success","value":null}}`, req.ID))
	select {
	case err := <-done:
		if err != nil || strings.Join(got, "") != `{"n":1}{"n":2}` {
			t.Fatalf("got %q, %v", got, err)
		}
	case <-time.After(guard):
		t.Fatal("the stream did not end")
	}
}

// A streamed action must end in every case, or its button stays busy.
func TestStreamEndsWithItsFailure(t *testing.T) {
	for name, end := range map[string]func(p *peer, id json.RawMessage, cancel func()){
		"failed": func(p *peer, id json.RawMessage, _ func()) {
			p.send(fmt.Sprintf(`{"_tag":"Exit","requestId":%s,"exit":{"_tag":"Failure","cause":[{"_tag":"Fail","error":{"message":"rejected"}}]}}`, id))
		},
		"cancelled": func(_ *peer, _ json.RawMessage, cancel func()) { cancel() },
		"dropped":   func(p *peer, _ json.RawMessage, _ func()) { _ = p.conn.CloseNow() },
	} {
		t.Run(name, func(t *testing.T) {
			f, cred := startServer(t)
			h := supervise(t, cred)
			p := f.accept()
			p.serveConfig()
			h.waitFor(Ready)
			s := h.sup
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			go func() { done <- s.Stream(ctx, "git.runStackedAction", nil, func(json.RawMessage) {}) }()
			req := p.request("git.runStackedAction")
			end(p, req.ID, cancel)
			select {
			case err := <-done:
				if err == nil {
					t.Fatal("the stream ended as if it had worked")
				}
			case <-time.After(guard):
				t.Fatal("the stream did not end")
			}
		})
	}
}
