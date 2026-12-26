# resync

Configure your AI model providers and MCP servers in OpenCode, then use `resync` to share that setup with your other coding tools. Resync keeps two shared JSON catalogs and translates them into each tool's config format.

This README describes the current source. Release `v0.1.8` does not include OMP or Copilot CLI sync, or Codex in `resync --all`. To use those features, [build from source](#build-from-source).

## Configuration sync flow

```mermaid
flowchart LR
    source["OpenCode config (opencode.json or opencode.jsonc)"]
    shared["Shared catalogs: models.json and mcp.json"]
    batch["`Batch sync: **resync --all** or **resync auto**`"]

    source -->|"`**resync get** or **resync auto**`"| shared
    shared --> batch
    shared -->|"`**resync claude**`"| claude["Claude Code (interactive)"]
    batch --> pi["Pi"]
    batch --> omp["OMP"]
    batch --> opencode["OpenCode destination"]
    batch --> zed["Zed"]
    batch --> agy["Antigravity CLI (MCP only)"]
    batch --> crush["Crush"]
    batch --> codex["Codex"]
    batch --> copilot["GitHub Copilot CLI"]
```

`resync auto` imports and syncs in one step. `resync get` only imports. To sync from catalogs you already have, use `resync --all` or a standalone command.

## Supported AI coding tools

| Tool               | Standalone command | Model sync                 | MCP sync | In `auto` | In `--all` |
| ------------------ | ------------------ | -------------------------- | -------- | --------- | ---------- |
| Pi                 | `resync pi`        | Yes                        | Yes      | Yes       | Yes        |
| OMP                | `resync omp`       | Yes                        | Yes      | Yes       | Yes        |
| OpenCode           | `resync opencode`  | Yes                        | Yes      | Yes       | Yes        |
| Zed                | `resync zed`       | Yes                        | Yes      | Yes       | Yes        |
| Antigravity CLI    | `resync agy`       | No                         | Yes      | Yes       | Yes        |
| Crush              | `resync crush`     | Yes                        | Yes      | Yes       | Yes        |
| Codex              | `resync codex`     | OpenAI Responses only      | Yes      | Yes       | Yes        |
| GitHub Copilot CLI | `resync copilot`   | Custom providers (BYOK)    | Yes      | Yes       | Yes        |
| Claude Code        | `resync claude`    | Interactive slot selection | Yes      | No        | No         |

Adding `--init` changes how settings are written, not which tools run. Claude Code always runs separately because it asks you to pick models.

## Install

Download the installer for your platform from the [latest GitHub release](https://github.com/wid4t/resync/releases/latest).

| Platform                    | Package          |
| --------------------------- | ---------------- |
| Windows x86-64              | `.msi`           |
| macOS Intel / Apple Silicon | Universal `.pkg` |
| Linux x86-64 / ARM64        | `.deb` or `.rpm` |

Install the package. On Windows, open a **new terminal** afterward so `resync` is on your `PATH`.

Windows MSI and macOS PKG packages are currently unsigned; your OS may warn or block installation.

## Get started

1. Configure your providers and MCP servers in OpenCode. Resync reads `~/.config/opencode/opencode.json`, falling back to `opencode.jsonc` if the JSON file is absent. On Windows, `~` is your user profile (`%USERPROFILE%`).
2. Run `resync auto`. It imports your setup into `~/.config/resync/models.json` and `~/.config/resync/mcp.json`, then merges compatible entries into the eight batch destinations. Existing MCP servers keep their enabled or disabled status. New servers start disabled.
3. In each destination, enable only the MCP servers you want to use. If you use Claude Code, run `resync claude` separately to pick its models and sync MCP for the current project.

Use `resync auto --init` only if you want to replace supported config sections rather than merge them. **Back up your destination configs first.** The exact sections vary by tool, and MCP servers written during `--init` start disabled.

To review or edit the catalogs before syncing, run `resync get` first, then `resync --all` or a command from the table. Unlike `auto`, those sync commands disable matching MCP entries they replace. Use `resync get --help` or `resync <destination> --help` to find path overrides.

## Command examples

These are alternatives, not steps to run in order. Commands that use existing catalogs need a prior import, such as `resync get`.

| Command               | What it does                                                                                                                                                               |
| --------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `resync get`          | Imports compatible providers, models, and MCP servers from OpenCode into the shared catalogs. Does not change destination configs.                                         |
| `resync --all`        | Merges the existing catalogs into all eight batch destinations without reimporting OpenCode. New and replaced MCP servers are written disabled.                            |
| `resync --all --init` | Uses the existing catalogs to replace supported config sections across the eight batch destinations. MCP servers written by the sync start disabled.                       |
| `resync auto`         | Imports OpenCode, then merges into the eight batch destinations. Matching MCP servers keep their current status; new servers start disabled.                               |
| `resync auto --init`  | Imports OpenCode, then replaces supported config sections across the eight batch destinations. MCP servers written by the sync start disabled.                             |
| `resync pi`           | Merges compatible models and MCP servers from the existing catalogs into Pi only. Unrelated entries stay in place; new and replaced MCP servers are written disabled.      |
| `resync pi --init`    | Replaces Pi's `models.json` and the `mcpServers` list in `mcp.json`. Other MCP settings stay in place. If there are no compatible MCP servers, `mcp.json` stays unchanged. |

OMP stores providers in YAML at `~/.omp/agent/models.yml` and MCP servers in JSON at `~/.omp/agent/mcp.json`. Run `resync omp` to merge, or `resync omp --init` to replace supported entries.

Back up destination configs before running any `--init` command.

## Provider naming

Synced provider names use the `sync-` prefix, except in OpenCode, where names remain unchanged. Model IDs remain unchanged. Merge mode retains legacy unprefixed providers, and saved provider selections may need to be updated to the new IDs. For example, a catalog provider named `gateway` becomes `sync-gateway`.

## Know the limits

- **What imports from OpenCode:** Resync imports compatible providers that use OpenAI Chat Completions, OpenAI Responses, or Anthropic Messages. It skips built-in and unsupported providers. Source-specific options, model aliases, OAuth credentials, and detailed reasoning settings do not carry over.
- **Model requirements:** Zed needs a positive context limit. Crush needs positive context and output limits, and the shared catalog does not include pricing. Claude Code accepts only Anthropic Messages-compatible providers.
- **Codex model selection:** Codex accepts only OpenAI Responses providers. Resync activates a custom model list if the configured provider matches or if there is only one compatible provider. If several match the API but none is selected, set `model_provider` in Codex's `config.toml` to the destination provider ID (for example, `model_provider = "sync-openai"` for a catalog provider named `openai`) and sync again. Use `resync codex default` to restore the default model picker without changing MCP.

- **Copilot CLI model selection:** Resync writes compatible custom models to Copilot CLI's bring-your-own-key (BYOK) registry. Restart Copilot CLI after syncing, then select a model with `/model`.
- **API keys:** Configure Zed and Claude Code credentials separately. Codex uses environment references through `env_key` and does not copy literal keys. Copilot CLI uses `apiKeyCommand` for environment references, but writes literal keys to `providers.json` in plain text. Check catalogs and destination files for secrets before sharing them.
- **MCP compatibility:** Supported transports and fields vary by tool. Extension-only servers are skipped where unsupported, and remote OAuth servers may require another sign-in. Zed skips MCP URLs containing environment references; existing matching Zed entries are retained, including with `--init`.
- **Config changes and failures:** Merge can update matching entries. Rewriting JSONC or TOML can remove comments. If OpenCode import fails during `auto`, no destination sync starts. Once batch sync starts, a destination failure does not undo earlier writes or stop later destinations.

## Update

```sh
resync update                 # Windows and macOS
resync update --package deb   # Debian-based Linux; use --package rpm for RPM
```

When an update is available, `resync update` downloads the installer and checks it against the release's `SHA256SUMS.txt`. This checks file integrity; it does not verify the publisher's identity.

On Windows, resync runs the MSI installer and waits for it to finish. Windows may ask for administrator approval. On macOS and Linux, resync prints the command to install the downloaded package. If you keep a separate `resync.exe` in your working folder, the MSI does not replace it. Open a new terminal and run `resync --version` to check the installed version.

## Build from source

Install Go 1.23 or newer, then run these commands from the repository root.

On macOS or Linux:

```sh
go build -o resync .
./resync --version
```

On Windows (PowerShell):

```powershell
go build -o resync-local.exe .
.\resync-local.exe --version
```

The Windows example uses a separate filename so it does not overwrite an existing `resync.exe`.

## License

[MIT License](LICENSE). Third-party dependencies retain their own licenses.
