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
	"resync/to/claude"
	"resync/to/codex"
	"resync/to/copilot"
	"resync/to/crush"
	"resync/to/omp"
	"resync/to/opencode"
	"resync/to/pi"
	tozed "resync/to/zed"
)

var version = "v0.1.11"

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

	configDir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}

	var preserveMCPStatus bool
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
			if err := pi.SyncMCP(piMCPSource, piMCPTarget, piInit, preserveMCPStatus); err != nil {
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
	toPi.Flags().BoolVar(&piInit, "init", false, "replace Pi models and MCP servers instead of merging")
	root.AddCommand(toPi)

	var ompModels, ompMCPSource, ompModelsTarget, ompMCPTarget string
	var ompInit bool
	toOMP := &cobra.Command{
		Use: "omp", Short: "Sync models and MCP servers to OMP", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if ompMCPSource == "" {
				ompMCPSource = filepath.Join(filepath.Dir(ompModels), "mcp.json")
			}
			if err := omp.SyncModels(ompModels, ompModelsTarget, ompInit); err != nil {
				return err
			}
			if err := omp.SyncMCP(ompMCPSource, ompMCPTarget, ompInit, preserveMCPStatus); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Synced models into", ompModelsTarget, "and MCP servers into", ompMCPTarget)
			return warnMissingAPIKeys(ompModels, "OMP", cmd.ErrOrStderr())
		},
	}
	toOMP.Flags().StringVar(&ompModels, "models", catalogPath, "shared model catalog file")
	toOMP.Flags().StringVar(&ompMCPSource, "mcp", "", "shared MCP catalog (defaults beside models)")
	toOMP.Flags().StringVar(&ompModelsTarget, "omp-models", filepath.Join(home, ".omp", "agent", "models.yml"), "OMP models file")
	toOMP.Flags().StringVar(&ompMCPTarget, "omp-mcp", filepath.Join(home, ".omp", "agent", "mcp.json"), "OMP MCP file")
	toOMP.Flags().BoolVar(&ompInit, "init", false, "replace OMP models and MCP servers instead of merging")
	root.AddCommand(toOMP)

	configPath := filepath.Join(home, ".config", "opencode", "opencode.json")
	jsoncPath := filepath.Join(home, ".config", "opencode", "opencode.jsonc")
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		if _, err := os.Stat(jsoncPath); err == nil {
			configPath = jsoncPath
		}
	}
	var importOpenModels, importOpenMCP, importOpenConfig string
	fromOpenCode := &cobra.Command{
		Use: "get", Short: "Import OpenCode models and MCP servers", Args: cobra.NoArgs,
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
	root.AddCommand(fromOpenCode)

	var openModels, openMCP, openConfig string
	var openInit bool
	toOpenCode := &cobra.Command{
		Use: "opencode", Short: "Sync models and MCP servers to OpenCode", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if openMCP == "" {
				openMCP = filepath.Join(filepath.Dir(openModels), "mcp.json")
			}
			if err := opencode.Sync(openModels, openMCP, openConfig, openInit, preserveMCPStatus); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Synced models and MCP servers into", openConfig)
			return warnMissingAPIKeys(openModels, "OpenCode", cmd.ErrOrStderr())
		},
	}
	toOpenCode.Flags().StringVar(&openModels, "models", catalogPath, "shared model catalog file")
	toOpenCode.Flags().StringVar(&openMCP, "mcp", "", "shared MCP catalog (defaults beside models)")
	toOpenCode.Flags().StringVar(&openConfig, "opencode-config", configPath, "OpenCode global config file")
	toOpenCode.Flags().BoolVar(&openInit, "init", false, "replace OpenCode providers and MCP servers instead of merging")
	root.AddCommand(toOpenCode)

	var targetZedModels, targetZedMCP, targetZedSettings string
	var targetZedInit bool
	toZed := &cobra.Command{
		Use: "zed", Short: "Sync models and MCP servers to Zed", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if targetZedMCP == "" {
				targetZedMCP = filepath.Join(filepath.Dir(targetZedModels), "mcp.json")
			}
			if err := tozed.Sync(targetZedModels, targetZedMCP, targetZedSettings, targetZedInit, preserveMCPStatus); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Synced models and MCP servers into", targetZedSettings)
			return nil
		},
	}
	toZed.Flags().StringVar(&targetZedModels, "models", catalogPath, "shared model catalog file")
	toZed.Flags().StringVar(&targetZedMCP, "mcp", "", "shared MCP catalog (defaults beside models)")
	toZed.Flags().StringVar(&targetZedSettings, "settings", filepath.Join(configDir, "Zed", "settings.json"), "Zed settings file")
	toZed.Flags().BoolVar(&targetZedInit, "init", false, "replace Zed compatible model families and MCP servers instead of merging")
	root.AddCommand(toZed)

	var claudeModels, claudeMCP, claudeSettings, claudeMCPTarget, claudeProject string
	var claudeInit bool
	toClaude := &cobra.Command{
		Use: "claude", Short: "Sync Claude Code model slots and MCP servers", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			catalog, err := shared.ReadModels(claudeModels)
			if err != nil {
				return err
			}
			provider, selected, err := claude.SelectModels(catalog, cmd.InOrStdin(), cmd.OutOrStdout(), claudeInit)
			if err != nil {
				return err
			}
			if claudeMCP == "" {
				claudeMCP = filepath.Join(filepath.Dir(claudeModels), "mcp.json")
			}
			projectPath, err := claudeProjectPath(claudeProject)
			if err != nil {
				return err
			}
			if err := claude.Sync(claudeModels, claudeMCP, claudeSettings, claudeMCPTarget, projectPath, provider, selected, claudeInit); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Synced Claude Code model slots into", claudeSettings, "; checked MCP catalog for", claudeMCPTarget, "(disabled MCP scoped to", projectPath+")")
			return nil
		},
	}
	toClaude.Flags().StringVar(&claudeModels, "models", catalogPath, "shared model catalog file")
	toClaude.Flags().StringVar(&claudeMCP, "mcp", "", "shared MCP catalog (defaults beside models)")
	toClaude.Flags().StringVar(&claudeSettings, "claude-settings", filepath.Join(home, ".claude", "settings.json"), "Claude Code user settings file")
	toClaude.Flags().StringVar(&claudeMCPTarget, "claude-mcp", filepath.Join(home, ".claude.json"), "Claude Code user MCP file")
	toClaude.Flags().StringVar(&claudeProject, "claude-project", "", "project directory for disabled MCP servers (defaults to current Git root or directory)")

	toClaude.Flags().BoolVar(&claudeInit, "init", false, "clear Claude Code settings model overrides and replace MCP in user and current project scopes")
	root.AddCommand(toClaude)

	var crushModels, crushMCP, crushConfig string
	var crushInit bool
	toCrush := &cobra.Command{
		Use: "crush", Short: "Sync models and MCP servers to Crush", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if crushMCP == "" {
				crushMCP = filepath.Join(filepath.Dir(crushModels), "mcp.json")
			}
			if err := crush.Sync(crushModels, crushMCP, crushConfig, crushInit, preserveMCPStatus); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Synced models and MCP servers into", crushConfig)
			return warnMissingAPIKeys(crushModels, "Crush", cmd.ErrOrStderr())
		},
	}
	toCrush.Flags().StringVar(&crushModels, "models", catalogPath, "shared model catalog file")
	toCrush.Flags().StringVar(&crushMCP, "mcp", "", "shared MCP catalog (defaults beside models)")
	toCrush.Flags().StringVar(&crushConfig, "crush-config", filepath.Join(home, ".config", "crush", "crush.json"), "Crush global JSON config file")
	toCrush.Flags().BoolVar(&crushInit, "init", false, "replace Crush providers and compatible MCP entries instead of merging")
	root.AddCommand(toCrush)

	codexHome := os.Getenv("CODEX_HOME")
	if codexHome == "" {
		codexHome = filepath.Join(home, ".codex")
	}
	var codexModels, codexMCP, codexConfig string
	var codexInit bool
	toCodex := &cobra.Command{
		Use: "codex", Short: "Sync Responses providers and MCP servers to Codex", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if codexMCP == "" {
				codexMCP = filepath.Join(filepath.Dir(codexModels), "mcp.json")
			}
			if err := codex.Sync(codexModels, codexMCP, codexConfig, codexInit, preserveMCPStatus, cmd.OutOrStdout(), cmd.ErrOrStderr()); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Checked Codex providers and MCP servers in", codexConfig)
			return nil
		},
	}
	toCodex.Flags().StringVar(&codexModels, "models", catalogPath, "shared model catalog file")
	toCodex.Flags().StringVar(&codexMCP, "mcp", "", "shared MCP catalog (defaults beside models)")
	toCodex.PersistentFlags().StringVar(&codexConfig, "codex-config", filepath.Join(codexHome, "config.toml"), "Codex user config file")
	toCodex.Flags().BoolVar(&codexInit, "init", false, "replace Codex provider and MCP tables when compatible entries exist")
	var codexCatalogModels string
	toCodexCatalog := &cobra.Command{
		Use: "catalog <provider>", Short: "Export one Responses provider's models for the Codex picker", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path, err := filepath.Abs(filepath.Join(codexHome, "resync-model-catalog.json"))
			if err != nil {
				return err
			}
			if err := codex.WriteModelCatalog(codexCatalogModels, path, args[0]); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Wrote Codex model catalog to", filepath.ToSlash(path))
			return nil
		},
	}
	toCodexCatalog.Flags().StringVar(&codexCatalogModels, "models", catalogPath, "shared model catalog file")
	toCodex.AddCommand(toCodexCatalog, &cobra.Command{
		Use: "default", Short: "Restore Codex model and provider defaults without changing MCP", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			changed, err := codex.ResetModelDefaults(codexConfig)
			if err != nil {
				return err
			}
			if changed {
				fmt.Fprintln(cmd.OutOrStdout(), "Reset Codex model and provider overrides in", codexConfig)
			} else {
				fmt.Fprintln(cmd.OutOrStdout(), "No Codex model or provider overrides to reset in", codexConfig)
			}
			return nil
		},
	})
	root.AddCommand(toCodex)

	copilotHome := os.Getenv("COPILOT_HOME")
	if copilotHome == "" {
		copilotHome = filepath.Join(home, ".copilot")
	}
	copilotProvidersDefault := os.Getenv("COPILOT_PROVIDERS_CONFIG")
	if copilotProvidersDefault == "" {
		copilotProvidersDefault = filepath.Join(copilotHome, "providers.json")
	}
	var copilotModels, copilotMCP, copilotProviders, copilotMCPTarget, copilotSettings string
	var copilotInit bool
	toCopilot := &cobra.Command{
		Use: "copilot", Short: "Sync custom models and MCP servers to GitHub Copilot CLI", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			mcp := copilotMCP
			if mcp == "" {
				mcp = filepath.Join(filepath.Dir(copilotModels), "mcp.json")
			}
			if err := copilot.Sync(copilotModels, mcp, copilotProviders, copilotMCPTarget, copilotSettings, copilotInit, preserveMCPStatus); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), "Checked Copilot CLI providers in", copilotProviders, "and MCP servers in", copilotMCPTarget)
			return warnMissingAPIKeys(copilotModels, "Copilot CLI", cmd.ErrOrStderr())
		},
	}
	toCopilot.Flags().StringVar(&copilotModels, "models", catalogPath, "shared model catalog file")
	toCopilot.Flags().StringVar(&copilotMCP, "mcp", "", "shared MCP catalog (defaults beside models)")
	toCopilot.Flags().StringVar(&copilotProviders, "copilot-providers", copilotProvidersDefault, "Copilot CLI BYOK registry")
	toCopilot.Flags().StringVar(&copilotMCPTarget, "copilot-mcp", filepath.Join(copilotHome, "mcp-config.json"), "Copilot CLI user MCP file")
	toCopilot.Flags().StringVar(&copilotSettings, "copilot-settings", filepath.Join(copilotHome, "settings.json"), "Copilot CLI user settings file for MCP status")
	toCopilot.Flags().BoolVar(&copilotInit, "init", false, "replace Copilot CLI providers, models, and MCP entries when compatible entries exist")
	root.AddCommand(toCopilot)

	var agyMCP, agyTarget string
	var agyInit bool
	toAgy := &cobra.Command{
		Use: "agy", Short: "Sync MCP servers to Antigravity CLI", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := antigravity.Sync(agyMCP, agyTarget, agyInit, preserveMCPStatus); err != nil {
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
	root.AddCommand(toAgy)

	var all, allInit bool
	root.Flags().BoolVar(&all, "all", false, "sync shared catalogs into all non-interactive destinations")
	root.Flags().BoolVar(&allInit, "init", false, "use each destination's --init behavior with --all")
	syncAll := func(cmd *cobra.Command, init bool) error {
		piInit, ompInit, openInit, targetZedInit, agyInit, crushInit, codexInit, copilotInit = init, init, init, init, init, init, init, init
		var failures []error
		targets := []*cobra.Command{toPi, toOMP, toOpenCode, toZed, toAgy, toCrush, toCodex, toCopilot}
		for _, target := range targets {
			if err := target.RunE(cmd, nil); err != nil {
				failures = append(failures, fmt.Errorf("%s: %w", target.Name(), err))
			}
		}
		return errors.Join(failures...)
	}
	root.Args = cobra.NoArgs
	root.RunE = func(cmd *cobra.Command, _ []string) error {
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
	var autoInit bool
	auto := &cobra.Command{
		Use: "auto", Short: "Import OpenCode then sync all non-interactive destinations", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := fromOpenCode.RunE(cmd, nil); err != nil {
				return fmt.Errorf("opencode import: %w", err)
			}
			preserveMCPStatus = !autoInit
			defer func() { preserveMCPStatus = false }()
			return syncAll(cmd, autoInit)
		},
	}
	auto.Flags().BoolVar(&autoInit, "init", false, "use each destination's --init behavior after importing OpenCode")
	root.AddCommand(auto)
	return root, nil
}

func claudeProjectPath(dir string) (string, error) {
	var err error
	if dir == "" {
		dir, err = os.Getwd()
		if err != nil {
			return "", err
		}
		for current := dir; ; current = filepath.Dir(current) {
			if _, err := os.Stat(filepath.Join(current, ".git")); err == nil {
				dir = current
				break
			}
			if parent := filepath.Dir(current); parent == current {
				break
			}
		}
	}
	path, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("Claude Code project directory: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("Claude Code project path %q is not a directory", path)
	}
	return filepath.ToSlash(path), nil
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
