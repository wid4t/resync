package claude

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"resync/shared"
)

var serverName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
var urlEnvPrefix = regexp.MustCompile(`^\$\{[A-Za-z_][A-Za-z0-9_]*(:-[^}]*)?\}`)

// Model selects one Anthropic-compatible endpoint and one model for Claude Code.
func Model(catalog shared.Catalog, providerName, modelID string) (string, string, []string, error) {
	var compatible []shared.Provider
	for _, provider := range catalog.Providers {
		if provider.API == "anthropic-messages" {
			compatible = append(compatible, provider)
		}
	}
	if len(compatible) == 0 {
		return "", "", nil, fmt.Errorf("shared catalog has no anthropic-messages providers")
	}
	if providerName == "" && len(compatible) != 1 {
		return "", "", nil, fmt.Errorf("multiple Anthropic-compatible providers; select one")
	}
	var selected *shared.Provider
	for i := range compatible {
		if providerName == "" || compatible[i].Name == providerName {
			if selected != nil {
				return "", "", nil, fmt.Errorf("duplicate provider %q", compatible[i].Name)
			}
			selected = &compatible[i]
		}
	}
	if selected == nil {
		return "", "", nil, fmt.Errorf("Anthropic-compatible provider %q not found", providerName)
	}
	if selected.Name == "" || selected.BaseURL == "" || len(selected.Models) == 0 {
		return "", "", nil, fmt.Errorf("provider %q needs name, baseUrl and models", selected.Name)
	}
	if modelID == "" && len(selected.Models) != 1 {
		return "", "", nil, fmt.Errorf("provider %q has multiple models; select one", selected.Name)
	}
	found := false
	seen := make(map[string]bool)
	for _, model := range selected.Models {
		if model.ID == "" || seen[model.ID] {
			return "", "", nil, fmt.Errorf("provider %q has empty or duplicate model ID %q", selected.Name, model.ID)
		}
		seen[model.ID] = true
		if modelID == "" || model.ID == modelID {
			found = true
			modelID = model.ID
		}
	}
	if !found {
		return "", "", nil, fmt.Errorf("model %q not found in provider %q", modelID, selected.Name)
	}
	var warnings []string
	if selected.APIKey != "" {
		warnings = append(warnings, fmt.Sprintf("provider %q: API key not copied; configure Claude Code credentials separately", selected.Name))
	}
	return strings.TrimSuffix(selected.BaseURL, "/v1"), modelID, warnings, nil
}

// Models resolves model IDs for independently configured Claude Code slots.
// All slots use the same provider because Claude Code has one ANTHROPIC_BASE_URL.
func Models(catalog shared.Catalog, providerName string, requested map[string]string) (string, map[string]string, []string, error) {
	if len(requested) == 0 {
		return "", nil, nil, fmt.Errorf("no Claude Code model slots selected")
	}
	resolved := make(map[string]string, len(requested))
	var baseURL string
	var warnings []string
	for _, slot := range []string{"default", "opus", "fable", "sonnet", "haiku"} {
		modelID, exists := requested[slot]
		if !exists {
			continue
		}
		url, model, notes, err := Model(catalog, providerName, modelID)
		if err != nil {
			return "", nil, nil, fmt.Errorf("%s model: %w", slot, err)
		}
		if baseURL != "" && baseURL != url {
			return "", nil, nil, fmt.Errorf("Claude Code slots must use one provider endpoint")
		}
		baseURL = url
		resolved[slot] = model
		if len(warnings) == 0 {
			warnings = notes
		}
	}
	if len(resolved) != len(requested) {
		return "", nil, nil, fmt.Errorf("unsupported Claude Code model slot")
	}
	return baseURL, resolved, warnings, nil
}

// MCP maps enabled servers to user scope and disabled servers to project-local scope.
func MCP(catalog shared.MCPCatalog) (map[string]json.RawMessage, map[string]json.RawMessage, []string, error) {
	servers := make(map[string]json.RawMessage)
	disabled := make(map[string]json.RawMessage)
	var warnings []string
	for _, server := range catalog.Servers {
		if !serverName.MatchString(server.Name) {
			return nil, nil, nil, fmt.Errorf("MCP server %q: Claude Code names allow only letters, digits, _ and -", server.Name)
		}
		var source struct {
			Type     string            `json:"type"`
			Command  string            `json:"command"`
			Args     []string          `json:"args"`
			Env      map[string]string `json:"env"`
			URL      string            `json:"url"`
			Headers  map[string]string `json:"headers"`
			Enabled  *bool             `json:"enabled"`
			Disabled bool              `json:"disabled"`
			Cwd      string            `json:"cwd"`
		}
		if err := json.Unmarshal(server.Config, &source); err != nil || string(server.Config) == "null" {
			return nil, nil, nil, fmt.Errorf("MCP server %q: expected config object: %v", server.Name, err)
		}

		if source.Command == "" && source.URL == "" {
			warnings = append(warnings, fmt.Sprintf("skipping MCP server %q (no command or url)", server.Name))
			continue
		}
		if source.Command != "" && source.URL != "" {
			return nil, nil, nil, fmt.Errorf("MCP server %q has both command and url", server.Name)
		}
		if _, exists := servers[server.Name]; exists {
			return nil, nil, nil, fmt.Errorf("duplicate MCP server %q", server.Name)
		}
		if _, exists := disabled[server.Name]; exists {
			return nil, nil, nil, fmt.Errorf("duplicate MCP server %q", server.Name)
		}
		target := make(map[string]any)
		if source.Command != "" {
			if source.Type != "" && source.Type != "stdio" {
				return nil, nil, nil, fmt.Errorf("MCP server %q has unsupported local type %q", server.Name, source.Type)
			}
			target["type"] = "stdio"
			target["command"] = source.Command
			if len(source.Args) > 0 {
				target["args"] = source.Args
			}
			if len(source.Env) > 0 {
				target["env"] = source.Env
			}
			if source.Cwd != "" {
				warnings = append(warnings, fmt.Sprintf("MCP server %q: cwd is not supported in Claude Code MCP config", server.Name))
			}
		} else {
			if !strings.HasPrefix(source.URL, "https://") && !strings.HasPrefix(source.URL, "http://") && !urlEnvPrefix.MatchString(source.URL) {
				return nil, nil, nil, fmt.Errorf("MCP server %q has unsupported URL %q", server.Name, source.URL)
			}
			typ := source.Type
			if typ == "" || typ == "streamable-http" {
				typ = "http"
			}
			if typ != "http" && typ != "sse" {
				return nil, nil, nil, fmt.Errorf("MCP server %q has unsupported remote type %q", server.Name, source.Type)
			}
			target["type"] = typ
			target["url"] = source.URL
			if len(source.Headers) > 0 {
				target["headers"] = source.Headers
			}
		}
		payload, err := json.Marshal(target)
		if err != nil {
			return nil, nil, nil, err
		}
		if source.Disabled || source.Enabled != nil && !*source.Enabled {
			disabled[server.Name] = payload
		} else {
			servers[server.Name] = payload
		}
	}
	return servers, disabled, warnings, nil
}
