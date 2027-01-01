// Package session owns one environment's connection: it reconnects, gates
// readiness on the server config, and re-opens durable subscriptions.
// Rules ported from docs/internals/09_connection-runtime.md.
package session

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	mrand "math/rand/v2"
	"net/http"
	"sync"
	"time"

	"github.com/fijar-lazuardy/lokal/desktop/internal/auth"
	"github.com/fijar-lazuardy/lokal/desktop/internal/rpc"
)

// Matches packages/client-runtime/src/connection/supervisor.ts.
const (
	retryBase          = time.Second
	retryMax           = 5 * time.Minute
	stableAfter        = 30 * time.Second
	establishTimeout   = 15 * time.Second
	synchronizeTimeout = 75 * time.Second
	serverConfigRPC    = "subscribeServerConfig"
	dispatchCommandRPC = "orchestration.dispatchCommand"
)

var ErrNotConnected = errors.New("not connected to the server")

type Kind int

const (
	Connecting Kind = iota
	Ready
	Offline         // waiting to retry a transient failure
	AuthRequired    // session revoked or expired: pair again
	VersionMismatch // client and server speak different protocols
	Stopped
)

func (k Kind) String() string {
	return [...]string{"connecting", "ready", "offline", "auth-required", "version-mismatch", "stopped"}[k]
}

type State struct {
	Kind    Kind
	Err     error
	RetryAt time.Time // set while Offline
}

// DialFunc makes one connection attempt. It must mint a fresh ticket each time.
type DialFunc func(ctx context.Context) (*rpc.Client, error)

// Dialer mints a single-use websocket ticket and dials with it.
func Dialer(hc *http.Client, cred auth.Credential) DialFunc {
	return func(ctx context.Context) (*rpc.Client, error) {
		url, err := auth.SocketURL(ctx, hc, cred)
		if err != nil {
			return nil, err
		}
		return rpc.Dial(ctx, url, rpc.Options{})
	}
}

type Options struct {
	Dial DialFunc
	// Callbacks run on the supervisor's goroutine and must not block.
	OnState  func(State)
	OnConfig func(json.RawMessage)
	Clock    Clock
	Rand     func() float64
}

type Supervisor struct {
	opts   Options
	ctx    context.Context
	cancel context.CancelFunc
	wake   chan struct{}
	done   chan struct{}

	mu         sync.Mutex
	state      State
	conn       *rpc.Client // non-nil only while Ready
	sessionCtx context.Context
	subs       map[*Subscription]struct{}
}

// New starts supervising immediately. Call Stop to end it.
func New(opts Options) *Supervisor {
	if opts.Clock == nil {
		opts.Clock = realClock{}
	}
	if opts.Rand == nil {
		opts.Rand = mrand.Float64
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Supervisor{
		opts:   opts,
		ctx:    ctx,
		cancel: cancel,
		wake:   make(chan struct{}, 1),
		done:   make(chan struct{}),
		subs:   map[*Subscription]struct{}{},
	}
	go s.run()
	return s
}

func (s *Supervisor) Stop() {
	s.cancel()
	<-s.done
}

func (s *Supervisor) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

// Retry skips a pending backoff, or leaves a parked auth or version state for one more attempt.
func (s *Supervisor) Retry() {
	switch s.State().Kind {
	case Offline, AuthRequired, VersionMismatch:
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
}

// Call sends a single request on the live session. It is never queued or
// replayed: offline it fails at once, and a drop mid-flight returns the error.
func (s *Supervisor) Call(ctx context.Context, tag string, payload any) (json.RawMessage, error) {
	s.mu.Lock()
	conn := s.conn
	s.mu.Unlock()
	if conn == nil {
		return nil, ErrNotConnected
	}
	return conn.Call(ctx, tag, payload)
}

// Stream sends a request whose response is a stream, as Call cannot: it hands
// each value to onValue and returns once the stream ends. Like Call, it is
// never replayed.
func (s *Supervisor) Stream(ctx context.Context, tag string, payload any, onValue func(json.RawMessage)) error {
	s.mu.Lock()
	conn := s.conn
	s.mu.Unlock()
	if conn == nil {
		return ErrNotConnected
	}
	stream, err := conn.Stream(ctx, tag, payload)
	if err != nil {
		return err
	}
	for v := range stream.C {
		onValue(v)
	}
	return stream.Err()
}

// Dispatch sends an orchestration command, adding a fresh commandId unless the
// caller set one (message.dispatch reuses it as the messageId).
func (s *Supervisor) Dispatch(ctx context.Context, command map[string]any) (json.RawMessage, error) {
	cmd := make(map[string]any, len(command)+1)
	for k, v := range command {
		cmd[k] = v
	}
	if _, ok := cmd["commandId"]; !ok {
		cmd["commandId"] = NewID()
	}
	return s.Call(ctx, dispatchCommandRPC, cmd)
}

// Subscribe opens tag on every ready session. payload runs before each open, so
// the owner can resume from its cursor with afterSequence. onValue runs in order,
// one value at a time, and never overlaps across sessions; when it returns an
// error the stream reopens with a fresh payload.
func (s *Supervisor) Subscribe(tag string, payload func() any, onValue func(json.RawMessage) error) *Subscription {
	sub := &Subscription{s: s, tag: tag, payload: payload, onValue: onValue}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.subs[sub] = struct{}{}
	if s.conn != nil {
		sub.attach(s.sessionCtx, s.conn)
	}
	return sub
}

func (s *Supervisor) setState(st State) {
	s.mu.Lock()
	s.state = st
	s.mu.Unlock()
	if s.opts.OnState != nil {
		s.opts.OnState(st)
	}
}

func (s *Supervisor) run() {
	defer close(s.done)
	failures := 0
	for {
		s.setState(State{Kind: Connecting})
		sessionCtx, endSession := context.WithCancel(s.ctx)
		conn, err := s.session(sessionCtx, &failures)
		endSession()
		if conn != nil {
			_ = conn.Close()
		}
		if s.ctx.Err() != nil {
			s.setState(State{Kind: Stopped})
			return
		}

		var parked Kind
		switch {
		case errors.Is(err, rpc.ErrUnauthorized):
			parked = AuthRequired
		case errors.Is(err, rpc.ErrVersionMismatch):
			parked = VersionMismatch
		}
		if parked != Connecting {
			// No retry loop: only the user (Retry, or pairing again) can fix these.
			failures = 0
			s.setState(State{Kind: parked, Err: err})
			if !s.waitForWake(nil) {
				return
			}
			continue
		}

		delay := retryDelay(failures, s.opts.Rand())
		failures++
		timer := s.opts.Clock.After(delay)
		s.setState(State{Kind: Offline, Err: err, RetryAt: s.opts.Clock.Now().Add(delay)})
		if !s.waitForWake(timer) {
			return
		}
	}
}

func (s *Supervisor) waitForWake(timer <-chan time.Time) bool {
	select {
	case <-timer:
	case <-s.wake:
	case <-s.ctx.Done():
		s.setState(State{Kind: Stopped})
		return false
	}
	return true
}

// session runs one connection from dial to drop and returns why it ended.
func (s *Supervisor) session(ctx context.Context, failures *int) (*rpc.Client, error) {
	dialCtx, cancel := context.WithTimeout(ctx, establishTimeout)
	conn, err := s.opts.Dial(dialCtx)
	cancel()
	if err != nil {
		return nil, err
	}
	config, err := conn.Stream(ctx, serverConfigRPC, nil)
	if err != nil {
		return conn, err
	}
	if err := s.awaitSnapshot(conn, config); err != nil {
		return conn, err
	}

	connectedAt := s.opts.Clock.Now()
	s.mu.Lock()
	s.conn = conn
	s.sessionCtx = ctx
	s.state = State{Kind: Ready}
	for sub := range s.subs {
		sub.attach(ctx, conn)
	}
	s.mu.Unlock()
	if s.opts.OnState != nil {
		s.opts.OnState(State{Kind: Ready})
	}

	go func() {
		for v := range config.C {
			s.deliverConfig(v)
		}
		// Without config updates the session is not usable; replace it.
		_ = conn.Close()
	}()
	select {
	case <-conn.Done():
	case <-ctx.Done():
	}
	s.mu.Lock()
	s.conn = nil
	s.mu.Unlock()
	if s.opts.Clock.Now().Sub(connectedAt) >= stableAfter {
		*failures = 0
	}
	if ctx.Err() != nil {
		return conn, ctx.Err()
	}
	return conn, conn.Err()
}

// awaitSnapshot holds the session at Connecting until the first config snapshot.
func (s *Supervisor) awaitSnapshot(conn *rpc.Client, config *rpc.Stream) error {
	timer := time.NewTimer(synchronizeTimeout)
	defer timer.Stop()
	select {
	case v, ok := <-config.C:
		if !ok {
			return fmt.Errorf("server config: %w", config.Err())
		}
		var first struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(v, &first); err != nil || first.Type != "snapshot" {
			return fmt.Errorf("server config began with %.80s, not a snapshot", v)
		}
		s.deliverConfig(v)
		return nil
	case <-conn.Done():
		return conn.Err()
	case <-timer.C:
		return errors.New("server config snapshot timed out")
	}
}

func (s *Supervisor) deliverConfig(v json.RawMessage) {
	if s.opts.OnConfig != nil {
		s.opts.OnConfig(v)
	}
}

// retryDelay is jittered, capped exponential backoff: [ceiling/2, ceiling].
func retryDelay(failures int, random float64) time.Duration {
	ceiling := retryMax
	if failures < 16 {
		ceiling = min(retryMax, retryBase<<(failures+1))
	}
	return ceiling/2 + time.Duration(float64(ceiling/2)*random)
}

// NewID returns a random UUID v4 for command, message and project ids.
func NewID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
