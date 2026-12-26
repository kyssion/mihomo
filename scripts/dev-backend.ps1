# Run only the mihomo backend for development/debugging on Windows.
# The frontend can be started separately with .\scripts\dev-frontend.ps1.
#
# Example:
#   .\scripts\dev-backend.ps1 -HomeDir .\dev-data -ConfigFile .\dev-data\clash-config.yaml
param(
    [string]$HomeDir = "",
    [string]$ConfigFile = "",
    [Parameter(ValueFromRemainingArguments = $true)]
    [string[]]$ExtraArgs
)

$ErrorActionPreference = "Stop"
$Root = Split-Path -Parent $PSScriptRoot
Set-Location $Root

if (-not (Test-Path "hub/route/webui/dist/index.html")) {
    Write-Host "==> Embedded frontend assets are missing; building web/ once..."
    Push-Location web
    try {
        & pnpm install --frozen-lockfile
        if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
        & pnpm build
        if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    } finally {
        Pop-Location
    }
}

$goArgs = @("run", "-tags", "with_gvisor", ".")
if ($HomeDir) { $goArgs += @("-d", $HomeDir) }
if ($ConfigFile) { $goArgs += @("-f", $ConfigFile) }
if ($ExtraArgs) { $goArgs += $ExtraArgs }

& go @goArgs
if ($LASTEXITCODE -ne 0) {
    exit $LASTEXITCODE
}
