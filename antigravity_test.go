package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"resync/to/antigravity"
)

func TestToAntigravityMergeAndInit(t *testing.T) {
	dir := t.TempDir()
	mcpPath := filepath.Join(dir, "shared", "mcp.json")
	configPath := filepath.Join(dir, "agy", "mcp_config.json")
	catalog := MCPCatalog{Version: 1, Servers: []MCPServer{
		{Source: "zed", Name: "local", Config: json.RawMessage(`{"command":"npx","args":["-y","tool"],"env":{"TOKEN":"${TOKEN}"},"enabled":false,"timeout":600}`)},
		{Source: "zed", Name: "remote", Config: json.RawMessage(`{"url":"https://example.com/mcp","headers":{"Authorization":"Bearer ${TOKEN}"}}`)},
		{Source: "zed", Name: "extension-only", Config: json.RawMessage(`{"settings":{}}`)},
	}}
	if err := writeJSON(mcpPath, catalog); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(configPath), 0700); err != nil {
		t.Fatal(err)
	}
	original := `{"otherSetting":true,"mcpServers":{"existing":{"command":"keep"},"local":{"command":"replace"}}}`
	if err := os.WriteFile(configPath, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"to", "agy", "--mcp", mcpPath, "--agy-mcp", configPath}, io.Discard); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		OtherSetting bool                       `json:"otherSetting"`
		Servers      map[string]json.RawMessage `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &got); err != nil || !got.OtherSetting || len(got.Servers) != 3 {
		t.Fatalf("Antigravity merge lost settings or servers: %s, %v", data, err)
	}
	var local struct {
		Command        string            `json:"command"`
		Args           []string          `json:"args"`
		Env            map[string]string `json:"env"`
		Disabled       bool              `json:"disabled"`
		TimeoutSeconds int               `json:"timeoutSeconds"`
	}
	if err := json.Unmarshal(got.Servers["local"], &local); err != nil {
		t.Fatal(err)
	}
	if local.Command != "npx" || len(local.Args) != 2 || local.Env["TOKEN"] != "${TOKEN}" || !local.Disabled || local.TimeoutSeconds != 600 {
		t.Fatalf("wrong local MCP mapping: %+v", local)
	}
	var remote struct {
		ServerURL string            `json:"serverUrl"`
		Headers   map[string]string `json:"headers"`
	}
	if err := json.Unmarshal(got.Servers["remote"], &remote); err != nil {
		t.Fatal(err)
	}
	if remote.ServerURL != "https://example.com/mcp" || remote.Headers["Authorization"] != "Bearer ${TOKEN}" {
		t.Fatalf("wrong remote MCP mapping: %+v", remote)
	}
	if err := run([]string{"to", "agy", "--init", "--mcp", mcpPath, "--agy-mcp", configPath}, io.Discard); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	got.Servers = nil
	if err := json.Unmarshal(data, &got); err != nil || len(got.Servers) != 2 || strings.Contains(string(data), "existing") || strings.Contains(string(data), "otherSetting") {
		t.Fatalf("--init retained old MCP config: %s, %v", data, err)
	}
}

func TestToAntigravityRejectsEmptyCatalogWithoutChangingTarget(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "mcp_config.json")
	original := []byte(`{"mcpServers":{"existing":{"command":"keep"}}}`)
	if err := os.WriteFile(config, original, 0600); err != nil {
		t.Fatal(err)
	}
	if err := antigravity.Sync(filepath.Join(dir, "missing.json"), config, true); err == nil {
		t.Fatal("expected error for missing shared MCP servers")
	}
	data, err := os.ReadFile(config)
	if err != nil || string(data) != string(original) {
		t.Fatalf("target changed on failed import: %s, %v", data, err)
	}
}
