# CFmcp — Lightweight Remote MCP Server for Cloudflare Tunnel

[中文文档](#中文文档) | [English Documentation](#english-documentation)

---

<a name="中文文档"></a>
## 中文文档

`CFmcp`（原名 `2cfa-mcp`）是一个专为 **Cloudflare Tunnel**、**Android Termux**、**轻量 Linux VPS**、**树莓派** 和 **Windows 主机** 打造的**极轻量、零依赖、开箱即用**的远程 **Model Context Protocol (MCP)** 服务端（Go 编写，常驻内存 ~10–15MB）。

`v2.0.0` 起已彻底移除冗繁的 2FA 门禁和 Web 控制台，回归简洁高效的**纯令牌鉴权 MCP 服务**，原生兼容 **Gemini Connected Apps**、**ChatGPT Web**、**Claude** 等标准远程 MCP 客户端。

### v2.0.0 核心改进
- **更名为 `CFmcp`，彻底移除 2FA**：去掉 `setup_2fa` / `unlock_gate` / `lock_gate`、`/gate` 控制台和 `go-qrcode` 依赖，连接零摩擦。
- **支持 `HOST` 绑定与 `SERVER_NAME` 多节点标识**：推荐 `HOST=127.0.0.1` 仅通过 Cloudflare Tunnel 暴露；多台设备接入同一个 Gemini/ChatGPT 账号时可通过 `SERVER_NAME`（如 `CFmcp-OP2`、`CFmcp-OP3`、`CFmcp-TY`）清晰区分，并在 `system_status` 中返回 `hostname`。
- **协议与稳定性增强**：Streamable HTTP 增加 30 秒心跳（防 CF Tunnel 长连接断流），启用 `WithRecovery()` 防工具异常拖垮服务，响应 `HEAD /mcp/<TOKEN>` 探针（适配 Gemini 预检），全部 7 个工具声明标准 MCP Annotations（`readOnlyHint` / `destructiveHint` / `idempotentHint` / `openWorldHint`）与 `outputSchema`。
- **安全与体验优化**：
  - Token 校验先做 SHA-256 再常量时间比较（不泄露长度），支持 `Bearer`、`X-API-Key`、`?token=` 和 `/mcp/<TOKEN>` 四种方式。
  - `loadDotEnv` 兼容 Windows UTF-8 BOM 与 CRLF。
  - `list_dir` 改为目录优先、字母序稳定排列；`read_file` 支持 `start_line` / `end_line` 行切片读取。
  - Windows `execute_command` 调用 `cmd.exe` 自动追加 `/d` 禁用 AutoRun，并支持可选 `shell="powershell"`。
  - 后台更新检查支持随服务退出优雅取消，且正确比较 SemVer 预发布版本。

### 核心 MCP 工具（共 7 个）

| 工具名称 | 功能 | 常用参数 |
| :--- | :--- | :--- |
| `execute_command` | 执行 Shell 命令（支持超时、树级进程终止、有界输出捕获） | `command`, `work_dir`, `shell` (`cmd`/`powershell` 或 `sh`/`bash`), `timeout_seconds` |
| `read_file` | 读取工作区内文件（`os.Root` 防软链接逃逸，10MB 上限，支持按行切片） | `path`, `start_line`, `end_line` |
| `write_file` | 写入或覆盖工作区文件（自动递归建目录） | `path`, `content` |
| `list_dir` | 列出工作区目录（目录优先、按字母序排序，上限 2000 项） | `path` |
| `system_status` | 查看节点名、主机名、OS/架构、CPU、内存、运行时间、更新状态 | 无 |
| `system_info` | `system_status` 别名 | 无 |
| `check_update` | 检查 GitHub `Syntheticlight/CFmcp` 最新版本 | `force` |

> **安全提示**：`read_file` / `write_file` / `list_dir` 通过 `os.Root` 严格限制在 `WORKSPACE_PATH` 内；`execute_command` 继承服务进程系统权限，请使用高熵随机令牌（如 `openssl rand -hex 32`）并妥善保管完整 MCP URL，建议设置 `HOST=127.0.0.1` 仅经 Cloudflare Tunnel 暴露。

### 快速部署

#### 1. 配置文件 `.env`
```ini
HOST=127.0.0.1
PORT=2232
SERVER_NAME=CFmcp
AUTH_TOKEN=your-high-entropy-hex-token
WORKSPACE_PATH=./workspace
EXEC_TIMEOUT=120
```

#### 2. 编译
```bash
make build                # 本机
make build-android-arm64  # Android Termux ARM64
make build-linux-amd64    # Linux VPS AMD64
make build-linux-arm64    # Linux / Raspberry Pi ARM64
make build-windows-amd64  # Windows AMD64
```

#### 3. 命令行参数（敏感密钥仅从 `.env`/环境变量读取，不接受 CLI 参数）
```text
-host       绑定地址（环境变量 HOST，推荐 127.0.0.1）
-port       监听端口（环境变量 PORT，默认 2232）
-name       MCP 服务节点名（环境变量 SERVER_NAME，默认 CFmcp）
-workspace  工作区目录（环境变量 WORKSPACE_PATH，默认 .）
-timeout    默认命令超时秒数（环境变量 EXEC_TIMEOUT，默认 120）
```

#### 4. 连接客户端
- **健康检查**：`https://<你的域名>/health`（严格零泄露，仅返回 `{"status":"ok"}`）
- **Gemini Connected Apps（英文界面 `Create custom app`）**：填入 `https://<你的域名>/mcp/<AUTH_TOKEN>`
- **ChatGPT Web**：SSE 模式填入 `https://<你的域名>/mcp/<AUTH_TOKEN>/sse`，或使用 Header `Authorization: Bearer <AUTH_TOKEN>` / `X-API-Key: <AUTH_TOKEN>`

---

<a name="english-documentation"></a>
## English Documentation

`CFmcp` (formerly `2cfa-mcp`) is an ultra-lightweight, zero-dependency remote **Model Context Protocol (MCP)** server written in Go for **Cloudflare Tunnel**, **Android Termux**, **Linux VPS**, **Raspberry Pi**, and **Windows**.

Starting from `v2.0.0`, all 2FA gate/TOTP/dashboard code has been removed in favor of a clean, standard token-authenticated MCP server that works seamlessly with **Gemini Connected Apps**, **ChatGPT Web**, and **Claude**.

### Key Features (v2.0.0)
- **Plain Token Auth (No 2FA)**: Supports `Authorization: Bearer`, `X-API-Key`, `?token=`, and path token `/mcp/<TOKEN>` with SHA-256 constant-time comparison and zero-leakage `/health` (`{"status":"ok"}`).
- **Loopback Binding & Multi-Node Identity**: `-host` (`HOST=127.0.0.1`) keeps the origin private behind Cloudflare Tunnel; `-name` (`SERVER_NAME`) identifies each node in `initialize` and `system_status` (alongside `hostname`).
- **Reliable Remote Transport**: Both Streamable HTTP (with 30s heartbeat) and legacy SSE, authenticated `HEAD` fast-path, `WithRecovery()`, MCP tool annotations, and structured `outputSchema` across all 7 tools.
- **Safe File & Command Tools**: `os.Root` workspace confinement for `read_file` (with optional `start_line`/`end_line`), `write_file`, and sorted `list_dir`; `execute_command` with tree cancellation, bounded 4MB stream capture, `cmd /d /c` & optional `powershell` on Windows.

### Quick Start
```bash
git clone https://github.com/Syntheticlight/CFmcp.git
cd CFmcp
cp .env.example .env   # set AUTH_TOKEN, HOST, PORT, SERVER_NAME
make build
chmod +x scripts/daemon.sh
./scripts/daemon.sh start
```

### License
[MIT License](LICENSE) © 2026 Syntheticlight
