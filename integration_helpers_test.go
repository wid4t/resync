package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/BurntSushi/toml"

	"resync/shared"
	"resync/to/opencode"
	"resync/to/pi"
)

type Catalog = shared.Catalog
type Provider = shared.Provider
type Model = shared.Model
type MCPCatalog = shared.MCPCatalog
type MCPServer = shared.MCPServer

func toPi(models, target string, init bool) error { return pi.SyncModels(models, target, init) }
func toPiMCP(mcp, target string, init bool) error { return pi.SyncMCP(mcp, target, init, false) }
func toOpenCode(models, mcp, target string, init bool) error {
	return opencode.Sync(models, mcp, target, init, false)
}
func readCatalog(path string) (Catalog, error)       { return shared.ReadModels(path) }
func readMCPCatalog(path string) (MCPCatalog, error) { return shared.ReadMCP(path) }
func writeJSON(path string, value any) error         { return shared.WriteJSON(path, value) }
func overwriteExisting(path string, data []byte) error {
	return shared.OverwriteExisting(path, data)
}
func jsonc(data []byte) []byte { return shared.JSONC(data) }

func assertAutoMCPPreservesStatus(t *testing.T, home string) {
	t.Helper()
	checks := []struct {
		path     string
		keys     []string
		field    string
		inverted bool
		opposite bool
	}{
		{filepath.Join(home, ".pi", "agent", "mcp.json"), []string{"mcpServers"}, "enabled", false, false},
		{filepath.Join(home, ".config", "opencode", "opencode.json"), []string{"mcp", "servers"}, "disabled", true, false},
		{filepath.Join(home, "AppData", "Roaming", "Zed", "settings.json"), []string{"context_servers"}, "enabled", false, false},
		{filepath.Join(home, ".gemini", "config", "mcp_config.json"), []string{"mcpServers"}, "disabled", true, false},
		{filepath.Join(home, ".config", "crush", "crush.json"), []string{"mcp"}, "disabled", true, true},
	}
	for _, check := range checks {
		data, err := os.ReadFile(check.path)
		if err != nil {
			t.Fatal(err)
		}
		var object map[string]any
		if err := json.Unmarshal(data, &object); err != nil {
			t.Fatalf("parse %s: %v", check.path, err)
		}
		for _, key := range check.keys {
			var ok bool
			object, ok = object[key].(map[string]any)
			if !ok {
				t.Fatalf("%s missing object %q: %s", check.path, key, data)
			}
		}
		for _, name := range []string{"active", "inactive", "implicit"} {
			server, ok := object[name].(map[string]any)
			if !ok {
				t.Errorf("%s missing server %s", check.path, name)
				continue
			}
			wantEnabled := name != "inactive"
			if check.opposite && name != "implicit" {
				wantEnabled = !wantEnabled
			}
			value, exists := server[check.field]
			if name == "implicit" {
				if exists {
					t.Errorf("%s %s gained a status field: %s", check.path, name, data)
				}
			} else if status, ok := value.(bool); !ok || (status != check.inverted) != wantEnabled {
				t.Errorf("%s %s status = %v, want %t: %s", check.path, name, value, wantEnabled != check.inverted, data)
			}
			command := server["command"]
			if parts, ok := command.([]any); ok && len(parts) > 0 {
				command = parts[0]
			}
			if command != "npx" {
				t.Errorf("%s %s command = %v, want npx: %s", check.path, name, command, data)
			}
		}
	}
	path := filepath.Join(home, ".codex", "config.toml")
	var config struct {
		Servers map[string]struct {
			Command string `toml:"command"`
			Enabled *bool  `toml:"enabled"`
		} `toml:"mcp_servers"`
	}
	if _, err := toml.DecodeFile(path, &config); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"active", "inactive", "implicit"} {
		server, ok := config.Servers[name]
		if !ok || server.Command != "npx" {
			t.Errorf("%s %s missing or command not replaced: %+v", path, name, server)
			continue
		}
		if name == "implicit" {
			if server.Enabled != nil {
				t.Errorf("%s %s gained a status field", path, name)
			}
		} else if want := name == "active"; server.Enabled == nil || *server.Enabled != want {
			t.Errorf("%s %s enabled must be explicitly %t", path, name, want)
		}
	}
}

func assertAutoMCPDisabled(t *testing.T, home string) {
	t.Helper()
	checks := []struct {
		path  string
		keys  []string
		field string
		value bool
	}{
		{filepath.Join(home, ".pi", "agent", "mcp.json"), []string{"mcpServers", "tool"}, "enabled", false},
		{filepath.Join(home, ".config", "opencode", "opencode.json"), []string{"mcp", "servers", "tool"}, "disabled", true},
		{filepath.Join(home, "AppData", "Roaming", "Zed", "settings.json"), []string{"context_servers", "tool"}, "enabled", false},
		{filepath.Join(home, ".gemini", "config", "mcp_config.json"), []string{"mcpServers", "tool"}, "disabled", true},
		{filepath.Join(home, ".config", "crush", "crush.json"), []string{"mcp", "tool"}, "disabled", true},
	}
	for _, check := range checks {
		data, err := os.ReadFile(check.path)
		if err != nil {
			t.Fatal(err)
		}
		var object map[string]any
		if err := json.Unmarshal(data, &object); err != nil {
			t.Fatalf("parse %s: %v", check.path, err)
		}
		for _, key := range check.keys {
			var ok bool
			object, ok = object[key].(map[string]any)
			if !ok {
				t.Fatalf("%s missing object %q: %s", check.path, key, data)
			}
		}
		if value, ok := object[check.field].(bool); !ok || value != check.value {
			t.Errorf("%s tool %s must be explicitly %t: %s", check.path, check.field, check.value, data)
		}
	}
	path := filepath.Join(home, ".codex", "config.toml")
	var config struct {
		Servers map[string]struct {
			Enabled *bool `toml:"enabled"`
		} `toml:"mcp_servers"`
	}
	if _, err := toml.DecodeFile(path, &config); err != nil {
		t.Fatal(err)
	}
	server, ok := config.Servers["tool"]
	if !ok || server.Enabled == nil || *server.Enabled {
		t.Errorf("%s tool enabled must be explicitly false", path)
	}
}
