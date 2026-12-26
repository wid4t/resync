package pi

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"resync/shared"
)

var serverName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func Models(catalog shared.Catalog) (map[string]json.RawMessage, error) {
	providers := make(map[string]json.RawMessage)
	for _, p := range catalog.Providers {
		if p.Name == "" || p.BaseURL == "" || len(p.Models) == 0 {
			return nil, fmt.Errorf("provider %q needs name, baseUrl and models", p.Name)
		}
		if p.API != "openai-completions" && p.API != "openai-responses" && p.API != "anthropic-messages" {
			return nil, fmt.Errorf("provider %q has unsupported api %q", p.Name, p.API)
		}
		if _, exists := providers["sync-"+p.Name]; exists {
			return nil, fmt.Errorf("duplicate provider %q", p.Name)
		}
		for _, model := range p.Models {
			if model.ID == "" {
				return nil, fmt.Errorf("provider %q contains model without id", p.Name)
			}
		}
		baseURL := p.BaseURL
		if p.API == "anthropic-messages" {
			baseURL = strings.TrimSuffix(baseURL, "/v1")
		}
		payload, err := json.Marshal(struct {
			BaseURL string         `json:"baseUrl"`
			API     string         `json:"api"`
			APIKey  string         `json:"apiKey,omitempty"`
			Models  []shared.Model `json:"models"`
		}{baseURL, p.API, p.APIKey, p.Models})
		if err != nil {
			return nil, err
		}
		providers["sync-"+p.Name] = payload
	}
	return providers, nil
}

func MCP(catalog shared.MCPCatalog) (map[string]json.RawMessage, []string, error) {
	servers := make(map[string]json.RawMessage)
	warnings := []string{}
	seen := make(map[string]bool)
	for _, server := range catalog.Servers {
		var config map[string]json.RawMessage
		if err := json.Unmarshal(server.Config, &config); err != nil || config == nil {
			return nil, nil, fmt.Errorf("MCP server %q: expected config object: %v", server.Name, err)
		}
		if len(config["command"]) == 0 && len(config["url"]) == 0 {
			warnings = append(warnings, fmt.Sprintf("skipping MCP server %q (no command or url; Zed extensions cannot run in Pi)", server.Name))
			continue
		}
		if !serverName.MatchString(server.Name) {
			return nil, nil, fmt.Errorf("MCP server %q: Pi names allow only letters, digits, _ and -", server.Name)
		}
		key := strings.ReplaceAll(server.Name, "-", "_")
		if seen[key] {
			return nil, nil, fmt.Errorf("MCP server %q: Pi treats - and _ as the same server name", server.Name)
		}
		seen[key] = true
		compatible := map[string]json.RawMessage{"enabled": json.RawMessage(`false`)}
		for _, field := range []string{"command", "args", "env", "cwd", "url", "headers", "description", "timeout"} {
			if value, exists := config[field]; exists {
				compatible[field] = value
			}
		}
		payload, err := json.Marshal(compatible)
		if err != nil {
			return nil, nil, err
		}
		servers[server.Name] = payload
	}
	return servers, warnings, nil
}
