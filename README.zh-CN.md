# agy-statusline

[English](README.md) | [简体中文](README.zh-CN.md)

面向 Antigravity CLI（`agy`）的超轻量、零依赖 Go 状态栏工具 —— 约 15ms 极速完成，高负载下彻底告别 `signal: killed` 超时。

![agy-statusline preview](assets/preview.png)

## 为什么需要 `agy-statusline`？

Antigravity CLI（`agy`）会在很短的超时预算内频繁调用状态栏命令。当本机处于高 CPU 或高并发编译负载（如 `go build`、`cargo build`、Docker 构建、全量测试）时，基于 Node.js 的状态栏插件很容易被系统以 `SIGKILL`（`signal: killed`）强杀：

- **Node.js 冷启动开销**：每次刷新都要拉起 V8 并解析 ESM 模块依赖图，资源紧张时耗时很容易达到 250–410ms。
- **后台子进程与钩子竞争**：派生子进程、轮询 RPC 或触发会话级 Hook 会进一步放大争抢，导致状态栏和插件钩子接连超时。

`agy-statusline` 用**单个仅依赖 Go 标准库的静态二进制**取代整套运行时：直接读取 `agy` 原生传入 `stdin` 的 JSON 数据，与轻量本地缓存合并，并向 `stdout` 输出 3 行真彩色 ANSI 状态栏 —— **零网络请求、零子进程、零后台 Hook**。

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
- **150ms stdin 超时与严格 Fail-Open**：TTY 或管道阻塞时绝不卡死，兼容 UTF-8 BOM 及损坏/残缺 JSON，内置 panic 兜底恢复，任何情况下都保证以退出码 `0` 输出 3 行干净状态且零 `stderr`。
- **变更时原子写盘缓存**：通过临时文件 + 原子重命名写入 `~/.gemini/tmp/agy_statusline_cache.json`，数据无变化不写盘；支持跨窗口重置跳变识别与同窗口防抖平滑。
- **无感迁移与日志邮箱回退**：首次运行自动从旧版 `antigravity-cli-statusline` 缓存（`~/.gemini/tmp/real_quota_cache.json`、`~/.gemini/tmp/account_meta_cache.json`）初始化数据；若 `stdin` 未携带邮箱，则自动从 `~/.gemini/antigravity-cli/cli.log` 或 `log/cli-*.log` 回退读取。

## 安装

需要 Go 1.22 及以上版本。

### 方式一：`go install`（推荐）

```bash
go install github.com/origincoder-org/agy-statusline@latest
```

确保 `$(go env GOPATH)/bin` 已加入 `PATH`，然后验证版本：

```bash
agy-statusline --version
```

### 方式二：源码编译

```bash
git clone https://github.com/origincoder-org/agy-statusline.git
cd agy-statusline
mkdir -p ~/.local/bin
go build -trimpath -ldflags="-s -w -X main.version=v0.1.0" -o ~/.local/bin/agy-statusline .
~/.local/bin/agy-statusline --version
```

## 配置

在 `~/.gemini/antigravity-cli/settings.json` 中添加或更新 `statusLine` 配置：

```json
{
  "statusLine": {
    "type": "command",
    "command": "agy-statusline",
    "enabled": true
  }
}
```

> **路径说明**：如果二进制位于 `PATH` 之外（例如 `~/.local/bin/agy-statusline`），请将 `~/.local/bin` 加入 `PATH`，或在 `"command"` 中填写二进制路径（例如 `"$HOME/.local/bin/agy-statusline"`；若所在平台不经由 shell 展开环境变量，请替换为展开后的绝对路径）。

### 可选：关闭旧版 Node.js 状态栏插件钩子

如果此前安装过 Node.js 版 `antigravity-cli-statusline` 插件，建议将其禁用，避免其会话 Hook 继续在后台争抢 CPU 或触发超时：

```bash
agy plugin disable antigravity-cli-statusline
```

### 回滚方式

如需切回旧插件：

1. 重新启用插件（`agy plugin enable antigravity-cli-statusline`）或恢复 `~/.gemini/antigravity-cli/settings.json` 中的 `"statusLine"` 配置。
2. `agy-statusline` 不会修改或删除原有的 `real_quota_cache.json` 和 `account_meta_cache.json` 缓存文件。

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

## 测试与开发

运行带竞态检测的完整单元测试：

```bash
go test -v -race ./...
```

使用示例 JSON 进行本地冒烟测试：

```bash
printf '{"model":{"display_name":"Gemini 4 Neon (XHigh)"},"email":"dev@example.com","plan_tier":"Google AI Ultra","quota":{"gemini-5h":{"remaining_fraction":0.86,"reset_in_seconds":15180},"gemini-weekly":{"remaining_fraction":0.85,"reset_in_seconds":583200}}}' | agy-statusline
```

## 许可证

[MIT](LICENSE)
