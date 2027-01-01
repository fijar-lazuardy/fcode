package app

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"sync"

	"github.com/fijar-lazuardy/lokal/desktop/internal/auth"
	"github.com/fijar-lazuardy/lokal/desktop/internal/session"
	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

// backend is what the UI needs from a session supervisor; tests fake it.
type backend interface {
	State() session.State
	Retry()
	Stop()
	Call(ctx context.Context, tag string, payload any) (json.RawMessage, error)
	Dispatch(ctx context.Context, command map[string]any) (json.RawMessage, error)
	Stream(ctx context.Context, tag string, payload any, onValue func(json.RawMessage)) error
	Subscribe(tag string, payload func() any, onValue func(json.RawMessage) error) subscription
}

type subscription interface {
	Restart()
	Close()
}

type supervisorBackend struct{ *session.Supervisor }

func (b supervisorBackend) Subscribe(tag string, payload func() any, onValue func(json.RawMessage) error) subscription {
	return b.Supervisor.Subscribe(tag, payload, onValue)
}

// maxCachedThreads and maxCachedThreadBytes bound the threads kept per server
// after you leave them, for fast back navigation.
const (
	maxCachedThreads     = 8
	maxCachedThreadBytes = 24 << 20
)

// Env is one paired server. Fields under mu are written by stream goroutines
// and read by the view; the view holds mu while it builds the env's part.
type Env struct {
	cred    auth.Credential
	backend backend
	redraw  func()
	onShell func(notes []notice) // after a change to notices or pending requests

	held     int // times the main thread holds mu; its own
	mu       sync.Mutex
	conn     session.State
	connects int // how often it was connected, as a short break may go unseen
	shell    state.Shell
	config   state.Config
	threads  map[string]*threadEntry
	opened   []string                // thread ids, least recently opened first
	asking   map[string]*threadEntry // threads below the open one with a request, see watchAsking
	access   accessState
	tasks    tasksState
	runs     runsState
	dev      devServers
	upkeep   upkeep
	pending  int // threads waiting on the user

	forwards []openForward // web pages open to this computer; main thread only

	saving map[string]bool // changes of the server's settings on their way, by setting; main thread only
}

type threadEntry struct {
	data *state.Thread
	sub  subscription
}

type backendFactory func(cred auth.Credential, opts session.Options) backend

func realBackend(hc *http.Client) backendFactory {
	return func(cred auth.Credential, opts session.Options) backend {
		opts.Dial = session.Dialer(hc, cred)
		return supervisorBackend{session.New(opts)}
	}
}

func startEnv(cred auth.Credential, makeBackend backendFactory, redraw func(), onShell func(*Env, []notice)) *Env {
	e := &Env{cred: cred, redraw: redraw, threads: map[string]*threadEntry{}, asking: map[string]*threadEntry{}, saving: map[string]bool{}}
	e.onShell = func(notes []notice) { onShell(e, notes) }
	e.backend = makeBackend(cred, session.Options{
		OnState: func(s session.State) {
			e.mu.Lock()
			e.conn = s
			if s.Kind == session.Ready {
				e.connects++
			}
			e.mu.Unlock()
			e.redraw()
		},
		OnConfig: func(v json.RawMessage) {
			e.mu.Lock()
			_ = e.config.Apply(v)
			e.mu.Unlock()
			e.redraw()
		},
	})
	e.backend.Subscribe(state.SubscribeShellRPC,
		func() any {
			e.mu.Lock()
			defer e.mu.Unlock()
			return e.shell.SubscribePayload()
		},
		func(v json.RawMessage) error {
			e.mu.Lock()
			// The first snapshot, and the one after a reset, only say how things are.
			err := e.shell.Apply(v)
			var notes []notice
			if err != nil {
				e.shell.Reset()
			} else {
				notes = shellDeltaNotices(e.shell.LastDelta, &e.shell)
			}
			pending := pendingCount(&e.shell)
			e.pending = pending
			e.mu.Unlock()
			e.redraw()
			// Every change, not only the notice-worthy ones: shellChanged
			// also closes an open thread the server dropped.
			e.onShell(notes)
			return err
		})
	return e
}

// lock is mu for the main thread, which may take it again while it holds it:
// a binding that runs as its element is made can be inside one that locks.
// Stream goroutines take mu itself.
func (e *Env) lock() {
	if e.held == 0 {
		e.mu.Lock()
	}
	e.held++
}

func (e *Env) unlock() {
	e.held--
	if e.held == 0 {
		e.mu.Unlock()
	}
}

func (e *Env) ID() string { return e.cred.EnvironmentID }

func (e *Env) Label() string {
	if e.cred.Label != "" {
		return e.cred.Label
	}
	return e.cred.HTTPBase
}

// summary is the shell's entry of a thread. Called with e locked.
func (e *Env) summary(threadID string) (state.ThreadSummary, bool) {
	return e.shell.Thread(threadID)
}

func (e *Env) stop() {
	e.lock()
	for _, t := range e.threads {
		if t.sub != nil {
			t.sub.Close()
		}
	}
	for _, t := range e.asking {
		t.sub.Close()
	}
	if e.access.sub != nil {
		e.access.sub.Close()
	}
	if e.tasks.sub != nil {
		e.tasks.sub.Close()
	}
	if e.dev.sub != nil {
		e.dev.sub.Close()
	}
	e.closeUpkeep()
	e.unlock()
	for _, f := range e.forwards {
		f.Close()
	}
	e.backend.Stop()
}

// openThread keeps one live subscription per thread the user is looking at,
// and the projections of the last few for when they come back.
func (e *Env) openThread(id string) {
	e.lock()
	defer e.unlock()
	entry := e.threads[id]
	if entry == nil {
		entry = &threadEntry{data: state.NewThread(id)}
		e.threads[id] = entry
	}
	e.touch(id)
	if entry.sub != nil {
		return
	}
	e.follow(entry)
}

// follow starts the live stream of a thread. Called with e locked.
func (e *Env) follow(entry *threadEntry) {
	entry.sub = e.backend.Subscribe(state.SubscribeThreadRPC,
		func() any {
			e.mu.Lock()
			defer e.mu.Unlock()
			return entry.data.SubscribePayload()
		},
		func(v json.RawMessage) error {
			e.mu.Lock()
			prevSnaps := entry.data.SnapshotCount
			err := entry.data.Apply(v)
			var evicted []subscription
			if err != nil {
				entry.data.Reset()
			} else if entry.data.SnapshotCount != prevSnaps && e.threads[entry.data.ID] == entry {
				evicted = e.trimThreads()
			}
			e.mu.Unlock()
			for _, sub := range evicted {
				sub.Close()
			}
			e.redraw()
			return err
		})
}

// closeThread ends the live stream but keeps the projection and its cursor cached.
func (e *Env) closeThread(id string) {
	e.lock()
	defer e.unlock()
	if entry := e.threads[id]; entry != nil && entry.sub != nil {
		entry.sub.Close()
		entry.sub = nil
	}
}

// touch makes id the latest thread and drops the oldest others while there are
// too many or they hold too much. Called with e locked.
func (e *Env) touch(id string) {
	for i, o := range e.opened {
		if o == id {
			e.opened = append(e.opened[:i], e.opened[i+1:]...)
			break
		}
	}
	e.opened = append(e.opened, id)
	for _, sub := range e.trimThreads() {
		sub.Close()
	}
}

// trimThreads drops the oldest non-open threads while count or approximate
// bytes exceed the cache limits, returning their subscriptions to close.
// Called with e.mu held.
func (e *Env) trimThreads() []subscription {
	size := func(id string) int64 {
		if entry := e.threads[id]; entry != nil {
			return entry.data.ApproxBytes()
		}
		return 0
	}
	var total int64
	for _, o := range e.opened {
		total += size(o)
	}
	var evicted []subscription
	// The latest, at the end, is the open one and stays whatever its size.
	for len(e.opened) > 1 && (len(e.opened) > maxCachedThreads || total > maxCachedThreadBytes) {
		old := e.opened[0]
		total -= size(old)
		e.opened = slices.Delete(e.opened, 0, 1)
		if entry := e.threads[old]; entry != nil {
			if entry.sub != nil {
				evicted = append(evicted, entry.sub)
			}
			delete(e.threads, old)
		}
	}
	return evicted
}
