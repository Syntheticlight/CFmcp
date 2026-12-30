# CFmcp — Nativer Remote-MCP-Server für Cloudflare Tunnel

[![CI](https://github.com/Syntheticlight/CFmcp/actions/workflows/ci.yml/badge.svg)](https://github.com/Syntheticlight/CFmcp/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/Syntheticlight/CFmcp)](https://github.com/Syntheticlight/CFmcp/releases)
[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go&logoColor=white)](../go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](../LICENSE)

> **Ein ~10 MB großes einzelnes Go-Binary, nativ für Cloudflare Tunnel & Zero Trust — verbinde Gemini, ChatGPT oder Claude in 30 Sekunden sicher mit deinen Linux-Servern, Windows-PCs, macOS- oder Docker-Hosts.**

<p align="center">
  <a href="../README.md#中文文档">简体中文</a> |
  <a href="./README.zh-TW.md">繁體中文</a> |
  <a href="../README.md#english-documentation">English</a> |
  <a href="./README.ja.md">日本語</a> |
  <a href="./README.ko.md">한국어</a> |
  <a href="./README.es.md">Español</a> |
  <a href="./README.fr.md">Français</a> |
  <strong>Deutsch</strong>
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

### Unterstützte Plattformen (Nach Verbreitung)

| Rang | Plattform | Architektur / Format | Autostart | Hinweise |
| :--- | :--- | :--- | :--- | :--- |
| 1 | **Linux-Server / VPS / Cloud** | `linux/amd64`, `linux/arm64` | `systemd` | Hauptziel, minimaler RAM-Verbrauch |
| 2 | **Windows Desktop / Server** | `windows/amd64` | Aufgabenplanung | GB18030→UTF-8 Dekodierung & PowerShell-Support |
| 3 | **macOS (Apple Silicon / Intel)** | `darwin/arm64`, `darwin/amd64` | `launchd` | Statisches Einzel-Binary ohne Abhängigkeiten |
| 4 | **Docker / NAS** | Docker Compose | `cloudflared` sidecar | Isolierter Stack mit einem Befehl |
| 5 | **Raspberry Pi / ARM-Mini-PCs / Android Termux** | `linux/arm64`, `android/arm64` | `systemd` / `runit` | Optionale leichtgewichtige Unterstützung |

### Highlights

- **Extrem leichtgewichtig, keine Laufzeitabhängigkeiten**: statisches Go-Binary (~10–15 MB RAM) statt aufgeblähter Node.js-/Python-Stacks.
- **Native Cloudflare-Integration**:
  - **`CFmcp --quick-tunnel`**: temporärer `*.trycloudflare.com`-Tunnel in 30 Sekunden ohne eigene Domain.
  - **`CFmcp cf-setup`**: fügt Tunnel-Ingress-Regeln über die Cloudflare API v4 hinzu (bestehende Routen bleiben erhalten) und erstellt/aktualisiert den Proxied-DNS-CNAME (`--dry-run` verfügbar).
  - **Cloudflare Access Zero Trust JWT**: RSA/ECDSA-JWKS-Verifikation nur mit Go-Standardbibliothek (`CF-Access-Jwt-Assertion` / `CF_Authorization`), optional oder erzwingend.
  - **`CFmcp tunnel status`**: prüft `/ready` und HA-Verbindungen des lokalen `cloudflared`; Logs und JSONL-Audit erfassen `CF-Ray`, echte Client-IP, Land und Access-Identität.
- **Umgeht das 100-Sekunden-Limit von Cloudflare**: asynchrone Hintergrundaufgaben (`start_task` / `task_status` / `list_tasks` / `stop_task`) mit paginierter Ausgabe für lange Builds und Tests.
- **Abgestufte Sicherheit**: `--mode readonly | workspace | full`, separates `READONLY_TOKEN`, `ALLOW_COMMANDS` / `DENY_PATTERNS`, bereinigte JSONL-Audit-Logs, `os.Root`-Abschottung und konstante SHA-256-Token-Vergleiche.

---

### Automatisches Deployment per KI-Agent (Empfohlen)

Melde dich im Browser bei **Cloudflare** und **Gemini** an und füge diesen Prompt in Antigravity, Claude Code, Codex oder Cursor ein:

```text
Installiere https://github.com/Syntheticlight/CFmcp auf diesem Rechner (oder dem angegebenen SSH-Host), richte mit meinem eingeloggten Cloudflare-Browser eine Tunnel-Route sowie den Autostart-Dienst ein, verbinde den Server in Gemini (https://gemini.google.com/customize/connectors?hl=en -> Create custom app) und führe einen schreibgeschützten Verbindungstest aus.
```

> Für `--quick-tunnel` ohne eigene Domain muss `cloudflared` im `PATH` liegen (`winget install Cloudflare.cloudflared` unter Windows, `brew install cloudflared` unter macOS).

---

### Schnellstart in 1 Minute

#### 1. Einzeiler-Installation (SHA-256-verifiziert)

**Linux / macOS:**
```bash
curl -fsSL https://raw.githubusercontent.com/Syntheticlight/CFmcp/main/scripts/install.sh | sh
```
> Hinweis: Android Termux nutzt dasselbe `install.sh`-Skript.

**Windows PowerShell:**
```powershell
irm https://raw.githubusercontent.com/Syntheticlight/CFmcp/main/scripts/install.ps1 | iex
```

#### 2. Konfiguration initialisieren
```bash
CFmcp init --domain mcp.example.com --with-readonly-token
```

#### 3. Mit Cloudflare Tunnel verbinden
```bash
# Option A: sofort testen ohne Domain
CFmcp --quick-tunnel

# Option B: feste Domain automatisch einrichten (empfohlen)
export CF_API_TOKEN="dein API Token (Tunnel Edit + DNS Edit)"
CFmcp cf-setup --hostname mcp.example.com --service http://127.0.0.1:2232 --dry-run
CFmcp cf-setup --hostname mcp.example.com --service http://127.0.0.1:2232
```

#### 4. Autostart-Dienst einrichten
```bash
CFmcp service install --dry-run
CFmcp service install           # Linux systemd / Windows / macOS launchd (runit-kompatibel)
```

#### 5. Docker Compose (mit `cloudflared`-Sidecar)
```bash
cp .env.example .env  # AUTH_TOKEN eintragen
docker compose up -d
```

---

### KI-Clients Verbinden

#### Gemini Connected Apps (Wichtig: Englische URL öffnen)
> Wenn die lokalisierte Gemini-Oberfläche benutzerdefinierte Apps ausblendet, hänge `?hl=en` an:
1. Öffne `https://gemini.google.com/customize/connectors?hl=en`
2. Klicke auf **Create custom app**
3. Gib `https://<deine-domain>/mcp/<AUTH_TOKEN>` ein (nutze `SERVER_NAME` in `.env`, um mehrere Nodes zu unterscheiden)
4. Klicke auf **Next** → bestätigen → **Connect**
5. Rufe das Gerät im Chat über `@` auf.

#### ChatGPT Web / Claude / Cursor
- **URL-Pfad-Modus (SSE)**: `https://<deine-domain>/mcp/<AUTH_TOKEN>/sse`
- **Header-Modus (empfohlen)**: URL `https://<deine-domain>/mcp` mit `Authorization: Bearer <AUTH_TOKEN>` oder `X-API-Key: <AUTH_TOKEN>`

---

### Integrierte Tools (14 Stück, mit Annotations & `outputSchema`)

| Tool | Modus | Typ | Beschreibung |
| :--- | :--- | :--- | :--- |
| `read_file` | `readonly`+ | Lesen | Liest Workspace-Dateien (max. 10 MB, `start_line` / `end_line`) |
| `list_dir` | `readonly`+ | Lesen | Verzeichnisliste (Ordner zuerst, max. 2000 Einträge) |
| `search_files` | `readonly`+ | Lesen | Sucht per Glob/Teilstring (überspringt `.git`, `node_modules`, Symlinks) |
| `grep_text` | `readonly`+ | Lesen | Literal-/Regex-Suche (überspringt Binärdateien und >2 MB) |
| `system_status` / `system_info` | `readonly`+ | Lesen | Node-Name, Hostname, Modus, CF-Access-Status, CPU/RAM/Uptime |
| `check_update` | `readonly`+ | Lesen | Prüft auf das neueste GitHub-Release |
| `task_status` / `list_tasks` | `readonly`+ | Lesen | Status und paginierte Ausgabe asynchroner Tasks |
| `write_file` | `workspace`+ | Schreiben | Erstellt oder überschreibt Dateien im Workspace |
| `edit_file` | `workspace`+ | Schreiben | Präzise Teilersetzung (standardmäßig eindeutiger Treffer) |
| `execute_command` | `full` | Schreiben | Synchrone Ausführung (`cmd /d /c` / `powershell` & UTF-8 unter Windows) |
| `start_task` | `full` | Schreiben | Startet lange Tasks asynchron (umgeht das 100s-Limit von CF) |
| `stop_task` | `full` | Schreiben | Beendet eine Hintergrundaufgabe samt Kindprozessen |

### Deklarative Tool-Rezepte (`tools.yaml`)

Setze `TOOLS_CONFIG=./tools.yaml` in `.env` (siehe [../tools.example.yaml](../tools.example.yaml)), um sichere, per Regex validierte Befehle ohne Shell-Metazeichen (`; | & \` $ ( ) < >`) und ohne offenes `execute_command` bereitzustellen.

---

### Lizenz

[MIT License](../LICENSE) © 2026 Syntheticlight
