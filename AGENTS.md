# Project guidance

## Scope and layout

- This is a Go 1.23 CLI using Cobra. Keep command wiring and default paths in `main.go`.
- `from/opencode` imports supported OpenCode providers and MCP servers into the tool-independent `models.json` and `mcp.json` catalogs.
- `shared` defines catalog formats and JSON/JSONC file helpers. Keep source-specific fields out of the shared model schema unless all destinations need them.
- `mapper/to/<destination>` translates catalog entries; `to/<destination>` reads, merges, and writes destination files.
- The former `from zed` command was removed. Do not reintroduce it when changing `resync zed`.

## Sync behavior

- Destination commands merge by default. Change or remove unrelated destination settings only when the requested `--init` behavior explicitly requires it.
- `resync --all` attempts Pi, OpenCode, Zed, Antigravity CLI, Crush, Codex, and GitHub Copilot CLI in merge mode by default; report destination-specific failures and continue with later destinations.
- Keep provider and MCP source ownership when importing. OpenCode may replace a same-name legacy Zed-sourced MCP entry; reject collisions with other sources.
- Zed API keys belong in the keychain or environment, not `settings.json`. Do not copy shared API keys into Zed output.
- When emitting Zed `capabilities`, include every required field for that provider family. Skip disabled MCP servers if the destination cannot represent their disabled state; never activate them silently.
- Treat shared catalogs and destination files as user data. Avoid overwriting live configuration while validating; use temporary paths in tests.

## Changes and validation

- Add focused regression coverage for changed import, mapper, merge, and `--init` behavior.
- Format changed Go files with `gofmt` and inspect diagnostics. Follow the user's global instructions on running tests, linters, and builds.
- Keep `README.md` examples, sync flow, and limitations aligned with CLI behavior.
- `resync.exe` is an existing binary; code edits do not update it automatically. Do not rebuild or replace it without permission.
