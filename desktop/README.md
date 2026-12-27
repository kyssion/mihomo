# Mihomo Desktop

Tauri 2 desktop shell for the mihomo kernel. The shell bundles the existing React console and runs the Go kernel as a sidecar process.

## Features (D1)

- Bundled Web console served from Tauri assets, with runtime API base/secret injection
- Go sidecar launched with `-d <app_data>/mihomo_config`
- First-run `service.yaml` bootstrap with loopback control port and random API secret
- Core health/status, desktop restart command, config/log directory shortcuts
- System tray (show, restart kernel, open config directory, quit) and close-to-tray
- Single-instance activation
- Cross-platform build scripts and GitHub Actions workflow

Not included yet (next desktop iteration): OS system proxy switching, autostart, TUN privilege helper, code signing/notarization and updater.

## Data locations

The desktop shell passes `-d` so configuration never lives inside the read-only application bundle:

- macOS: `~/Library/Application Support/com.mihomo.desktop/mihomo_config`
- Windows: `%APPDATA%\com.mihomo.desktop\mihomo_config`
- Linux: `~/.local/share/com.mihomo.desktop/mihomo_config`

Kernel logs are written under `<app_data>/logs/mihomo.log`.

## Prerequisites

- Go 1.20+
- Node.js + pnpm
- Rust stable (`rustc`, `cargo`) via https://rustup.rs
- Platform WebView/build dependencies:
  - macOS: Xcode Command Line Tools
  - Windows: WebView2 runtime + MSVC build tools
  - Linux: `libwebkit2gtk-4.1-dev libgtk-3-dev libayatana-appindicator3-dev librsvg2-dev patchelf`

## Build

```bash
# macOS / Linux
./scripts/build-desktop.sh

# Windows PowerShell
.\scripts\build-desktop.ps1

# Windows cmd
scripts\build-desktop.cmd
```

Useful options:

```bash
./scripts/build-desktop.sh --skip-frontend
./scripts/build-desktop.sh --bundles app,dmg
./scripts/build-desktop.sh --target aarch64-apple-darwin
```

The script:

1. builds `web/` into `hub/route/webui/dist`
2. compiles the Go sidecar to `desktop/src-tauri/binaries/mihomo-<rust-target>`
3. runs `pnpm --dir desktop exec tauri build`

Bundle output is under `desktop/src-tauri/target/release/bundle/`.

## Development notes

- `tauri.conf.json` points `frontendDist` at `../../hub/route/webui/dist`, so build the web assets before running Tauri.
- The sidecar binary name must include the Rust target triple suffix expected by Tauri (`mihomo-aarch64-apple-darwin`, `mihomo-x86_64-pc-windows-msvc.exe`, etc.).
- `web/src/lib/desktop.ts` detects Tauri via `__TAURI_INTERNALS__`, calls `get_core_info`, and configures the existing API/WebSocket client for the local kernel.
- Clicking close hides the main window to the tray. Choose Quit from the tray menu to stop the sidecar and exit.
