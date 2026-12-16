package codex

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"resync/shared"
)

var envRef = regexp.MustCompile(`^\$(?:\{([A-Za-z_][A-Za-z0-9_]*)\}|([A-Za-z_][A-Za-z0-9_]*))$`)
var serverName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func envName(value string) string {
	if match := envRef.FindStringSubmatch(value); match != nil {
		return match[1] + match[2]
	}
	return ""
}

func httpURL(value string) bool {
	u, err := url.Parse(value)
	return err == nil && u.Hostname() != "" && (u.Scheme == "http" || u.Scheme == "https") && !strings.Contains(value, "${")
}

func compatibleProvider(provider shared.Provider) bool {
	return provider.API == "openai-responses" && httpURL(provider.BaseURL) && len(provider.Models) > 0
}

func codexProviderID(name string) string {
	switch name {
	case "openai", "ollama", "lmstudio", "bedrock", "gcp":
		return "resync-" + name
	}
	return name
}

func Models(catalog shared.Catalog) (map[string]any, []string, error) {
	entries := make(map[string]any)
	var warnings []string
	for _, provider := range catalog.Providers {
		if !compatibleProvider(provider) {
			warnings = append(warnings, fmt.Sprintf("skipping Codex provider %q (requires a Responses endpoint and models)", provider.Name))
			continue
		}
		id := codexProviderID(provider.Name)
		if strings.TrimSpace(id) == "" {
			return nil, nil, fmt.Errorf("empty Codex provider name")
		}

		if _, exists := entries[id]; exists {
			return nil, nil, fmt.Errorf("duplicate Codex provider %q", id)
		}
		fields := map[string]any{"name": provider.Name, "base_url": provider.BaseURL, "wire_api": "responses"}
		if key := envName(provider.APIKey); key != "" {
			fields["env_key"] = key
		} else if provider.APIKey != "" {
			warnings = append(warnings, fmt.Sprintf("Codex provider %q: API key not copied; set env_key separately", id))
		}
		entries[id] = fields
	}
	return entries, warnings, nil
}

func MCP(catalog shared.MCPCatalog) (map[string]any, []string, error) {
	entries := make(map[string]any)
	var warnings []string
	for _, server := range catalog.Servers {
		var source struct {
			Command   string            `json:"command"`
			Args      []string          `json:"args"`
			Env       map[string]string `json:"env"`
			Cwd       string            `json:"cwd"`
			URL       string            `json:"url"`
			ServerURL string            `json:"serverUrl"`
			Type      string            `json:"type"`
			Headers   map[string]string `json:"headers"`
			Enabled   *bool             `json:"enabled"`
			Disabled  bool              `json:"disabled"`
		}
		if err := json.Unmarshal(server.Config, &source); err != nil {
			return nil, nil, fmt.Errorf("MCP server %q: %w", server.Name, err)
		}
		if source.URL == "" {
			source.URL = source.ServerURL
		} else if source.ServerURL != "" && source.ServerURL != source.URL {
			return nil, nil, fmt.Errorf("MCP server %q has conflicting url and serverUrl", server.Name)
		}
		if source.Command != "" && source.URL != "" {
			return nil, nil, fmt.Errorf("MCP server %q has both command and URL", server.Name)
		}
		if !serverName.MatchString(server.Name) || source.Type == "sse" || (source.Command == "" && !httpURL(source.URL)) {
			warnings = append(warnings, fmt.Sprintf("skipping MCP server %q (unsupported Codex name or transport)", server.Name))
			continue
		}
		fields, ok := mapTransport(source.Command, source.Cwd, source.URL, source.Args, source.Env, source.Headers)
		if !ok {
			warnings = append(warnings, fmt.Sprintf("skipping MCP server %q (unsupported environment interpolation in Codex)", server.Name))
			continue
		}
		if _, exists := entries[server.Name]; exists {
			return nil, nil, fmt.Errorf("duplicate MCP server %q", server.Name)
		}
		if source.Disabled || source.Enabled != nil && !*source.Enabled {
			fields["enabled"] = false
		}
		entries[server.Name] = fields
	}
	return entries, warnings, nil
}

func mapTransport(command, cwd, endpoint string, args []string, env, headers map[string]string) (map[string]any, bool) {
	fields := make(map[string]any)
	literals, references := make(map[string]string), make(map[string]string)
	if command != "" {
		for _, value := range append([]string{command, cwd}, args...) {
			if strings.Contains(value, "${") || envName(value) != "" {
				return nil, false
			}
		}
		fields["command"] = command
		if cwd != "" {
			fields["cwd"] = cwd
		}
		if len(args) > 0 {
			fields["args"] = args
		}
		var forwarded []string
		for name, value := range env {
			if ref := envName(value); ref != "" {
				if name != ref {
					return nil, false
				}
				forwarded = append(forwarded, name)
			} else if strings.Contains(value, "${") {
				return nil, false
			} else {
				literals[name] = value
			}
		}
		sort.Strings(forwarded)
		if len(forwarded) > 0 {
			fields["env_vars"] = forwarded
		}
		if len(literals) > 0 {
			fields["env"] = literals
		}
	} else {
		fields["url"] = endpoint
		for name, value := range headers {
			if ref := envName(value); ref != "" {
				references[name] = ref
			} else if strings.EqualFold(name, "Authorization") && strings.HasPrefix(value, "Bearer ") && envName(strings.TrimPrefix(value, "Bearer ")) != "" {
				fields["bearer_token_env_var"] = envName(strings.TrimPrefix(value, "Bearer "))
			} else if strings.Contains(value, "${") {
				return nil, false
			} else {
				literals[name] = value
			}
		}
		if len(literals) > 0 {
			fields["http_headers"] = literals
		}
		if len(references) > 0 {
			fields["env_http_headers"] = references
		}
	}
	return fields, true
}
