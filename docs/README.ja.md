# CFmcp — Cloudflare Tunnel ネイティブ対応リモート MCP サーバー

[![CI](https://github.com/Syntheticlight/CFmcp/actions/workflows/ci.yml/badge.svg)](https://github.com/Syntheticlight/CFmcp/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/Syntheticlight/CFmcp)](https://github.com/Syntheticlight/CFmcp/releases)
[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go&logoColor=white)](../go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](../LICENSE)

> **わずか ~10 MB の単一 Go バイナリ。Cloudflare Tunnel & Zero Trust にネイティブ対応し、30 秒で Gemini / ChatGPT / Claude から Linux サーバー、Windows PC、macOS、Docker ホストを安全にリモート操作できます。**

<p align="center">
  <a href="../README.md#中文文档">简体中文</a> |
  <a href="./README.zh-TW.md">繁體中文</a> |
  <a href="../README.md#english-documentation">English</a> |
  <strong>日本語</strong> |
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

### 対応プラットフォーム（利用頻度順）

| 優先度 | プラットフォーム | アーキテクチャ / 形式 | 自動起動 | 備考 |
| :--- | :--- | :--- | :--- | :--- |
| 1 | **Linux サーバー / VPS / クラウド** | `linux/amd64`, `linux/arm64` | `systemd` | 推奨環境。省メモリで常時稼働に最適 |
| 2 | **Windows デスクトップ / サーバー** | `windows/amd64` | タスク スケジューラ | GB18030→UTF-8 自動変換・PowerShell 対応 |
| 3 | **macOS（Apple Silicon / Intel）** | `darwin/arm64`, `darwin/amd64` | `launchd` | 外部ランタイム不要の単一バイナリ |
| 4 | **Docker / NAS 環境** | Docker Compose | `cloudflared` sidecar | 1 コマンドでホストから分離して起動 |
| 5 | **Raspberry Pi / ARM ミニ PC / Android Termux** | `linux/arm64`, `android/arm64` | `systemd` / `runit` | 軽量な補助対応 |

### CFmcp が選ばれる理由

- **超軽量・依存ゼロ**：Go 静的単一バイナリ。常駐メモリはわずか **~10–15 MB** で、Node.js / Python のような肥大化がありません。
- **Cloudflare ネイティブ連携**：
  - **`CFmcp --quick-tunnel`**：独自ドメインがなくても、一時的な `trycloudflare.com` トンネルを 30 秒で立ち上げて試せます。
  - **`CFmcp cf-setup`**：Cloudflare API v4 を直接呼び出し、既存ルートを保持したまま Tunnel Ingress の追記と Proxied CNAME の作成/更新を 1 コマンドで完了（`--dry-run` 対応）。
  - **Cloudflare Access Zero Trust JWT**：Go 標準ライブラリのみで `CF-Access-Jwt-Assertion` / `CF_Authorization` を検証（RS/ES 256/384/512 + JWKS 自動キャッシュ・ローテーション）。任意/必須モード対応。
  - **`CFmcp tunnel status`**：ローカル `cloudflared` の `/ready` と HA 接続数をプローブ。ログと JSONL 監査ログに `CF-Ray`、実クライアント IP、国コード、Access 識別子を自動記録。
- **Cloudflare の 100 秒タイムアウトを突破**：非同期バックグラウンドタスク（`start_task` / `task_status` / `list_tasks` / `stop_task`）とページング出力取得により、長時間のビルドやテストも切断されません。
- **段階的セキュリティ**：
  - 権限モード：`--mode readonly | workspace | full`
  - 独立した読み取り専用トークン `READONLY_TOKEN`（`full` モード下でも読み取りツールのみ許可）
  - 任意の `ALLOW_COMMANDS` / `DENY_PATTERNS` ガード + マスク済み JSONL 監査ログ（コマンド引数・ファイル内容・トークンは一切記録しない）
  - Go `os.Root` によるワークスペース隔離（パストラバーサル・シンボリックリンク脱出防止）
- **すぐ使える導入体験**：`CFmcp init` で `.env` と高エントロピートークンを生成し、`CFmcp service install` で自動起動（`systemd` / Windows タスク スケジューラ / `launchd`、さらに `runit` 互換）を登録可能。Windows では `cmd.exe /d /c` と `shell="powershell"` に対応し、文字化けを防ぎます。

---

### AI エージェントによる自動デプロイ（推奨）

Antigravity / Claude Code / Codex / Cursor など、ターミナルまたはブラウザ操作が可能な AI を利用している場合は、事前にブラウザで **Cloudflare** と **Gemini** にログインし、以下をそのまま送信してください：

```text
このマシン（または指定した SSH ホスト）に https://github.com/Syntheticlight/CFmcp をデプロイし、ログイン中の Cloudflare ブラウザを使って Tunnel ルートと自動起動を設定してください。その後 Gemini（https://gemini.google.com/customize/connectors?hl=en → Create custom app）に接続し、読み取り専用の疎通テストを実行して結果を教えてください。
```

> ドメインなしの `--quick-tunnel` を利用する場合は、`PATH` 上に `cloudflared` が必要です（Windows: `winget install Cloudflare.cloudflared` / macOS: `brew install cloudflared`）。

---

### 1 分クイックスタート

#### 1. ワンライナーインストール（SHA-256 自動検証）

**Linux / macOS：**
```bash
curl -fsSL https://raw.githubusercontent.com/Syntheticlight/CFmcp/main/scripts/install.sh | sh
```
> 補足：Android Termux でも同じ `install.sh` スクリプトを使用できます。

**Windows PowerShell：**
```powershell
irm https://raw.githubusercontent.com/Syntheticlight/CFmcp/main/scripts/install.ps1 | iex
```

#### 2. 初期設定を生成
```bash
CFmcp init --domain mcp.example.com --with-readonly-token
```
`.env`（権限 `0600`）、64 桁のランダムな `AUTH_TOKEN`、`workspace/` を作成し、クライアント接続用 URL 形式を表示します。

#### 3. Cloudflare Tunnel に接続（どちらかを選択）

**方法 A：ドメイン不要で即お試し**
```bash
CFmcp --quick-tunnel
```

**方法 B：独自ドメインを 1 コマンドで設定（推奨）**
```bash
export CF_API_TOKEN="あなたの API Token（Tunnel Edit + DNS Edit 権限）"
CFmcp cf-setup --hostname mcp.example.com --service http://127.0.0.1:2232 --dry-run
CFmcp cf-setup --hostname mcp.example.com --service http://127.0.0.1:2232
```

#### 4. 自動起動サービスを登録
```bash
CFmcp service install --dry-run   # プレビュー
CFmcp service install           # Linux systemd / Windows タスク スケジューラ / macOS launchd（runit 互換）
```

#### 5. Docker Compose（`cloudflared` sidecar 同梱）
```bash
cp .env.example .env  # AUTH_TOKEN を記入
docker compose up -d
```

---

### AI クライアントの接続方法

#### Gemini Connected Apps（重要：英語 UI の URL を使用）
> 現在、日本語など一部言語の Gemini UI ではカスタムコネクタの作成ボタンが非表示になる場合があります。末尾に `?hl=en` を付けて開いてください：
1. `https://gemini.google.com/customize/connectors?hl=en` を開く
2. **Create custom app** をクリック
3. `https://<ドメイン>/mcp/<AUTH_TOKEN>` を入力（複数ノードの場合は `.env` で `SERVER_NAME=CFmcp-NodeA` を設定すると識別しやすくなります）
4. **Next** → 確認にチェック → **Connect**
5. 新しいチャットで `@` を入力し、接続したノードを選択して利用します。

#### ChatGPT Web / Claude / Cursor
- **URL パスモード（SSE）**：`https://<ドメイン>/mcp/<AUTH_TOKEN>/sse`
- **Header モード（推奨）**：URL に `https://<ドメイン>/mcp`、Header に `Authorization: Bearer <AUTH_TOKEN>` または `X-API-Key: <AUTH_TOKEN>` を指定

---

### 組み込みツール一覧（全 14 個・MCP Annotations & `outputSchema` 対応）

| ツール名 | 権限モード | 種別 | 説明 |
| :--- | :--- | :--- | :--- |
| `read_file` | `readonly`+ | 読 | ワークスペース内ファイル読取（上限 10MB、`start_line` / `end_line` 指定可） |
| `list_dir` | `readonly`+ | 読 | ディレクトリ一覧（フォルダ優先・アルファベット順、上限 2000 件） |
| `search_files` | `readonly`+ | 読 | glob / 部分一致ファイル検索（`.git`、`node_modules`、シンボリックリンク自動除外） |
| `grep_text` | `readonly`+ | 読 | 文字列 / 正規表現検索（バイナリ・2MB 超ファイル自動除外） |
| `system_status` / `system_info` | `readonly`+ | 読 | ノード名、ホスト名、権限モード、CF Access 状態、CPU/メモリ/稼働時間 |
| `check_update` | `readonly`+ | 読 | GitHub 最新リリースの確認 |
| `task_status` / `list_tasks` | `readonly`+ | 読 | バックグラウンド非同期タスクの状態・ページング出力取得 |
| `write_file` | `workspace`+ | 書 | ワークスペース内ファイルの作成・上書き |
| `edit_file` | `workspace`+ | 書 | 精密な部分置換（既定で一意一致を要求し、トークン節約＆誤編集防止） |
| `execute_command` | `full` | 書 | 同期コマンド実行（Windows GB18030→UTF-8、`cmd /d /c`、`powershell` 対応） |
| `start_task` | `full` | 書 | 長時間タスクを非同期起動（Cloudflare の 100 秒制限を回避） |
| `stop_task` | `full` | 書 | 非同期タスクおよび子プロセスツリーを停止 |

### 宣言的カスタムツールレシピ（`tools.yaml`）

`.env` に `TOOLS_CONFIG=./tools.yaml` を設定するだけ（例：[../tools.example.yaml](../tools.example.yaml)）で、よく使う運用コマンドを正規表現検証付きの安全な MCP ツールとして公開できます。既定でシェルメタ文字（`; | & \` $ ( ) < >`）の注入を拒否するため、生の `execute_command` を開放せずに済みます。

---

### ライセンス

[MIT License](../LICENSE) © 2026 Syntheticlight
