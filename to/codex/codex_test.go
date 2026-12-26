package codex

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"resync/shared"

	"github.com/BurntSushi/toml"
)

type codexConfig struct {
	ModelProvider string                   `toml:"model_provider"`
	Model         string                   `toml:"model"`
	CatalogPath   string                   `toml:"model_catalog_json"`
	Reasoning     string                   `toml:"model_reasoning_effort"`
	Providers     map[string]codexProvider `toml:"model_providers"`
	Servers       map[string]codexServer   `toml:"mcp_servers"`
	Profiles      map[string]struct {
		ModelProvider string `toml:"model_provider"`
	} `toml:"profiles"`
}

type codexProvider struct {
	BaseURL string `toml:"base_url"`
	EnvKey  string `toml:"env_key"`
	WireAPI string `toml:"wire_api"`
}

type codexServer struct {
	Command string   `toml:"command"`
	Args    []string `toml:"args"`
	EnvVars []string `toml:"env_vars"`
	URL     string   `toml:"url"`
	Enabled *bool    `toml:"enabled"`
}

func codexFixtures(t *testing.T, models shared.Catalog, mcp shared.MCPCatalog, config string) (string, string, string) {
	t.Helper()
	dir := t.TempDir()
	modelsPath := filepath.Join(dir, "models.json")
	mcpPath := filepath.Join(dir, "mcp.json")
	configPath := filepath.Join(dir, "config.toml")
	if err := shared.WriteJSON(modelsPath, models); err != nil {
		t.Fatal(err)
	}
	if err := shared.WriteJSON(mcpPath, mcp); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	return modelsPath, mcpPath, configPath
}

func readCodexConfig(t *testing.T, path string) codexConfig {
	t.Helper()
	var config codexConfig
	if _, err := toml.DecodeFile(path, &config); err != nil {
		t.Fatal(err)
	}
	return config
}

func incomingCatalogs() (shared.Catalog, shared.MCPCatalog) {
	return shared.Catalog{Version: 1, Providers: []shared.Provider{
		{Name: "gateway", API: "openai-responses", BaseURL: "https://example.com/v1", APIKey: "$GATEWAY_KEY", Models: []shared.Model{{ID: "gateway-model"}}},
		{Name: "incompatible", API: "anthropic-messages", BaseURL: "https://example.com"},
	}}, shared.MCPCatalog{Version: 1, Servers: []shared.MCPServer{
		{Name: "local", Config: json.RawMessage(`{"command":"npx","args":["-y","server"],"env":{"TOKEN":"$TOKEN"},"enabled":false}`)},
		{Name: "remote", Config: json.RawMessage(`{"url":"https://example.com/mcp"}`)},
	}}
}

const existingCodexConfig = `model = "keep-model"
model_provider = "active"

[model_providers.active]
base_url = "https://active.example/v1"
wire_api = "responses"

[model_providers.profile_only]
base_url = "https://profile.example/v1"
wire_api = "responses"

[model_providers.old]
base_url = "https://old.example/v1"
wire_api = "responses"

[profiles.work]
model_provider = "profile_only"

[mcp_servers.old]
command = "old-server"
`

func TestResetModelDefaultsPreservesMCPAndProviders(t *testing.T) {
	models, mcp := incomingCatalogs()
	config := "model_catalog_json = 'custom.json'\nmodel_reasoning_effort = 'none'\n" + existingCodexConfig
	_, _, path := codexFixtures(t, models, mcp, config)
	before, err := readConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := ResetModelDefaults(path)
	if err != nil || !changed {
		t.Fatalf("reset: changed=%v err=%v", changed, err)
	}
	after, err := readConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"model", "model_provider", "model_catalog_json", "model_reasoning_effort"} {
		delete(before, key)
	}
	if !reflect.DeepEqual(after, before) {
		t.Errorf("reset changed settings outside model overrides: %+v", after)
	}
	if changed, err := ResetModelDefaults(path); err != nil || changed {
		t.Fatalf("second reset: changed=%v err=%v", changed, err)
	}
}

func TestSyncMergeAndInit(t *testing.T) {
	for _, init := range []bool{false, true} {
		name := "merge"
		if init {
			name = "init"
		}
		t.Run(name, func(t *testing.T) {
			models, mcp := incomingCatalogs()
			modelsPath, mcpPath, configPath := codexFixtures(t, models, mcp, existingCodexConfig)
			var out, warnings bytes.Buffer
			if err := Sync(modelsPath, mcpPath, configPath, init, false, &out, &warnings); err != nil {
				t.Fatal(err)
			}
			got := readCodexConfig(t, configPath)
			if !strings.Contains(out.String(), "Wrote active Codex model catalog to "+got.CatalogPath+"\n") {
				t.Errorf("missing active catalog log: %q", out.String())
			}
			if got.Model != "gateway-model" || got.ModelProvider != "sync-gateway" || got.Reasoning != "none" || got.Profiles["work"].ModelProvider != "profile_only" {
				t.Errorf("unexpected active model or profile: %+v", got)
			}
			data, err := os.ReadFile(got.CatalogPath)
			var picker struct {
				Models []struct {
					Slug string `json:"slug"`
				} `json:"models"`
			}
			if err != nil || json.Unmarshal(data, &picker) != nil || len(picker.Models) != 1 || picker.Models[0].Slug != got.Model {
				t.Fatalf("active picker catalog: %s, %v", data, err)
			}
			provider, ok := got.Providers["sync-gateway"]
			if !ok || provider.BaseURL != "https://example.com/v1" || provider.EnvKey != "GATEWAY_KEY" || provider.WireAPI != "responses" {
				t.Errorf("gateway provider = %+v, present = %v", provider, ok)
			}
			if _, ok := got.Providers["sync-incompatible"]; ok {
				t.Error("incompatible provider was imported")
			}
			if _, ok := got.Providers["profile_only"]; !ok {
				t.Error("profile provider missing")
			}
			if _, ok := got.Providers["active"]; ok == init {
				t.Errorf("init = %v: formerly active provider present = %v", init, ok)
			}
			_, oldProvider := got.Providers["old"]
			_, oldServer := got.Servers["old"]
			if oldProvider == init || oldServer == init {
				t.Errorf("init = %v: old provider present = %v, old server present = %v", init, oldProvider, oldServer)
			}
			local, ok := got.Servers["local"]
			if !ok || local.Command != "npx" || len(local.Args) != 2 || local.Args[0] != "-y" || local.Args[1] != "server" || len(local.EnvVars) != 1 || local.EnvVars[0] != "TOKEN" || local.Enabled == nil || *local.Enabled {
				t.Errorf("local server = %+v, present = %v", local, ok)
			}
			if remote, ok := got.Servers["remote"]; !ok || remote.URL != "https://example.com/mcp" {
				t.Errorf("remote server = %+v, present = %v", remote, ok)
			}
		})
	}
}

func TestSelectProviderAmbiguousLegacy(t *testing.T) {
	providers := map[string]any{"sync-openai": nil, "sync-resync-openai": nil, "sync-sync-openai": nil}
	if got := selectProvider(map[string]any{"model_provider": "resync-openai"}, providers); got != "" {
		t.Errorf("ambiguous legacy selection = %q", got)
	}
	if got := selectProvider(map[string]any{"model_provider": "sync-openai"}, providers); got != "sync-openai" {
		t.Errorf("exact selection = %q", got)
	}
}

func TestSyncLegacyProviderSelection(t *testing.T) {
	for _, tc := range []struct {
		name   string
		active string
		want   string
	}{
		{name: "ordinary legacy", active: "gateway", want: "sync-gateway"},
		{name: "reserved legacy", active: "resync-openai", want: "sync-openai"},
		{name: "current ID", active: "sync-openai", want: "sync-openai"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			models, mcp := incomingCatalogs()
			models.Providers = append(models.Providers, shared.Provider{Name: "openai", API: "openai-responses", BaseURL: "https://openai.example/v1", Models: []shared.Model{{ID: "openai-model"}}})
			config := "model_provider = '" + tc.active + "'\n[model_providers.legacy]\nbase_url = 'https://keep.example'\n[profiles.work]\nmodel_provider = 'legacy'\n"
			modelsPath, mcpPath, configPath := codexFixtures(t, models, mcp, config)
			if err := Sync(modelsPath, mcpPath, configPath, false, false, io.Discard, io.Discard); err != nil {
				t.Fatal(err)
			}
			got := readCodexConfig(t, configPath)
			if got.ModelProvider != tc.want || got.Profiles["work"].ModelProvider != "legacy" || got.Providers["legacy"].BaseURL != "https://keep.example" {
				t.Errorf("unexpected config: %+v", got)
			}
			data, err := os.ReadFile(got.CatalogPath)
			if err != nil {
				t.Fatal(err)
			}
			var picker struct {
				Models []struct {
					Slug string `json:"slug"`
				} `json:"models"`
			}
			if err := json.Unmarshal(data, &picker); err != nil || len(picker.Models) != 1 || picker.Models[0].Slug != got.Model {
				t.Errorf("picker = %s, model = %q, err = %v", data, got.Model, err)
			}
		})
	}
}

func TestSyncPreserveMCPStatus(t *testing.T) {
	for _, tc := range []struct {
		name     string
		init     bool
		preserve bool
	}{
		{name: "preserve", preserve: true},
		{name: "disabled"},
		{name: "init", init: true, preserve: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mcp := shared.MCPCatalog{Version: 1}
			for _, name := range []string{"enabled", "disabled", "absent", "invalid", "malformed", "new"} {
				mcp.Servers = append(mcp.Servers, shared.MCPServer{Name: name, Config: json.RawMessage(`{"command":"new-command"}`)})
			}
			config := `
[mcp_servers]
malformed = "not a table"
[mcp_servers.enabled]
command = "old"
enabled = true
[mcp_servers.disabled]
command = "old"
enabled = false
[mcp_servers.absent]
command = "old"
[mcp_servers.invalid]
command = "old"
enabled = "invalid"
[mcp_servers.unrelated]
command = "keep"
enabled = true
`
			modelsPath, mcpPath, configPath := codexFixtures(t, shared.Catalog{Version: 1}, mcp, config)
			if err := Sync(modelsPath, mcpPath, configPath, tc.init, tc.preserve, io.Discard, io.Discard); err != nil {
				t.Fatal(err)
			}
			got, err := readConfig(configPath)
			if err != nil {
				t.Fatal(err)
			}
			servers := got["mcp_servers"].(map[string]any)
			for _, name := range []string{"enabled", "disabled", "absent", "invalid", "malformed", "new"} {
				server := servers[name].(map[string]any)
				status, exists := server["enabled"]
				wantExists := !(tc.preserve && !tc.init && name == "absent")
				want := tc.preserve && !tc.init && name == "enabled"
				if exists != wantExists || (exists && status != want) {
					t.Errorf("%s enabled = %v, present = %v; want %v, present = %v", name, status, exists, want, wantExists)
				}
				if server["command"] != "new-command" {
					t.Errorf("%s command = %v", name, server["command"])
				}
			}
			unrelated, exists := servers["unrelated"]
			if tc.init {
				if exists {
					t.Errorf("init retained unrelated server: %v", unrelated)
				}
			} else if !exists || unrelated.(map[string]any)["command"] != "keep" || unrelated.(map[string]any)["enabled"] != true {
				t.Errorf("unrelated server = %v, present = %v", unrelated, exists)
			}
		})
	}
}

func TestSyncInitLeavesEmptyCompatibleSections(t *testing.T) {
	models, mcp := incomingCatalogs()
	for _, tc := range []struct {
		name         string
		models       shared.Catalog
		mcp          shared.MCPCatalog
		keepProvider bool
		keepServer   bool
	}{
		{name: "incompatible providers", models: shared.Catalog{Version: 1, Providers: models.Providers[1:]}, mcp: mcp, keepProvider: true},
		{name: "empty servers", models: models, mcp: shared.MCPCatalog{Version: 1}, keepServer: true},
		{name: "both empty", models: shared.Catalog{Version: 1}, mcp: shared.MCPCatalog{Version: 1}, keepProvider: true, keepServer: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			modelsPath, mcpPath, configPath := codexFixtures(t, tc.models, tc.mcp, existingCodexConfig)
			var warnings bytes.Buffer
			if err := Sync(modelsPath, mcpPath, configPath, true, false, io.Discard, &warnings); err != nil {
				t.Fatal(err)
			}
			got := readCodexConfig(t, configPath)
			_, provider := got.Providers["old"]
			_, server := got.Servers["old"]
			if provider != tc.keepProvider || server != tc.keepServer {
				t.Errorf("old provider present = %v, old server present = %v; want %v, %v", provider, server, tc.keepProvider, tc.keepServer)
			}
		})
	}
}

func TestSyncMalformedTOMLNotOverwritten(t *testing.T) {
	for _, init := range []bool{false, true} {
		models, mcp := incomingCatalogs()
		const malformed = "[model_providers\ninvalid = true\n"
		modelsPath, mcpPath, configPath := codexFixtures(t, models, mcp, malformed)
		var warnings bytes.Buffer
		if err := Sync(modelsPath, mcpPath, configPath, init, false, io.Discard, &warnings); err == nil {
			t.Errorf("init = %v: expected malformed TOML error", init)
		}
		got, err := os.ReadFile(configPath)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != malformed {
			t.Errorf("init = %v: malformed config overwritten: %q", init, got)
		}
	}
}
