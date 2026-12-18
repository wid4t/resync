package pi

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	mapper "resync/mapper/to/pi"
	"resync/shared"
)

func SyncModels(catalogPath, piPath string, init bool) error {
	catalog, err := shared.ReadModels(catalogPath)
	if err != nil {
		return err
	}
	if len(catalog.Providers) == 0 {
		return errors.New("shared catalog has no providers; run 'resync get' first")
	}
	mapped, err := mapper.Models(catalog)
	if err != nil {
		return err
	}
	pi := make(map[string]json.RawMessage)
	if !init {
		if data, err := os.ReadFile(piPath); err == nil {
			if err := json.Unmarshal(shared.JSONC(data), &pi); err != nil || pi == nil {
				return fmt.Errorf("parse Pi models %s: expected JSON object: %v", piPath, err)
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("read Pi models: %w", err)
		}
	}
	providers := make(map[string]json.RawMessage)
	if raw, exists := pi["providers"]; exists {
		if err := json.Unmarshal(raw, &providers); err != nil || providers == nil {
			return fmt.Errorf("parse Pi providers: expected JSON object: %v", err)
		}
	}
	if _, exists := pi["$schema"]; !exists {
		pi["$schema"] = json.RawMessage(`"https://pi.dev/schemas/models.schema.json"`)
	}
	for name, value := range mapped {
		providers[name] = value
	}
	pi["providers"], err = json.Marshal(providers)
	if err != nil {
		return err
	}
	return shared.WriteJSON(piPath, pi)
}

func SyncMCP(mcpPath, piPath string, init, preserveMCPStatus bool) error {
	catalog, err := shared.ReadMCP(mcpPath)
	if err != nil {
		return err
	}
	if len(catalog.Servers) == 0 {
		return nil
	}
	mapped, warnings, err := mapper.MCP(catalog)
	if err != nil {
		return err
	}
	for _, warning := range warnings {
		fmt.Fprintln(os.Stderr, "resync: warning:", warning)
	}
	if len(mapped) == 0 {
		return nil
	}
	pi := make(map[string]json.RawMessage)
	if data, err := os.ReadFile(piPath); err == nil {
		if err := json.Unmarshal(shared.JSONC(data), &pi); err != nil || pi == nil {
			return fmt.Errorf("parse Pi MCP config %s: expected JSON object: %v", piPath, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read Pi MCP config: %w", err)
	}
	servers := make(map[string]json.RawMessage)
	if raw, exists := pi["mcpServers"]; exists && !init {
		if err := json.Unmarshal(raw, &servers); err != nil || servers == nil {
			return fmt.Errorf("parse Pi MCP servers: expected JSON object: %v", err)
		}
	}
	if err := shared.MergeMCP(servers, mapped, "enabled", preserveMCPStatus); err != nil {
		return err
	}
	if _, exists := pi["$schema"]; !exists {
		pi["$schema"] = json.RawMessage(`"https://pi.dev/schemas/mcp.schema.json"`)
	}
	pi["mcpServers"], err = json.Marshal(servers)
	if err != nil {
		return err
	}
	return shared.WriteJSON(piPath, pi)
}
