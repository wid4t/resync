package zed

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	mapper "resync/mapper/to/zed"
	"resync/shared"
)

// Sync updates compatible models and MCP servers without touching unrelated Zed settings.
// Init replaces the two compatible model families and MCP servers, except skipped URLs.
func Sync(modelsPath, mcpPath, settingsPath string, init, preserveMCPStatus bool) error {
	catalog, err := shared.ReadModels(modelsPath)
	if err != nil {
		return err
	}
	if len(catalog.Providers) == 0 {
		return errors.New("shared catalog has no providers; run 'resync get' first")
	}
	mcpCatalog, err := shared.ReadMCP(mcpPath)
	if err != nil {
		return err
	}
	anthropic, openai, modelWarnings, err := mapper.Models(catalog)
	if err != nil {
		return err
	}
	servers, skipped, mcpWarnings, err := mapper.MCPWithStatus(mcpCatalog)
	if err != nil {
		return err
	}
	settings := make(map[string]json.RawMessage)
	if data, err := os.ReadFile(settingsPath); err == nil {
		if err := json.Unmarshal(shared.JSONC(data), &settings); err != nil || settings == nil {
			return fmt.Errorf("parse Zed settings %s: expected JSON object: %v", settingsPath, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read Zed settings: %w", err)
	}
	language := make(map[string]json.RawMessage)
	if raw, exists := settings["language_models"]; exists {
		if err := json.Unmarshal(raw, &language); err != nil || language == nil {
			return fmt.Errorf("parse Zed language_models: expected JSON object: %v", err)
		}
	}
	for _, family := range []struct {
		name   string
		mapped map[string]json.RawMessage
	}{
		{"anthropic_compatible", anthropic},
		{"openai_compatible", openai},
	} {
		providers := make(map[string]json.RawMessage)
		if !init {
			if raw, exists := language[family.name]; exists {
				if err := json.Unmarshal(raw, &providers); err != nil || providers == nil {
					return fmt.Errorf("parse Zed %s: expected JSON object: %v", family.name, err)
				}
			}
		}
		for name, value := range family.mapped {
			if existing, exists := providers[name]; exists {
				var original, replacement map[string]json.RawMessage
				if err := json.Unmarshal(existing, &original); err != nil || original == nil {
					return fmt.Errorf("parse Zed provider %q: expected JSON object: %v", name, err)
				}
				if err := json.Unmarshal(value, &replacement); err != nil {
					return err
				}
				for key, field := range replacement {
					original[key] = field
				}
				value, err = json.Marshal(original)
				if err != nil {
					return err
				}
			}
			providers[name] = value
		}
		if len(providers) > 0 || init {
			language[family.name], err = json.Marshal(providers)
			if err != nil {
				return err
			}
		}
	}
	settings["language_models"], err = json.Marshal(language)
	if err != nil {
		return err
	}
	if len(servers) > 0 {
		context := make(map[string]json.RawMessage)
		if raw, exists := settings["context_servers"]; exists && (!init || len(skipped) > 0) {
			previous := make(map[string]json.RawMessage)
			if err := json.Unmarshal(raw, &previous); err != nil || previous == nil {
				return fmt.Errorf("parse Zed context_servers: expected JSON object: %v", err)
			}
			for name, value := range previous {
				if !init || skipped[name] {
					context[name] = value
				}
			}
		}
		if err := shared.MergeMCP(context, servers, "enabled", preserveMCPStatus); err != nil {
			return err
		}
		settings["context_servers"], err = json.Marshal(context)
		if err != nil {
			return err
		}
	}
	if err := shared.WriteJSON(settingsPath, settings); err != nil {
		return err
	}
	for _, warning := range append(modelWarnings, mcpWarnings...) {
		fmt.Fprintln(os.Stderr, "resync: warning:", warning)
	}
	return nil
}
