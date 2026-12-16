package main

import (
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
func toPiMCP(mcp, target string, init bool) error { return pi.SyncMCP(mcp, target, init) }
func toOpenCode(models, mcp, target string, init bool) error {
	return opencode.Sync(models, mcp, target, init)
}
func readCatalog(path string) (Catalog, error)       { return shared.ReadModels(path) }
func readMCPCatalog(path string) (MCPCatalog, error) { return shared.ReadMCP(path) }
func writeJSON(path string, value any) error         { return shared.WriteJSON(path, value) }
func overwriteExisting(path string, data []byte) error {
	return shared.OverwriteExisting(path, data)
}
func jsonc(data []byte) []byte { return shared.JSONC(data) }
