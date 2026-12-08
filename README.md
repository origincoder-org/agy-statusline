# agy-statusline

[English](README.md) | [简体中文](README.zh-CN.md)

Maintained by [OriginCoder](https://origincoder.com) · [AGY CLI Setup Guide](https://origincoder.com/guides/antigravity-agy-setup?lang=en)

Ultra-lightweight, zero-dependency Go statusline for Antigravity CLI (`agy`) — ~15ms execution, immune to high-load `signal: killed` timeouts.

![agy-statusline preview](assets/preview.png)

## Why `agy-statusline`?

Statusline commands in Antigravity CLI (`agy`) are invoked repeatedly on a tight execution budget. Node.js-based statusline plugins frequently get terminated with `SIGKILL` (`signal: killed`) whenever your machine is under heavy CPU or compile load (`go build`, `cargo build`, Docker builds, test suites):

- **Node.js cold-start overhead**: Booting V8 + resolving an ESM module graph on every render easily crosses 250–400ms under contention.
- **Background spawns & session hooks**: Spawning child processes, polling RPC endpoints, or running per-invocation plugin hooks compounds CPU contention and triggers hook/statusline timeouts.

`agy-statusline` replaces that entire stack with a **single static Go binary** using only the Go standard library. It reads `agy`'s native JSON payload from `stdin`, merges it with a tiny local cache, and writes 3 lines of true-color ANSI output directly to `stdout` — with **zero network calls, zero subprocesses, and zero background hooks**.

## Benchmark Comparison

Measured on macOS comparing `agy-statusline` against a typical Node.js statusline plugin (`antigravity-cli-statusline`):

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
- **150ms stdin timeout & strict fail-open**: Never hangs on TTY or stalled pipes, tolerates UTF-8 BOM and corrupt/partial JSON, recovers from unexpected panics, and always exits `0` with 3 clean lines and zero `stderr`.
- **Write-only-on-change atomic cache**: Persists state to `~/.gemini/tmp/agy_statusline_cache.json` via temporary file + atomic rename only when values actually change, with cross-window jump detection and same-window anti-jitter smoothing.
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

## License

[MIT](LICENSE)
