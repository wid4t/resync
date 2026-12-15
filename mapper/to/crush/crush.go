package crush

import (
	"encoding/json"
	"fmt"
	"strings"

	"resync/shared"
)

type model struct {
	ID               string          `json:"id"`
	Name             string          `json:"name"`
	ContextWindow    int             `json:"context_window"`
	DefaultMaxTokens int             `json:"default_max_tokens"`
	Pricing          map[string]int  `json:"pricing"`
	Reasoning        map[string]any  `json:"reasoning"`
	Capabilities     map[string]bool `json:"capabilities"`
}

type provider struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Type    string  `json:"type"`
	BaseURL string  `json:"base_url"`
	APIKey  string  `json:"api_key,omitempty"`
	Models  []model `json:"models"`
}

func Models(catalog shared.Catalog) (map[string]json.RawMessage, []string, error) {
	providers := make(map[string]json.RawMessage)
	var warnings []string
	for _, p := range catalog.Providers {
		if p.Name == "" || p.BaseURL == "" || len(p.Models) == 0 {
			return nil, nil, fmt.Errorf("provider %q needs name, baseUrl and models", p.Name)
		}
		if _, exists := providers[p.Name]; exists {
			return nil, nil, fmt.Errorf("duplicate provider %q", p.Name)
		}
		var kind string
		switch p.API {
		case "openai-completions":
			kind = "completions"
		case "openai-responses":
			kind = "responses"
		case "anthropic-messages":
			kind = "messages"
		default:
			return nil, nil, fmt.Errorf("provider %q has unsupported api %q", p.Name, p.API)
		}
		if strings.HasPrefix(p.APIKey, "!") {
			return nil, nil, fmt.Errorf("provider %q: Crush does not support Pi !command API keys", p.Name)
		}
		baseURL := p.BaseURL
		if p.API == "anthropic-messages" {
			baseURL = strings.TrimSuffix(baseURL, "/v1")
		}
		mapped := provider{ID: p.Name, Name: p.Name, Type: kind, BaseURL: baseURL, APIKey: p.APIKey}
		seen := make(map[string]bool)
		for _, m := range p.Models {
			if m.ID == "" || seen[m.ID] {
				return nil, nil, fmt.Errorf("provider %q has empty or duplicate model id %q", p.Name, m.ID)
			}
			seen[m.ID] = true
			if m.ContextWindow <= 0 || m.MaxTokens <= 0 {
				warnings = append(warnings, fmt.Sprintf("skipping Crush model %q/%q (contextWindow and maxTokens must be positive)", p.Name, m.ID))
				continue
			}
			name := m.Name
			if name == "" {
				name = m.ID
			}
			thinking := "never"
			if m.Reasoning {
				thinking = "toggleable"
			}
			vision, audio := false, false
			for _, input := range m.Input {
				switch input {
				case "image":
					vision = true
				case "audio":
					audio = true
				}
			}
			mapped.Models = append(mapped.Models, model{
				ID: m.ID, Name: name, ContextWindow: m.ContextWindow, DefaultMaxTokens: m.MaxTokens,
				Pricing:      map[string]int{"input": 0, "output": 0},
				Reasoning:    map[string]any{"thinking": thinking},
				Capabilities: map[string]bool{"vision": vision, "audio": audio},
			})
		}
		if len(mapped.Models) == 0 {
			warnings = append(warnings, fmt.Sprintf("skipping Crush provider %q (no models with context and output limits)", p.Name))
			continue
		}
		payload, err := json.Marshal(mapped)
		if err != nil {
			return nil, nil, err
		}
		providers[p.Name] = payload
	}
	return providers, warnings, nil
}

func MCP(catalog shared.MCPCatalog) (map[string]json.RawMessage, []string, error) {
	servers := make(map[string]json.RawMessage)
	var warnings []string
	seen := make(map[string]bool)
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
		if source.Command != "" && source.URL != "" {
			return nil, nil, fmt.Errorf("MCP server %q has both command and url", server.Name)
		}
		if source.Type != "" && source.Type != "stdio" && source.Type != "http" && source.Type != "sse" {
			warnings = append(warnings, fmt.Sprintf("skipping MCP server %q (unsupported type %q)", server.Name, source.Type))
			continue
		}
		mapped := make(map[string]any)
		if source.Command != "" {
			if source.Type == "http" || source.Type == "sse" {
				return nil, nil, fmt.Errorf("MCP server %q: remote type requires url", server.Name)
			}
			mapped["type"] = "stdio"
			mapped["command"] = source.Command
			if len(source.Args) > 0 {
				mapped["args"] = source.Args
			}
			if len(source.Env) > 0 {
				mapped["env"] = source.Env
			}
		} else {
			if source.Type == "stdio" {
				return nil, nil, fmt.Errorf("MCP server %q: stdio type requires command", server.Name)
			}
			mapped["type"] = "http"
			if source.Type == "sse" {
				mapped["type"] = "sse"
			}
			mapped["url"] = source.URL
			if len(source.Headers) > 0 {
				mapped["headers"] = source.Headers
			}
		}
		if source.Enabled != nil && !*source.Enabled {
			mapped["disabled"] = true
		}
		payload, err := json.Marshal(mapped)
		if err != nil {
			return nil, nil, err
		}
		servers[server.Name] = payload
	}
	return servers, warnings, nil
}
