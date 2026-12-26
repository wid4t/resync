package codex

import (
	"encoding/json"
	"testing"

	"resync/shared"
)

func TestProviderNames(t *testing.T) {
	catalog := shared.Catalog{Providers: []shared.Provider{
		{Name: "openai", API: "openai-responses", BaseURL: "https://example.com", Models: []shared.Model{{ID: "one"}}},
		{Name: "sync-openai", API: "openai-responses", BaseURL: "https://example.com", Models: []shared.Model{{ID: "two"}}},
	}}
	providers, _, err := Models(catalog)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"sync-openai", "sync-sync-openai"} {
		fields, ok := providers[id].(map[string]any)
		if !ok || fields["name"] != id {
			t.Errorf("provider %q = %v", id, providers[id])
		}
		picker, err := ModelCatalog(catalog, id)
		if err != nil || len(picker.Models) != 1 {
			t.Errorf("catalog %q = %v, %v", id, picker, err)
		}
	}
	catalog.Providers[0].Name = " "
	if _, _, err := Models(catalog); err == nil {
		t.Fatal("expected empty provider name error")
	}
}

func TestModelCatalog(t *testing.T) {
	catalog := shared.Catalog{Providers: []shared.Provider{
		{Name: "gateway", API: "openai-responses", BaseURL: "https://example.com/v1", APIKey: "$SECRET", Models: []shared.Model{{ID: "deepseek/flash", ContextWindow: 1000000}}},
		{Name: "other", API: "openai-responses", BaseURL: "https://example.com/v1", Models: []shared.Model{{ID: "other-model"}}},
		{Name: "chat", API: "openai-completions", BaseURL: "https://example.com/v1", Models: []shared.Model{{ID: "chat-model"}}},
	}}
	mapped, err := ModelCatalog(catalog, "sync-gateway")
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(mapped)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Models []struct {
			Slug          string            `json:"slug"`
			DisplayName   string            `json:"display_name"`
			Visibility    string            `json:"visibility"`
			ContextWindow int               `json:"context_window"`
			Reasoning     []json.RawMessage `json:"supported_reasoning_levels"`
		} `json:"models"`
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Models) != 1 {
		t.Fatalf("expected one provider's model, got %s", data)
	}
	m := got.Models[0]
	if m.Slug != "deepseek/flash" || m.DisplayName != m.Slug || m.Visibility != "list" || m.ContextWindow != 1000000 || m.Reasoning == nil {
		t.Fatalf("unexpected picker metadata: %+v", m)
	}
	if _, err := ModelCatalog(catalog, "sync-chat"); err == nil {
		t.Fatal("expected Chat Completions provider to be rejected")
	}
	if _, err := ModelCatalog(catalog, "gateway"); err == nil {
		t.Fatal("expected unprefixed provider ID to be rejected")
	}
	catalog.Providers[0].Models = append(catalog.Providers[0].Models, catalog.Providers[0].Models[0])
	if _, err := ModelCatalog(catalog, "sync-gateway"); err == nil {
		t.Fatal("expected duplicate slug to be rejected")
	}
}
