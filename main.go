package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	fromopencode "resync/from/opencode"

	"resync/shared"
	"resync/to/antigravity"
	"resync/to/opencode"
	"resync/to/pi"
	tozed "resync/to/zed"
)

var version = "v0.1.1"

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "resync:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	root, err := newRootCommand()
	if err != nil {
		return err
	}
	root.SetArgs(args)
	root.SetOut(out)
	root.SetErr(os.Stderr)
	root.SilenceUsage = true
	root.SilenceErrors = true
	return root.Execute()
}

func newRootCommand() (*cobra.Command, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	catalogPath := filepath.Join(home, ".config", "resync", "models.json")
	root := &cobra.Command{Use: "resync", Short: "Sync AI models and MCP servers between tools", Version: version}
	root.Flags().BoolP("version", "v", false, "print version")
	root.AddCommand(&cobra.Command{
		Use: "version", Short: "Print resync version", Args: cobra.NoArgs,
		Run: func(cmd *cobra.Command, _ []string) {
			fmt.Fprintf(cmd.OutOrStdout(), "resync version %s\n", version)
		},
	})
	from := &cobra.Command{Use: "from", Short: "Import source configuration"}
	to := &cobra.Command{Use: "to", Short: "Sync to a destination"}
	root.AddCommand(from, to)

	configDir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}

	var piModels, piMCPSource, piModelsTarget, piMCPTarget string
	var piInit bool
	toPi := &cobra.Command{
		Use: "pi", Short: "Sync models and MCP servers to Pi", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if piMCPSource == "" {
				piMCPSource = filepath.Join(filepath.Dir(piModels), "mcp.json")
			}
			if err := pi.SyncModels(piModels, piModelsTarget, piInit); err != nil {
				return err
			}
			if err := pi.SyncMCP(piMCPSource, piMCPTarget); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Synced models into", piModelsTarget, "and MCP servers into", piMCPTarget)
			return warnMissingAPIKeys(piModels, "Pi", cmd.ErrOrStderr())
		},
	}
	toPi.Flags().StringVar(&piModels, "models", catalogPath, "shared model catalog file")
	toPi.Flags().StringVar(&piMCPSource, "mcp", "", "shared MCP catalog (defaults beside models)")
	toPi.Flags().StringVar(&piModelsTarget, "pi-models", filepath.Join(home, ".pi", "agent", "models.json"), "Pi models file")
	toPi.Flags().StringVar(&piMCPTarget, "pi-mcp", filepath.Join(home, ".pi", "agent", "mcp.json"), "Pi MCP file")
	toPi.Flags().BoolVar(&piInit, "init", false, "replace Pi models config instead of merging")
	to.AddCommand(toPi)

	configPath := filepath.Join(home, ".config", "opencode", "opencode.json")
	jsoncPath := filepath.Join(home, ".config", "opencode", "opencode.jsonc")
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		if _, err := os.Stat(jsoncPath); err == nil {
			configPath = jsoncPath
		}
	}
	var importOpenModels, importOpenMCP, importOpenConfig string
	fromOpenCode := &cobra.Command{
		Use: "opencode", Short: "Import OpenCode models and MCP servers", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if importOpenMCP == "" {
				importOpenMCP = filepath.Join(filepath.Dir(importOpenModels), "mcp.json")
			}
			if err := fromopencode.Import(importOpenConfig, importOpenModels, importOpenMCP); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Imported OpenCode models into", importOpenModels, "and MCP servers into", importOpenMCP)
			return nil
		},
	}
	fromOpenCode.Flags().StringVar(&importOpenConfig, "opencode-config", configPath, "OpenCode global config file")
	fromOpenCode.Flags().StringVar(&importOpenModels, "models", catalogPath, "shared model catalog file")
	fromOpenCode.Flags().StringVar(&importOpenMCP, "mcp", "", "shared MCP catalog (defaults beside models)")
	from.AddCommand(fromOpenCode)

	var openModels, openMCP, openConfig string
	var openInit bool
	toOpenCode := &cobra.Command{
		Use: "opencode", Short: "Sync models and MCP servers to OpenCode", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if openMCP == "" {
				openMCP = filepath.Join(filepath.Dir(openModels), "mcp.json")
			}
			if err := opencode.Sync(openModels, openMCP, openConfig, openInit); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Synced models and MCP servers into", openConfig)
			return warnMissingAPIKeys(openModels, "OpenCode", cmd.ErrOrStderr())
		},
	}
	toOpenCode.Flags().StringVar(&openModels, "models", catalogPath, "shared model catalog file")
	toOpenCode.Flags().StringVar(&openMCP, "mcp", "", "shared MCP catalog (defaults beside models)")
	toOpenCode.Flags().StringVar(&openConfig, "opencode-config", configPath, "OpenCode global config file")
	toOpenCode.Flags().BoolVar(&openInit, "init", false, "replace OpenCode provider entries instead of merging")
	to.AddCommand(toOpenCode)

	var targetZedModels, targetZedMCP, targetZedSettings string
	var targetZedInit bool
	toZed := &cobra.Command{
		Use: "zed", Short: "Sync models and MCP servers to Zed", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if targetZedMCP == "" {
				targetZedMCP = filepath.Join(filepath.Dir(targetZedModels), "mcp.json")
			}
			if err := tozed.Sync(targetZedModels, targetZedMCP, targetZedSettings, targetZedInit); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Synced models and MCP servers into", targetZedSettings)
			return nil
		},
	}
	toZed.Flags().StringVar(&targetZedModels, "models", catalogPath, "shared model catalog file")
	toZed.Flags().StringVar(&targetZedMCP, "mcp", "", "shared MCP catalog (defaults beside models)")
	toZed.Flags().StringVar(&targetZedSettings, "settings", filepath.Join(configDir, "Zed", "settings.json"), "Zed settings file")
	toZed.Flags().BoolVar(&targetZedInit, "init", false, "replace Zed compatible model families instead of merging")
	to.AddCommand(toZed)

	var agyMCP, agyTarget string
	var agyInit bool
	toAgy := &cobra.Command{
		Use: "agy", Short: "Sync MCP servers to Antigravity CLI", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := antigravity.Sync(agyMCP, agyTarget, agyInit); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Synced MCP servers into", agyTarget)
			fmt.Fprintln(cmd.OutOrStdout(), "Antigravity CLI does not support these OpenAI/Anthropic model providers; models were not synced")
			return nil
		},
	}
	toAgy.Flags().StringVar(&agyMCP, "mcp", filepath.Join(filepath.Dir(catalogPath), "mcp.json"), "shared MCP catalog file")
	toAgy.Flags().StringVar(&agyTarget, "agy-mcp", filepath.Join(home, ".gemini", "config", "mcp_config.json"), "Antigravity CLI global MCP file")
	toAgy.Flags().BoolVar(&agyInit, "init", false, "replace existing Antigravity CLI MCP servers instead of merging")
	to.AddCommand(toAgy)

	var all, allInit bool
	to.Flags().BoolVar(&all, "all", false, "sync shared catalogs into Pi, OpenCode, Zed, and Antigravity CLI")
	to.Flags().BoolVar(&allInit, "init", false, "use each destination's --init behavior with --all")
	syncAll := func(cmd *cobra.Command, init bool) error {
		piInit, openInit, targetZedInit, agyInit = init, init, init, init
		var failures []error
		for _, target := range []*cobra.Command{toPi, toOpenCode, toZed, toAgy} {
			if err := target.RunE(cmd, nil); err != nil {
				failures = append(failures, fmt.Errorf("%s: %w", target.Name(), err))
			}
		}
		return errors.Join(failures...)
	}
	to.Args = cobra.NoArgs
	to.RunE = func(cmd *cobra.Command, _ []string) error {
		if !all {
			return cmd.Help()
		}
		return syncAll(cmd, allInit)
	}
	var updateFormat string
	update := &cobra.Command{
		Use: "update", Short: "Download and verify latest CLI installer", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runUpdate(cmd.Context(), cmd.OutOrStdout(), version, updateFormat)
		},
	}
	update.Flags().StringVar(&updateFormat, "package", "", "Linux installer format: deb or rpm")
	root.AddCommand(update)
	root.AddCommand(&cobra.Command{
		Use: "auto", Short: "Import OpenCode then initialize every destination", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := fromOpenCode.RunE(cmd, nil); err != nil {
				return fmt.Errorf("opencode import: %w", err)
			}
			return syncAll(cmd, true)
		},
	})
	return root, nil
}

func warnMissingAPIKeys(path, destination string, out io.Writer) error {
	catalog, err := shared.ReadModels(path)
	if err != nil {
		return err
	}
	for _, key := range missingAPIKeys(catalog) {
		fmt.Fprintf(out, "resync: warning: %s is unset here; %s may hide models until its process has this key or other credentials\n", key, destination)
	}
	return nil
}

func missingAPIKeys(catalog shared.Catalog) []string {
	missing := make(map[string]bool)
	for _, provider := range catalog.Providers {
		key := strings.TrimPrefix(provider.APIKey, "$")
		if strings.HasPrefix(provider.APIKey, "${") && strings.HasSuffix(provider.APIKey, "}") {
			key = strings.TrimSuffix(strings.TrimPrefix(provider.APIKey, "${"), "}")
		}
		if key != provider.APIKey && key != "" && os.Getenv(key) == "" {
			missing[key] = true
		}
	}
	keys := make([]string, 0, len(missing))
	for key := range missing {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
