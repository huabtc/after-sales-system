package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSaveKeyChangesNothingElse(t *testing.T) {
	for name, c := range map[string]struct{ before, after string }{
		"empty":   {"{\n  \"addr\": \":1\",\n  \"secret_key\": \"\"\n}\n", "{\n  \"addr\": \":1\",\n  \"secret_key\": \"KEY\"\n}\n"},
		"missing": {"{\n  \"addr\": \":1\"\n}\n", "{\n  \"secret_key\": \"KEY\",\n  \"addr\": \":1\"\n}\n"},
	} {
		path := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(path, []byte(c.before), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := saveKey(path, "KEY"); err != nil {
			t.Fatal(name, err)
		}
		got, _ := os.ReadFile(path)
		info, _ := os.Stat(path)
		if string(got) != c.after || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %q, mode %v", name, got, info.Mode())
		}
	}
}

func TestSaveKeyLeavesABrokenFileAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	os.WriteFile(path, []byte(`{`), 0o600)
	if saveKey(path, "KEY") == nil {
		t.Error("no error")
	}
	if got, _ := os.ReadFile(path); string(got) != `{` {
		t.Errorf("changed to %q", got)
	}
}
