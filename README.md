# resync

**One catalog. Your AI models and MCP servers, across your tools.**

Set up compatible providers and MCP servers in OpenCode, then sync them to **Pi, OpenCode, Zed, Crush, Codex, and Antigravity CLI**. Run `resync claude` separately to select Claude Code model slots. Antigravity CLI receives MCP servers only, not models.

## Why resync?

- **One place to edit:** Models and MCP servers live in tool-independent `models.json` and `mcp.json` catalogs.
- **Bring your setup along:** Sync compatible models and servers to the tools you actually use.
- **Keep your MCP choices:** Routine `resync auto` updates matching servers without changing whether they are enabled.
- **Pick your destination:** Sync everything supported by `--all`, or choose `pi`, `opencode`, `zed`, `crush`, `claude`, or `agy`.
- **Keep keys where they belong:** Zed and Claude Code credentials are not copied from the shared catalog.

## Install

Grab the [latest release](https://github.com/wid4t/resync/releases/latest) for your platform:

| Platform                    | Package          |
| --------------------------- | ---------------- |
| Windows x86-64              | `.msi`           |
| macOS Intel / Apple Silicon | Universal `.pkg` |
| Linux x86-64 / ARM64        | `.deb` or `.rpm` |

Install the package. On Windows, open a **new terminal** afterward so `resync` is on your `PATH`.

Prefer building from source? You need Go 1.23:

```sh
go build -o resync .
./resync --version
```

Windows MSI and macOS PKG packages are currently unsigned; your OS may warn or block installation.

## Get started

After installation, configure your providers and MCP servers in OpenCode. **Back up existing destination configs** before the first sync: `--init` replaces existing MCP lists and each destination's supported model settings, as described below.

1. **First sync:** Run `resync auto --init`. It imports OpenCode, replaces destination MCP lists where compatible servers are available, and writes every synced MCP server disabled, even if it was previously enabled. Then enable the servers you want in each destination.
2. **Later syncs:** Run `resync auto`. It replaces the configuration of same-name MCP servers but preserves their enabled or disabled status in each destination. New servers start disabled. Unrelated entries stay unchanged.

Both commands import the global OpenCode config (`opencode.json` or `opencode.jsonc`) into `~/.config/resync/models.json` and `~/.config/resync/mcp.json` (under `%USERPROFILE%\.config\resync\` on Windows), then sync Pi, OpenCode, Zed, Antigravity CLI, Crush, and Codex. Default installations need no path flags.

To import and sync separately, use `resync get` followed by `resync --all`. This route does not sync Codex.

The catalogs are ordinary JSON files: edit them directly or add providers from other sources. Use `resync get --help` or `resync <destination> --help` for custom source and destination paths.

## Choose your sync

| Command                                  | What happens                                                                                                  |
| ---------------------------------------- | ------------------------------------------------------------------------------------------------------------- |
| `resync --all`                           | Merge existing catalogs into Pi, OpenCode, Zed, Antigravity CLI, and Crush.                                   |
| `resync pi` / `opencode` / `zed` / `agy` | Merge into one destination.                                                                                   |
| `resync crush`                           | Merge compatible models and MCP into Crush's global `crush.json`.                                             |
| `resync crush --init`                    | Replace Crush `providers` and `mcp` from compatible catalog entries; preserve other settings.                 |
| `resync claude`                          | Choose Claude Code model slots; sync MCP servers disabled for the current project.                            |
| `resync claude --init`                   | Clear settings-level model overrides; replace global and selected-project MCP entries.                        |
| `resync --all --init`                    | Apply every included destination's reset behavior. **Review destination files first.**                        |
| `resync auto`                            | **Routine sync.** Import OpenCode, merge into six destinations, and keep matching MCP server status.          |
| `resync auto --init`                     | **First sync.** Import OpenCode, apply each destination's reset behavior, and disable all synced MCP servers. |

Only `resync auto` without `--init` preserves the status of matching MCP servers. `--all` and individual commands write new and replaced servers disabled, with or without `--init`.

`--init` is destination-specific:

- **Pi:** Replaces its entire models file and `mcpServers` in its MCP file; preserves other MCP file settings.
- **OpenCode:** Replaces `providers` and `mcp.servers`; preserves other settings, including MCP options.
- **Zed:** Replaces its two compatible model families and `context_servers`; preserves other settings. Synced MCP servers use `enabled: false`.
- **Crush:** Replaces `providers` and `mcp`; preserves other top-level settings, including `lsp`.
- **Claude Code:** Clears `env.ANTHROPIC_MODEL` and `env.ANTHROPIC_DEFAULT_*_MODEL` before setting selected models and endpoint. Replaces user-scope `mcpServers` and selected-project `mcpServers` and `disabledMcpServers`; preserves other projects and project preferences.
- **Antigravity CLI:** Replaces its entire MCP config.

Pi, OpenCode, Zed, Crush, and Claude Code leave existing MCP configuration unchanged if the catalog has no compatible servers; `--init` will not erase it by accident. Antigravity CLI instead reports an error if its catalog has no compatible servers.

If import fails during `resync auto` or `resync auto --init`, no destination sync starts. Otherwise, either command attempts all six destinations and reports failures by name; earlier destinations may already be updated. `--all` attempts the original five destinations without importing first or syncing Codex. Claude Code is excluded from `--all` and `auto` because model selection requires an interactive prompt.

### Codex: Responses providers and MCP

```sh
resync codex
resync codex --init
resync codex default
```

`auto` includes Codex; `--all` does not. Sync targets `~/.codex/config.toml` (or `$CODEX_HOME/config.toml`). Override with `--codex-config`; use `--models` and `--mcp` to select catalogs.

Merge keeps unrelated entries and replaces same-name providers and MCP servers. `--init` replaces `[model_providers]` and `[mcp_servers]` when their respective catalog has compatible entries. It retains existing providers referenced by `model_provider` or `[profiles]` unless replaced by a same-name catalog entry. Other settings stay intact, but TOML comments and formatting are not preserved.

Only OpenAI Responses providers sync. Built-in provider names are prefixed with `resync-` to avoid conflicts. API key references such as `$MY_API_KEY` become `env_key`; literal provider API keys are not copied. `resync codex`, `resync codex --init`, `resync auto`, and `resync auto --init` also activate a picker catalog. Sync uses the current `model_provider` if it is in the compatible catalog, otherwise it uses the sole compatible provider. With multiple candidates and no match, the existing selection stays unchanged; set `model_provider` to your preferred ID and sync again. Without a compatible provider, sync leaves model settings unchanged.

Sync automatically generates `resync-active-model-catalog.json` beside `config.toml` and replaces the top-level `model_provider`, `model`, `model_catalog_json`, and `model_reasoning_effort` settings. It keeps the current model if present in the selected catalog, otherwise picks the first model. Generated catalogs do not advertise reasoning levels, so sync sets the effort to `none`.

Run `resync auto` (or `resync get` followed by `resync codex`), then restart Codex and run `/model`. The generated catalog replaces the built-in picker list; it does not add to it. Set the provider's API key environment variable before launching Codex.

`resync codex default` clears the top-level model, provider, picker catalog, and reasoning effort overrides so Codex falls back to its defaults. It preserves MCP servers, custom provider definitions, profiles, and generated catalog files. Restart Codex to apply the reset. A later sync can activate a custom catalog again.

Compatible stdio and Streamable HTTP MCP servers sync. New entries start disabled; incompatible transports and unsupported environment substitutions are skipped. MCP literal `env` and `headers` values can contain secrets; prefer environment references where supported.

### Crush: providers and MCP

`resync crush` writes `~/.config/crush/crush.json` (on Windows, `%USERPROFILE%\.config\crush\crush.json`). Use `--crush-config` to target another file, `--models` and `--mcp` for custom catalogs. Normal sync keeps unrelated providers, MCP servers, and other settings, but replaces matching provider/server entries. `--init` replaces the entire `providers` and `mcp` objects while preserving other top-level settings, including `lsp`; an empty compatible MCP catalog leaves existing `mcp` untouched in either mode. resync does not generate LSP entries.

Crush requires positive context and output token limits: models lacking either are skipped, and sync fails without writing when no compatible models remain. Anthropic Messages provider URLs ending in `/v1` are written without that suffix; other provider URLs are unchanged. Shared catalogs do not store model pricing: new models start at `0`, merge preserves existing Crush prices for matching models, and `--init` resets them. **Set real prices in Crush** if you use cost tracking. API key strings and MCP environment references carry over; keep secrets in environment variables. Compatible stdio, HTTP, and explicitly typed SSE MCP servers sync; new servers start disabled, while extension-only entries are skipped. Source-specific MCP `cwd` is not carried over. Crush also reads project configs and `crushrc`, which can override values in global `crush.json`.

### Claude Code: choose each model slot

Run `resync claude` in a terminal. When more than one eligible Anthropic-compatible provider exists, choose a provider, then select models independently for **Default, Opus, Fable, Sonnet, and Haiku**. Reuse a model across slots if you like. Select at least one slot; enter `0` or press Enter to retain an existing setting in merge mode, or to clear its settings-level override with `--init`. Non-interactive callers can supply answers through stdin; missing input cancels without writing files.

All slots share **one** `ANTHROPIC_BASE_URL` and credential. Models on different provider endpoints need a routing gateway. Model and endpoint settings go to `~/.claude/settings.json`; configure Claude Code credentials separately. An existing `env.ANTHROPIC_MODEL` takes precedence over `settings.model` in merge mode. Use `--init` to clear settings-level overrides; environment variables set outside settings can still override slots.

Synced MCP servers go only into the current project's local scope (`~/.claude.json` under `projects[<path>].mcpServers` and `disabledMcpServers`). They appear in `/mcp` but do not connect until enabled. Sync removes same-name user-scope entries so they cannot remain active globally. Project scope defaults to the current Git root, or the working directory outside Git. Override it with `--claude-project`; use `--mcp`, `--claude-settings`, and `--claude-mcp` for other paths. Normal sync preserves unrelated MCP entries; `--init` replaces MCP in the user and selected-project scopes, but preserves other projects and project preferences.

Remote MCP URLs can use Claude Code environment references such as `${MCP_BASE_URL:-https://example.com}/mcp`. An empty or incompatible MCP catalog leaves Claude Code MCP config unchanged and prints a warning. After syncing, run `claude mcp list` or inspect `/mcp`; restart Claude Code if it was already open.

## Know the limits

- **Provider support:** OpenCode import supports compatible OpenAI Chat, OpenAI Responses, and Anthropic providers. Built-in or unsupported providers are skipped. Provider-specific options, aliases, OAuth, and detailed reasoning options do not carry over.
- **Destination support:** Zed requires a positive context limit. Crush requires positive context and output limits and has no pricing data in the shared catalog. Destinations that cannot represent disabled MCP servers skip them rather than enabling them. Extension-only MCP servers are skipped where the destination cannot represent them. Claude Code accepts Anthropic Messages-compatible providers, not OpenAI-only endpoints, and syncs selected slots rather than a provider list. Antigravity CLI accepts MCP only.
- **Credentials:** Zed API keys belong in its keychain or environment, never its `settings.json`. Configure Claude Code's `ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN`, or authentication helper separately. Pi, OpenCode, and Crush need working credentials or environment variables. Shared MCP `env` and `headers` may contain secrets: review catalogs before sharing. New files use mode `0600`; Windows ACLs and existing permissions may differ.
- **Existing files:** Matching entries can change in merge mode; `--init` can discard settings as listed above. Rewriting JSONC removes comments. Check destination files after syncing.
- **MCP compatibility:** Pi and Antigravity CLI support compatible stdio or remote servers. Other destinations also skip entries they cannot represent. Remote OAuth servers may need sign-in again.

## Update

```sh
resync update                 # Windows: verify and install latest MSI
resync update --package deb   # Linux: download and verify deb (or use rpm)
```

`resync update` checks packages against the release's `SHA256SUMS.txt`. On Windows, it runs the MSI installer and waits; administrator approval may be required. On macOS and Linux, it prints a manual install command. Checksums detect corruption, not a compromised publisher. Installing an MSI does not replace a separate `resync.exe` in your current directory; verify the installed CLI in a new terminal.

## Like resync?

If it saved you setup time, [star the repo](https://github.com/wid4t/resync) so others can find it.

[MIT License](LICENSE). Third-party dependencies retain their own licenses.
