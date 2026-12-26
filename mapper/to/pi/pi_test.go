package pi

import (
	"encoding/json"
	"testing"

	"resync/shared"
)

func TestModelsProviderPrefix(t *testing.T) {
	catalog := shared.Catalog{Providers: []shared.Provider{{Name: "example", BaseURL: "https://example.com", API: "openai-completions", Models: []shared.Model{{ID: "vendor/model", Name: "Model"}}}}}
	providers, err := Models(catalog)
	if err != nil {
		t.Fatal(err)
	}
	if len(providers) != 1 || providers["sync-example"] == nil {
		t.Fatalf("unexpected providers: %v", providers)
	}
	var payload struct {
		Models []shared.Model `json:"models"`
	}
	if err := json.Unmarshal(providers["sync-example"], &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Models) != 1 || payload.Models[0].ID != "vendor/model" || payload.Models[0].Name != "Model" {
		t.Fatalf("unexpected models: %+v", payload.Models)
	}
	if catalog.Providers[0].Name != "example" || catalog.Providers[0].Models[0].ID != "vendor/model" {
		t.Fatalf("catalog changed: %+v", catalog)
	}
	catalog.Providers = append(catalog.Providers, catalog.Providers[0])
	if _, err := Models(catalog); err == nil {
		t.Fatal("expected duplicate provider error")
	}
}
