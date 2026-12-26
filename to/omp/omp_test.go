package omp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestSyncModelsMergeAndInit(t *testing.T) {
	for _, init := range []bool{false, true} {
		t.Run(map[bool]string{false: "merge", true: "init"}[init], func(t *testing.T) {
			dir := t.TempDir()
			catalog, dest := filepath.Join(dir, "catalog.json"), filepath.Join(dir, "models.yml")
			write(t, catalog, `{"version":1,"providers":[{"name":"lab","api":"openai-completions","baseUrl":"http://localhost/v1","models":[{"id":"model"}]}]}`)
			write(t, dest, "other: keep\nproviders:\n  old:\n    baseUrl: https://example.com\n")
			if err := SyncModels(catalog, dest, init); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(dest)
			if err != nil {
				t.Fatal(err)
			}
			var got map[string]any
			if err := yaml.Unmarshal(data, &got); err != nil {
				t.Fatal(err)
			}
			providers := got["providers"].(map[string]any)
			lab := providers["sync-lab"].(map[string]any)
			if lab["auth"] != "none" {
				t.Fatalf("missing keyless auth: %v", lab)
			}
			if _, ok := providers["old"]; ok == init {
				t.Fatalf("unexpected old provider: %v", providers)
			}
			if _, ok := got["other"]; ok == init {
				t.Fatalf("unexpected unrelated setting: %v", got)
			}
		})
	}
}

func TestSyncMCPMergeStatusAndInit(t *testing.T) {
	for _, tc := range []struct {
		name                         string
		init, preserve, enabled, old bool
	}{
		{"merge", false, false, false, true},
		{"preserve", false, true, true, true},
		{"init", true, true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			catalog, dest := filepath.Join(dir, "catalog.json"), filepath.Join(dir, "mcp.json")
			write(t, catalog, `{"version":1,"servers":[{"name":"remote","config":{"url":"https://example.com"}}]}`)
			write(t, dest, `{"other":true,"mcpServers":{"remote":{"enabled":true,"command":"old"},"old":{"command":"old"}}}`)
			if err := SyncMCP(catalog, dest, tc.init, tc.preserve); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(dest)
			if err != nil {
				t.Fatal(err)
			}
			var got struct {
				Other   bool                      `json:"other"`
				Servers map[string]map[string]any `json:"mcpServers"`
			}
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatal(err)
			}
			if !got.Other || got.Servers["remote"]["enabled"] != tc.enabled || got.Servers["remote"]["type"] != "http" {
				t.Fatalf("unexpected config: %s", data)
			}
			if _, ok := got.Servers["old"]; ok != tc.old {
				t.Fatalf("unexpected old server: %s", data)
			}
		})
	}
}

func write(t *testing.T, path, value string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
}
