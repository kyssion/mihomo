#!/usr/bin/env bash
# Run only the web frontend dev server (Vite) for development/debugging.
# The backend can be started separately with ./scripts/dev-backend.sh.
#
# API requests are proxied to MIHOMO_API_TARGET (default http://127.0.0.1:9090):
#   MIHOMO_API_TARGET=http://127.0.0.1:19093 ./scripts/dev-frontend.sh
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT/web"

pnpm install --frozen-lockfile
echo "==> Vite dev server: http://localhost:5173/ui/ (API target: ${MIHOMO_API_TARGET:-http://127.0.0.1:9090})"
exec pnpm dev
