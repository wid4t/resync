package crush

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"

	mapper "resync/mapper/to/crush"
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
	providers, modelWarnings, err := mapper.Models(catalog)
	if err != nil {
		return err
	}
	if len(providers) == 0 {
		return errors.New("shared catalog has no Crush-compatible models with context and output limits")
	}
	servers, mcpWarnings, err := mapper.MCP(mcpCatalog)
	if err != nil {
		return err
	}
	config := make(map[string]json.RawMessage)
	if data, err := os.ReadFile(configPath); err == nil {
		if err := json.Unmarshal(shared.JSONC(data), &config); err != nil || config == nil {
			return fmt.Errorf("parse Crush config %s: expected JSON object: %v", configPath, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read Crush config: %w", err)
	}
	if !init {
		if err := preservePricing(config["providers"], providers); err != nil {
			return err
		}
	}
	mergedProviders, err := readSection(config["providers"], init, "providers")
	if err != nil {
		return err
	}
	maps.Copy(mergedProviders, providers)
	config["providers"], err = json.Marshal(mergedProviders)
	if err != nil {
		return err
	}
	if len(servers) > 0 {
		mergedMCP, err := readSection(config["mcp"], init, "mcp")
		if err != nil {
			return err
		}
		if err := shared.MergeMCP(mergedMCP, servers, "disabled", preserveMCPStatus); err != nil {
			return err
		}
		config["mcp"], err = json.Marshal(mergedMCP)
		if err != nil {
			return err
		}
	}
	if err := shared.WriteJSON(configPath, config); err != nil {
		return err
	}
	for _, warning := range append(modelWarnings, mcpWarnings...) {
		fmt.Fprintln(os.Stderr, "resync: warning:", warning)
	}
	return nil
}

// The shared model catalog has no prices; keep manually configured Crush prices on merge.
func preservePricing(previous json.RawMessage, mapped map[string]json.RawMessage) error {
	if len(previous) == 0 {
		return nil
	}
	var providers map[string]json.RawMessage
	if err := json.Unmarshal(previous, &providers); err != nil || providers == nil {
		return fmt.Errorf("parse Crush providers: expected JSON object: %v", err)
	}
	for name, value := range mapped {
		old, exists := providers[name]
		if !exists {
			continue
		}
		var original, current struct {
			Models []map[string]json.RawMessage `json:"models"`
		}
		if err := json.Unmarshal(old, &original); err != nil {
			return fmt.Errorf("parse Crush provider %q: %w", name, err)
		}
		if err := json.Unmarshal(value, &current); err != nil {
			return err
		}
		prices := make(map[string]json.RawMessage)
		for _, model := range original.Models {
			var id string
			if err := json.Unmarshal(model["id"], &id); err != nil {
				return fmt.Errorf("parse Crush provider %q model id: %w", name, err)
			}
			if price, exists := model["pricing"]; exists {
				prices[id] = price
			}
		}
		for _, model := range current.Models {
			var id string
			if err := json.Unmarshal(model["id"], &id); err != nil {
				return err
			}
			if price, exists := prices[id]; exists {
				model["pricing"] = price
			}
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(value, &fields); err != nil {
			return err
		}
		models, err := json.Marshal(current.Models)
		if err != nil {
			return err
		}
		fields["models"] = models
		updated, err := json.Marshal(fields)
		if err != nil {
			return err
		}
		mapped[name] = updated
	}
	return nil
}

func readSection(previous json.RawMessage, init bool, field string) (map[string]json.RawMessage, error) {
	result := make(map[string]json.RawMessage)
	if !init && len(previous) > 0 {
		if err := json.Unmarshal(previous, &result); err != nil || result == nil {
			return nil, fmt.Errorf("parse Crush %s: expected JSON object: %v", field, err)
		}
	}
	return result, nil
}
