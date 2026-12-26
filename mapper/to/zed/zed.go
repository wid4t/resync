package zed

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"resync/shared"
)

// Models maps compatible shared providers into Zed's two custom provider families.
func Models(catalog shared.Catalog) (map[string]json.RawMessage, map[string]json.RawMessage, []string, error) {
	anthropic := make(map[string]json.RawMessage)
	openai := make(map[string]json.RawMessage)
	var warnings []string
	for _, p := range catalog.Providers {
		if p.Name == "" || p.BaseURL == "" || len(p.Models) == 0 {
			return nil, nil, nil, fmt.Errorf("provider %q needs name, baseUrl and models", p.Name)
		}
		var dest map[string]json.RawMessage
		switch p.API {
		case "anthropic-messages":
			dest = anthropic
		case "openai-completions", "openai-responses":
			dest = openai
		default:
			return nil, nil, nil, fmt.Errorf("provider %q has unsupported api %q", p.Name, p.API)
		}
		if _, exists := dest["sync-"+p.Name]; exists {
			return nil, nil, nil, fmt.Errorf("duplicate Zed provider %q", p.Name)
		}
		models := make([]map[string]any, 0, len(p.Models))
		seen := make(map[string]bool)
		for _, m := range p.Models {
			if m.ID == "" || m.ContextWindow <= 0 {
				return nil, nil, nil, fmt.Errorf("provider %q model %q needs id and positive contextWindow for Zed max_tokens", p.Name, m.ID)
			}
			if seen[m.ID] {
				return nil, nil, nil, fmt.Errorf("provider %q has duplicate model %q", p.Name, m.ID)
			}
			seen[m.ID] = true
			model := map[string]any{"name": m.ID, "max_tokens": m.ContextWindow}
			if m.Name != "" {
				model["display_name"] = m.Name
			}
			if m.MaxTokens > 0 {
				model["max_output_tokens"] = m.MaxTokens
			}
			images := false
			for _, input := range m.Input {
				if input == "image" {
					images = true
				} else if input != "text" {
					return nil, nil, nil, fmt.Errorf("provider %q model %q has unsupported Zed input %q", p.Name, m.ID, input)
				}
			}
			if p.API == "anthropic-messages" {
				if images {
					model["capabilities"] = map[string]bool{
						"tools":          true,
						"images":         true,
						"prompt_caching": false,
					}
				}
				if m.Reasoning {
					warnings = append(warnings, fmt.Sprintf("provider %q model %q: reasoning mode has no token budget in shared catalog; configure it in Zed", p.Name, m.ID))
				}
			} else {
				if images || p.API == "openai-responses" {
					model["capabilities"] = map[string]bool{
						"tools":                 true,
						"images":                images,
						"parallel_tool_calls":   false,
						"prompt_cache_key":      false,
						"chat_completions":      p.API != "openai-responses",
						"interleaved_reasoning": false,
						"max_tokens_parameter":  false,
					}
				}
				if m.Reasoning {
					model["reasoning_effort"] = "medium"
				}
			}
			models = append(models, model)
		}
		apiURL := p.BaseURL
		if p.API == "anthropic-messages" {
			apiURL = strings.TrimSuffix(apiURL, "/v1")
		}
		payload, err := json.Marshal(struct {
			APIURL string           `json:"api_url"`
			Models []map[string]any `json:"available_models"`
		}{apiURL, models})
		if err != nil {
			return nil, nil, nil, err
		}
		dest["sync-"+p.Name] = payload
		if p.APIKey != "" {
			warnings = append(warnings, fmt.Sprintf("provider %q: API key not copied; configure Zed credentials separately", p.Name))
		}
	}
	return anthropic, openai, warnings, nil
}

var urlEnvReference = regexp.MustCompile(`\$(?:\{[A-Za-z_][A-Za-z0-9_]*(?::-[^}]*)?\}|[A-Za-z_][A-Za-z0-9_]*)|\{env:[A-Za-z_][A-Za-z0-9_]*\}`)

// MCP keeps only custom local/remote server fields understood by Zed.
func MCP(catalog shared.MCPCatalog) (map[string]json.RawMessage, []string, error) {
	servers, _, warnings, err := MCPWithStatus(catalog)
	return servers, warnings, err
}

// MCPWithStatus also identifies servers skipped due to URL references.
func MCPWithStatus(catalog shared.MCPCatalog) (map[string]json.RawMessage, map[string]bool, []string, error) {
	servers := make(map[string]json.RawMessage)
	skipped := make(map[string]bool)
	var warnings []string
	seen := make(map[string]bool)
	for _, server := range catalog.Servers {
		if server.Name == "" {
			return nil, nil, nil, fmt.Errorf("MCP server has empty name")
		}
		var config struct {
			Command string            `json:"command"`
			Args    []string          `json:"args"`
			Env     map[string]string `json:"env"`
			URL     string            `json:"url"`
			Headers map[string]string `json:"headers"`

			Cwd string `json:"cwd"`
		}
		if err := json.Unmarshal(server.Config, &config); err != nil {
			return nil, nil, nil, fmt.Errorf("MCP server %q: %w", server.Name, err)
		}
		if config.Command == "" && config.URL == "" {
			warnings = append(warnings, fmt.Sprintf("skipping MCP server %q (no command or url)", server.Name))
			continue
		}

		if config.Command != "" && config.URL != "" {
			return nil, nil, nil, fmt.Errorf("MCP server %q has both command and url", server.Name)
		}
		if seen[server.Name] {
			return nil, nil, nil, fmt.Errorf("duplicate MCP server %q", server.Name)
		}
		seen[server.Name] = true
		target := map[string]any{"enabled": false}
		if config.Command != "" {
			target["command"] = config.Command
			if len(config.Args) > 0 {
				target["args"] = config.Args
			}
			if len(config.Env) > 0 {
				target["env"] = config.Env
			}
			if config.Cwd != "" {
				warnings = append(warnings, fmt.Sprintf("MCP server %q: cwd is not supported in Zed context_servers", server.Name))
			}
		} else {
			if urlEnvReference.MatchString(config.URL) {
				skipped[server.Name] = true
				warnings = append(warnings, fmt.Sprintf("skipping MCP server %q (URL contains an unsupported environment reference)", server.Name))
				continue
			}
			if !strings.HasPrefix(config.URL, "https://") && !strings.HasPrefix(config.URL, "http://") {
				return nil, nil, nil, fmt.Errorf("MCP server %q has unsupported URL %q", server.Name, config.URL)
			}
			target["url"] = config.URL
			if len(config.Headers) > 0 {
				target["headers"] = config.Headers
			}
		}
		payload, err := json.Marshal(target)
		if err != nil {
			return nil, nil, nil, err
		}
		servers[server.Name] = payload
	}
	return servers, skipped, warnings, nil
}
