#!/usr/bin/env bash
# Build the Tauri desktop application for macOS or Linux.
#
# Prerequisites:
#   - Go 1.20+
#   - Node.js + pnpm
#   - Rust toolchain (rustc/cargo) for the host platform
#
# Usage:
#   ./scripts/build-desktop.sh [--skip-frontend] [--debug] [--version VERSION]
#                              [--target RUST_TARGET] [--bundles app,dmg]
#                              [--tags with_gvisor] [-- <extra tauri args>]
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

SKIP_FRONTEND=0
DEBUG=0
VERSION=""
RUST_TARGET=""
BUNDLES=""
TAGS="${TAGS:-with_gvisor}"
EXTRA_ARGS=()

while [[ $# -gt 0 ]]; do
  case "$1" in
    --skip-frontend)
      SKIP_FRONTEND=1
      shift
      ;;
    --debug)
      DEBUG=1
      shift
      ;;
    --version)
      VERSION="${2:-}"
      shift 2
      ;;
    --target)
      RUST_TARGET="${2:-}"
      shift 2
      ;;
    --bundles)
      BUNDLES="${2:-}"
      shift 2
      ;;
    --tags)
      TAGS="${2:-}"
      shift 2
      ;;
    -h|--help)
      sed -n '1,20p' "$0"
      exit 0
      ;;
    --)
      shift
      EXTRA_ARGS+=("$@")
      break
      ;;
    *)
      echo "unknown argument: $1" >&2
      exit 1
      ;;
  esac
done

for cmd in go pnpm rustc cargo; do
  if ! command -v "$cmd" >/dev/null 2>&1; then
    if [[ -x "$HOME/.cargo/bin/$cmd" ]]; then
      export PATH="$HOME/.cargo/bin:$PATH"
    else
      echo "missing required command: $cmd" >&2
      echo "Install Rust from https://rustup.rs and ensure cargo/rustc are in PATH." >&2
      exit 1
    fi
  fi
done

HOST_TRIPLE="$(rustc -vV | awk '/^host: / {print $2}')"
TARGET_TRIPLE="${RUST_TARGET:-$HOST_TRIPLE}"

case "$TARGET_TRIPLE" in
  aarch64-apple-darwin)
    GOOS=darwin; GOARCH=arm64 ;;
  x86_64-apple-darwin)
    GOOS=darwin; GOARCH=amd64 ;;
  aarch64-unknown-linux-gnu|aarch64-unknown-linux-musl)
    GOOS=linux; GOARCH=arm64 ;;
  x86_64-unknown-linux-gnu|x86_64-unknown-linux-musl)
    GOOS=linux; GOARCH=amd64 ;;
  aarch64-pc-windows-msvc|aarch64-pc-windows-gnu)
    GOOS=windows; GOARCH=arm64 ;;
  x86_64-pc-windows-msvc|x86_64-pc-windows-gnu)
    GOOS=windows; GOARCH=amd64 ;;
  *)
    echo "unsupported target triple: $TARGET_TRIPLE" >&2
    exit 1
    ;;
esac

if [[ -z "$VERSION" ]]; then
  VERSION="$(git describe --tags --always --dirty 2>/dev/null || echo dev)"
fi
VERSION="$(printf '%s' "$VERSION" | sed 's/[^A-Za-z0-9._+-]/-/g')"
BUILD_TIME="$(date -u +%Y-%m-%dT%H:%M:%SZ)"

if [[ "$SKIP_FRONTEND" -eq 0 ]]; then
  echo "==> Building web console"
  pnpm --dir web install --frozen-lockfile
  pnpm --dir web build
fi

if [[ ! -f hub/route/webui/dist/index.html ]]; then
  echo "embedded web console not found; build it first or omit --skip-frontend" >&2
  exit 1
fi

echo "==> Building mihomo sidecar (${GOOS}/${GOARCH}, ${TARGET_TRIPLE})"
mkdir -p desktop/src-tauri/binaries
SIDECAR_EXT=""
if [[ "$GOOS" == "windows" ]]; then
  SIDECAR_EXT=".exe"
fi
SIDECAR_PATH="desktop/src-tauri/binaries/mihomo-${TARGET_TRIPLE}${SIDECAR_EXT}"
LDFLAGS="-X github.com/metacubex/mihomo/constant.Version=${VERSION} -X github.com/metacubex/mihomo/constant.BuildTime=${BUILD_TIME} -w -s -buildid="
GO_BUILD_ARGS=(-trimpath -ldflags "$LDFLAGS" -o "$SIDECAR_PATH" .)
if [[ -n "$TAGS" ]]; then
  GO_BUILD_ARGS=(-tags "$TAGS" "${GO_BUILD_ARGS[@]}")
fi
CGO_ENABLED=0 GOOS="$GOOS" GOARCH="$GOARCH" go build "${GO_BUILD_ARGS[@]}"

if [[ -z "$BUNDLES" ]]; then
  case "$GOOS" in
    darwin) BUNDLES="app,dmg" ;;
    linux) BUNDLES="deb,appimage" ;;
    windows) BUNDLES="nsis,msi" ;;
  esac
fi

echo "==> Installing desktop build dependencies"
pnpm --dir desktop install --frozen-lockfile

echo "==> Building Tauri desktop bundle (${BUNDLES})"
TAURI_ARGS=(build)
if [[ "$DEBUG" -eq 1 ]]; then
  TAURI_ARGS+=(--debug)
fi
if [[ -n "$RUST_TARGET" ]]; then
  TAURI_ARGS+=(--target "$RUST_TARGET")
fi
TAURI_ARGS+=(--bundles "$BUNDLES")
if [[ ${#EXTRA_ARGS[@]} -gt 0 ]]; then
  TAURI_ARGS+=("${EXTRA_ARGS[@]}")
fi
pnpm --dir desktop exec tauri "${TAURI_ARGS[@]}"

echo
echo "Desktop build complete."
echo "Bundle output: desktop/src-tauri/target/"
