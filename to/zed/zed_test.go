package zed

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSyncSkippedEnvironmentURL(t *testing.T) {
	for _, init := range []bool{false, true} {
		for _, onlySkipped := range []bool{false, true} {
			t.Run(map[bool]string{false: "merge", true: "init"}[init]+map[bool]string{false: "-mixed", true: "-only-skipped"}[onlySkipped], func(t *testing.T) {
				dir := t.TempDir()
				models, mcp, settings := filepath.Join(dir, "models.json"), filepath.Join(dir, "mcp.json"), filepath.Join(dir, "settings.json")
				files := map[string]string{
					models:   `{"providers":[{"name":"example","baseUrl":"https://example.com","api":"openai-completions","models":[{"id":"model"}]}]}`,
					settings: `{"context_servers":{"mxterm":{"url":"https://existing.example","enabled":false,"custom":42},"other":{"command":"old"},"disabled":{"command":"old","enabled":true}}}`,
				}
				servers := `{"name":"mxterm","config":{"url":"${MXTERM_MCP_URL}"}}`
				if !onlySkipped {
					servers += `,{"name":"disabled","config":{"command":"new","enabled":false}},{"name":"remote","config":{"url":"https://example.com/mcp"}}`
				}
				files[mcp] = `{"servers":[` + servers + `]}`
				for path, data := range files {
					if err := os.WriteFile(path, []byte(data), 0600); err != nil {
						t.Fatal(err)
					}
				}
				t.Setenv("MXTERM_MCP_URL", "https://secret.example/token")
				if err := Sync(models, mcp, settings, init, true); err != nil {
					t.Fatal(err)
				}
				data, err := os.ReadFile(settings)
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(string(data), "secret.example") || strings.Contains(string(data), "${MXTERM_MCP_URL}") {
					t.Fatalf("URL leaked into settings: %s", data)
				}
				var result struct {
					Context map[string]json.RawMessage `json:"context_servers"`
				}
				if err := json.Unmarshal(data, &result); err != nil {
					t.Fatal(err)
				}
				var mxterm map[string]any
				if err := json.Unmarshal(result.Context["mxterm"], &mxterm); err != nil {
					t.Fatal(err)
				}
				if mxterm["url"] != "https://existing.example" || mxterm["enabled"] != false || mxterm["custom"] != float64(42) {
					t.Fatalf("existing server changed: %s", result.Context["mxterm"])
				}
				if !onlySkipped {
					var disabled map[string]any
					if err := json.Unmarshal(result.Context["disabled"], &disabled); err != nil {
						t.Fatal(err)
					}
					if disabled["enabled"] != !init || disabled["command"] != "new" {
						t.Fatalf("incorrect mapped server status: %v", disabled)
					}
					if _, exists := result.Context["other"]; exists == init {
						t.Fatalf("incorrect init/merge behavior: %s", data)
					}
					if result.Context["remote"] == nil {
						t.Fatalf("literal remote missing: %s", data)
					}
				}
			})
		}
	}
}
