package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSaveAndLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new", "config.json")
	if c, err := Load(path); err != nil || c != (Config{}) {
		t.Fatalf("missing file: %+v, %v", c, err)
	}
	want := Config{DefaultPlanID: "id", DefaultPlanName: "Home", ReadOnly: true}
	for range 2 { // the second save replaces an existing file
		if err := Save(path, want); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := Load(path); err != nil || got != want {
		t.Errorf("Load = %+v, %v", got, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("permissions = %v", info.Mode().Perm())
	}
}

// A damaged file must stop the program, not turn read-only mode off.
func TestDamagedFileIsAnError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	for _, content := range []string{"", "{", `{"read_only":"yes"}`} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if c, err := Load(path); err == nil {
			t.Errorf("Load(%q) = %+v; want an error", content, c)
		}
	}
}
