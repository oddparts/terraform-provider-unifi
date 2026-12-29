package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInternalWording(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		"index.md":            "Read by go-unifi.\nThe loss is measured over a minute.\n",
		"resources/device.md": "Seconds the thresholds are measured over.\nIt was not measured on 10.6.\n",
		"development/wire.md": "go-unifi measured this.\n",
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	problems, err := internalWording(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 2 {
		t.Errorf("problems = %v, want one in index.md and one in resources/device.md", problems)
	}
}
