package state

import (
	"encoding/json"
	"testing"
)

// The chosen default decides what an agent may do unasked, so a settings
// update has to reach the next new thread, and an empty one must not keep a
// project's old override.
func TestDefaultPermissionsFollowTheSettings(t *testing.T) {
	var c Config
	apply := func(raw string) {
		t.Helper()
		if err := c.Apply(json.RawMessage(raw)); err != nil {
			t.Fatal(err)
		}
	}
	mode := func() string { return c.NewThreadRuntimeMode("", "p1", Provider{}) }
	apply(`{"type":"snapshot","config":{"providers":[],"settings":{"projectSettingsOverrides":{"p1":{"defaultRuntimeMode":"approval-required"}}}}}`)
	if got := mode(); got != Supervised {
		t.Fatalf("project default %q", got)
	}
	apply(`{"type":"settingsUpdated","payload":{"settings":{"defaultRuntimeMode":"auto","projectSettingsOverrides":{}}}}`)
	if got := mode(); got != Auto {
		t.Fatalf("after the update %q", got)
	}
}

// A policy ceiling lowers a default to the broadest mode the provider still has.
func TestPolicyLowersToASupportedMode(t *testing.T) {
	c := Config{Policy: &ManagedPolicy{}}
	c.Policy.Limits.MaxRuntimeMode = Auto
	if got := c.NewThreadRuntimeMode("", "", Provider{SupportedRuntimeModes: []string{Supervised, FullAccess}}); got != Supervised {
		t.Fatalf("two modes: %q", got)
	}
	if got := c.NewThreadRuntimeMode("", "", Provider{SupportedRuntimeModes: []string{Supervised, AutoAcceptEdits, FullAccess}}); got != AutoAcceptEdits {
		t.Fatalf("three modes: %q", got)
	}
}
