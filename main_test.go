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
	if err := run([]string{"to", "pi", "--init", "--models", catalogPath, "--pi-models", piPath}, io.Discard); err != nil {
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
	if err := run([]string{"to", "--all"}, &out); err != nil {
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
	err := run([]string{"to", "--all"}, &out)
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

func TestCobraHelpAndArguments(t *testing.T) {
	var out bytes.Buffer
	if err := run([]string{"to", "agy", "--help"}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "--agy-mcp") || !strings.Contains(out.String(), "--init") {
		t.Fatalf("missing command flags in help: %s", out.String())
	}
	if err := run([]string{"to", "agy", "extra"}, io.Discard); err == nil {
		t.Fatal("unexpected positional argument accepted")
	}
	if err := run([]string{"from", "zed"}, io.Discard); err == nil {
		t.Fatal("removed from zed command accepted")
	}
}
