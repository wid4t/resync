package zed

import (
	"encoding/json"
	"strings"
	"testing"

	"resync/shared"
)

func TestMCPEnvironmentURLs(t *testing.T) {
	for _, url := range []string{"${MXTERM_MCP_URL}", "https://example.com/${TOKEN}", "https://$HOST/mcp", "{env:HOST}/mcp", "${HOST:-https://example.com}/mcp"} {
		t.Run(url, func(t *testing.T) {
			encoded, _ := json.Marshal(map[string]string{"url": url})
			servers, skipped, warnings, err := MCPWithStatus(shared.MCPCatalog{Servers: []shared.MCPServer{{Name: "mxterm", Config: encoded}}})
			if err != nil || len(servers) != 0 || !skipped["mxterm"] || len(warnings) != 1 || strings.Contains(warnings[0], url) {
				t.Fatalf("unexpected mapping: %v %v %v %v", servers, skipped, warnings, err)
			}
		})
	}
	for _, url := range []string{"ftp://example.com", "not-a-url", "${}", "${BAD NAME}"} {
		encoded, _ := json.Marshal(map[string]string{"url": url})
		_, _, err := MCP(shared.MCPCatalog{Servers: []shared.MCPServer{{Name: "bad", Config: encoded}}})
		if err == nil || !strings.Contains(err.Error(), "unsupported URL") {
			t.Errorf("URL %q: expected unsupported URL error, got %v", url, err)
		}
	}
}

func TestModelsProviderPrefix(t *testing.T) {
	for _, api := range []string{"openai-completions", "anthropic-messages"} {
		t.Run(api, func(t *testing.T) {
			catalog := shared.Catalog{Providers: []shared.Provider{{Name: "example", BaseURL: "https://example.com", API: api, Models: []shared.Model{{ID: "vendor/model", Name: "Model", ContextWindow: 4096}}}}}
			anthropic, openai, _, err := Models(catalog)
			if err != nil {
				t.Fatal(err)
			}
			providers := openai
			if api == "anthropic-messages" {
				providers = anthropic
			}
			if len(providers) != 1 || providers["sync-example"] == nil {
				t.Fatalf("unexpected providers: %v", providers)
			}
			var payload struct {
				Models []struct {
					Name        string `json:"name"`
					DisplayName string `json:"display_name"`
				} `json:"available_models"`
			}
			if err := json.Unmarshal(providers["sync-example"], &payload); err != nil {
				t.Fatal(err)
			}
			if len(payload.Models) != 1 || payload.Models[0].Name != "vendor/model" || payload.Models[0].DisplayName != "Model" {
				t.Fatalf("unexpected models: %+v", payload.Models)
			}
			if catalog.Providers[0].Name != "example" || catalog.Providers[0].Models[0].ID != "vendor/model" {
				t.Fatalf("catalog changed: %+v", catalog)
			}
			catalog.Providers = append(catalog.Providers, catalog.Providers[0])
			if _, _, _, err := Models(catalog); err == nil {
				t.Fatal("expected duplicate provider error")
			}
		})
	}
}
