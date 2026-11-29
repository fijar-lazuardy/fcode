package rpc

import (
	"bytes"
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
	"unicode/utf8"

	"github.com/coder/websocket"
)

// guard bounds every wait so a broken client fails the test instead of hanging it.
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

func (p *peer) next() clientMsg {
	p.t.Helper()
	select {
	case m := <-p.in:
		return m
	case <-time.After(guard):
		p.t.Fatal("timed out waiting for a client message")
		return clientMsg{}
	}
}

func (p *peer) nextTag(tag string) clientMsg {
	p.t.Helper()
	m := p.next()
	if m.Tag != tag {
		p.t.Fatalf("got client %s, want %s", m.Tag, tag)
	}
	return m
}

// serve starts a fake fcode /ws endpoint and dials it.
func serve(t *testing.T, clock Clock) (*Client, *peer) {
	t.Helper()
	peers := make(chan *peer, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if q := r.URL.Query(); q.Get("orchestrationProtocol") != ProtocolVersion || q.Get("frameParts") != "1" || q.Get("wsTicket") != "t" {
			t.Errorf("dial query = %s", r.URL.RawQuery)
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		conn.SetReadLimit(-1)
		p := &peer{t: t, conn: conn, in: make(chan clientMsg, 64)}
		peers <- p
		for {
			_, data, err := conn.Read(context.Background())
			if err != nil {
				return
			}
			var m clientMsg
			if err := json.Unmarshal(data, &m); err != nil {
				t.Errorf("client sent undecodable frame %q", data)
				return
			}
			p.in <- m
		}
	}))
	t.Cleanup(srv.Close)

	c, err := Dial(context.Background(), "ws"+strings.TrimPrefix(srv.URL, "http")+"/ws?wsTicket=t", Options{Clock: clock})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	select {
	case p := <-peers:
		return c, p
	case <-time.After(guard):
		t.Fatal("server never accepted")
		return nil, nil
	}
}

func receive(t *testing.T, s *Stream) json.RawMessage {
	t.Helper()
	select {
	case v, ok := <-s.C:
		if !ok {
			t.Fatalf("stream closed early: %v", s.Err())
		}
		return v
	case <-time.After(guard):
		t.Fatal("timed out waiting for a stream value")
		return nil
	}
}

type callOutcome struct {
	value json.RawMessage
	err   error
}

func callAsync(c *Client, tag string) <-chan callOutcome {
	out := make(chan callOutcome, 1)
	go func() {
		v, err := c.Call(context.Background(), tag, nil)
		out <- callOutcome{v, err}
	}()
	return out
}

func await(t *testing.T, ch <-chan callOutcome) callOutcome {
	t.Helper()
	select {
	case o := <-ch:
		return o
	case <-time.After(guard):
		t.Fatal("timed out waiting for a call")
		return callOutcome{}
	}
}

func chunk(id json.RawMessage, value string) string {
	return fmt.Sprintf(`{"_tag":"Chunk","requestId":%s,"values":[%s]}`, id, value)
}

func success(id json.RawMessage, value string) string {
	return fmt.Sprintf(`{"_tag":"Exit","requestId":%s,"exit":{"_tag":"Success","value":%s}}`, id, value)
}

// The server holds a stream until its chunks are acked, so the client must ack
// only what the consumer actually took. Acking on receipt would let a slow UI
// buffer without bound.
func TestStreamAcksOnlyDeliveredChunks(t *testing.T) {
	c, p := serve(t, nil)

	s, err := c.Stream(context.Background(), "orchestration.subscribeShell", nil)
	if err != nil {
		t.Fatal(err)
	}
	stream := p.nextTag("Request")
	fence := callAsync(c, "fence")
	fenceReq := p.nextTag("Request")

	// Eight chunks then the fence's Exit in one frame: once the fence returns,
	// the read loop has handled every chunk.
	frame := make([]string, 0, 9)
	for i := range 8 {
		frame = append(frame, chunk(stream.ID, fmt.Sprintf(`{"n":%d}`, i)))
	}
	frame = append(frame, success(fenceReq.ID, "null"))
	p.send("[" + strings.Join(frame, ",") + "]")
	if o := await(t, fence); o.err != nil {
		t.Fatal(o.err)
	}

	callAsync(c, "probe")
	if m := p.next(); m.Tag != "Request" {
		t.Fatalf("client sent %s before the consumer read anything", m.Tag)
	}

	for i := range 3 {
		if got := string(receive(t, s)); got != fmt.Sprintf(`{"n":%d}`, i) {
			t.Fatalf("value %d = %s", i, got)
		}
		if ack := p.nextTag("Ack"); !bytes.Equal(ack.RequestID, stream.ID) {
			t.Fatalf("ack for %s, want %s", ack.RequestID, stream.ID)
		}
	}

	for range 5 {
		receive(t, s)
		p.nextTag("Ack")
	}
	p.send(success(stream.ID, "null"))
	if _, ok := <-s.C; ok {
		t.Fatal("stream delivered a value after its Exit")
	}
	if s.Err() != nil {
		t.Fatalf("clean exit reported %v", s.Err())
	}
}

// splitFrame ports splitSocketFrame from packages/shared/src/socketFrameParts.ts:
// parts never split a character, and every part but the last carries the prefix.
func splitFrame(frame string, partBytes int) []string {
	var parts []string
	start, size := 0, 1
	for i, r := range frame {
		n := utf8.RuneLen(r)
		if size+n > partBytes {
			parts = append(parts, "\x1e"+frame[start:i])
			start, size = i, 1
		}
		size += n
	}
	return append(parts, frame[start:])
}

func TestSplitFramesReassembleByteForByte(t *testing.T) {
	c, p := serve(t, nil)

	s, err := c.Stream(context.Background(), "orchestration.subscribeThread", map[string]string{"threadId": "t1"})
	if err != nil {
		t.Fatal(err)
	}
	req := p.nextTag("Request")

	value := `{"type":"snapshot","text":"` + strings.Repeat("plain é 漢字 🎉 ", 4000) + `"}`
	parts := splitFrame(chunk(req.ID, value), 1024)
	if len(parts) < 10 {
		t.Fatalf("only %d parts; the test is not splitting", len(parts))
	}
	for _, part := range parts {
		p.send(part)
	}

	if got := receive(t, s); !bytes.Equal(got, []byte(value)) {
		t.Fatalf("reassembled value differs: got %d bytes, want %d", len(got), len(value))
	}
	p.nextTag("Ack")
}

type fakeClock struct {
	mu      sync.Mutex
	now     time.Time
	tickers []*fakeTicker
}

type fakeTicker struct {
	every time.Duration
	next  time.Time
	c     chan time.Time
}

func (f *fakeClock) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

func (f *fakeClock) NewTicker(d time.Duration) (<-chan time.Time, func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t := &fakeTicker{every: d, next: f.now.Add(d), c: make(chan time.Time, 1)}
	f.tickers = append(f.tickers, t)
	return t.c, func() {}
}

func (f *fakeClock) Advance(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = f.now.Add(d)
	for _, t := range f.tickers {
		for !t.next.After(f.now) {
			select {
			case t.c <- t.next:
			default:
			}
			t.next = t.next.Add(t.every)
		}
	}
}

func TestWatchdogDropsSocketAfter15sOfSilence(t *testing.T) {
	clock := &fakeClock{now: time.Unix(0, 0)}
	c, p := serve(t, clock)

	// The server never answers pings. Each ping observed proves the client was
	// still alive at that tick.
	clock.Advance(PingInterval)
	p.nextTag("Ping") // t=5s
	clock.Advance(PingInterval)
	p.nextTag("Ping") // t=10s

	// Any frame counts as liveness: answering a call at t=10s restarts the 15s window.
	call := callAsync(c, "serverConfig")
	p.send(success(p.nextTag("Request").ID, "{}"))
	if o := await(t, call); o.err != nil {
		t.Fatal(o.err)
	}

	clock.Advance(PingInterval)
	p.nextTag("Ping") // t=15s: 5s since the last frame
	clock.Advance(PingInterval)
	p.nextTag("Ping") // t=20s: 10s

	pending := callAsync(c, "pending")
	p.nextTag("Request")
	clock.Advance(PingInterval) // t=25s: 15s
	select {
	case <-c.Done():
	case <-time.After(guard):
		t.Fatal("watchdog did not fire 15s after the last frame")
	}
	if !errors.Is(c.Err(), ErrPingTimeout) {
		t.Fatalf("client error = %v, want ErrPingTimeout", c.Err())
	}
	if o := await(t, pending); !errors.Is(o.err, ErrClosed) || !errors.Is(o.err, ErrPingTimeout) {
		t.Fatalf("in-flight call error = %v, want ErrClosed wrapping ErrPingTimeout", o.err)
	}
}

func TestCallDecodesFailureCause(t *testing.T) {
	c, p := serve(t, nil)

	call := callAsync(c, "projects.mutate")
	req := p.nextTag("Request")
	if string(req.Payload) != "{}" {
		t.Fatalf("nil payload encoded as %s, want {}", req.Payload)
	}
	p.send(fmt.Sprintf(`{"_tag":"Exit","requestId":%s,"exit":{"_tag":"Failure","cause":[{"_tag":"Fail","error":{"_tag":"ProjectPathTaken","message":"already a project"}}]}}`, req.ID))

	var fail *FailError
	if o := await(t, call); !errors.As(o.err, &fail) || fail.Tag != "ProjectPathTaken" || fail.Message != "already a project" {
		t.Fatalf("error = %#v, want FailError ProjectPathTaken", o.err)
	}
}

func TestCancelledStreamInterruptsAndStopsAcking(t *testing.T) {
	c, p := serve(t, nil)

	ctx, cancel := context.WithCancel(context.Background())
	s, err := c.Stream(ctx, "orchestration.subscribeThread", nil)
	if err != nil {
		t.Fatal(err)
	}
	req := p.nextTag("Request")
	cancel()

	if m := p.nextTag("Interrupt"); !bytes.Equal(m.RequestID, req.ID) {
		t.Fatalf("interrupted %s, want %s", m.RequestID, req.ID)
	}
	if _, ok := <-s.C; ok {
		t.Fatal("cancelled stream delivered a value")
	}
	if !errors.Is(s.Err(), context.Canceled) {
		t.Fatalf("stream error = %v, want context.Canceled", s.Err())
	}

	// A late chunk for the dead stream is dropped, not acked: after the read
	// loop handles it, the next client message is the probe request.
	fence := callAsync(c, "fence")
	fenceReq := p.nextTag("Request")
	p.send("[" + chunk(req.ID, "{}") + "," + success(fenceReq.ID, "null") + "]")
	await(t, fence)
	callAsync(c, "probe")
	p.nextTag("Request")
}

func TestDialReportsVersionMismatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUpgradeRequired)
		fmt.Fprint(w, `{"code":"orchestration_protocol_incompatible","message":"Update this client to one that supports orchestration protocol 3."}`)
	}))
	defer srv.Close()

	_, err := Dial(context.Background(), srv.URL+"/ws?wsTicket=t", Options{})
	if !errors.Is(err, ErrVersionMismatch) || !strings.Contains(err.Error(), "protocol 3") {
		t.Fatalf("dial error = %v, want ErrVersionMismatch with the server's message", err)
	}
}
