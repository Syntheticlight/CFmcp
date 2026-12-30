# CFmcp — Serveur MCP Distant Natif pour Cloudflare Tunnel

[![CI](https://github.com/Syntheticlight/CFmcp/actions/workflows/ci.yml/badge.svg)](https://github.com/Syntheticlight/CFmcp/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/Syntheticlight/CFmcp)](https://github.com/Syntheticlight/CFmcp/releases)
[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go&logoColor=white)](../go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](../LICENSE)

> **Un binaire Go unique de ~10 Mo, natif pour Cloudflare Tunnel & Zero Trust — connectez Gemini, ChatGPT ou Claude à vos serveurs Linux, PC Windows, macOS ou hôtes Docker en 30 secondes.**

<p align="center">
  <a href="../README.md#中文文档">简体中文</a> |
  <a href="./README.zh-TW.md">繁體中文</a> |
  <a href="../README.md#english-documentation">English</a> |
  <a href="./README.ja.md">日本語</a> |
  <a href="./README.ko.md">한국어</a> |
  <a href="./README.es.md">Español</a> |
  <strong>Français</strong> |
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

### Plateformes Supportées (Par Popularité)

| Rang | Plateforme | Arch / Format | Démarrage auto | Notes |
| :--- | :--- | :--- | :--- | :--- |
| 1 | **Serveurs Linux / VPS / Cloud** | `linux/amd64`, `linux/arm64` | `systemd` | Cible principale, empreinte mémoire minimale |
| 2 | **Windows Bureau / Serveur** | `windows/amd64` | Planificateur de tâches | Décodage UTF-8 GB18030 & support PowerShell |
| 3 | **macOS (Apple Silicon / Intel)** | `darwin/arm64`, `darwin/amd64` | `launchd` | Binaire statique unique sans dépendances |
| 4 | **Docker / NAS** | Docker Compose | sidecar `cloudflared` | Pile isolée en une commande |
| 5 | **Raspberry Pi / Mini-PC ARM / Android Termux** | `linux/arm64`, `android/arm64` | `systemd` / `runit` | Support léger optionnel |

### Points Forts

- **Ultra léger, zéro dépendance** : binaire Go statique (~10–15 Mo de RAM), bien plus sobre que Node.js ou Python.
- **Intégration native Cloudflare** :
  - **`CFmcp --quick-tunnel`** : tunnel temporaire `*.trycloudflare.com` en 30 secondes sans domaine.
  - **`CFmcp cf-setup`** : fusionne automatiquement les règles ingress du tunnel et crée/met à jour le CNAME DNS proxied via Cloudflare API v4 (`--dry-run` disponible).
  - **Cloudflare Access Zero Trust JWT** : vérification RSA/ECDSA JWKS en bibliothèque standard (`CF-Access-Jwt-Assertion` / `CF_Authorization`), mode optionnel ou requis.
  - **`CFmcp tunnel status`** : sonde `/ready` et les connexions HA de `cloudflared` ; les journaux et audits JSONL incluent `CF-Ray`, IP réelle, pays et identité Access.
- **Contourne le timeout Cloudflare de 100 s** : tâches asynchrones (`start_task` / `task_status` / `list_tasks` / `stop_task`) avec sortie paginée pour les compilations et tests longs.
- **Sécurité par niveaux** : `--mode readonly | workspace | full`, `READONLY_TOKEN` dédié, `ALLOW_COMMANDS` / `DENY_PATTERNS`, journal d'audit JSONL expurgé, confinement `os.Root` et comparaison SHA-256 à temps constant.

---

### Déploiement Automatique via Agent IA (Recommandé)

Connectez-vous à **Cloudflare** et **Gemini** dans votre navigateur, puis collez ce prompt dans Antigravity, Claude Code, Codex ou Cursor :

```text
Déploie https://github.com/Syntheticlight/CFmcp sur cette machine (ou sur l'hôte SSH indiqué), configure une route Cloudflare Tunnel et un service de démarrage automatique à l'aide de mon navigateur connecté à Cloudflare, ajoute-le dans Gemini (https://gemini.google.com/customize/connectors?hl=en -> Create custom app), puis exécute un test de connectivité en lecture seule.
```

> Pour `--quick-tunnel` sans domaine, `cloudflared` doit être présent dans le `PATH` (`winget install Cloudflare.cloudflared` sur Windows, `brew install cloudflared` sur macOS).

---

### Démarrage Rapide en 1 Minute

#### 1. Installation en une ligne (vérifiée par SHA-256)

**Linux / macOS :**
```bash
curl -fsSL https://raw.githubusercontent.com/Syntheticlight/CFmcp/main/scripts/install.sh | sh
```
> Note : Android Termux utilise également ce même script `install.sh`.

**Windows PowerShell :**
```powershell
irm https://raw.githubusercontent.com/Syntheticlight/CFmcp/main/scripts/install.ps1 | iex
```

#### 2. Générer la configuration
```bash
CFmcp init --domain mcp.example.com --with-readonly-token
```

#### 3. Connecter Cloudflare Tunnel
```bash
# Option A : essai instantané sans domaine
CFmcp --quick-tunnel

# Option B : domaine permanent automatisé (recommandé)
export CF_API_TOKEN="votre API Token (Tunnel Edit + DNS Edit)"
CFmcp cf-setup --hostname mcp.example.com --service http://127.0.0.1:2232 --dry-run
CFmcp cf-setup --hostname mcp.example.com --service http://127.0.0.1:2232
```

#### 4. Installer le service de démarrage automatique
```bash
CFmcp service install --dry-run
CFmcp service install           # Linux systemd / Windows / macOS launchd (compatible runit)
```

#### 5. Docker Compose (avec sidecar `cloudflared`)
```bash
cp .env.example .env  # renseignez AUTH_TOKEN
docker compose up -d
```

---

### Connecter les Clients IA

#### Gemini Connected Apps (Important : URL en anglais)
> Si l'interface Gemini dans votre langue masque l'ajout d'applications personnalisées, utilisez `?hl=en` :
1. Ouvrez `https://gemini.google.com/customize/connectors?hl=en`
2. Cliquez sur **Create custom app**
3. Saisissez `https://<votre-domaine>/mcp/<AUTH_TOKEN>` (définissez `SERVER_NAME` dans `.env` pour différencier plusieurs machines)
4. Cliquez sur **Next** → confirmez → **Connect**
5. Utilisez `@` dans une nouvelle conversation pour appeler votre machine.

#### ChatGPT Web / Claude / Cursor
- **Mode URL (SSE)** : `https://<votre-domaine>/mcp/<AUTH_TOKEN>/sse`
- **Mode Header (recommandé)** : URL `https://<votre-domaine>/mcp` avec `Authorization: Bearer <AUTH_TOKEN>` ou `X-API-Key: <AUTH_TOKEN>`

---

### Outils Intégrés (14 au total, avec Annotations & `outputSchema`)

| Outil | Mode | Rôle | Description |
| :--- | :--- | :--- | :--- |
| `read_file` | `readonly`+ | Lecture | Lit un fichier du workspace (max 10 Mo, `start_line` / `end_line`) |
| `list_dir` | `readonly`+ | Lecture | Liste un répertoire (dossiers en premier, max 2000 entrées) |
| `search_files` | `readonly`+ | Lecture | Recherche par glob ou sous-chaîne (ignore `.git`, `node_modules`, symlinks) |
| `grep_text` | `readonly`+ | Lecture | Recherche littérale ou regex (ignore binaires et >2 Mo) |
| `system_status` / `system_info` | `readonly`+ | Lecture | Nom du nœud, hôte, mode, statut CF Access, CPU/RAM/uptime |
| `check_update` | `readonly`+ | Lecture | Vérifie la dernière version sur GitHub |
| `task_status` / `list_tasks` | `readonly`+ | Lecture | État et logs paginés des tâches asynchrones |
| `write_file` | `workspace`+ | Écriture | Crée ou remplace un fichier du workspace |
| `edit_file` | `workspace`+ | Écriture | Remplacement local ciblé (correspondance unique par défaut) |
| `execute_command` | `full` | Écriture | Commande synchrone (`cmd /d /c` / `powershell` et UTF-8 sous Windows) |
| `start_task` | `full` | Écriture | Lance une tâche longue en arrière-plan (évite le timeout de 100 s de CF) |
| `stop_task` | `full` | Écriture | Arrête une tâche asynchrone et ses sous-processus |

### Recettes d'Outils Déclaratives (`tools.yaml`)

Définissez `TOOLS_CONFIG=./tools.yaml` dans `.env` (voir [../tools.example.yaml](../tools.example.yaml)) pour exposer des commandes sécurisées validées par regex sans autoriser les métacaractères shell (`; | & \` $ ( ) < >`) ni activer `execute_command`.

---

### Licence

[MIT License](../LICENSE) © 2026 Syntheticlight
