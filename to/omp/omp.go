package omp

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	mapper "resync/mapper/to/omp"
	"resync/shared"

	"go.yaml.in/yaml/v3"
)

func SyncModels(catalogPath, ompPath string, init bool) error {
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
	root := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	if !init {
		data, err := os.ReadFile(ompPath)
		if err == nil {
			var doc yaml.Node
			if err := yaml.Unmarshal(data, &doc); err != nil {
				return fmt.Errorf("parse OMP models %s: %w", ompPath, err)
			}
			if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
				return fmt.Errorf("parse OMP models %s: expected YAML mapping", ompPath)
			}
			root = doc.Content[0]
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("read OMP models: %w", err)
		}
	}
	var providers *yaml.Node
	for i := 0; i < len(root.Content); i += 2 {
		if root.Content[i].Value == "providers" {
			providers = root.Content[i+1]
			if providers.Kind != yaml.MappingNode {
				return errors.New("parse OMP providers: expected YAML mapping")
			}
			break
		}
	}
	if providers == nil {
		providers = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "providers"}, providers)
	}
	var encoded yaml.Node
	if err := encoded.Encode(mapped); err != nil {
		return fmt.Errorf("encode OMP providers: %w", err)
	}
	for i := 0; i < len(encoded.Content); i += 2 {
		key, value := encoded.Content[i], encoded.Content[i+1]
		found := false
		for j := 0; j < len(providers.Content); j += 2 {
			if providers.Content[j].Value == key.Value {
				providers.Content[j+1] = value
				found = true
				break
			}
		}
		if !found {
			providers.Content = append(providers.Content, key, value)
		}
	}
	data, err := yaml.Marshal(root)
	if err != nil {
		return fmt.Errorf("encode OMP models: %w", err)
	}
	return shared.WriteConfig(ompPath, data)
}

func SyncMCP(mcpPath, ompPath string, init, preserveMCPStatus bool) error {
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
	config := make(map[string]json.RawMessage)
	if data, err := os.ReadFile(ompPath); err == nil {
		if err := json.Unmarshal(shared.JSONC(data), &config); err != nil || config == nil {
			return fmt.Errorf("parse OMP MCP config %s: expected JSON object: %v", ompPath, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read OMP MCP config: %w", err)
	}
	servers := make(map[string]json.RawMessage)
	if raw, exists := config["mcpServers"]; exists && !init {
		if err := json.Unmarshal(raw, &servers); err != nil || servers == nil {
			return fmt.Errorf("parse OMP MCP servers: expected JSON object: %v", err)
		}
	}
	if err := shared.MergeMCP(servers, mapped, "enabled", preserveMCPStatus); err != nil {
		return err
	}
	config["mcpServers"], err = json.Marshal(servers)
	if err != nil {
		return err
	}
	return shared.WriteJSON(ompPath, config)
}
