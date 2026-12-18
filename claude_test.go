package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	mapper "resync/mapper/to/claude"
	"resync/shared"
)

func runClaude(args []string, input string) (string, error) {
	root, err := newRootCommand()
	if err != nil {
		return "", err
	}
	var output bytes.Buffer
	root.SetArgs(args)
	root.SetIn(strings.NewReader(input))
	root.SetOut(&output)
	root.SetErr(io.Discard)
	root.SilenceUsage = true
	root.SilenceErrors = true
	err = root.Execute()
	return output.String(), err
}

func TestClaudeModelSelection(t *testing.T) {
	catalog := shared.Catalog{Providers: []shared.Provider{
		{Name: "openai", API: "openai-completions", BaseURL: "https://openai.example/v1", Models: []shared.Model{{ID: "ignored"}}},
		{Name: "one", API: "anthropic-messages", BaseURL: "https://one.example/v1", Models: []shared.Model{{ID: "first"}, {ID: "second"}}},
		{Name: "two", API: "anthropic-messages", BaseURL: "https://two.example/v1", Models: []shared.Model{{ID: "third"}}},
	}}
	for _, tc := range []struct {
		provider, model, wantError string
	}{
		{"", "", "select one"},
		{"one", "", "select one"},
		{"missing", "first", "not found"},
		{"one", "missing", "not found"},
	} {
		_, _, _, err := mapper.Model(catalog, tc.provider, tc.model)
		if err == nil || !strings.Contains(err.Error(), tc.wantError) {
			t.Fatalf("Model(%q, %q): got %v; want %q", tc.provider, tc.model, err, tc.wantError)
		}
	}
	url, model, _, err := mapper.Model(catalog, "one", "second")
	if err != nil || url != "https://one.example" || model != "second" {
		t.Fatalf("selected wrong model: %q %q %v", url, model, err)
	}
	url, model, _, err = mapper.Model(catalog, "two", "")
	if err != nil || url != "https://two.example" || model != "third" {
		t.Fatalf("single model selection: %q %q %v", url, model, err)
	}
	_, _, _, err = mapper.Model(shared.Catalog{Providers: catalog.Providers[:1]}, "", "")
	if err == nil || !strings.Contains(err.Error(), "no anthropic-messages") {
		t.Fatalf("unexpected non-Anthropic selection: %v", err)
	}
}

func TestClaudeMCPMapping(t *testing.T) {
	catalog := shared.MCPCatalog{Servers: []shared.MCPServer{
		{Name: "local", Config: json.RawMessage(`{"command":"npx","args":["server"],"env":{"TOKEN":"${TOKEN}"}}`)},
		{Name: "remote", Config: json.RawMessage(`{"url":"${MCP_BASE_URL:-https://example.com}/mcp","headers":{"Authorization":"Bearer ${TOKEN}"}}`)},
		{Name: "disabled", Config: json.RawMessage(`{"command":"disabled-server","enabled":false}`)},
		{Name: "extension", Config: json.RawMessage(`{"extension":"zed"}`)},
	}}
	servers, disabled, warnings, err := mapper.MCP(catalog)
	if err != nil || len(servers) != 2 || len(disabled) != 1 || len(warnings) != 1 {
		t.Fatalf("mapped MCP: %v %v %v %v", servers, disabled, warnings, err)
	}
	if !strings.Contains(string(disabled["disabled"]), `"command":"disabled-server"`) || strings.Contains(string(disabled["disabled"]), `"enabled":false`) {
		t.Fatalf("disabled MCP mapping invalid: %s", disabled["disabled"])
	}
	if !strings.Contains(string(servers["local"]), `"type":"stdio"`) || !strings.Contains(string(servers["remote"]), `"type":"http"`) || !strings.Contains(string(servers["remote"]), `${MCP_BASE_URL:-https://example.com}/mcp`) {
		t.Fatalf("missing transport types or URL reference: %s %s", servers["local"], servers["remote"])
	}
	for _, url := range []string{"ftp://example.com/mcp", "${}/mcp", "${BAD NAME}/mcp"} {
		urlJSON, err := json.Marshal(url)
		if err != nil {
			t.Fatal(err)
		}
		_, _, _, err = mapper.MCP(shared.MCPCatalog{Servers: []shared.MCPServer{{Name: "remote", Config: json.RawMessage(`{"url":` + string(urlJSON) + `}`)}}})
		if err == nil || !strings.Contains(err.Error(), "unsupported URL") {
			t.Fatalf("accepted invalid MCP URL %q: %v", url, err)
		}
	}
}

func TestToClaudeMergeAndInit(t *testing.T) {
	for _, init := range []bool{false, true} {
		t.Run(map[bool]string{false: "merge", true: "init"}[init], func(t *testing.T) {
			dir := t.TempDir()
			models := filepath.Join(dir, "models.json")
			mcp := filepath.Join(dir, "mcp.json")
			settings := filepath.Join(dir, "settings.json")
			user := filepath.Join(dir, ".claude.json")
			if err := writeJSON(models, Catalog{Version: 1, Providers: []Provider{{Name: "gateway", API: "anthropic-messages", BaseURL: "https://gateway.example/v1", APIKey: "$GATEWAY_KEY", Models: []Model{{ID: "custom-model"}}}}}); err != nil {
				t.Fatal(err)
			}
			if err := writeJSON(mcp, MCPCatalog{Version: 1, Servers: []MCPServer{
				{Name: "new", Config: json.RawMessage(`{"command":"npx","args":["mcp"]}`)},
				{Name: "remote", Config: json.RawMessage(`{"url":"${MCP_BASE_URL:-https://example.com}/mcp"}`)},
				{Name: "disabled", Config: json.RawMessage(`{"command":"off","disabled":true}`)},
			}}); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(settings, []byte(`{"theme":"dark","env":{"ANTHROPIC_MODEL":"old-model","ANTHROPIC_DEFAULT_HAIKU_MODEL":"old-haiku","OTHER":"keep","ANTHROPIC_AUTH_TOKEN":"keep-token"},"model":"old-model"}`), 0600); err != nil {
				t.Fatal(err)
			}
			project := filepath.ToSlash(dir)
			if err := writeJSON(user, map[string]any{
				"projects": map[string]any{
					project: map[string]any{
						"trusted": true, "disabledMcpServers": []string{"manual"}, "mcpServers": map[string]any{"manual": map[string]string{"command": "keep"}},
					},
					"other-project": map[string]any{"trusted": true, "mcpServers": map[string]any{"other": map[string]string{"command": "keep"}}},
				},
				"mcpServers": map[string]any{"old": map[string]string{"command": "old"}, "new": map[string]string{"command": "global-new"}, "disabled": map[string]string{"command": "global-disabled"}},
			}); err != nil {
				t.Fatal(err)
			}
			args := []string{"claude", "--models", models, "--mcp", mcp, "--claude-settings", settings, "--claude-mcp", user, "--claude-project", dir}
			if init {
				args = append(args, "--init")
			}
			if _, err := runClaude(args, "1\n\n\n\n\n"); err != nil {
				t.Fatal(err)
			}
			var got struct {
				Theme string            `json:"theme"`
				Model string            `json:"model"`
				Env   map[string]string `json:"env"`
			}
			data, err := os.ReadFile(settings)
			if err != nil || json.Unmarshal(data, &got) != nil {
				t.Fatalf("read Claude settings: %s %v", data, err)
			}
			if got.Theme != "dark" || got.Model != "custom-model" || got.Env["ANTHROPIC_BASE_URL"] != "https://gateway.example" || got.Env["OTHER"] != "keep" || got.Env["ANTHROPIC_AUTH_TOKEN"] != "keep-token" || strings.Contains(string(data), "GATEWAY_KEY") {
				t.Fatalf("Claude settings overwritten or credential copied: %s", data)
			}
			if init && (got.Env["ANTHROPIC_MODEL"] != "" || got.Env["ANTHROPIC_DEFAULT_HAIKU_MODEL"] != "") {
				t.Fatalf("--init retained model overrides: %s", data)
			}
			if !init && (got.Env["ANTHROPIC_MODEL"] != "old-model" || got.Env["ANTHROPIC_DEFAULT_HAIKU_MODEL"] != "old-haiku") {
				t.Fatalf("merge removed model overrides: %s", data)
			}
			var mcpGot struct {
				Projects   json.RawMessage            `json:"projects"`
				MCPServers map[string]json.RawMessage `json:"mcpServers"`
			}
			data, err = os.ReadFile(user)
			if err != nil || json.Unmarshal(data, &mcpGot) != nil {
				t.Fatalf("read Claude user config: %s %v", data, err)
			}
			wantGlobal := 1
			if init {
				wantGlobal = 0
			}
			if len(mcpGot.Projects) == 0 || len(mcpGot.MCPServers) != wantGlobal || (!init && !strings.Contains(string(mcpGot.MCPServers["old"]), `"command":"old"`)) {
				t.Fatalf("Claude MCP init/merge damaged global config: %s", data)
			}
			var projects map[string]struct {
				Trusted    bool                       `json:"trusted"`
				Disabled   []string                   `json:"disabledMcpServers"`
				MCPServers map[string]json.RawMessage `json:"mcpServers"`
			}
			if err := json.Unmarshal(mcpGot.Projects, &projects); err != nil {
				t.Fatal(err)
			}
			entry := projects[project]
			wantLocal := 4
			if init {
				wantLocal = 3
			}
			if !entry.Trusted || len(entry.Disabled) != wantLocal || len(entry.MCPServers) != wantLocal || !strings.Contains(string(entry.MCPServers["disabled"]), `"command":"off"`) || !strings.Contains(string(entry.MCPServers["new"]), `"type":"stdio"`) || !strings.Contains(string(entry.MCPServers["remote"]), `${MCP_BASE_URL:-https://example.com}/mcp`) {
				t.Fatalf("Claude project MCP init/merge damaged existing config: %s", data)
			}
			wantDisabled := []string{"disabled", "new", "remote"}
			if !init {
				wantDisabled = []string{"disabled", "manual", "new", "remote"}
			}
			for i, name := range wantDisabled {
				if entry.Disabled[i] != name {
					t.Fatalf("Claude project MCP not disabled: %s", data)
				}
			}
			if !init && !strings.Contains(string(entry.MCPServers["manual"]), `"command":"keep"`) {
				t.Fatalf("Claude project MCP merge dropped existing server: %s", data)
			}
			if !projects["other-project"].Trusted || projects["other-project"].MCPServers["other"] == nil {
				t.Fatalf("Claude MCP sync changed another project: %s", data)
			}
		})
	}
}

func TestToClaudeDisabledMCPStaysProjectLocal(t *testing.T) {
	dir := t.TempDir()
	models := filepath.Join(dir, "models.json")
	mcp := filepath.Join(dir, "mcp.json")
	settings := filepath.Join(dir, "settings.json")
	user := filepath.Join(dir, ".claude.json")
	if err := writeJSON(models, Catalog{Version: 1, Providers: []Provider{{Name: "gateway", API: "anthropic-messages", BaseURL: "https://gateway.example", Models: []Model{{ID: "model"}}}}}); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(mcp, MCPCatalog{Version: 1, Servers: []MCPServer{{Name: "off", Config: json.RawMessage(`{"url":"https://example.com/mcp","enabled":false}`)}}}); err != nil {
		t.Fatal(err)
	}
	args := []string{"claude", "--models", models, "--mcp", mcp, "--claude-settings", settings, "--claude-mcp", user, "--claude-project", dir}
	for range 2 {
		if _, err := runClaude(args, "1\n\n\n\n\n"); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(user)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		MCPServers map[string]json.RawMessage `json:"mcpServers"`
		Projects   map[string]struct {
			MCPServers map[string]json.RawMessage `json:"mcpServers"`
			Disabled   []string                   `json:"disabledMcpServers"`
		} `json:"projects"`
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	project := got.Projects[filepath.ToSlash(dir)]
	if len(got.MCPServers) != 0 || len(project.MCPServers) != 1 || len(project.Disabled) != 1 || project.Disabled[0] != "off" || !strings.Contains(string(project.MCPServers["off"]), `"type":"http"`) {
		t.Fatalf("disabled MCP activated globally or duplicated: %s", data)
	}
}

func TestToClaudeIndependentModelSlots(t *testing.T) {
	for _, init := range []bool{false, true} {
		t.Run(map[bool]string{false: "merge", true: "init"}[init], func(t *testing.T) {
			dir := t.TempDir()
			models := filepath.Join(dir, "models.json")
			settings := filepath.Join(dir, "settings.json")
			if err := writeJSON(models, Catalog{Version: 1, Providers: []Provider{
				{Name: "gateway", API: "anthropic-messages", BaseURL: "https://gateway.example/v1", Models: []Model{
					{ID: "deepseek/deepseek-v4.1-flash"}, {ID: "glm-5.2"}, {ID: "sonnet-custom"},
				}},
			}}); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(settings, []byte(`{"model":"old","theme":"dark","env":{"ANTHROPIC_DEFAULT_SONNET_MODEL":"previous-sonnet","ANTHROPIC_DEFAULT_HAIKU_MODEL":"previous-haiku","OTHER":"keep"}}`), 0600); err != nil {
				t.Fatal(err)
			}
			args := []string{"claude", "--models", models, "--claude-settings", settings}
			if init {
				args = append(args, "--init")
			}
			if _, err := runClaude(args, "1\n2\n1\n\n\n"); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(settings)
			if err != nil {
				t.Fatal(err)
			}
			var got struct {
				Model string            `json:"model"`
				Theme string            `json:"theme"`
				Env   map[string]string `json:"env"`
			}
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatal(err)
			}
			if got.Model != "deepseek/deepseek-v4.1-flash" || got.Theme != "dark" || got.Env["OTHER"] != "keep" ||
				got.Env["ANTHROPIC_DEFAULT_OPUS_MODEL"] != "glm-5.2" || got.Env["ANTHROPIC_DEFAULT_FABLE_MODEL"] != "deepseek/deepseek-v4.1-flash" ||
				got.Env["ANTHROPIC_BASE_URL"] != "https://gateway.example" {
				t.Fatalf("wrong Claude Code model slots: %s", data)
			}
			if init && (got.Env["ANTHROPIC_DEFAULT_SONNET_MODEL"] != "" || got.Env["ANTHROPIC_DEFAULT_HAIKU_MODEL"] != "") {
				t.Fatalf("init kept unselected aliases: %s", data)
			}
			if !init && (got.Env["ANTHROPIC_DEFAULT_SONNET_MODEL"] != "previous-sonnet" || got.Env["ANTHROPIC_DEFAULT_HAIKU_MODEL"] != "previous-haiku") {
				t.Fatalf("merge removed unselected aliases: %s", data)
			}
		})
	}
}

func TestToClaudeInteractiveProviderAndEligibleModels(t *testing.T) {
	dir := t.TempDir()
	models := filepath.Join(dir, "models.json")
	settings := filepath.Join(dir, "settings.json")
	if err := writeJSON(models, Catalog{Version: 1, Providers: []Provider{
		{Name: "openai", API: "openai-completions", BaseURL: "https://openai.example/v1", Models: []Model{{ID: "ineligible"}}},
		{Name: "first", API: "anthropic-messages", BaseURL: "https://first.example/v1", Models: []Model{{ID: "first-model"}}},
		{Name: "gateway", API: "anthropic-messages", BaseURL: "https://gateway.example/v1", Models: []Model{{ID: "deepseek"}, {ID: "glm"}}},
	}}); err != nil {
		t.Fatal(err)
	}
	output, err := runClaude([]string{"claude", "--models", models, "--claude-settings", settings}, "3\n2\n1\n2\n1\n\n\n")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output, "ineligible") || !strings.Contains(output, "Select Claude Code provider") || !strings.Contains(output, "Choose a number between 1 and 2") || !strings.Contains(output, "Select Fable model") {
		t.Fatalf("unexpected interactive menu: %s", output)
	}
	data, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Model string            `json:"model"`
		Env   map[string]string `json:"env"`
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.Model != "deepseek" || got.Env["ANTHROPIC_DEFAULT_OPUS_MODEL"] != "glm" || got.Env["ANTHROPIC_DEFAULT_FABLE_MODEL"] != "deepseek" || got.Env["ANTHROPIC_BASE_URL"] != "https://gateway.example" {
		t.Fatalf("selected wrong provider/model: %s", data)
	}
}

func TestToClaudeInvalidSlotDoesNotWrite(t *testing.T) {
	dir := t.TempDir()
	models := filepath.Join(dir, "models.json")
	settings := filepath.Join(dir, "settings.json")
	if err := writeJSON(models, Catalog{Version: 1, Providers: []Provider{{Name: "gateway", API: "anthropic-messages", BaseURL: "https://gateway.example", Models: []Model{{ID: "valid"}}}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := runClaude([]string{"claude", "--models", models, "--claude-settings", settings}, "0\n1\n99\n"); err == nil || !strings.Contains(err.Error(), "input ended") {
		t.Fatalf("expected slot error, got %v", err)
	}
	if _, err := os.Stat(settings); !os.IsNotExist(err) {
		t.Fatalf("unexpected settings write: %v", err)
	}
}

func TestToClaudeAmbiguityDoesNotWrite(t *testing.T) {
	dir := t.TempDir()
	models := filepath.Join(dir, "models.json")
	settings := filepath.Join(dir, "settings.json")
	if err := writeJSON(models, Catalog{Version: 1, Providers: []Provider{
		{Name: "one", API: "anthropic-messages", BaseURL: "https://one.example", Models: []Model{{ID: "one"}}},
		{Name: "two", API: "anthropic-messages", BaseURL: "https://two.example", Models: []Model{{ID: "two"}}},
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := runClaude([]string{"claude", "--models", models, "--claude-settings", settings}, ""); err == nil || !strings.Contains(err.Error(), "input ended") {
		t.Fatalf("expected selection error, got %v", err)
	}
	if _, err := os.Stat(settings); !os.IsNotExist(err) {
		t.Fatalf("unexpected settings write: %v", err)
	}
}
