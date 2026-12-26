package omp

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"resync/shared"
)

var envKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Models maps shared providers to OMP custom provider definitions.
func Models(catalog shared.Catalog) (map[string]any, error) {
	providers := make(map[string]any)
	for _, p := range catalog.Providers {
		if p.Name == "" || p.BaseURL == "" || len(p.Models) == 0 {
			return nil, fmt.Errorf("provider %q needs name, baseUrl and models", p.Name)
		}
		if _, exists := providers["sync-"+p.Name]; exists {
			return nil, fmt.Errorf("duplicate provider %q", p.Name)
		}
		switch p.API {
		case "openai-completions", "openai-responses", "azure-openai-responses", "anthropic-messages", "google-generative-ai", "google-vertex", "bedrock-converse-stream":
		default:
			return nil, fmt.Errorf("provider %q has unsupported api %q", p.Name, p.API)
		}
		models := make([]map[string]any, 0, len(p.Models))
		seen := make(map[string]bool)
		for _, m := range p.Models {
			if m.ID == "" || seen[m.ID] {
				return nil, fmt.Errorf("provider %q has duplicate or empty model id %q", p.Name, m.ID)
			}
			seen[m.ID] = true
			model := map[string]any{"id": m.ID}
			if m.Name != "" {
				model["name"] = m.Name
			}
			if m.ContextWindow != 0 {
				model["contextWindow"] = m.ContextWindow
			}
			if m.MaxTokens != 0 {
				model["maxTokens"] = m.MaxTokens
			}
			if len(m.Input) > 0 {
				model["input"] = m.Input
			}
			if m.Reasoning {
				model["reasoning"] = true
			}
			models = append(models, model)
		}
		baseURL := p.BaseURL
		if p.API == "anthropic-messages" {
			baseURL = strings.TrimSuffix(baseURL, "/v1")
		}
		provider := map[string]any{"baseUrl": baseURL, "api": p.API, "models": models}
		if p.APIKey == "" {
			provider["auth"] = "none"
		} else {
			key := p.APIKey
			if strings.HasPrefix(key, "${") && strings.HasSuffix(key, "}") && envKey.MatchString(key[2:len(key)-1]) {
				key = key[2 : len(key)-1]
			} else if strings.HasPrefix(key, "$") && envKey.MatchString(key[1:]) {
				key = key[1:]
			}
			provider["apiKey"] = key
		}
		providers["sync-"+p.Name] = provider
	}
	return providers, nil
}

// MCP maps servers to OMP definitions, disabled by default like other destinations.
func MCP(catalog shared.MCPCatalog) (map[string]json.RawMessage, []string, error) {
	servers := make(map[string]json.RawMessage)
	var warnings []string
	for _, server := range catalog.Servers {
		var config map[string]json.RawMessage
		if err := json.Unmarshal(server.Config, &config); err != nil || config == nil {
			return nil, nil, fmt.Errorf("MCP server %q: expected config object: %v", server.Name, err)
		}
		var command, url, transport string
		for key, dest := range map[string]*string{"command": &command, "url": &url, "type": &transport} {
			if raw, ok := config[key]; ok {
				if err := json.Unmarshal(raw, dest); err != nil {
					return nil, nil, fmt.Errorf("MCP server %q: invalid %s: %w", server.Name, key, err)
				}
			}
		}
		if command == "" && url == "" {
			warnings = append(warnings, fmt.Sprintf("skipping MCP server %q (no command or url)", server.Name))
			continue
		}
		if server.Name == "" {
			return nil, nil, fmt.Errorf("empty MCP server name")
		}
		if _, exists := servers[server.Name]; exists {
			return nil, nil, fmt.Errorf("duplicate MCP server %q", server.Name)
		}
		if command != "" && url != "" {
			return nil, nil, fmt.Errorf("MCP server %q has both command and url", server.Name)
		}
		compatible := map[string]json.RawMessage{"enabled": json.RawMessage(`false`)}
		for _, field := range []string{"command", "args", "env", "cwd", "url", "headers", "timeout", "oauth", "instructions"} {
			if value, exists := config[field]; exists {
				compatible[field] = value
			}
		}
		if url != "" {
			if transport == "" || transport == "remote" {
				transport = "http"
			}
			if transport != "http" && transport != "sse" {
				return nil, nil, fmt.Errorf("MCP server %q: unsupported remote type %q", server.Name, transport)
			}
			compatible["type"], _ = json.Marshal(transport)
		} else if transport != "" && transport != "stdio" && transport != "local" {
			return nil, nil, fmt.Errorf("MCP server %q: unsupported local type %q", server.Name, transport)
		}
		payload, err := json.Marshal(compatible)
		if err != nil {
			return nil, nil, err
		}
		servers[server.Name] = payload
	}
	return servers, warnings, nil
}
