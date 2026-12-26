package app

import (
	"errors"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/fcode/desktop/internal/rpc"
	"github.com/fijar-lazuardy/fcode/desktop/internal/state"
)

func secretItem(status string, more map[string]any) map[string]any {
	item := map[string]any{"id": "s1", "type": "secret_request", "runId": "r1", "status": "waiting", "label": "npm token", "reason": "To publish the package.", "secretStatus": status}
	for k, v := range more {
		item[k] = v
	}
	return item
}

// An agent waits in its run for the secret, so the card has to take it, and
// only the secret store may ever see it.
func TestSecretRequestIsAnswered(t *testing.T) {
	h := openThread(t, threadSnap{runs: running, items: []any{secretItem("pending", map[string]any{"url": "https://npmjs.com/tokens"})}})
	h.shows("The agent needs a secret", "npm token", "To publish the package.", "Open npmjs.com")
	h.snapshot("secret-request")
	h.click("Value of npm token")
	h.tt.Type("hunter2")
	h.settle()
	if strings.Contains(strings.Join(h.tt.Texts(), " "), "hunter2") {
		t.Fatalf("the secret is readable: %q", h.tt.Texts())
	}
	h.b.reply["secrets.answerRequest"] = func(map[string]any) (any, error) {
		return nil, errors.New("could not encode hunter2")
	}
	h.click("Save securely")
	h.shows("Could not answer the request. Try again.")
	h.hides("hunter2")
	h.b.reply["secrets.answerRequest"] = func(map[string]any) (any, error) {
		return nil, &rpc.FailError{Tag: "SecretRequestError", Raw: []byte(`{"reason":"agent_stopped"}`)}
	}
	h.click("Save securely")
	h.shows("The agent that asked has stopped")
	delete(h.b.reply, "secrets.answerRequest")
	h.click("Save securely")
	got := h.b.last("secrets.answerRequest")
	if got["threadId"] != "t1" || got["turnItemId"] != "s1" || asMap(got["answer"])["secret"] != "hunter2" {
		t.Fatalf("answered %v", got)
	}
	if h.a.requestInputs["s1"][""].Peek() != "" {
		t.Fatal("the secret stays in memory")
	}
	h.thread("t1", threadSnap{runs: running, items: []any{secretItem("saved", nil)}})
	h.hides("Save securely")
	h.shows("Asked for a secret: npm token · saved")
}

func TestSecretRequestWithFieldsAndDecline(t *testing.T) {
	h := openThread(t, threadSnap{runs: running, items: []any{secretItem("pending", map[string]any{"delivery": "file", "fields": []any{
		map[string]any{"name": "email", "label": "Email", "secret": false}, map[string]any{"name": "password", "label": "Password"},
	}})}})
	h.shows("private file")
	h.click("Email")
	h.tt.Type("me@example.com")
	h.settle()
	h.click("Save securely")
	if h.b.last("secrets.answerRequest") != nil {
		t.Fatal("sent with a value missing, which the server refuses")
	}
	h.click("Password")
	h.tt.Type("hunter2")
	h.tt.Key(0, ui.KeyEnter)
	h.settle()
	values := asMap(asMap(h.b.last("secrets.answerRequest")["answer"])["values"])
	if values["email"] != "me@example.com" || values["password"] != "hunter2" {
		t.Fatalf("sent %v", values)
	}

	h = openThread(t, threadSnap{runs: running, items: []any{secretItem("pending", nil)}})
	h.click("Value of npm token")
	h.tt.Type("hunter2")
	h.settle()
	h.click("Decline")
	if a := asMap(h.b.last("secrets.answerRequest")["answer"]); a["type"] != "decline" || len(a) != 1 {
		t.Fatalf("declined with %v", a)
	}
}

// Nobody reads the answer of a run that ended, and a secret typed for a page
// the user left should not wait there.
func TestSecretRequestEndsWithItsRun(t *testing.T) {
	h := openThread(t, threadSnap{runs: running, items: []any{secretItem("pending", nil)}})
	h.click("Value of npm token")
	h.tt.Type("hunter2")
	h.settle()
	h.thread("t1", threadSnap{runs: []state.Run{{ID: "r1", Ordinal: 1, Status: "completed"}}, items: []any{secretItem("pending", nil)}})
	h.hides("Save securely")
	h.click("Settings")
	if len(h.a.requestInputs) != 0 {
		t.Fatal("the secret stays in memory after leaving")
	}
}

func linkItem(more map[string]any) map[string]any {
	item := map[string]any{"id": "l1", "type": "link_request", "runId": "r1", "status": "waiting", "reason": "To deploy there.", "linkStatus": "pending"}
	for k, v := range more {
		item[k] = v
	}
	return item
}

// The agent names the address, so the user must see where the code really
// goes, and gets supervised access unless they choose more.
func TestLinkRequestIsAnswered(t *testing.T) {
	done := []state.Run{{ID: "r1", Ordinal: 1, Status: "completed"}}
	h := openThread(t, threadSnap{runs: done, items: []any{linkItem(map[string]any{"url": "http://vps@100.9.9.9:3780/x", "label": "Your VPS"})}})
	h.shows("Link another machine?", "To deploy there.", "http://100.9.9.9:3780", "does not know", "Supervised")
	h.hides("Your VPS", "vps@")
	h.snapshot("link-request")
	h.resize(480, 760)
	h.withinWindow(480)
	h.snapshot("link-request-narrow")
	h.click("Pairing code")
	h.tt.Type(" CODE ")
	h.settle()
	h.click("Link")
	got := h.b.last("peerLinks.answerRequest")
	answer := asMap(got["answer"])
	if got["turnItemId"] != "l1" || answer["pairingCode"] != "CODE" || answer["access"] != state.Supervised || answer["urls"].([]any)[0] != "http://100.9.9.9:3780" || answer["environmentId"] != nil {
		t.Fatalf("answered %v", got)
	}
	h.thread("t1", threadSnap{runs: done, items: []any{linkItem(map[string]any{"linkStatus": "failed", "failure": "It refused the code."})}})
	h.shows("could not link: It refused the code.")
}

// The agent does not wait for a link, so writing on is moving past it.
func TestLinkRequestGivesWayToTheNextMessage(t *testing.T) {
	next := func(by string) map[string]any {
		return map[string]any{"id": "u1", "type": "user_message", "createdBy": by, "text": "Never mind"}
	}
	h := openThread(t, threadSnap{items: []any{linkItem(nil), next("agent")}})
	h.shows("Link another machine?")
	h.thread("t1", threadSnap{items: []any{linkItem(nil), next("user")}})
	h.hides("Link another machine?")
}

// A paired server is known by its address; one at an address others answer
// too, or that only this device can reach, is not.
func TestLinkTargets(t *testing.T) {
	server := func(id, label, base string) *Env {
		e := &Env{}
		e.cred.EnvironmentID, e.cred.Label, e.cred.HTTPBase = id, label, base
		return e
	}
	here, vps := server("here", "Laptop", "http://100.1.1.1:3780/"), server("vps", "Hetzner VPS", "http://100.2.2.2:3780/")
	a := &App{envs: []*Env{here, vps, server("local", "Local", "http://127.0.0.1:3780/")}}
	machines := a.linkableServers(here)
	if len(machines) != 1 || machines[0] != vps {
		t.Fatalf("offers %v", machines)
	}
	for _, tc := range []struct {
		req  agentRequest
		want string
	}{
		{agentRequest{Hint: "vps"}, "http://100.2.2.2:3780"},
		{agentRequest{EnvironmentID: "vps"}, "http://100.2.2.2:3780"},
		{agentRequest{EnvironmentID: "other", Hint: "vps"}, ""},
		{agentRequest{URL: "https://a.dev/x", Hint: "vps"}, "https://a.dev"},
		{agentRequest{}, ""},
	} {
		if got := linkAddress(tc.req, machines); got != tc.want {
			t.Errorf("%+v starts at %q, want %q", tc.req, got, tc.want)
		}
	}
	if serverAt([]*Env{vps, server("twin", "Twin", vps.cred.HTTPBase)}, "http://100.2.2.2:3780") != nil {
		t.Error("two servers at one address are told apart")
	}
	if webPage("javascript:alert(1)") != nil || webPage("file:///etc/passwd") != nil {
		t.Error("an agent can have the card open more than web pages")
	}
}
