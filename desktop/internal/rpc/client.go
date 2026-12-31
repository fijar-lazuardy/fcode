// Package rpc speaks Effect RPC's JSON websocket protocol to an fcode server.
package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

const (
	ProtocolVersion = "2"
	PingInterval    = 5 * time.Second
	PingTimeout     = 15 * time.Second
	writeTimeout    = 10 * time.Second
	// Frame parts are at most 48 KiB; whole unsplit frames come from servers without frameParts.
	readLimit = 64 << 20
	// Every frame part but the last starts with a record separator (packages/shared/src/socketFrameParts.ts).
	partPrefix = 0x1e
)

type Options struct {
	Clock Clock
}

// Client is one websocket connection. It never reconnects; once Done closes,
// dial a new one.
type Client struct {
	conn   *websocket.Conn
	clock  Clock
	ticks  <-chan time.Time
	nextID atomic.Uint64

	mu      sync.Mutex
	entries map[string]entry

	liveMu   sync.Mutex
	lastSeen time.Time
	awaiting bool

	done      chan struct{}
	closeOnce sync.Once
	err       error
}

type entry interface {
	chunk(values []json.RawMessage)
	exit(value json.RawMessage, err error)
}

// Dial opens the RPC socket. wsURL is the server's /ws URL with its wsTicket;
// Dial adds the protocol and frame-part query parameters.
func Dial(ctx context.Context, wsURL string, opts Options) (*Client, error) {
	u, err := url.Parse(wsURL)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("orchestrationProtocol", ProtocolVersion)
	q.Set("frameParts", "1")
	u.RawQuery = q.Encode()

	conn, resp, err := websocket.Dial(ctx, u.String(), nil)
	if err != nil {
		return nil, dialError(resp, err)
	}
	conn.SetReadLimit(readLimit)

	clock := opts.Clock
	if clock == nil {
		clock = realClock{}
	}
	ticks, stopTicks := clock.NewTicker(PingInterval)
	c := &Client{
		conn:     conn,
		clock:    clock,
		ticks:    ticks,
		entries:  map[string]entry{},
		lastSeen: clock.Now(),
		done:     make(chan struct{}),
	}
	go c.readLoop()
	go func() {
		defer stopTicks()
		c.watch()
	}()
	return c, nil
}

func dialError(resp *http.Response, err error) error {
	if resp == nil {
		return err
	}
	switch resp.StatusCode {
	case http.StatusUpgradeRequired:
		var body struct {
			Message string `json:"message"`
		}
		if resp.Body != nil {
			_ = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&body)
		}
		return fmt.Errorf("%w: %s", ErrVersionMismatch, body.Message)
	case http.StatusUnauthorized, http.StatusForbidden:
		return ErrUnauthorized
	}
	return err
}

// Done closes when the connection is lost or closed; Err then says why.
func (c *Client) Done() <-chan struct{} { return c.done }

func (c *Client) Err() error {
	<-c.done
	return c.err
}

func (c *Client) Close() error {
	c.closeWith(ErrClosed)
	return c.conn.Close(websocket.StatusNormalClosure, "")
}

// Call sends a request with a single response and waits for its Exit.
func (c *Client) Call(ctx context.Context, tag string, payload any) (json.RawMessage, error) {
	call := &pendingCall{result: make(chan callResult, 1)}
	id, err := c.request(ctx, tag, payload, call)
	if err != nil {
		return nil, err
	}
	select {
	case r := <-call.result:
		return r.value, r.err
	case <-ctx.Done():
		c.interrupt(id)
		return nil, ctx.Err()
	}
}

// Stream sends a streaming request. Each chunk is acked only after all its
// values were received from C, which is what paces the server.
func (c *Client) Stream(ctx context.Context, tag string, payload any) (*Stream, error) {
	out := make(chan json.RawMessage)
	s := &Stream{
		C:      out,
		client: c,
		wake:   make(chan struct{}, 1),
		stop:   make(chan struct{}),
	}
	id, err := c.request(ctx, tag, payload, s)
	if err != nil {
		return nil, err
	}
	s.id = id
	stopAfter := context.AfterFunc(ctx, func() { s.cancel(ctx.Err()) })
	go func() {
		defer stopAfter()
		s.run(out)
	}()
	return s, nil
}

func (c *Client) request(ctx context.Context, tag string, payload any, e entry) (uint64, error) {
	if payload == nil {
		payload = struct{}{}
	}
	id := c.nextID.Add(1)
	msg, err := json.Marshal(requestMsg{Tag: "Request", ID: id, RPC: tag, Payload: payload, Headers: [][2]string{}})
	if err != nil {
		return 0, err
	}
	key := idKey(id)
	c.mu.Lock()
	if c.entries == nil {
		c.mu.Unlock()
		return 0, c.lostErr()
	}
	c.entries[key] = e
	c.mu.Unlock()
	if err := c.writeRaw(ctx, msg); err != nil {
		c.take(key)
		return 0, err
	}
	return id, nil
}

// interrupt tells the server to stop a request we no longer want.
func (c *Client) interrupt(id uint64) {
	if c.take(idKey(id)) != nil {
		_ = c.write(controlMsg{Tag: "Interrupt", RequestID: &id})
	}
}

func (c *Client) ack(id uint64) { _ = c.write(controlMsg{Tag: "Ack", RequestID: &id}) }

func (c *Client) take(key string) entry {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.entries[key]
	delete(c.entries, key)
	return e
}

func (c *Client) lookup(key string) entry {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.entries[key]
}

func (c *Client) write(v any) error {
	msg, err := json.Marshal(v)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
	defer cancel()
	return c.writeRaw(ctx, msg)
}

func (c *Client) writeRaw(ctx context.Context, msg []byte) error {
	select {
	case <-c.done:
		return c.lostErr()
	default:
	}
	return c.conn.Write(ctx, websocket.MessageText, msg)
}

func (c *Client) readLoop() {
	var pending []byte
	for {
		typ, data, err := c.conn.Read(context.Background())
		if err != nil {
			c.fail(err)
			return
		}
		c.sawFrame()
		if typ != websocket.MessageText {
			continue
		}
		if len(data) > 0 && data[0] == partPrefix {
			pending = append(pending, data[1:]...)
			continue
		}
		if pending != nil {
			data = append(pending, data...)
			pending = nil
		}
		if err := c.dispatch(data); err != nil {
			c.fail(err)
			return
		}
	}
}

func (c *Client) dispatch(data []byte) error {
	msgs, err := decodeFrame(data)
	if err != nil {
		return fmt.Errorf("rpc: undecodable frame: %w", err)
	}
	for _, m := range msgs {
		switch m.Tag {
		case "Chunk":
			if e := c.lookup(requestKey(m.RequestID)); e != nil && len(m.Values) > 0 {
				e.chunk(m.Values)
			}
		case "Exit":
			if e := c.take(requestKey(m.RequestID)); e != nil {
				e.exit(m.Exit.result())
			}
		case "Defect":
			return &DefectError{Raw: m.Defect}
		case "ClientProtocolError":
			return fmt.Errorf("rpc: protocol error: %s", m.Error)
		}
	}
	return nil
}

func (c *Client) sawFrame() {
	c.liveMu.Lock()
	c.lastSeen = c.clock.Now()
	c.awaiting = false
	c.liveMu.Unlock()
}

// watch pings every interval. A late tick (say, after laptop sleep) still pings
// once before it may declare the server silent.
func (c *Client) watch() {
	for {
		select {
		case <-c.done:
			return
		case <-c.ticks:
			c.liveMu.Lock()
			silent := c.awaiting && c.clock.Now().Sub(c.lastSeen) >= PingTimeout
			c.awaiting = true
			c.liveMu.Unlock()
			if silent {
				c.fail(ErrPingTimeout)
				return
			}
			_ = c.write(controlMsg{Tag: "Ping"})
		}
	}
}

func (c *Client) fail(err error) {
	c.closeWith(err)
	_ = c.conn.CloseNow()
}

func (c *Client) closeWith(err error) {
	c.closeOnce.Do(func() {
		c.mu.Lock()
		c.err = err
		entries := c.entries
		c.entries = nil
		c.mu.Unlock()
		close(c.done)
		lost := c.lostErr()
		for _, e := range entries {
			e.exit(nil, lost)
		}
	})
}

func (c *Client) lostErr() error {
	if errors.Is(c.err, ErrClosed) {
		return c.err
	}
	return fmt.Errorf("%w: %w", ErrClosed, c.err)
}

type callResult struct {
	value json.RawMessage
	err   error
}

type pendingCall struct{ result chan callResult }

func (p *pendingCall) chunk([]json.RawMessage) {}

func (p *pendingCall) exit(value json.RawMessage, err error) {
	p.result <- callResult{value, err}
}

// Stream delivers a streaming response's values in order on C. C closes when
// the stream ends; Err is valid after that. Call Cancel to stop early.
type Stream struct {
	C <-chan json.RawMessage

	client *Client
	id     uint64

	mu    sync.Mutex
	queue []streamItem
	wake  chan struct{}

	stop     chan struct{}
	stopOnce sync.Once
	stopErr  error

	err error
}

type streamItem struct {
	values []json.RawMessage
	final  bool
	err    error
}

func (s *Stream) Err() error { return s.err }

func (s *Stream) Cancel() { s.cancel(context.Canceled) }

func (s *Stream) cancel(err error) {
	s.stopOnce.Do(func() {
		s.stopErr = err
		close(s.stop)
		s.client.interrupt(s.id)
	})
}

func (s *Stream) chunk(values []json.RawMessage) { s.push(streamItem{values: values}) }

func (s *Stream) exit(_ json.RawMessage, err error) { s.push(streamItem{final: true, err: err}) }

// push never blocks the read loop; the server's ack window bounds the queue.
func (s *Stream) push(item streamItem) {
	s.mu.Lock()
	s.queue = append(s.queue, item)
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// pop takes the oldest item, leaving no reference to it in the queue: its values
// are whole snapshots, which the backing array would otherwise keep.
func (s *Stream) pop() (streamItem, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.queue) == 0 {
		return streamItem{}, false
	}
	item := s.queue[0]
	s.queue[0] = streamItem{}
	if s.queue = s.queue[1:]; len(s.queue) == 0 {
		s.queue = nil
	}
	return item, true
}

func (s *Stream) run(out chan<- json.RawMessage) {
	defer func() {
		s.mu.Lock()
		s.queue = nil
		s.mu.Unlock()
		close(out)
	}()
	for {
		item, ok := s.pop()
		if !ok {
			select {
			case <-s.wake:
				continue
			case <-s.stop:
				s.err = s.stopErr
				return
			}
		}
		for _, v := range item.values {
			select {
			case out <- v:
			case <-s.stop:
				s.err = s.stopErr
				return
			}
		}
		if item.final {
			s.err = item.err
			return
		}
		s.client.ack(s.id)
	}
}
