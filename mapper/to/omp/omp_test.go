package omp

import (
	"testing"

	"resync/shared"
)

func TestModelsProviderPrefix(t *testing.T) {
	catalog := shared.Catalog{Providers: []shared.Provider{{Name: "example", BaseURL: "https://example.com", API: "openai-completions", Models: []shared.Model{{ID: "vendor/model", Name: "Model"}}}}}
	providers, err := Models(catalog)
	if err != nil {
		t.Fatal(err)
	}
	provider, ok := providers["sync-example"].(map[string]any)
	if len(providers) != 1 || !ok {
		t.Fatalf("unexpected providers: %v", providers)
	}
	models, ok := provider["models"].([]map[string]any)
	if !ok || len(models) != 1 || models[0]["id"] != "vendor/model" || models[0]["name"] != "Model" {
		t.Fatalf("unexpected models: %v", provider["models"])
	}
	if catalog.Providers[0].Name != "example" || catalog.Providers[0].Models[0].ID != "vendor/model" {
		t.Fatalf("catalog changed: %+v", catalog)
	}
	catalog.Providers = append(catalog.Providers, catalog.Providers[0])
	if _, err := Models(catalog); err == nil {
		t.Fatal("expected duplicate provider error")
	}
}
