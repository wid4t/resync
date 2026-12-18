package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestMCPPiMerge(t *testing.T) {
	dir := t.TempDir()
	models := filepath.Join(dir, "shared", "models.json")
	mcp := filepath.Join(dir, "shared", "mcp.json")
	piModels := filepath.Join(dir, "pi", "models.json")
	piMCP := filepath.Join(dir, "pi", "mcp.json")
	if err := writeJSON(models, Catalog{Version: 1, Providers: []Provider{{Name: "gateway", API: "openai-completions", BaseURL: "https://example.com/v1", Models: []Model{{ID: "test"}}}}}); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(mcp, MCPCatalog{Version: 1, Servers: []MCPServer{
		{Source: "other", Name: "manual", Config: json.RawMessage(`{"command":"manual"}`)},
		{Source: "other", Name: "local", Config: json.RawMessage(`{"command":"npx","args":["-y","test-mcp"],"env":{"TOKEN":"${TEST_TOKEN}"},"enabled":true}`)},
		{Source: "other", Name: "remote", Config: json.RawMessage(`{"url":"https://example.com/mcp","headers":{"Authorization":"Bearer ${TEST_TOKEN}"}}`)},
		{Source: "other", Name: "extension-only", Config: json.RawMessage(`{"settings":{}}`)},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(piMCP), 0700); err != nil {
		t.Fatal(err)
	}
	original := `{
		"otherSetting": true,
		"mcpServers": {
			"existing": {"command": "keep"},
			"local": {"command": "replace"},
		},
	}`
	if err := os.WriteFile(piMCP, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"pi", "--models", models, "--pi-models", piModels, "--pi-mcp", piMCP}, io.Discard); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(piMCP)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		OtherSetting bool                       `json:"otherSetting"`
		Servers      map[string]json.RawMessage `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if !got.OtherSetting || len(got.Servers) != 4 || got.Servers["existing"] == nil {
		t.Fatalf("Pi MCP merge discarded existing settings: %s", data)
	}
	var local struct {
		Command string            `json:"command"`
		Args    []string          `json:"args"`
		Env     map[string]string `json:"env"`
		Enabled *bool             `json:"enabled"`
	}
	if err := json.Unmarshal(got.Servers["local"], &local); err != nil {
		t.Fatal(err)
	}
	if local.Command != "npx" || len(local.Args) != 2 || local.Env["TOKEN"] != "${TEST_TOKEN}" || local.Enabled == nil || *local.Enabled {
		t.Fatalf("wrong Pi stdio server: %+v", local)
	}
	var remote struct {
		URL     string            `json:"url"`
		Headers map[string]string `json:"headers"`
	}
	if err := json.Unmarshal(got.Servers["remote"], &remote); err != nil {
		t.Fatal(err)
	}
	if remote.URL != "https://example.com/mcp" || remote.Headers["Authorization"] != "Bearer ${TEST_TOKEN}" {
		t.Fatalf("wrong Pi HTTP server: %+v", remote)
	}
}

func TestMCPPiInitReplacesServers(t *testing.T) {
	dir := t.TempDir()
	models := filepath.Join(dir, "models.json")
	mcp := filepath.Join(dir, "mcp.json")
	target := filepath.Join(dir, "pi-mcp.json")
	if err := writeJSON(models, Catalog{Version: 1, Providers: []Provider{{Name: "gateway", API: "openai-completions", BaseURL: "https://example.com/v1", Models: []Model{{ID: "test"}}}}}); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(mcp, MCPCatalog{Version: 1, Servers: []MCPServer{{Name: "new", Config: json.RawMessage(`{"command":"npx","enabled":true}`)}}}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte(`{"otherSetting":true,"mcpServers":{"old":{"command":"old"},"new":{"command":"replace","enabled":true}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"pi", "--init", "--models", models, "--pi-models", filepath.Join(dir, "pi-models.json"), "--pi-mcp", target}, io.Discard); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		OtherSetting bool                       `json:"otherSetting"`
		Servers      map[string]json.RawMessage `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &got); err != nil || !got.OtherSetting || len(got.Servers) != 1 || got.Servers["new"] == nil {
		t.Fatalf("Pi --init did not replace MCP servers: %s, %v", data, err)
	}
	var server struct {
		Command string `json:"command"`
		Enabled *bool  `json:"enabled"`
	}
	if err := json.Unmarshal(got.Servers["new"], &server); err != nil || server.Command != "npx" || server.Enabled == nil || *server.Enabled {
		t.Fatalf("Pi --init did not replace server with disabled entry: %s, %v", data, err)
	}
}

func TestMCPNoSharedConfigLeavesPiUnchanged(t *testing.T) {
	dir := t.TempDir()
	pi := filepath.Join(dir, "mcp.json")
	original := []byte(`{"mcpServers":{"existing":{"command":"test"}}}`)
	if err := os.WriteFile(pi, original, 0600); err != nil {
		t.Fatal(err)
	}
	for _, init := range []bool{false, true} {
		if err := toPiMCP(filepath.Join(dir, "missing.json"), pi, init); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(pi)
		if err != nil || string(data) != string(original) {
			t.Fatalf("Pi MCP config changed with init=%t: %s, %v", init, data, err)
		}
	}
}
