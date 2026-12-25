package app

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/rpc"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

// agentRequest is a secret_request or link_request item. Unlike an approval it
// has no runtime request; the item is all there is, and it has its own RPC.
type agentRequest struct {
	Label        string        `json:"label"`
	Reason       string        `json:"reason"`
	URL          string        `json:"url"`
	Placeholder  string        `json:"placeholder"`
	Delivery     string        `json:"delivery"`
	Fields       []secretField `json:"fields"`
	SecretStatus string        `json:"secretStatus"`

	LinkStatus      string `json:"linkStatus"`
	EnvironmentID   string `json:"environmentId"`
	Hint            string `json:"hint"`
	RequestedAccess string `json:"requestedAccess"`
	LinkedLabel     string `json:"linkedLabel"`
	Failure         string `json:"failure"`
}

type secretField struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	Placeholder string `json:"placeholder"`
	Secret      *bool  `json:"secret"`
}

const (
	secretRequest = "secret_request"
	linkRequest   = "link_request"
)

// agentRequests lists the cards that still wait on the user, as waitsOnUser in
// apps/server/src/orchestration-v2/ProjectionStore.ts tells: a secret while its
// run lives, a link until the user writes again. Called with e locked.
func agentRequests(th *state.Thread) []pendingRequest {
	if th.AgentReqKnown && th.AgentReqCount == 0 {
		return nil
	}
	var out []pendingRequest
	for i, it := range th.TurnItems {
		if it.Type != secretRequest && it.Type != linkRequest {
			continue
		}
		req := parseAgentRequest(it)
		waits := req.LinkStatus == "pending" && !slices.ContainsFunc(th.TurnItems[i+1:], writtenByUser)
		if it.Type == secretRequest {
			waits = req.SecretStatus == "pending" && it.RunID != nil &&
				slices.ContainsFunc(th.Runs, func(r state.Run) bool { return r.ID == *it.RunID && r.Active() })
		}
		if waits {
			out = append(out, pendingRequest{threadID: th.ID, id: it.ID, kind: it.Type, agent: req})
		}
	}
	return out
}

func parseAgentRequest(it state.TurnItem) agentRequest {
	var req agentRequest
	_ = json.Unmarshal(it.Raw, &req)
	return req
}

func writtenByUser(it state.TurnItem) bool {
	return it.Type == "user_message" && rawString(it.Raw, "createdBy") == "user"
}

// agentRequestLabel is the timeline's line about a request, with how it ended.
func agentRequestLabel(it state.TurnItem) string {
	req := parseAgentRequest(it)
	label, status := "Asked for a secret: "+req.Label, req.SecretStatus
	if it.Type == linkRequest {
		label, status = "Asked to link "+linkName(req), req.LinkStatus
	}
	switch status {
	case "saved", "declined":
		label += " · " + status
	case "linked":
		label += " · " + strings.TrimSpace("linked "+req.LinkedLabel)
	case "cancelled":
		label += " · ended without an answer"
	case "failed":
		label += " · could not link: " + firstNonEmpty(firstLine(req.Failure), "the other server refused")
	}
	return label
}

func linkName(req agentRequest) string {
	if req.URL != "" {
		return linkOrigin(req.URL)
	}
	return firstNonEmpty(req.Label, "a machine")
}

// requestInput is a value typed into a card. It stays in memory only, until it
// is accepted or the user leaves the page.
func (a *App) requestInput(p pendingRequest, name, start string) *ui.Signal[string] {
	inputs := a.requestInputs[p.id]
	if inputs == nil {
		inputs = map[string]*ui.Signal[string]{}
		a.requestInputs[p.id] = inputs
	}
	if inputs[name] == nil {
		inputs[name] = ui.NewSignal(start)
	}
	return inputs[name]
}

func (a *App) forgetRequestInputs(id string) {
	for _, input := range a.requestInputs[id] {
		input.Set("")
	}
	delete(a.requestInputs, id)
}

// answerAgent answers a request through its own RPC.
func (a *App) answerAgent(e *Env, p pendingRequest, answer map[string]any) {
	if a.responding[p.id] {
		return
	}
	a.responding[p.id], a.sendErr = true, ""
	tag := "secrets.answerRequest"
	if p.kind == linkRequest {
		tag = "peerLinks.answerRequest"
	}
	payload := map[string]any{"threadId": p.threadID, "turnItemId": p.id, "answer": answer}
	later(a, func(ctx context.Context) (json.RawMessage, error) {
		return e.backend.Call(ctx, tag, payload)
	}, func(_ json.RawMessage, err error) {
		if err != nil {
			delete(a.responding, p.id)
			a.sendErr = agentAnswerFailure(err)
			return
		}
		// The card shows until the thread's stream has the answer.
		for name, input := range a.requestInputs[p.id] {
			if p.kind == secretRequest || name == "code" {
				input.Set("")
			}
		}
	})
}

// The server sends only a reason; the texts are those of SecretRequestError
// and PeerLinkRequestError in packages/contracts/src.
var agentAnswerFailures = map[string]string{
	"load_failed":      "Could not load the request.",
	"not_found":        "This request no longer exists.",
	"already_answered": "This request was already answered.",
	"fields_mismatch":  "This request asks for different values. Update the app and try again.",
	"agent_stopped":    "The agent that asked has stopped, so this secret can't be used.",
	"store_failed":     "Could not store the secret.",
	"record_failed":    "Could not update the request.",
}

// agentAnswerFailure never passes on an unknown error's text, which may repeat
// what was sent and so show the secret or pairing code.
func agentAnswerFailure(err error) string {
	var fail *rpc.FailError
	if errors.As(err, &fail) {
		if text := agentAnswerFailures[rawString(fail.Raw, "reason")]; text != "" {
			return text
		}
		if fail.Tag == "EnvironmentAuthorizationError" {
			return "This device is not allowed to answer that here. Answer it from one with full access."
		}
	}
	return "Could not answer the request. Try again."
}

func requestReason(req agentRequest) {
	if reason := strings.TrimSpace(req.Reason); reason != "" {
		ui.Text(reason).Selectable().Style(s.TextColor(s.Palette.TextMuted), s.MaxLines(8))
	}
}

func requestNote(text string) {
	ui.Text(text).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
}

func (a *App) secretCard(e *Env, p pendingRequest, busy func() bool) {
	req := p.agent
	fields, single := req.Fields, len(req.Fields) == 0
	if single {
		fields = []secretField{{Label: "Value of " + req.Label, Placeholder: firstNonEmpty(req.Placeholder, "Paste the secret")}}
	}
	inputs := make([]*ui.Signal[string], len(fields))
	for i, f := range fields {
		inputs[i] = a.requestInput(p, f.Name, "")
	}
	missing := func() bool {
		return slices.ContainsFunc(inputs, func(in *ui.Signal[string]) bool { return strings.TrimSpace(in.Get()) == "" })
	}
	save := a.do(func() {
		if missing() {
			return
		}
		if single {
			a.answerAgent(e, p, map[string]any{"type": "save", "secret": strings.TrimSpace(inputs[0].Peek())})
			return
		}
		values := map[string]string{}
		for i, f := range fields {
			values[f.Name] = strings.TrimSpace(inputs[i].Peek())
		}
		a.answerAgent(e, p, map[string]any{"type": "save", "values": values})
	})
	requestCard(p, 10, func() {
		ui.Text(req.Label).Selectable()
		requestReason(req)
		if page := webPage(req.URL); page != nil {
			ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Button("Open " + page.Host).OnClick(func() { ui.Current().OpenURL(page.String()) })
				ui.Text(page.String()).Selectable().Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.MaxLines(2), s.Shrink(1))
			})
		}
		for i, f := range fields {
			if !single {
				ui.Text(f.Label).Style(s.FontSize(12), s.FontWeight(500))
			}
			ui.TextInput(inputs[i]).Placeholder(f.Placeholder).Password(f.Secret == nil || *f.Secret).OnSubmit(save).Label(f.Label).Disabled(busy)
		}
		a.agentButtons(e, p, "Save securely", save, missing, busy)
		if req.Delivery == "file" {
			requestNote("Kept out of the chat. This agent's commands can read it from a private file for 24 hours.")
		} else {
			requestNote("Stored on the server and never shown to the agent.")
		}
	})
}

func (a *App) agentButtons(e *Env, p pendingRequest, label string, send func(), missing, busy func() bool) {
	ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.PrimaryButton(label).Disabled(func() bool { return busy() || missing() }).OnClick(send)
		ui.Button("Decline").Disabled(busy).OnClick(a.do(func() { a.answerAgent(e, p, map[string]any{"type": "decline"}) }))
		ui.Show(busy, func() { ui.Spinner() })
	})
}

const readOnlyAccess = "read-only"

func accessLabel(access string) string {
	if access == readOnlyAccess {
		return "Read only"
	}
	return permission(access).label
}

// linkCard links another server to this one for its agents. The agent only
// suggests: the user sees where the pairing code goes and picks the access.
func (a *App) linkCard(e *Env, p pendingRequest, busy func() bool) {
	req := p.agent
	machines := a.linkableServers(e)
	address := a.requestInput(p, "address", linkAddress(req, machines))
	code := a.requestInput(p, "code", "")
	levels := append([]string{readOnlyAccess}, state.RuntimeModes...)
	labels := make([]string, len(levels))
	for i, l := range levels {
		labels[i] = accessLabel(l)
	}
	suggested := state.Supervised
	if slices.Contains(levels, req.RequestedAccess) {
		suggested = req.RequestedAccess
	}
	access := a.requestInput(p, "access", accessLabel(suggested))
	missing := func() bool { return webPage(address.Get()) == nil || strings.TrimSpace(code.Get()) == "" }
	link := a.do(func() {
		if missing() {
			return
		}
		to := linkOrigin(address.Peek())
		answer := map[string]any{"type": "link", "urls": []string{to},
			"access": levels[max(slices.Index(labels, access.Peek()), 0)], "pairingCode": strings.TrimSpace(code.Peek())}
		// Naming the machine has the server refuse an address where another answers.
		if m := serverAt(machines, to); m != nil {
			answer["environmentId"], answer["label"] = m.ID(), m.Label()
		} else if req.URL == "" && req.EnvironmentID != "" {
			answer["environmentId"] = req.EnvironmentID
		}
		a.answerAgent(e, p, answer)
	})
	requestCard(p, 10, func() {
		requestReason(req)
		requestNote("Agents on " + e.Label() + " can then work on that machine, with the access you choose. You can revoke it there.")
		if req.URL != "" {
			ui.Text(linkOrigin(req.URL)).Selectable().Style(s.FontWeight(500))
		} else {
			if req.Hint != "" {
				requestNote("The agent is looking for “" + req.Hint + "”.")
			}
			if len(machines) > 0 {
				ui.Row().Style(s.Wrap(true), s.Gap(8)).Children(func() {
					for _, m := range machines {
						ui.Button(m.Label()).Disabled(busy).OnClick(a.do(func() { address.Set(linkOrigin(m.cred.HTTPBase)) }))
					}
				})
			}
			ui.TextInput(address).Placeholder("http://100.x.y.z:3780").Label("Address").Disabled(busy)
		}
		ui.TextInput(code).Placeholder("Pairing code from that machine").Password(true).OnSubmit(link).Label("Pairing code").Disabled(busy)
		ui.Row().Style(s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text("Access").Style(s.TextColor(s.Palette.TextMuted))
			ui.Select(access, labels).Label("Access")
		})
		ui.Show(func() bool {
			return webPage(address.Get()) != nil && serverAt(machines, linkOrigin(address.Get())) == nil
		}, func() {
			ui.Text(func() string {
				return "This app does not know " + linkOrigin(address.Get()) + ". The pairing code is sent there, so check that it is your machine."
			}).Style(s.FontSize(12), s.TextColor(s.Palette.Warning))
		})
		a.agentButtons(e, p, "Link", link, missing, busy)
		requestNote("Run fcode pair on that machine to get a code.")
	})
}

// linkableServers are the other servers this app is paired with, at an address
// another machine can use too.
func (a *App) linkableServers(e *Env) []*Env {
	return slices.DeleteFunc(slices.Clone(a.envs), func(o *Env) bool {
		u := webPage(o.cred.HTTPBase)
		if o.ID() == e.ID() || u == nil || u.Hostname() == "localhost" {
			return true
		}
		ip := net.ParseIP(u.Hostname())
		return ip != nil && ip.IsLoopback()
	})
}

// linkAddress is the address a card starts with: the one asked for, else that
// of the machine the agent names or hints at.
func linkAddress(req agentRequest, machines []*Env) string {
	if req.URL != "" {
		return linkOrigin(req.URL)
	}
	hint := strings.ToLower(strings.TrimSpace(req.Hint))
	for _, m := range machines {
		if req.EnvironmentID != "" && m.ID() == req.EnvironmentID ||
			req.EnvironmentID == "" && hint != "" && strings.Contains(strings.ToLower(m.Label()), hint) {
			return linkOrigin(m.cred.HTTPBase)
		}
	}
	return ""
}

// serverAt is the one server known at an address. Machines on separate
// networks can share a private one, and then neither is it.
func serverAt(machines []*Env, origin string) *Env {
	var found *Env
	for _, m := range machines {
		if linkOrigin(m.cred.HTTPBase) == origin {
			if found != nil {
				return nil
			}
			found = m
		}
	}
	return found
}

// linkOrigin is where a link to address really goes, which a user name or path
// in it can hide.
func linkOrigin(address string) string {
	if u := webPage(address); u != nil {
		return u.Scheme + "://" + strings.ToLower(u.Host)
	}
	return strings.TrimSpace(address)
}

// webPage is nil for anything but an http or https address.
func webPage(address string) *url.URL {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || u.Host == "" || u.Scheme != "http" && u.Scheme != "https" {
		return nil
	}
	return u
}
