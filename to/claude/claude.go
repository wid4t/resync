package claude

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"

	mapper "resync/mapper/to/claude"
	"resync/shared"
)

// Sync updates user settings, user-scoped MCP, and disabled MCP for one project.
func Sync(modelsPath, mcpPath, settingsPath, mcpTarget, projectPath, providerName string, models map[string]string, init bool) error {
	catalog, err := shared.ReadModels(modelsPath)
	if err != nil {
		return err
	}
	baseURL, selected, modelWarnings, err := mapper.Models(catalog, providerName, models)
	if err != nil {
		return err
	}
	mcpCatalog, err := shared.ReadMCP(mcpPath)
	if err != nil {
		return err
	}
	servers, disabled, mcpWarnings, err := mapper.MCP(mcpCatalog)
	if err != nil {
		return err
	}
	if len(servers) == 0 && len(disabled) == 0 {
		if len(mcpCatalog.Servers) == 0 {
			mcpWarnings = append(mcpWarnings, fmt.Sprintf("no MCP servers found in %s; Claude Code MCP config unchanged", mcpPath))
		} else {
			mcpWarnings = append(mcpWarnings, "no compatible MCP servers; Claude Code MCP config unchanged")
		}
	}
	settings, err := readObject(settingsPath, "Claude Code settings")
	if err != nil {
		return err
	}
	env := make(map[string]json.RawMessage)
	if raw, exists := settings["env"]; exists {
		if err := json.Unmarshal(raw, &env); err != nil || env == nil {
			return fmt.Errorf("parse Claude Code settings env: expected JSON object: %v", err)
		}
	}
	if init {
		for _, key := range []string{"ANTHROPIC_MODEL", "ANTHROPIC_DEFAULT_OPUS_MODEL", "ANTHROPIC_DEFAULT_SONNET_MODEL", "ANTHROPIC_DEFAULT_HAIKU_MODEL", "ANTHROPIC_DEFAULT_FABLE_MODEL"} {
			delete(env, key)
		}
	} else if _, wantsDefault := selected["default"]; wantsDefault {
		if _, exists := env["ANTHROPIC_MODEL"]; exists {
			modelWarnings = append(modelWarnings, "existing settings env.ANTHROPIC_MODEL overrides settings.model; use --init to clear it")
		}
	}
	for slot, key := range map[string]string{
		"opus": "ANTHROPIC_DEFAULT_OPUS_MODEL", "fable": "ANTHROPIC_DEFAULT_FABLE_MODEL",
		"sonnet": "ANTHROPIC_DEFAULT_SONNET_MODEL", "haiku": "ANTHROPIC_DEFAULT_HAIKU_MODEL",
	} {
		if model, exists := selected[slot]; exists {
			env[key], err = json.Marshal(model)
			if err != nil {
				return err
			}
		}
	}
	env["ANTHROPIC_BASE_URL"], err = json.Marshal(baseURL)
	if err != nil {
		return err
	}
	settings["env"], err = json.Marshal(env)
	if err != nil {
		return err
	}
	if model, exists := selected["default"]; exists {
		settings["model"], err = json.Marshal(model)
		if err != nil {
			return err
		}
	} else if init {
		delete(settings, "model")
	}
	var mcpConfig map[string]json.RawMessage
	if len(servers)+len(disabled) > 0 {
		mcpConfig, err = readObject(mcpTarget, "Claude Code user config")
		if err != nil {
			return err
		}
		if len(servers) > 0 || init {
			existing := make(map[string]json.RawMessage)
			if raw, exists := mcpConfig["mcpServers"]; exists && !init {
				if err := json.Unmarshal(raw, &existing); err != nil || existing == nil {
					return fmt.Errorf("parse Claude Code mcpServers: expected JSON object: %v", err)
				}
			}
			for name, value := range servers {
				existing[name] = value
			}
			mcpConfig["mcpServers"], err = json.Marshal(existing)
			if err != nil {
				return err
			}
		}
		if len(disabled) > 0 || init {
			if projectPath == "" {
				return fmt.Errorf("Claude Code project path is required for disabled MCP servers")
			}
			projects := make(map[string]json.RawMessage)
			if raw, exists := mcpConfig["projects"]; exists {
				if err := json.Unmarshal(raw, &projects); err != nil || projects == nil {
					return fmt.Errorf("parse Claude Code projects: expected JSON object: %v", err)
				}
			}
			project := make(map[string]json.RawMessage)
			if raw, exists := projects[projectPath]; exists {
				if err := json.Unmarshal(raw, &project); err != nil || project == nil {
					return fmt.Errorf("parse Claude Code project %q: expected JSON object: %v", projectPath, err)
				}
			}
			local := make(map[string]json.RawMessage)
			if raw, exists := project["mcpServers"]; exists && !init {
				if err := json.Unmarshal(raw, &local); err != nil || local == nil {
					return fmt.Errorf("parse Claude Code project mcpServers: expected JSON object: %v", err)
				}
			}
			disabledNames := []string{}
			if raw, exists := project["disabledMcpServers"]; exists && !init {
				if err := json.Unmarshal(raw, &disabledNames); err != nil || disabledNames == nil {
					return fmt.Errorf("parse Claude Code disabledMcpServers: expected JSON array: %v", err)
				}
			}
			for name, value := range disabled {
				local[name] = value
				found := false
				for _, existingName := range disabledNames {
					if existingName == name {
						found = true
						break
					}
				}
				if !found {
					disabledNames = append(disabledNames, name)
				}
			}
			sort.Strings(disabledNames)
			project["mcpServers"], err = json.Marshal(local)
			if err != nil {
				return err
			}
			project["disabledMcpServers"], err = json.Marshal(disabledNames)
			if err != nil {
				return err
			}
			projects[projectPath], err = json.Marshal(project)
			if err != nil {
				return err
			}
			mcpConfig["projects"], err = json.Marshal(projects)
			if err != nil {
				return err
			}
		}
	}
	if err := shared.WriteJSON(settingsPath, settings); err != nil {
		return err
	}
	if len(servers)+len(disabled) > 0 {
		if err := shared.WriteJSON(mcpTarget, mcpConfig); err != nil {
			return err
		}
	}
	for _, warning := range append(modelWarnings, mcpWarnings...) {
		fmt.Fprintln(os.Stderr, "resync: warning:", warning)
	}
	return nil
}

func readObject(path, label string) (map[string]json.RawMessage, error) {
	config := make(map[string]json.RawMessage)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return config, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", label, err)
	}
	if err := json.Unmarshal(shared.JSONC(data), &config); err != nil || config == nil {
		return nil, fmt.Errorf("parse %s %s: expected JSON object: %v", label, path, err)
	}
	return config, nil
}
