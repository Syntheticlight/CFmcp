#!/usr/bin/env bash

# ==============================================================================
# CFmcp Background Daemon & Cloudflare Tunnel Supervisor
# Supports: Linux Servers / VPS, macOS, ARM devices (Raspberry Pi / Termux)
# ==============================================================================

set -e

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"

# Function to load/reload .env dynamically
load_env() {
    if [ -f "${ROOT_DIR}/.env" ]; then
        set -a
        . "${ROOT_DIR}/.env"
        set +a
    fi
}

load_env

HOST="${HOST:-}"
PORT="${PORT:-2232}"
SERVER_NAME="${SERVER_NAME:-CFmcp}"
AUTH_TOKEN="${AUTH_TOKEN:-}"
READONLY_TOKEN="${READONLY_TOKEN:-}"
CF_ACCESS_TEAM_DOMAIN="${CF_ACCESS_TEAM_DOMAIN:-}"
CF_ACCESS_AUD="${CF_ACCESS_AUD:-}"
WORKSPACE_PATH="${WORKSPACE_PATH:-${ROOT_DIR}/workspace}"
EXEC_TIMEOUT="${EXEC_TIMEOUT:-120}"

if [ -z "${AUTH_TOKEN}" ] && [ -z "${READONLY_TOKEN}" ] && { [ -z "${CF_ACCESS_TEAM_DOMAIN}" ] || [ -z "${CF_ACCESS_AUD}" ]; }; then
    echo "[ERROR] Configure AUTH_TOKEN, READONLY_TOKEN, or Cloudflare Access (CF_ACCESS_TEAM_DOMAIN + CF_ACCESS_AUD) in .env or environment."
    exit 1
fi

mkdir -p "${WORKSPACE_PATH}"

BINARY="${ROOT_DIR}/build/CFmcp"
if [ ! -f "${BINARY}" ]; then
    if [ -f "${ROOT_DIR}/build/CFmcp-linux-amd64" ]; then
        BINARY="${ROOT_DIR}/build/CFmcp-linux-amd64"
    elif [ -f "${ROOT_DIR}/build/CFmcp-linux-arm64" ]; then
        BINARY="${ROOT_DIR}/build/CFmcp-linux-arm64"
    elif [ -f "${ROOT_DIR}/build/CFmcp-darwin-arm64" ]; then
        BINARY="${ROOT_DIR}/build/CFmcp-darwin-arm64"
    elif [ -f "${ROOT_DIR}/build/CFmcp-darwin-amd64" ]; then
        BINARY="${ROOT_DIR}/build/CFmcp-darwin-amd64"
    elif [ -f "${ROOT_DIR}/build/CFmcp-android-arm64" ]; then
        BINARY="${ROOT_DIR}/build/CFmcp-android-arm64"
    fi
fi

if [ ! -f "${BINARY}" ]; then
    echo "[ERROR] Binary not found at ${BINARY}. Please run 'make build' or 'make build-linux-arm64' first."
    exit 1
fi

chmod +x "${BINARY}"

# Android Termux Environment Setup & Wake Lock Check
if [ -n "${PREFIX}" ] && [ -d "${PREFIX}/bin" ]; then
    export PATH="${PREFIX}/bin:${PATH}"
elif [ -d "/data/data/com.termux/files/usr/bin" ]; then
    export PATH="/data/data/com.termux/files/usr/bin:${PATH}"
fi

LOG_FILE="${ROOT_DIR}/CFmcp.log"
PID_FILE="${ROOT_DIR}/CFmcp.pid"
SERVER_PID_FILE="${ROOT_DIR}/CFmcp.server.pid"
MAX_LOG_BYTES="${MAX_LOG_BYTES:-10485760}" # 10 MiB, keep one rotated copy

pid_matches() {
    local pid="${1:-}"
    local marker="${2:-}"
    [ -n "${pid}" ] || return 1
    kill -0 "${pid}" 2>/dev/null || return 1

    if command -v ps >/dev/null 2>&1; then
        local args
        args=$(ps -p "${pid}" -o args= 2>/dev/null || true)
        if [ -n "${args}" ]; then
            case "${args}" in
                *"${marker}"*) return 0 ;;
                *) return 1 ;;
            esac
        fi
    fi
    return 0
}

rotate_log_if_needed() {
    [ -f "${LOG_FILE}" ] || return 0
    LOG_SIZE=$(wc -c < "${LOG_FILE}" 2>/dev/null | tr -d " " || echo 0)
    if [ "${LOG_SIZE:-0}" -ge "${MAX_LOG_BYTES}" ]; then
        cp -f "${LOG_FILE}" "${LOG_FILE}.1" 2>/dev/null || true
        : > "${LOG_FILE}"
    fi
}

start_supervisor_loop() {
    local SERVER_PID=""

    cleanup_supervisor() {
        trap - INT TERM EXIT
        if [ -n "${SERVER_PID}" ] && pid_matches "${SERVER_PID}" "CFmcp"; then
            kill "${SERVER_PID}" 2>/dev/null || true
            wait "${SERVER_PID}" 2>/dev/null || true
        fi
        rm -f "${SERVER_PID_FILE}"

        if command -v termux-wake-unlock >/dev/null 2>&1; then
            termux-wake-unlock 2>/dev/null || true
        fi
    }

    trap 'cleanup_supervisor; exit 0' INT TERM
    trap cleanup_supervisor EXIT

    if command -v termux-wake-lock >/dev/null 2>&1; then
        echo "[INFO] Termux detected! Acquiring wake-lock to prevent CPU sleep..." >> "${LOG_FILE}"
        termux-wake-lock
    fi

    while true; do
        load_env
        echo "[INFO] Starting ${SERVER_NAME:-CFmcp} server instance at $(date)..." >> "${LOG_FILE}"

        rotate_log_if_needed
        "${BINARY}" \
            -host="${HOST:-}" \
            -port="${PORT:-2232}" \
            -name="${SERVER_NAME:-CFmcp}" \
            -workspace="${WORKSPACE_PATH:-${ROOT_DIR}/workspace}" \
            -timeout="${EXEC_TIMEOUT:-120}" >> "${LOG_FILE}" 2>&1 &
        SERVER_PID=$!
        echo "${SERVER_PID}" > "${SERVER_PID_FILE}"

        while kill -0 "${SERVER_PID}" 2>/dev/null; do
            sleep 60
            rotate_log_if_needed
        done
        wait "${SERVER_PID}" 2>/dev/null || true
        rm -f "${SERVER_PID_FILE}"
        SERVER_PID=""

        echo "[WARNING] Server crashed or stopped. Restarting in 3 seconds..." >> "${LOG_FILE}"
        sleep 3
    done
}

case "$1" in
    run-supervisor)
        start_supervisor_loop
        ;;
    start)
        if [ -f "${PID_FILE}" ]; then
            OLD_PID=$(cat "${PID_FILE}" 2>/dev/null || true)
            if [ -n "${OLD_PID}" ] && kill -0 "${OLD_PID}" 2>/dev/null; then
                echo "[INFO] CFmcp daemon supervisor is already running (PID: ${OLD_PID})."
                exit 0
            fi
        fi

        echo "=========================================================================="
        echo " Starting CFmcp Daemon Supervisor"
        echo " Name:      ${SERVER_NAME}"
        echo " Binary:    ${BINARY}"
        echo " Listen:    ${HOST}:${PORT}"
        echo " Workspace: ${WORKSPACE_PATH}"
        echo " Logs:      ${LOG_FILE}"
        echo "=========================================================================="

        nohup "${BASH_SOURCE[0]}" run-supervisor >/dev/null 2>&1 &
        SPID=$!
        echo "${SPID}" > "${PID_FILE}"
        echo "[SUCCESS] CFmcp daemon started in background (Supervisor PID: ${SPID})."
        ;;
    stop)
        if [ -f "${PID_FILE}" ]; then
            SPID=$(cat "${PID_FILE}" 2>/dev/null || true)
            if pid_matches "${SPID}" "daemon.sh run-supervisor"; then
                kill "${SPID}" 2>/dev/null || true
                for _ in 1 2 3 4 5 6 7 8 9 10; do
                    kill -0 "${SPID}" 2>/dev/null || break
                    sleep 0.2
                done
            fi
            rm -f "${PID_FILE}"
        fi

        if [ -f "${SERVER_PID_FILE}" ]; then
            SERVER_PID=$(cat "${SERVER_PID_FILE}" 2>/dev/null || true)
            if pid_matches "${SERVER_PID}" "CFmcp"; then
                kill "${SERVER_PID}" 2>/dev/null || true
            fi
            rm -f "${SERVER_PID_FILE}"
        fi

        if command -v termux-wake-unlock >/dev/null 2>&1; then
            echo "[INFO] Releasing Termux wake-lock..."
            termux-wake-unlock 2>/dev/null || true
        fi
        echo "[SUCCESS] CFmcp daemon stopped."
        ;;
    status)
        IS_RUNNING=false
        if [ -f "${PID_FILE}" ]; then
            SPID=$(cat "${PID_FILE}" 2>/dev/null || true)
            if pid_matches "${SPID}" "daemon.sh run-supervisor"; then
                IS_RUNNING=true
                echo "[STATUS] CFmcp Supervisor is RUNNING (PID: ${SPID})"
            fi
        fi

        if [ -f "${SERVER_PID_FILE}" ]; then
            SERVER_PID=$(cat "${SERVER_PID_FILE}" 2>/dev/null || true)
            if pid_matches "${SERVER_PID}" "CFmcp"; then
                IS_RUNNING=true
                echo "[STATUS] CFmcp Server is RUNNING (PID: ${SERVER_PID})"
            fi
        fi

        if [ "${IS_RUNNING}" = false ]; then
            echo "[STATUS] CFmcp is STOPPED"
        fi
        ;;
    cloudflared)
        if ! command -v cloudflared >/dev/null 2>&1; then
            echo "[ERROR] cloudflared is not installed. Install via: pkg install cloudflared / apt install cloudflared"
            exit 1
        fi
        echo "[INFO] Launching Cloudflare Quick Tunnel for port ${PORT}..."
        cloudflared tunnel --url "http://127.0.0.1:${PORT}"
        ;;
    update)
        echo "=========================================================================="
        echo " CFmcp Safe Open-Source Updater"
        echo "=========================================================================="
        ARCH=""
        if [ -n "${PREFIX}" ] || [ -d "/data/data/com.termux/files/usr/bin" ]; then
            ARCH="android-arm64"
        else
            UNAME_S=$(uname -s | tr '[:upper:]' '[:lower:]')
            UNAME_M=$(uname -m)
            case "${UNAME_S}/${UNAME_M}" in
                linux/x86_64|linux/amd64)   ARCH="linux-amd64" ;;
                linux/aarch64|linux/arm64)  ARCH="linux-arm64" ;;
                darwin/x86_64|darwin/amd64) ARCH="darwin-amd64" ;;
                darwin/arm64)               ARCH="darwin-arm64" ;;
                *) echo "[ERROR] Unsupported platform: ${UNAME_S}/${UNAME_M}"; exit 1 ;;
            esac
        fi

        TARGET_ASSET="CFmcp-${ARCH}"
        DOWNLOAD_URL="https://github.com/Syntheticlight/CFmcp/releases/latest/download/${TARGET_ASSET}"
        TMP_FILE="${ROOT_DIR}/build/${TARGET_ASSET}.tmp"

        echo "[INFO] Platform/Architecture: ${ARCH}"
        echo "[INFO] Downloading latest release from GitHub: ${DOWNLOAD_URL}"

        mkdir -p "${ROOT_DIR}/build"
        if ! curl -sSL -f -o "${TMP_FILE}" "${DOWNLOAD_URL}"; then
            echo "[ERROR] Download failed. Please check network connectivity or GitHub release availability."
            rm -f "${TMP_FILE}"
            exit 1
        fi

        FILE_SIZE=$(wc -c < "${TMP_FILE}" | tr -d " ")
        if [ "${FILE_SIZE}" -lt 1000000 ]; then
            echo "[ERROR] Downloaded file too small (${FILE_SIZE} bytes). Aborting."
            rm -f "${TMP_FILE}"
            exit 1
        fi

        CHECKSUM_URL="https://github.com/Syntheticlight/CFmcp/releases/latest/download/SHA256SUMS"
        CHECKSUM_FILE="${ROOT_DIR}/build/SHA256SUMS.tmp"
        if ! curl -sSL -f -o "${CHECKSUM_FILE}" "${CHECKSUM_URL}"; then
            echo "[ERROR] Release checksum manifest is missing. Refusing unverified update."
            rm -f "${TMP_FILE}" "${CHECKSUM_FILE}"
            exit 1
        fi

        EXPECTED_SHA=$(awk -v asset="${TARGET_ASSET}" '$2 == asset || $2 == ("*" asset) {print $1; exit}' "${CHECKSUM_FILE}")
        if [ -z "${EXPECTED_SHA}" ]; then
            echo "[ERROR] No checksum found for ${TARGET_ASSET}. Aborting."
            rm -f "${TMP_FILE}" "${CHECKSUM_FILE}"
            exit 1
        fi

        if command -v sha256sum >/dev/null 2>&1; then
            ACTUAL_SHA=$(sha256sum "${TMP_FILE}" | awk '{print $1}')
        elif command -v shasum >/dev/null 2>&1; then
            ACTUAL_SHA=$(shasum -a 256 "${TMP_FILE}" | awk '{print $1}')
        else
            echo "[ERROR] No SHA-256 utility found (sha256sum/shasum). Refusing unverified update."
            rm -f "${TMP_FILE}" "${CHECKSUM_FILE}"
            exit 1
        fi

        if [ "${ACTUAL_SHA}" != "${EXPECTED_SHA}" ]; then
            echo "[ERROR] SHA-256 mismatch for ${TARGET_ASSET}. Aborting update."
            rm -f "${TMP_FILE}" "${CHECKSUM_FILE}"
            exit 1
        fi

        rm -f "${CHECKSUM_FILE}"
        chmod +x "${TMP_FILE}"
        mv -f "${TMP_FILE}" "${BINARY}"
        echo "[SUCCESS] Updated ${BINARY} successfully (SHA-256 verified)."

        if pgrep -f "CFmcp" >/dev/null || [ -f "${PID_FILE}" ]; then
            echo "[INFO] Restarting CFmcp daemon..."
            $0 stop
            sleep 1
            $0 start
        else
            echo "[INFO] Update complete. Run '$0 start' when ready."
        fi
        ;;
    *)
        echo "Usage: $0 {start|stop|status|update|cloudflared}"
        exit 1
        ;;
esac
