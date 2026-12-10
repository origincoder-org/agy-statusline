# agy-statusline (Go)

**面向 Antigravity CLI（`agy`）的零依赖 Go 状态栏**

[English](README.md) | [简体中文](README.zh-CN.md) · [文档与排障主页](https://origincoder-org.github.io/agy-statusline/)

[![Release](https://img.shields.io/github/v/release/origincoder-org/agy-statusline?display_name=tag)](https://github.com/origincoder-org/agy-statusline/releases)
[![CI](https://img.shields.io/github/actions/workflow/status/origincoder-org/agy-statusline/ci.yml?branch=main&label=CI)](https://github.com/origincoder-org/agy-statusline/actions/workflows/ci.yml)
[![Go Version](https://img.shields.io/github/go-mod/go-version/origincoder-org/agy-statusline)](go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Docs](https://img.shields.io/badge/Docs-GitHub%20Pages-0ea5e9)](https://origincoder-org.github.io/agy-statusline/)

> **`agy-statusline` (Go)**（`origincoder-org/agy-statusline`）是面向 Antigravity CLI（`agy`）的开源零依赖 Go 状态栏，用于替代 Node.js 与 Bash/`jq` 插件，彻底解决高负载下 `signal: killed` 超时及连续 30 次失败自动禁用问题。实测约 15–20 ms，零依赖、零网络请求、零子进程，支持 macOS、Linux、Windows（`amd64`/`arm64`）。

![agy-statusline preview](assets/preview.png)

## 为什么需要 `agy-statusline` (Go)？

Antigravity CLI（`agy`）会在严格的单次渲染预算内频繁调用状态栏命令（即 Antigravity CLI 5-second statusline timeout）。当本机处于高 CPU 或高并发编译负载（如 `go build`、`cargo build`、Docker 构建、全量测试）时，Node.js 或 Bash/`jq` 状态栏脚本极易超时并被系统以 `SIGKILL` 强杀，连续失败后被自动关闭：

```text
statusline: command failed: signal: killed
⚠ Statusline disabled after 30 consecutive failures
```

问题根因非常明确：

- **Node.js 冷启动与模块解析开销**：每次刷新都要拉起 V8 并解析 ESM 依赖图，常态下耗时约 245–410 ms，CPU 争抢时极易击穿超时阈值。
- **后台子进程与会话钩子争抢**：派生子进程（`sh`、`jq`、`curl`、运行时封装）或每轮触发插件 Hook 会进一步放大争抢，导致状态栏与钩子接连超时。
- **`stdin` 管道阻塞风险**：若脚本无限等待 `stdin` EOF，一旦发生 `stdin pipe hang` 就会直接触发 `SIGKILL`。

`agy-statusline` (Go) 用**单个仅依赖 Go 标准库的静态二进制**取代整套运行时：在 150 ms 硬超时保护下读取 `agy` 原生传入 `stdin` 的 JSON，与轻量原子缓存合并，直接向 `stdout` 输出 3 行真彩色 ANSI 状态栏 —— **零网络请求、零子进程、零后台 Hook**。

## 性能对比

在 macOS 环境下与典型 Node.js 状态栏插件（`antigravity-cli-statusline`）的实测对比：

| 指标 | `agy-statusline` (Go) | Node.js 状态栏插件 |
| :--- | :---: | :---: |
| 高负载端到端耗时 | **~15–20 ms** | ~245–410 ms（易触发 `signal: killed`） |
| 派生子进程数 | **0** | 1+（shell / 运行时 / RPC） |
| 运行时依赖 | **0**（纯 Go 标准库） | Node.js + `node_modules` / ESM 依赖图 |
| 二进制 / 安装体积 | **~2.7 MB** 单文件 | 运行时 + 插件目录 |
| 后台会话 Hook | **0** | 每会话 / 每轮次 Hook |

## 核心特性

- **1:1 三行真彩色 ANSI 渲染**：清晰展示账号邮箱、订阅等级、5 小时配额进度条与重置倒计时、7 天配额进度条与重置倒计时。
- **5 小时与 7 天双窗口配额**：兼容 `snake_case` 与 `camelCase` 字段（`remaining_fraction` / `remainingFraction`、`reset_time` / `resetTime`、`reset_in_seconds` / `resetInSeconds`、`window`），准确区分显式 `0%` 与缺省字段。
- **模型到配额池自动路由**：自动将 Gemini / Google / Orchestrator（含 Neon、Hydrogen、Argon、Carbon 等代号）路由到 `gemini` 池，将 Claude / GPT / ChatGPT / OpenAI / Anthropic 路由到 `3p` 池，且显式品牌关键词优先级高于编排器标签（例如 `Orchestrator (Claude ...)` 会准确路由到 `3p`）。
- **四档配额色条**：
  - `>= 75%` — 蓝色（`#57caff`）
  - `>= 50%` — 绿色（`#5cdb6d`）
  - `>= 25%` — 黄色（`#ffd427`）
  - `< 25%` — 粉红色（`#ff7daf`）
- **60 秒过期宽限重置**：到达重置时间后的 60 秒内保留原百分比并显示 `now`，超过 60 秒后自动平滑重置为 `100%` 与 `N/A`。
- **150 ms stdin 超时与严格 Fail-Open**：面对 TTY 或 `stdin pipe hang` 绝不卡死，兼容 UTF-8 BOM 及损坏/残缺 JSON，内置 panic 兜底恢复，任何情况下都保证以退出码 `0` 输出 3 行干净状态且零 `stderr`。
- **变更时原子写盘缓存**：通过临时文件 + 原子重命名（含 Windows 多窗口文件锁短退避重试）写入 `~/.gemini/tmp/agy_statusline_cache.json`，数据无变化不写盘；支持跨窗口重置跳变识别与同窗口防抖平滑。
- **无感迁移与日志邮箱回退**：首次运行自动从旧版 `antigravity-cli-statusline` 缓存（`~/.gemini/tmp/real_quota_cache.json`、`~/.gemini/tmp/account_meta_cache.json`）初始化数据；若 `stdin` 未携带邮箱，则自动从 `~/.gemini/antigravity-cli/cli.log` 或 `log/cli-*.log` 回退读取。

## 安装

### 方式一：一行命令快速安装（推荐，无需安装 Go）

官方 Release 提供 **6 个平台**的预编译静态二进制（macOS `arm64`/`amd64`、Linux `amd64`/`arm64`、Windows `amd64`/`arm64`）。安装脚本会自动对照 `checksums.txt` 校验 SHA256，并在备份旧配置（`settings.json.bak`）后自动写入 `~/.gemini/antigravity-cli/settings.json`。

**macOS / Linux：**

```bash
curl -fsSL https://raw.githubusercontent.com/origincoder-org/agy-statusline/main/install.sh | sh
```

**Windows（PowerShell 5.1 / PowerShell 7）：**

```powershell
irm https://raw.githubusercontent.com/origincoder-org/agy-statusline/main/install.ps1 | iex
```

> **Windows 路径空格安全**：`install.ps1` 会将 `%USERPROFILE%\.local\bin` 加入用户级 `PATH`；当 Windows 用户名包含空格时，`agy-statusline install` 会自动写入不带引号的 `agy-statusline.exe`，规避 `cmd /c` 对双引号转义导致的执行失败。

可选环境变量覆盖：
- `AGY_STATUSLINE_VERSION` — 指定版本号（默认 `latest`，例如 `v0.1.0`）
- `AGY_STATUSLINE_INSTALL_DIR` — 自定义安装目录（默认 `~/.local/bin` 或 `%USERPROFILE%\.local\bin`）

### 方式二：`go install`（需要 Go 1.22+）

```bash
go install github.com/origincoder-org/agy-statusline@latest
agy-statusline install
```

### 方式三：源码编译（需要 Go 1.22+）

```bash
git clone https://github.com/origincoder-org/agy-statusline.git
cd agy-statusline
mkdir -p ~/.local/bin
go build -trimpath -ldflags="-s -w -X main.version=v0.1.0" -o ~/.local/bin/agy-statusline .
~/.local/bin/agy-statusline install
```

## CLI 子命令与配置

`agy-statusline` 内置配置管理子命令，无需手改 JSON：

```bash
agy-statusline install      # 自动配置 ~/.gemini/antigravity-cli/settings.json 中的 statusLine
agy-statusline uninstall    # 仅移除 statusLine，保留其余全部配置与历史缓存
agy-statusline --version    # 查看二进制版本（-v）
agy-statusline --help       # 查看使用说明（-h）
```

执行 `agy-statusline install` 会完整保留 `settings.json` 中其他顶层字段（`model`、`permissions`、`trustedWorkspaces`、`ui` 等）及已有 `statusLine` 附加属性（如 `padding`、`stack_with_default`），修改前自动备份为 `settings.json.bak`，并写入：

```json
{
  "statusLine": {
    "type": "command",
    "command": "$HOME/.local/bin/agy-statusline",
    "enabled": true
  }
}
```

> **手工配置**：如需手工编辑 `~/.gemini/antigravity-cli/settings.json`，可将 `"command"` 设为 `"agy-statusline"`（已在 `PATH` 中时）或展开后的二进制绝对路径。

### 可选：关闭旧版 Node.js 状态栏插件钩子

如果此前安装过 Node.js 版 `antigravity-cli-statusline` 插件，`agy-statusline install` 会自动检测并给出提示；建议禁用该插件，避免其会话 Hook 在后台争抢 CPU 或触发超时：

```bash
agy plugin disable antigravity-cli-statusline
```

### 卸载与回滚

如需随时移除或切回旧插件：

1. 运行 `agy-statusline uninstall`，仅删除 `~/.gemini/antigravity-cli/settings.json` 中的 `"statusLine"` 字段。
2. 如需恢复旧插件，可执行 `agy plugin enable antigravity-cli-statusline`。
3. 原有的 `real_quota_cache.json` 和 `account_meta_cache.json` 缓存文件绝不会被修改或删除。

## 工作原理

```text
agy stdin JSON（<= 150ms 读取超时）
        │
        ▼
  容错解析与字段归一化（兼容 UTF-8 BOM 与残缺 JSON）
        │
        ▼
  与 ~/.gemini/tmp/agy_statusline_cache.json 合并
  （首次自动迁移旧缓存；仅在变更时原子写盘）
        │
        ▼
  解析当前模型 -> 匹配配额池（5-hr 与 7-day）
        │
        ▼
  向 stdout 输出 3 行真彩色 ANSI（退出码 0，零 stderr）
```

全程无网络调用、无子进程派生、无任何第三方依赖。

## 排障与常见问题（FAQ）

### 为什么会出现 `statusline: command failed: signal: killed`？

Antigravity CLI 对状态栏命令施加了严格的单次执行超时限制（Antigravity CLI 5-second statusline timeout），超时后直接以 `SIGKILL` 强杀进程。常见原因有两个：① 高并发编译/跑测试时，Node.js 或 Bash/`jq` 状态栏拉起运行时与子进程耗时飙升；② 脚本在等待未关闭管道 EOF 时出现 `stdin pipe hang`。`agy-statusline` (Go) 采用单个 ~2.7 MB 原生二进制（实测约 15–20 ms），内置 150 ms `stdin` 读取硬超时与严格 fail-open（永远退出码 `0`），从根源消除 `SIGKILL`。

### 出现 `⚠ Statusline disabled after 30 consecutive failures` 后怎么恢复？

当状态栏连续失败 30 次时，`agy` 会在当前会话中自动禁用状态栏。按以下三步即可恢复：

1. 运行上方任意安装方式安装 `agy-statusline`（自动将 `~/.gemini/antigravity-cli/settings.json` 中的 `statusLine.enabled` 置为 `true`）。
2. 如之前装过 Node.js 插件，关闭其后台钩子：
   ```bash
   agy plugin disable antigravity-cli-statusline
   ```
3. 在当前 `agy` 会话中执行重新启用命令：
   ```text
   /statusline enable
   ```
   （也可依次执行 `/statusline disable` 和 `/statusline enable`，或重启 `agy`。）

### `agy-statusline` (Go) 与 Node.js 或 Bash/`jq` 状态栏有什么本质差异？

`origincoder-org/agy-statusline` 是纯 Go 标准库编译的独立单文件二进制，而非 Node.js 插件或 Shell/`jq` 脚本。相比 Node.js 状态栏（如 `antigravity-cli-statusline`），它在高负载下将端到端耗时从 ~245–410 ms 降至 ~15–20 ms，零子进程派生、零外部工具依赖（无需 `node`、`jq`、`curl`）、零后台会话 Hook，并内置跨平台 `install`/`uninstall` 配置管理。

### 会发起网络请求或上报隐私数据吗？

不会。`agy-statusline` **零网络请求、零 Socket 连接、零遥测上报**。所有配额与账号数据全部来自 `agy` 本地 `stdin` 传入的 JSON、本地缓存文件 `~/.gemini/tmp/agy_statusline_cache.json`，以及（仅当 `stdin` 缺失邮箱时）本地只读扫描 `~/.gemini/antigravity-cli/cli.log` 或 `log/cli-*.log`。

### 从旧版 `antigravity-cli-statusline` 切换会自动迁移缓存吗？

会。首次运行时程序会自动只读读取 `~/.gemini/tmp/real_quota_cache.json` 与 `~/.gemini/tmp/account_meta_cache.json` 来初始化 `~/.gemini/tmp/agy_statusline_cache.json`，且绝不修改或删除旧缓存文件，随时可通过 `agy-statusline uninstall` 无损回滚。

### 支持自定义安装目录和带空格的 Windows 用户名吗？

支持。两个安装脚本均支持 `AGY_STATUSLINE_INSTALL_DIR` 与 `AGY_STATUSLINE_VERSION` 环境变量。在 Windows 上，`install.ps1` 会将安装目录自动加入用户级 `PATH`；若检测到用户路径含空格，`agy-statusline install` 会自动写入裸文件名 `agy-statusline.exe`（不带双引号），彻底规避 `cmd /c` 转义双引号引发的报错；macOS/Linux 含空格路径则自动使用 POSIX 单引号转义。

## 测试与开发

运行带竞态检测的完整单元测试：

```bash
go test -v -race ./...
```

使用示例 JSON 进行本地冒烟测试：

```bash
printf '{"model":{"display_name":"Gemini 4 Neon (XHigh)"},"email":"dev@example.com","plan_tier":"Google AI Ultra","quota":{"gemini-5h":{"remaining_fraction":0.86,"reset_in_seconds":15180},"gemini-weekly":{"remaining_fraction":0.85,"reset_in_seconds":583200}}}' | agy-statusline
```

## 交流群

扫码加入交流群，获取使用支持、问题反馈与版本动态：

<table>
  <tr>
    <td align="center">
      <img src="assets/qq-group.png" alt="QQ 交流群二维码" width="200" /><br />
      <strong>QQ 交流群</strong>
    </td>
    <td align="center">
      <img src="assets/wechat-group.png" alt="微信交流群二维码" width="200" /><br />
      <strong>微信交流群</strong>
    </td>
  </tr>
</table>

## 相关资源与致谢

- **独立文档与排障主页**：[origincoder-org.github.io/agy-statusline](https://origincoder-org.github.io/agy-statusline/)
- **开源维护方**：由 [OriginCoder](https://origincoder.com) 开源维护
- **接入教程**：[OriginCoder AGY CLI 部署与接入教程](https://origincoder.com/guides/antigravity-agy-setup)

## 许可证

[MIT](LICENSE)
