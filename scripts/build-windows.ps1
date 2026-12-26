# Build and package mihomo for Windows with the embedded web console.
#
# Usage:
#   .\scripts\build-windows.ps1 [-Archs amd64,arm64] [-OutDir dist] [-SkipFrontend]
#                               [-Version VERSION] [-Tags with_gvisor]
param(
    [string]$Archs = "",
    [string]$OutDir = "",
    [string]$Version = "",
    [string]$Tags = "",
    [switch]$SkipFrontend
)

$ErrorActionPreference = "Stop"
$Root = Split-Path -Parent $PSScriptRoot
Set-Location $Root

$goArgs = @("run", "./scripts/buildtool", "--os", "windows")
if ($Archs) { $goArgs += @("--archs", $Archs) }
if ($OutDir) { $goArgs += @("--out", $OutDir) }
if ($Version) { $goArgs += @("--version", $Version) }
if ($Tags) { $goArgs += @("--tags", $Tags) }
if ($SkipFrontend) { $goArgs += "--skip-frontend" }

& go @goArgs
if ($LASTEXITCODE -ne 0) {
    exit $LASTEXITCODE
}
