#!/usr/bin/env sh
set -eu

REPO="Syntheticlight/CFmcp"
INSTALL_DIR="${CFMCP_INSTALL_DIR:-}"

if [ -z "$INSTALL_DIR" ]; then
  if [ -n "${PREFIX:-}" ] && [ -d "${PREFIX}/bin" ]; then
    INSTALL_DIR="${PREFIX}/bin"
  else
    INSTALL_DIR="${HOME}/.local/bin"
  fi
fi

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"

if [ -d "/data/data/com.termux/files/usr/bin" ] || [ -n "${TERMUX_VERSION:-}" ]; then
  PLATFORM="android-arm64"
else
  case "${OS}/${ARCH}" in
    linux/x86_64|linux/amd64)   PLATFORM="linux-amd64" ;;
    linux/aarch64|linux/arm64)  PLATFORM="linux-arm64" ;;
    darwin/x86_64|darwin/amd64) PLATFORM="darwin-amd64" ;;
    darwin/arm64)               PLATFORM="darwin-arm64" ;;
    *)
      echo "Unsupported platform: ${OS}/${ARCH}" >&2
      exit 1
      ;;
  esac
fi

ASSET="CFmcp-${PLATFORM}"
BASE_URL="https://github.com/${REPO}/releases/latest/download"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

echo "==> Downloading ${ASSET} from ${REPO}..."
curl -fsSL -o "${TMP_DIR}/${ASSET}" "${BASE_URL}/${ASSET}"
curl -fsSL -o "${TMP_DIR}/SHA256SUMS" "${BASE_URL}/SHA256SUMS"

EXPECTED="$(awk -v a="$ASSET" '$2 == a || $2 == ("*" a) {print $1; exit}' "${TMP_DIR}/SHA256SUMS")"
if [ -z "$EXPECTED" ]; then
  echo "Checksum entry not found for ${ASSET}" >&2
  exit 1
fi

if command -v sha256sum >/dev/null 2>&1; then
  ACTUAL="$(sha256sum "${TMP_DIR}/${ASSET}" | awk '{print $1}')"
elif command -v shasum >/dev/null 2>&1; then
  ACTUAL="$(shasum -a 256 "${TMP_DIR}/${ASSET}" | awk '{print $1}')"
else
  echo "sha256sum or shasum is required to verify download" >&2
  exit 1
fi

if [ "$EXPECTED" != "$ACTUAL" ]; then
  echo "SHA-256 mismatch! expected=${EXPECTED} actual=${ACTUAL}" >&2
  exit 1
fi

mkdir -p "$INSTALL_DIR"
chmod +x "${TMP_DIR}/${ASSET}"
mv -f "${TMP_DIR}/${ASSET}" "${INSTALL_DIR}/CFmcp"
echo "==> Installed CFmcp to ${INSTALL_DIR}/CFmcp (SHA-256 verified)"
case ":${PATH}:" in
  *":${INSTALL_DIR}:"*) ;;
  *)
    echo "==> Note: ${INSTALL_DIR} is not in your current PATH."
    echo "    Add it with: export PATH=\"${INSTALL_DIR}:\$PATH\""
    ;;
esac
"${INSTALL_DIR}/CFmcp" version || true
echo ""
echo "Quick start:"
echo "  CFmcp init"
echo "  CFmcp --quick-tunnel"
