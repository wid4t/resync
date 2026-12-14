package shared

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
)

type Catalog struct {
	Version   int        `json:"version"`
	Providers []Provider `json:"providers"`
}

type Provider struct {
	Source  string  `json:"source"`
	Name    string  `json:"name"`
	API     string  `json:"api"`
	BaseURL string  `json:"baseUrl"`
	APIKey  string  `json:"apiKey,omitempty"`
	Models  []Model `json:"models"`
}

type Model struct {
	ID            string   `json:"id"`
	Name          string   `json:"name,omitempty"`
	ContextWindow int      `json:"contextWindow,omitempty"`
	MaxTokens     int      `json:"maxTokens,omitempty"`
	Input         []string `json:"input,omitempty"`
	Reasoning     bool     `json:"reasoning,omitempty"`
}

type MCPServer struct {
	Source string          `json:"source"`
	Name   string          `json:"name"`
	Config json.RawMessage `json:"config"`
}

type MCPCatalog struct {
	Version int         `json:"version"`
	Servers []MCPServer `json:"servers"`
}

func ReadModels(path string) (Catalog, error) {
	catalog := Catalog{Version: 1, Providers: []Provider{}}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return catalog, nil
	}
	if err != nil {
		return catalog, fmt.Errorf("read shared catalog: %w", err)
	}
	if err := json.Unmarshal(data, &catalog); err != nil {
		return catalog, fmt.Errorf("parse shared catalog: %w", err)
	}
	if catalog.Version != 1 {
		return catalog, fmt.Errorf("unsupported shared catalog version %d", catalog.Version)
	}
	return catalog, nil
}

func ReadMCP(path string) (MCPCatalog, error) {
	catalog := MCPCatalog{Version: 1, Servers: []MCPServer{}}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return catalog, nil
	}
	if err != nil {
		return catalog, fmt.Errorf("read shared MCP catalog: %w", err)
	}
	if err := json.Unmarshal(data, &catalog); err != nil {
		return catalog, fmt.Errorf("parse shared MCP catalog: %w", err)
	}
	if catalog.Version != 1 {
		return catalog, fmt.Errorf("unsupported shared MCP catalog version %d", catalog.Version)
	}
	return catalog, nil
}
