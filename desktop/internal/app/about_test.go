package app

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
)

// Shipping a module without its license breaks its terms. After a change of
// go.mod, run scripts/licenses.sh.
func TestEveryModuleHasItsLicense(t *testing.T) {
	cmd := exec.Command("go", "list", "-deps", "-f", "{{with .Module}}{{if .Version}}{{.Path}}{{end}}{{end}}", ".")
	cmd.Dir = "../.."
	raw, err := cmd.Output()
	if err != nil {
		t.Skipf("no go command: %v", err)
	}
	have := map[string]bool{}
	for _, l := range licenses() {
		have[l.name] = true
		if l.kind() == "" || len(l.text) < 200 {
			t.Errorf("%s: no license recognized in its text", l.name)
		}
	}
	for _, module := range append(strings.Fields(string(raw)), "Lokal", "Go", "Lucide icons", "Pele diagram renderer", "PDFium") {
		if !have[module] {
			t.Errorf("no license for %s", module)
		}
	}
}

func TestAboutPage(t *testing.T) {
	h := newHarness(t, true, nil)
	h.a.opts.Version = "0.1.0"
	h.openSettingsPage("About")
	h.shows("0.1.0", "Server: box", "Not connected", "unofficial fork of T3 Code", "Open-source licenses", "github.com/egoist/mygo")
	h.config(json.RawMessage(`{"type":"snapshot","config":{"providers":[],"settings":{},"environment":{"serverVersion":"0.9.4"}}}`))
	h.shows("0.9.4")
	h.hides("Not connected")
	h.snapshot("settings-about")
	h.stale = true       // a new view has them closed
	h.resize(1100, 1400) // the list is long
	h.click("Lucide icons")
	h.shows("Lucide Contributors 2022")
}

func TestTheFontsAreUnderTheOpenFontLicense(t *testing.T) {
	kinds := map[string]string{}
	for _, l := range licenses() {
		kinds[l.name] = l.kind()
	}
	for _, name := range []string{"Geist Mono", "Host Grotesk"} {
		if kinds[name] != "OFL 1.1" {
			t.Errorf("%s shows as %q", name, kinds[name])
		}
	}
	if kinds["Lokal"] != "MIT" {
		t.Errorf("Lokal shows as %q", kinds["Lokal"])
	}
}
