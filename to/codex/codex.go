package codex

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"

	mapper "resync/mapper/to/codex"
	"resync/shared"
)

func WriteModelCatalog(modelsPath, catalogPath, providerID string) error {
	models, err := shared.ReadModels(modelsPath)
	if err != nil {
		return err
	}
	catalog, err := mapper.ModelCatalog(models, providerID)
	if err != nil {
		return err
	}
	if err := shared.WriteJSON(catalogPath, catalog); err != nil {
		return fmt.Errorf("write Codex model catalog: %w", err)
	}
	return nil
}

func ResetModelDefaults(configPath string) (bool, error) {
	config, err := readConfig(configPath)
	if err != nil {
		return false, err
	}
	changed := false
	for _, key := range []string{"model", "model_provider", "model_catalog_json", "model_reasoning_effort"} {
		if _, exists := config[key]; exists {
			delete(config, key)
			changed = true
		}
	}
	if !changed {
		return false, nil
	}
	data, err := toml.Marshal(config)
	if err != nil {
		return false, fmt.Errorf("encode Codex config: %w", err)
	}
	if err := shared.WriteConfig(configPath, data); err != nil {
		return false, fmt.Errorf("write Codex config: %w", err)
	}
	return true, nil
}

func Sync(modelsPath, mcpPath, configPath string, init, preserveMCPStatus bool, out, warningOut io.Writer) error {
	models, err := shared.ReadModels(modelsPath)
	if err != nil {
		return err
	}
	mcp, err := shared.ReadMCP(mcpPath)
	if err != nil {
		return err
	}
	providers, warnings, err := mapper.Models(models)
	if err != nil {
		return err
	}
	servers, mcpWarnings, err := mapper.MCP(mcp)
	if err != nil {
		return err
	}
	warnings = append(warnings, mcpWarnings...)
	config, err := readConfig(configPath)
	if err != nil {
		return err
	}
	var picker mapper.PickerCatalog
	var pickerPath string
	if provider := selectProvider(config, providers); provider != "" {
		picker, err = mapper.ModelCatalog(models, provider)
		if err != nil {
			return err
		}
		pickerPath, err = filepath.Abs(filepath.Join(filepath.Dir(configPath), "resync-active-model-catalog.json"))
		if err != nil {
			return err
		}
		model := picker.Models[0]["slug"]
		for _, entry := range picker.Models {
			if entry["slug"] == config["model"] {
				model = entry["slug"]
				break
			}
		}
		config["model_provider"] = provider
		config["model"] = model
		config["model_reasoning_effort"] = "none"
		config["model_catalog_json"] = filepath.ToSlash(pickerPath)
	} else if len(providers) > 1 {
		warnings = append(warnings, "multiple compatible Codex providers; set model_provider to one of them and sync again to activate its catalog")
	}
	if len(providers) == 0 {
		warnings = append(warnings, "no compatible Codex providers; model_providers unchanged")
	} else if err := merge(config, "model_providers", providers, init); err != nil {
		return err
	}
	if !init && preserveMCPStatus {
		if existing, ok := config["mcp_servers"].(map[string]any); ok {
			for name, entry := range servers {
				previous, ok := existing[name].(map[string]any)
				if !ok {
					continue
				}
				mapped, ok := entry.(map[string]any)
				if !ok {
					continue
				}
				status, exists := previous["enabled"]
				if !exists {
					delete(mapped, "enabled")
				} else if enabled, ok := status.(bool); ok {
					mapped["enabled"] = enabled
				}
			}
		}
	}
	if len(servers) == 0 {
		warnings = append(warnings, "no compatible Codex MCP servers; mcp_servers unchanged")
	} else if err := merge(config, "mcp_servers", servers, init); err != nil {
		return err
	}
	if len(providers)+len(servers) > 0 {
		data, err := toml.Marshal(config)
		if err != nil {
			return fmt.Errorf("encode Codex config: %w", err)
		}
		if pickerPath != "" {
			if err := shared.WriteJSON(pickerPath, picker); err != nil {
				return fmt.Errorf("write active Codex model catalog: %w", err)
			}
		}
		if err := shared.WriteConfig(configPath, data); err != nil {
			return fmt.Errorf("write Codex config: %w", err)
		}
	}
	if pickerPath != "" {
		fmt.Fprintln(out, "Wrote active Codex model catalog to", filepath.ToSlash(pickerPath))
	}
	for _, warning := range warnings {
		fmt.Fprintln(warningOut, "resync: warning:", warning)
	}
	return nil
}

func readConfig(path string) (map[string]any, error) {
	config := make(map[string]any)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return config, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read Codex config: %w", err)
	}
	if err := toml.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("parse Codex config %s: %w", path, err)
	}
	return config, nil
}

func selectProvider(config, providers map[string]any) string {
	if active, ok := config["model_provider"].(string); ok {
		if _, exists := providers[active]; exists {
			return active
		}
		match := ""
		for id := range providers {
			name, ok := strings.CutPrefix(id, "sync-")
			if !ok {
				continue
			}
			legacy := name
			switch name {
			case "openai", "ollama", "lmstudio", "bedrock", "gcp":
				legacy = "resync-" + name
			}
			if active == legacy {
				if match != "" {
					return ""
				}
				match = id
			}
		}
		if match != "" {
			return match
		}
	}
	if len(providers) == 1 {
		for id := range providers {
			return id
		}
	}
	return ""
}

func merge(config map[string]any, section string, entries map[string]any, init bool) error {
	old := make(map[string]any)
	if value, exists := config[section]; exists {
		var ok bool
		old, ok = value.(map[string]any)
		if !ok {
			return fmt.Errorf("Codex %s must be a TOML table", section)
		}
	}
	if !init {
		maps.Copy(old, entries)
		config[section] = old
		return nil
	}
	if section == "model_providers" {
		// Keep custom providers selected by settings that resync does not modify.
		keep := func(settings map[string]any) {
			if id, ok := settings["model_provider"].(string); ok {
				if value, exists := old[id]; exists {
					if _, replaced := entries[id]; !replaced {
						entries[id] = value
					}
				}
			}
		}
		keep(config)
		if profiles, ok := config["profiles"].(map[string]any); ok {
			for _, value := range profiles {
				if profile, ok := value.(map[string]any); ok {
					keep(profile)
				}
			}
		}
	}
	config[section] = entries
	return nil
}
