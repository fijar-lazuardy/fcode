package session

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/fijar-lazuardy/fcode/desktop/internal/rpc"
)

// Subscription is a durable stream that follows the supervisor across sessions.
type Subscription struct {
	s       *Supervisor
	tag     string
	payload func() any
	onValue func(json.RawMessage) error

	mu        sync.Mutex
	detach    context.CancelFunc // ends this session's attachment
	endStream context.CancelFunc // ends the current stream only
	restart   bool
	prevDone  chan struct{}
	closed    bool
}

// Restart re-opens the stream with a fresh payload on the same session. Use it
// after resetting the cursor, e.g. when the server answers snapshot-required.
func (sub *Subscription) Restart() {
	sub.mu.Lock()
	defer sub.mu.Unlock()
	if sub.endStream != nil {
		sub.restart = true
		sub.endStream()
	}
}

func (sub *Subscription) Close() {
	sub.s.mu.Lock()
	delete(sub.s.subs, sub)
	sub.s.mu.Unlock()
	sub.mu.Lock()
	defer sub.mu.Unlock()
	sub.closed = true
	if sub.detach != nil {
		sub.detach()
	}
}

// attach starts this session's stream once the previous session's run has
// finished, so onValue never overlaps or reorders across sessions.
func (sub *Subscription) attach(sessionCtx context.Context, conn *rpc.Client) {
	sub.mu.Lock()
	defer sub.mu.Unlock()
	if sub.closed {
		return
	}
	ctx, detach := context.WithCancel(sessionCtx)
	sub.detach = detach
	prev := sub.prevDone
	done := make(chan struct{})
	sub.prevDone = done
	go func() {
		defer close(done)
		if prev != nil {
			<-prev
		}
		sub.run(ctx, conn)
	}()
}

func (sub *Subscription) run(ctx context.Context, conn *rpc.Client) {
	failures := 0
	for ctx.Err() == nil {
		streamCtx, endStream := context.WithCancel(ctx)
		sub.mu.Lock()
		sub.endStream = endStream
		sub.restart = false
		sub.mu.Unlock()

		stream, err := conn.Stream(streamCtx, sub.tag, sub.payload())
		if err == nil {
			for v := range stream.C {
				failures = 0
				if sub.onValue(v) != nil {
					// The owner could not apply it and reset its cursor: reopen fresh.
					sub.mu.Lock()
					sub.restart = true
					sub.mu.Unlock()
					break
				}
			}
		}
		endStream()
		sub.mu.Lock()
		restart := sub.restart
		sub.mu.Unlock()
		if ctx.Err() != nil || restart {
			continue
		}
		// The stream ended while the session is up: that is a subscription
		// failure, not a reconnect. Retry it alone.
		delay := retryDelay(failures, sub.s.opts.Rand())
		failures++
		select {
		case <-sub.s.opts.Clock.After(delay):
		case <-ctx.Done():
		}
	}
}

type Clock interface {
	Now() time.Time
	After(d time.Duration) <-chan time.Time
}

type realClock struct{}

func (realClock) Now() time.Time                         { return time.Now() }
func (realClock) After(d time.Duration) <-chan time.Time { return time.After(d) }
