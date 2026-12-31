export type Mode = 'rule' | 'global' | 'direct';
export type LogLevel = 'debug' | 'info' | 'warning' | 'error' | 'silent';

export interface DelayHistory {
  time: string;
  delay: number;
}

export interface ProxyState {
  alive: boolean;
  history: DelayHistory[] | null;
}

export interface Proxy {
  name: string;
  type: string;
  id?: string;
  alive?: boolean;
  history?: DelayHistory[];
  extra?: Record<string, ProxyState>;
  udp?: boolean;
  uot?: boolean;
  xudp?: boolean;
  tfo?: boolean;
  mptcp?: boolean;
  smux?: boolean;
  interface?: string;
  routingMark?: number;
  'routing-mark'?: number;
  'provider-name'?: string;
  'dialer-proxy'?: string;
  now?: string;
  all?: string[];
  testUrl?: string;
  expectedStatus?: string;
  fixed?: string;
  hidden?: boolean;
  icon?: string;
  emptyFallback?: string;
  server?: string;
  port?: number;
  addr?: string;
  [key: string]: unknown;
}

export interface TunConfig {
  enable: boolean;
  device: string;
  stack: string;
  'dns-mode': string;
  'dns-hijack': string[] | null;
  'auto-route': boolean;
  'auto-detect-interface': boolean;
  mtu: number;
  gso: boolean;
  'gso-max-size': number;
  'inet4-address'?: string[];
  'inet6-address'?: string[];
  'iproute2-table-index'?: number;
  'iproute2-rule-index'?: number;
  'auto-redirect'?: boolean;
  'auto-redirect-input-mark'?: number;
  'auto-redirect-output-mark'?: number;
  'auto-redirect-iproute2-fallback-rule-index'?: number;
  'loopback-address'?: string[];
  'strict-route'?: boolean;
  'route-address'?: string[];
  'route-address-set'?: string[];
  'route-exclude-address'?: string[];
  'route-exclude-address-set'?: string[];
  'include-interface'?: string[];
  'exclude-interface'?: string[];
  'include-uid'?: number[];
  'include-uid-range'?: string[];
  'exclude-uid'?: number[];
  'exclude-uid-range'?: string[];
  'exclude-src-port'?: number[];
  'exclude-src-port-range'?: string[];
  'exclude-dst-port'?: number[];
  'exclude-dst-port-range'?: string[];
  'include-android-user'?: number[];
  'include-package'?: string[];
  'exclude-package'?: string[];
  'include-mac-address'?: string[];
  'exclude-mac-address'?: string[];
  'endpoint-independent-nat'?: boolean;
  'udp-timeout'?: number;
  'icmp-timeout'?: number;
  'disable-icmp-forwarding'?: boolean;
  'congestion-controller'?: string;
  'file-descriptor'?: number;
  'inet4-route-address'?: string[];
  'inet6-route-address'?: string[];
  'inet4-route-exclude-address'?: string[];
  'inet6-route-exclude-address'?: string[];
  recvmsgx?: boolean;
  sendmsgx?: boolean;
  'processors-per-channel'?: number;
}

export interface MuxBrutalConfig {
  enabled: boolean;
  up?: string;
  down?: string;
}

export interface MuxOptionConfig {
  padding?: boolean;
  brutal?: MuxBrutalConfig;
}

export interface TuicServerConfig {
  enable: boolean;
  listen: string;
  token?: string[] | null;
  users?: Record<string, string> | null;
  certificate: string;
  'private-key': string;
  'client-auth-type'?: string;
  'client-auth-cert'?: string;
  'ech-key'?: string;
  'congestion-controller'?: string;
  'max-idle-time'?: number;
  'authentication-timeout'?: number;
  alpn?: string[] | null;
  'max-udp-relay-packet-size'?: number;
  'max-datagram-frame-size'?: number;
  cwnd?: number;
  'bbr-profile'?: string;
  'mux-option'?: MuxOptionConfig | null;
}

export interface GeneralConfig {
  port: number;
  'socks-port': number;
  'redir-port': number;
  'tproxy-port': number;
  'mixed-port': number;
  'ss-config': string;
  'vmess-config': string;
  authentication?: string[] | null;
  'skip-auth-prefixes'?: string[] | null;
  'lan-allowed-ips'?: string[] | null;
  'lan-disallowed-ips'?: string[] | null;
  'allow-lan': boolean;
  'bind-address': string;
  'inbound-tfo'?: boolean;
  'inbound-mptcp'?: boolean;
  tun: TunConfig;
  'tuic-server'?: TuicServerConfig;
  mode: Mode;
  'unified-delay'?: boolean;
  'log-level': LogLevel;
  ipv6: boolean;
  'interface-name': string;
  'routing-mark'?: number;
  'geox-url'?: { geoip: string; mmdb: string; asn: string; geosite: string };
  'geo-auto-update'?: boolean;
  'geo-update-interval'?: number;
  'geodata-mode'?: boolean;
  'geodata-loader'?: string;
  'geosite-matcher'?: string;
  'tcp-concurrent': boolean;
  'find-process-mode': 'strict' | 'always' | 'off';
  sniffing: boolean;
  'global-ua'?: string;
  'etag-support'?: boolean;
  'keep-alive-idle'?: number;
  'keep-alive-interval'?: number;
  'disable-keep-alive'?: boolean;
}

export interface RuleExtra {
  disabled: boolean;
  hitCount: number;
  hitAt: string;
  missCount: number;
  missAt: string;
  windowHits?: number;
  windowMisses?: number;
}

export interface RulesResponse {
  rules: RuleItem[];
  subRules?: Record<string, RuleItem[]> | null;
  window?: number;
}

export interface ClosedConnection extends TrackerInfo {
  closedAt: string;
}

export interface ConnectionHistoryResponse {
  connections: ClosedConnection[] | null;
  limit: number;
}

export interface RuleItem {
  index: number;
  type: string;
  payload: string;
  proxy: string;
  size: number;
  extra?: RuleExtra;
}

export interface Metadata {
  network: 'tcp' | 'udp' | string;
  type: string;
  sourceIP: string;
  destinationIP: string;
  sourcePort: string | number;
  destinationPort: string | number;
  inboundIP: string;
  inboundPort: string | number;
  inboundName?: string;
  inboundUser?: string;
  host: string;
  dnsMode?: string;
  uid?: number;
  process?: string;
  processPath?: string;
  specialProxy?: string;
  specialRules?: string;
  remoteDestination?: string;
  sniffHost?: string;
  dscp?: number;
}

export interface TrackerInfo {
  id: string;
  metadata: Metadata;
  upload: number;
  download: number;
  start: string;
  chains: string[] | null;
  providerChains: string[] | null;
  rule: string;
  rulePayload: string;
}

export interface ConnectionsSnapshot {
  downloadTotal: number;
  uploadTotal: number;
  connections: TrackerInfo[] | null;
  memory: number;
}

export interface SubscriptionInfo {
  Upload?: number;
  Download?: number;
  Total?: number;
  Expire?: number;
  upload?: number;
  download?: number;
  total?: number;
  expire?: number;
}

export interface HealthCheckStatus {
  running: boolean;
  startedAt?: string;
  finishedAt?: string;
  total: number;
  completed: number;
  success: number;
  failed: number;
}

export interface ProviderStatusFields {
  lastError?: string;
  lastErrorAt?: string;
  lastSuccessAt?: string;
  healthCheck?: HealthCheckStatus | null;
}

export interface ProxyProvider extends ProviderStatusFields {
  name: string;
  type: string;
  vehicleType: string;
  proxies: Proxy[] | null;
  testUrl?: string;
  expectedStatus?: string;
  updatedAt?: string;
  subscriptionInfo?: SubscriptionInfo | null;
}

export interface RuleProvider extends ProviderStatusFields {
  behavior: string;
  format: string;
  name: string;
  ruleCount: number;
  type: string;
  vehicleType: string;
  updatedAt: string;
  payload?: string[] | null;
}

export interface ProviderConfigInfo {
  kind: string;
  name: string;
  config: Record<string, unknown>;
  editable: boolean;
  reason?: string;
  sourceName?: string;
  sourceType?: string;
}

export interface TrafficData {
  up: number;
  down: number;
  upTotal: number;
  downTotal: number;
}

export interface MemoryData {
  inuse: number;
  oslimit: number;
}

export interface LogField {
  key: string;
  value: string;
}

export interface LogEntry {
  type: string;
  payload: string;
  time?: number;
  timeText?: string;
  fields?: LogField[];
}

export interface StructuredLogEntry {
  time?: string;
  level?: string;
  message?: string;
  fields?: LogField[];
}

export interface DNSRecord {
  name: string;
  type: number;
  TTL: number;
  data: string;
}

export interface DNSResponse {
  Status: number;
  Question?: Array<{ Name: string; Qtype: number; Qclass: number }>;
  TC?: boolean;
  RD?: boolean;
  RA?: boolean;
  AD?: boolean;
  CD?: boolean;
  Answer?: DNSRecord[];
  Authority?: DNSRecord[];
  Additional?: DNSRecord[];
}

export interface VersionInfo {
  meta: boolean;
  version: string;
  os?: string;
  arch?: string;
  goVersion?: string;
  pid?: number;
  startedAt?: string;
  uptime?: number;
}

export interface TrafficHistoryPoint {
  time: number;
  up: number;
  down: number;
}

export interface TrafficHistoryResponse {
  range: number;
  bucketSeconds: number;
  points: TrafficHistoryPoint[];
}

export interface ConfigSummary {
  proxyCount: number;
  proxyGroupCount: number;
  ruleCount: number;
  subRuleCount: number;
  subRuleGroupCount?: number;
  proxyProviderCount: number;
  ruleProviderCount: number;
  providerCount: number;
  listenerCount: number;
  disabledRuleCount: number;
  configSourceCount: number;
  activeConfigSource?: string;
  currentConfigSource?: string;
  proxyPaused: boolean;
  secretSet?: boolean;
  controlExposed?: boolean;
  geoAutoUpdate?: boolean;
  geoUpdateInterval?: number;
  externalUI?: string;
  externalUIURL?: string;
  explicit?: boolean;
}

export interface SecurityCheck {
  name: string;
  address: string;
  enabled: boolean;
  exposed: boolean;
  loopback: boolean;
  secretSet: boolean;
  secretApplicable?: boolean;
  risk?: 'error' | 'warning' | string;
  message?: string;
}

export interface SecurityDiagnostics {
  secretSet: boolean;
  exposed: boolean;
  riskLevel: 'ok' | 'warning' | 'error' | string;
  checks: SecurityCheck[] | null;
  recommendations?: string[] | null;
}

export interface AuditEntry {
  id: number;
  time: string;
  category: string;
  action: string;
  method?: string;
  path?: string;
  target?: string;
  detail?: string;
  result: 'ok' | 'error' | string;
  error?: string;
  remoteAddr?: string;
  durationMs?: number;
}

export interface AuditResponse {
  entries: AuditEntry[] | null;
  total: number;
  limit: number;
  persisted: boolean;
}

export interface ServiceUpdateResponse {
  status: string;
  'restart-required': boolean;
  'secret-changed'?: boolean;
  'secret-applied'?: boolean;
  'reauth-required'?: boolean;
}

export interface PortStatus {
  name: string;
  desired: number;
  actual: number;
  listening: boolean;
  address?: string;
  note?: string;
}

export interface GeoFileStatus {
  name: string;
  path: string;
  exists: boolean;
  size: number;
}

export interface NetworkDiagnostics {
  proxyPaused: boolean;
  ports: PortStatus[] | null;
  tunDesired: boolean;
  tunEnabled: boolean;
  tunStack: string;
  tunDevice?: string;
  dnsRunning: boolean;
  dnsListen?: string;
}

export interface HealthWarning {
  severity: 'error' | 'warning' | 'info' | string;
  category: string;
  title: string;
  message: string;
  target?: string;
  action?: string;
  time?: string;
}

export interface RuleCheckDiagnostics {
  total: number;
  subRuleGroups: number;
  subRuleCount: number;
  missingProviders: string[] | null;
  missingTargets: string[] | null;
}

export interface HealthReport {
  status: 'ok' | 'warning' | 'error' | string;
  checkedAt: string;
  warnings: HealthWarning[] | null;
  summary: ConfigSummary;
  network: NetworkDiagnostics;
  geoFiles: GeoFileStatus[] | null;
  ruleChecks?: RuleCheckDiagnostics;
  security?: SecurityDiagnostics;
}

export interface TopStat {
  name: string;
  upload: number;
  download: number;
  total: number;
  connections: number;
}

export interface TopRuleStat {
  index: number;
  rule: string;
  type?: string;
  payload?: string;
  target: string;
  hits: number;
  misses: number;
}

export interface TopStats {
  topDomains: TopStat[] | null;
  topProxies: TopStat[] | null;
  topRules: TopRuleStat[] | null;
  updatedAt: string;
}

export interface DNSStatus {
  running: boolean;
  enable: boolean;
  listen: string;
  'enhanced-mode': string;
  nameserver: string[];
  fallback: string[];
  'default-nameserver': string[];
  'nameserver-policy'?: Record<string, unknown> | null;
  'proxy-server-nameserver': string[];
  'proxy-server-nameserver-policy'?: Record<string, unknown> | null;
  'direct-nameserver': string[];
  'direct-nameserver-follow-policy'?: boolean;
  'fake-ip-range': string;
  'fake-ip-range6'?: string;
  'fake-ip-filter'?: string[];
  'fake-ip-filter-mode'?: string;
  'fake-ip-disable-mapping'?: boolean;
  'fake-ip-enabled': boolean;
  'fake-ip-ttl': number;
  'cache-algorithm': string;
  'cache-max-size': number;
  'prefer-h3': boolean;
  ipv6: boolean;
  'ipv6-timeout'?: number;
  'respect-rules': boolean;
  'use-hosts': boolean;
  'use-system-hosts': boolean;
  'fallback-filter': { geoip: boolean; 'geoip-code': string; ipcidr: string[]; domain: string[]; geosite: string[] };
  'fallback-lazy-query'?: boolean;
  'listen-routing-mark': number;
  'direct-follow-policy': boolean;
}

export interface FakeIPEntry {
  host: string;
  ip: string;
  family: string;
}

export interface FakeIPResponse {
  enabled: boolean;
  total: number;
  entries: FakeIPEntry[] | null;
}

export interface ProxyControlStatus {
  status?: 'ok' | 'partial' | 'error';
  ready?: string[];
  failed?: string[];
  enabled: boolean;
  paused: boolean;
}

export interface ConfigSource {
  name: string;
  type: 'local' | 'remote' | string;
  path?: string;
  url?: string;
  interval?: number;
  timeout?: number;
  'size-limit'?: number;
  proxy?: string;
  header?: Record<string, string>;
}

export interface SourceErrorEntry {
  time: string;
  error: string;
}

export interface SourceStatus extends ConfigSource {
  active: boolean;
  pending?: boolean;
  temporary?: boolean;
  updatedAt?: string;
  checkedAt?: string;
  fromCache?: boolean;
  lastError?: string;
  lastErrorAt?: string;
  lastSuccessAt?: string;
  errorHistory?: SourceErrorEntry[] | null;
  nextRefreshAt?: string;
  size?: number;
  sha256?: string;
  'subscription-user-info'?: string;
}

export interface SourceContentResponse {
  name: string;
  type: string;
  readonly: boolean;
  snapshot?: boolean;
  path?: string;
  content: string;
  size: number;
  sha256: string;
  updatedAt?: string;
  checkedAt?: string;
  'subscription-user-info'?: string;
}

export interface SourceTestResponse {
  status: string;
  type: string;
  size: number;
  sha256: string;
  updatedAt?: string;
  'subscription-user-info'?: string;
}

export interface DiffFieldChange {
  field: string;
  from: unknown;
  to: unknown;
}

export interface DiffSection {
  changed: boolean;
  fields: DiffFieldChange[] | null;
}

export interface NamedListDiff {
  fromCount: number;
  toCount: number;
  addedCount: number;
  removedCount: number;
  changedCount: number;
  added?: string[] | null;
  removed?: string[] | null;
  changed?: string[] | null;
  reordered?: boolean;
}

export interface ProviderDiff {
  proxyProviders: NamedListDiff;
  ruleProviders: NamedListDiff;
}

export interface DiffMode {
  from: string;
  to: string;
  changed: boolean;
}

export interface DiffCandidate {
  kind: string;
  name?: string;
  type?: string;
  path?: string;
  fromCache?: boolean;
  updatedAt?: string;
  sha256?: string;
}

export interface ConfigDiff {
  previewId: string;
  changed: boolean;
  mode: DiffMode;
  ports: DiffSection;
  general: DiffSection;
  tun: DiffSection;
  dns: DiffSection;
  sniffer: DiffSection;
  iptables: DiffSection;
  ntp: DiffSection;
  geoxUrl: DiffSection;
  experimental: DiffSection;
  profile: DiffSection;
  tuicServer: DiffSection;
  tls: DiffSection;
  hosts: NamedListDiff;
  listeners: NamedListDiff;
  tunnels: NamedListDiff;
  subRules: NamedListDiff;
  proxies: NamedListDiff;
  proxyGroups: NamedListDiff;
  rules: NamedListDiff;
  providers: ProviderDiff;
  candidate?: DiffCandidate;
}

export interface BackupMeta {
  id: string;
  kind: string;
  filename: string;
  source?: string;
  reason?: string;
  createdAt: string;
  size: number;
  sha256: string;
}

export interface BackupRecord extends BackupMeta {
  content: string;
}

export interface DnsFallbackFilterConfig {
  geoip: boolean;
  'geoip-code': string;
  ipcidr: string[];
  domain: string[];
  geosite: string[];
}

export interface DnsConfig {
  enable: boolean;
  'prefer-h3': boolean;
  ipv6: boolean;
  'ipv6-timeout': number;
  'use-hosts': boolean;
  'use-system-hosts': boolean;
  'respect-rules': boolean;
  nameserver: string[];
  fallback: string[];
  'fallback-filter': DnsFallbackFilterConfig;
  'fallback-lazy-query': boolean;
  listen: string;
  'listen-routing-mark': number;
  'enhanced-mode': string;
  'fake-ip-range': string;
  'fake-ip-range6': string;
  'fake-ip-filter': string[];
  'fake-ip-filter-mode': string;
  'fake-ip-disable-mapping': boolean;
  'fake-ip-ttl': number;
  'default-nameserver': string[];
  'cache-algorithm': string;
  'cache-max-size': number;
  'nameserver-policy': Record<string, unknown> | null;
  'proxy-server-nameserver': string[];
  'proxy-server-nameserver-policy'?: Record<string, unknown> | null;
  'direct-nameserver': string[];
  'direct-nameserver-follow-policy': boolean;
}

export interface SniffingConfig {
  ports: string[];
  'override-destination'?: boolean | null;
}

export interface SnifferConfig {
  enable: boolean;
  'override-destination': boolean;
  sniffing: string[];
  'force-domain': string[];
  'skip-src-address': string[];
  'skip-dst-address': string[];
  'skip-domain': string[];
  'port-whitelist': string[];
  'force-dns-mapping': boolean;
  'parse-pure-ip': boolean;
  sniff: Record<string, SniffingConfig>;
}

export interface ProfileConfig {
  'store-selected': boolean;
  'store-fake-ip': boolean;
}

export interface GeoXUrlConfig {
  geoip: string;
  mmdb: string;
  asn: string;
  geosite: string;
}

export interface ExperimentalConfig {
  'quic-go-disable-gso': boolean;
  'quic-go-disable-ecn': boolean;
  'dialer-ip4p-convert': boolean;
}

export interface NtpConfig {
  enable: boolean;
  server: string;
  port: number;
  interval: number;
  'dialer-proxy': string;
  'write-to-system': boolean;
}

export interface IPTablesConfig {
  enable: boolean;
  'inbound-interface': string;
  bypass: string[];
  'dns-redirect': boolean;
}

export interface TunnelConfig {
  network: string[];
  address: string;
  target: string;
  proxy: string;
}

export type ListenerConfig = Record<string, unknown>;

export interface TlsConfig {
  certificate: string;
  'private-key': string;
  'client-auth-type': string;
  'client-auth-cert': string;
  'ech-key': string;
  'custom-certifactes'?: string[] | null;
}

export interface ServiceConfigInfo {
  'proxy-enabled'?: boolean;
  'external-controller': string;
  'external-controller-tls'?: string;
  'external-controller-unix'?: string;
  'external-controller-pipe'?: string;
  'external-controller-routing-mark'?: number;
  'external-controller-cors'?: { 'allow-origins': string[] | null; 'allow-private-network': boolean };
  'external-ui': string;
  'external-ui-url': string;
  'external-ui-name': string;
  'external-doh-server': string;
  secret: string;
  tls?: TlsConfig;
  'config-sources'?: ConfigSource[];
  'active-config-source'?: string;
  'follow-source'?: string[];
  'disabled-rules'?: string[];
  mode?: Mode;
  'log-level'?: LogLevel;
  ipv6?: boolean;
  'sniffer-enabled'?: boolean;
  'tcp-concurrent'?: boolean;
  'find-process-mode'?: 'strict' | 'always' | 'off';
  'interface-name'?: string;
  'unified-delay'?: boolean;
  'routing-mark'?: number;
  'global-ua'?: string;
  'etag-support'?: boolean;
  'keep-alive-idle'?: number;
  'keep-alive-interval'?: number;
  'disable-keep-alive'?: boolean;
  'geo-auto-update'?: boolean;
  'geo-update-interval'?: number;
  'geodata-mode'?: boolean;
  'geodata-loader'?: string;
  'geosite-matcher'?: string;
  'inbound-tfo'?: boolean;
  'inbound-mptcp'?: boolean;
  authentication?: string[] | null;
  dns?: DnsConfig | null;
  sniffer?: SnifferConfig | null;
  hosts?: Record<string, unknown> | null;
  listeners?: ListenerConfig[] | null;
  tunnels?: TunnelConfig[] | null;
  iptables?: IPTablesConfig | null;
  ntp?: NtpConfig | null;
  'geox-url'?: GeoXUrlConfig | null;
  experimental?: ExperimentalConfig | null;
  profile?: ProfileConfig | null;
  tun?: TunConfig | null;
  'tuic-server'?: TuicServerConfig | null;
  port?: number;
  'socks-port'?: number;
  'redir-port'?: number;
  'tproxy-port'?: number;
  'mixed-port'?: number;
  'allow-lan'?: boolean;
  'bind-address'?: string;
  'ss-config'?: string;
  'vmess-config'?: string;
}

export interface EffectiveConfig {
  dns?: DnsConfig;
  sniffer?: SnifferConfig;
  hosts?: Record<string, unknown> | null;
  listeners?: ListenerConfig[] | null;
  tunnels?: TunnelConfig[] | null;
  iptables?: IPTablesConfig;
  ntp?: NtpConfig;
  'geox-url'?: GeoXUrlConfig;
  experimental?: ExperimentalConfig;
  profile?: ProfileConfig;
  'unified-delay'?: boolean;
  'routing-mark'?: number;
  'inbound-tfo'?: boolean;
  'inbound-mptcp'?: boolean;
  authentication?: string[] | null;
  'global-ua'?: string;
  'etag-support'?: boolean;
  'keep-alive-idle'?: number;
  'keep-alive-interval'?: number;
  'disable-keep-alive'?: boolean;
  'geo-auto-update'?: boolean;
  'geo-update-interval'?: number;
  'geodata-mode'?: boolean;
  'geodata-loader'?: string;
  'geosite-matcher'?: string;
  mode?: Mode;
  'log-level'?: LogLevel;
  ipv6?: boolean;
  'tcp-concurrent'?: boolean;
  'find-process-mode'?: 'strict' | 'always' | 'off';
  'interface-name'?: string;
  'sniffer-enabled'?: boolean;
}

export interface ServiceResponse {
  service: ServiceConfigInfo;
  effective?: EffectiveConfig;
  active: string;
  current: string;
  explicit: boolean;
  'home-dir': string;
  'service-path': string;
  'default-local': string;
  sources: SourceStatus[] | null;
  'restart-required': boolean;
}

export interface StorageEntry {
  key: string;
  size: number;
  updatedAt: string;
}

export interface ConfigSourcesResponse {
  active: string;
  current: string;
  explicit: boolean;
  sources: SourceStatus[] | null;
}

export interface GroupDelayResult {
  [name: string]: number;
}
