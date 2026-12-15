# resync

**Set up your AI models and MCP servers once. Bring them to the tools you use.**

resync is a Go CLI that imports compatible OpenCode configuration into shared catalogs, then syncs it to **Pi, OpenCode, Zed, and Antigravity CLI**. No more copying the same server settings by hand.

> Antigravity CLI receives **MCP servers only**, not OpenAI/Anthropic models. Some provider options cannot be transferred; see [Before you sync](#before-you-sync).

## Get started

1. **[Download the latest release](https://github.com/wid4t/resync/releases/latest)** for your platform:
   - Windows x86-64: `.msi`
   - macOS Intel / Apple Silicon: universal `.pkg`
   - Linux x86-64 / ARM64: `.deb` or `.rpm`
2. Install the package. On Windows, open a **new terminal** afterward so `resync` is on your `PATH`.
3. Import your OpenCode setup and sync it:

```sh
resync from opencode
resync to --all
```

`from opencode` reads your OpenCode config into `~/.config/resync/models.json` and `mcp.json` (on Windows, under `%USERPROFILE%\.config\resync\`). `to --all` merges those catalogs into Pi, OpenCode, Zed, and Antigravity CLI. It attempts every destination and reports failures by name; earlier destinations may already be updated if a later one fails. Neither command needs manual path flags for default installations.

Want just one destination? Use `resync to pi`, `resync to opencode`, `resync to zed`, or `resync to agy`. Run `resync --help` for all commands and path overrides.

### Choose merge or reset

| Command                  | Effect                                                                                              |
| ------------------------ | --------------------------------------------------------------------------------------------------- |
| `resync to --all`        | Merge compatible entries into all destinations; keep unrelated settings. **Recommended first run.** |
| `resync to zed`          | Merge into Zed only (replace `zed` with `pi`, `opencode`, or `agy`).                                |
| `resync to --all --init` | Apply each destination's reset behavior. **Review destination files first.**                        |
| `resync auto`            | Import OpenCode, then run `to --all --init`. **Not a safe merge shortcut.**                         |

`--init` affects destinations differently: Pi replaces its entire models file; OpenCode replaces providers only; Zed replaces its two compatible model families; Antigravity CLI replaces its **entire MCP config**. Pi, OpenCode, and Zed still merge MCP entries. If import fails during `auto`, no destination sync starts.

## What syncs?

```text
OpenCode opencode.json/jsonc
         │  resync from opencode
         ▼
~/.config/resync/models.json + mcp.json
         │  resync to --all
         ├── Pi: models + MCP
         ├── OpenCode: models + MCP
         ├── Zed: compatible models + MCP
         └── Antigravity CLI: MCP only
```

The shared catalogs are tool-independent JSON files. You can edit them manually or add providers from other sources. To use custom files, run `resync from opencode --help` or `resync to <destination> --help` for path flags.

## Before you sync

- **Credentials stay yours.** Zed API keys belong in its keychain; resync never writes shared API keys to Zed settings. Pi and OpenCode need working credentials or environment variables. Shared MCP `env` and `headers` can contain secrets: review catalogs before sharing. Files are created with mode `0600`, but Windows ACLs and existing file permissions may differ.
- **Not every setting translates.** OpenCode import supports compatible OpenAI Chat, OpenAI Responses, and Anthropic providers; built-in/unsupported providers are skipped. Provider-specific options, aliases, OAuth, and detailed reasoning options are not preserved. Zed requires a positive context limit; disabled and extension-only MCP servers are skipped rather than activated.
- **Existing configuration matters.** Normal sync merges, but matching names can be updated. `--init` can discard settings as described above. Rewriting JSONC removes comments. Check the destination after syncing, especially when moving between tools.
- **MCP compatibility varies.** Pi and Antigravity CLI support compatible stdio or remote servers; OpenCode and Zed also skip entries they cannot represent. Remote OAuth servers may require sign-in again.

## Update or build

```sh
resync update                 # Windows: download, verify, and install latest MSI
resync update --package deb   # Linux: download and verify deb (or choose rpm)
```

`resync update` verifies the downloaded package against the release's `SHA256SUMS.txt`. On Windows, it then runs the MSI installer and waits for it to finish; administrator approval may be required. On macOS and Linux, it prints a manual install command. Packages are available on [GitHub Releases](https://github.com/wid4t/resync/releases). Windows MSI and macOS PKG are currently unsigned, so your OS may warn or block installation. Checksums detect corruption, not a compromised publisher. If you run a separate `resync.exe` from your current directory, installing the MSI does not replace that copy; verify the installed CLI from a new terminal.

Build from source with Go 1.23:

```sh
go build -o resync .
./resync --version
```

## Like resync?

If it saved you setup time, **[star the repo](https://github.com/wid4t/resync)**. It helps other developers discover it.

[MIT License](LICENSE). Third-party dependencies retain their own licenses.
