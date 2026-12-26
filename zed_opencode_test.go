package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFromOpenCodeReplacesMatchingLegacyZedMCP(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "opencode.json")
	models := filepath.Join(dir, "models.json")
	mcp := filepath.Join(dir, "mcp.json")
	if err := os.WriteFile(config, []byte(`{"mcp":{"servers":{"figcraft":{"type":"local","command":["npx","figcraft"]}}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(mcp, MCPCatalog{Version: 1, Servers: []MCPServer{
		{Source: "zed", Name: "figcraft", Config: json.RawMessage(`{"command":"old"}`)},
		{Source: "zed", Name: "old-only", Config: json.RawMessage(`{"command":"keep"}`)},
		{Source: "manual", Name: "manual", Config: json.RawMessage(`{"command":"manual"}`)},
	}}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := run([]string{"get", "--opencode-config", config, "--models", models, "--mcp", mcp}, io.Discard); err != nil {
			t.Fatal(err)
		}
		catalog, err := readMCPCatalog(mcp)
		if err != nil || len(catalog.Servers) != 3 {
			t.Fatalf("unexpected MCP servers after import: %+v, %v", catalog, err)
		}
		sources := map[string]string{}
		for _, server := range catalog.Servers {
			sources[server.Name] = server.Source
			if server.Name == "figcraft" && !strings.Contains(string(server.Config), "figcraft") {
				t.Fatalf("OpenCode server did not replace legacy entry: %+v", server)
			}
		}
		if sources["figcraft"] != "opencode" || sources["old-only"] != "zed" || sources["manual"] != "manual" {
			t.Fatalf("wrong MCP ownership after import: %+v", sources)
		}
	}
}

func TestFromOpenCodeRejectsUnrelatedMCPNameCollision(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "opencode.json")
	mcp := filepath.Join(dir, "mcp.json")
	if err := os.WriteFile(config, []byte(`{"mcp":{"servers":{"figcraft":{"type":"local","command":["npx"]}}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(mcp, MCPCatalog{Version: 1, Servers: []MCPServer{{Source: "manual", Name: "figcraft", Config: json.RawMessage(`{"command":"keep"}`)}}}); err != nil {
		t.Fatal(err)
	}
	err := run([]string{"get", "--opencode-config", config, "--models", filepath.Join(dir, "models.json"), "--mcp", mcp}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), `duplicate or empty MCP server name "figcraft"`) {
		t.Fatalf("expected conflicting MCP server error, got %v", err)
	}
}

func TestFromOpenCodePreservesProviderNameAcrossExports(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source.json")
	models := filepath.Join(dir, "models.json")
	if err := os.WriteFile(source, []byte(`{"providers":{"gateway":{"package":"@opencode/ai/providers/openai-compatible","settings":{"baseURL":"https://example.com/v1"},"models":{"test":{"limit":{"context":128000}}}}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"get", "--opencode-config", source, "--models", models}, io.Discard); err != nil {
		t.Fatal(err)
	}
	catalog, err := readCatalog(models)
	if err != nil || len(catalog.Providers) != 1 || catalog.Providers[0].Name != "gateway" || catalog.Providers[0].Source != "opencode" {
		t.Fatalf("import changed provider name or source: %+v, %v", catalog, err)
	}
	for _, destination := range []string{"pi", "opencode", "zed"} {
		t.Run(destination, func(t *testing.T) {
			output := filepath.Join(dir, destination+".json")
			flag := map[string]string{"pi": "--pi-models", "opencode": "--opencode-config", "zed": "--settings"}[destination]
			if err := run([]string{destination, "--models", models, flag, output}, io.Discard); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(output)
			if err != nil {
				t.Fatal(err)
			}
			var result struct {
				Providers map[string]json.RawMessage `json:"providers"`
				Models    struct {
					OpenAI map[string]json.RawMessage `json:"openai_compatible"`
				} `json:"language_models"`
			}
			if err := json.Unmarshal(data, &result); err != nil {
				t.Fatal(err)
			}
			providers := result.Providers
			if destination == "zed" {
				providers = result.Models.OpenAI
			}
			if len(providers) != 1 || providers["gateway"] == nil {
				t.Fatalf("%s changed provider name: %s", destination, data)
			}
		})
	}
}

func TestFromOpenCodeRejectsProviderNameCollision(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "opencode.json")
	models := filepath.Join(dir, "models.json")
	if err := os.WriteFile(config, []byte(`{"providers":{"gateway":{"package":"@opencode/ai/providers/openai-compatible","settings":{"baseURL":"https://example.com/v1"},"models":{"test":{}}}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(models, Catalog{Version: 1, Providers: []Provider{{Source: "manual", Name: "gateway", API: "openai-completions", BaseURL: "https://keep.example", Models: []Model{{ID: "keep"}}}}}); err != nil {
		t.Fatal(err)
	}
	err := run([]string{"get", "--opencode-config", config, "--models", models}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), `duplicate provider name "gateway"`) {
		t.Fatalf("expected provider name collision, got %v", err)
	}
}

func TestFromOpenCodeToZedInit(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "opencode.jsonc")
	modelsPath := filepath.Join(dir, "shared", "models.json")
	mcpPath := filepath.Join(dir, "shared", "mcp.json")
	settingsPath := filepath.Join(dir, "settings.json")
	config := `{
		// OpenCode V2 custom providers
		"providers": {
			"gateway": {"package":"@opencode/ai/providers/openai-compatible/responses", "settings":{"baseURL":"https://example.com/v1", "apiKey":"{env:TEST_GATEWAY_KEY}"}, "models":{"reasoner":{"modelID":"reasoner", "name":"Reasoner", "limit":{"context":128000,"output":8000}, "capabilities":{"input":["text","image"],"reasoning":{"supported":true}}}}},
			"built-in": {"package":"@other/provider", "models":{}},
		},
		"mcp": {"servers":{"tool":{"type":"local","command":["npx","tool"],"environment":{"KEY":"{env:TEST_GATEWAY_KEY}"}}}},
	}`
	if err := os.WriteFile(configPath, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(modelsPath, Catalog{Version: 1, Providers: []Provider{{Source: "other", Name: "keep", API: "anthropic-messages", BaseURL: "https://keep.example", Models: []Model{{ID: "keep", ContextWindow: 100, Input: []string{"text", "image"}}}}}}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"get", "--opencode-config", configPath, "--models", modelsPath}, io.Discard); err != nil {
		t.Fatal(err)
	}
	catalog, err := readCatalog(modelsPath)
	if err != nil || len(catalog.Providers) != 2 {
		t.Fatalf("unexpected imported providers: %+v, %v", catalog, err)
	}
	var imported Provider
	for _, p := range catalog.Providers {
		if p.Name == "gateway" {
			imported = p
		}
	}
	if imported.API != "openai-responses" || imported.APIKey != "$TEST_GATEWAY_KEY" || len(imported.Models) != 1 || imported.Models[0].ContextWindow != 128000 {
		t.Fatalf("OpenCode model mapping incorrect: %+v", imported)
	}
	if err := run([]string{"get", "--opencode-config", configPath, "--models", modelsPath}, io.Discard); err != nil {
		t.Fatalf("repeat import: %v", err)
	}
	mcp, err := readMCPCatalog(mcpPath)
	if err != nil || len(mcp.Servers) != 1 || mcp.Servers[0].Name != "tool" || !strings.Contains(string(mcp.Servers[0].Config), "${TEST_GATEWAY_KEY}") {
		t.Fatalf("OpenCode MCP mapping incorrect: %+v, %v", mcp, err)
	}
	oldSettings := `{"theme":"dark","language_models":{"anthropic_compatible":{"old":{"api_url":"https://old.example"}},"openai_compatible":{"old":{"api_url":"https://old.example"}},"other":{"keep":true}},"context_servers":{"existing":{"command":"true"}}}`
	if err := os.WriteFile(settingsPath, []byte(oldSettings), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"zed", "--init", "--models", modelsPath, "--settings", settingsPath}, io.Discard); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Theme          string `json:"theme"`
		LanguageModels struct {
			Anthropic map[string]json.RawMessage `json:"anthropic_compatible"`
			OpenAI    map[string]json.RawMessage `json:"openai_compatible"`
			Other     json.RawMessage            `json:"other"`
		} `json:"language_models"`
		ContextServers map[string]json.RawMessage `json:"context_servers"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	if result.Theme != "dark" || len(result.LanguageModels.Anthropic) != 1 || len(result.LanguageModels.OpenAI) != 1 || result.LanguageModels.Other == nil || len(result.ContextServers) != 1 || result.ContextServers["tool"] == nil || result.ContextServers["existing"] != nil {
		t.Fatalf("Zed --init did not preserve unrelated settings or replace MCP: %s", data)
	}
	var anthropicConfig struct {
		Models []struct {
			Capabilities map[string]bool `json:"capabilities"`
		} `json:"available_models"`
	}
	if err := json.Unmarshal(result.LanguageModels.Anthropic["sync-keep"], &anthropicConfig); err != nil {
		t.Fatal(err)
	}
	if len(anthropicConfig.Models) != 1 || len(anthropicConfig.Models[0].Capabilities) != 3 || !anthropicConfig.Models[0].Capabilities["tools"] || !anthropicConfig.Models[0].Capabilities["images"] {
		t.Fatalf("Zed Anthropic capabilities incomplete: %s", data)
	}
	if _, ok := anthropicConfig.Models[0].Capabilities["prompt_caching"]; !ok {
		t.Fatalf("Zed Anthropic capabilities missing prompt_caching: %s", data)
	}
	if strings.Contains(string(data), "TEST_GATEWAY_KEY") && strings.Contains(string(data), `"apiKey"`) {
		t.Fatalf("API key leaked into Zed settings: %s", data)
	}
	var provider struct {
		Models []struct {
			Name            string `json:"name"`
			MaxTokens       int    `json:"max_tokens"`
			ReasoningEffort string `json:"reasoning_effort"`
			Capabilities    struct {
				ChatCompletions *bool `json:"chat_completions"`
				Images          bool  `json:"images"`
			} `json:"capabilities"`
		} `json:"available_models"`
	}
	if err := json.Unmarshal(result.LanguageModels.OpenAI["sync-gateway"], &provider); err != nil {
		t.Fatal(err)
	}
	if len(provider.Models) != 1 || provider.Models[0].Name != "reasoner" || provider.Models[0].MaxTokens != 128000 || provider.Models[0].ReasoningEffort != "medium" || provider.Models[0].Capabilities.ChatCompletions == nil || *provider.Models[0].Capabilities.ChatCompletions || !provider.Models[0].Capabilities.Images {
		t.Fatalf("Zed Responses mapping incorrect: %+v", provider)
	}
	var openAIConfig struct {
		Models []struct {
			Capabilities map[string]bool `json:"capabilities"`
		} `json:"available_models"`
	}
	if err := json.Unmarshal(result.LanguageModels.OpenAI["sync-gateway"], &openAIConfig); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"tools", "images", "parallel_tool_calls", "prompt_cache_key", "chat_completions", "interleaved_reasoning", "max_tokens_parameter"} {
		if _, ok := openAIConfig.Models[0].Capabilities[field]; !ok {
			t.Fatalf("Zed OpenAI capabilities missing %q: %s", field, data)
		}
	}
}

func TestToZedPreservesDisabledMCPInBothModes(t *testing.T) {
	for _, init := range []bool{false, true} {
		label := "merge"
		if init {
			label = "init"
		}
		t.Run(label, func(t *testing.T) {
			dir := t.TempDir()
			models := filepath.Join(dir, "models.json")
			mcp := filepath.Join(dir, "mcp.json")
			settings := filepath.Join(dir, "settings.json")
			if err := writeJSON(models, Catalog{Version: 1, Providers: []Provider{{Name: "new", API: "openai-completions", BaseURL: "https://new.example", Models: []Model{{ID: "model", ContextWindow: 12000}}}}}); err != nil {
				t.Fatal(err)
			}
			if err := writeJSON(mcp, MCPCatalog{Version: 1, Servers: []MCPServer{
				{Name: "disabled", Config: json.RawMessage(`{"command":"disabled-tool","enabled":false}`)},
				{Name: "also-disabled", Config: json.RawMessage(`{"command":"other-tool","disabled":true}`)},
				{Name: "active", Config: json.RawMessage(`{"command":"active-tool"}`)},
				{Name: "remote-disabled", Config: json.RawMessage(`{"url":"https://example.com/mcp","enabled":false}`)},
			}}); err != nil {
				t.Fatal(err)
			}
			original := `{"language_models":{"openai_compatible":{"old":{"api_url":"https://old.example"}}},"context_servers":{"disabled":{"command":"original-tool"},"active":{"command":"old-active","enabled":false},"existing":{"command":"existing-tool"}}}`
			if err := os.WriteFile(settings, []byte(original), 0600); err != nil {
				t.Fatal(err)
			}
			args := []string{"zed", "--models", models, "--settings", settings}
			if init {
				args = append(args, "--init")
			}
			if err := run(args, io.Discard); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(settings)
			if err != nil {
				t.Fatal(err)
			}
			var result struct {
				LanguageModels struct {
					OpenAI map[string]json.RawMessage `json:"openai_compatible"`
				} `json:"language_models"`
				ContextServers map[string]json.RawMessage `json:"context_servers"`
			}
			if err := json.Unmarshal(data, &result); err != nil {
				t.Fatal(err)
			}
			wantProviders := 2
			if init {
				wantProviders = 1
			}
			wantServers := 5
			if init {
				wantServers = 4
			}
			if len(result.LanguageModels.OpenAI) != wantProviders || result.LanguageModels.OpenAI["sync-new"] == nil || len(result.ContextServers) != wantServers {
				t.Fatalf("wrong Zed provider or MCP count: %s", data)
			}
			for name, expected := range map[string]bool{"disabled": false, "also-disabled": false, "remote-disabled": false, "active": true} {
				var server struct {
					Command string `json:"command"`
					URL     string `json:"url"`
					Enabled *bool  `json:"enabled"`
				}
				if err := json.Unmarshal(result.ContextServers[name], &server); err != nil || server.Enabled == nil || *server.Enabled != expected {
					t.Fatalf("MCP server %q has incorrect enabled state: %s, %v", name, data, err)
				}
				if name == "active" && server.Command != "active-tool" || name == "disabled" && server.Command != "disabled-tool" || name == "remote-disabled" && server.URL != "https://example.com/mcp" {
					t.Fatalf("MCP server %q has incorrect config: %s", name, data)
				}
			}
			if init && result.ContextServers["existing"] != nil || !init && result.ContextServers["existing"] == nil {
				t.Fatalf("wrong Zed MCP init/merge behavior: %s", data)
			}
		})
	}
}

func TestToZedStripsAnthropicURLVersionInBothModes(t *testing.T) {
	for _, init := range []bool{false, true} {
		name := "merge"
		if init {
			name = "init"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			models := filepath.Join(dir, "models.json")
			settings := filepath.Join(dir, "settings.json")
			if err := writeJSON(models, Catalog{Version: 1, Providers: []Provider{
				{Name: "anthropic", API: "anthropic-messages", BaseURL: "https://api.anthropic.com/v1", Models: []Model{{ID: "claude", ContextWindow: 128000}}},
				{Name: "commandcode-anthropic", API: "anthropic-messages", BaseURL: "https://api.commandcode.ai/provider/v1", Models: []Model{{ID: "claude", ContextWindow: 128000}}},
				{Name: "gateway", API: "openai-completions", BaseURL: "https://gateway.example/v1", Models: []Model{{ID: "model", ContextWindow: 128000}}},
			}}); err != nil {
				t.Fatal(err)
			}
			args := []string{"zed", "--models", models, "--settings", settings}
			if init {
				args = append(args, "--init")
			}
			if err := run(args, io.Discard); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(settings)
			if err != nil {
				t.Fatal(err)
			}
			var got struct {
				LanguageModels struct {
					Anthropic map[string]struct {
						APIURL string `json:"api_url"`
					} `json:"anthropic_compatible"`
					OpenAI map[string]struct {
						APIURL string `json:"api_url"`
					} `json:"openai_compatible"`
				} `json:"language_models"`
			}
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatal(err)
			}
			if got.LanguageModels.Anthropic["sync-anthropic"].APIURL != "https://api.anthropic.com" || got.LanguageModels.Anthropic["sync-commandcode-anthropic"].APIURL != "https://api.commandcode.ai/provider" || got.LanguageModels.OpenAI["sync-gateway"].APIURL != "https://gateway.example/v1" {
				t.Fatalf("wrong Zed api_url: %s", data)
			}
		})
	}
}

func TestToZedMergeKeepsExistingCompatibleProviders(t *testing.T) {
	dir := t.TempDir()
	models := filepath.Join(dir, "models.json")
	settings := filepath.Join(dir, "settings.json")
	if err := writeJSON(models, Catalog{Version: 1, Providers: []Provider{{Name: "new", API: "openai-completions", BaseURL: "https://new.example", Models: []Model{{ID: "model", ContextWindow: 12000, Input: []string{"text", "image"}}}}}}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte(`{"language_models":{"openai_compatible":{"old":{"api_url":"https://old.example"}}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"zed", "--models", models, "--settings", settings}, io.Discard); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		LanguageModels struct {
			OpenAI map[string]json.RawMessage `json:"openai_compatible"`
		} `json:"language_models"`
	}
	if err := json.Unmarshal(data, &result); err != nil || len(result.LanguageModels.OpenAI) != 2 {
		t.Fatalf("merge dropped existing provider: %s, %v", data, err)
	}
	var mapped struct {
		Models []struct {
			Capabilities map[string]bool `json:"capabilities"`
		} `json:"available_models"`
	}
	if err := json.Unmarshal(result.LanguageModels.OpenAI["sync-new"], &mapped); err != nil {
		t.Fatal(err)
	}
	if len(mapped.Models) != 1 || !mapped.Models[0].Capabilities["images"] || !mapped.Models[0].Capabilities["chat_completions"] || !mapped.Models[0].Capabilities["tools"] || len(mapped.Models[0].Capabilities) != 7 {
		t.Fatalf("Zed Chat capabilities incomplete: %s", data)
	}
}
