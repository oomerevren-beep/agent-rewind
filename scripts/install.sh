#!/bin/sh
# agent-rewind installer for Linux/macOS.
# Downloads the release binary for this platform, verifies its SHA-256
# sidecar (and its Sigstore attestation when `gh` is available), and
# installs it to ~/.local/bin (override with AGENT_REWIND_INSTALL_DIR).
#
# Pin a version:  AGENT_REWIND_VERSION=0.2.0 ./install.sh
# (a leading "v" is optional)
set -eu

REPO="oomerevren-beep/agent-rewind"
VERSION="${AGENT_REWIND_VERSION:-latest}"
INSTALL_DIR="${AGENT_REWIND_INSTALL_DIR:-$HOME/.local/bin}"

OS="${AGENT_REWIND_OS:-$(uname -s | tr '[:upper:]' '[:lower:]')}"
ARCH_RAW="$(uname -m)"
ARCH="${AGENT_REWIND_ARCH:-$ARCH_RAW}"
case "$ARCH" in
  x86_64|amd64) ARCH="amd64" ;;
  arm64|aarch64) ARCH="arm64" ;;
  *) echo "install: unsupported architecture '$ARCH_RAW'" >&2; exit 1 ;;
esac
case "$OS" in
  linux|darwin) ;;
  *) echo "install: unsupported OS '$OS' (use install.ps1 on Windows)" >&2; exit 1 ;;
esac

ASSET="agent-rewind-${OS}-${ARCH}"
case "$VERSION" in
  latest) BASE="https://github.com/${REPO}/releases/latest/download" ;;
  v*)     BASE="https://github.com/${REPO}/releases/download/${VERSION}" ;;
  *)      BASE="https://github.com/${REPO}/releases/download/v${VERSION}" ;;
esac

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT INT TERM

echo "install: downloading ${ASSET} (${VERSION}) ..."
curl -fsSL -o "$TMP/bin" "${BASE}/${ASSET}"
curl -fsSL -o "$TMP/bin.sha256" "${BASE}/${ASSET}.sha256"

EXPECTED="$(awk '{print $1}' "$TMP/bin.sha256")"
if command -v sha256sum >/dev/null 2>&1; then
  ACTUAL="$(sha256sum "$TMP/bin" | awk '{print $1}')"
elif command -v shasum >/dev/null 2>&1; then
  ACTUAL="$(shasum -a 256 "$TMP/bin" | awk '{print $1}')"
else
  echo "install: no sha256 tool found (need sha256sum or shasum)" >&2; exit 1
fi
if [ "$EXPECTED" != "$ACTUAL" ]; then
  echo "install: CHECKSUM MISMATCH (expected $EXPECTED, got $ACTUAL) — aborting" >&2
  exit 1
fi
echo "install: checksum OK"

if command -v gh >/dev/null 2>&1; then
  if gh attestation verify "$TMP/bin" --repo "$REPO" >/dev/null 2>&1; then
    echo "install: Sigstore attestation verified"
  else
    echo "install: warning: attestation verification unavailable/failed; continuing with checksum-verified binary" >&2
  fi
fi

mkdir -p "$INSTALL_DIR"
install -m 0755 "$TMP/bin" "$INSTALL_DIR/agent-rewind" 2>/dev/null || { cp "$TMP/bin" "$INSTALL_DIR/agent-rewind"; chmod 0755 "$INSTALL_DIR/agent-rewind"; }

echo "install: installed $INSTALL_DIR/agent-rewind"
case ":$PATH:" in
  *":$INSTALL_DIR:"*) ;;
  *) echo "install: note: $INSTALL_DIR is not on your PATH — add it or symlink the binary." ;;
esac
"$INSTALL_DIR/agent-rewind" version || true
