# mihomo 内置控制台能力补全路线图

本文档规划内置 Web 控制台（`web/`）与本地控制面 API 的后续能力补全。目标是让本地客户端在不依赖外部云服务的前提下，覆盖 mihomo 内核的主要配置、观测、诊断和运维能力。

## 基本原则

1. **本地优先（local-first）**
   - 控制面、前端地址、本地客户端设置归属 `<home>/service.yaml`，优先于远程 Clash YAML 中的同名字段。
   - 远程配置源只提供数据面配置（代理、策略组、规则、DNS、Hosts、Provider 等）。
2. **配置变更要可解释、可回退**
   - 修改前说明作用、影响范围、保存位置；修改后给出明确结果。
   - 运行中临时操作与持久化配置要区分清楚，提供还原/重载入口。
3. **先补后端契约，再补前端交互**
   - 需要新能力时优先补充明确的 HTTP API、单元测试，再接入页面。
   - 所有写操作要有校验、错误提示，避免静默失败。
4. **小步迭代**
   - 每次迭代只做一组内聚能力，完成：后端 API + 前端交互 + 测试 + 文档 + 浏览器验证。
   - 完成后在本文档勾选状态。
5. **不破坏既有调用**
   - 保留现有 API 兼容；新增字段/接口优先，不随意改变旧接口语义。
   - 在线升级内核能力按此前决定保持移除；除非明确要求，不恢复核心在线升级。

## 当前基线

已具备的核心能力：

- 概览：流量/内存 WebSocket、活跃连接、代理总开关（持久化，默认关闭）、当前配置源与代理组选择、快捷开关、缓存清理
- 代理：代理组、手动切换、固定/取消固定、单节点/整组测速、全部节点列表
- 连接：实时连接列表、搜索/筛选/排序、连接详情、关闭单条/全部
- 规则：规则列表、启停、命中统计、筛选搜索
- 订阅（Provider）：代理 Provider / 规则 Provider 更新、健康检查、节点展开与测速、规则内容查看
- 配置源：本地/远程完整 Clash YAML 配置源、激活、刷新、缓存回退、本地服务配置
- 日志：实时日志、级别过滤、搜索、暂停、清空、自动滚动
- DNS：查询、清空 DNS/Fake-IP 缓存
- 配置：基础设置、TUN、TUIC、持久化 Storage 浏览器、当前配置位置、重载配置源、临时 YAML 校验/应用、Geo 更新、重启、调试接口
- 运行时能力：本地 service.yaml 持久化、远程配置不可覆盖本地客户端设置

---

## 阶段 1：可观测性与代理操作增强

目标：在不引入大量新后端配置界面的前提下，把现有数据用得更充分，解决“看不到细节、操作低效”的问题。

### 1.1 日志页面增强
- [x] 服务端级别过滤：WebSocket 按当前选择的级别订阅（`/logs?level=...`），不再始终拉取 debug 日志后前端过滤
- [x] 使用结构化日志格式（`format=structured`）并展示 `fields` 字段
- [x] 导出当前筛选结果日志文件
- [x] 搜索同时匹配日志内容与结构化字段
- 验收：切换日志级别会重新连接并清空旧日志；导出内容包含时间、级别、消息与字段。

### 1.2 代理节点详情与测速增强
- [x] 全部节点表格增加「详情」入口和节点详情弹窗
- [x] 详情展示：状态、类型、地址（后端补充 `addr`）、Provider、当前延迟、接口/路由标记、dialer-proxy、特性标签
- [x] 展示节点最近测速历史（柱状时间线）
- [x] 展示按不同测试 URL 的额外历史记录
- [x] 可展开查看原始节点 JSON 数据
- [x] 自定义测速 URL / 超时 / 期望状态码，前端本地记忆
- [x] 整组测速与单节点测速都使用自定义测速选项
- 验收：节点详情可实时随轮询刷新；测速后历史更新；自定义 URL/超时可生效。

### 1.3 规则统计增强
- [x] 后端新增 `POST /rules/reset` 重置全部规则命中/未命中统计
- [x] 规则页面增加「重置统计」操作
- [x] 规则禁用状态持久化（需设计配置重载后的索引稳定性，见阶段 4；已由阶段 4.4 的稳定键方案实现）

### 1.4 Provider 批量操作
- [x] Provider 页面增加「全部更新」，批量更新代理 Provider 与规则 Provider
- [x] 批量结果汇总成功/失败数量，并暴露首个失败原因
- [x] 健康检查实时进度/逐节点状态统计（阶段 4.5 已补充 Provider 健康检查任务状态接口）

---

## 阶段 2：高级配置可视化（配置项补全）

目标：把目前只能通过 YAML 修改的高频配置做成可视化表单，统一写入本地 `service.yaml` 并覆盖远程同名字段。

### 2.1 DNS 配置面板
- [x] 新增配置 API：`GET /service` 返回本地覆盖与当前生效值（`effective`），`PATCH /service` 更新 DNS/Sniffer/高级配置覆盖，支持 `apply` 立即重载
- [x] UI 表单：
  - `enable`、`enhanced-mode`、`fake-ip-range`、`fake-ip-filter`、`fake-ip-ttl`
  - `nameserver`、`fallback`、`default-nameserver`、`nameserver-policy`
  - `proxy-server-nameserver`、`direct-nameserver`
  - `listen`、`cache-algorithm`、`cache-max-size`、`prefer-h3`
- [x] 修改后支持即时校验（写入前按当前配置源解析验证），应用时可选择立即重载当前配置源
- [x] 与 DNS 查询/缓存清理页面联动

### 2.2 Sniffer 完整配置面板
- [x] ServiceConfig 增加完整 sniffer 覆盖（协议端口、`override-destination`、`force-domain`、`skip-domain`、`skip-src-address`、`skip-dst-address`、`force-dns-mapping`、`parse-pure-ip`）
- [x] UI：协议开关、端口列表、跳过/强制域名、CIDR 列表
- [x] 保留「配置」页总开关快速切换；保存前由当前配置源解析校验，错误直接返回且不写入

### 2.3 其他高级 General / 主机配置
- [x] `unified-delay`、`routing-mark`
- [x] `inbound-tfo`、`inbound-mptcp`、`authentication`
- [x] `global-ua`、`etag-support`
- [x] `keep-alive-idle`、`keep-alive-interval`、`disable-keep-alive`
- [x] `geo-auto-update`、`geo-update-interval`
- [x] `geodata-mode`、`geodata-loader`、`geosite-matcher`
- [x] `profile.store-selected`、`profile.store-fake-ip`
- [x] `experimental`、`ntp`、`geox-url`
- [x] `iptables` 配置
- [x] `listeners` 自定义入站监听管理（新增/编辑/删除，JSON 对象编辑并校验类型）
- [x] `tunnels` 端口转发管理
- [x] Hosts 列表管理（新增/编辑/删除、批量文本导入）
- [x] 所有字段修改写入 `service.yaml` 覆盖层；每张配置卡片/字段可通过 `reset` 关键字恢复为“跟随配置源”，并写入 `follow-source` 防止启动迁移重新固化

### 2.4 控制面服务配置完整化
- [x] 后端 `/service` 更新接口支持 TLS 配置（证书、私钥、client-auth、ECH、自定义信任证书）
- [x] Sources 页面补齐：
  - `external-controller-tls`
  - `external-controller-unix`
  - `external-controller-pipe`
  - `external-controller-routing-mark`
  - `external-controller-cors`
  - `tls` 配置
- [x] 修改后标注“需重启生效”，配置源页提供服务配置重启入口

---

## 阶段 3：配置源内容管理与切换安全

目标：让配置源不只是“元数据管理”，而是可预览、可校验、可比较、可回滚的配置中心。

### 3.1 YAML 预览与在线编辑
- [x] 新增 API：
  - `GET /config-sources/{name}/content`：返回当前本地文件内容或远程缓存快照内容及元数据
  - `PUT /config-sources/{name}/content`：校验后原子保存本地源文件内容（仅 local 源，支持 `apply` 重载生效）
- [x] Sources 页面增加「内容」查看/编辑弹窗（本地可编辑，远程只读）
- [x] 远程源只读预览（缓存快照），显示快照时间、大小与 SHA-256
- [x] 本地源保存前做完整 YAML 校验与路径安全检查，保存前自动创建轻量备份

### 3.2 切换/重载前差异确认
- [x] 新增 API：`POST /configs/diff`（输入 payload/path/source，返回与当前生效配置的摘要差异）
- [x] 摘要维度：代理节点/策略组/规则/Provider 增删改、端口、TUN、DNS、运行模式（处理本地 service 覆盖后的生效差异）
- [x] 配置源页切换激活、刷新当前生效源以及「配置」页重新加载配置源前均展示确认弹窗与差异摘要
- [x] 切换/重载在应用成功后才提交生效状态；失败时保留当前运行配置并在弹窗内展示错误原因

### 3.3 配置备份与回滚
- [x] 本地配置备份列表（`clash-config.yaml`、`service.yaml` 与本地配置源），记录类型/来源/原因/时间/大小/SHA-256
- [x] 支持下载（JSON 包装）与导入备份，导入时校验类型与 YAML
- [x] 切换配置源前、编辑本地配置源内容前、修改配置源定义前、恢复备份前自动生成轻量快照
- [x] 支持逐条恢复与「恢复最近备份」，恢复前再次自动备份当前目标配置；本地 Clash/本地源备份校验后按是否当前生效源自动重新应用，service.yaml 备份校验后重新应用

### 3.4 配置源易用性
- [x] 新增配置源弹窗支持「测试连接并校验 YAML」（远程拉取测试不写缓存，本地读取校验；显示大小/SHA-256/Subscription-Userinfo）
- [x] 支持复制已有配置源（自动生成不重复名称并预填配置）、编辑时重命名并迁移缓存快照
- [x] 解析并展示响应头 `Subscription-Userinfo` 的上传/下载/总量进度条与到期时间（若提供）
- [x] 每个源展示上次成功时间、下次自动刷新时间、最近错误历史列表

---

## 阶段 4：可观测性、诊断与规则增强

### 4.1 概览增强
- [x] 流量图支持时间范围：60s / 5m / 30m / 1h
- [x] 显示运行时长、进程启动时间、版本/系统信息
- [x] 当前配置摘要卡片：代理数、策略组数、规则数、Provider 数
- [x] 聚合警告：配置源拉取失败、Provider 更新失败、端口监听异常、TUN 权限错误等
- [x] Top 统计：Top 域名、Top 代理、Top 规则命中

### 4.2 连接页面增强
- [x] 每条连接实时速率（基于相邻快照计算）
- [x] 快速筛选 chip：代理、规则、进程、来源 IP、网络类型
- [x] 按代理/规则批量关闭连接
- [x] 连接详情跳转到对应规则/代理/Provider
- [x] 连接历史或最近关闭记录（如内核支持）

### 4.3 DNS 与网络诊断
- [x] DNS 查询历史与结果收藏
- [x] 查看当前 DNS 监听/上游状态（结合阶段 2 DNS 配置）
- [x] Fake-IP 映射查询/列表（如后续内核提供 API）
- [x] 端口占用与监听检查指引（端口被占用时给出具体端口与错误）
- [x] 配置体检页：规则引用缺失、Provider 地址不可达、Geo 文件缺失、配置源失败等

### 4.4 规则增强
- [x] 规则禁用状态持久化方案（稳定标识：规则类型+内容+目标+配置哈希，避免索引变化误用；实现采用「类型+内容+目标」SHA-256 稳定键，配置重载后仍能匹配保持）
- [x] 规则启停变更的持久化/还原
- [x] 按子规则（`sub-rules`）分组展示
- [x] 从规则跳转到目标代理组/Provider
- [x] 命中统计按时间窗口展示

### 4.5 Provider 增强
- [x] 健康检查任务进度与成功/失败统计
- [x] Provider 失败原因与上次成功时间
- [x] Provider 配置只读详情与快速编辑（URL/interval/proxy/header/filter 等）
- [x] 节点按延迟/存活/Provider 排序与批量筛选

---

## 阶段 5：运维、安全与产品化（当前迭代，内核侧）

### 5.1 运维操作
- [x] 概览维护操作聚合：更新 Geo、更新外部 UI、重载、重启、导出诊断信息
- [x] 外部 UI 更新按钮（接入已有 `POST /upgrade/ui`）
- [x] Geo 自动更新开关与间隔可视化（结合阶段 2）
- [x] 诊断信息包导出（版本、配置摘要、最近日志、错误列表，自动脱敏 URL/密钥）

### 5.2 安全与审计
- [x] API 操作审计日志（配置源切换、设置修改、重启等）
- [x] 服务配置 secret 修改后强制重新认证提示
- [x] 控制面监听地址风险提示（`0.0.0.0` 暴露告警）
- [ ] 可选多用户/只读访问（如产品需要；当前产品形态暂不需要，未实现）

### 5.3 操作系统集成（内核 API 之外）
- [ ] 系统代理开关（OS 级设置，需要在客户端/启动器层实现）
- [ ] 开机自启、托盘、退出行为
- [ ] 桌面前端多语言（当前为中文界面）

> 说明：5.3 各项属于内核 API 之外的客户端/启动器层能力（操作系统级系统代理设置、开机自启/托盘/退出行为、桌面前端多语言）。当前仓库仅包含 mihomo 内核与内置 Web 控制台，本阶段未实现，留待独立客户端/启动器项目处理。

---

## 复盘修复记录（基线 / 阶段 1-5）

在不实现 5.3 客户端层能力和可选多用户/只读访问的前提下，对基线及阶段 1-5 内核侧实现进行逐项复盘并修复：

- **基线与配置生命周期**
  - 显式 `-config` / stdin 启动时也确保 `<home>` 配置目录创建，避免缓存/审计无法落盘。
  - `PATCH /configs` 临时 YAML 应用后同步有效配置快照，使摘要、差异和健康诊断与运行态一致。
  - 连接列表 WebSocket 的 `interval` 在升级前校验并限制范围，修复 `interval <= 0` 触发 ticker panic 的问题。
  - TUN 的 `disable-icmp-forwarding` 接入 `/configs` 请求结构与持久化，修复设置页开关无法生效。
  - `/debug` 调试接口纳入控制面鉴权并按当前日志级别动态开放，前端调试入口改为带认证请求。
- **配置源、差异与备份**
  - 修复刷新非生效本地源会错误改写 `currentSource` 的问题。
  - 远程源缓存增加 URL 指纹校验、SHA-256 完整性校验和 `Last-Modified` 304 处理；切换 URL 后不会误用旧缓存。
  - 配置源激活先持久化 service.yaml 再应用运行态，失败时回滚 service.yaml 与远程缓存；缓存回退状态和错误不再被成功应用逻辑清除；无缓存远端失败记录错误状态并保持原运行配置。
  - `POST /configs/diff` 对远程源优先拉取最新内容，拉取失败才回退缓存快照；配置源页刷新当前生效源也展示差异确认弹窗。
  - 备份恢复 service.yaml 时同步热切换运行态 secret 并返回重新认证标记；备份面板处理强制重新认证/重启提示；手动备份同时覆盖自定义本地配置源；恢复/编辑失败回滚兼容空文件，重命名不存在同名源返回错误。
  - 配置源名称拒绝路径分隔符；配置源编辑重命名后保存失败时回滚重命名。
- **观测、诊断、规则与 Provider**
  - 修复 Top 统计首次观测到 0 字节连接时漏计连接数，并处理连接后续获得域名归属。
  - 配置体检覆盖子规则中的 GeoIP/GeoSite 引用，Provider 告警顺序稳定，暂停代理时 TUN 运行状态不再误报，仅配置 Unix/Pipe 时不再给出无效 secret 建议。
  - 规则窗口统计在重置统计时一并清空；规则禁用持久化增加串行保护，规则页始终提供“全部启用”以清理失效的持久化禁用键。
  - Proxy / Rule Provider 接口补充失败原因、上次成功时间、健康检查进度；Provider 全部更新跳过 Inline 代理 Provider。
  - DNS Fake-IP 在运行态映射不可用时回退持久化缓存列表；DNS 查询使用请求上下文。
  - 诊断导出/审计脱敏支持 JSON 与引号包裹的密钥值、非法 URL 中的用户信息，审计持久化路径与旧审计记录读取时也统一脱敏。
  - Storage 写入/删除与代理选择/取消固定纳入审计日志。
- **配置校验与安全**
  - 校验控制面 HTTP/TLS 监听地址格式与端口范围；运行态安全检查基于实际加载的控制面地址与认证状态，CLI 覆盖和待重启变更不再误判。
  - secret 清除后再次设置可在已安装认证中间件时立即热切换；认证状态与重启提示覆盖备份恢复和清除/重设流程。
  - 前端配置源/设置页区分“已启用配置源”和“当前回退运行配置源”，概览摘要修正监听与子规则组展示语义，嗅探覆盖徽标包含总开关覆盖。
  - Vite 开发代理补全 `/audit`、`/diagnostics`、`/backups`、`/overview`、`/upgrade` 等新增 API 路径。
- **第二轮深度复盘（并发、事务与边界）**
  - 配置生命周期：`ResolveActive` 在写入本地状态/远程缓存/当前源之前先校验 YAML 与 service 覆盖，无效远程配置不会污染缓存并回退到可用缓存或本地源；刷新循环生命周期增加独立互斥保护；service.yaml/配置源定义修改、重命名、删除与激活操作串行化，失败回滚并保留原配置；备份失败不再静默继续，恢复失败会回滚并返回错误；`UpdateSource` 修改代理/请求头也会清理旧缓存；`DeleteSource` 清理失效的当前源标识；备份 ID 拒绝 Windows 保留设备名。
  - 运行态一致性：`PATCH /configs` 校验端口、模式、日志级别、进程模式、TUN 协议栈等取值范围并在持久化失败时回滚运行时；TUN/TUIC 局部补丁不再意外关闭 `enable`；TUN 配置比较补齐 loopback 与端口排除字段，修改可即时生效；代理暂停/恢复同步停止/重启 NTP 与隧道状态；`proxy-enabled` 在 service 恢复与 SIGHUP 重载后同步到运行态，切换失败按切换前真实状态回滚；iptables 配置错误不再 `os.Exit(2)` 杀死进程；日志级别改为原子读写，规则窗口统计在配置重载后清空，Geo 自动更新支持运行时启停/间隔重建且无数据竞争。
  - 配置校验与安全：空/纯注释/非 mapping YAML 拒绝；无效或超限配置源/Provider 响应、缓存与备份完整性校验；控制面 Unix/Pipe 同样启用认证，Unix socket 权限收紧为 `0600` 且拒绝删除非 socket 路径；路径安全检查解析符号链接，防止链接逃逸；Provider 拉取错误统一脱敏；控制面请求体增加 32MB 上限；备份下载文件名使用校验后的 ID 防止响应头注入；MRS 解析校验计数/extra 边界并拒绝不支持的 classical 行为转换，避免 panic。
  - 数据与并发：Fake-IP 池/持久化刷写加锁并保护未初始化数据库；Provider Fetcher 校验 hash/updatedAt 并发访问；Top 统计合并关闭连接的尾部流量并限制内存条目，统计内存读取使用原子值；`URLTest` 分组测速尊重自定义 URL/期望状态；`sniffer-enabled` 跟随配置源时保留源总开关；DNS 禁用覆盖不再要求默认 nameserver。
  - 前端健壮性：连接页 WebSocket 断线后恢复轮询不再被旧快照遮蔽；`usePoll` 刷新请求排队不丢失；Sources/Advanced/DNS 在 `/service` 未加载时拒绝保存；Settings/Advanced 保存不再清空其他卡片未保存编辑，Settings 基本/TUN/TUIC 增加“恢复跟随配置源”，端口/数值字段校验非法输入，TUIC 用户密码保留逗号；Proxies 本地选择与测速缓存随服务端状态收敛，失败测速不再渲染满宽柱；Providers 节点测速使用 Provider 自定义 URL/期望状态，配置编辑异步响应防串写，订阅到期时间溢出保护；BackupsPanel 下载触发 401 重新认证；规则/代理/Provider 页面随 hash 查询变化更新；模态框支持 Escape 关闭、锁定滚动并自动聚焦；日志暂停期间缓存新日志，恢复后补显示；概览流量范围切换/失败清空旧数据，重载前展示 diff 与失败原因。

> 5.3 各项（系统代理、开机自启/托盘/退出、桌面前端多语言）以及可选多用户/只读访问仍保持未实现；相关说明见阶段 5 章节。

---

## 阶段 6：Dashboard 深度分析问题与能力补全（已完成）

> 来源：基于 `web/src`、`hub/route`、`hub/configmanager` 与 `config` 的只读深度分析（2026-12-27）。已按 P1 → P2 → P3 实施并补充前后端回归测试与构建产物。产品取舍：Connections 暂不扩展按筛选批量关闭，保留明确范围提示；`clash-for-android` 按需字段待 Android 产品需求确认后再暴露；Provider 无参数健康检查保留原有阻塞式 204 兼容，带自定义参数时同步返回 `results/total/success` 汇总，后续如确需后台任务再独立扩展；`/upgrade/geo` 保留为 `/configs/geo` 的兼容别名，Dashboard 主入口使用 `/configs/geo`。

### 6.1 P1：安全确认、状态一致性与关键交互

- [x] **[P1] 完善配置差异摘要覆盖范围**
  - `POST /configs/diff` 当前只比较 mode、端口、部分 TUN/DNS 字段、代理节点/策略组/规则/Provider；未覆盖 `sub-rules`、`hosts`、`sniffer`、`listeners`、`tunnels`、`iptables`、`ntp`、`geox-url`、`experimental`、`profile`、TLS、General 字段，以及 TUN/DNS 的其余字段。
  - 前端 `ConfigDiffView` 在 `changed=false` 时直接显示“与当前运行配置无差异”，会产生误判。
  - 验收：扩展 diff 覆盖全部可生效配置段，或显式返回未覆盖维度；仅修改任意配置项时 `changed=true` 且能展示具体变化；未覆盖维度不得使用绝对“无差异”文案；补充单字段变更测试。
- [x] **[P1] CLI 显式配置模式禁止被 Sources 操作绕过**
  - `-f` / `-config` / stdin 启动时，Sources 页仍显示可点击的启用/刷新/编辑内容入口；后端 `RefreshSource`、`ActivateSource` 未检查 `m.explicit`，点击 active source 刷新可能用配置源覆盖 CLI 运行配置。
  - `Overview` 重载确认也未检查 `explicit`，会错误用配置源计算差异（Settings 页已有 explicit 判断）。
  - 验收：explicit 模式下前端禁用或明确限制刷新/启用/内容编辑入口；后端对会改变运行态的源操作返回 409/400；Overview 与 Settings 行为一致；补充 explicit 模式回归测试。
- [x] **[P1] Settings 重载/临时应用/还原后清理 dirty 状态**
  - `dirtyRef` 仅在保存成功或单卡恢复时清除；`confirmReloadCurrentSource`、`reloadConfigFile`、`applyYaml`、`restoreConfig` 成功后未清除，导致表单继续显示旧值，后续保存可能覆盖刚重载的配置。
  - 验收：成功重载/从文件加载/临时应用 YAML/一键还原后，基本设置、TUN、TUIC 表单与最新服务端配置同步；对未保存编辑有明确的保留/丢弃提示策略。
- [x] **[P1] WebSocket 认证失败识别与日志页面降级**
  - `useWebSocket` 在 `onclose` 无条件指数退避重连；WebSocket 401 无法读取状态码，Logs 页仅依赖 WebSocket 且 AppContext 不轮询 `/configs`，secret 变化或内核重启后可能永久卡在“连接中…”。
  - 后端 `/logs` 已支持非 WebSocket 流式 HTTP 响应，可作为降级方案。
  - 验收：连续失败时通过带认证的 REST 探测识别 401 并触发全局重新认证；Logs 提供明确断开/重试状态；WebSocket 不可用时可使用 HTTP 流或至少提示用户手动重连。
- [x] **[P1] 前端 URL 脱敏与后端规则对齐**
  - `web/src/lib/format.ts` 的 `maskURL` 只遮蔽 query 和 userinfo，未遮蔽 fragment 与 token 风格 path segment；后端 `redact.URL` 已处理，导致 Sources、Settings、CurrentSelectionBar 可能暴露订阅 token。
  - 验收：path 中的长 token、fragment、query 值均按后端同等规则脱敏；补充前端 URL 脱敏测试。
- [x] **[P1] 统一整数输入校验与后端范围校验**
  - DNS 的 `fake-ip-ttl` / `listen-routing-mark` / `cache-max-size`，Advanced 的 routing-mark/Keep-Alive/Geo 间隔/NTP 端口与间隔，Sources 的 interval/timeout/size-limit/routing-mark，Overview 的 Geo 间隔，Proxies 的测速超时均存在 `parseInt` 截断或静默转 0/默认值的问题。
  - `/service` 更新与 `PATCH /configs` 的数值范围校验也不完整；例如 Geo 自动更新开启且间隔为 0 时，`RegisterGeoUpdater` 只记日志并退出。
  - 验收：前端统一复用严格整数解析并阻止非法输入；后端校验所有可写数值范围；Geo 自动更新开启时 interval 至少为 1；错误信息能定位到具体字段。

### 6.2 P2：底层已有字段与 API 能力贯通

- [x] **[P2] TUN 端口排除字段接入 API 与 Settings**
  - 底层 `RawTun` / `LC.Tun` / `parseTun` 已支持 `exclude-src-port`、`exclude-src-port-range`、`exclude-dst-port`、`exclude-dst-port-range`；补齐 `tunSchema`、`TunConfig`、Settings 表单与持久化。
  - 验收：四个字段可查看、编辑、保存、恢复跟随配置源，并通过配置解析校验与 API 往返测试。
- [x] **[P2] TUIC 扩展字段接入 API 与 Settings**
  - 补齐 `client-auth-type`、`client-auth-cert`、`ech-key`、`max-datagram-frame-size`、`mux-option` 到 `tuicServerSchema`、`TuicServerConfig`、Settings TUIC 表单；`mux-option` 提供 JSON 或分组表单编辑。
  - 验收：字段可保存并实际传入 `LC.TuicServer`；提供 partial patch 不丢失字段的测试。
- [x] **[P2] DNS 字段与状态接口补齐**
  - 暴露 `ipv6-timeout`、`proxy-server-nameserver-policy`；同步补齐 `/dns/status` 返回字段，并统一 `direct-follow-policy` 与 `direct-nameserver-follow-policy` 的命名。
  - 验收：DNS 表单可编辑两个新字段，状态接口与 `RawDNS` 字段一致，旧字段名按兼容策略处理。
- [x] **[P2] 配置 diff / validate 的 payload 与 path 能力接入前端**
  - 后端 `POST /configs/diff` 与 `POST /configs/validate` 已支持 `payload`、`path`；Settings 的临时 YAML/指定文件加载、Sources 本地内容编辑目前未使用差异确认。
  - 验收：应用临时 YAML、从文件加载、保存本地源内容前可按需展示与当前运行配置的差异；解析/差异失败时明确提示且不阻断用户修正；Sources 内容编辑关闭前检查未保存状态。
- [x] **[P2] Provider 级健康检查支持自定义参数**
  - 单节点 `/proxies/{name}/delay` 与 provider 节点 healthcheck 已支持 `url` / `timeout` / `expected`；provider 级 `/providers/proxies/{providerName}/healthcheck` 尚未解析查询参数，前端也只有固定触发按钮。
  - 验收：Provider 级健康检查支持可选 `url`、`timeout`、`expected`，并与单节点语义一致；考虑将长耗时健康检查改为后台任务并立即返回任务状态。
- [x] **[P2] 子规则组统计与禁用能力**
  - 当前 `parseRules` 仅包装顶层规则，`getRules` 返回的 `subRules` 没有 `extra`，Rules 页子规则表格只读且无命中/未命中统计。
  - 验收：明确产品是否要求子规则独立统计/启停；若需要，后端包装子规则并支持稳定键禁用与窗口统计，前端展示开关与命中数据。
- [x] **[P3] Connections 按当前筛选批量关闭扩展**
  - 当前 `DELETE /connections` 仅支持 `proxy` 与 `rule` 过滤条件；页面已明示搜索、进程、来源 IP、网络类型筛选不参与批量关闭。
  - 验收：若产品需要“关闭当前筛选结果”，扩展后端过滤参数并与前端当前筛选保持一致；否则保留明确提示即可。

### 6.3 P2：页面健壮性、状态同步与可观测性

- [x] **[P2] DNS 编辑体验、Fake-IP 联动与分页**
  - 修复展开/收起 DNS 配置时无条件 `syncDnsForm` 覆盖未保存编辑的问题；保存/恢复 DNS 后刷新 Fake-IP 映射；Fake-IP 列表支持后端上限 1000 的分页或加载更多。
  - 验收：折叠再展开不丢失未保存编辑；保存 DNS 后 Fake-IP 卡片状态同步刷新；列表数量与后端 `total`/limit 一致。
- [x] **[P2] Geo 自动更新文案修正**
  - Overview 与 Diagnostics 仍写“下次内核启动时注册/生效”，实际后端已支持运行时重建 Geo 更新任务。
  - 验收：文案更新为“保存后立即重建/生效”，状态展示与实际任务注册状态一致。
- [x] **[P2] Overview 重载差异源与 Settings 对齐**
  - Overview 重载确认使用 `currentConfigSource || activeConfigSource`，而 `/configs/reset` 重载 active source；在远程源失败回退本地 fallback 时，差异可能与实际重载对象不一致。Settings 使用 `active` 并处理 explicit。
  - 验收：Overview 使用 `activeConfigSource` 计算差异，显式模式显示明确提示；fallback 场景差异与实际重载目标一致。
- [x] **[P2] Experimental 配置生效性修复**
  - `experimental.fingerprints` 可编辑但 `parseExperimental` 完全忽略；QUIC GSO/ECN 开关在开启时会把对应环境变量设为 `true`，但关闭时没有清除/设回 false，运行中关闭可能不生效。
  - 验收：明确 fingerprints 语义并实现或从 UI/Types/Schema 移除；QUIC 开关关闭时显式清除环境变量或通过运行时配置控制。
- [x] **[P2] 列表页请求错误状态**
  - Rules、Providers、Sources 请求失败时未展示 `poll.error`，直接落入“暂无规则/Provider/配置源”空状态；DNS `/service` 加载失败被静默忽略。
  - 验收：请求失败显示错误卡片与重试入口；已有旧数据时显示“刷新失败，数据可能已过期”。
- [x] **[P2] 结构化日志字段解析增强**
  - `splitStructuredLog` 当前只提取 `[module]`，大量 `key=value` 风格日志（如 `rAddr=... lAddr=...`、`packetLength=...`、`prefixes=... routes=...`）未被拆为 `fields`，影响日志字段搜索、展示与导出。
  - 验收：在保持普通日志不被误拆的前提下解析常见 `key=value`/引号值，覆盖边界测试。
- [x] **[P2] Overview Top 规则跳转与零命中展示**
  - Top 规则点击使用 `item.target` 搜索，容易匹配大量同目标规则而非目标规则；后端 Top 列表未过滤 0 命中规则，无命中时不会进入空状态。
  - 验收：点击可定位到对应规则（按 index 高亮或按 payload/完整规则搜索）；0 命中时不展示伪 Top 排名或明确显示暂无命中。
- [x] **[P2] 低优先级状态同步修复**
  - Sources 删除配置源后派发 `mihomo-backups-changed`，刷新自动生成的删除前备份；
  - Connections 关闭当前连接后关闭/更新详情弹窗，避免展示过期数据；
  - AppContext 在内核重启/重连恢复后重新拉取 `/version`，更新运行时长与 PID；
  - Settings 调试接口 401 走全局重新认证；Audit 搜索增加防抖。

### 6.4 后端 API、契约与校验收口

- [x] **[P2] 校验并修复安全诊断的 Unix/Pipe 建议**
  - 复盘记录已声明“仅配置 Unix/Pipe 时不再给出无效 secret 建议”，但当前 `buildHealthReport` 仍对仅 Unix/Pipe 控制面给出 secret 建议，前端也对 Unix/Pipe 显示“未设置密钥”危险徽标。
  - 验收：按最终产品语义统一后端建议与前端徽标；补充 Unix/Pipe-only 诊断测试。
- [x] **[P2] 清理无效与不一致的 API 契约**
  - `configSchema` 中 `tcptun-config` / `udptun-config` 被 JSON 接受但无任何处理，返回 204 却静默忽略；建议移除或实现；
  - `ConfigSummary.subRuleCount` 实际为子规则组数，`RuleCheckDiagnostics.subRuleCount` 为子规则条数且 total 含子规则；建议拆分命名或补充字段；
  - `queryDNS` 对空 `name` 未显式校验，应返回 400。
- [x] **[P2] 复盘已有能力参数与分页利用**
  - Audit 支持 `action` 过滤与最高 500 条，页面固定 200 条且无 action 过滤/分页；
  - Connections 历史接口最高 200 条，页面固定 50 条；
  - DNS Fake-IP 接口最高 1000 条，页面固定 200 条。
  - 验收：根据数据量提供分页/加载更多或合理说明上限，并暴露已有过滤参数。
- [x] **[P3] API 清理与可维护性（`clash-for-android` 按需求暂缓）**
  - 明确 `/upgrade/geo` 与 `/configs/geo` 的主入口关系：Dashboard 使用 `/configs/geo` 为主入口，`/upgrade/geo` 保留为兼容别名并在路由处注释说明；
  - 按需暴露 `clash-for-android` 字段（Android 产品需求确认后再做；本轮未暴露）；
  - 评估 Provider 健康检查阻塞式接口的超时/异步化：保留无参数阻塞式契约兼容，自定义参数路径按超时与并发限制返回汇总结果，暂不引入后台任务契约；
  - Modal 增加焦点循环与关闭后焦点恢复，补足键盘可访问性。

### 建议迭代拆分

| 批次 | 建议内容 | 核心验收 |
|---|---|---|
| 6A（安全与正确性） | 6.1 全部 P1：diff 完整性、explicit 模式保护、Settings dirty、WS 认证、URL 脱敏、数值校验 | 无误导性“无差异”/覆盖 CLI 配置/过期表单；非法数值不写入；认证失效可恢复 |
| 6B（配置能力补齐） | 6.2：TUN/TUIC/DNS 字段、diff payload/path 预览、Provider/子规则能力；6.3 中 DNS/Geo/Experimental | 底层已有字段均可在 UI/API 闭环配置并验证生效；配置确认链路完整 |
| 6C（健壮性与体验） | 6.3 其余项、6.4 契约收口、P3 清理 | 错误明确可见、状态同步、API 命名/校验一致、测试与文档更新 |

---

## 迭代建议

1. **每轮迭代选 2-4 个相互关联的能力**，例如：
   - 配置可视化：DNS 配置 + Sniffer 完整配置
   - 配置源增强：内容预览/编辑 + 保存前校验 + 差异确认
   - 观测增强：概览统计 + 连接速率 + 规则/Provider 诊断
2. **每次迭代必须包含**
   - 后端/前端代码与单元测试
   - `pnpm build` 更新 `hub/route/webui/dist`
   - 真实二进制启动 + API + 浏览器交互验证
   - 更新本文档勾选状态
3. **回退与安全优先**
   - 所有持久化写入必须是原子写（当前 service.yaml 已有）
   - 涉及监听/重启的操作必须有明确提示和失败回滚/保持原配置行为

---

## 状态记录

| 迭代 | 内容 | 状态 | 提交 |
|---|---|---|---|
| 基线 | 本地 service 配置、代理总开关持久化、当前配置源/线路展示、Storage/维护交互优化 | 已完成 | 截至 `3fb8a339` |
| 阶段 1 | 日志增强、节点详情与测速设置、规则统计重置、Provider 批量更新 | 已完成（除标注未完成项） | 当前迭代 |
| 阶段 2 | DNS / Sniffer / 高级配置 / Hosts / Listeners / Tunnels / 控制面完整配置 | 已完成 | 当前迭代 |
| 阶段 3 | 配置源内容管理、差异确认、备份回滚、源测试/复制/重命名/错误历史 | 已完成 | 当前迭代 |
| 阶段 4 | 可观测性、诊断、规则持久化增强 | 已完成 | 当前迭代 |
| 阶段 5 | 运维操作、审计与安全检查（内核侧）；客户端/启动器 OS 集成待独立实现 | 内核侧已完成 | 当前迭代 |
| 复盘修复 | 基线 / 阶段 1-5 代码复盘、边界与安全修复 | 已完成 | 本次迭代 |
| 阶段 6 | Dashboard 深度分析问题：P1 安全/状态一致性、底层字段补齐、API 契约与体验优化（`clash-for-android` 按需求暂缓） | 已完成 | 当前迭代 |
