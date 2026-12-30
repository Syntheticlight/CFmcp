# CFmcp — Cloudflare Tunnel 네이티브 원격 MCP 서버

[![CI](https://github.com/Syntheticlight/CFmcp/actions/workflows/ci.yml/badge.svg)](https://github.com/Syntheticlight/CFmcp/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/Syntheticlight/CFmcp)](https://github.com/Syntheticlight/CFmcp/releases)
[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go&logoColor=white)](../go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](../LICENSE)

> **단 ~10 MB 단일 Go 바이너리. Cloudflare Tunnel & Zero Trust를 네이티브로 연동하여 30초 만에 Gemini / ChatGPT / Claude에서 Linux 서버, Windows PC, macOS, Docker 호스트를 안전하게 원격 제어하세요.**

<p align="center">
  <a href="../README.md#中文文档">简体中文</a> |
  <a href="./README.zh-TW.md">繁體中文</a> |
  <a href="../README.md#english-documentation">English</a> |
  <a href="./README.ja.md">日本語</a> |
  <strong>한국어</strong> |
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

### 지원 플랫폼 (사용 빈도순)

| 우선순위 | 플랫폼 | 아키텍처 / 형식 | 자동 시작 | 비고 |
| :--- | :--- | :--- | :--- | :--- |
| 1 | **Linux 서버 / VPS / 클라우드** | `linux/amd64`, `linux/arm64` | `systemd` | 기본 권장 환경, 초저메모리 상주 |
| 2 | **Windows 데스크톱 / 서버** | `windows/amd64` | 작업 스케줄러 | GB18030→UTF-8 자동 변환 및 PowerShell 지원 |
| 3 | **macOS (Apple Silicon / Intel)** | `darwin/arm64`, `darwin/amd64` | `launchd` | 별도 런타임 없는 단일 바이너리 |
| 4 | **Docker / NAS 컨테이너** | Docker Compose | `cloudflared` sidecar | 한 줄 실행으로 호스트와 격리 |
| 5 | **Raspberry Pi / ARM 미니 PC / Android Termux** | `linux/arm64`, `android/arm64` | `systemd` / `runit` | 경량 보조 지원 |

### 왜 CFmcp인가요?

- **초경량 · 무의존성**: Go 정적 단일 바이너리, 상주 메모리 **~10–15 MB**로 Node.js / Python 기반 서버 대비 압도적으로 가볍습니다.
- **Cloudflare 네이티브 통합**:
  - **`CFmcp --quick-tunnel`**: 도메인이 없어도 30초 만에 `trycloudflare.com` 임시 터널을 띄워 바로 체험할 수 있습니다.
  - **`CFmcp cf-setup`**: Cloudflare API v4로 기존 라우팅을 보존하며 Tunnel Ingress 병합과 Proxied CNAME 생성/업데이트를 한 번에 처리 (`--dry-run` 지원).
  - **Cloudflare Access Zero Trust JWT**: Go 표준 라이브러리만으로 `CF-Access-Jwt-Assertion` / `CF_Authorization` 검증 (RS/ES 256/384/512 + JWKS 자동 캐시/회전). 선택/필수 모드 지원.
  - **`CFmcp tunnel status`**: 로컬 `cloudflared`의 `/ready`와 HA 연결 수를 점검하고, 로그 및 JSONL 감사 로그에 실제 `CF-Ray`, 클라이언트 IP, 국가, Access 신원을 기록합니다.
- **Cloudflare 100초 타임아웃 우회**: 비동기 백그라운드 작업 도구(`start_task` / `task_status` / `list_tasks` / `stop_task`)와 페이지네이션 로그 조회로 장시간 빌드·테스트·다운로드가 끊기지 않습니다.
- **실용적인 계층형 보안**:
  - 권한 모드: `--mode readonly | workspace | full`
  - 독립된 읽기 전용 토큰 `READONLY_TOKEN` (`full` 모드에서도 읽기 도구만 허용)
  - 선택형 `ALLOW_COMMANDS` / `DENY_PATTERNS` 가드 + 비식별화 JSONL 감사 로그 (명령 인자, 파일 내용, 토큰 미기록)
  - Go `os.Root` 워크스페이스 격리로 경로 탈출 및 심볼릭 링크 우회 차단
- **간편한 설치와 운영**: `CFmcp init`으로 `.env`와 고엔트로피 토큰 생성, `CFmcp service install`로 자동 시작(`systemd` / Windows 작업 스케줄러 / `launchd`, `runit` 호환) 등록. Windows에서 `cmd.exe /d /c` 및 `shell="powershell"` 지원.

---

### AI 에이전트 자동 배포 (권장)

Antigravity / Claude Code / Codex / Cursor 등 터미널 또는 브라우저 제어 기능을 갖춘 AI를 사용 중이라면, 브라우저에서 **Cloudflare**와 **Gemini**에 먼저 로그인한 뒤 아래 문구를 그대로 붙여넣으세요:

```text
이 머신(또는 지정한 SSH 호스트)에 https://github.com/Syntheticlight/CFmcp 를 배포하고, 로그인된 Cloudflare 브라우저를 이용해 Tunnel 라우팅과 자동 시작 서비스를 설정해 주세요. 이어서 Gemini(https://gemini.google.com/customize/connectors?hl=en → Create custom app)에 연결하고 읽기 전용 연결 테스트까지 완료해 주세요.
```

> 도메인 없이 `--quick-tunnel`을 사용할 경우 `PATH`에 `cloudflared`가 설치되어 있어야 합니다 (Windows: `winget install Cloudflare.cloudflared` / macOS: `brew install cloudflared`).

---

### 1분 빠른 시작

#### 1. 한 줄 설치 (SHA-256 자동 검증)

**Linux / macOS:**
```bash
curl -fsSL https://raw.githubusercontent.com/Syntheticlight/CFmcp/main/scripts/install.sh | sh
```
> 참고: Android Termux에서도 동일한 `install.sh` 스크립트를 사용할 수 있습니다.

**Windows PowerShell:**
```powershell
irm https://raw.githubusercontent.com/Syntheticlight/CFmcp/main/scripts/install.ps1 | iex
```

#### 2. 설정 초기화
```bash
CFmcp init --domain mcp.example.com --with-readonly-token
```
`.env`(`0600` 권한), 64자리 랜덤 `AUTH_TOKEN`, `workspace/`를 생성하고 클라이언트 연결 URL 형식을 출력합니다.

#### 3. Cloudflare Tunnel 연결 (택 1)

**방법 A: 도메인 없이 즉시 체험**
```bash
CFmcp --quick-tunnel
```

**방법 B: 고정 도메인 자동 연결 (권장)**
```bash
export CF_API_TOKEN="본인의 API Token (Tunnel Edit + DNS Edit 권한)"
CFmcp cf-setup --hostname mcp.example.com --service http://127.0.0.1:2232 --dry-run
CFmcp cf-setup --hostname mcp.example.com --service http://127.0.0.1:2232
```

#### 4. 자동 시작 서비스 등록
```bash
CFmcp service install --dry-run   # 미리보기
CFmcp service install           # Linux systemd / Windows 작업 스케줄러 / macOS launchd (runit 호환)
```

#### 5. Docker Compose (`cloudflared` sidecar 포함)
```bash
cp .env.example .env  # AUTH_TOKEN 입력
docker compose up -d
```

---

### AI 클라이언트 연결

#### Gemini Connected Apps (중요: 영어 UI URL 사용)
> 현재 한국어/중국어 등 비영어 Gemini UI에서는 커스텀 커넥터 버튼이 숨겨질 수 있습니다. URL 끝에 `?hl=en`을 붙여 접속하세요:
1. `https://gemini.google.com/customize/connectors?hl=en` 열기
2. **Create custom app** 클릭
3. `https://<도메인>/mcp/<AUTH_TOKEN>` 입력 (여러 노드를 구분하려면 `.env`에서 `SERVER_NAME=CFmcp-NodeA` 설정)
4. **Next** → 신뢰 확인 체크 → **Connect**
5. 새 대화에서 `@`를 입력해 연결한 노드를 호출합니다.

#### ChatGPT Web / Claude / Cursor
- **URL 경로 모드 (SSE)**: `https://<도메인>/mcp/<AUTH_TOKEN>/sse`
- **Header 모드 (권장)**: URL `https://<도메인>/mcp`, Header `Authorization: Bearer <AUTH_TOKEN>` 또는 `X-API-Key: <AUTH_TOKEN>`

---

### 내장 도구 목록 (총 14개 · MCP Annotations & `outputSchema` 지원)

| 도구명 | 권한 | 유형 | 설명 |
| :--- | :--- | :--- | :--- |
| `read_file` | `readonly`+ | 읽기 | 워크스페이스 파일 읽기 (최대 10MB, `start_line` / `end_line` 지원) |
| `list_dir` | `readonly`+ | 읽기 | 디렉터리 목록 (폴더 우선, 알파벳순, 최대 2000개) |
| `search_files` | `readonly`+ | 읽기 | glob/부분 일치 파일 검색 (`.git`, `node_modules`, 심볼릭 링크 제외) |
| `grep_text` | `readonly`+ | 읽기 | 문자열/정규식 검색 (바이너리 및 2MB 초과 파일 제외) |
| `system_status` / `system_info` | `readonly`+ | 읽기 | 노드명, 호스트명, 권한 모드, CF Access 상태, CPU/메모리/가동 시간 |
| `check_update` | `readonly`+ | 읽기 | GitHub 최신 릴리스 확인 |
| `task_status` / `list_tasks` | `readonly`+ | 읽기 | 백그라운드 비동기 작업 상태 및 페이지네이션 출력 조회 |
| `write_file` | `workspace`+ | 쓰기 | 워크스페이스 파일 작성 및 덮어쓰기 |
| `edit_file` | `workspace`+ | 쓰기 | 정밀 부분 치환 (기본 유일 일치 요구, 토큰 절약 및 오수정 방지) |
| `execute_command` | `full` | 쓰기 | 동기 명령 실행 (Windows GB18030→UTF-8, `cmd /d /c`, `powershell` 지원) |
| `start_task` | `full` | 쓰기 | 백그라운드 장기 작업 실행 (Cloudflare 100초 제한 우회) |
| `stop_task` | `full` | 쓰기 | 백그라운드 작업 및 하위 프로세스 트리 종료 |

### 선언형 커스텀 도구 레시피 (`tools.yaml`)

`.env`에 `TOOLS_CONFIG=./tools.yaml`만 설정하면(예시: [../tools.example.yaml](../tools.example.yaml)) 자주 쓰는 운영 명령을 정규식 검증이 적용된 안전한 MCP 도구로 노출할 수 있습니다. 기본적으로 셸 메타문자(`; | & \` $ ( ) < >`) 삽입을 차단하므로 위험한 `execute_command`를 열지 않아도 됩니다.

---

### 라이선스

[MIT License](../LICENSE) © 2026 Syntheticlight
