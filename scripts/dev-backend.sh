#!/usr/bin/env bash
# Run only the mihomo backend for development/debugging.
# The frontend can be started separately with ./scripts/dev-frontend.sh.
#
# Extra arguments are passed to mihomo, for example:
#   ./scripts/dev-backend.sh -d ./dev-data -f ./dev-data/clash-config.yaml
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

if [ ! -f "hub/route/webui/dist/index.html" ]; then
  echo "==> Embedded frontend assets are missing; building web/ once..."
  (cd web && pnpm install --frozen-lockfile && pnpm build)
fi

exec go run -tags with_gvisor . "$@"
