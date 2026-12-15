# resync

Go CLI for copying compatible AI model definitions between tools. Commands and flags use [Cobra](https://github.com/spf13/cobra).

Licensed under the [MIT License](LICENSE). Third-party dependencies retain their own licenses.

## Installers

Tagged releases (`vMAJOR.MINOR.PATCH`) build and publish installable packages on GitHub Releases:

- Windows x86-64: `.msi` installs `resync.exe` and `LICENSE` under `C:\Program Files\resync\` by default. New installers add their chosen install folder to machine `PATH` and remove that entry on uninstall. Open a new terminal after installing; terminals already open retain their old `PATH`. Older installers did not add `PATH` automatically.
- macOS Intel and Apple Silicon: universal `.pkg` installs `resync` at `/usr/local/bin/resync` and `LICENSE` at `/usr/local/share/doc/resync/LICENSE`. Ensure `/usr/local/bin` is on your shell's `PATH` if you customize it.
- Linux x86-64 and ARM64: `.deb` and `.rpm` install `resync` at `/usr/bin/resync` and `LICENSE` at `/usr/share/doc/resync/LICENSE`. Ensure `/usr/bin` is on your shell's `PATH` if you customize it.

`resync update` checks the latest stable release, downloads the matching installer to a private temporary directory, verifies it against that release's `SHA256SUMS.txt`, and prints the install command to run after resync exits. On Linux, specify `--package deb` or `--package rpm`; choose the package manager that originally installed your CLI. The command never runs an installer, elevates privileges, or replaces the executable itself. Installation may need administrator rights; if you run a locally copied binary, a system installer will not update that copy. Delete the downloaded package when finished. Published checksums detect download corruption but cannot prove the release publisher was not compromised; Windows MSI and macOS PKG are currently unsigned. Source builds default to `v0.1.1` unless overridden at build time; update this default for new releases to avoid reporting a stale version. Release builds embed their release tag and skip downloads when already current or newer.

Alternatively, download the package for your OS and architecture from the release page. On Linux, install a downloaded package with `sudo apt install ./resync_1.2.3_linux_amd64.deb` or `sudo dnf install ./resync_1.2.3_linux_amd64.rpm` (adjust filename). On macOS, open the `.pkg` or run `sudo installer -pkg resync_1.2.3_macos_universal.pkg -target /`. On Windows, open the `.msi`. Verify downloads against the release's `SHA256SUMS.txt` before installation.

To publish, push a tag such as `v1.2.3`; `.github/workflows/release.yml` builds packages and creates the GitHub release. Its description lists commit subjects since the previous reachable, lower-version release tag; the first release lists all commit subjects. Tags must have three numeric version components; MSI versions must also fit Windows Installer limits (major/minor ≤ 255; patch ≤ 65535). Packages contain only executable and license, not user catalogs or credentials. Windows MSI and macOS PKG are unsigned; Windows SmartScreen and macOS Gatekeeper may warn or block installation until packages are signed (and the macOS package notarized).

Code layout: `from/opencode` imports source settings; `shared` owns the tool-independent catalogs and JSON helpers; `mapper/to/*` translates catalog entries; `to/*` merges them into destination files. `main.go` handles CLI flags, paths, and credential warnings.

```sh
go build -o resync.exe .

./resync.exe update
resync update --package deb # Linux Debian/Ubuntu; use rpm for RPM-based systems
./resync.exe --version # also: ./resync.exe -v or ./resync.exe version
./resync.exe auto
./resync.exe from opencode
./resync.exe to --all
./resync.exe to --all --init
./resync.exe to zed --init
./resync.exe to pi
./resync.exe to pi --init
./resync.exe to opencode
./resync.exe to opencode --init
./resync.exe to agy
./resync.exe --help
```

## Sync flow

```mermaid
flowchart TD
    O["OpenCode opencode.json/jsonc"] -->|from opencode| S["Shared models.json + mcp.json"]
    S -->|to zed| Z["Zed settings.json"]
    S -->|to pi| P["Pi models.json + mcp.json"]
    S -->|to opencode| O["OpenCode opencode.json"]
    S -->|to agy MCP only| A["Antigravity CLI mcp_config.json"]
```

`auto` runs `from opencode` followed by `to --all --init` using default paths. If import fails, no destination sync starts. Init replaces Pi's models config and Antigravity CLI's entire MCP config; review those files before running `auto`. `to --all` merges the shared catalogs into Pi, OpenCode, Zed, and Antigravity CLI using each destination's default paths. `to --all --init` uses each destination's `--init` behavior: Pi replaces its models config, OpenCode replaces its providers, Zed replaces its two compatible model families, and Antigravity CLI replaces its entire MCP config. Pi, OpenCode, and Zed retain their existing MCP merge behavior; other settings remain subject to each destination's `--init` rules. Neither command imports sources. Destination-specific path overrides remain on individual commands. Every destination is attempted even if one fails; failures are returned with destination names. A failed run may leave earlier destinations updated, so inspect output before retrying.

Default files on Windows:

- Zed destination: `%APPDATA%\Zed\settings.json`
- Shared models: `%USERPROFILE%\.config\resync\models.json`
- Shared MCP servers: `%USERPROFILE%\.config\resync\mcp.json`
- Pi models: `%USERPROFILE%\.pi\agent\models.json`
- Pi MCP servers: `%USERPROFILE%\.pi\agent\mcp.json`
- OpenCode config: `%USERPROFILE%\.config\opencode\opencode.json` (uses existing `opencode.jsonc` if no `.json` exists)
- Antigravity CLI MCP: `%USERPROFILE%\.gemini\config\mcp_config.json`

Override paths for other installations or local testing:

```sh

resync from opencode --opencode-config path/to/opencode.json --models path/to/models.json --mcp path/to/mcp.json
resync to zed --init --settings path/to/settings.json --models path/to/models.json --mcp path/to/mcp.json
resync to pi --models path/to/models.json --mcp path/to/mcp.json --pi-models path/to/pi-models.json --pi-mcp path/to/pi-mcp.json
resync to opencode --models path/to/models.json --mcp path/to/mcp.json --opencode-config path/to/opencode.json
resync to agy --mcp path/to/mcp.json --agy-mcp path/to/mcp_config.json
```

The shared format is tool-independent. Import compatible OpenCode providers with `from opencode`, or edit the catalog manually:

```json
{
  "version": 1,
  "providers": [
    {
      "source": "opencode",
      "name": "my-provider",
      "api": "openai-completions",
      "baseUrl": "https://example.com/v1",
      "apiKey": "$MY_PROVIDER_API_KEY",
      "models": [
        {
          "id": "my-model",
          "name": "My Model",
          "contextWindow": 128000,
          "input": ["text"]
        }
      ]
    }
  ]
}
```

`from opencode` also copies `mcp.servers` into shared `mcp.json`. Each entry has `source`, `name`, and a `config` object with normalized server settings. Other sources can add entries with a different `source`. `to pi` converts servers with `command` (stdio) or `url` (streamable HTTP) into Pi's `mcpServers` map, replacing matching names and keeping unrelated servers. Missing or empty shared MCP catalog leaves Pi's MCP file unchanged. `--init` applies only to models; it **does not clear** Pi's MCP servers. Servers without a command or URL cannot be imported into Pi. Pi server names must contain only letters, digits, `_`, or `-`. Run `pi mcp list` to check connections after syncing; use `/reload` in an existing Pi session.

MCP server `env` and `headers` may contain literal credentials. Files are created with mode `0600`, but this does not enforce a private Windows ACL; in-place overwrites retain existing permissions. Review both files before sharing them, and prefer `${NAME}` references to secrets. Pi may require you to sign in again for remote OAuth servers.

You can add other providers to the catalog using the same fields and another `source`. `to pi` merges catalog providers into Pi's `providers` map, preserving providers with different names. Existing Pi entries with names matching catalog providers are replaced; use unique provider names to avoid replacing unrelated Pi settings. Removed catalog providers are **not** deleted from Pi automatically in normal mode. `to pi --init` replaces the entire Pi `models.json` with `$schema` and catalog providers only: existing providers, overrides, other top-level settings, and comments are discarded. The shared catalog remains unchanged. Existing Pi JSON comments and trailing commas are accepted, but rewritten output uses strict JSON and does not retain comments. On Windows, if an existing file cannot be replaced by rename, resync attempts an in-place overwrite. That fallback is not atomic; close programs holding the file if overwrite is also denied.

`from opencode` reads compatible OpenCode V2 providers (`@opencode/ai/providers/openai-compatible`, `/responses`, and `@opencode/ai/providers/anthropic-compatible`) and `mcp.servers` into the shared catalogs. Built-in and unsupported provider packages are skipped. Imported providers keep their original OpenCode IDs as names; imports replace earlier OpenCode-sourced entries and retain other providers. A name collision with a provider from another source fails rather than renaming or replacing it. Matching legacy Zed-sourced MCP servers are replaced by OpenCode entries; nonmatching legacy entries remain. MCP name collisions with other sources still fail instead of silently replacing user-owned entries. OpenCode `{env:NAME}` references become `$NAME` for model keys or `${NAME}` for MCP values. Provider-specific options, model aliases, OAuth, and detailed reasoning options cannot be represented in the shared format. Models without a positive context limit cannot be exported to Zed.

`to zed` writes shared providers to `language_models.anthropic_compatible` and `language_models.openai_compatible`, plus compatible shared MCP servers to `context_servers`. Normal mode merges compatible providers by name. `--init` replaces **only** those two model families, preserving other settings and merging MCP servers; it does not clear existing MCP entries. Zed requires positive `max_tokens`, mapped from `contextWindow`. OpenAI Responses models set `chat_completions: false`; emitted OpenAI-compatible and Anthropic-compatible `capabilities` include their complete required fields with documented defaults. Shared OpenAI reasoning maps to `reasoning_effort: "medium"`, while Anthropic reasoning needs manual budget configuration. Extension-only and disabled MCP entries are skipped with warnings; disabled entries cannot be represented safely in Zed. Existing Zed MCP entries with those names remain unchanged, even with `--init`; review them manually if you need them removed. Zed API keys live in the keychain, so resync does **not** copy shared API keys into Zed settings; configure credentials separately. Rewriting settings removes JSONC comments.

`to opencode` writes OpenCode V2 `providers` and `mcp.servers` to the global config. It maps Anthropic Messages, OpenAI Chat, and OpenAI Responses to their compatible runtime packages. Model IDs, names, input types, reasoning support, and known token limits are transferred. `$NAME` API keys become `{env:NAME}` references; set the variable in the process launching OpenCode. Shared `${NAME}` MCP environment references become OpenCode `{env:NAME}`. Existing unrelated settings and MCP servers remain; `--init` replaces **only** `providers`, leaving `mcp`, default model, plugins, and other settings intact. Normal mode merges providers by name. Unsupported MCP entries without a command or URL are skipped. Existing JSONC comments are lost when OpenCode config is rewritten. Check imported servers with `opencode mcp list` and models with `/models`.

`to agy` merges compatible shared MCP servers into Antigravity CLI's global `mcp_config.json`. Stdio uses `command`/`args`/`env`; remote `url` becomes `serverUrl`. Matching server names are updated; unrelated servers remain. `--init` **replaces the entire MCP config**, removing previously configured servers and other fields. Servers without a command or URL are skipped. The CLI cannot import shared Anthropic/OpenAI models: its `customModelsConfig` only supports Gemini Developer API models when `modelProvider` is `gemini` and `GEMINI_API_KEY` is set. No model settings or credentials are changed. Check imported servers with `agy mcp list`; OAuth servers may need sign-in. MCP environment references are copied verbatim, so verify they resolve in Antigravity CLI's environment.

Zed stores API keys in the system keychain, not `settings.json`. Shared model API keys may contain environment references such as `$MY_PROVIDER_API_KEY`; set those variables for Pi or configure credentials there separately. Without usable credentials, Pi hides custom models from `/model`; resync warns about unset references in its own process when syncing. Restart Pi after setting environment variables. `--init` resets only `models.json`, not Pi's separate credential store. Older shared catalogs may still contain Zed-sourced entries; removing `from zed` does not delete them. Pi's API choice applies to an entire provider, so keep OpenAI Chat and Responses models in separate shared providers.
