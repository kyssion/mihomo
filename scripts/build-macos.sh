#!/usr/bin/env bash
# Build and package mihomo for macOS with the embedded web console.
#
# Usage:
#   ./scripts/build-macos.sh [--archs amd64,arm64] [--out dist] [--skip-frontend]
#                            [--version VERSION] [--tags with_gvisor]
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

exec go run ./scripts/buildtool --os darwin "$@"
