package app

import (
	"encoding/json"
	"errors"
	"testing"
)

const issueWritableDetail = `{"tracker":"jira","host":"acme.atlassian.net","scope":"ENG","key":"ENG-7","displayKey":"ENG-7","title":"x",
	"state":{"category":"open","name":"In Progress"},"assignees":[],"labels":[],"writable":true,
	"capabilities":{"labels":true,"assignees":true,"comment":true},"viewerPermissions":{"setState":true,"labels":true,"assignees":true,"comment":true},
	"states":[{"category":"open","name":"In Progress"},{"category":"closed","name":"Done"}]}`

// Choosing from a picker closes it, so its menu does not stay over what the
// choice changed.
func TestPickersCloseOnAChoice(t *testing.T) {
	openPR := func(h *harness) *prPanel {
		h.b.reply["pullRequests.detail"] = func(map[string]any) (any, error) { return json.RawMessage(prWritableDetail), nil }
		e := h.a.env(h.a.envID)
		pp := h.a.getPRPanel(e, "p1")
		h.showPanel(panelPRs)
		h.a.loadPRDetail(e, "p1", prListEntry{ProjectID: "p1", Repository: "acme/app", Number: 42})
		h.settle()
		return pp
	}
	openIssue := func(h *harness) *issuePanel {
		h.b.reply["issues.detail"] = func(map[string]any) (any, error) { return json.RawMessage(issueWritableDetail), nil }
		h.b.reply["issues.candidates"] = func(map[string]any) (any, error) {
			return json.RawMessage(`{"labels":[{"name":"ui"}],"assignees":[{"login":"a2","name":"Linus","id":"acc-2"}]}`), nil
		}
		e := h.a.env(h.a.envID)
		ip := h.a.getIssuePanel(e, "p1")
		h.showPanel(panelIssues)
		h.a.loadIssueDetail(e, "p1", issueListEntry{ProjectID: "p1", Tracker: "jira", Scope: "ENG", Key: "ENG-7"})
		h.settle()
		return ip
	}
	for _, tc := range []struct {
		name   string
		open   func(h *harness) func() bool // shows the anchor, returns the picker's state
		clicks []string                     // the anchor, then the choices
	}{
		{"pull request author", func(h *harness) func() bool {
			h.click("Pull requests")
			pp := h.a.getPRPanel(h.a.env(h.a.envID), "p1")
			return func() bool { return pp.authorPickerOpen.Peek() }
		}, []string{"Anyone", "Mine"}},
		{"merge method", func(h *harness) func() bool {
			// A merge that works closes the menu on its own.
			h.b.reply["pullRequests.runAction"] = func(map[string]any) (any, error) { return nil, errors.New("boom") }
			pp := openPR(h)
			return func() bool { return pp.mergeMenuOpen.Peek() }
		}, []string{"Merge…", "Squash and merge"}},
		{"issue state", func(h *harness) func() bool {
			ip := openIssue(h)
			return func() bool { return ip.statePickerOpen.Peek() }
		}, []string{"In Progress", "Done"}},
		{"issue labels", func(h *harness) func() bool {
			ip := openIssue(h)
			return func() bool { return ip.labelPickerOpen.Peek() }
		}, []string{"Edit labels", "ui", "Apply"}},
		{"issue assignees", func(h *harness) func() bool {
			ip := openIssue(h)
			return func() bool { return ip.assigneePickerOpen.Peek() }
		}, []string{"Edit", "Linus", "Apply"}},
		{"new issue scope", func(h *harness) func() bool {
			ip := h.a.getIssuePanel(h.a.env(h.a.envID), "p1")
			h.showPanel(panelIssues)
			ip.scopes = []issueScopeRef{{Tracker: "jira", Scope: "ENG"}, {Tracker: "jira", Scope: "OPS"}}
			ip.entries = []issueListEntry{}
			ip.composing, ip.createScope = true, "ENG"
			h.settle()
			return func() bool { return ip.scopePickOpen.Peek() }
		}, []string{"ENG", "OPS"}},
		{"tracker scope", func(h *harness) func() bool {
			h.b.reply["issueTrackers.list"] = func(map[string]any) (any, error) {
				return json.RawMessage(`{"trackers":[{"tracker":"jira","displayName":"Jira","scopeNoun":"project","connected":true,
					"credential":{"label":"API token"},"scopes":[{"key":"ENG","name":"Engineering"}]}]}`), nil
			}
			h.openSettingsPage("Source control and issues")
			s := h.a.getITSettings(h.a.env(h.a.envID))
			return func() bool { return s.picker("jira", "p1").Peek() }
		}, []string{"Not bound", "ENG · Engineering"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := openThread(t, threadSnap{})
			isOpen := tc.open(h)
			h.click(tc.clicks[0])
			if !isOpen() {
				t.Fatalf("did not open; texts %q", h.tt.Texts())
			}
			for _, choice := range tc.clicks[1:] {
				// A row's label finds it even when nothing is drawn in it.
				if r, ok := h.tt.Find(choice); !ok || h.blank(r) {
					t.Errorf("the choice %q is a blank row", choice)
				}
				h.click(choice)
			}
			if isOpen() {
				t.Fatal("still open after the choice")
			}
		})
	}
}

// A project can be bound to any of the connected trackers, each with its own
// scopes, so only the menu of the tracker clicked opens.
func TestScopePickerOpensForOneTracker(t *testing.T) {
	h := openThread(t, threadSnap{})
	h.b.reply["issueTrackers.list"] = func(map[string]any) (any, error) {
		return json.RawMessage(`{"trackers":[
			{"tracker":"jira","displayName":"Jira","scopeNoun":"project","connected":true,"credential":{"label":"API token"},"scopes":[{"key":"ENG","name":"Engineering"}]},
			{"tracker":"linear","displayName":"Linear","scopeNoun":"team","connected":true,"credential":{"label":"API key"},"scopes":[{"key":"WEB","name":"Website"}]}]}`), nil
	}
	h.openSettingsPage("Source control and issues")
	h.click("Not bound") // the first is Jira's
	h.snapshot("two-trackers")
	if !h.tt.HasText("ENG · Engineering") || h.tt.HasText("WEB · Website") {
		t.Fatalf("want Jira's scopes only; texts %q", h.tt.Texts())
	}
	h.click("ENG · Engineering")
	if p := h.b.last("issueTrackers.bindProject"); p == nil || asMap(p["binding"])["tracker"] != "jira" {
		t.Errorf("bound %v", p)
	}
}
