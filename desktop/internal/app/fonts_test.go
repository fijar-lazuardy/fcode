package app

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

// A font that fails to register leaves the system's in its place, unnoticed.
func TestInterfaceUsesTheBundledFont(t *testing.T) {
	h := newHarness(t, true, nil)
	if got := h.a.refs.window.Theme().Font; got != uiFont {
		t.Fatalf("the interface uses %q", got)
	}
	if !slices.ContainsFunc(ui.FontFamilies(), func(f ui.FontFamily) bool { return f.Name == uiFont && f.Registered }) {
		t.Fatalf("%s is not registered", uiFont)
	}
	if !slices.ContainsFunc(ui.FontFamilies(), func(f ui.FontFamily) bool { return f.Name == monoFont && f.Registered }) {
		t.Fatalf("%s is not registered", monoFont)
	}
}
