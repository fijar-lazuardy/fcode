package rpc

import "testing"

func TestFailErrorSaysWhatTheServerSays(t *testing.T) {
	for raw, want := range map[string]string{
		`{"_tag":"A","message":"already a project"}`:                                  "already a project",
		`{"_tag":"GitCommandError","command":"git","detail":"Would be overwritten."}`: "Would be overwritten.",
		`{"_tag":"A","message":"first","detail":"second"}`:                            "first",
		`{"_tag":"A"}`: "",
	} {
		if got := failError([]byte(raw)).Message; got != want {
			t.Errorf("%s: %q, want %q", raw, got, want)
		}
	}
}
