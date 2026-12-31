package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func writeTestFile(t *testing.T, path, content string, mode fs.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func readTestFile(t *testing.T, path string) (string, fs.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data), info.Mode().Perm()
}

func TestLegacyAppName(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"lokal", "fcode", true},
		{"lokal Dev", "fcode Dev", true},
		{"fcode", "", false},
		{"lokal2", "", false},
		{"other", "", false},
	}
	for _, tc := range cases {
		got, ok := legacyAppName(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("legacyAppName(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestMigrateLegacyConfigFresh(t *testing.T) {
	base := t.TempDir()
	oldDir := filepath.Join(base, "fcode")
	writeTestFile(t, filepath.Join(oldDir, "credentials.json"), `{"environments":[{"environmentId":"e1"}]}`, 0o600)
	writeTestFile(t, filepath.Join(oldDir, "settings.json"), `{"theme":"dark"}`, 0o644)
	writeTestFile(t, filepath.Join(oldDir, "window-state.json"), `{"main":{"width":1200}}`, 0o644)
	writeTestFile(t, filepath.Join(oldDir, "drafts", "drafts.json"), `{"k":"v"}`, 0o640)
	writeTestFile(t, filepath.Join(oldDir, "drafts", "attach", "note.txt"), `hello`, 0o600)
	writeTestFile(t, filepath.Join(oldDir, "unrelated.txt"), `skip`, 0o644)

	migrated, err := migrateLegacyConfig(base, "lokal")
	if err != nil {
		t.Fatal(err)
	}
	if !migrated {
		t.Fatal("expected migration to run")
	}

	newDir := filepath.Join(base, "lokal")
	if got, mode := readTestFile(t, filepath.Join(newDir, "credentials.json")); got != `{"environments":[{"environmentId":"e1"}]}` || mode != 0o600 {
		t.Errorf("credentials = (%q, %o)", got, mode)
	}
	if got, mode := readTestFile(t, filepath.Join(newDir, "settings.json")); got != `{"theme":"dark"}` || mode != 0o644 {
		t.Errorf("settings = (%q, %o)", got, mode)
	}
	if got, mode := readTestFile(t, filepath.Join(newDir, "window-state.json")); got != `{"main":{"width":1200}}` || mode != 0o644 {
		t.Errorf("window-state = (%q, %o)", got, mode)
	}
	if got, mode := readTestFile(t, filepath.Join(newDir, "drafts", "drafts.json")); got != `{"k":"v"}` || mode != 0o640 {
		t.Errorf("drafts.json = (%q, %o)", got, mode)
	}
	if got, mode := readTestFile(t, filepath.Join(newDir, "drafts", "attach", "note.txt")); got != `hello` || mode != 0o600 {
		t.Errorf("drafts attachment = (%q, %o)", got, mode)
	}
	if _, err := os.Stat(filepath.Join(newDir, "unrelated.txt")); !os.IsNotExist(err) {
		t.Errorf("unexpected unrelated file copied: err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(newDir, migrationMarker)); !os.IsNotExist(err) {
		t.Errorf("migration marker left behind: err=%v", err)
	}
	// Old directory must remain intact.
	if got, _ := readTestFile(t, filepath.Join(oldDir, "credentials.json")); got != `{"environments":[{"environmentId":"e1"}]}` {
		t.Errorf("old credentials changed: %q", got)
	}
}

func TestMigrateLegacyConfigDevSuffix(t *testing.T) {
	base := t.TempDir()
	writeTestFile(t, filepath.Join(base, "fcode Dev", "credentials.json"), `{"dev":true}`, 0o600)
	migrated, err := migrateLegacyConfig(base, "lokal Dev")
	if err != nil || !migrated {
		t.Fatalf("migrate dev = (%v, %v), want (true, nil)", migrated, err)
	}
	if got, mode := readTestFile(t, filepath.Join(base, "lokal Dev", "credentials.json")); got != `{"dev":true}` || mode != 0o600 {
		t.Errorf("dev credentials = (%q, %o)", got, mode)
	}
}

func TestMigrateLegacyConfigForcesCredentials0600(t *testing.T) {
	base := t.TempDir()
	writeTestFile(t, filepath.Join(base, "fcode", "credentials.json"), `{"secret":true}`, 0o644)
	if _, err := migrateLegacyConfig(base, "lokal"); err != nil {
		t.Fatal(err)
	}
	if _, mode := readTestFile(t, filepath.Join(base, "lokal", "credentials.json")); mode != 0o600 {
		t.Errorf("credentials mode = %o, want 0600", mode)
	}
}

func TestMigrateLegacyConfigMissingOldDir(t *testing.T) {
	base := t.TempDir()
	migrated, err := migrateLegacyConfig(base, "lokal")
	if err != nil || migrated {
		t.Fatalf("got (%v, %v), want (false, nil)", migrated, err)
	}
	if _, err := os.Stat(filepath.Join(base, "lokal")); !os.IsNotExist(err) {
		t.Errorf("new dir should not be created when old dir is missing: err=%v", err)
	}
}

func TestMigrateLegacyConfigAlreadyMigrated(t *testing.T) {
	base := t.TempDir()
	writeTestFile(t, filepath.Join(base, "fcode", "credentials.json"), `{"old":true}`, 0o600)
	writeTestFile(t, filepath.Join(base, "fcode", "settings.json"), `{"old":true}`, 0o644)
	writeTestFile(t, filepath.Join(base, "lokal", "credentials.json"), `{"new":true}`, 0o600)
	writeTestFile(t, filepath.Join(base, "lokal", "settings.json"), `{"new":true}`, 0o644)

	migrated, err := migrateLegacyConfig(base, "lokal")
	if err != nil || migrated {
		t.Fatalf("got (%v, %v), want (false, nil)", migrated, err)
	}
	if got, _ := readTestFile(t, filepath.Join(base, "lokal", "credentials.json")); got != `{"new":true}` {
		t.Errorf("overwrote new credentials: %q", got)
	}
	if got, _ := readTestFile(t, filepath.Join(base, "lokal", "settings.json")); got != `{"new":true}` {
		t.Errorf("overwrote new settings: %q", got)
	}
}

func TestMigrateLegacyConfigPartialNewConfigNotOverwritten(t *testing.T) {
	base := t.TempDir()
	writeTestFile(t, filepath.Join(base, "fcode", "credentials.json"), `{"old":true}`, 0o600)
	writeTestFile(t, filepath.Join(base, "fcode", "settings.json"), `{"old":true}`, 0o644)
	writeTestFile(t, filepath.Join(base, "lokal", "settings.json"), `{"new":true}`, 0o644)

	migrated, err := migrateLegacyConfig(base, "lokal")
	if err != nil || migrated {
		t.Fatalf("got (%v, %v), want (false, nil)", migrated, err)
	}
	if got, _ := readTestFile(t, filepath.Join(base, "lokal", "settings.json")); got != `{"new":true}` {
		t.Errorf("overwrote new settings: %q", got)
	}
	if _, err := os.Stat(filepath.Join(base, "lokal", "credentials.json")); !os.IsNotExist(err) {
		t.Errorf("copied credentials into existing partial lokal config: err=%v", err)
	}
}

func TestMigrateLegacyConfigExistingEmptyOrLogsOnlyDir(t *testing.T) {
	base := t.TempDir()
	writeTestFile(t, filepath.Join(base, "fcode", "credentials.json"), `{"old":true}`, 0o600)
	writeTestFile(t, filepath.Join(base, "fcode", "settings.json"), `{"old":true}`, 0o644)
	writeTestFile(t, filepath.Join(base, "lokal", "logs", "app.log"), `started`, 0o644)

	migrated, err := migrateLegacyConfig(base, "lokal")
	if err != nil || !migrated {
		t.Fatalf("got (%v, %v), want (true, nil)", migrated, err)
	}
	if got, mode := readTestFile(t, filepath.Join(base, "lokal", "credentials.json")); got != `{"old":true}` || mode != 0o600 {
		t.Errorf("credentials = (%q, %o)", got, mode)
	}
	if got, _ := readTestFile(t, filepath.Join(base, "lokal", "logs", "app.log")); got != `started` {
		t.Errorf("existing log altered: %q", got)
	}
	if _, err := os.Stat(filepath.Join(base, "lokal", migrationMarker)); !os.IsNotExist(err) {
		t.Errorf("marker remained: err=%v", err)
	}
}

func TestMigrateLegacyConfigRepeatedAfterInterruption(t *testing.T) {
	base := t.TempDir()
	oldDir := filepath.Join(base, "fcode")
	newDir := filepath.Join(base, "lokal")
	writeTestFile(t, filepath.Join(oldDir, "settings.json"), `{"theme":"old"}`, 0o644)
	writeTestFile(t, filepath.Join(oldDir, "window-state.json"), `{"main":{"width":900}}`, 0o644)
	writeTestFile(t, filepath.Join(oldDir, "drafts", "drafts.json"), `{"draft":1}`, 0o600)
	writeTestFile(t, filepath.Join(oldDir, "credentials.json"), `{"token":"secret"}`, 0o600)

	// Simulate an interrupted copy into an existing directory: settings.json
	// landed and the marker is still present, while the rest are missing.
	writeTestFile(t, filepath.Join(newDir, migrationMarker), "", 0o600)
	writeTestFile(t, filepath.Join(newDir, "settings.json"), `{"theme":"already-copied"}`, 0o644)

	migrated, err := migrateLegacyConfig(base, "lokal")
	if err != nil || !migrated {
		t.Fatalf("retry = (%v, %v), want (true, nil)", migrated, err)
	}
	if got, _ := readTestFile(t, filepath.Join(newDir, "settings.json")); got != `{"theme":"already-copied"}` {
		t.Errorf("existing file overwritten during retry: %q", got)
	}
	if got, _ := readTestFile(t, filepath.Join(newDir, "window-state.json")); got != `{"main":{"width":900}}` {
		t.Errorf("window-state missing after retry: %q", got)
	}
	if got, mode := readTestFile(t, filepath.Join(newDir, "drafts", "drafts.json")); got != `{"draft":1}` || mode != 0o600 {
		t.Errorf("drafts = (%q, %o)", got, mode)
	}
	if got, mode := readTestFile(t, filepath.Join(newDir, "credentials.json")); got != `{"token":"secret"}` || mode != 0o600 {
		t.Errorf("credentials = (%q, %o)", got, mode)
	}
	if _, err := os.Stat(filepath.Join(newDir, migrationMarker)); !os.IsNotExist(err) {
		t.Errorf("marker remained after retry: err=%v", err)
	}

	// Second run after completion must be a no-op.
	migrated, err = migrateLegacyConfig(base, "lokal")
	if err != nil || migrated {
		t.Fatalf("post-completion run = (%v, %v), want (false, nil)", migrated, err)
	}
}
