# CFmcp — Native Cloudflare Tunnel Remote MCP Server

[![CI](https://github.com/Syntheticlight/CFmcp/actions/workflows/ci.yml/badge.svg)](https://github.com/Syntheticlight/CFmcp/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/Syntheticlight/CFmcp)](https://github.com/Syntheticlight/CFmcp/releases)
[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go&logoColor=white)](go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

> **10 MB 单文件 Go 服务，原生深度联动 Cloudflare Tunnel & Zero Trust，30 秒让 Gemini / ChatGPT / Claude 远程安全接管你的 Linux 服务器、Windows 电脑、macOS 与 Docker 主机。**
>
> **Single ~10 MB Go binary native to Cloudflare Tunnel & Zero Trust — connect Gemini, ChatGPT, or Claude to your Linux servers, Windows PCs, macOS, or Docker hosts in 30 seconds.**

<p align="center">
  <a href="#中文文档">简体中文</a> |
  <a href="docs/README.zh-TW.md">繁體中文</a> |
  <a href="#english-documentation">English</a> |
  <a href="docs/README.ja.md">日本語</a> |
  <a href="docs/README.ko.md">한국어</a> |
  <a href="docs/README.es.md">Español</a> |
  <a href="docs/README.fr.md">Français</a> |
  <a href="docs/README.de.md">Deutsch</a>
</p>

---

```mermaid
flowchart LR
    AI["Gemini / ChatGPT / Claude"] -->|HTTPS MCP Streamable / SSE| CF["Cloudflare Edge + Optional Access JWT"]
    CF -->|Outbound Tunnel| CFD["cloudflared (127.0.0.1)"]
    CFD --> CFM["CFmcp (~10MB Go Binary)"]
    CFM --> FS["os.Root Workspace Files"]
    CFM --> SH["Sync & Async Shell Tasks"]
    CFM --> RC["tools.yaml Recipes"]
```

---

<a name="中文文档"></a>
## 中文文档

### 支持平台（按常用热度排序）

| 优先级 | 平台 | 架构 / 形式 | 自启 / 运行方式 | 说明 |
| :--- | :--- | :--- | :--- | :--- |
| 1 | **Linux 服务器 / VPS / 云主机** | `linux/amd64`、`linux/arm64` | `systemd` | 主力推荐，低内存长期稳定驻留 |
| 2 | **Windows 桌面 / 主力机 / 服务器** | `windows/amd64` | 计划任务 | 中文零乱码（GB18030→UTF-8）、支持 PowerShell |
| 3 | **macOS（Apple Silicon / Intel）** | `darwin/arm64`、`darwin/amd64` | `launchd` | 原生单文件免运行时 |
| 4 | **Docker / NAS 容器环境** | Docker Compose | `cloudflared` sidecar | 一键容器编排，与宿主机隔离 |
| 5 | **树莓派 / ARM 迷你主机 / Android Termux** | `linux/arm64`、`android/arm64` | `systemd` / `runit` | 轻量补充支持 |

### 为什么选择 CFmcp？

- **极致轻量，零运行时依赖**：Go 静态单文件，常驻内存 ~10–15 MB，告别 Node.js / Python 上百 MB 的负担。
- **Cloudflare 原生深度联动**：
  - **`CFmcp --quick-tunnel`**：没有域名？一键自动拉起 `trycloudflare.com` 临时隧道，30 秒体验 AI 远程控机。
  - **`CFmcp cf-setup`**：一条命令调用 Cloudflare API v4 自动写入 Tunnel Ingress（保留现有全部路由与兜底规则）并创建/更新 Proxied CNAME DNS 记录，支持 `--dry-run`。
  - **Cloudflare Access Zero Trust JWT**：纯 Go 标准库校验 `CF-Access-Jwt-Assertion` / `CF_Authorization`（RS/ES 256/384/512 + JWKS 自动缓存与密钥轮换），支持可选或强制模式，甚至可免 URL Token 接入。
  - **`CFmcp tunnel status`**：探测本地 `cloudflared` `/ready` 与 HA 连接数；日志与 JSONL 审计自动记录真实 `CF-Ray`、客户端 IP、国家与 Access 身份。
- **突破 Cloudflare 100 秒超时**：内置 `start_task` / `task_status` / `list_tasks` / `stop_task` 异步后台任务工具，分页拉取流式输出，长编译/下载再也不会被 CF 掐断。
- **安全可分级**：
  - 启动档位 `--mode readonly | workspace | full`
  - 可选独立 `READONLY_TOKEN`（`full` 模式下也只允许调用只读工具）
  - 可选 `ALLOW_COMMANDS` / `DENY_PATTERNS` 命令策略 + 脱敏 JSONL 审计日志（绝不记录命令参数、文件内容与令牌）
  - `os.Root` 工作区硬隔离，防软链接逃逸与竞态
- **开箱即用**：`CFmcp init` 生成 `.env` 与高熵令牌，`CFmcp service install` 自动注册开机自启（`systemd` / Windows 计划任务 / `launchd`，另兼容 `runit`）；Windows 下自动将 GBK/GB18030 中文输出转码为 UTF-8，且 `cmd.exe /d /c` 禁用 AutoRun、支持 `shell="powershell"`。

---

### 🤖 AI 一键全自动部署（推荐）

如果你使用 Antigravity / Claude Code / Codex / Cursor 等具备终端或浏览器能力的 AI 工具，只需提前在浏览器登录好 **Cloudflare** 与 **Gemini**，然后直接复制下面这段话发送给 AI：

```text
帮我部署 https://github.com/Syntheticlight/CFmcp 到本机（或我指定的 SSH 机器），用我浏览器里的 Cloudflare Tunnel 自动配好域名路由和开机自启；再帮我接入 Gemini 网页端（打开 https://gemini.google.com/customize/connectors?hl=en 点 Create custom app），最后跑一次连通测试告诉我。
```

> 若选择免域名试玩（`CFmcp --quick-tunnel`），请确保本机已安装 `cloudflared`（Windows：`winget install Cloudflare.cloudflared`；macOS：`brew install cloudflared`）。

---

### 1 分钟快速上手

#### 1. 一行安装（自动校验 SHA-256）

**Linux / macOS：**
```bash
curl -fsSL https://raw.githubusercontent.com/Syntheticlight/CFmcp/main/scripts/install.sh | sh
```
> 补充：Android Termux 用户同样可直接执行上述 `install.sh` 脚本。

**Windows PowerShell：**
```powershell
irm https://raw.githubusercontent.com/Syntheticlight/CFmcp/main/scripts/install.ps1 | iex
```

#### 2. 初始化配置
```bash
CFmcp init --domain mcp.example.com --with-readonly-token
```
自动生成 `.env`（`0600` 权限）、64 位十六进制随机 `AUTH_TOKEN`、`workspace/`，并打印可直接复制的 Gemini / ChatGPT 连接格式。

#### 3. 两种方式接入 Cloudflare Tunnel

**方式 A：零配置体验（无需域名）**
```bash
CFmcp --quick-tunnel
```

**方式 B：一条命令绑定固定域名（推荐）**
```bash
export CF_API_TOKEN="你的 API Token（需 Tunnel Edit + DNS Edit 权限）"
CFmcp cf-setup --hostname mcp.example.com --service http://127.0.0.1:2232 --dry-run
CFmcp cf-setup --hostname mcp.example.com --service http://127.0.0.1:2232
```

#### 4. 注册开机自启
```bash
CFmcp service install --dry-run   # 预览
CFmcp service install           # 自动适配 Linux systemd / Windows 计划任务 / macOS launchd（另兼容 runit）
```

#### 5. Docker Compose 一键运行（含 `cloudflared` sidecar）
```bash
cp .env.example .env  # 填入 AUTH_TOKEN
docker compose up -d
```

---

### 接入 AI 客户端

#### Gemini Connected Apps（重要：英文界面入口）
> 目前 Gemini 中文界面隐藏了自定义连接器入口，打开英文链接即可看到 `Create custom app`：
1. 打开 `https://gemini.google.com/customize/connectors?hl=en`
2. 点击 **Create custom app**
3. 填入 `https://<你的域名>/mcp/<AUTH_TOKEN>`（若多台设备，可在 `.env` 中设 `SERVER_NAME=CFmcp-NodeA` 自动区分）
4. 点击 **Next** → 勾选信任确认 → **Connect**
5. 在新对话中输入 `@` 即可调用该节点工具。

#### ChatGPT Web / Claude / Cursor
- **URL 路径模式（SSE）**：`https://<你的域名>/mcp/<AUTH_TOKEN>/sse`
- **Header 模式（推荐）**：URL 填 `https://<你的域名>/mcp`，Header 传 `Authorization: Bearer <AUTH_TOKEN>` 或 `X-API-Key: <AUTH_TOKEN>`

---

### 内置工具清单（共 14 个，全部声明 MCP Annotations 与 `outputSchema`）

| 工具名 | 权限档位 | 角色 | 说明 |
| :--- | :--- | :--- | :--- |
| `read_file` | `readonly`+ | 读 | 读取工作区文件（10MB 上限，支持 `start_line` / `end_line` 行切片） |
| `list_dir` | `readonly`+ | 读 | 目录列表（目录优先、按字母序排序，上限 2000 项） |
| `search_files` | `readonly`+ | 读 | 工作区内按 glob 或子串搜索文件（自动跳过 `.git`、`node_modules`、软链接） |
| `grep_text` | `readonly`+ | 读 | 工作区内字面量/正则文本搜索（跳过二进制与 >2MB 文件） |
| `system_status` / `system_info` | `readonly`+ | 读 | 查看节点名、主机名、权限档位、CF Access 状态、CPU/内存/运行时间 |
| `check_update` | `readonly`+ | 读 | 检查 GitHub 最新 Release |
| `task_status` / `list_tasks` | `readonly`+ | 读 | 查询后台异步任务状态与分页输出 |
| `write_file` | `workspace`+ | 写 | 写入或覆盖工作区文件 |
| `edit_file` | `workspace`+ | 写 | 精确局部替换（默认要求唯一匹配，省 Token 且防误改） |
| `execute_command` | `full` | 写 | 同步执行命令（Windows 自动 GB18030→UTF-8、`cmd /d /c`、可选 `powershell`） |
| `start_task` | `full` | 写 | 后台异步启动长任务，彻底绕开 Cloudflare 100 秒超时 |
| `stop_task` | `full` | 写 | 终止后台任务及子进程树 |

### 声明式自定义工具宏（`tools.yaml`）

在 `.env` 设置 `TOOLS_CONFIG=./tools.yaml`（参考 [tools.example.yaml](tools.example.yaml)），只需几行 YAML 即可把常用运维命令变成带参数正则校验的标准 MCP 工具；**默认禁止注入 Shell 元字符**（`; | & \` $ ( ) < >`），无需开放危险的 `execute_command`。

---

<a name="english-documentation"></a>
## English Documentation

`CFmcp` is an ultra-lightweight (~10–15 MB RAM), single-binary Go remote **Model Context Protocol (MCP)** server engineered natively for **Cloudflare Tunnel**, **Cloudflare Access Zero Trust**, **Gemini Connected Apps**, **ChatGPT Web**, and **Claude**.

### Supported Platforms (By Popularity)

| Rank | Platform | Arch / Format | Auto-start | Notes |
| :--- | :--- | :--- | :--- | :--- |
| 1 | **Linux Servers / VPS / Cloud Hosts** | `linux/amd64`, `linux/arm64` | `systemd` | Primary target, minimal RAM footprint |
| 2 | **Windows Desktop / Server** | `windows/amd64` | Task Scheduler | UTF-8 GB18030 auto-decode & PowerShell support |
| 3 | **macOS (Apple Silicon / Intel)** | `darwin/arm64`, `darwin/amd64` | `launchd` | Single static binary, zero runtime deps |
| 4 | **Docker / NAS** | Docker Compose | `cloudflared` sidecar | One-command isolated container stack |
| 5 | **Raspberry Pi / ARM Mini-PCs / Android Termux** | `linux/arm64`, `android/arm64` | `systemd` / `runit` | Optional lightweight edge support |

### Highlights
- **Cloudflare Native**:
  - `CFmcp --quick-tunnel` — instant `*.trycloudflare.com` trial tunnel in 30 seconds.
  - `CFmcp cf-setup` — automated Tunnel ingress merge + proxied DNS CNAME via Cloudflare API v4 (`--dry-run` supported, zero SDK deps).
  - **Cloudflare Access JWT** — stdlib-only RSA/ECDSA JWKS verification (`CF-Access-Jwt-Assertion` / `CF_Authorization`) with optional or required enforcement.
  - `CFmcp tunnel status` — probes local `cloudflared` `/ready` & HA connections; logs/audit record verified `CF-Ray` and Access identity.
- **Built for Remote Reliability**: Streamable HTTP (30s heartbeat) + legacy SSE, `HEAD` probe fast-path, `WithRecovery()`, async background tasks (`start_task`/`task_status`/`stop_task`) that bypass Cloudflare's 100s timeout, and Windows GB18030→UTF-8 auto-decoding.
- **Layered Practical Security**: `--mode readonly | workspace | full`, optional `READONLY_TOKEN` RBAC, `ALLOW_COMMANDS` / `DENY_PATTERNS`, redacted JSONL audit logs, `os.Root` workspace confinement, and SHA-256 constant-time token comparison.
- **Declarative Tool Recipes (`tools.yaml`)**: Expose validated, safe custom MCP tools without granting raw shell access.

### AI Agent Quick Deploy (Recommended)

Sign in to **Cloudflare** and **Gemini** in your browser, then paste this prompt into Antigravity, Claude Code, Codex, or Cursor:

```text
Deploy https://github.com/Syntheticlight/CFmcp on this machine (or my specified SSH host), configure a Cloudflare Tunnel route and auto-start service using my logged-in Cloudflare browser, connect it in Gemini (https://gemini.google.com/customize/connectors?hl=en -> Create custom app), and run a read-only connectivity check.
```

> Using `--quick-tunnel` without a domain requires `cloudflared` in `PATH` (`winget install Cloudflare.cloudflared` on Windows, `brew install cloudflared` on macOS).

### Quick Start
```bash
# Install (SHA-256 verified)
curl -fsSL https://raw.githubusercontent.com/Syntheticlight/CFmcp/main/scripts/install.sh | sh

# Generate .env + random AUTH_TOKEN
CFmcp init --domain mcp.example.com

# Try instantly without a domain
CFmcp --quick-tunnel

# Or configure a permanent Cloudflare Tunnel route + DNS CNAME
export CF_API_TOKEN="..."
CFmcp cf-setup --hostname mcp.example.com --service http://127.0.0.1:2232

# Install auto-start service (Linux systemd / Windows Task Scheduler / macOS launchd)
CFmcp service install
```

### License
[MIT License](LICENSE) © 2026 Syntheticlight
