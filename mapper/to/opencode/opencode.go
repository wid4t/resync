package opencode

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"resync/shared"
)

var mcpEnvReference = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)
var keyName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

type model struct {
	ModelID      string         `json:"modelID"`
	Name         string         `json:"name,omitempty"`
	Capabilities map[string]any `json:"capabilities,omitempty"`
	Limit        map[string]int `json:"limit,omitempty"`
}

type provider struct {
	Package  string            `json:"package"`
	Env      []string          `json:"env,omitempty"`
	Settings map[string]string `json:"settings"`
	Models   map[string]model  `json:"models"`
}

func Models(catalog shared.Catalog) (map[string]json.RawMessage, error) {
	providers := make(map[string]json.RawMessage)
	for _, p := range catalog.Providers {
		if p.Name == "" || strings.ContainsAny(p.Name, "/#") || p.BaseURL == "" || len(p.Models) == 0 {
			return nil, fmt.Errorf("provider %q needs a name without / or #, baseUrl and models", p.Name)
		}
		if _, exists := providers[p.Name]; exists {
			return nil, fmt.Errorf("duplicate provider %q", p.Name)
		}
		var pkg string
		switch p.API {
		case "anthropic-messages":
			pkg = "@opencode/ai/providers/anthropic-compatible"
		case "openai-completions":
			pkg = "@opencode/ai/providers/openai-compatible"
		case "openai-responses":
			pkg = "@opencode/ai/providers/openai-compatible/responses"
		default:
			return nil, fmt.Errorf("provider %q has unsupported api %q", p.Name, p.API)
		}
		mapped := provider{Package: pkg, Settings: map[string]string{"baseURL": p.BaseURL}, Models: make(map[string]model)}
		if strings.HasPrefix(p.APIKey, "!") {
			return nil, fmt.Errorf("provider %q: OpenCode does not support Pi !command API keys", p.Name)
		}
		if key, ok := apiKeyEnv(p.APIKey); ok {
			mapped.Env = []string{key}
			mapped.Settings["apiKey"] = "{env:" + key + "}"
		} else if p.APIKey != "" {
			mapped.Settings["apiKey"] = p.APIKey
		}
		for _, m := range p.Models {
			if m.ID == "" || strings.Contains(m.ID, "#") {
				return nil, fmt.Errorf("provider %q has invalid model id %q", p.Name, m.ID)
			}
			if _, exists := mapped.Models[m.ID]; exists {
				return nil, fmt.Errorf("provider %q has duplicate model %q", p.Name, m.ID)
			}
			model := model{ModelID: m.ID, Name: m.Name}
			if m.ContextWindow > 0 {
				model.Limit = map[string]int{"context": m.ContextWindow}
			}
			if m.MaxTokens > 0 {
				if model.Limit == nil {
					model.Limit = make(map[string]int)
				}
				model.Limit["output"] = m.MaxTokens
			}
			if len(m.Input) > 0 {
				model.Capabilities = map[string]any{"input": m.Input, "output": []string{"text"}}
			}
			if m.Reasoning {
				if model.Capabilities == nil {
					model.Capabilities = make(map[string]any)
				}
				model.Capabilities["reasoning"] = map[string]bool{"supported": true}
			}
			mapped.Models[m.ID] = model
		}
		payload, err := json.Marshal(mapped)
		if err != nil {
			return nil, err
		}
		providers[p.Name] = payload
	}
	return providers, nil
}

func apiKeyEnv(value string) (string, bool) {
	key := strings.TrimPrefix(value, "$")
	if strings.HasPrefix(value, "${") && strings.HasSuffix(value, "}") {
		key = strings.TrimSuffix(strings.TrimPrefix(value, "${"), "}")
	}
	return key, key != value && keyName.MatchString(key)
}

func MCP(catalog shared.MCPCatalog) (map[string]json.RawMessage, []string, error) {
	servers := make(map[string]json.RawMessage)
	warnings := []string{}
	for _, server := range catalog.Servers {
		var source struct {
			Command string            `json:"command"`
			Args    []string          `json:"args"`
			Env     map[string]string `json:"env"`
			Cwd     string            `json:"cwd"`
			URL     string            `json:"url"`
			Headers map[string]string `json:"headers"`
			Enabled *bool             `json:"enabled"`
		}
		if err := json.Unmarshal(server.Config, &source); err != nil {
			return nil, nil, fmt.Errorf("MCP server %q: %w", server.Name, err)
		}
		if source.Command == "" && source.URL == "" {
			warnings = append(warnings, fmt.Sprintf("skipping MCP server %q (no command or url)", server.Name))
			continue
		}
		if server.Name == "" {
			return nil, nil, fmt.Errorf("duplicate or empty MCP server name %q", server.Name)
		}
		if _, exists := servers[server.Name]; exists {
			return nil, nil, fmt.Errorf("duplicate or empty MCP server name %q", server.Name)
		}
		var target map[string]any
		if source.Command != "" && source.URL != "" {
			return nil, nil, fmt.Errorf("MCP server %q has both command and url", server.Name)
		}
		if source.Command != "" {
			command := append([]string{source.Command}, source.Args...)
			for i := range command {
				command[i] = openCodeEnv(command[i])
			}
			target = map[string]any{"type": "local", "command": command}
			if source.Cwd != "" {
				target["cwd"] = openCodeEnv(source.Cwd)
			}
			if len(source.Env) > 0 {
				environment := make(map[string]string, len(source.Env))
				for key, value := range source.Env {
					environment[key] = openCodeEnv(value)
				}
				target["environment"] = environment
			}
		} else {
			target = map[string]any{"type": "remote", "url": openCodeEnv(source.URL)}
			if len(source.Headers) > 0 {
				headers := make(map[string]string, len(source.Headers))
				for key, value := range source.Headers {
					headers[key] = openCodeEnv(value)
					if strings.EqualFold(key, "Authorization") {
						target["oauth"] = false
					}
				}
				target["headers"] = headers
			}
		}
		if source.Enabled != nil && !*source.Enabled {
			target["disabled"] = true
		}
		payload, err := json.Marshal(target)
		if err != nil {
			return nil, nil, err
		}
		servers[server.Name] = payload
	}
	return servers, warnings, nil
}

func openCodeEnv(value string) string {
	return mcpEnvReference.ReplaceAllString(value, "{env:$1}")
}
