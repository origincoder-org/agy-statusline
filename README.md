# agy-statusline (Go)

**Zero-Dependency Go Statusline for Antigravity CLI (`agy`)**

[English](README.md) | [简体中文](README.zh-CN.md) · [Documentation & Troubleshooting](https://origincoder-org.github.io/agy-statusline/)

[![Release](https://img.shields.io/github/v/release/origincoder-org/agy-statusline?display_name=tag)](https://github.com/origincoder-org/agy-statusline/releases)
[![CI](https://img.shields.io/github/actions/workflow/status/origincoder-org/agy-statusline/ci.yml?branch=main&label=CI)](https://github.com/origincoder-org/agy-statusline/actions/workflows/ci.yml)
[![Go Version](https://img.shields.io/github/go-mod/go-version/origincoder-org/agy-statusline)](go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Docs](https://img.shields.io/badge/Docs-GitHub%20Pages-0ea5e9)](https://origincoder-org.github.io/agy-statusline/)

> **`agy-statusline` (Go)** (`origincoder-org/agy-statusline`) is an open-source, zero-dependency Go statusline for Google Antigravity CLI (`agy`) that replaces Node.js and Bash/`jq` plugins to eliminate `statusline: command failed: signal: killed` and 30-failure auto-disable timeouts under heavy CPU load. Executing in ~15–20 ms with zero runtime dependencies, zero network calls, and zero subprocesses, it ships as prebuilt static binaries for macOS, Linux, and Windows (`amd64`/`arm64`).

![agy-statusline preview](assets/preview.png)

## Why `agy-statusline` (Go)?

Antigravity CLI (`agy`) invokes your configured statusline command repeatedly under a tight per-render budget (the Antigravity CLI 5-second statusline timeout). Under heavy CPU or compile contention (`go build`, `cargo build`, Docker builds, full test suites), Node.js or shell/jq statusline scripts frequently exceed the timeout and get terminated with `SIGKILL`:

```text
statusline: command failed: signal: killed
⚠ Statusline disabled after 30 consecutive failures
```

The root causes are structural:

- **Node.js cold-start & module resolution overhead**: Booting V8 and resolving an ESM module graph on every render easily crosses 245–410 ms under normal load and spikes past the timeout under CPU starvation.
- **Background spawns, RPC polling & session hooks**: Spawning child processes (`sh`, `jq`, `curl`, runtime wrappers) or running per-turn plugin hooks compounds CPU contention and triggers cascading timeouts.
- **Unbounded `stdin` pipe hangs**: Scripts that block indefinitely waiting on `stdin` EOF can trigger a `stdin pipe hang` and end up killed by `SIGKILL`.

`agy-statusline` (Go) replaces that entire stack with a **single static Go binary** built exclusively with the Go standard library. It reads `agy`'s native JSON payload from `stdin` (capped by a strict 150 ms timeout), merges it with a tiny atomic local cache, and prints 3 lines of true-color ANSI output directly to `stdout` — with **zero network calls, zero subprocesses, and zero background hooks**.

## Benchmark Comparison

Measured on macOS comparing `agy-statusline` (Go) against a typical Node.js statusline plugin (`antigravity-cli-statusline`):

| Metric | `agy-statusline` (Go) | Node.js statusline plugin |
| :--- | :---: | :---: |
| Wall-clock latency (under load) | **~15–20 ms** | ~245–410 ms (risks `signal: killed`) |
| Child processes spawned | **0** | 1+ (shell / runtime / RPC) |
| Runtime dependencies | **0** (Go stdlib only) | Node.js + `node_modules` / ESM graph |
| Binary / install footprint | **~2.7 MB** single binary | Runtime + plugin files |
| Background session hooks | **0** | Per-session / per-turn hooks |

## Features

- **Exact 3-line true-color ANSI layout**: Displays account email, plan tier, 5-hour quota bar + reset countdown, and 7-day quota bar + reset countdown.
- **5-hour & 7-day quota buckets**: Parses both `snake_case` and `camelCase` fields (`remaining_fraction` / `remainingFraction`, `reset_time` / `resetTime`, `reset_in_seconds` / `resetInSeconds`, `window`), distinguishing explicit `0%` from omitted fields.
- **Automatic model-to-pool routing**: Routes Gemini / Google / Orchestrator (including codenames like Neon, Hydrogen, Argon, Carbon) to the `gemini` pool and Claude / GPT / ChatGPT / OpenAI / Anthropic models to the `3p` pool, with explicit brand keywords taking precedence (e.g. `Orchestrator (Claude ...)` routes to `3p`).
- **4-tier color progress bars**:
  - `>= 75%` — Blue (`#57caff`)
  - `>= 50%` — Green (`#5cdb6d`)
  - `>= 25%` — Yellow (`#ffd427`)
  - `< 25%` — Pink/Red (`#ff7daf`)
- **60-second expiry grace period**: Shows `now` with the last known percentage for up to 60 seconds after a reset timestamp, then cleanly resets to `100%` and `N/A` once the grace window passes.
- **150 ms stdin timeout & strict fail-open**: Never hangs on TTY or stalled pipes (`stdin pipe hang`), tolerates UTF-8 BOM and corrupt/partial JSON, recovers from unexpected panics, and always exits `0` with 3 clean lines and zero `stderr`.
- **Write-only-on-change atomic cache**: Persists state to `~/.gemini/tmp/agy_statusline_cache.json` via temporary file + atomic rename (with short retry backoffs for Windows multi-window file locks) only when values actually change, with cross-window jump detection and same-window anti-jitter smoothing.
- **Seamless migration & email fallback**: Automatically seeds from existing `antigravity-cli-statusline` caches (`~/.gemini/tmp/real_quota_cache.json` and `~/.gemini/tmp/account_meta_cache.json`) on first run, and falls back to `~/.gemini/antigravity-cli/cli.log` / `log/cli-*.log` if account email is missing from `stdin`.

## Installation

### Option 1: One-Line Quick Install (Recommended — no Go required)

Prebuilt static binaries are published for **6 platforms** (macOS `arm64`/`amd64`, Linux `amd64`/`arm64`, Windows `amd64`/`arm64`). Both installers verify the release SHA256 checksum against `checksums.txt` and automatically configure `~/.gemini/antigravity-cli/settings.json` (backing up your existing config to `settings.json.bak` first).

**macOS / Linux:**

```bash
curl -fsSL https://raw.githubusercontent.com/origincoder-org/agy-statusline/main/install.sh | sh
```

**Windows (PowerShell 5.1 / PowerShell 7):**

```powershell
irm https://raw.githubusercontent.com/origincoder-org/agy-statusline/main/install.ps1 | iex
```

> **Windows safety**: `install.ps1` adds `%USERPROFILE%\.local\bin` to your User `PATH`, and `agy-statusline install` automatically falls back to bare `agy-statusline.exe` (no quotes) whenever your Windows username contains spaces, avoiding `cmd /c` quote-escaping bugs.

Optional installer environment overrides:
- `AGY_STATUSLINE_VERSION` — pin a release tag (default: `latest`, e.g. `v0.1.0`)
- `AGY_STATUSLINE_INSTALL_DIR` — custom install directory (default: `~/.local/bin` or `%USERPROFILE%\.local\bin`)

### Option 2: `go install` (requires Go 1.22+)

```bash
go install github.com/origincoder-org/agy-statusline@latest
agy-statusline install
```

### Option 3: Build from source (requires Go 1.22+)

```bash
git clone https://github.com/origincoder-org/agy-statusline.git
cd agy-statusline
mkdir -p ~/.local/bin
go build -trimpath -ldflags="-s -w -X main.version=v0.1.0" -o ~/.local/bin/agy-statusline .
~/.local/bin/agy-statusline install
```

## CLI Commands & Configuration

`agy-statusline` includes built-in management subcommands so you rarely need to edit JSON by hand:

```bash
agy-statusline install      # Configure statusLine in ~/.gemini/antigravity-cli/settings.json
agy-statusline uninstall    # Remove statusLine from settings.json (preserves all other keys & caches)
agy-statusline --version    # Print binary version (-v)
agy-statusline --help       # Print usage (-h)
```

Running `agy-statusline install` preserves all existing top-level keys (`model`, `permissions`, `trustedWorkspaces`, `ui`, etc.) and any extra `statusLine` options (`padding`, `stack_with_default`), creates `settings.json.bak` before modifying an existing file, and sets:

```json
{
  "statusLine": {
    "type": "command",
    "command": "$HOME/.local/bin/agy-statusline",
    "enabled": true
  }
}
```

> **Manual configuration**: If you prefer editing `~/.gemini/antigravity-cli/settings.json` directly, set `"command"` to `"agy-statusline"` (when on `PATH`) or the absolute binary path (expand `$HOME` if your platform invokes `command` without shell expansion).

### Optional: Disable Node.js statusline plugin hooks

If you previously installed the Node.js `antigravity-cli-statusline` plugin, `agy-statusline install` will detect it and remind you to disable it so its session hooks stop competing for CPU or timing out in the background:

```bash
agy plugin disable antigravity-cli-statusline
```

### Rollback / Uninstall

To remove `agy-statusline` cleanly at any time:

1. Run `agy-statusline uninstall` to remove only the `"statusLine"` block from `~/.gemini/antigravity-cli/settings.json`.
2. Re-enable the previous plugin if desired (`agy plugin enable antigravity-cli-statusline`).
3. Legacy cache files (`real_quota_cache.json` and `account_meta_cache.json`) are never modified or deleted.

## How It Works

```text
agy stdin JSON (<= 150ms)
        │
        ▼
  Parse & normalize fields (UTF-8 BOM / partial JSON tolerant)
        │
        ▼
  Merge with ~/.gemini/tmp/agy_statusline_cache.json
  (auto-seed from legacy caches on first run; atomic write only on diff)
        │
        ▼
  Resolve active model -> quota pool (5-hr & 7-day)
        │
        ▼
  Render 3-line true-color ANSI to stdout (exit 0, 0 stderr)
```

No sockets, no HTTP requests, no child processes, and no external dependencies.

## Troubleshooting & FAQ

### Why do I see `statusline: command failed: signal: killed`?

Antigravity CLI enforces a strict per-render budget (the Antigravity CLI 5-second statusline timeout) and terminates sluggish or hung commands with `SIGKILL` (`signal: killed`). This typically happens for two reasons: (1) a Node.js or Bash/`jq` statusline takes too long to boot or spawn subshells during heavy local builds/tests, or (2) a script hits a `stdin pipe hang` waiting indefinitely for EOF. `agy-statusline` (Go) eliminates both by running as a native ~2.7 MB binary (~15–20 ms) with a hard 150 ms `stdin` read timeout, zero subprocesses, and fail-open `exit 0` behavior.

### How do I recover after `⚠ Statusline disabled after 30 consecutive failures`?

Once `agy` counts 30 consecutive statusline failures, it automatically disables the statusline for the active session. Recover in three steps:

1. Install and register the Go binary via one of the installation commands above (which sets `"enabled": true` in `~/.gemini/antigravity-cli/settings.json`).
2. If you previously used the Node.js plugin, disable its background hooks:
   ```bash
   agy plugin disable antigravity-cli-statusline
   ```
3. Inside your running `agy` session, re-enable the statusline with:
   ```text
   /statusline enable
   ```
   (Or run `/statusline disable` followed by `/statusline enable`, or restart `agy`.)

### How does `agy-statusline` (Go) differ from Node.js or Bash/`jq` statuslines?

`origincoder-org/agy-statusline` is a standalone Go standard-library binary rather than a Node.js plugin or shell/`jq` script. Compared to Node.js statuslines (such as `antigravity-cli-statusline`), it cuts wall-clock latency under load from ~245–410 ms down to ~15–20 ms, spawns 0 child processes, requires 0 external tools (`node`, `jq`, `curl`), registers 0 background session hooks, and handles cross-platform setup (`install`/`uninstall`) directly inside the binary.

### Does `agy-statusline` make any network requests or collect telemetry?

No. `agy-statusline` makes **zero network requests**, opens zero sockets, and collects zero telemetry. Every byte of quota and account data comes directly from `agy`'s `stdin` JSON payload, the local cache file `~/.gemini/tmp/agy_statusline_cache.json`, or (only when email is absent from `stdin`) a local read-only fallback scan of `~/.gemini/antigravity-cli/cli.log` / `log/cli-*.log`.

### Will my existing `antigravity-cli-statusline` cache migrate automatically?

Yes. On its first run, `agy-statusline` automatically seeds `~/.gemini/tmp/agy_statusline_cache.json` from `~/.gemini/tmp/real_quota_cache.json` and `~/.gemini/tmp/account_meta_cache.json` if present. Legacy cache files are opened read-only and never modified or deleted, so you can roll back cleanly at any time.

### Are custom install paths and Windows usernames with spaces supported?

Yes. Both installers honor `AGY_STATUSLINE_INSTALL_DIR` and `AGY_STATUSLINE_VERSION`. On Windows, `install.ps1` adds the install directory to your User `PATH`, and `agy-statusline install` automatically writes bare `agy-statusline.exe` (without quotes) whenever your Windows profile path contains spaces to avoid `cmd /c` quote-escaping failures. On macOS/Linux, paths with spaces are safely POSIX single-quoted.

## Testing & Development

Run the full test suite with the Go race detector enabled:

```bash
go test -v -race ./...
```

Smoke-test locally with sample JSON input:

```bash
printf '{"model":{"display_name":"Gemini 4 Neon (XHigh)"},"email":"dev@example.com","plan_tier":"Google AI Ultra","quota":{"gemini-5h":{"remaining_fraction":0.86,"reset_in_seconds":15180},"gemini-weekly":{"remaining_fraction":0.85,"reset_in_seconds":583200}}}' | agy-statusline
```

## Community

Scan to join the community groups for support, feedback, and updates:

<table>
  <tr>
    <td align="center">
      <img src="assets/qq-group.png" alt="QQ Group QR Code" width="200" /><br />
      <strong>QQ Group</strong>
    </td>
    <td align="center">
      <img src="assets/wechat-group.png" alt="WeChat Group QR Code" width="200" /><br />
      <strong>WeChat Group</strong>
    </td>
  </tr>
</table>

## Related Resources & Credits

- **Documentation & Troubleshooting Page**: [origincoder-org.github.io/agy-statusline](https://origincoder-org.github.io/agy-statusline/)
- **Maintainer**: Maintained by [OriginCoder](https://origincoder.com)
- **Setup Guide**: [OriginCoder AGY CLI Setup Guide](https://origincoder.com/guides/antigravity-agy-setup?lang=en)

## License

[MIT](LICENSE)
