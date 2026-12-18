package antigravity

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	mapper "resync/mapper/to/antigravity"
	"resync/shared"
)

func Sync(mcpPath, configPath string, init, preserveMCPStatus bool) error {
	catalog, err := shared.ReadMCP(mcpPath)
	if err != nil {
		return err
	}
	if len(catalog.Servers) == 0 {
		return errors.New("shared MCP catalog has no servers; run 'resync get' first")
	}
	mapped, warnings, err := mapper.MCP(catalog)
	if err != nil {
		return err
	}
	if len(mapped) == 0 {
		return errors.New("shared MCP catalog has no servers compatible with Antigravity CLI")
	}
	config := make(map[string]json.RawMessage)
	if !init {
		if data, err := os.ReadFile(configPath); err == nil {
			if err := json.Unmarshal(shared.JSONC(data), &config); err != nil || config == nil {
				return fmt.Errorf("parse Antigravity MCP config %s: expected JSON object: %v", configPath, err)
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("read Antigravity MCP config: %w", err)
		}
	}
	servers := make(map[string]json.RawMessage)
	if raw, exists := config["mcpServers"]; exists {
		if err := json.Unmarshal(raw, &servers); err != nil || servers == nil {
			return fmt.Errorf("parse Antigravity MCP servers: expected JSON object: %v", err)
		}
	}
	if err := shared.MergeMCP(servers, mapped, "disabled", preserveMCPStatus); err != nil {
		return err
	}
	config["mcpServers"], err = json.Marshal(servers)
	if err != nil {
		return err
	}
	if err := shared.WriteJSON(configPath, config); err != nil {
		return err
	}
	for _, warning := range warnings {
		fmt.Fprintln(os.Stderr, "resync: warning:", warning)
	}
	return nil
}
