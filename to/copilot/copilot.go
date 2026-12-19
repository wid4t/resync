package copilot

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	mapper "resync/mapper/to/copilot"
	"resync/shared"
)

func readObject(path string, jsonc bool) (map[string]json.RawMessage, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]json.RawMessage{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if jsonc {
		data = shared.JSONC(data)
	}
	var obj map[string]json.RawMessage
	if err = json.Unmarshal(data, &obj); err != nil || obj == nil {
		return nil, fmt.Errorf("parse %s: expected JSON object: %v", path, err)
	}
	return obj, nil
}

func array(raw json.RawMessage, field string) ([]map[string]any, error) {
	result := []map[string]any{}
	if len(raw) == 0 || string(raw) == "null" {
		return result, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&result); err != nil {
		return nil, fmt.Errorf("parse %s: expected array of objects: %w", field, err)
	}
	for _, item := range result {
		if item == nil {
			return nil, fmt.Errorf("parse %s: expected array of objects", field)
		}
	}
	return result, nil
}

func entryKey(item map[string]any, fields ...string) (string, error) {
	parts := make([]string, 0, len(fields))
	for _, field := range fields {
		value, ok := item[field].(string)
		if !ok || value == "" {
			return "", fmt.Errorf("missing or invalid %s", field)
		}
		parts = append(parts, strings.ToLower(value))
	}
	return strings.Join(parts, "\x00"), nil
}

func mergeEntries(old, mapped []map[string]any, fields []string, provider bool) ([]map[string]any, error) {
	index := map[string]int{}
	for i, item := range old {
		key, err := entryKey(item, fields...)
		if err != nil {
			return nil, err
		}
		if _, ok := index[key]; ok {
			return nil, fmt.Errorf("duplicate existing entry %q", key)
		}
		index[key] = i
	}
	for _, item := range mapped {
		key, err := entryKey(item, fields...)
		if err != nil {
			return nil, err
		}
		if i, ok := index[key]; ok {
			dst := old[i]
			if provider {
				endpointChanged := dst["baseUrl"] != item["baseUrl"] || dst["type"] != item["type"]
				if endpointChanged || item["apiKey"] != nil || item["apiKeyCommand"] != nil {
					delete(dst, "apiKey")
					delete(dst, "apiKeyCommand")
					delete(dst, "bearerToken")
				}
				// Existing headers may contain credentials scoped to the previous endpoint.
				if endpointChanged {
					delete(dst, "headers")
				}
				delete(dst, "wireApi")
				if item["wireApi"] != "responses" {
					delete(dst, "transport")
				}
			}
			mergeFields(dst, item)
		} else {
			index[key] = len(old)
			old = append(old, item)
		}
	}
	return old, nil
}

func mergeFields(dst, src map[string]any) {
	for key, value := range src {
		child, ok := value.(map[string]any)
		if ok {
			if existing, ok := dst[key].(map[string]any); ok {
				mergeFields(existing, child)
				continue
			}
		}
		dst[key] = value
	}
}

func set(obj map[string]json.RawMessage, key string, value any) error {
	data, err := json.Marshal(value)
	if err == nil {
		obj[key] = data
	}
	return err
}

// Sync updates Copilot's BYOK registry and MCP configuration.
func Sync(modelsPath, mcpPath, providersPath, mcpConfigPath, settingsPath string, init, preserveMCPStatus bool) error {
	catalog, err := shared.ReadModels(modelsPath)
	if err != nil {
		return err
	}
	mcpCatalog, err := shared.ReadMCP(mcpPath)
	if err != nil {
		return err
	}
	providers, models, err := mapper.Models(catalog)
	if err != nil {
		return err
	}
	servers, warnings, err := mapper.MCP(mcpCatalog)
	if err != nil {
		return err
	}
	registry, err := readObject(providersPath, false)
	if err != nil {
		return err
	}
	mcp, err := readObject(mcpConfigPath, false)
	if err != nil {
		return err
	}
	settings, err := readObject(settingsPath, true)
	if err != nil {
		return err
	}
	oldProviders, err := array(registry["providers"], "providers")
	if err != nil {
		return err
	}
	oldModels, err := array(registry["models"], "models")
	if err != nil {
		return err
	}
	var existingServers map[string]json.RawMessage
	if raw := mcp["mcpServers"]; len(raw) > 0 {
		if err = json.Unmarshal(raw, &existingServers); err != nil || existingServers == nil {
			return fmt.Errorf("parse mcpServers: expected object: %v", err)
		}
	} else {
		existingServers = map[string]json.RawMessage{}
	}
	var disabled []string
	if raw := settings["disabledMcpServers"]; len(raw) > 0 {
		if err = json.Unmarshal(raw, &disabled); err != nil || disabled == nil {
			return fmt.Errorf("parse disabledMcpServers: expected array of strings: %v", err)
		}
	}
	registryChanged := len(providers) > 0 && len(models) > 0
	if registryChanged {
		if init {
			oldProviders = []map[string]any{}
			oldModels = []map[string]any{}
		}
		oldProviders, err = mergeEntries(oldProviders, providers, []string{"name"}, true)
		if err != nil {
			return fmt.Errorf("providers: %w", err)
		}
		oldModels, err = mergeEntries(oldModels, models, []string{"provider", "id"}, false)
		if err != nil {
			return fmt.Errorf("models: %w", err)
		}
		if err = set(registry, "providers", oldProviders); err != nil {
			return err
		}
		if err = set(registry, "models", oldModels); err != nil {
			return err
		}
	}
	settingsChanged := false
	if len(servers) > 0 {
		disabledSet := map[string]bool{}
		for _, name := range disabled {
			disabledSet[name] = true
		}
		names := make([]string, 0, len(servers))
		for name := range servers {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			_, exists := existingServers[name]
			if (init || !preserveMCPStatus || !exists) && !disabledSet[name] {
				disabled = append(disabled, name)
				disabledSet[name] = true
				settingsChanged = true
			}
		}
		if init {
			existingServers = map[string]json.RawMessage{}
		}
		for name, value := range servers {
			existingServers[name] = value
		}
		if err = set(mcp, "mcpServers", existingServers); err != nil {
			return err
		}
		if settingsChanged {
			if err = set(settings, "disabledMcpServers", disabled); err != nil {
				return err
			}
		}
	}
	if settingsChanged {
		if err = shared.WriteJSON(settingsPath, settings); err != nil {
			return fmt.Errorf("write Copilot settings: %w", err)
		}
	}
	if registryChanged {
		if err = shared.WriteJSON(providersPath, registry); err != nil {
			return fmt.Errorf("write Copilot providers: %w", err)
		}
	}
	if len(servers) > 0 {
		if err = shared.WriteJSON(mcpConfigPath, mcp); err != nil {
			return fmt.Errorf("write Copilot MCP: %w", err)
		}
	}
	for _, warning := range warnings {
		fmt.Fprintln(os.Stderr, "resync: warning:", warning)
	}
	return nil
}
