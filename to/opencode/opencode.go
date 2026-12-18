package opencode

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	mapper "resync/mapper/to/opencode"
	"resync/shared"
)

func Sync(modelsPath, mcpPath, configPath string, init, preserveMCPStatus bool) error {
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
	mappedProviders, err := mapper.Models(catalog)
	if err != nil {
		return err
	}
	mappedMCP, warnings, err := mapper.MCP(mcpCatalog)
	if err != nil {
		return err
	}
	config := make(map[string]json.RawMessage)
	if data, err := os.ReadFile(configPath); err == nil {
		if err := json.Unmarshal(shared.JSONC(data), &config); err != nil || config == nil {
			return fmt.Errorf("parse OpenCode config %s: expected JSON object: %v", configPath, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read OpenCode config: %w", err)
	}
	providers := make(map[string]json.RawMessage)
	if !init {
		if raw, exists := config["providers"]; exists {
			if err := json.Unmarshal(raw, &providers); err != nil || providers == nil {
				return fmt.Errorf("parse OpenCode providers: expected JSON object: %v", err)
			}
		}
	}
	for name, value := range mappedProviders {
		providers[name] = value
	}
	config["providers"], err = json.Marshal(providers)
	if err != nil {
		return err
	}
	if _, exists := config["$schema"]; !exists {
		config["$schema"] = json.RawMessage(`"https://opencode.ai/config.json"`)
	}
	if len(mappedMCP) > 0 {
		mcp := make(map[string]json.RawMessage)
		if raw, exists := config["mcp"]; exists {
			if err := json.Unmarshal(raw, &mcp); err != nil || mcp == nil {
				return fmt.Errorf("parse OpenCode mcp: expected JSON object: %v", err)
			}
		}
		servers := make(map[string]json.RawMessage)
		if raw, exists := mcp["servers"]; exists && !init {
			if err := json.Unmarshal(raw, &servers); err != nil || servers == nil {
				return fmt.Errorf("parse OpenCode mcp.servers: expected JSON object: %v", err)
			}
		}
		if err := shared.MergeMCP(servers, mappedMCP, "disabled", preserveMCPStatus); err != nil {
			return err
		}
		mcp["servers"], err = json.Marshal(servers)
		if err != nil {
			return err
		}
		config["mcp"], err = json.Marshal(mcp)
		if err != nil {
			return err
		}
	}
	if err := shared.WriteJSON(configPath, config); err != nil {
		return err
	}
	for _, warning := range warnings {
		fmt.Fprintln(os.Stderr, "resync: warning:", warning)
	}
	return nil
}
