package testkit

import (
	"flag"
	"os"
	"path/filepath"
)

// Update is set by `go test ./... -update` and makes Golden rewrite files.
// Every test package must import testkit so the flag exists in its binary.
var Update = flag.Bool("update", false, "rewrite golden files")

// Golden compares got with the file at path. With -update it writes the file.
func Golden(t TB, path, got string) {
	t.Helper()
	if *Update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("golden: %v", err)
			return
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatalf("golden: %v", err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Errorf("golden: %v (run `go test ./... -update` to create it)", err)
		return
	}
	if string(want) != got {
		t.Errorf("screen differs from %s (run `go test ./... -update` if the change is intended)\n--- want\n%s\n--- got\n%s", path, want, got)
	}
}
