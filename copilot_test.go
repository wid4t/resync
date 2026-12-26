package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"

	copilot "resync/to/copilot"
)

func copilotWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func copilotRead(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]any
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func copilotCatalogs(t *testing.T, dir string) (string, string) {
	t.Helper()
	models, mcp := filepath.Join(dir, "models.json"), filepath.Join(dir, "mcp.json")
	if err := writeJSON(models, Catalog{Version: 1, Providers: []Provider{{Name: "gateway", API: "openai-responses", BaseURL: "https://example.com/v1", APIKey: "$TEST_KEY", Models: []Model{{ID: "model", Name: "Model", ContextWindow: 128000, MaxTokens: 4096, Input: []string{"image"}}}}}}); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(mcp, MCPCatalog{Version: 1, Servers: []MCPServer{{Name: "active", Config: json.RawMessage(`{"command":"npx","args":["server"]}`)}, {Name: "new", Config: json.RawMessage(`{"url":"https://example.com/mcp"}`)}}}); err != nil {
		t.Fatal(err)
	}
	return models, mcp
}

func TestCopilotSyncMergeInitAndStatus(t *testing.T) {
	for _, tc := range []struct {
		name                           string
		init, preserve, activeDisabled bool
	}{{"merge-preserve", false, true, false}, {"merge-disable", false, false, true}, {"init", true, true, true}} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			models, mcp := copilotCatalogs(t, dir)
			providers, servers, settings := filepath.Join(dir, "providers.json"), filepath.Join(dir, "mcp-config.json"), filepath.Join(dir, "settings.json")
			copilotWrite(t, providers, `{"extra":true,"providers":[{"name":"sync-gateway","apiKey":"old","custom":true},{"name":"gateway","legacy":true},{"name":"old"}],"models":[{"provider":"sync-gateway","id":"model","custom":true},{"provider":"gateway","id":"model","legacy":true},{"provider":"old","id":"old"}]}`)
			copilotWrite(t, servers, `{"extra":true,"mcpServers":{"active":{"command":"old"},"old":{"command":"old"}}}`)
			copilotWrite(t, settings, `{"extra":true,"disabledMcpServers":["other"]}`)
			if err := copilot.Sync(models, mcp, providers, servers, settings, tc.init, tc.preserve); err != nil {
				t.Fatal(err)
			}
			registry := copilotRead(t, providers)
			ps := registry["providers"].([]any)
			ms := registry["models"].([]any)
			if registry["extra"] != true || len(ps) != 1+2*boolInt(!tc.init) || len(ms) != 1+2*boolInt(!tc.init) {
				t.Fatalf("registry merge/init: %#v", registry)
			}
			var p, m map[string]any
			for _, item := range ps {
				v := item.(map[string]any)
				if v["name"] == "sync-gateway" {
					p = v
				}
			}
			for _, item := range ms {
				v := item.(map[string]any)
				if v["provider"] == "sync-gateway" && v["id"] == "model" {
					m = v
				}
			}
			if p == nil || p["type"] != "openai" || p["wireApi"] != "responses" || p["baseUrl"] != "https://example.com/v1" || p["apiKey"] != nil || !strings.Contains(p["apiKeyCommand"].(string), "TEST_KEY") || (p["custom"] == true) == tc.init {
				t.Fatalf("mapped provider: %#v", p)
			}
			if m == nil || m["provider"] != "sync-gateway" || m["maxContextWindowTokens"] != float64(128000) || m["maxOutputTokens"] != float64(4096) || (m["custom"] == true) == tc.init {
				t.Fatalf("mapped model: %#v", m)
			}
			caps := m["capabilities"].(map[string]any)["supports"].(map[string]any)
			if caps["vision"] != true {
				t.Fatalf("vision: %#v", m)
			}
			config := copilotRead(t, servers)
			entries := config["mcpServers"].(map[string]any)
			if config["extra"] != true || (entries["old"] != nil) == tc.init || entries["active"].(map[string]any)["command"] != "npx" || entries["new"].(map[string]any)["type"] != "http" {
				t.Fatalf("MCP merge/init: %#v", config)
			}
			status := copilotRead(t, settings)
			disabled := status["disabledMcpServers"].([]any)
			found := map[string]bool{}
			for _, v := range disabled {
				found[v.(string)] = true
			}
			if status["extra"] != true || !found["other"] || !found["new"] || found["active"] != tc.activeDisabled {
				t.Fatalf("MCP status: %#v", status)
			}
		})
	}
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func TestCopilotMalformedConfigDoesNotWrite(t *testing.T) {
	dir := t.TempDir()
	models, mcp := copilotCatalogs(t, dir)
	providers, servers, settings := filepath.Join(dir, "providers.json"), filepath.Join(dir, "mcp-config.json"), filepath.Join(dir, "settings.json")
	original := `{"providers":"invalid"}`
	copilotWrite(t, providers, original)
	copilotWrite(t, servers, `{}`)
	copilotWrite(t, settings, `{}`)
	if err := copilot.Sync(models, mcp, providers, servers, settings, true, false); err == nil {
		t.Fatal("expected malformed providers error")
	}
	for path, want := range map[string]string{providers: original, servers: `{}`, settings: `{}`} {
		data, err := os.ReadFile(path)
		if err != nil || string(data) != want {
			t.Fatalf("%s changed: %s, %v", path, data, err)
		}
	}
}

func TestCopilotCLIPaths(t *testing.T) {
	for _, tc := range []struct {
		name               string
		override, explicit bool
	}{{"home", false, false}, {"providers-env", true, false}, {"flags", true, true}} {
		t.Run(tc.name, func(t *testing.T) {
			home := isolatedHome(t)
			dir := t.TempDir()
			models, mcp := copilotCatalogs(t, dir)
			copilotHome := filepath.Join(home, "custom-copilot")
			t.Setenv("COPILOT_HOME", copilotHome)
			t.Setenv("COPILOT_PROVIDERS_CONFIG", "")
			providers, servers, settings := filepath.Join(copilotHome, "providers.json"), filepath.Join(copilotHome, "mcp-config.json"), filepath.Join(copilotHome, "settings.json")
			if tc.override {
				providers = filepath.Join(home, "override", "providers.json")
				t.Setenv("COPILOT_PROVIDERS_CONFIG", providers)
			}
			args := []string{"copilot", "--models", models}
			if tc.explicit {
				providers, servers, settings = filepath.Join(dir, "explicit-providers.json"), filepath.Join(dir, "explicit-mcp.json"), filepath.Join(dir, "explicit-settings.json")
				args = append(args, "--mcp", mcp, "--copilot-providers", providers, "--copilot-mcp", servers, "--copilot-settings", settings, "--init")
			}
			if err := run(args, &bytes.Buffer{}); err != nil {
				t.Fatal(err)
			}
			for _, path := range []string{providers, servers, settings} {
				if _, err := os.Stat(path); err != nil {
					t.Errorf("missing %s: %v", path, err)
				}
			}
		})
	}
}

func TestBatchSyncCodexAndCopilot(t *testing.T) {
	for _, tc := range []struct {
		name       string
		args       []string
		auto, init bool
	}{
		{"auto", []string{"auto"}, true, false},
		{"auto-init", []string{"auto", "--init"}, true, true},
		{"all", []string{"--all"}, false, false},
		{"all-init", []string{"--all", "--init"}, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := isolatedHome(t)
			t.Setenv("COPILOT_HOME", filepath.Join(home, ".copilot"))
			t.Setenv("COPILOT_PROVIDERS_CONFIG", "")
			source := filepath.Join(home, ".config", "opencode", "opencode.json")
			copilotWrite(t, source, `{"providers":{"gateway":{"package":"@opencode/ai/providers/openai-compatible/responses","settings":{"baseURL":"https://example.com/v1"},"models":{"model":{"limit":{"context":128000,"output":4096}}}}},"mcp":{"servers":{"active":{"type":"local","command":["npx"]}}}}`)
			if !tc.auto {
				copilotCatalogs(t, filepath.Join(home, ".config", "resync"))
			}
			codexPath := filepath.Join(home, ".codex", "config.toml")
			copilotWrite(t, codexPath, "[mcp_servers.active]\ncommand = 'old'\nenabled = true\n[mcp_servers.old]\ncommand = 'old'\n")
			providers, servers, settings := filepath.Join(home, ".copilot", "providers.json"), filepath.Join(home, ".copilot", "mcp-config.json"), filepath.Join(home, ".copilot", "settings.json")
			copilotWrite(t, providers, `{"providers":[{"name":"old"}],"models":[{"provider":"old","id":"old"}]}`)
			copilotWrite(t, servers, `{"mcpServers":{"active":{"command":"old"},"old":{"command":"old"}}}`)
			copilotWrite(t, settings, `{"disabledMcpServers":[]}`)
			if err := run(tc.args, &bytes.Buffer{}); err != nil {
				t.Fatal(err)
			}
			var codex struct {
				ModelProvider string `toml:"model_provider"`
				Servers       map[string]struct {
					Command string `toml:"command"`
					Enabled *bool  `toml:"enabled"`
				} `toml:"mcp_servers"`
			}
			if _, err := toml.DecodeFile(codexPath, &codex); err != nil {
				t.Fatal(err)
			}
			preserve := tc.auto && !tc.init
			active := codex.Servers["active"]
			_, hasOld := codex.Servers["old"]
			if codex.ModelProvider != "sync-gateway" || active.Command != "npx" || active.Enabled == nil || *active.Enabled != preserve || hasOld == tc.init {
				t.Fatalf("Codex batch sync: %#v", codex)
			}
			registry := copilotRead(t, providers)
			ps := registry["providers"].([]any)
			if len(ps) != 1+boolInt(!tc.init) {
				t.Fatalf("Copilot batch registry: %#v", registry)
			}
			config := copilotRead(t, servers)
			entries := config["mcpServers"].(map[string]any)
			if entries["active"].(map[string]any)["command"] != "npx" || (entries["old"] != nil) == tc.init {
				t.Fatalf("Copilot batch MCP: %#v", config)
			}
			disabled := copilotRead(t, settings)["disabledMcpServers"].([]any)
			found := false
			for _, v := range disabled {
				if v == "active" {
					found = true
				}
			}
			if found == preserve {
				t.Fatalf("Copilot batch MCP status: %#v", disabled)
			}
		})
	}
}
