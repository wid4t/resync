package copilot

import (
	"encoding/json"
	"fmt"
	"regexp"
	"runtime"
	"strings"

	"resync/shared"
)

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Models maps supported provider families into Copilot's BYOK registry.
func Models(catalog shared.Catalog) ([]map[string]any, []map[string]any, error) {
	providers := []map[string]any{}
	models := []map[string]any{}
	seenProviders := map[string]bool{}
	for _, p := range catalog.Providers {
		var kind, wire string
		switch p.API {
		case "openai-completions":
			kind, wire = "openai", "completions"
		case "openai-responses":
			kind, wire = "openai", "responses"
		case "anthropic-messages":
			kind = "anthropic"
		default:
			continue
		}
		if p.Name == "" || strings.Contains(p.Name, "/") || p.BaseURL == "" {
			return nil, nil, fmt.Errorf("provider %q needs a name without / and a baseUrl", p.Name)
		}
		key := strings.ToLower(p.Name)
		if seenProviders[key] {
			return nil, nil, fmt.Errorf("duplicate provider %q", p.Name)
		}
		seenProviders[key] = true
		if len(p.Models) == 0 {
			continue
		}
		name := "sync-" + p.Name
		provider := map[string]any{"name": name, "type": kind, "baseUrl": p.BaseURL}
		if wire != "" {
			provider["wireApi"] = wire
		} else {
			provider["baseUrl"] = strings.TrimSuffix(strings.TrimSuffix(p.BaseURL, "/"), "/v1")
		}

		if strings.HasPrefix(p.APIKey, "$") {
			name := strings.TrimPrefix(p.APIKey, "$")
			if strings.HasPrefix(name, "{") && strings.HasSuffix(name, "}") {
				name = name[1 : len(name)-1]
			}
			if !envName.MatchString(name) {
				return nil, nil, fmt.Errorf("provider %q: invalid API key environment reference", p.Name)
			}
			if runtime.GOOS == "windows" {
				provider["apiKeyCommand"] = `powershell.exe -NoProfile -NonInteractive -Command "[Environment]::GetEnvironmentVariable('` + name + `')"`
			} else {
				provider["apiKeyCommand"] = "printenv " + name
			}
		} else if p.APIKey != "" {
			provider["apiKey"] = p.APIKey
		}
		seenModels := map[string]bool{}
		for _, m := range p.Models {
			k := strings.ToLower(m.ID)
			if m.ID == "" || seenModels[k] {
				return nil, nil, fmt.Errorf("provider %q has empty or duplicate model id %q", p.Name, m.ID)
			}
			seenModels[k] = true
			if m.ContextWindow < 0 || m.MaxTokens < 0 || uint64(m.ContextWindow) > 4294967295 || uint64(m.MaxTokens) > 4294967295 {
				return nil, nil, fmt.Errorf("provider %q model %q has invalid token limits", p.Name, m.ID)
			}
			model := map[string]any{"provider": name, "id": m.ID}
			if m.Name != "" {
				model["name"] = m.Name
			}
			if m.ContextWindow > 0 {
				model["maxContextWindowTokens"] = m.ContextWindow
			}
			if m.MaxTokens > 0 {
				model["maxOutputTokens"] = m.MaxTokens
			}
			for _, input := range m.Input {
				if input == "image" {
					model["capabilities"] = map[string]any{"supports": map[string]any{"vision": true}}
					break
				}
			}
			models = append(models, model)
		}
		providers = append(providers, provider)
	}
	return providers, models, nil
}

// MCP maps normalized MCP server definitions to Copilot's configuration.
func MCP(catalog shared.MCPCatalog) (map[string]json.RawMessage, []string, error) {
	servers := map[string]json.RawMessage{}
	seen := map[string]bool{}
	var warnings []string
	for _, server := range catalog.Servers {
		if server.Name == "" || seen[server.Name] {
			return nil, nil, fmt.Errorf("duplicate or empty MCP server name %q", server.Name)
		}
		seen[server.Name] = true
		var source struct {
			Type    string            `json:"type"`
			Command string            `json:"command"`
			Args    []string          `json:"args"`
			Env     map[string]string `json:"env"`
			Cwd     string            `json:"cwd"`
			URL     string            `json:"url"`
			Headers map[string]string `json:"headers"`
		}
		if err := json.Unmarshal(server.Config, &source); err != nil {
			return nil, nil, fmt.Errorf("MCP server %q: %w", server.Name, err)
		}
		if source.Command == "" && source.URL == "" {
			warnings = append(warnings, fmt.Sprintf("skipping MCP server %q (no command or url)", server.Name))
			continue
		}
		if source.Command != "" && source.URL != "" {
			return nil, nil, fmt.Errorf("MCP server %q has both command and url", server.Name)
		}
		if source.Type != "" && source.Type != "stdio" && source.Type != "http" && source.Type != "sse" {
			warnings = append(warnings, fmt.Sprintf("skipping MCP server %q (unsupported type %q)", server.Name, source.Type))
			continue
		}
		target := map[string]any{"tools": []string{"*"}}
		if source.Command != "" {
			if source.Type == "http" || source.Type == "sse" {
				return nil, nil, fmt.Errorf("MCP server %q: remote type requires url", server.Name)
			}
			target["type"] = "local"
			target["command"] = source.Command
			if source.Args == nil {
				source.Args = []string{}
			}
			target["args"] = source.Args
			if len(source.Env) > 0 {
				target["env"] = source.Env
			}
			if source.Cwd != "" {
				target["cwd"] = source.Cwd
			}
		} else {
			if source.Type == "stdio" {
				return nil, nil, fmt.Errorf("MCP server %q: stdio type requires command", server.Name)
			}
			target["type"] = "http"
			if source.Type == "sse" {
				target["type"] = "sse"
			}
			target["url"] = source.URL
			if len(source.Headers) > 0 {
				target["headers"] = source.Headers
			}
		}
		data, err := json.Marshal(target)
		if err != nil {
			return nil, nil, err
		}
		servers[server.Name] = data
	}
	return servers, warnings, nil
}
