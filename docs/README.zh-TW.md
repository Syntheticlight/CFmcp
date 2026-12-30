# CFmcp — 原生支援 Cloudflare Tunnel 的遠端 MCP 服務端

[![CI](https://github.com/Syntheticlight/CFmcp/actions/workflows/ci.yml/badge.svg)](https://github.com/Syntheticlight/CFmcp/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/Syntheticlight/CFmcp)](https://github.com/Syntheticlight/CFmcp/releases)
[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go&logoColor=white)](../go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](../LICENSE)

> **約 10 MB 單一 Go 執行檔，原生深度整合 Cloudflare Tunnel & Zero Trust，30 秒讓 Gemini / ChatGPT / Claude 遠端安全接管你的 Linux 伺服器、Windows 電腦、macOS 與 Docker 主機。**

<p align="center">
  <a href="../README.md#中文文档">简体中文</a> |
  <strong>繁體中文</strong> |
  <a href="../README.md#english-documentation">English</a> |
  <a href="./README.ja.md">日本語</a> |
  <a href="./README.ko.md">한국어</a> |
  <a href="./README.es.md">Español</a> |
  <a href="./README.fr.md">Français</a> |
  <a href="./README.de.md">Deutsch</a>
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

### 支援平台（依常用熱度排序）

| 優先順序 | 平台 | 架構 / 形式 | 開機自啟 | 說明 |
| :--- | :--- | :--- | :--- | :--- |
| 1 | **Linux 伺服器 / VPS / 雲端主機** | `linux/amd64`、`linux/arm64` | `systemd` | 主力推薦，低記憶體長期穩定運作 |
| 2 | **Windows 桌面 / 主力機 / 伺服器** | `windows/amd64` | 工作排程器 | 中文不亂碼（GB18030→UTF-8）、支援 PowerShell |
| 3 | **macOS（Apple Silicon / Intel）** | `darwin/arm64`、`darwin/amd64` | `launchd` | 原生單一執行檔，免額外執行期 |
| 4 | **Docker / NAS 容器環境** | Docker Compose | `cloudflared` sidecar | 一鍵容器編排，與宿主機隔離 |
| 5 | **Raspberry Pi / ARM 迷你主機 / Android Termux** | `linux/arm64`、`android/arm64` | `systemd` / `runit` | 輕量補充支援 |

### 為什麼選擇 CFmcp？

- **極致輕量、零執行期依賴**：Go 靜態單一檔案，常駐記憶體約 **10–15 MB**，告別 Node.js / Python 數百 MB 的負擔。
- **Cloudflare 原生深度整合**：
  - **`CFmcp --quick-tunnel`**：沒有網域？一鍵拉起 `trycloudflare.com` 臨時通道，30 秒體驗 AI 遠端控機。
  - **`CFmcp cf-setup`**：一條指令呼叫 Cloudflare API v4 自動寫入 Tunnel Ingress（保留既有全部路由與預設規則）並建立/更新 Proxied CNAME DNS 紀錄，支援 `--dry-run`。
  - **Cloudflare Access Zero Trust JWT**：純 Go 標準函式庫驗證 `CF-Access-Jwt-Assertion` / `CF_Authorization`（RS/ES 256/384/512 + JWKS 自動快取與金鑰輪換），支援選填或強制模式。
  - **`CFmcp tunnel status`**：偵測本地 `cloudflared` `/ready` 與 HA 連線數；日誌與 JSONL 稽核自動記錄真實 `CF-Ray`、用戶端 IP、國家與 Access 身分。
- **突破 Cloudflare 100 秒逾時**：內建 `start_task` / `task_status` / `list_tasks` / `stop_task` 非同步背景任務工具，分頁取得串流輸出，長時間編譯/下載不會被 CF 中斷。
- **分級實用安全**：
  - 啟動檔位 `--mode readonly | workspace | full`
  - 選填獨立 `READONLY_TOKEN`（即使在 `full` 模式下也僅允許呼叫唯讀工具）
  - 選填 `ALLOW_COMMANDS` / `DENY_PATTERNS` 指令策略 + 脫敏 JSONL 稽核日誌（絕不記錄指令參數、檔案內容與權杖）
  - `os.Root` 工作區硬隔離，防止目錄穿越與軟連結逃逸
- **開箱即用**：`CFmcp init` 產生 `.env` 與高強度權杖，`CFmcp service install` 自動註冊開機自啟（`systemd` / Windows 工作排程器 / `launchd`，另相容 `runit`）；Windows 自動將 GBK/GB18030 轉為 UTF-8，且 `cmd.exe /d /c` 停用 AutoRun、支援 `shell="powershell"`。

---

### 🤖 AI 一鍵全自動部署（推薦）

若你使用 Antigravity / Claude Code / Codex / Cursor 等具備終端機或瀏覽器操作能力的 AI 工具，只需先在瀏覽器登入 **Cloudflare** 與 **Gemini**，再直接複製以下內容交給 AI：

```text
幫我部署 https://github.com/Syntheticlight/CFmcp 到本機（或我指定的 SSH 機器），用我瀏覽器裡的 Cloudflare Tunnel 自動配好網域路由和開機自啟；再幫我接入 Gemini 網頁端（開啟 https://gemini.google.com/customize/connectors?hl=en 點選 Create custom app），最後執行一次唯讀連通測試回報給我。
```

> 若使用免網域試玩（`CFmcp --quick-tunnel`），請確認本機已安裝 `cloudflared`（Windows：`winget install Cloudflare.cloudflared`；macOS：`brew install cloudflared`）。

---

### 1 分鐘快速上手

#### 1. 一行安裝（自動校驗 SHA-256）

**Linux / macOS：**
```bash
curl -fsSL https://raw.githubusercontent.com/Syntheticlight/CFmcp/main/scripts/install.sh | sh
```
> 補充：Android Termux 使用者同樣可直接執行上述 `install.sh` 腳本。

**Windows PowerShell：**
```powershell
irm https://raw.githubusercontent.com/Syntheticlight/CFmcp/main/scripts/install.ps1 | iex
```

#### 2. 初始化設定
```bash
CFmcp init --domain mcp.example.com --with-readonly-token
```
自動產生 `.env`（`0600` 權限）、64 位隨機十六進位 `AUTH_TOKEN`、`workspace/`，並印出可直接複製的連線格式。

#### 3. 接入 Cloudflare Tunnel（二選一）

**方式 A：零設定體驗（無需網域）**
```bash
CFmcp --quick-tunnel
```

**方式 B：一條指令綁定固定網域（推薦）**
```bash
export CF_API_TOKEN="你的 API Token（需 Tunnel Edit + DNS Edit 權限）"
CFmcp cf-setup --hostname mcp.example.com --service http://127.0.0.1:2232 --dry-run
CFmcp cf-setup --hostname mcp.example.com --service http://127.0.0.1:2232
```

#### 4. 註冊開機自啟
```bash
CFmcp service install --dry-run   # 預覽
CFmcp service install           # 自動適配 Linux systemd / Windows 工作排程器 / macOS launchd（另相容 runit）
```

#### 5. Docker Compose 一鍵執行（內含 `cloudflared` sidecar）
```bash
cp .env.example .env  # 填入 AUTH_TOKEN
docker compose up -d
```

---

### 接入 AI 用戶端

#### Gemini Connected Apps（重點：請使用英文介面網址）
> 目前 Gemini 中文介面預設隱藏了自訂連接器入口，開啟英文網址即可看到 `Create custom app`：
1. 開啟 `https://gemini.google.com/customize/connectors?hl=en`
2. 點擊 **Create custom app**
3. 填入 `https://<你的網域>/mcp/<AUTH_TOKEN>`（多台設備可在 `.env` 設定 `SERVER_NAME=CFmcp-NodeA` 自動區分）
4. 點擊 **Next** → 勾選信任確認 → **Connect**
5. 在新對話中輸入 `@` 即可呼叫該節點工具。

#### ChatGPT Web / Claude / Cursor
- **URL 路徑模式（SSE）**：`https://<你的網域>/mcp/<AUTH_TOKEN>/sse`
- **Header 模式（推薦）**：URL 填 `https://<你的網域>/mcp`，Header 傳 `Authorization: Bearer <AUTH_TOKEN>` 或 `X-API-Key: <AUTH_TOKEN>`

---

### 內建工具清單（共 14 個，全部宣告 MCP Annotations 與 `outputSchema`）

| 工具名稱 | 權限檔位 | 角色 | 說明 |
| :--- | :--- | :--- | :--- |
| `read_file` | `readonly`+ | 讀 | 讀取工作區檔案（上限 10MB，支援 `start_line` / `end_line` 行切片） |
| `list_dir` | `readonly`+ | 讀 | 目錄列表（資料夾優先、字母序排序，上限 2000 項） |
| `search_files` | `readonly`+ | 讀 | 工作區內以 glob 或子字串搜尋檔案（自動略過 `.git`、`node_modules`、軟連結） |
| `grep_text` | `readonly`+ | 讀 | 工作區內字面量/正規表示式文字搜尋（略過二進位與 >2MB 檔案） |
| `system_status` / `system_info` | `readonly`+ | 讀 | 查看節點名稱、主機名稱、權限檔位、CF Access 狀態、CPU/記憶體/執行時間 |
| `check_update` | `readonly`+ | 讀 | 檢查 GitHub 最新 Release |
| `task_status` / `list_tasks` | `readonly`+ | 讀 | 查詢背景非同步任務狀態與分頁輸出 |
| `write_file` | `workspace`+ | 寫 | 寫入或覆寫工作區檔案 |
| `edit_file` | `workspace`+ | 寫 | 精準局部取代（預設要求唯一匹配，省 Token 且防誤改） |
| `execute_command` | `full` | 寫 | 同步執行指令（Windows 自動 GB18030→UTF-8、`cmd /d /c`、選用 `powershell`） |
| `start_task` | `full` | 寫 | 背景非同步啟動長任務，繞開 Cloudflare 100 秒逾時 |
| `stop_task` | `full` | 寫 | 終止背景任務及子程序樹 |

### 宣告式自訂工具巨集（`tools.yaml`）

在 `.env` 設定 `TOOLS_CONFIG=./tools.yaml`（參考 [../tools.example.yaml](../tools.example.yaml)），只需幾行 YAML 即可把常用維運指令封裝為帶參數正規驗證的標準 MCP 工具；**預設禁止注入 Shell 特殊字元**（`; | & \` $ ( ) < >`），無需開放高權限的 `execute_command`。

---

### 授權條款

[MIT License](../LICENSE) © 2026 Syntheticlight
