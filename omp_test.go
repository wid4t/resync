package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestOMPCLIMergeAndInit(t *testing.T) {
	for _, mode := range []string{"direct", "all", "auto"} {
		for _, init := range []bool{false, true} {
			name := mode + "/merge"
			if init {
				name = mode + "/init"
			}
			t.Run(name, func(t *testing.T) {
				home := isolatedHome(t)
				sharedDir := filepath.Join(home, ".config", "resync")
				models := filepath.Join(sharedDir, "models.json")
				mcp := filepath.Join(sharedDir, "mcp.json")
				if err := writeJSON(models, Catalog{Version: 1, Providers: []Provider{{Name: "gateway", API: "openai-completions", BaseURL: "https://example.com/v1", Models: []Model{{ID: "model", ContextWindow: 128000, MaxTokens: 4096}}}}}); err != nil {
					t.Fatal(err)
				}
				if err := writeJSON(mcp, MCPCatalog{Version: 1, Servers: []MCPServer{{Name: "tool", Config: json.RawMessage(`{"command":"npx","args":["tool"],"enabled":false}`)}}}); err != nil {
					t.Fatal(err)
				}

				modelsTarget := filepath.Join(home, ".omp", "agent", "models.yml")
				mcpTarget := filepath.Join(home, ".omp", "agent", "mcp.json")
				if err := os.MkdirAll(filepath.Dir(modelsTarget), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(modelsTarget, []byte("otherSetting: keep\nproviders:\n  old:\n    baseUrl: https://old.example.com\n"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(mcpTarget, []byte(`{"otherSetting":"keep","mcpServers":{"old":{"command":"keep"},"tool":{"command":"old","enabled":false}}}`), 0600); err != nil {
					t.Fatal(err)
				}

				var args []string
				switch mode {
				case "direct":
					args = []string{"omp", "--models", models, "--mcp", mcp, "--omp-models", modelsTarget, "--omp-mcp", mcpTarget}
				case "all":
					args = []string{"--all"}
				case "auto":
					openPath := filepath.Join(home, ".config", "opencode", "opencode.json")
					if err := os.MkdirAll(filepath.Dir(openPath), 0700); err != nil {
						t.Fatal(err)
					}
					source := `{"providers":{"gateway":{"package":"@opencode/ai/providers/openai-compatible/responses","settings":{"baseURL":"https://example.com/v1"},"models":{"model":{"limit":{"context":128000,"output":4096}}}}},"mcp":{"servers":{"tool":{"type":"local","command":["npx","tool"],"disabled":true}}}}`
					if err := os.WriteFile(openPath, []byte(source), 0600); err != nil {
						t.Fatal(err)
					}
					args = []string{"auto"}
				}
				if init {
					args = append(args, "--init")
				}
				if err := run(args, io.Discard); err != nil {
					t.Fatal(err)
				}

				data, err := os.ReadFile(modelsTarget)
				if err != nil {
					t.Fatal(err)
				}
				yaml := string(data)
				for _, pattern := range []string{`(?m)^providers:\s*$`, `(?m)^\s+sync-gateway:\s*$`, `(?m)^\s+.*model`} {
					if !regexp.MustCompile(pattern).MatchString(yaml) {
						t.Errorf("models YAML missing %s: %s", pattern, yaml)
					}
				}
				if regexp.MustCompile(`(?m)^\s+gateway:\s*$`).MatchString(yaml) {
					t.Errorf("unexpected unprefixed provider: %s", yaml)
				}
				oldProvider := regexp.MustCompile(`(?m)^\s+old:\s*$`).MatchString(yaml)
				if oldProvider == init {
					t.Errorf("wrong provider merge/init behavior: %s", yaml)
				}
				if !init && !strings.Contains(yaml, "otherSetting: keep") {
					t.Errorf("merge lost unrelated models setting: %s", yaml)
				}

				data, err = os.ReadFile(mcpTarget)
				if err != nil {
					t.Fatal(err)
				}
				var got struct {
					OtherSetting string                    `json:"otherSetting"`
					Servers      map[string]map[string]any `json:"mcpServers"`
				}
				if err := json.Unmarshal(data, &got); err != nil {
					t.Fatalf("invalid MCP JSON: %v: %s", err, data)
				}
				_, old := got.Servers["old"]
				if old == init || (!init && got.OtherSetting != "keep") {
					t.Errorf("wrong MCP merge/init behavior: %s", data)
				}
				tool, exists := got.Servers["tool"]
				if !exists || tool["command"] != "npx" {
					t.Errorf("MCP tool not updated: %s", data)
				}
				if tool["enabled"] != false {
					t.Errorf("disabled MCP tool activated: %s", data)
				}
			})
		}
	}
}
