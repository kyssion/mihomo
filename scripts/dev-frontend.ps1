# Run only the web frontend dev server (Vite) for development/debugging on Windows.
# The backend can be started separately with .\scripts\dev-backend.ps1.
#
# Example:
#   .\scripts\dev-frontend.ps1 -ApiTarget http://127.0.0.1:9090
param(
    [string]$ApiTarget = $env:MIHOMO_API_TARGET
)

$ErrorActionPreference = "Stop"
$Root = Split-Path -Parent $PSScriptRoot
Set-Location (Join-Path $Root "web")

if (-not $ApiTarget) {
    $ApiTarget = "http://127.0.0.1:9090"
}
$env:MIHOMO_API_TARGET = $ApiTarget

& pnpm install --frozen-lockfile
if ($LASTEXITCODE -ne 0) {
    exit $LASTEXITCODE
}
Write-Host "==> Vite dev server: http://localhost:5173/ui/ (API target: $ApiTarget)"
& pnpm dev
exit $LASTEXITCODE
