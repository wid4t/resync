package opencode

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"

	"resync/shared"
)

var envReference = regexp.MustCompile(`\{env:([A-Za-z_][A-Za-z0-9_]*)\}`)
var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

type config struct {
	Providers map[string]json.RawMessage `json:"providers"`
	MCP       struct {
		Servers map[string]json.RawMessage `json:"servers"`
	} `json:"mcp"`
}

type provider struct {
	Package  string   `json:"package"`
	Env      []string `json:"env"`
	Settings struct {
		BaseURL string `json:"baseURL"`
		APIKey  string `json:"apiKey"`
	} `json:"settings"`
	Models map[string]model `json:"models"`
}

type model struct {
	ModelID string `json:"modelID"`
	Name    string `json:"name"`
	Limit   struct {
		Context int `json:"context"`
		Output  int `json:"output"`
	} `json:"limit"`
	Capabilities struct {
		Input     []string `json:"input"`
		Reasoning struct {
			Supported bool `json:"supported"`
		} `json:"reasoning"`
	} `json:"capabilities"`
}

type server struct {
	Type        string            `json:"type"`
	Command     []string          `json:"command"`
	Environment map[string]string `json:"environment"`
	Cwd         string            `json:"cwd"`
	URL         string            `json:"url"`
	Headers     map[string]string `json:"headers"`
	Disabled    bool              `json:"disabled"`
}

// Import replaces OpenCode-sourced entries while preserving other sources.
func Import(configPath, modelsPath, mcpPath string) error {
	data, err := os.ReadFile(configPath)
	if err != nil {
		return fmt.Errorf("read OpenCode config: %w", err)
	}
	var source config
	if err := json.Unmarshal(shared.JSONC(data), &source); err != nil {
		return fmt.Errorf("parse OpenCode config: %w", err)
	}
	models, err := shared.ReadModels(modelsPath)
	if err != nil {
		return err
	}
	mcp, err := shared.ReadMCP(mcpPath)
	if err != nil {
		return err
	}
	providers := make([]shared.Provider, 0, len(models.Providers)+len(source.Providers))
	seenProviders := make(map[string]bool)
	for _, p := range models.Providers {
		if p.Source != "opencode" {
			if p.Name == "" || seenProviders[p.Name] {
				return fmt.Errorf("duplicate or empty provider name %q", p.Name)
			}
			seenProviders[p.Name] = true
			providers = append(providers, p)
		}
	}
	for id, raw := range source.Providers {
		var kind struct {
			Package string `json:"package"`
		}
		if err := json.Unmarshal(raw, &kind); err != nil || string(raw) == "null" {
			return fmt.Errorf("invalid OpenCode provider %q", id)
		}
		var api string
		switch kind.Package {
		case "@opencode/ai/providers/openai-compatible":
			api = "openai-completions"
		case "@opencode/ai/providers/openai-compatible/responses":
			api = "openai-responses"
		case "@opencode/ai/providers/anthropic-compatible":
			api = "anthropic-messages"
		default:
			// Built-in and other unsupported providers cannot be mapped safely.
			continue
		}
		var p provider
		if err := json.Unmarshal(raw, &p); err != nil {
			return fmt.Errorf("invalid OpenCode provider %q", id)
		}
		if id == "" || strings.ContainsAny(id, "/#") || p.Settings.BaseURL == "" || len(p.Models) == 0 {
			return fmt.Errorf("OpenCode provider %q needs a valid id, baseURL and models", id)
		}
		name := "opencode-" + id
		if seenProviders[name] {
			return fmt.Errorf("duplicate provider name %q", name)
		}
		seenProviders[name] = true
		key := p.Settings.APIKey
		if strings.HasPrefix(key, "{env:") {
			match := envReference.FindStringSubmatch(key)
			if len(match) != 2 || match[0] != key {
				return fmt.Errorf("OpenCode provider %q has invalid API key reference", id)
			}
			key = "$" + match[1]
		} else if key == "" && len(p.Env) > 0 {
			if !envName.MatchString(p.Env[0]) {
				return fmt.Errorf("OpenCode provider %q has invalid environment name", id)
			}
			key = "$" + p.Env[0]
		}
		mapped := shared.Provider{Source: "opencode", Name: name, API: api, BaseURL: p.Settings.BaseURL, APIKey: key, Models: make([]shared.Model, 0, len(p.Models))}
		seenModels := make(map[string]bool)
		for modelKey, m := range p.Models {
			modelID := m.ModelID
			if modelID == "" {
				modelID = modelKey
			}
			if modelKey == "" || modelID == "" || strings.Contains(modelID, "#") || seenModels[modelID] || m.Limit.Context < 0 || m.Limit.Output < 0 {
				return fmt.Errorf("OpenCode provider %q has invalid or duplicate model %q", id, modelKey)
			}
			seenModels[modelID] = true
			mapped.Models = append(mapped.Models, shared.Model{ID: modelID, Name: m.Name, ContextWindow: m.Limit.Context, MaxTokens: m.Limit.Output, Input: m.Capabilities.Input, Reasoning: m.Capabilities.Reasoning.Supported})
		}
		sort.Slice(mapped.Models, func(i, j int) bool { return mapped.Models[i].ID < mapped.Models[j].ID })
		providers = append(providers, mapped)
	}
	sort.Slice(providers, func(i, j int) bool { return providers[i].Name < providers[j].Name })
	models.Providers = providers

	servers := make([]shared.MCPServer, 0, len(mcp.Servers)+len(source.MCP.Servers))
	seenServers := make(map[string]bool)
	for _, s := range mcp.Servers {
		if s.Source != "opencode" {
			if s.Source == "zed" {
				if _, replacing := source.MCP.Servers[s.Name]; replacing {
					continue
				}
			}
			if s.Name == "" || seenServers[s.Name] {
				return fmt.Errorf("duplicate or empty MCP server name %q", s.Name)
			}
			seenServers[s.Name] = true
			servers = append(servers, s)
		}
	}
	for name, raw := range source.MCP.Servers {
		if name == "" || seenServers[name] {
			return fmt.Errorf("duplicate or empty MCP server name %q", name)
		}
		var s server
		if err := json.Unmarshal(raw, &s); err != nil || string(raw) == "null" {
			return fmt.Errorf("invalid OpenCode MCP server %q", name)
		}
		target := make(map[string]any)
		switch s.Type {
		case "local":
			if len(s.Command) == 0 || s.Command[0] == "" || s.URL != "" {
				return fmt.Errorf("invalid local OpenCode MCP server %q", name)
			}
			target["command"] = convertEnv(s.Command[0])
			if len(s.Command) > 1 {
				args := make([]string, 0, len(s.Command)-1)
				for _, arg := range s.Command[1:] {
					args = append(args, convertEnv(arg))
				}
				target["args"] = args
			}
			if len(s.Environment) > 0 {
				target["env"] = convertMap(s.Environment)
			}
			if s.Cwd != "" {
				target["cwd"] = convertEnv(s.Cwd)
			}
		case "remote":
			if s.URL == "" || len(s.Command) > 0 {
				return fmt.Errorf("invalid remote OpenCode MCP server %q", name)
			}
			target["url"] = convertEnv(s.URL)
			if len(s.Headers) > 0 {
				target["headers"] = convertMap(s.Headers)
			}
		default:
			return fmt.Errorf("OpenCode MCP server %q has unsupported type", name)
		}
		if s.Disabled {
			target["enabled"] = false
		}
		payload, err := json.Marshal(target)
		if err != nil {
			return fmt.Errorf("encode OpenCode MCP server %q: %w", name, err)
		}
		seenServers[name] = true
		servers = append(servers, shared.MCPServer{Source: "opencode", Name: name, Config: payload})
	}
	sort.Slice(servers, func(i, j int) bool { return servers[i].Name < servers[j].Name })
	mcp.Servers = servers
	if err := shared.WriteJSON(modelsPath, models); err != nil {
		return err
	}
	return shared.WriteJSON(mcpPath, mcp)
}

func convertEnv(value string) string {
	return envReference.ReplaceAllString(value, "${$1}")
}

func convertMap(values map[string]string) map[string]string {
	converted := make(map[string]string, len(values))
	for key, value := range values {
		converted[key] = convertEnv(value)
	}
	return converted
}
