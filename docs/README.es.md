# CFmcp — Servidor MCP Remoto Nativo para Cloudflare Tunnel

[![CI](https://github.com/Syntheticlight/CFmcp/actions/workflows/ci.yml/badge.svg)](https://github.com/Syntheticlight/CFmcp/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/Syntheticlight/CFmcp)](https://github.com/Syntheticlight/CFmcp/releases)
[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go&logoColor=white)](../go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](../LICENSE)

> **Binario único de Go de ~10 MB, nativo para Cloudflare Tunnel y Zero Trust — conecta Gemini, ChatGPT o Claude a tus servidores Linux, PCs Windows, macOS o hosts Docker en 30 segundos.**

<p align="center">
  <a href="../README.md#中文文档">简体中文</a> |
  <a href="./README.zh-TW.md">繁體中文</a> |
  <a href="../README.md#english-documentation">English</a> |
  <a href="./README.ja.md">日本語</a> |
  <a href="./README.ko.md">한국어</a> |
  <strong>Español</strong> |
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

### Plataformas Soportadas (Por Popularidad)

| Orden | Plataforma | Arquitectura / Formato | Inicio automático | Notas |
| :--- | :--- | :--- | :--- | :--- |
| 1 | **Servidores Linux / VPS / Cloud** | `linux/amd64`, `linux/arm64` | `systemd` | Objetivo principal, consumo mínimo de RAM |
| 2 | **Windows Escritorio / Servidor** | `windows/amd64` | Programador de tareas | Decodificación UTF-8 GB18030 y soporte PowerShell |
| 3 | **macOS (Apple Silicon / Intel)** | `darwin/arm64`, `darwin/amd64` | `launchd` | Binario estático sin dependencias |
| 4 | **Docker / NAS** | Docker Compose | sidecar `cloudflared` | Stack aislado en un comando |
| 5 | **Raspberry Pi / Mini-PC ARM / Android Termux** | `linux/arm64`, `android/arm64` | `systemd` / `runit` | Soporte ligero opcional |

### Puntos Clave

- **Ultra ligero y sin dependencias**: binario estático de Go (~10–15 MB de RAM), ideal para ejecutarse 24/7 sin el peso de Node.js o Python.
- **Integración nativa con Cloudflare**:
  - **`CFmcp --quick-tunnel`**: túnel temporal `*.trycloudflare.com` en 30 segundos sin necesitar dominio.
  - **`CFmcp cf-setup`**: configura automáticamente el ingress del túnel (preservando tus rutas existentes) y el registro DNS CNAME proxied mediante Cloudflare API v4 (`--dry-run` incluido).
  - **Cloudflare Access Zero Trust JWT**: verificación RSA/ECDSA JWKS en biblioteca estándar (`CF-Access-Jwt-Assertion` / `CF_Authorization`) en modo opcional u obligatorio.
  - **`CFmcp tunnel status`**: verifica `/ready` y las conexiones HA locales de `cloudflared`; los registros y la auditoría JSONL incluyen `CF-Ray`, IP real, país e identidad Access.
- **Supera el límite de 100 s de Cloudflare**: tareas asíncronas en segundo plano (`start_task` / `task_status` / `list_tasks` / `stop_task`) con salida paginada para compilaciones y pruebas largas.
- **Seguridad práctica por capas**: `--mode readonly | workspace | full`, `READONLY_TOKEN` independiente, `ALLOW_COMMANDS` / `DENY_PATTERNS`, auditoría JSONL redactada, aislamiento con `os.Root` y comparación SHA-256 en tiempo constante.

---

### Despliegue Automático con Agente IA (Recomendado)

Inicia sesión en **Cloudflare** y **Gemini** en tu navegador, y pega este mensaje en Antigravity, Claude Code, Codex o Cursor:

```text
Despliega https://github.com/Syntheticlight/CFmcp en esta máquina (o en el host SSH que te indique), configura la ruta de Cloudflare Tunnel y el servicio de inicio automático usando mi navegador autenticado, conéctalo en Gemini (https://gemini.google.com/customize/connectors?hl=en -> Create custom app) y ejecuta una verificación de conectividad de solo lectura.
```

> Para `--quick-tunnel` sin dominio necesitas `cloudflared` en tu `PATH` (`winget install Cloudflare.cloudflared` en Windows, `brew install cloudflared` en macOS).

---

### Inicio Rápido en 1 Minuto

#### 1. Instalación en una línea (con verificación SHA-256)

**Linux / macOS:**
```bash
curl -fsSL https://raw.githubusercontent.com/Syntheticlight/CFmcp/main/scripts/install.sh | sh
```
> Nota: Android Termux también utiliza el mismo script `install.sh`.

**Windows PowerShell:**
```powershell
irm https://raw.githubusercontent.com/Syntheticlight/CFmcp/main/scripts/install.ps1 | iex
```

#### 2. Inicializar configuración
```bash
CFmcp init --domain mcp.example.com --with-readonly-token
```

#### 3. Conectar Cloudflare Tunnel
```bash
# Opción A: prueba rápida sin dominio
CFmcp --quick-tunnel

# Opción B: dominio propio automático (recomendado)
export CF_API_TOKEN="tu API Token (permisos Tunnel Edit + DNS Edit)"
CFmcp cf-setup --hostname mcp.example.com --service http://127.0.0.1:2232 --dry-run
CFmcp cf-setup --hostname mcp.example.com --service http://127.0.0.1:2232
```

#### 4. Instalar servicio de inicio automático
```bash
CFmcp service install --dry-run
CFmcp service install           # Linux systemd / Windows / macOS launchd (compatible con runit)
```

#### 5. Docker Compose (con sidecar `cloudflared`)
```bash
cp .env.example .env  # añade AUTH_TOKEN
docker compose up -d
```

---

### Conectar Clientes de IA

#### Gemini Connected Apps (Importante: usa la URL en inglés)
> Si la interfaz de Gemini en tu idioma oculta el botón de aplicaciones personalizadas, añade `?hl=en`:
1. Abre `https://gemini.google.com/customize/connectors?hl=en`
2. Pulsa **Create custom app**
3. Introduce `https://<tu-dominio>/mcp/<AUTH_TOKEN>` (usa `SERVER_NAME` en `.env` para distinguir múltiples nodos)
4. Pulsa **Next** → confirma → **Connect**
5. Menciona el nodo con `@` en un chat nuevo.

#### ChatGPT Web / Claude / Cursor
- **Modo ruta URL (SSE)**: `https://<tu-dominio>/mcp/<AUTH_TOKEN>/sse`
- **Modo Header (recomendado)**: URL `https://<tu-dominio>/mcp` con `Authorization: Bearer <AUTH_TOKEN>` o `X-API-Key: <AUTH_TOKEN>`

---

### Herramientas Integradas (14 en total, con Annotations y `outputSchema`)

| Herramienta | Modo | Rol | Descripción |
| :--- | :--- | :--- | :--- |
| `read_file` | `readonly`+ | Lectura | Lee archivos del workspace (límite 10 MB, soporta `start_line` / `end_line`) |
| `list_dir` | `readonly`+ | Lectura | Lista directorios (carpetas primero, hasta 2000 elementos) |
| `search_files` | `readonly`+ | Lectura | Busca archivos por glob o subcadena (omite `.git`, `node_modules`, symlinks) |
| `grep_text` | `readonly`+ | Lectura | Busca texto literal o regex (omite binarios y archivos >2 MB) |
| `system_status` / `system_info` | `readonly`+ | Lectura | Nombre de nodo, host, modo, estado CF Access, CPU/RAM/uptime |
| `check_update` | `readonly`+ | Lectura | Comprueba la última release en GitHub |
| `task_status` / `list_tasks` | `readonly`+ | Lectura | Estado y salida paginada de tareas asíncronas |
| `write_file` | `workspace`+ | Escritura | Crea o sobrescribe archivos en el workspace |
| `edit_file` | `workspace`+ | Escritura | Reemplazo parcial preciso (coincidencia única por defecto) |
| `execute_command` | `full` | Escritura | Ejecución síncrona (`cmd /d /c` / `powershell` y UTF-8 en Windows) |
| `start_task` | `full` | Escritura | Ejecuta tareas largas en segundo plano (evita el timeout de 100 s de CF) |
| `stop_task` | `full` | Escritura | Detiene una tarea asíncrona y sus procesos hijos |

### Recetas Declarativas de Herramientas (`tools.yaml`)

Configura `TOOLS_CONFIG=./tools.yaml` en `.env` (ver [../tools.example.yaml](../tools.example.yaml)) para exponer comandos seguros validados por regex sin permitir metacaracteres de shell (`; | & \` $ ( ) < >`) ni abrir `execute_command`.

---

### Licencia

[MIT License](../LICENSE) © 2026 Syntheticlight
