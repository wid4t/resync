package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOverwriteExistingTruncates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "models.json")
	if err := os.WriteFile(path, []byte(`{"providers":{"long":{"models":[]}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := overwriteExisting(path, []byte(`{"providers":{}}`)); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `{"providers":{}}` {
		t.Fatalf("expected replaced file without trailing bytes, got %q", data)
	}
}
