package app

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/fijar-lazuardy/lokal/desktop/internal/state"
)

func TestStep10Snapshots(t *testing.T) {
	modes := []struct {
		suffix  string
		palette string
		dark    bool
		w, h    float32
		largest bool
	}{
		{"", defaultPaletteID, true, 1240, 800, false},
		{"-light", defaultPaletteID, false, 1240, 800, false},
		{"-dracula", "dracula", true, 1240, 800, false},
		{"-480", defaultPaletteID, true, 480, 760, true},
	}

	openPR := func(t *testing.T) (*harness, *prPanel) {
		t.Helper()
		h, _, pp := openPRReview(t, func(*http.Request, map[string]any) (int, string) {
			b, _ := json.Marshal(map[string]any{"patch": prReviewPatchPage1, "truncated": false, "nextCursor": nil})
			return http.StatusOK, string(b)
		})
		h.settle()
		return h, pp
	}

	for _, m := range modes {
		applyMode := func(h *harness) {
			h.a.setPalette(m.palette)
			h.tt.SetDark(m.dark)
			if m.largest {
				h.a.setTextSize(len(textSizes) - 1)
			}
			h.resize(m.w, m.h)
			h.settle()
			if m.largest {
				h.withinWindow(m.w)
			}
		}

		t.Run("step10-pr-detail"+m.suffix, func(t *testing.T) {
			h, _ := openPR(t)
			applyMode(h)
			h.look("step10-pr-detail" + m.suffix)
		})

		t.Run("step10-pr-review"+m.suffix, func(t *testing.T) {
			h, pp := openPR(t)
			h.stale = true // DiffView mounts inline annotations in arrival order vs line order on a fresh view
			h.a.do(func() {
				pp.draft.lines = append(pp.draft.lines, &lineDraft{
					id:   1,
					path: "ui/theme.go",
					line: patchLine{old: 0, new: 2, text: "+var dark = true"},
					side: "right",
					sha:  "sha-1",
					text: ui.NewSignal("Keep false as the default?"),
				})
			})()
			h.click("View changes")
			h.click("ui/theme.go")
			h.settle()
			applyMode(h)
			h.look("step10-pr-review" + m.suffix)
		})

		t.Run("step10-issue-detail"+m.suffix, func(t *testing.T) {
			h := openThread(t, threadSnap{})
			h.b.reply["issues.list"] = func(map[string]any) (any, error) {
				return json.RawMessage(`{
					"viewers":{},"trackers":[{"tracker":"jira","host":"acme.atlassian.net","projectCount":1,"capabilities":null,"configured":true,"detail":null}],
					"entries":[{"tracker":"jira","host":"acme.atlassian.net","scope":"ENG","key":"ENG-7","displayKey":"ENG-7",
						"title":"Login button misaligned","url":"https://acme.atlassian.net/browse/ENG-7",
						"author":{"login":"a1","name":"Ada"},"state":{"category":"open","name":"In progress"},
						"assignees":[{"login":"a2","name":"Linus"}],"labels":[{"name":"ui","color":"ff8800"}],
						"commentCount":1,"projectId":"p1","projectTitle":"App"}],
					"errors":[],"nextCursors":{}}`), nil
			}
			h.b.reply["issues.detail"] = func(map[string]any) (any, error) {
				return json.RawMessage(`{
					"tracker":"jira","host":"acme.atlassian.net","scope":"ENG","key":"ENG-7","displayKey":"ENG-7",
					"title":"Login button misaligned","url":"https://acme.atlassian.net/browse/ENG-7",
					"author":{"login":"a1","name":"Ada"},"state":{"category":"open","name":"In progress"},
					"assignees":[{"login":"a2","name":"Linus"}],"labels":[{"name":"ui","color":"ff8800"}],
					"projectId":"p1","projectTitle":"App","writable":true,
					"capabilities":{"create":true,"edit":true,"comment":true,"labels":true,"assignees":true},
					"viewerPermissions":{"setState":true,"comment":true,"edit":true,"labels":true,"assignees":true},
					"states":[{"category":"open","name":"In progress"},{"category":"closed","name":"Done"}],
					"viewer":"a1","body":"The button is off by a few pixels.",
					"comments":[{"id":"c1","author":{"login":"a2","name":"Linus"},"body":"Looking into it.","createdAt":"2026-12-02T00:00:00.000Z"}],
					"commentsCursor":null,
					"events":[{"id":"ev1","kind":"state-changed","actor":{"login":"a1","name":"Ada"},"detail":"In progress"}]}`), nil
			}
			h.click("Issues")
			h.click("Login button misaligned")
			applyMode(h)
			h.look("step10-issue-detail" + m.suffix)
		})

		t.Run("step10-files-search"+m.suffix, func(t *testing.T) {
			h, _ := walrusFiles(t)
			h.searchContents()
			h.typeInto("Search in files", "walrus")
			applyMode(h)
			h.look("step10-files-search" + m.suffix)
		})

		t.Run("step10-output"+m.suffix, func(t *testing.T) {
			h := newHarness(t, true, nil)
			h.b.opts.OnConfig(json.RawMessage(`{"type":"snapshot","config":{"providers":[],"settings":{
				"defaultProjectScripts":[{"id":"dev","name":"Dev","command":"npm run dev","previewUrl":"http://localhost:5173"}]}}}`))
			h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "UI look rewrite"}}, 1)
			h.click("UI look rewrite")
			h.thread("t1", threadSnap{})
			e := h.a.env(h.a.envID)
			h.b.push(t, subscribeTerminalsRPC, map[string]any{
				"type": "snapshot",
				"terminals": []any{map[string]any{
					"threadId": "t1", "terminalId": "script-dev", "status": "running", "hasRunningSubprocess": true, "updatedAt": "2026-12-24T17:00:00Z",
				}},
			})
			h.a.showOutput(e, "script-dev")
			h.settle()
			h.b.push(t, observeTerminalRPC, map[string]any{
				"type": "snapshot",
				"snapshot": map[string]any{
					"history": "ready 100%\r\nlistening on 5173\r\n",
					"cols":    80, "rows": 24,
				},
			})
			h.settle()
			applyMode(h)
			h.look("step10-output" + m.suffix)
		})

		t.Run("step10-thread-details"+m.suffix, func(t *testing.T) {
			h := newHarness(t, true, nil)
			branch := "feat/new-look"
			parentID := "t0"
			h.shell([]state.Project{project}, []state.ThreadSummary{
				{ID: parentID, ProjectID: "p1", Title: "Where it began", CreatedAt: "2026-12-24T16:00:00Z"},
				{
					ID: "t1", ProjectID: "p1", Title: "UI look rewrite", Branch: &branch,
					CreatedAt: "2026-12-24T17:00:00Z",
					Lineage:   state.Lineage{ParentThreadID: parentID, RelationshipToParent: "fork"},
					PullRequests: []state.LinkedPR{{
						Host: "github.com", Repository: "acme/app", Number: 7, URL: "https://github.com/acme/app/pull/7",
					}},
					Issues: []state.LinkedIssue{{
						Tracker: "jira", Host: "acme.atlassian.net", Scope: "ENG", Key: "ENG-1", DisplayKey: "ENG-1",
						Title: "It breaks", URL: "https://acme.atlassian.net/browse/ENG-1",
					}},
				},
			}, 1)
			h.click("UI look rewrite")
			h.thread("t1", threadSnap{})
			h.a.details.open.Set(true)
			h.settle()
			applyMode(h)
			h.look("step10-thread-details" + m.suffix)
		})

		t.Run("step10-snooze"+m.suffix, func(t *testing.T) {
			h := newHarness(t, true, nil)
			h.shell([]state.Project{project}, []state.ThreadSummary{{ID: "t1", ProjectID: "p1", Title: "UI look rewrite"}}, 1)
			h.click("UI look rewrite")
			h.thread("t1", threadSnap{})
			h.a.openSnooze(itemID("thread", envID, "t1"))
			h.settle()
			applyMode(h)
			h.look("step10-snooze" + m.suffix)
		})

		t.Run("step10-branch-popup"+m.suffix, func(t *testing.T) {
			h := repoThread(t)
			h.b.reply["vcs.listRefs"] = branchRefs("feat/new-look", "main", "develop", "origin/release")
			applyMode(h)
			h.click("Switch branch")
			h.settle()
			if m.largest {
				h.withinWindow(m.w)
			}
			h.look("step10-branch-popup" + m.suffix)
		})
	}
}
