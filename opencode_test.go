package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestToOpenCodeInitAndMerge(t *testing.T) {
	dir := t.TempDir()
	modelsPath := filepath.Join(dir, "shared", "models.json")
	mcpPath := filepath.Join(dir, "shared", "mcp.json")
	configPath := filepath.Join(dir, "opencode.jsonc")
	models := Catalog{Version: 1, Providers: []Provider{
		{Source: "zed", Name: "gateway", API: "openai-completions", BaseURL: "https://gateway.example/v1", APIKey: "$GATEWAY_API_KEY", Models: []Model{{ID: "coder", Name: "Coder", ContextWindow: 128000, MaxTokens: 16000, Input: []string{"text", "image"}}}},
		{Source: "other", Name: "responses", API: "openai-responses", BaseURL: "https://responses.example/v1", Models: []Model{{ID: "reasoner", Reasoning: true}}},
		{Source: "other", Name: "anthropic-gateway", API: "anthropic-messages", BaseURL: "https://anthropic.example/v1", Models: []Model{{ID: "claude"}}},
	}}
	if err := writeJSON(modelsPath, models); err != nil {
		t.Fatal(err)
	}
	mcp := MCPCatalog{Version: 1, Servers: []MCPServer{
		{Source: "zed", Name: "local", Config: json.RawMessage(`{"command":"npx","args":["-y","test"],"env":{"TOKEN":"${TEST_TOKEN}"},"enabled":false}`)},
		{Source: "zed", Name: "remote", Config: json.RawMessage(`{"url":"https://example.com/mcp","headers":{"Authorization":"Bearer ${TEST_TOKEN}"}}`)},
		{Source: "zed", Name: "extension-only", Config: json.RawMessage(`{"settings":{}}`)},
	}}
	if err := writeJSON(mcpPath, mcp); err != nil {
		t.Fatal(err)
	}
	original := `{
		// Existing non-provider settings survive --init; MCP servers are replaced.
		"theme": "dark",
		"providers": {"old":{"package":"old"}},
		"mcp": {"timeout":{"startup":10000},"servers":{"existing":{"type":"remote","url":"https://existing.example/mcp"}}},
	}`
	if err := os.WriteFile(configPath, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"opencode", "--init", "--models", modelsPath, "--opencode-config", configPath}, io.Discard); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Schema    string                     `json:"$schema"`
		Theme     string                     `json:"theme"`
		Providers map[string]json.RawMessage `json:"providers"`
		MCP       struct {
			Timeout map[string]int             `json:"timeout"`
			Servers map[string]json.RawMessage `json:"servers"`
		} `json:"mcp"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	if config.Schema != "https://opencode.ai/config.json" || config.Theme != "dark" || len(config.Providers) != 3 || config.Providers["old"] != nil || config.Providers["gateway"] == nil || config.Providers["sync-gateway"] != nil {
		t.Fatalf("--init did not replace providers or preserve settings: %s", data)
	}
	if config.MCP.Timeout["startup"] != 10000 || len(config.MCP.Servers) != 2 || config.MCP.Servers["existing"] != nil || config.MCP.Servers["extension-only"] != nil {
		t.Fatalf("MCP init did not replace servers or preserve timeout: %s", data)
	}
	var provider struct {
		Package  string            `json:"package"`
		Env      []string          `json:"env"`
		Settings map[string]string `json:"settings"`
		Models   map[string]struct {
			ModelID      string                     `json:"modelID"`
			Limit        map[string]int             `json:"limit"`
			Capabilities map[string]json.RawMessage `json:"capabilities"`
		} `json:"models"`
	}
	if err := json.Unmarshal(config.Providers["gateway"], &provider); err != nil {
		t.Fatal(err)
	}
	if provider.Package != "@opencode/ai/providers/openai-compatible" || len(provider.Env) != 1 || provider.Env[0] != "GATEWAY_API_KEY" || provider.Settings["apiKey"] != "{env:GATEWAY_API_KEY}" || provider.Models["coder"].ModelID != "coder" || provider.Models["coder"].Limit["context"] != 128000 || provider.Models["coder"].Limit["output"] != 16000 {
		t.Fatalf("OpenCode provider mapping incorrect: %+v", provider)
	}
	var remote struct {
		Type    string            `json:"type"`
		OAuth   *bool             `json:"oauth"`
		Headers map[string]string `json:"headers"`
	}
	if err := json.Unmarshal(config.MCP.Servers["remote"], &remote); err != nil {
		t.Fatal(err)
	}
	if remote.Type != "remote" || remote.OAuth == nil || *remote.OAuth || remote.Headers["Authorization"] != "Bearer {env:TEST_TOKEN}" {
		t.Fatalf("OpenCode remote MCP mapping incorrect: %+v", remote)
	}
	var local struct {
		Type        string            `json:"type"`
		Command     []string          `json:"command"`
		Environment map[string]string `json:"environment"`
		Disabled    bool              `json:"disabled"`
	}
	if err := json.Unmarshal(config.MCP.Servers["local"], &local); err != nil {
		t.Fatal(err)
	}
	if local.Type != "local" || len(local.Command) != 3 || local.Command[0] != "npx" || local.Environment["TOKEN"] != "{env:TEST_TOKEN}" || !local.Disabled {
		t.Fatalf("OpenCode local MCP mapping incorrect: %+v", local)
	}
	if err := run([]string{"opencode", "--models", modelsPath, "--opencode-config", configPath}, io.Discard); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(configPath)
	if err != nil || !json.Valid(data) {
		t.Fatalf("merge produced invalid config: %s, %v", data, err)
	}
	if err := json.Unmarshal(data, &config); err != nil || len(config.MCP.Servers) != 2 {
		t.Fatalf("merge produced unexpected MCP servers: %s, %v", data, err)
	}
}

func TestToOpenCodeWithoutInitPreservesOtherProviders(t *testing.T) {
	dir := t.TempDir()
	models := filepath.Join(dir, "models.json")
	config := filepath.Join(dir, "opencode.json")
	if err := writeJSON(models, Catalog{Version: 1, Providers: []Provider{{Name: "new", API: "anthropic-messages", BaseURL: "https://example.com", Models: []Model{{ID: "test"}}}}}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, []byte(`{"providers":{"old":{"models":{"old":{}}}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"opencode", "--models", models, "--mcp", filepath.Join(dir, "missing-mcp.json"), "--opencode-config", config}, io.Discard); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Providers map[string]json.RawMessage `json:"providers"`
	}
	if err := json.Unmarshal(data, &got); err != nil || len(got.Providers) != 2 {
		t.Fatalf("existing providers not preserved: %s, %v", data, err)
	}
}
