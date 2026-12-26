package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCrushSyncMergeAndInit(t *testing.T) {
	for _, init := range []bool{false, true} {
		name := "merge"
		if init {
			name = "init"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			modelsPath := filepath.Join(dir, "models.json")
			mcpPath := filepath.Join(dir, "mcp.json")
			configPath := filepath.Join(dir, "crush.json")
			models := Catalog{Version: 1, Providers: []Provider{
				{Name: "gateway", API: "openai-responses", BaseURL: "https://example.com/v1", APIKey: "$TEST_KEY", Models: []Model{
					{ID: "gpt", Name: "GPT", ContextWindow: 100000, MaxTokens: 4096, Input: []string{"text", "image"}, Reasoning: true},
				}},
				{Name: "anthropic", API: "anthropic-messages", BaseURL: "https://api.example.com/provider/v1", Models: []Model{
					{ID: "claude", ContextWindow: 200000, MaxTokens: 8192},
				}},
				{Name: "anthropic-unversioned", API: "anthropic-messages", BaseURL: "https://api.example.com/provider", Models: []Model{
					{ID: "claude", ContextWindow: 200000, MaxTokens: 8192},
				}},
			}}
			if err := writeJSON(modelsPath, models); err != nil {
				t.Fatal(err)
			}
			mcp := MCPCatalog{Version: 1, Servers: []MCPServer{
				{Name: "local", Config: json.RawMessage(`{"command":"npx","args":["-y","server"],"env":{"TOKEN":"${TOKEN}"},"enabled":false}`)},
				{Name: "remote", Config: json.RawMessage(`{"url":"https://example.com/mcp","headers":{"Authorization":"Bearer $TOKEN"}}`)},
				{Name: "extension", Config: json.RawMessage(`{"extension":"only"}`)},
			}}
			if err := writeJSON(mcpPath, mcp); err != nil {
				t.Fatal(err)
			}
			original := `{"options":{"debug":true},"providers":{"old":{"type":"completions"},"gateway":{"type":"legacy"},"sync-gateway":{"type":"messages","models":[{"id":"gpt","pricing":{"input":3,"output":9}}]}},"mcp":{"old":{"type":"stdio"},"local":{"type":"stdio"}}}`
			if err := os.WriteFile(configPath, []byte(original), 0600); err != nil {
				t.Fatal(err)
			}
			args := []string{"crush", "--models", modelsPath, "--crush-config", configPath}
			if init {
				args = append(args, "--init")
			}
			if err := run(args, os.Stdout); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(configPath)
			if err != nil {
				t.Fatal(err)
			}
			var got struct {
				Options   map[string]any `json:"options"`
				Providers map[string]struct {
					ID      string `json:"id"`
					Name    string `json:"name"`
					Type    string `json:"type"`
					APIKey  string `json:"api_key"`
					BaseURL string `json:"base_url"`
					Models  []struct {
						ID               string            `json:"id"`
						ContextWindow    int               `json:"context_window"`
						DefaultMaxTokens int               `json:"default_max_tokens"`
						Pricing          map[string]int    `json:"pricing"`
						Capabilities     map[string]bool   `json:"capabilities"`
						Reasoning        map[string]string `json:"reasoning"`
					} `json:"models"`
				} `json:"providers"`
				MCP map[string]struct {
					Type     string `json:"type"`
					Command  string `json:"command"`
					URL      string `json:"url"`
					Disabled bool   `json:"disabled"`
				} `json:"mcp"`
			}
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatal(err)
			}
			p := got.Providers["sync-gateway"]
			wantPrice := 3
			if init {
				wantPrice = 0
			}
			if got.Options["debug"] != true || p.ID != "sync-gateway" || p.Name != "sync-gateway" || p.Type != "responses" || p.APIKey != "$TEST_KEY" || p.BaseURL != "https://example.com/v1" ||
				got.Providers["sync-anthropic"].BaseURL != "https://api.example.com/provider" ||
				got.Providers["sync-anthropic-unversioned"].BaseURL != "https://api.example.com/provider" || len(p.Models) != 1 ||
				p.Models[0].ID != "gpt" || p.Models[0].ContextWindow != 100000 || p.Models[0].DefaultMaxTokens != 4096 || p.Models[0].Pricing["input"] != wantPrice ||
				!p.Models[0].Capabilities["vision"] || p.Models[0].Reasoning["thinking"] != "toggleable" ||
				got.MCP["local"].Type != "stdio" || got.MCP["local"].Command != "npx" || !got.MCP["local"].Disabled ||
				got.MCP["remote"].Type != "http" || got.MCP["remote"].URL != "https://example.com/mcp" {
				t.Fatalf("incorrect Crush config: %s", data)
			}
			if _, exists := got.MCP["extension"]; exists {
				t.Fatalf("extension-only MCP should be skipped: %s", data)
			}
			if legacy, exists := got.Providers["gateway"]; exists == init || (exists && legacy.Type != "legacy") {
				t.Fatalf("legacy provider changed: %s", data)
			}
			_, oldProvider := got.Providers["old"]
			_, oldMCP := got.MCP["old"]
			if oldProvider == init || oldMCP == init {
				t.Fatalf("wrong merge/init behavior: %s", data)
			}
		})
	}
}

func TestCrushInvalidCatalogDoesNotOverwriteConfig(t *testing.T) {
	dir := t.TempDir()
	modelsPath := filepath.Join(dir, "models.json")
	configPath := filepath.Join(dir, "crush.json")
	if err := writeJSON(modelsPath, Catalog{Version: 1, Providers: []Provider{{Name: "incomplete", API: "openai-completions", BaseURL: "https://example.com/v1", Models: []Model{{ID: "missing-limits"}}}}}); err != nil {
		t.Fatal(err)
	}
	original := []byte(`{"options":{"debug":true}}`)
	if err := os.WriteFile(configPath, original, 0600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"crush", "--models", modelsPath, "--crush-config", configPath, "--init"}, os.Stdout); err == nil || !strings.Contains(err.Error(), "no Crush-compatible models") {
		t.Fatalf("expected missing limits error, got %v", err)
	}
	data, err := os.ReadFile(configPath)
	if err != nil || string(data) != string(original) {
		t.Fatalf("config changed after invalid catalog: %s, %v", data, err)
	}
}
