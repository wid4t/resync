package antigravity

import (
	"encoding/json"
	"fmt"

	"resync/shared"
)

// MCP converts transport fields into the Antigravity CLI mcp_config.json schema.
func MCP(catalog shared.MCPCatalog) (map[string]json.RawMessage, []string, error) {
	servers := make(map[string]json.RawMessage)
	var warnings []string
	for _, server := range catalog.Servers {
		var source struct {
			Command        string            `json:"command"`
			Args           []string          `json:"args"`
			Env            map[string]string `json:"env"`
			Cwd            string            `json:"cwd"`
			URL            string            `json:"url"`
			ServerURL      string            `json:"serverUrl"`
			Headers        map[string]string `json:"headers"`
			Enabled        *bool             `json:"enabled"`
			Disabled       bool              `json:"disabled"`
			Timeout        *int              `json:"timeout"`
			TimeoutSeconds *int              `json:"timeoutSeconds"`
			OAuth          json.RawMessage   `json:"oauth"`
		}
		if err := json.Unmarshal(server.Config, &source); err != nil {
			return nil, nil, fmt.Errorf("MCP server %q: %w", server.Name, err)
		}
		if server.Name == "" {
			return nil, nil, fmt.Errorf("MCP server has empty name")
		}
		url := source.URL
		if source.ServerURL != "" {
			if url != "" && url != source.ServerURL {
				return nil, nil, fmt.Errorf("MCP server %q has conflicting url and serverUrl", server.Name)
			}
			url = source.ServerURL
		}
		if source.Command == "" && url == "" {
			warnings = append(warnings, fmt.Sprintf("skipping MCP server %q (no command or url; Zed extensions cannot run in Antigravity CLI)", server.Name))
			continue
		}
		if source.Command != "" && url != "" {
			return nil, nil, fmt.Errorf("MCP server %q has both command and url", server.Name)
		}
		if _, exists := servers[server.Name]; exists {
			return nil, nil, fmt.Errorf("duplicate MCP server %q", server.Name)
		}
		target := make(map[string]any)
		if source.Command != "" {
			target["command"] = source.Command
			if len(source.Args) > 0 {
				target["args"] = source.Args
			}
			if len(source.Env) > 0 {
				target["env"] = source.Env
			}
			if source.Cwd != "" {
				target["cwd"] = source.Cwd
			}
		} else {
			target["serverUrl"] = url
			if len(source.Headers) > 0 {
				target["headers"] = source.Headers
			}
			if len(source.OAuth) > 0 && string(source.OAuth) != "null" {
				target["oauth"] = source.OAuth
			}
		}
		if source.Disabled || source.Enabled != nil && !*source.Enabled {
			target["disabled"] = true
		}
		if source.TimeoutSeconds != nil {
			target["timeoutSeconds"] = *source.TimeoutSeconds
		} else if source.Timeout != nil {
			target["timeoutSeconds"] = *source.Timeout
		}
		payload, err := json.Marshal(target)
		if err != nil {
			return nil, nil, err
		}
		servers[server.Name] = payload
	}
	return servers, warnings, nil
}
