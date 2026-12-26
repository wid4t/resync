package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestJSONCQuotedComment(t *testing.T) {
	input := []byte(`{"url":"https://test.example/a,b//c", /* comment */ "models":[1, /* comment */],}`)
	var got map[string]any
	if err := json.Unmarshal(jsonc(input), &got); err != nil {
		t.Fatal(err)
	}
	if got["url"] != "https://test.example/a,b//c" {
		t.Fatalf("quoted content changed: %v", got["url"])
	}
}

func TestToPiUpdatesExistingProvider(t *testing.T) {
	dir := t.TempDir()
	catalog := filepath.Join(dir, "catalog.json")
	pi := filepath.Join(dir, "pi.json")
	if err := writeJSON(catalog, Catalog{Version: 1, Providers: []Provider{{Source: "other", Name: "existing", API: "openai-completions", BaseURL: "https://example.com/v1", Models: []Model{{ID: "test"}}}}}); err != nil {
		t.Fatal(err)
	}
	original := []byte(`{"providers":{"existing":{"models":[{"id":"keep"}]},"sync-existing":{"models":[{"id":"stale"}]}}}`)
	if err := os.WriteFile(pi, original, 0600); err != nil {
		t.Fatal(err)
	}
	if err := toPi(catalog, pi, false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(pi)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"sync-existing"`) || !strings.Contains(string(data), `"id": "test"`) || !strings.Contains(string(data), `"id": "keep"`) || strings.Contains(string(data), `"id": "stale"`) {
		t.Fatalf("Pi provider not updated: %s", data)
	}
}

func TestToPiInitReplacesExistingConfig(t *testing.T) {
	dir := t.TempDir()
	catalogPath := filepath.Join(dir, "catalog.json")
	piPath := filepath.Join(dir, "pi.json")
	catalog := Catalog{Version: 1, Providers: []Provider{{Source: "other", Name: "new", API: "openai-completions", BaseURL: "https://example.com/v1", Models: []Model{{ID: "new-model"}}}}}
	if err := writeJSON(catalogPath, catalog); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(piPath, []byte(`{"$schema":"old","modelOverrides":{"old":{}},"providers":{"old":{"models":[{"id":"old-model"}]}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"pi", "--init", "--models", catalogPath, "--pi-models", piPath}, io.Discard); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(piPath)
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]json.RawMessage
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	var providers map[string]json.RawMessage
	if err := json.Unmarshal(result["providers"], &providers); err != nil {
		t.Fatal(err)
	}
	if len(result) != 2 || len(providers) != 1 || providers["sync-new"] == nil || strings.Contains(string(data), "old") {
		t.Fatalf("--init retained old config or omitted new provider: %s", data)
	}
}

func TestToPiStripsAnthropicURLVersionInBothModes(t *testing.T) {
	for _, init := range []bool{false, true} {
		name := "merge"
		if init {
			name = "init"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			catalog := filepath.Join(dir, "models.json")
			pi := filepath.Join(dir, "pi.json")
			if err := writeJSON(catalog, Catalog{Version: 1, Providers: []Provider{
				{Name: "commandcode-anthropic", API: "anthropic-messages", BaseURL: "https://api.commandcode.ai/provider/v1", Models: []Model{{ID: "claude"}}},
				{Name: "gateway", API: "openai-completions", BaseURL: "https://gateway.example/v1", Models: []Model{{ID: "model"}}},
			}}); err != nil {
				t.Fatal(err)
			}
			args := []string{"pi", "--models", catalog, "--pi-models", pi}
			if init {
				args = append(args, "--init")
			}
			if err := run(args, io.Discard); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(pi)
			if err != nil {
				t.Fatal(err)
			}
			var got struct {
				Providers map[string]struct {
					BaseURL string `json:"baseUrl"`
				} `json:"providers"`
			}
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatal(err)
			}
			if got.Providers["sync-commandcode-anthropic"].BaseURL != "https://api.commandcode.ai/provider" || got.Providers["sync-gateway"].BaseURL != "https://gateway.example/v1" {
				t.Fatalf("wrong Pi baseUrl: %s", data)
			}
		})
	}
}

func TestToPiInitSkipsInvalidPreviousConfig(t *testing.T) {
	dir := t.TempDir()
	catalogPath := filepath.Join(dir, "catalog.json")
	piPath := filepath.Join(dir, "pi.json")
	if err := writeJSON(catalogPath, Catalog{Version: 1, Providers: []Provider{{Name: "new", API: "openai-completions", BaseURL: "https://example.com/v1", Models: []Model{{ID: "new-model"}}}}}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(piPath, []byte(`{invalid json`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := toPi(catalogPath, piPath, true); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(piPath)
	if err != nil || !json.Valid(data) {
		t.Fatalf("expected valid replacement config: %s, %v", data, err)
	}
}

func TestMissingAPIKeys(t *testing.T) {
	t.Setenv("RESYNC_PRESENT_TEST_KEY", "available")
	t.Setenv("RESYNC_MISSING_TEST_KEY", "")
	catalog := Catalog{Providers: []Provider{
		{APIKey: "$RESYNC_MISSING_TEST_KEY"},
		{APIKey: "${RESYNC_MISSING_TEST_KEY}"},
		{APIKey: "$RESYNC_PRESENT_TEST_KEY"},
		{APIKey: "literal-key"},
	}}
	keys := missingAPIKeys(catalog)
	if len(keys) != 1 || keys[0] != "RESYNC_MISSING_TEST_KEY" {
		t.Fatalf("unexpected missing credentials: %v", keys)
	}
}

func isolatedHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	t.Setenv("COPILOT_HOME", filepath.Join(home, ".copilot"))
	t.Setenv("COPILOT_PROVIDERS_CONFIG", "")
	return home
}

func TestToAllMergesEveryDestination(t *testing.T) {
	home := isolatedHome(t)
	sharedDir := filepath.Join(home, ".config", "resync")
	if err := writeJSON(filepath.Join(sharedDir, "models.json"), Catalog{Version: 1, Providers: []Provider{{Name: "gateway", API: "openai-completions", BaseURL: "https://example.com/v1", Models: []Model{{ID: "model", ContextWindow: 128000, MaxTokens: 4096}}}}}); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(filepath.Join(sharedDir, "mcp.json"), MCPCatalog{Version: 1, Servers: []MCPServer{{Name: "tool", Config: json.RawMessage(`{"command":"npx","args":["tool"]}`)}}}); err != nil {
		t.Fatal(err)
	}
	crushPath := filepath.Join(home, ".config", "crush", "crush.json")
	if err := writeJSON(crushPath, map[string]any{"providers": map[string]any{"existing": map[string]any{"type": "completions"}}, "lsp": map[string]any{"go": map[string]any{"command": "gopls"}}}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := run([]string{"--all"}, &out); err != nil {
		t.Fatal(err)
	}
	if strings.Count(out.String(), "Synced") != 6 {
		t.Fatalf("expected six synced destinations: %s", out.String())
	}
	for _, path := range []string{
		filepath.Join(home, ".pi", "agent", "models.json"),
		filepath.Join(home, ".config", "opencode", "opencode.json"),
		filepath.Join(home, "AppData", "Roaming", "Zed", "settings.json"),
		filepath.Join(home, ".gemini", "config", "mcp_config.json"),
		crushPath,
	} {
		data, err := os.ReadFile(path)
		if err != nil || !json.Valid(data) {
			t.Fatalf("missing or invalid destination %s: %v", path, err)
		}
		if path == crushPath && (!strings.Contains(string(data), `"existing"`) || !strings.Contains(string(data), `"sync-gateway"`) || !strings.Contains(string(data), `"gopls"`)) {
			t.Fatalf("--all did not merge Crush providers or preserve LSP: %s", data)
		}
	}
}

func TestToAllInitUsesEachDestinationInitBehavior(t *testing.T) {
	home := isolatedHome(t)
	sharedDir := filepath.Join(home, ".config", "resync")
	if err := writeJSON(filepath.Join(sharedDir, "models.json"), Catalog{Version: 1, Providers: []Provider{{Name: "gateway", API: "openai-completions", BaseURL: "https://example.com/v1", Models: []Model{{ID: "model", ContextWindow: 128000, MaxTokens: 4096}}}}}); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(filepath.Join(sharedDir, "mcp.json"), MCPCatalog{Version: 1, Servers: []MCPServer{
		{Name: "tool", Config: json.RawMessage(`{"command":"npx"}`)},
		{Name: "disabled", Config: json.RawMessage(`{"command":"off","enabled":false}`)},
	}}); err != nil {
		t.Fatal(err)
	}
	piPath := filepath.Join(home, ".pi", "agent", "models.json")
	piMCPPath := filepath.Join(home, ".pi", "agent", "mcp.json")
	openPath := filepath.Join(home, ".config", "opencode", "opencode.json")
	zedPath := filepath.Join(home, "AppData", "Roaming", "Zed", "settings.json")
	agyPath := filepath.Join(home, ".gemini", "config", "mcp_config.json")
	crushPath := filepath.Join(home, ".config", "crush", "crush.json")
	for path, contents := range map[string]string{
		piPath:    `{"providers":{"old":{}},"modelOverrides":{"old":{}}}`,
		piMCPPath: `{"mcpServers":{"existing":{"command":"old"}},"otherSetting":true}`,
		openPath:  `{"providers":{"old":{}},"theme":"dark","mcp":{"servers":{"existing":{"type":"local","command":["old"]}}}}`,
		zedPath:   `{"theme":"dark","language_models":{"openai_compatible":{"old":{}},"other":{"keep":true}},"context_servers":{"existing":{"command":"old"}}}`,
		agyPath:   `{"mcpServers":{"old":{}},"otherSetting":true}`,
		crushPath: `{"providers":{"old":{}},"mcp":{"old":{}},"lsp":{"go":{"command":"gopls"}}}`,
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	if err := run([]string{"--all", "--init"}, &out); err != nil {
		t.Fatal(err)
	}
	if strings.Count(out.String(), "Synced") != 6 {
		t.Fatalf("expected six synced destinations: %s", out.String())
	}
	for _, check := range []struct {
		path   string
		absent []string
		kept   []string
	}{
		{piPath, []string{`"old"`, `"modelOverrides"`, `"gateway"`}, []string{`"sync-gateway"`}},
		{piMCPPath, []string{`"existing"`}, []string{`"tool"`, `"otherSetting": true`}},
		{openPath, []string{`"old":`, `"existing"`, `"sync-gateway"`}, []string{`"gateway"`, `"theme": "dark"`, `"tool"`}},
		{zedPath, []string{`"old":`, `"existing"`, `"gateway"`}, []string{`"sync-gateway"`, `"theme": "dark"`, `"tool"`, `"other"`, `"disabled"`, `"enabled": false`}},
		{agyPath, []string{`"old"`, `"otherSetting"`}, []string{`"tool"`}},
		{crushPath, []string{`"old"`, `"gateway"`}, []string{`"sync-gateway"`, `"tool"`, `"gopls"`}},
	} {
		data, err := os.ReadFile(check.path)
		if err != nil {
			t.Fatal(err)
		}
		for _, value := range check.absent {
			if strings.Contains(string(data), value) {
				t.Fatalf("--all --init retained %s in %s: %s", value, check.path, data)
			}
		}
		for _, value := range check.kept {
			if !strings.Contains(string(data), value) {
				t.Fatalf("--all --init dropped %s in %s: %s", value, check.path, data)
			}
		}
	}
}

func TestAutoImportsThenInitializesAllDestinations(t *testing.T) {
	home := isolatedHome(t)
	openPath := filepath.Join(home, ".config", "opencode", "opencode.json")
	if err := os.MkdirAll(filepath.Dir(openPath), 0700); err != nil {
		t.Fatal(err)
	}
	source := `{"providers":{"gateway":{"package":"@opencode/ai/providers/openai-compatible/responses","settings":{"baseURL":"https://example.com/v1"},"models":{"model":{"limit":{"context":128000,"output":4096}}}},"commandcode-anthropic":{"package":"@opencode/ai/providers/anthropic-compatible","settings":{"baseURL":"https://api.commandcode.ai/provider/v1"},"models":{"claude":{"limit":{"context":128000,"output":4096}}}}},"mcp":{"servers":{"tool":{"type":"local","command":["npx"]}}}}`
	if err := os.WriteFile(openPath, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	piPath := filepath.Join(home, ".pi", "agent", "models.json")
	agyPath := filepath.Join(home, ".gemini", "config", "mcp_config.json")
	crushPath := filepath.Join(home, ".config", "crush", "crush.json")
	for path, contents := range map[string]string{
		piPath:    `{"providers":{"old":{}},"modelOverrides":{"old":{}}}`,
		agyPath:   `{"mcpServers":{"old":{}},"otherSetting":true}`,
		crushPath: `{"providers":{"old":{}},"mcp":{"old":{}},"options":{"debug":true}}`,
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	codexPath := seedAutoCodex(t, home)
	if err := run([]string{"auto", "--init"}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "Imported OpenCode models") || strings.Count(out.String(), "Synced") != 6 {
		t.Fatalf("auto did not import before syncing all destinations including Crush: %s", out.String())
	}
	assertAutoCodex(t, codexPath, false)
	assertAutoMCPDisabled(t, home)
	catalog, err := readCatalog(filepath.Join(home, ".config", "resync", "models.json"))
	if err != nil || len(catalog.Providers) != 2 {
		t.Fatalf("auto did not import providers: %+v, %v", catalog, err)
	}
	for _, provider := range catalog.Providers {
		if provider.Source != "opencode" {
			t.Fatalf("auto lost provider source: %+v", provider)
		}
	}
	zedPath := filepath.Join(home, "AppData", "Roaming", "Zed", "settings.json")
	for _, path := range []string{piPath, openPath, zedPath, agyPath, crushPath} {
		data, err := os.ReadFile(path)
		if err != nil || !json.Valid(data) {
			t.Fatalf("auto missing or invalid destination %s: %v", path, err)
		}
		if (path == piPath || path == agyPath) && (strings.Contains(string(data), `"old"`) || strings.Contains(string(data), `"modelOverrides"`) || strings.Contains(string(data), `"otherSetting"`)) {
			t.Fatalf("auto did not initialize %s: %s", path, data)
		}
		if path == crushPath {
			var settings struct {
				Providers map[string]json.RawMessage `json:"providers"`
				MCP       map[string]json.RawMessage `json:"mcp"`
				Options   map[string]any             `json:"options"`
			}
			if err := json.Unmarshal(data, &settings); err != nil || len(settings.Providers) != 2 || settings.Providers["sync-gateway"] == nil || settings.Providers["sync-commandcode-anthropic"] == nil || settings.MCP["tool"] == nil || settings.MCP["old"] != nil || settings.Options["debug"] != true {
				t.Fatalf("auto did not initialize Crush providers and MCP while preserving options: %s, %v", data, err)
			}
		}
		if path == zedPath {
			var settings struct {
				LanguageModels struct {
					Anthropic map[string]struct {
						APIURL string `json:"api_url"`
					} `json:"anthropic_compatible"`
				} `json:"language_models"`
			}
			if err := json.Unmarshal(data, &settings); err != nil || settings.LanguageModels.Anthropic["commandcode-anthropic"].APIURL != "https://api.commandcode.ai/provider" {
				t.Fatalf("auto did not strip Anthropic /v1 from Zed: %s, %v", data, err)
			}
		}
	}
}

func TestAutoMergesExistingDestinations(t *testing.T) {
	home := isolatedHome(t)
	openPath := filepath.Join(home, ".config", "opencode", "opencode.json")
	if err := os.MkdirAll(filepath.Dir(openPath), 0700); err != nil {
		t.Fatal(err)
	}
	source := `{"providers":{"gateway":{"package":"@opencode/ai/providers/openai-compatible/responses","settings":{"baseURL":"https://example.com/v1"},"models":{"model":{"limit":{"context":128000,"output":4096}}}}},"mcp":{"servers":{"active":{"type":"local","command":["npx","active"],"disabled":false},"inactive":{"type":"local","command":["npx","inactive"],"disabled":true},"implicit":{"type":"local","command":["npx","implicit"]}}}}`
	if err := os.WriteFile(openPath, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(filepath.Join(home, ".config", "resync", "mcp.json"), MCPCatalog{Version: 1, Servers: []MCPServer{
		{Source: "zed", Name: "tool", Config: json.RawMessage(`{"command":"npx"}`)},
	}}); err != nil {
		t.Fatal(err)
	}
	piPath := filepath.Join(home, ".pi", "agent", "models.json")
	piMCPPath := filepath.Join(home, ".pi", "agent", "mcp.json")
	zedPath := filepath.Join(home, "AppData", "Roaming", "Zed", "settings.json")
	agyPath := filepath.Join(home, ".gemini", "config", "mcp_config.json")
	crushPath := filepath.Join(home, ".config", "crush", "crush.json")
	for path, contents := range map[string]string{
		piPath:    `{"providers":{"old":{"models":[{"id":"old"}]}}}`,
		piMCPPath: `{"mcpServers":{"active":{"command":"old","enabled":true},"inactive":{"command":"old","enabled":false},"implicit":{"command":"old"}}}`,
		zedPath:   `{"context_servers":{"active":{"command":"old","enabled":true},"inactive":{"command":"old","enabled":false},"implicit":{"command":"old"}}}`,
		agyPath:   `{"mcpServers":{"old":{"command":"other"},"active":{"command":"old","disabled":false},"inactive":{"command":"old","disabled":true},"implicit":{"command":"old"}},"otherSetting":true}`,
		crushPath: `{"providers":{"old":{"type":"completions"}},"mcp":{"old":{"type":"stdio"},"active":{"type":"stdio","command":"old","disabled":true},"inactive":{"type":"stdio","command":"old","disabled":false},"implicit":{"type":"stdio","command":"old"}},"options":{"debug":true}}`,
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	codexPath := seedAutoCodex(t, home)
	f, err := os.OpenFile(codexPath, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("[mcp_servers.active]\ncommand = \"old\"\nenabled = true\n[mcp_servers.inactive]\ncommand = \"old\"\nenabled = false\n[mcp_servers.implicit]\ncommand = \"old\"\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"auto"}, &out); err != nil {
		t.Fatal(err)
	}
	assertAutoCodex(t, codexPath, true)
	assertAutoMCPDisabled(t, home)
	assertAutoMCPPreservesStatus(t, home)
	if !strings.HasPrefix(out.String(), "Imported OpenCode models") || strings.Count(out.String(), "Synced") != 6 {
		t.Fatalf("auto did not import before syncing all destinations: %s", out.String())
	}
	for _, path := range []string{piPath, agyPath, crushPath} {
		data, err := os.ReadFile(path)
		if err != nil || !json.Valid(data) || !strings.Contains(string(data), `"old"`) {
			t.Fatalf("auto did not merge existing destination %s: %s, %v", path, data, err)
		}
	}
	data, err := os.ReadFile(crushPath)
	if err != nil || !strings.Contains(string(data), `"gateway"`) || !strings.Contains(string(data), `"tool"`) || !strings.Contains(string(data), `"debug"`) {
		t.Fatalf("auto did not merge Crush provider, MCP, and options: %s, %v", data, err)
	}
}

func seedAutoCodex(t *testing.T, home string) string {
	t.Helper()
	path := filepath.Join(home, ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("model = \"keep\"\n[mcp_servers.old]\ncommand = \"old\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func assertAutoCodex(t *testing.T, path string, keepOld bool) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, "[mcp_servers.tool]") || !strings.Contains(text, `model = "model"`) || !strings.Contains(text, `model_provider = "sync-gateway"`) || !strings.Contains(text, `resync-active-model-catalog.json`) || strings.Contains(text, "[mcp_servers.old]") != keepOld {
		t.Fatalf("unexpected Codex config (keepOld=%v): %s", keepOld, text)
	}
}

func TestAutoReportsCrushFailureAfterOtherDestinations(t *testing.T) {
	home := isolatedHome(t)
	openPath := filepath.Join(home, ".config", "opencode", "opencode.json")
	if err := os.MkdirAll(filepath.Dir(openPath), 0700); err != nil {
		t.Fatal(err)
	}
	source := `{"providers":{"gateway":{"package":"@opencode/ai/providers/openai-compatible","settings":{"baseURL":"https://example.com/v1"},"models":{"model":{"limit":{"context":128000}}}}},"mcp":{"servers":{"tool":{"type":"local","command":["npx"]}}}}`
	if err := os.WriteFile(openPath, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	crushPath := filepath.Join(home, ".config", "crush", "crush.json")
	if err := os.MkdirAll(filepath.Dir(crushPath), 0700); err != nil {
		t.Fatal(err)
	}
	original := []byte(`{"providers":{"keep":{}}}`)
	if err := os.WriteFile(crushPath, original, 0600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err := run([]string{"auto"}, &out)
	if err == nil || !strings.Contains(err.Error(), "crush: shared catalog has no Crush-compatible models") {
		t.Fatalf("expected Crush-specific error, got %v", err)
	}
	if strings.Count(out.String(), "Synced") != 5 {
		t.Fatalf("other destinations were not attempted: %s", out.String())
	}
	data, err := os.ReadFile(crushPath)
	if err != nil || string(data) != string(original) {
		t.Fatalf("Crush config changed on failure: %s, %v", data, err)
	}
}

func TestAutoStopsWhenImportFails(t *testing.T) {
	home := isolatedHome(t)
	piPath := filepath.Join(home, ".pi", "agent", "models.json")
	if err := os.MkdirAll(filepath.Dir(piPath), 0700); err != nil {
		t.Fatal(err)
	}
	original := []byte(`{"providers":{"keep":{}}}`)
	if err := os.WriteFile(piPath, original, 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"auto"}, {"auto", "--init"}} {
		err := run(args, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "opencode import:") {
			t.Fatalf("expected import error for %v, got %v", args, err)
		}
		data, err := os.ReadFile(piPath)
		if err != nil || string(data) != string(original) {
			t.Fatalf("%v changed destination after failed import: %s, %v", args, data, err)
		}
	}
}

func TestToAllContinuesAfterDestinationFailure(t *testing.T) {
	home := isolatedHome(t)
	models := filepath.Join(home, ".config", "resync", "models.json")
	mcp := filepath.Join(home, ".config", "resync", "mcp.json")
	if err := writeJSON(models, Catalog{Version: 1, Providers: []Provider{{Name: "gateway", API: "openai-completions", BaseURL: "https://example.com/v1", Models: []Model{{ID: "model"}}}}}); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(mcp, MCPCatalog{Version: 1, Servers: []MCPServer{{Name: "tool", Config: json.RawMessage(`{"command":"npx"}`)}}}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err := run([]string{"--all"}, &out)
	if err == nil || !strings.Contains(err.Error(), "zed:") || !strings.Contains(err.Error(), "positive contextWindow") || !strings.Contains(err.Error(), "crush:") {
		t.Fatalf("expected labeled Zed failure: %v", err)
	}
	if !strings.Contains(out.String(), "Antigravity CLI") {
		t.Fatalf("later destination was not attempted: %s", out.String())
	}
	if _, err := os.Stat(filepath.Join(home, ".gemini", "config", "mcp_config.json")); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateCommandHelpAndVersion(t *testing.T) {
	var out bytes.Buffer
	if err := run([]string{"update", "--help"}, &out); err != nil || !strings.Contains(out.String(), "--package") {
		t.Fatalf("missing update package flag: %s, %v", out.String(), err)
	}
	for _, args := range [][]string{{"--version"}, {"-v"}, {"version"}} {
		out.Reset()
		if err := run(args, &out); err != nil || out.String() != "resync version "+version+"\n" {
			t.Fatalf("%v: unexpected build version: %s, %v", args, out.String(), err)
		}
	}
	if err := run([]string{"version", "extra"}, io.Discard); err == nil {
		t.Fatal("unexpected version argument accepted")
	}
}

func TestCobraHelpAndArguments(t *testing.T) {
	var out bytes.Buffer
	if err := run([]string{"--help"}, &out); err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"get", "pi", "opencode", "zed", "crush", "claude", "agy", "auto"} {
		if !strings.Contains(out.String(), "  "+command+" ") {
			t.Fatalf("missing root command %q in help: %s", command, out.String())
		}
	}
	if !strings.Contains(out.String(), "--all") || !strings.Contains(out.String(), "--init") {
		t.Fatalf("missing root flags in help: %s", out.String())
	}
	out.Reset()
	if err := run([]string{"get", "--help"}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "--opencode-config") || !strings.Contains(out.String(), "--models") {
		t.Fatalf("missing get flags in help: %s", out.String())
	}
	out.Reset()
	if err := run([]string{"agy", "--help"}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "--agy-mcp") || !strings.Contains(out.String(), "--init") {
		t.Fatalf("missing command flags in help: %s", out.String())
	}
	if err := run([]string{"agy", "extra"}, io.Discard); err == nil {
		t.Fatal("unexpected positional argument accepted")
	}
	if err := run([]string{"to", "zed"}, io.Discard); err == nil {
		t.Fatal("removed to command accepted")
	}
	if err := run([]string{"from", "opencode"}, io.Discard); err == nil {
		t.Fatal("removed from command accepted")
	}
	if err := run([]string{"get", "extra"}, io.Discard); err == nil {
		t.Fatal("unexpected get argument accepted")
	}
}
