package state

import (
	"cmp"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
)

// UserMessage is what a queued run will send. A queued run has no turn item
// yet, so its text lives only here.
type UserMessage struct {
	ID          string            `json:"id"`
	Role        string            `json:"role"`
	Text        string            `json:"text"`
	Attachments []json.RawMessage `json:"attachments"`
	Context     struct {
		Guest *struct {
			Name string `json:"name"`
			Text string `json:"text"`
		} `json:"guest"`
		Records []json.RawMessage `json:"records"`
	} `json:"context"`
	DelegatedCompletion *struct{} `json:"delegatedCompletion"`
	Notification        *struct{} `json:"notification"`
}

// automatic messages wake the agent; the server refuses to edit or move them.
func (m UserMessage) automatic() bool { return m.DelegatedCompletion != nil || m.Notification != nil }

type ProviderSession struct {
	ID           string `json:"id"`
	Status       string `json:"status"`
	Capabilities struct {
		Sessions struct {
			RuntimeModeSwitch bool `json:"supportsRuntimeModeSwitchInSession"`
		} `json:"sessions"`
		Turns struct {
			ActiveSteering         bool `json:"supportsActiveSteering"`
			Interrupt              bool `json:"supportsInterrupt"`
			SteeringByInterruption bool `json:"supportsSteeringByInterruptRestart"`
		} `json:"turns"`
	} `json:"capabilities"`
}

func (s ProviderSession) canSteer() bool {
	t := s.Capabilities.Turns
	return t.ActiveSteering || (t.Interrupt && t.SteeringByInterruption)
}

type ProviderThread struct {
	ID                string          `json:"id"`
	AppThreadID       *string         `json:"appThreadId"`
	ProviderSessionID *string         `json:"providerSessionId"`
	Status            string          `json:"status"`
	FirstRunOrdinal   *int            `json:"firstRunOrdinal"`
	NativeThreadRef   json.RawMessage `json:"nativeThreadRef"`
}

// placeholder is a row the server reserves for a queued run; it never becomes
// the thread's active one.
func (p ProviderThread) placeholder() bool {
	return p.Status == "not_loaded" && p.FirstRunOrdinal == nil && p.ProviderSessionID == nil &&
		(len(p.NativeThreadRef) == 0 || string(p.NativeThreadRef) == "null")
}

type ProviderTurn struct {
	ID               string      `json:"id"`
	RunAttemptID     *string     `json:"runAttemptId"`
	Status           string      `json:"status"`
	ProviderThreadID string      `json:"providerThreadId"`
	TokenUsage       *TokenUsage `json:"tokenUsage"`
}

// QueuedMessage is a waiting run and the message it will send.
type QueuedMessage struct {
	Run     Run
	Message UserMessage
}

// Text is what to show: a guest's own words, not the attributed text the agent gets.
func (q QueuedMessage) Text() string {
	if g := q.Message.Context.Guest; g != nil {
		return g.Text
	}
	return q.Message.Text
}

func (t *Thread) message(id string) UserMessage {
	i := slices.IndexFunc(t.Messages, func(m UserMessage) bool { return m.ID == id })
	if i < 0 {
		return UserMessage{ID: id}
	}
	return t.Messages[i]
}

// QueuedMessages lists the user's queued messages in delivery order, as
// deriveThreadQueueWorkflowState does in packages/client-runtime. Automatic
// deliveries are left out: the server places them, not the user.
func (t *Thread) QueuedMessages() []QueuedMessage {
	var out []QueuedMessage
	for _, r := range t.Runs {
		if r.Status != "queued" {
			continue
		}
		if m := t.message(r.UserMessageID); !m.automatic() {
			out = append(out, QueuedMessage{Run: r, Message: m})
		}
	}
	position := func(r Run) int {
		if r.QueuePosition != nil {
			return *r.QueuePosition
		}
		return r.Ordinal
	}
	slices.SortStableFunc(out, func(a, b QueuedMessage) int {
		return cmp.Or(cmp.Compare(position(a.Run), position(b.Run)), cmp.Compare(a.Run.Ordinal, b.Run.Ordinal))
	})
	return out
}

// QueueHeld reports that something queued waits for the user to resume, which
// can be an automatic delivery QueuedMessages leaves out.
func (t *Thread) QueueHeld() bool {
	return slices.ContainsFunc(t.Runs, func(r Run) bool { return r.Status == "queued" && r.QueueHeld })
}

func (t *Thread) providerSession(active *Run) *ProviderSession {
	id := t.Info.ActiveProviderThreadID
	if active != nil && active.ProviderThreadID != nil {
		id = active.ProviderThreadID
	}
	i := slices.IndexFunc(t.ProviderThreads, func(p ProviderThread) bool { return id != nil && p.ID == *id })
	if i < 0 {
		i = slices.IndexFunc(t.ProviderThreads, func(p ProviderThread) bool {
			return p.AppThreadID != nil && *p.AppThreadID == t.ID && p.ProviderSessionID != nil
		})
	}
	if i >= 0 && t.ProviderThreads[i].ProviderSessionID != nil {
		sessionID := *t.ProviderThreads[i].ProviderSessionID
		for j := range t.ProviderSessions {
			if t.ProviderSessions[j].ID == sessionID {
				return &t.ProviderSessions[j]
			}
		}
		return nil
	}
	for j := len(t.ProviderSessions) - 1; j >= 0; j-- {
		if s := &t.ProviderSessions[j]; s.Status != "stopped" && s.Status != "error" {
			return s
		}
	}
	return nil
}

// isSlashCommand in packages/shared/src/composerTrigger.ts.
var slashCommand = regexp.MustCompile(`^/[\w:-]+(?:\s|$)`)

func (m UserMessage) isSlashCommand() bool {
	return len(m.Attachments) == 0 && slashCommand.MatchString(strings.TrimSpace(m.Text))
}

// CanSteer reports that the server would take q into the active run's turn.
// The rules are those of deriveThreadQueueWorkflowState and of
// dispatchQueuedMessagePromoteToSteer in Orchestrator.ts.
func (t *Thread) CanSteer(q QueuedMessage) bool {
	active := t.ActiveRun()
	if active == nil || q.Run.SteerWhenReadyRunID != nil {
		return false
	}
	// A compacting turn is skipped, not steered, so what follows does not apply.
	m := t.message(active.UserMessageID)
	if strings.EqualFold(strings.TrimSpace(m.Text), "/compact") && len(m.Attachments) == 0 {
		return true
	}
	// A command runs as its own turn: promoting one would only move it first.
	if q.Run.FreshContext || q.Run.OutputSchema != nil || q.Message.isSlashCommand() {
		return false
	}
	s := t.providerSession(active)
	switch active.Status {
	case "preparing", "starting": // the server parks the steer until the turn runs
		return s == nil || s.canSteer()
	case "running":
		return s != nil && s.canSteer() && active.ActiveAttemptID != nil &&
			slices.ContainsFunc(t.ProviderTurns, func(p ProviderTurn) bool {
				return p.Status == "running" && eq(p.RunAttemptID, active.ActiveAttemptID)
			})
	}
	return false
}

// applyQueueEvent keeps the records behind the queue; other event types are ignored.
func (t *Thread) applyQueueEvent(typ string, payload json.RawMessage) error {
	switch typ {
	case "message.updated":
		var m UserMessage
		if err := json.Unmarshal(payload, &m); err != nil {
			return err
		}
		if m.Role == "user" {
			t.Messages = upsert(t.Messages, m, func(o UserMessage) bool { return o.ID == m.ID })
		}
	case "provider-session.attached", "provider-session.updated":
		var s ProviderSession
		if err := json.Unmarshal(payload, &s); err != nil {
			return err
		}
		t.ProviderSessions = upsert(t.ProviderSessions, s, func(o ProviderSession) bool { return o.ID == s.ID })
	case "provider-session.detached":
		var d struct {
			ID string `json:"providerSessionId"`
		}
		if err := json.Unmarshal(payload, &d); err != nil {
			return err
		}
		t.ProviderSessions = slices.DeleteFunc(t.ProviderSessions, func(s ProviderSession) bool { return s.ID == d.ID })
	case "provider-thread.updated":
		var p ProviderThread
		if err := json.Unmarshal(payload, &p); err != nil {
			return err
		}
		if p.AppThreadID != nil && *p.AppThreadID == t.ID && !p.placeholder() {
			t.Info.ActiveProviderThreadID = &p.ID
		}
		t.ProviderThreads = upsert(t.ProviderThreads, p, func(o ProviderThread) bool { return o.ID == p.ID })
	case "provider-turn.updated":
		var p ProviderTurn
		if err := json.Unmarshal(payload, &p); err != nil {
			return err
		}
		t.ProviderTurns = upsert(t.ProviderTurns, p, func(o ProviderTurn) bool { return o.ID == p.ID })
	}
	return nil
}
