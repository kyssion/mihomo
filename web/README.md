# mihomo 内置 Web 控制台

一个集成在 mihomo 内核中的完整 Web 管理面板，使用 React + TypeScript + Vite 构建，生产产物通过 `go:embed` 嵌入二进制。

## 功能

- **概览 / 代理 / 连接**：顶部展示当前生效配置源（本地文件或远程订阅链接）以及各代理组当前选中的代理线路
- **概览**：实时上下行速率曲线（最近 60 秒）、累计流量、活跃连接数、内存占用、代理服务总开关（默认关闭，状态持久化到本地 `service.yaml`，控制面保持在线）、代理模式快捷切换、常用开关、监听端口与维护操作
- **代理**：代理组节点选择与切换、单节点/整组延迟测试、固定节点管理、节点搜索与全部节点列表、节点详情弹窗（地址/特性/延迟历史/多 URL 历史/原始数据）、自定义测速 URL/超时/期望状态码
- **连接**：WebSocket 实时连接列表与实时速率、按主机/IP/规则/进程/来源 IP/网络类型快捷筛选与搜索、排序、连接详情（完整 metadata 与跳转）、按代理/规则批量关闭、单条/全部关闭、最近关闭记录
- **规则**：规则列表、命中/未命中统计与时间窗口统计、按类型/状态筛选、动态启用/禁用并持久化、子规则分组展示、跳转目标代理/Provider、重置命中统计、全部启用并清理持久化禁用键
- **订阅**：代理 Provider 与规则 Provider 管理、单个/全部更新、健康检查进度与成功/失败统计、失败原因与上次成功时间、Provider 配置只读/快速编辑、节点展开与测速、节点按延迟/存活/Provider 排序筛选、订阅流量进度
- **配置源**：管理本地/远程整份 Clash YAML 配置源（订阅 URL、刷新间隔、缓存快照、切换、刷新、复制、重命名、删除）；支持测试连接并校验 YAML、内容查看/编辑（远程只读缓存快照，本地原子保存并校验 YAML）、切换/重载前差异确认（代理/策略组/规则/Provider/端口/TUN/DNS/模式）、失败保留原配置并展示原因、格式化展示订阅流量/到期、下次刷新时间与最近错误历史；配置备份与回滚面板支持手动/自动轻量快照、JSON 下载/导入、逐条恢复与恢复最近备份。服务配置可查看/编辑控制面地址/TLS/Unix/Pipe、路由标记、CORS、secret、前端地址与 TLS 证书等（远程 YAML 无法覆盖；提供服务配置重启入口）
- **日志**：服务端级别过滤实时日志流、结构化字段展示、关键词/字段搜索、暂停/清空、导出日志与自动滚动
- **审计日志**：配置源/服务设置/规则/Provider/备份/维护操作等写操作审计记录，支持筛选搜索、自动脱敏与 `audit.jsonl` 持久化
- **配置体检**：概览与独立体检页聚合配置源、Provider、端口监听、TUN、DNS、Geo 文件、规则引用、安全暴露风险与诊断信息包导出
- **DNS**：DNS 配置覆盖面板（启用/增强模式、Fake-IP 过滤与 TTL、nameserver/fallback/default-nameserver/nameserver-policy、proxy/direct nameserver、监听与缓存设置，可保存并重载或恢复跟随配置源），以及通过内核 DNS 解析器查询 A/AAAA/CNAME/MX/TXT 等记录、清空 DNS 与 Fake-IP 缓存
- **高级配置**：高级运行设置（unified-delay、routing-mark、入站 TFO/MPTCP、认证、全局 UA、ETag、Keep-Alive、Geo 自动更新与加载器）、完整 Sniffer 协议/端口/跳过规则、Hosts 增删改与批量导入、自定义 listeners、tunnels、NTP、IPTables、Profile、GeoX URL 与 Experimental 选项；均写入本地覆盖并支持恢复跟随配置源
- **配置**：基本运行参数、内嵌 SS/VMess、局域网访问控制、TUN 模式完整配置（协议栈、路由、DNS、过滤等）、TUIC 服务端、持久化 Storage 浏览器（列出/读取/格式化/校验/编辑/删除 `cache.db` 自定义 JSON 键值）、保存设置到 `<home>/service.yaml` 并优先覆盖远程配置同名字段、各配置卡片可恢复跟随配置源、重载当前生效配置源（展示差异并在失败时保留原配置）、配置位置展示、指定路径高级加载、粘贴 YAML 校验与临时应用、更新 Geo、重启内核与调试接口（pprof / GC）

> 配置分为两层：`<home>/service.yaml` 保存核心/服务配置和本地客户端能力（控制面、secret、前端地址、模式、日志级别、IPv6、嗅探开关、端口、TUN、TUIC、局域网/认证设置、代理开关状态、配置源等，本地拥有且持久化优先），Clash YAML 可由本地文件或远程订阅 URL 加载；远程 YAML 中的服务级字段和本地客户端能力同名字段始终以本地配置为准。默认 `<home>` 为可执行文件同目录下的 `mihomo_config`，首次启动会自动创建该目录并生成默认配置文件。详见项目根目录 `README.md`。

支持深色/浅色主题、移动端自适应布局、API secret 登录与自动重连。后续能力补全计划见 [`docs/dashboard-roadmap.md`](../docs/dashboard-roadmap.md)。

## 访问

启动 mihomo 并配置 `external-controller`（以及可选的 `secret`）后，访问：

```text
http://<external-controller>/ui/
```

- 未配置 `external-ui` 时默认使用内置页面
- 配置 `external-ui` 后会覆盖为指定的外部静态目录
- 如果配置了 `secret`，打开页面后输入相同的 secret 即可

## 开发（前后端分开运行调试）

后端单独运行：

```bash
./scripts/dev-backend.sh -d ./dev-data -f ./dev-data/clash-config.yaml
# Windows PowerShell:
.\scripts\dev-backend.ps1 -HomeDir .\dev-data -ConfigFile .\dev-data\clash-config.yaml
```

前端单独运行 Vite 开发服务器：

```bash
./scripts/dev-frontend.sh
# Windows PowerShell:
.\scripts\dev-frontend.ps1
```

也可以手动执行：

```bash
cd web
pnpm install
pnpm dev
```

开发服务器运行在 `http://localhost:5173/ui/`，并将 API 请求代理到 `http://127.0.0.1:9090`。可通过环境变量调整目标：

```bash
MIHOMO_API_TARGET=http://127.0.0.1:19093 ./scripts/dev-frontend.sh
```

## 构建与打包（前端 + 内核单一二进制）

在项目根目录执行对应平台的脚本：

```bash
./scripts/build-macos.sh                   # macOS
./scripts/build-linux.sh                   # Linux
.\scripts\build-windows.ps1                # Windows PowerShell
scripts\build-windows.cmd                  # Windows cmd.exe
```

脚本会自动完成 `pnpm install --frozen-lockfile`、`pnpm build`，把 `hub/route/webui/dist` 通过 `go:embed` 嵌入 Go 内核，跨平台编译并打包到 `dist/`：

```text
dist/mihomo-<os>-<arch>[.exe]               # 可直接运行的原始二进制
dist/mihomo-<os>-<arch>-<version>.gz|zip    # 发布压缩包
```

常用参数：`--archs amd64,arm64`（默认）、`--out dist`、`--skip-frontend`、`--version`、`--tags`。例如：

```bash
./scripts/build-macos.sh --archs amd64,arm64
./scripts/build-linux.sh --archs amd64,arm64,armv7
.\scripts\build-windows.ps1 -Archs amd64,arm64
```

构建产物输出到 `hub/route/webui/dist`，由 `hub/route/webui/embed.go` 通过 `go:embed` 嵌入 Go 二进制，运行时不需要额外携带前端文件。也可以单独刷新嵌入产物：`go generate ./hub/route/webui`。
