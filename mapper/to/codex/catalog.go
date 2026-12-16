package codex

import (
	"fmt"
	"strings"

	"resync/shared"
)

type PickerCatalog struct {
	Models []map[string]any `json:"models"`
}

// ModelCatalog emits picker metadata for one provider because Codex does not
// route individual entries in a local catalog to different providers.
func ModelCatalog(catalog shared.Catalog, providerID string) (PickerCatalog, error) {
	providers, _, err := Models(catalog)
	if err != nil {
		return PickerCatalog{}, err
	}
	if _, ok := providers[providerID]; !ok {
		return PickerCatalog{}, fmt.Errorf("no compatible Codex provider %q in shared catalog", providerID)
	}
	var models []map[string]any
	seen := make(map[string]bool)
	for _, provider := range catalog.Providers {
		if !compatibleProvider(provider) || codexProviderID(provider.Name) != providerID {
			continue
		}
		for _, model := range provider.Models {
			if strings.TrimSpace(model.ID) == "" {
				continue
			}
			if seen[model.ID] {
				return PickerCatalog{}, fmt.Errorf("duplicate model %q for Codex provider %q", model.ID, providerID)
			}
			seen[model.ID] = true
			name := model.Name
			if name == "" {
				name = model.ID
			}
			modalities := []string{"text"}
			for _, modality := range model.Input {
				if modality == "image" {
					modalities = append(modalities, "image")
					break
				}
			}
			entry := map[string]any{
				"slug": model.ID, "display_name": name, "visibility": "list",
				"supported_in_api": true, "priority": len(models),
				"base_instructions": "You are a coding assistant.",
				"shell_type":        "shell_command", "support_verbosity": false,
				"supports_reasoning_summaries": false, "supports_reasoning_summary_parameter": false,
				"default_reasoning_summary": "none", "default_reasoning_level": "none",
				"supported_reasoning_levels": []any{}, "experimental_supported_tools": []string{},
				"truncation_policy": map[string]any{"mode": "bytes", "limit": 10000},
				"input_modalities":  modalities,
			}
			if model.ContextWindow > 0 {
				entry["context_window"] = model.ContextWindow
			}
			models = append(models, entry)
		}
	}
	if len(models) == 0 {
		return PickerCatalog{}, fmt.Errorf("Codex provider %q has no model IDs", providerID)
	}
	return PickerCatalog{Models: models}, nil
}
