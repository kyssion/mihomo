<h1 align="center">
  <img src="Meta.png" alt="Meta Kennel" width="200">
  <br>Meta Kernel<br>
</h1>

<h3 align="center">Another Mihomo Kernel.</h3>

<p align="center">
  <a href="https://goreportcard.com/report/github.com/MetaCubeX/mihomo">
    <img src="https://goreportcard.com/badge/github.com/MetaCubeX/mihomo?style=flat-square">
  </a>
  <img src="https://img.shields.io/github/go-mod/go-version/MetaCubeX/mihomo/Alpha?style=flat-square">
  <a href="https://github.com/MetaCubeX/mihomo/releases">
    <img src="https://img.shields.io/github/release/MetaCubeX/mihomo/all.svg?style=flat-square">
  </a>
  <a href="https://github.com/MetaCubeX/mihomo">
    <img src="https://img.shields.io/badge/release-Meta-00b4f0?style=flat-square">
  </a>
</p>

## Features

- Local HTTP/HTTPS/SOCKS server with authentication support
- VMess, VLESS, Shadowsocks, Trojan, Snell, TUIC, Hysteria protocol support
- Built-in DNS server that aims to minimize DNS pollution attack impact, supports DoH/DoT upstream and fake IP.
- Rules based off domains, GEOIP, IPCIDR or Process to forward packets to different nodes
- Remote groups allow users to implement powerful rules. Supports automatic fallback, load balancing or auto select node
  based off latency
- Remote providers, allowing users to get node lists remotely instead of hard-coding in config
- Netfilter TCP redirecting. Deploy Mihomo on your Internet gateway with `iptables`.
- Comprehensive HTTP RESTful API controller

## Dashboard

Mihomo now ships with a built-in web console (React + Vite) embedded into the binary. Once the external controller is configured, open:

```text
http://<external-controller>/ui/
```

It provides an overview with real-time traffic/memory charts, proxy group switching and delay tests, live connections, rule management, provider management, logs, DNS query/config, advanced kernel configuration, and runtime/TUN settings. The source lives in [`web/`](web/) and its production build is embedded from [`hub/route/webui/dist`](hub/route/webui/dist).

Setting `external-ui` still overrides the embedded console with your own static files. The community [metacubexd](https://github.com/MetaCubeX/metacubexd) dashboard also remains fully compatible.

The **配置** page also includes a Storage browser for custom JSON entries in `cache.db` (`GET /storage` lists existing keys with size/update time; entries can be read, formatted, validated, edited or deleted), and a maintenance section showing the actual config locations, reloading the active source, validating/applying temporary YAML (`POST /configs/validate`), Geo updates and restart.

The **配置源** page now includes YAML content preview/editing (`GET/PUT /config-sources/{name}/content`, local sources validated and atomically saved, remote sources read-only cached snapshots with timestamp/SHA-256), pre-switch/reload diff confirmation (`POST /configs/diff`, showing proxy/group/rule/provider/port/TUN/DNS/mode changes), automatic and manual local backups (`GET/POST /backups`, download/import/restore/delete, one-click restore latest, JSON backup wrappers), source connection/YAML validation testing (`POST /config-sources/test`), source copy/rename (`POST /config-sources/{name}/rename`), formatted `Subscription-Userinfo` usage/expiry, next auto-refresh time, and recent refresh error history. Activation/reload failures leave the current running config intact and display the error in the confirmation dialog.

The **DNS** page includes a local DNS override panel (`enable`, `enhanced-mode`, `fake-ip-range/filter/ttl`, `nameserver`, `fallback`, `default-nameserver`, `nameserver-policy`, `proxy-server-nameserver`, `direct-nameserver`, `listen`, cache and fallback-filter options). The **高级配置** page covers full Sniffer configuration (protocol ports and force/skip rules), advanced General settings (`unified-delay`, `routing-mark`, authentication, keep-alive, global UA, ETag, geo auto-update/geodata loader), Hosts (add/edit/delete/import), custom `listeners`, `tunnels`, NTP, IPTables, Profile, GeoX URLs and Experimental options. All of these are stored in `service.yaml` overrides, validated against the active config source before saving, and can be reset to follow the source via `PATCH /service` (`apply: false` saves without reloading). `GET /service` returns both local overrides and the currently effective values.

Local client settings edited through the Web console or `PATCH /configs` (ports, mode, log-level, IPv6, sniffing, TUN, TUIC, allow-lan, bind-address, auth/LAN CIDRs, etc.) are applied immediately and persisted into `<home>/service.yaml`. They override the same-named fields from the active Clash YAML — including remote subscriptions — so restarting or activating another config source keeps local client capabilities consistent. The **配置** page provides a one-click restore action (`POST /configs/reset`) that reloads and reapplies the active config source (or the explicit `-f` config) while keeping the persisted local overrides. Service-owned settings edited on the **配置源** page (including control-plane TLS/Unix/Pipe/routing-mark/CORS settings and certificate options) are also persisted to `<home>/service.yaml`; a restart button is available there because control-plane listener changes require a restart.

The **Overview**, **Proxies** and **Connections** pages display the currently active config source (local file or remote subscription link) and the current selection of each proxy group at the top.

The **Overview** page includes a proxy master switch to pause or resume proxy capability. Pausing closes all proxy listeners, custom listeners, tunnels, TUN/iptables rules, the DNS listener and active proxy connections, while the external controller API and embedded Web console stay online. Configuration edits and config-source refreshes made while paused are retained and applied when proxy is resumed. Proxy enabled/paused state is persisted in `service.yaml` (`proxy-enabled`) and defaults to disabled (`false`) on first start, so the proxy stays paused after restart until started manually. API: `GET /configs/proxy`, `PUT /configs/proxy` with `{"enabled": false|true}`.

## Configuration directory

By default, mihomo stores configuration and runtime data in a `mihomo_config` folder next to the executable (`<executable directory>/mihomo_config`), instead of the user's home directory. On first start, if the folder or configuration files are missing, mihomo creates them automatically, generates a default `clash-config.yaml` and `service.yaml`, and uses them right away. Caches, Geo data, providers, `service.yaml`, and config-source snapshots all live in this folder.

You can still override the directory with `-d <dir>` or `CLASH_HOME_DIR=<dir>`. On Windows, make sure the executable is in a writable folder (for example not `C:\Program Files`), or pass a writable directory such as `-d C:\mihomo_config`, since the kernel creates and writes files inside `mihomo_config` next to the executable.

## Desktop application (Tauri)

A Tauri 2 desktop shell is available under [`desktop/`](desktop/). It bundles the existing web console, launches the Go kernel as a sidecar using a user-writable `mihomo_config` directory, and provides system tray, single-instance, close-to-tray and desktop kernel restart controls.

```shell
# macOS / Linux
./scripts/build-desktop.sh

# Windows
.\scripts\build-desktop.ps1
```

Prerequisites are Rust (stable), Go, Node.js/pnpm and the platform WebView build dependencies. See [`desktop/README.md`](desktop/README.md) for details and the GitHub Actions desktop workflow.

## Dashboard roadmap

The built-in console roadmap and capability checklist lives in [`docs/dashboard-roadmap.md`](docs/dashboard-roadmap.md).

## Configuration sources and local service config

Configuration is split into two layers:

- **Local service config** — `<home>/service.yaml` (created automatically from your local Clash config on first start). It owns the control plane and frontend hosting settings (`external-controller*`, `secret`, `external-ui*`, `external-doh-server`, `tls`), local client capabilities (mode, log-level, IPv6, sniffing switch, ports, TUN, TUIC, allow-lan, bind-address, auth/LAN CIDRs, listeners, iptables, etc.), the proxy enabled/paused state, the list of config sources and the active source.
- **Clash YAML config** — the proxy data-plane config (`proxies`, `proxy-groups`, `proxy-providers`, `rules`, `rule-providers`, `hosts`, `dns`, `sniffer` details, etc.). It can be loaded from a local file or from a complete remote Clash subscription URL. Fields owned by the local service config take precedence over values in the Clash YAML.

Remote config sources are fetched by the kernel, cached under `<home>/config-sources/` with owner-only permissions, and can auto-refresh on an interval. On fetch failure the cached snapshot is used, then the local config as a final fallback. Service-owned fields in a remote YAML (`external-controller`, `secret`, `external-ui`, `tls`, etc.) and local client capability fields (mode, log-level, IPv6, sniffing switch, ports, TUN, TUIC, allow-lan, etc.) are always overridden locally, so a remote subscription can never change where the API or web console is served or alter local client settings. `proxy-providers` / `rule-providers` inside the Clash YAML continue to work as before.

When `-f` / `-config` / stdin is explicitly provided, it overrides the active config source for that run and auto refresh is paused. Manage config sources through the built-in **配置源** page or the API:

```text
GET  /service
PUT  /service
PATCH /service
GET  /config-sources/{name}/content
PUT  /config-sources/{name}/content
POST /config-sources/test
POST /config-sources/{name}/rename
POST /configs/diff
GET  /backups
POST /backups
POST /backups/import
GET  /backups/{id}/download
POST /backups/{id}/restore
DELETE /backups/{id}
GET  /config-sources
PUT  /config-sources/{name}
DELETE /config-sources/{name}
POST /config-sources/{name}/activate
POST /config-sources/{name}/refresh
```

## Configration example

Configuration example is located at [/docs/config.yaml](https://github.com/MetaCubeX/mihomo/blob/Alpha/docs/config.yaml).

## Docs

Documentation can be found in [mihomo Docs](https://wiki.metacubex.one/).

## For development

Requirements:
- [Go 1.20 or newer](https://go.dev/dl/)
- [Node.js](https://nodejs.org/) and [pnpm](https://pnpm.io/) (only needed to rebuild the embedded web console)

Build and package a single self-contained binary with the web console bundled in:

```shell
git clone https://github.com/MetaCubeX/mihomo.git
cd mihomo && go mod download

# macOS
./scripts/build-macos.sh
# Linux
./scripts/build-linux.sh
# Windows (PowerShell)
.\scripts\build-windows.ps1
# or from cmd.exe
scripts\build-windows.cmd
```

Each script builds the web console (`pnpm install --frozen-lockfile` + `pnpm build`), embeds it from `hub/route/webui/dist` via `go:embed`, cross-compiles the target platform binaries, and writes both raw binaries and compressed archives into `dist/`:

```text
dist/mihomo-darwin-amd64               dist/mihomo-darwin-amd64-<version>.gz
dist/mihomo-darwin-arm64               dist/mihomo-darwin-arm64-<version>.gz
dist/mihomo-linux-amd64                dist/mihomo-linux-amd64-<version>.gz
dist/mihomo-linux-arm64                dist/mihomo-linux-arm64-<version>.gz
dist/mihomo-windows-amd64.exe          dist/mihomo-windows-amd64-<version>.zip
dist/mihomo-windows-arm64.exe          dist/mihomo-windows-arm64-<version>.zip
```

Run the resulting binary directly; no external frontend files are needed. On first run it creates `./dist/mihomo_config/` next to the binary with default configuration files, or you can point it at an explicit directory/config:

```shell
./dist/mihomo-darwin-arm64
./dist/mihomo-darwin-arm64 -d ./config-dir -f ./clash-config.yaml
```

Common options (scripts forward them to `scripts/buildtool`):

```shell
./scripts/build-macos.sh --archs amd64,arm64 --out dist
./scripts/build-linux.sh --archs amd64,arm64,armv7 --skip-frontend
.\scripts\build-windows.ps1 -Archs amd64,arm64 -SkipFrontend
```

Default architectures are `amd64,arm64`. `--skip-frontend` reuses the existing `hub/route/webui/dist`; after changing files under `web/`, run any build script (or `go generate ./hub/route/webui`) to refresh them.

### Run frontend and backend separately for debugging

Backend (Go, with gvisor support):

```shell
./scripts/dev-backend.sh -d ./dev-data -f ./dev-data/clash-config.yaml
# Windows:
.\scripts\dev-backend.ps1 -HomeDir .\dev-data -ConfigFile .\dev-data\clash-config.yaml
```

Frontend (Vite dev server with hot reload; proxies API requests to `MIHOMO_API_TARGET`, default `http://127.0.0.1:9090`):

```shell
./scripts/dev-frontend.sh
# Windows:
.\scripts\dev-frontend.ps1
# custom API target:
MIHOMO_API_TARGET=http://127.0.0.1:19093 ./scripts/dev-frontend.sh
```

Then open `http://localhost:5173/ui/`. The frontend and backend processes can be started, stopped, and debugged independently.

Set go proxy if a connection to GitHub is not possible:

```shell
go env -w GOPROXY=https://goproxy.io,direct
```

Build with gvisor tun stack (already enabled by the build scripts; for raw go build):

```shell
go build -tags with_gvisor
```

### IPTABLES configuration

Work on Linux OS which supported `iptables`

```yaml
# Enable the TPROXY listener
tproxy-port: 9898

iptables:
  enable: true # default is false
  inbound-interface: eth0 # detect the inbound interface, default is 'lo'
```

## Debugging

Check [wiki](https://wiki.metacubex.one/api/#debug) to get an instruction on using debug
API.

## Credits

- [Dreamacro/clash](https://github.com/Dreamacro/clash)
- [SagerNet/sing-box](https://github.com/SagerNet/sing-box)
- [riobard/go-shadowsocks2](https://github.com/riobard/go-shadowsocks2)
- [v2ray/v2ray-core](https://github.com/v2ray/v2ray-core)
- [WireGuard/wireguard-go](https://github.com/WireGuard/wireguard-go)
- [yaling888/clash-plus-pro](https://github.com/yaling888/clash)

## License

This software is released under the GPL-3.0 license.

**In addition, any downstream projects not affiliated with `MetaCubeX` shall not contain the word `mihomo` in their names.**