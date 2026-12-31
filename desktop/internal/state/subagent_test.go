package state

import (
	"encoding/json"
	"testing"
)

func strPtr(v string) *string { return &v }

func TestSubagentSnapshotAndEvents(t *testing.T) {
	th := NewThread("t1")
	snap := `{"kind":"snapshot","snapshotSequence":1,"projection":{"thread":{"id":"t1"},"runs":[],"attempts":[],"runtimeRequests":[],"turnItems":[],"visibleTurnItems":[],"subagents":[{"id":"s1","threadId":"t1","runId":"r1","origin":"provider_native","driver":"claudeAgent","status":"pending","childThreadId":"c1","nativeTaskRef":{"strength":"weak","nativeId":"n1"}}]}}`
	apply(t, th,
		snap,
		event(2, "subagent.updated", `{"id":"s1","threadId":"t1","runId":"r1","origin":"provider_native","driver":"claudeAgent","status":"running","childThreadId":"c1","nativeTaskRef":{"strength":"strong","nativeId":"n1"}}`),
		event(3, "subagent.created", `{"id":"s2","threadId":"t1","runId":"r1","origin":"app_owned","driver":"codex","status":"running","childThreadId":"c2"}`),
	)
	if len(th.Subagents) != 2 {
		t.Fatalf("got %d subagents, want 2", len(th.Subagents))
	}
	if th.Subagents[0].Status != "running" || th.Subagents[0].NativeTaskRef == nil || th.Subagents[0].NativeTaskRef.Strength != "strong" {
		t.Fatalf("s1 not updated: %+v", th.Subagents[0])
	}
	if th.Subagents[1].ID != "s2" || th.Subagents[1].Origin != "app_owned" || th.Subagents[1].ChildThreadID == nil || *th.Subagents[1].ChildThreadID != "c2" {
		t.Fatalf("s2 not created: %+v", th.Subagents[1])
	}
}

func TestSubagentStopTargets(t *testing.T) {
	strong := &struct {
		Strength string  `json:"strength"`
		NativeID *string `json:"nativeId"`
	}{Strength: "strong", NativeID: strPtr("native-1")}
	weak := &struct {
		Strength string  `json:"strength"`
		NativeID *string `json:"nativeId"`
	}{Strength: "weak", NativeID: strPtr("native-1")}
	emptyID := &struct {
		Strength string  `json:"strength"`
		NativeID *string `json:"nativeId"`
	}{Strength: "strong", NativeID: strPtr("")}
	nilID := &struct {
		Strength string  `json:"strength"`
		NativeID *string `json:"nativeId"`
	}{Strength: "strong", NativeID: nil}

	tests := map[string]struct {
		sub         Subagent
		childActive bool
		want        SubagentStop
	}{
		"claude native strong active": {
			sub:  Subagent{ID: "s1", ThreadID: "t1", RunID: strPtr("r1"), Origin: "provider_native", Driver: "claudeAgent", Status: "running", NativeTaskRef: strong},
			want: SubagentStop{Kind: "native", ThreadID: "t1", RunID: "r1", SubagentID: "s1"},
		},
		"claude native strong waiting": {
			sub:  Subagent{ID: "s1", ThreadID: "t1", RunID: strPtr("r1"), Origin: "provider_native", Driver: "claudeAgent", Status: "waiting", NativeTaskRef: strong},
			want: SubagentStop{Kind: "native", ThreadID: "t1", RunID: "r1", SubagentID: "s1"},
		},
		"claude native weak ref": {
			sub: Subagent{ID: "s1", ThreadID: "t1", RunID: strPtr("r1"), Origin: "provider_native", Driver: "claudeAgent", Status: "running", NativeTaskRef: weak},
		},
		"claude native nil ref": {
			sub: Subagent{ID: "s1", ThreadID: "t1", RunID: strPtr("r1"), Origin: "provider_native", Driver: "claudeAgent", Status: "running"},
		},
		"claude native empty id": {
			sub: Subagent{ID: "s1", ThreadID: "t1", RunID: strPtr("r1"), Origin: "provider_native", Driver: "claudeAgent", Status: "running", NativeTaskRef: emptyID},
		},
		"claude native nil id": {
			sub: Subagent{ID: "s1", ThreadID: "t1", RunID: strPtr("r1"), Origin: "provider_native", Driver: "claudeAgent", Status: "running", NativeTaskRef: nilID},
		},
		"claude native missing run id": {
			sub: Subagent{ID: "s1", ThreadID: "t1", Origin: "provider_native", Driver: "claudeAgent", Status: "running", NativeTaskRef: strong},
		},
		"other driver native strong ref": {
			sub: Subagent{ID: "s1", ThreadID: "t1", RunID: strPtr("r1"), Origin: "provider_native", Driver: "codex", Status: "running", NativeTaskRef: strong},
		},
		"claude native settled": {
			sub: Subagent{ID: "s1", ThreadID: "t1", RunID: strPtr("r1"), Origin: "provider_native", Driver: "claudeAgent", Status: "completed", NativeTaskRef: strong},
		},
		"claude workflow running": {
			sub:  Subagent{ID: "s1", ThreadID: "t1", RunID: strPtr("r1"), Origin: "provider_native", Driver: "claudeAgent", Status: "running", NativeTaskRef: weak, Workflow: json.RawMessage(`{"name":"deploy"}`)},
			want: SubagentStop{Kind: "workflow", ThreadID: "t1", SubagentID: "s1"},
		},
		"claude workflow waiting": {
			sub: Subagent{ID: "s1", ThreadID: "t1", RunID: strPtr("r1"), Origin: "provider_native", Driver: "claudeAgent", Status: "waiting", NativeTaskRef: strong, Workflow: json.RawMessage(`{"name":"deploy"}`)},
		},
		"workflow null falls through to native": {
			sub:  Subagent{ID: "s1", ThreadID: "t1", RunID: strPtr("r1"), Origin: "provider_native", Driver: "claudeAgent", Status: "running", NativeTaskRef: strong, Workflow: json.RawMessage(`null`)},
			want: SubagentStop{Kind: "native", ThreadID: "t1", RunID: "r1", SubagentID: "s1"},
		},
		"other driver workflow running": {
			sub: Subagent{ID: "s1", ThreadID: "t1", RunID: strPtr("r1"), Origin: "provider_native", Driver: "codex", Status: "running", NativeTaskRef: strong, Workflow: json.RawMessage(`{"name":"deploy"}`)},
		},
		"app owned active with child": {
			sub:  Subagent{ID: "s1", ThreadID: "t1", RunID: strPtr("r1"), Origin: "app_owned", Driver: "codex", Status: "running", ChildThreadID: strPtr("c1")},
			want: SubagentStop{Kind: "app_owned", ThreadID: "t1", RunID: "r1", SubagentID: "s1", ChildThreadID: "c1"},
		},
		"app owned active without run id": {
			sub:  Subagent{ID: "s1", ThreadID: "t1", Origin: "app_owned", Driver: "codex", Status: "pending", ChildThreadID: strPtr("c1")},
			want: SubagentStop{Kind: "app_owned", ThreadID: "t1", SubagentID: "s1", ChildThreadID: "c1"},
		},
		"app owned inactive with child active": {
			sub:         Subagent{ID: "s1", ThreadID: "t1", RunID: strPtr("r1"), Origin: "app_owned", Driver: "codex", Status: "idle", ChildThreadID: strPtr("c1")},
			childActive: true,
			want:        SubagentStop{Kind: "app_owned", ThreadID: "t1", RunID: "r1", SubagentID: "s1", ChildThreadID: "c1"},
		},
		"app owned settled": {
			sub: Subagent{ID: "s1", ThreadID: "t1", RunID: strPtr("r1"), Origin: "app_owned", Driver: "codex", Status: "completed", ChildThreadID: strPtr("c1")},
		},
		"app owned without child": {
			sub: Subagent{ID: "s1", ThreadID: "t1", RunID: strPtr("r1"), Origin: "app_owned", Driver: "codex", Status: "running"},
		},
	}

	for name, tc := range tests {
		got := tc.sub.StopTargetForChild(tc.childActive)
		if got != tc.want {
			t.Errorf("%s: got %+v, want %+v", name, got, tc.want)
		}
		if got.OK() != (tc.want.Kind != "") {
			t.Errorf("%s: OK() = %v, want %v", name, got.OK(), tc.want.Kind != "")
		}
	}
}

func TestConfigDecodesThreadStopCapability(t *testing.T) {
	var cfg Config
	raw := json.RawMessage(`{"type":"snapshot","config":{"providers":[],"settings":{},"environment":{"capabilities":{"sideChats":true,"threadStop":true}}}}`)
	if err := cfg.Apply(raw); err != nil {
		t.Fatal(err)
	}
	if !cfg.SideChats || !cfg.ThreadStop {
		t.Fatalf("SideChats=%v ThreadStop=%v, want both true", cfg.SideChats, cfg.ThreadStop)
	}
}
