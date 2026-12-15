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
	original := []byte(`{"providers":{"existing":{"models":[{"id":"keep"}]}}}`)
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
	if !strings.Contains(string(data), `"id": "test"`) || strings.Contains(string(data), `"id": "keep"`) {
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
	if len(result) != 2 || len(providers) != 1 || providers["new"] == nil || strings.Contains(string(data), "old") {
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
			if got.Providers["commandcode-anthropic"].BaseURL != "https://api.commandcode.ai/provider" || got.Providers["gateway"].BaseURL != "https://gateway.example/v1" {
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
	return home
}

func TestToAllMergesEveryDestination(t *testing.T) {
	home := isolatedHome(t)
	sharedDir := filepath.Join(home, ".config", "resync")
	if err := writeJSON(filepath.Join(sharedDir, "models.json"), Catalog{Version: 1, Providers: []Provider{{Name: "gateway", API: "openai-completions", BaseURL: "https://example.com/v1", Models: []Model{{ID: "model", ContextWindow: 128000}}}}}); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(filepath.Join(sharedDir, "mcp.json"), MCPCatalog{Version: 1, Servers: []MCPServer{{Name: "tool", Config: json.RawMessage(`{"command":"npx","args":["tool"]}`)}}}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := run([]string{"--all"}, &out); err != nil {
		t.Fatal(err)
	}
	if strings.Count(out.String(), "Synced") != 4 {
		t.Fatalf("expected four destinations: %s", out.String())
	}
	for _, path := range []string{
		filepath.Join(home, ".pi", "agent", "models.json"),
		filepath.Join(home, ".config", "opencode", "opencode.json"),
		filepath.Join(home, "AppData", "Roaming", "Zed", "settings.json"),
		filepath.Join(home, ".gemini", "config", "mcp_config.json"),
	} {
		data, err := os.ReadFile(path)
		if err != nil || !json.Valid(data) {
			t.Fatalf("missing or invalid destination %s: %v", path, err)
		}
	}
}

func TestToAllInitUsesEachDestinationInitBehavior(t *testing.T) {
	home := isolatedHome(t)
	sharedDir := filepath.Join(home, ".config", "resync")
	if err := writeJSON(filepath.Join(sharedDir, "models.json"), Catalog{Version: 1, Providers: []Provider{{Name: "gateway", API: "openai-completions", BaseURL: "https://example.com/v1", Models: []Model{{ID: "model", ContextWindow: 128000}}}}}); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(filepath.Join(sharedDir, "mcp.json"), MCPCatalog{Version: 1, Servers: []MCPServer{{Name: "tool", Config: json.RawMessage(`{"command":"npx"}`)}}}); err != nil {
		t.Fatal(err)
	}
	piPath := filepath.Join(home, ".pi", "agent", "models.json")
	openPath := filepath.Join(home, ".config", "opencode", "opencode.json")
	zedPath := filepath.Join(home, "AppData", "Roaming", "Zed", "settings.json")
	agyPath := filepath.Join(home, ".gemini", "config", "mcp_config.json")
	for path, contents := range map[string]string{
		piPath:   `{"providers":{"old":{}},"modelOverrides":{"old":{}}}`,
		openPath: `{"providers":{"old":{}},"theme":"dark","mcp":{"servers":{"existing":{"type":"local","command":["old"]}}}}`,
		zedPath:  `{"theme":"dark","language_models":{"openai_compatible":{"old":{}},"other":{"keep":true}},"context_servers":{"existing":{"command":"old"}}}`,
		agyPath:  `{"mcpServers":{"old":{}},"otherSetting":true}`,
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
	if strings.Count(out.String(), "Synced") != 4 {
		t.Fatalf("expected four destinations: %s", out.String())
	}
	for _, check := range []struct {
		path   string
		absent []string
		kept   []string
	}{
		{piPath, []string{`"old"`, `"modelOverrides"`}, []string{`"gateway"`}},
		{openPath, []string{`"old":`}, []string{`"gateway"`, `"theme": "dark"`, `"existing"`}},
		{zedPath, []string{`"old":`}, []string{`"gateway"`, `"theme": "dark"`, `"existing"`, `"other"`}},
		{agyPath, []string{`"old"`, `"otherSetting"`}, []string{`"tool"`}},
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
	source := `{"providers":{"gateway":{"package":"@opencode/ai/providers/openai-compatible","settings":{"baseURL":"https://example.com/v1"},"models":{"model":{"limit":{"context":128000}}}},"commandcode-anthropic":{"package":"@opencode/ai/providers/anthropic-compatible","settings":{"baseURL":"https://api.commandcode.ai/provider/v1"},"models":{"claude":{"limit":{"context":128000}}}}},"mcp":{"servers":{"tool":{"type":"local","command":["npx"]}}}}`
	if err := os.WriteFile(openPath, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	piPath := filepath.Join(home, ".pi", "agent", "models.json")
	agyPath := filepath.Join(home, ".gemini", "config", "mcp_config.json")
	for path, contents := range map[string]string{
		piPath:  `{"providers":{"old":{}},"modelOverrides":{"old":{}}}`,
		agyPath: `{"mcpServers":{"old":{}},"otherSetting":true}`,
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	if err := run([]string{"auto"}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), "Imported OpenCode models") || strings.Count(out.String(), "Synced") != 4 {
		t.Fatalf("auto did not import before syncing all destinations: %s", out.String())
	}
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
	for _, path := range []string{piPath, openPath, zedPath, agyPath} {
		data, err := os.ReadFile(path)
		if err != nil || !json.Valid(data) {
			t.Fatalf("auto missing or invalid destination %s: %v", path, err)
		}
		if (path == piPath || path == agyPath) && (strings.Contains(string(data), `"old"`) || strings.Contains(string(data), `"modelOverrides"`) || strings.Contains(string(data), `"otherSetting"`)) {
			t.Fatalf("auto did not initialize %s: %s", path, data)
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
	err := run([]string{"auto"}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "opencode import:") {
		t.Fatalf("expected import error, got %v", err)
	}
	data, err := os.ReadFile(piPath)
	if err != nil || string(data) != string(original) {
		t.Fatalf("auto changed destination after failed import: %s, %v", data, err)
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
	if err == nil || !strings.Contains(err.Error(), "zed:") || !strings.Contains(err.Error(), "positive contextWindow") {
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
	for _, command := range []string{"get", "pi", "opencode", "zed", "claude", "agy", "auto"} {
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
