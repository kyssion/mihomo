# Build the Tauri desktop application on Windows.
#
# Usage:
#   .\scripts\build-desktop.ps1 [-SkipFrontend] [-DebugBuild] [-Version VERSION]
#                               [-Target RUST_TARGET] [-Bundles nsis,msi]
#                               [-Tags with_gvisor]
param(
    [switch]$SkipFrontend,
    [switch]$DebugBuild,
    [string]$Version = "",
    [string]$Target = "",
    [string]$Bundles = "",
    [string]$Tags = "with_gvisor",
    [Parameter(ValueFromRemainingArguments = $true)]
    [string[]]$ExtraArgs
)

$ErrorActionPreference = "Stop"
$Root = Split-Path -Parent $PSScriptRoot
Set-Location $Root

function Require-Command([string]$Name, [string]$Hint) {
    if (-not (Get-Command $Name -ErrorAction SilentlyContinue)) {
        throw "missing required command: $Name. $Hint"
    }
}

Require-Command "go" "Install Go 1.20 or newer."
Require-Command "pnpm" "Install Node.js and pnpm."
Require-Command "rustc" "Install Rust from https://rustup.rs."
Require-Command "cargo" "Install Rust from https://rustup.rs."

$HostTriple = (& rustc -vV | Select-String '^host: ').ToString().Split(' ')[1]
if (-not $Target) { $Target = $HostTriple }

switch ($Target) {
    "aarch64-apple-darwin" { $goos = "darwin"; $goarch = "arm64" }
    "x86_64-apple-darwin" { $goos = "darwin"; $goarch = "amd64" }
    "aarch64-unknown-linux-gnu" { $goos = "linux"; $goarch = "arm64" }
    "x86_64-unknown-linux-gnu" { $goos = "linux"; $goarch = "amd64" }
    "aarch64-pc-windows-msvc" { $goos = "windows"; $goarch = "arm64" }
    "x86_64-pc-windows-msvc" { $goos = "windows"; $goarch = "amd64" }
    default { throw "unsupported target triple: $Target" }
}

if (-not $Version) {
    try { $Version = (& git describe --tags --always --dirty 2>$null).Trim() } catch { $Version = "dev" }
}
if (-not $Version) { $Version = "dev" }
$Version = $Version -replace '[^A-Za-z0-9._+-]', '-'
$BuildTime = (Get-Date).ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ")

if (-not $SkipFrontend) {
    Write-Host "==> Building web console"
    pnpm --dir web install --frozen-lockfile
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    pnpm --dir web build
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
}

if (-not (Test-Path "hub/route/webui/dist/index.html")) {
    throw "embedded web console not found; build it first or omit -SkipFrontend"
}

Write-Host "==> Building mihomo sidecar ($goos/$goarch, $Target)"
New-Item -ItemType Directory -Force -Path "desktop/src-tauri/binaries" | Out-Null
$ext = if ($goos -eq "windows") { ".exe" } else { "" }
$sidecarPath = "desktop/src-tauri/binaries/mihomo-$Target$ext"
$ldflags = "-X github.com/metacubex/mihomo/constant.Version=$Version -X github.com/metacubex/mihomo/constant.BuildTime=$BuildTime -w -s -buildid="
$oldCgo = $env:CGO_ENABLED
$oldGoos = $env:GOOS
$oldGoarch = $env:GOARCH
try {
    $env:CGO_ENABLED = "0"
    $env:GOOS = $goos
    $env:GOARCH = $goarch
    $goArgs = @("build")
    if ($Tags) { $goArgs += @("-tags", $Tags) }
    $goArgs += @("-trimpath", "-ldflags", $ldflags, "-o", $sidecarPath, ".")
    & go @goArgs
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
} finally {
    $env:CGO_ENABLED = $oldCgo
    $env:GOOS = $oldGoos
    $env:GOARCH = $oldGoarch
}

if (-not $Bundles) {
    switch ($goos) {
        "darwin" { $Bundles = "app,dmg" }
        "linux" { $Bundles = "deb,appimage" }
        "windows" { $Bundles = "nsis,msi" }
    }
}

Write-Host "==> Installing desktop build dependencies"
pnpm --dir desktop install --frozen-lockfile
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

Write-Host "==> Building Tauri desktop bundle ($Bundles)"
$tauriArgs = @("build")
if ($DebugBuild) { $tauriArgs += "--debug" }
if ($Target -ne $HostTriple) { $tauriArgs += @("--target", $Target) }
$tauriArgs += @("--bundles", $Bundles)
if ($ExtraArgs) { $tauriArgs += $ExtraArgs }
pnpm --dir desktop exec tauri @tauriArgs
exit $LASTEXITCODE
