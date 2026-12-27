import { useEffect, useState, type FormEvent } from 'react';
import {
  AlertTriangle,
  Clock,
  CloudUpload,
  Globe2,
  Pencil,
  Plus,
  RefreshCw,
  RotateCcw,
  Route,
  Save,
  Server,
  Settings2,
  ShieldCheck,
  SlidersHorizontal,
  Trash2,
} from 'lucide-react';
import { api } from '../lib/api';
import { classNames, splitLines } from '../lib/format';
import { useApp } from '../context/AppContext';
import { Badge, Card, EmptyState, Field, Modal, Spinner, SwitchRow } from '../components/ui';
import type {
  EffectiveConfig,
  ExperimentalConfig,
  GeoXUrlConfig,
  IPTablesConfig,
  ListenerConfig,
  NtpConfig,
  ProfileConfig,
  ServiceConfigInfo,
  ServiceResponse,
  SniffingConfig,
  SnifferConfig,
} from '../types';

const PROTOCOLS = ['TLS', 'HTTP', 'QUIC'] as const;

interface AdvancedGeneralForm {
  unifiedDelay: boolean;
  routingMark: string;
  inboundTfo: boolean;
  inboundMptcp: boolean;
  authentication: string;
  globalUA: string;
  etagSupport: boolean;
  keepAliveIdle: string;
  keepAliveInterval: string;
  disableKeepAlive: boolean;
  geoAutoUpdate: boolean;
  geoUpdateInterval: string;
  geodataMode: boolean;
  geodataLoader: string;
  geositeMatcher: string;
}

interface SnifferForm {
  enable: boolean;
  overrideDest: boolean;
  forceDnsMapping: boolean;
  parsePureIp: boolean;
  forceDomain: string;
  skipDomain: string;
  skipSrcAddress: string;
  skipDstAddress: string;
  protocols: Record<string, { enabled: boolean; ports: string }>;
}

interface IpTablesForm {
  enable: boolean;
  inboundInterface: string;
  bypass: string;
  dnsRedirect: boolean;
}

interface NtpForm {
  enable: boolean;
  server: string;
  port: string;
  interval: string;
  dialerProxy: string;
  writeToSystem: boolean;
}

interface ProfileForm {
  storeSelected: boolean;
  storeFakeIp: boolean;
}

interface ExperimentalForm {
  fingerprints: string;
  quicDisableGso: boolean;
  quicDisableEcn: boolean;
  ip4pConvert: boolean;
}

interface HostEntry {
  domain: string;
  values: string;
}

interface TunnelEntry {
  network: string[];
  address: string;
  target: string;
  proxy: string;
}

const DEFAULT_SNIFFER: SnifferConfig = {
  enable: false,
  'override-destination': true,
  sniffing: ['TLS', 'HTTP', 'QUIC'],
  'force-domain': [],
  'skip-src-address': [],
  'skip-dst-address': [],
  'skip-domain': [],
  'port-whitelist': [],
  'force-dns-mapping': true,
  'parse-pure-ip': true,
  sniff: {
    TLS: { ports: ['443'] },
    HTTP: { ports: ['80'] },
    QUIC: { ports: ['443'] },
  },
};

const GENERAL_RESET_KEYS = [
  'unified-delay',
  'routing-mark',
  'inbound-tfo',
  'inbound-mptcp',
  'authentication',
  'global-ua',
  'etag-support',
  'keep-alive-idle',
  'keep-alive-interval',
  'disable-keep-alive',
  'geo-auto-update',
  'geo-update-interval',
  'geodata-mode',
  'geodata-loader',
  'geosite-matcher',
];

function pick<T>(overrideValue: T | null | undefined, effectiveValue: T | undefined, fallback: T): T {
  if (overrideValue !== undefined && overrideValue !== null) return overrideValue;
  if (effectiveValue !== undefined && effectiveValue !== null) return effectiveValue;
  return fallback;
}

function hasValue<T>(value: T | null | undefined): boolean {
  return value !== undefined && value !== null;
}

function toNumber(value: string): number {
  const parsed = Number.parseInt(value, 10);
  return Number.isFinite(parsed) ? parsed : 0;
}

function splitTokens(value: string): string[] {
  return value
    .split(/[\s,]+/)
    .map((item) => item.trim())
    .filter(Boolean);
}

function joinTokens(values: string[] | null | undefined): string {
  return (values ?? []).join('\n');
}

function parseHostsImport(text: string): HostEntry[] {
  const imported = new Map<string, string[]>();
  const looksLikeIP = (token: string) => /^[0-9a-fA-F:.]+$/.test(token) && (token.includes('.') || token.includes(':'));
  for (const rawLine of text.split(/\r?\n/)) {
    const line = rawLine.trim();
    if (!line || line.startsWith('#')) continue;
    let domain = '';
    let values: string[] = [];
    const eq = line.indexOf('=');
    if (eq > 0) {
      domain = line.slice(0, eq).trim();
      values = line
        .slice(eq + 1)
        .split(/[\s,]+/)
        .filter(Boolean);
    } else {
      const tokens = line.split(/\s+/).filter(Boolean);
      if (tokens.length < 2) continue;
      if (looksLikeIP(tokens[0])) {
        domain = tokens[tokens.length - 1];
        values = tokens
          .slice(0, -1)
          .flatMap((token) => token.split(','))
          .filter(Boolean);
      } else {
        domain = tokens[0];
        values = tokens
          .slice(1)
          .flatMap((token) => token.split(','))
          .filter(Boolean);
      }
    }
    if (!domain || values.length === 0) continue;
    imported.set(domain, values);
  }
  return Array.from(imported.entries()).map(([domain, values]) => ({
    domain,
    values: values.join('\n'),
  }));
}

function hostValueToText(value: unknown): string {
  if (Array.isArray(value)) return value.map((item) => String(item)).join('\n');
  if (value === null || value === undefined) return '';
  return String(value);
}

function hostsToEntries(hosts: Record<string, unknown> | null | undefined): HostEntry[] {
  return Object.entries(hosts ?? {}).map(([domain, value]) => ({
    domain,
    values: hostValueToText(value),
  }));
}

function entriesToHosts(entries: HostEntry[]): Record<string, unknown> {
  const result: Record<string, unknown> = {};
  for (const entry of entries) {
    const domain = entry.domain.trim();
    if (!domain) continue;
    const values = splitLines(entry.values);
    if (values.length === 0) continue;
    result[domain] = values.length === 1 ? values[0] : values;
  }
  return result;
}

function snifferFormFrom(base: SnifferConfig): SnifferForm {
  const sniffMap = base.sniff ?? {};
  const normalized: Record<string, SniffingConfig> = {};
  for (const [key, cfg] of Object.entries(sniffMap)) {
    normalized[key.toUpperCase()] = cfg;
  }
  const sniffingUpper = (base.sniffing ?? []).map((item) => item.toUpperCase());
  const protocols: SnifferForm['protocols'] = {};
  const defaultPorts: Record<string, string> = { TLS: '443', HTTP: '80', QUIC: '443' };
  for (const proto of PROTOCOLS) {
    const config = normalized[proto];
    if (config) {
      protocols[proto] = { enabled: true, ports: joinTokens(config.ports) };
    } else if (Object.keys(normalized).length > 0) {
      protocols[proto] = { enabled: false, ports: defaultPorts[proto] };
    } else {
      const enabled = sniffingUpper.length === 0 || sniffingUpper.includes(proto);
      protocols[proto] = {
        enabled,
        ports: joinTokens(base['port-whitelist'] ?? []) || defaultPorts[proto],
      };
    }
  }
  return {
    enable: !!base.enable,
    overrideDest: base['override-destination'] !== false,
    forceDnsMapping: base['force-dns-mapping'] !== false,
    parsePureIp: base['parse-pure-ip'] !== false,
    forceDomain: joinTokens(base['force-domain']),
    skipDomain: joinTokens(base['skip-domain']),
    skipSrcAddress: joinTokens(base['skip-src-address']),
    skipDstAddress: joinTokens(base['skip-dst-address']),
    protocols,
  };
}

function generalFormFrom(service: ServiceConfigInfo, effective: EffectiveConfig): AdvancedGeneralForm {
  return {
    unifiedDelay: pick(service['unified-delay'], effective['unified-delay'], false),
    routingMark: String(pick(service['routing-mark'], effective['routing-mark'], 0)),
    inboundTfo: pick(service['inbound-tfo'], effective['inbound-tfo'], false),
    inboundMptcp: pick(service['inbound-mptcp'], effective['inbound-mptcp'], false),
    authentication: joinTokens(pick(service.authentication, effective.authentication, [])),
    globalUA: pick(service['global-ua'], effective['global-ua'], ''),
    etagSupport: pick(service['etag-support'], effective['etag-support'], true),
    keepAliveIdle: String(pick(service['keep-alive-idle'], effective['keep-alive-idle'], 0)),
    keepAliveInterval: String(pick(service['keep-alive-interval'], effective['keep-alive-interval'], 0)),
    disableKeepAlive: pick(service['disable-keep-alive'], effective['disable-keep-alive'], false),
    geoAutoUpdate: pick(service['geo-auto-update'], effective['geo-auto-update'], false),
    geoUpdateInterval: String(pick(service['geo-update-interval'], effective['geo-update-interval'], 24)),
    geodataMode: pick(service['geodata-mode'], effective['geodata-mode'], false),
    geodataLoader: pick(service['geodata-loader'], effective['geodata-loader'], 'memconservative'),
    geositeMatcher: pick(service['geosite-matcher'], effective['geosite-matcher'], ''),
  };
}

function iptablesFormFrom(service: ServiceConfigInfo, effective: EffectiveConfig): IpTablesForm {
  const base = pick(service.iptables, effective.iptables, {
    enable: false,
    'inbound-interface': 'lo',
    bypass: [],
    'dns-redirect': true,
  } as IPTablesConfig);
  return {
    enable: !!base.enable,
    inboundInterface: base['inbound-interface'] ?? 'lo',
    bypass: joinTokens(base.bypass),
    dnsRedirect: base['dns-redirect'] !== false,
  };
}

function ntpFormFrom(service: ServiceConfigInfo, effective: EffectiveConfig): NtpForm {
  const base = pick(service.ntp, effective.ntp, {
    enable: false,
    server: 'time.apple.com',
    port: 123,
    interval: 30,
    'dialer-proxy': '',
    'write-to-system': false,
  } as NtpConfig);
  return {
    enable: !!base.enable,
    server: base.server ?? 'time.apple.com',
    port: String(base.port ?? 123),
    interval: String(base.interval ?? 30),
    dialerProxy: base['dialer-proxy'] ?? '',
    writeToSystem: !!base['write-to-system'],
  };
}

function geoxFormFrom(service: ServiceConfigInfo, effective: EffectiveConfig): GeoXUrlConfig {
  return pick(service['geox-url'], effective['geox-url'], {
    geoip: '',
    mmdb: '',
    asn: '',
    geosite: '',
  } as GeoXUrlConfig);
}

function profileFormFrom(service: ServiceConfigInfo, effective: EffectiveConfig): ProfileForm {
  const base = pick(service.profile, effective.profile, {
    'store-selected': true,
    'store-fake-ip': false,
  } as ProfileConfig);
  return {
    storeSelected: base['store-selected'] !== false,
    storeFakeIp: !!base['store-fake-ip'],
  };
}

function experimentalFormFrom(service: ServiceConfigInfo, effective: EffectiveConfig): ExperimentalForm {
  const base = pick(service.experimental, effective.experimental, {
    fingerprints: [],
    'quic-go-disable-gso': false,
    'quic-go-disable-ecn': true,
    'dialer-ip4p-convert': false,
  } as ExperimentalConfig);
  return {
    fingerprints: joinTokens(base.fingerprints),
    quicDisableGso: !!base['quic-go-disable-gso'],
    quicDisableEcn: base['quic-go-disable-ecn'] !== false,
    ip4pConvert: !!base['dialer-ip4p-convert'],
  };
}

function listenerSummary(item: ListenerConfig): string {
  const type = typeof item.type === 'string' ? item.type : 'unknown';
  const name = typeof item.name === 'string' ? item.name : '未命名';
  const listen = typeof item.listen === 'string' ? item.listen : '';
  const port = item.port !== undefined ? String(item.port) : '';
  const addr = listen && port ? `${listen}:${port}` : listen || port;
  return `${name} · ${type}${addr ? ` · ${addr}` : ''}`;
}

export function AdvancedPage() {
  const { toast, refreshConfig } = useApp();
  const [serviceInfo, setServiceInfo] = useState<ServiceResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState<string | null>(null);
  const [applyAfterSave, setApplyAfterSave] = useState(true);

  const [general, setGeneral] = useState<AdvancedGeneralForm | null>(null);
  const [snifferBase, setSnifferBase] = useState<SnifferConfig>(DEFAULT_SNIFFER);
  const [sniffer, setSniffer] = useState<SnifferForm>(() => snifferFormFrom(DEFAULT_SNIFFER));
  const [hosts, setHosts] = useState<HostEntry[]>([]);
  const [listeners, setListeners] = useState<ListenerConfig[]>([]);
  const [tunnels, setTunnels] = useState<TunnelEntry[]>([]);
  const [iptables, setIptables] = useState<IpTablesForm>({
    enable: false,
    inboundInterface: 'lo',
    bypass: '',
    dnsRedirect: true,
  });
  const [ntp, setNtp] = useState<NtpForm>({
    enable: false,
    server: 'time.apple.com',
    port: '123',
    interval: '30',
    dialerProxy: '',
    writeToSystem: false,
  });
  const [geox, setGeox] = useState<GeoXUrlConfig>({ geoip: '', mmdb: '', asn: '', geosite: '' });
  const [profile, setProfile] = useState<ProfileForm>({ storeSelected: true, storeFakeIp: false });
  const [experimental, setExperimental] = useState<ExperimentalForm>({
    fingerprints: '',
    quicDisableGso: false,
    quicDisableEcn: true,
    ip4pConvert: false,
  });

  const [hostModalOpen, setHostModalOpen] = useState(false);
  const [hostEditIndex, setHostEditIndex] = useState<number | null>(null);
  const [hostDomain, setHostDomain] = useState('');
  const [hostValues, setHostValues] = useState('');
  const [hostImportOpen, setHostImportOpen] = useState(false);
  const [hostImportText, setHostImportText] = useState('');
  const [hostImportError, setHostImportError] = useState('');

  const [listenerModalOpen, setListenerModalOpen] = useState(false);
  const [listenerEditIndex, setListenerEditIndex] = useState<number | null>(null);
  const [listenerText, setListenerText] = useState('');
  const [listenerError, setListenerError] = useState('');

  const [tunnelModalOpen, setTunnelModalOpen] = useState(false);
  const [tunnelEditIndex, setTunnelEditIndex] = useState<number | null>(null);
  const [tunnelNetwork, setTunnelNetwork] = useState<string[]>(['tcp']);
  const [tunnelAddress, setTunnelAddress] = useState('');
  const [tunnelTarget, setTunnelTarget] = useState('');
  const [tunnelProxy, setTunnelProxy] = useState('');

  const syncFromService = (data: ServiceResponse) => {
    const service = data.service;
    const effective = data.effective ?? {};
    setGeneral(generalFormFrom(service, effective));
    const baseSniffer = pick(service.sniffer, effective.sniffer, DEFAULT_SNIFFER);
    setSnifferBase(baseSniffer);
    setSniffer(snifferFormFrom(baseSniffer));
    setHosts(hostsToEntries(pick(service.hosts, effective.hosts, {})));
    setListeners(
      service.listeners !== undefined && service.listeners !== null
        ? service.listeners
        : effective.listeners ?? [],
    );
    setTunnels(
      (service.tunnels !== undefined && service.tunnels !== null
        ? service.tunnels
        : effective.tunnels ?? []
      ).map((item) => ({
        network: Array.isArray(item.network) ? item.network : item.network ? [String(item.network)] : [],
        address: item.address ?? '',
        target: item.target ?? '',
        proxy: item.proxy ?? '',
      })),
    );
    setIptables(iptablesFormFrom(service, effective));
    setNtp(ntpFormFrom(service, effective));
    setGeox(geoxFormFrom(service, effective));
    setProfile(profileFormFrom(service, effective));
    setExperimental(experimentalFormFrom(service, effective));
  };

  const loadService = async (syncForm = false) => {
    try {
      const data = await api.get<ServiceResponse>('/service');
      setServiceInfo(data);
      if (syncForm) syncFromService(data);
    } catch (err) {
      toast((err as Error).message || '加载高级配置失败', 'error');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    void loadService(true);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const patchService = async (key: string, payload: Record<string, unknown>, successMessage: string) => {
    if (!serviceInfo) {
      toast('高级配置尚未加载完成，请稍后重试', 'error');
      return;
    }
    setBusy(key);
    try {
      const result = await api.patch<{ status: string; applied: boolean }>('/service', {
        ...payload,
        apply: applyAfterSave,
      });
      toast(applyAfterSave ? `${successMessage}并已应用` : `${successMessage}（尚未应用）`, 'success');
      await loadService(false);
      if (result?.applied) await refreshConfig();
    } catch (err) {
      toast((err as Error).message || '保存失败', 'error');
    } finally {
      setBusy(null);
    }
  };

  const resetOverride = async (key: string, resetKeys: string[], label: string) => {
    if (!serviceInfo) {
      toast('高级配置尚未加载完成，请稍后重试', 'error');
      return;
    }
    setBusy(key);
    try {
      await api.patch('/service', { reset: resetKeys, apply: true });
      toast(`${label}已恢复为跟随当前配置源`, 'success');
      await loadService(true);
      await refreshConfig();
    } catch (err) {
      toast((err as Error).message || '恢复跟随配置源失败', 'error');
    } finally {
      setBusy(null);
    }
  };

  const service = serviceInfo?.service;

  const saveGeneral = async (event: FormEvent) => {
    event.preventDefault();
    if (!general) return;
    await patchService(
      'save-general',
      {
        'unified-delay': general.unifiedDelay,
        'routing-mark': toNumber(general.routingMark),
        'inbound-tfo': general.inboundTfo,
        'inbound-mptcp': general.inboundMptcp,
        authentication: splitLines(general.authentication),
        'global-ua': general.globalUA.trim(),
        'etag-support': general.etagSupport,
        'keep-alive-idle': toNumber(general.keepAliveIdle),
        'keep-alive-interval': toNumber(general.keepAliveInterval),
        'disable-keep-alive': general.disableKeepAlive,
        'geo-auto-update': general.geoAutoUpdate,
        'geo-update-interval': toNumber(general.geoUpdateInterval),
        'geodata-mode': general.geodataMode,
        'geodata-loader': general.geodataLoader.trim(),
        'geosite-matcher': general.geositeMatcher.trim(),
      },
      '高级运行设置已保存',
    );
  };

  const saveSniffer = async (event: FormEvent) => {
    event.preventDefault();
    const sniff: Record<string, SniffingConfig> = {};
    const sniffing: string[] = [];
    for (const proto of PROTOCOLS) {
      const cfg = sniffer.protocols[proto];
      if (!cfg?.enabled) continue;
      sniffing.push(proto);
      const original = Object.entries(snifferBase.sniff ?? {}).find(([key]) => key.toUpperCase() === proto)?.[1];
      sniff[proto] = { ...(original ?? {}), ports: splitTokens(cfg.ports) };
    }
    if (sniffing.length === 0) {
      toast('至少启用一种嗅探协议（TLS / HTTP / QUIC）', 'error');
      return;
    }
    const payload: SnifferConfig = {
      ...snifferBase,
      enable: sniffer.enable,
      'override-destination': sniffer.overrideDest,
      'force-dns-mapping': sniffer.forceDnsMapping,
      'parse-pure-ip': sniffer.parsePureIp,
      sniffing,
      'port-whitelist': [],
      sniff,
      'force-domain': splitLines(sniffer.forceDomain),
      'skip-domain': splitLines(sniffer.skipDomain),
      'skip-src-address': splitLines(sniffer.skipSrcAddress),
      'skip-dst-address': splitLines(sniffer.skipDstAddress),
    };
    await patchService('save-sniffer', { sniffer: payload }, '嗅探详细配置已保存');
  };

  const saveHosts = async () => {
    const payloadHosts = entriesToHosts(hosts);
    await patchService('save-hosts', { hosts: payloadHosts }, 'Hosts 配置已保存');
  };

  const openAddHost = () => {
    setHostEditIndex(null);
    setHostDomain('');
    setHostValues('');
    setHostModalOpen(true);
  };

  const openEditHost = (index: number) => {
    setHostEditIndex(index);
    setHostDomain(hosts[index].domain);
    setHostValues(hosts[index].values);
    setHostModalOpen(true);
  };

  const submitHost = () => {
    const domain = hostDomain.trim();
    if (!domain) {
      toast('请输入域名', 'error');
      return;
    }
    if (!hostValues.trim()) {
      toast('请输入至少一个 IP 或目标域名', 'error');
      return;
    }
    const next = [...hosts];
    const entry = { domain, values: hostValues };
    if (hostEditIndex !== null) {
      next[hostEditIndex] = entry;
    } else {
      const existing = next.findIndex((item) => item.domain === domain);
      if (existing >= 0) next[existing] = entry;
      else next.push(entry);
    }
    setHosts(next);
    setHostModalOpen(false);
  };

  const submitHostImport = () => {
    const imported = parseHostsImport(hostImportText);
    if (imported.length === 0) {
      const message = '未解析到有效映射，请检查格式（每行：example.com 1.2.3.4 或 1.2.3.4 example.com）';
      setHostImportError(message);
      toast(message, 'error');
      return;
    }
    const merged = new Map(hosts.map((entry) => [entry.domain, entry]));
    for (const entry of imported) merged.set(entry.domain, entry);
    setHosts(Array.from(merged.values()));
    setHostImportOpen(false);
    setHostImportText('');
    setHostImportError('');
    toast(`已导入 ${imported.length} 条映射到列表，点击「保存 Hosts」后生效`, 'success');
  };

  const saveListeners = async () => {
    await patchService('save-listeners', { listeners }, '自定义入站监听已保存');
  };

  const openAddListener = () => {
    setListenerEditIndex(null);
    setListenerText(
      JSON.stringify(
        {
          type: 'mixed',
          name: 'mixed-in',
          listen: '0.0.0.0',
          port: 7890,
        },
        null,
        2,
      ),
    );
    setListenerError('');
    setListenerModalOpen(true);
  };

  const openEditListener = (index: number) => {
    setListenerEditIndex(index);
    setListenerText(JSON.stringify(listeners[index], null, 2));
    setListenerError('');
    setListenerModalOpen(true);
  };

  const submitListener = () => {
    let parsed: unknown;
    try {
      parsed = JSON.parse(listenerText);
    } catch (err) {
      const message = `JSON 格式错误：${(err as Error).message}`;
      setListenerError(message);
      toast(message, 'error');
      return;
    }
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      const message = '监听配置必须是 JSON 对象';
      setListenerError(message);
      toast(message, 'error');
      return;
    }
    const obj = parsed as ListenerConfig;
    if (typeof obj.type !== 'string' || !obj.type.trim()) {
      const message = '监听配置必须包含 type 字段（例如 mixed / socks / http / tun / vless 等）';
      setListenerError(message);
      toast(message, 'error');
      return;
    }
    const next = [...listeners];
    if (listenerEditIndex !== null) next[listenerEditIndex] = obj;
    else next.push(obj);
    setListeners(next);
    setListenerModalOpen(false);
  };

  const saveTunnels = async () => {
    const cleaned = tunnels
      .map((item) => ({
        network: item.network,
        address: item.address.trim(),
        target: item.target.trim(),
        proxy: item.proxy.trim(),
      }))
      .filter((item) => item.network.length > 0 && item.address && item.target);
    await patchService('save-tunnels', { tunnels: cleaned }, '端口转发规则已保存');
  };

  const openAddTunnel = () => {
    setTunnelEditIndex(null);
    setTunnelNetwork(['tcp']);
    setTunnelAddress('');
    setTunnelTarget('');
    setTunnelProxy('');
    setTunnelModalOpen(true);
  };

  const openEditTunnel = (index: number) => {
    const item = tunnels[index];
    setTunnelEditIndex(index);
    setTunnelNetwork(item.network);
    setTunnelAddress(item.address);
    setTunnelTarget(item.target);
    setTunnelProxy(item.proxy);
    setTunnelModalOpen(true);
  };

  const submitTunnel = () => {
    if (tunnelNetwork.length === 0) {
      toast('请至少选择 TCP 或 UDP 网络类型', 'error');
      return;
    }
    if (!tunnelAddress.trim() || !tunnelTarget.trim()) {
      toast('请填写监听地址和目标地址（host:port）', 'error');
      return;
    }
    const entry: TunnelEntry = {
      network: tunnelNetwork,
      address: tunnelAddress.trim(),
      target: tunnelTarget.trim(),
      proxy: tunnelProxy.trim(),
    };
    const next = [...tunnels];
    if (tunnelEditIndex !== null) next[tunnelEditIndex] = entry;
    else next.push(entry);
    setTunnels(next);
    setTunnelModalOpen(false);
  };

  const saveIptables = async (event: FormEvent) => {
    event.preventDefault();
    await patchService(
      'save-iptables',
      {
        iptables: {
          enable: iptables.enable,
          'inbound-interface': iptables.inboundInterface.trim(),
          bypass: splitLines(iptables.bypass),
          'dns-redirect': iptables.dnsRedirect,
        },
      },
      'IPTables 设置已保存',
    );
  };

  const saveNtp = async (event: FormEvent) => {
    event.preventDefault();
    await patchService(
      'save-ntp',
      {
        ntp: {
          enable: ntp.enable,
          server: ntp.server.trim(),
          port: toNumber(ntp.port),
          interval: toNumber(ntp.interval),
          'dialer-proxy': ntp.dialerProxy.trim(),
          'write-to-system': ntp.writeToSystem,
        },
      },
      'NTP 设置已保存',
    );
  };

  const saveGeox = async (event: FormEvent) => {
    event.preventDefault();
    await patchService(
      'save-geox',
      {
        'geox-url': {
          geoip: geox.geoip.trim(),
          mmdb: geox.mmdb.trim(),
          asn: geox.asn.trim(),
          geosite: geox.geosite.trim(),
        },
      },
      'Geo 数据源已保存',
    );
  };

  const saveProfile = async (event: FormEvent) => {
    event.preventDefault();
    await patchService(
      'save-profile',
      {
        profile: {
          'store-selected': profile.storeSelected,
          'store-fake-ip': profile.storeFakeIp,
        },
      },
      'Profile 设置已保存',
    );
  };

  const saveExperimental = async (event: FormEvent) => {
    event.preventDefault();
    await patchService(
      'save-experimental',
      {
        experimental: {
          fingerprints: splitLines(experimental.fingerprints),
          'quic-go-disable-gso': experimental.quicDisableGso,
          'quic-go-disable-ecn': experimental.quicDisableEcn,
          'dialer-ip4p-convert': experimental.ip4pConvert,
        },
      },
      '实验功能设置已保存',
    );
  };

  if (loading && !serviceInfo) {
    return (
      <Card>
        <div className="center-loading">
          <Spinner size={22} /> 正在加载高级配置…
        </div>
      </Card>
    );
  }

  const hasOverride = {
    general: GENERAL_RESET_KEYS.some((key) =>
      hasValue((service as unknown as Record<string, unknown> | undefined)?.[key]),
    ),
    sniffer: hasValue(service?.sniffer) || hasValue(service?.['sniffer-enabled']),
    hosts: hasValue(service?.hosts),
    listeners: hasValue(service?.listeners),
    tunnels: hasValue(service?.tunnels),
    iptables: hasValue(service?.iptables),
    ntp: hasValue(service?.ntp),
    geox: hasValue(service?.['geox-url']),
    profile: hasValue(service?.profile),
    experimental: hasValue(service?.experimental),
  };

  return (
    <div className="page-stack">
      <Card
        actions={
          <div className="card-actions">
            <label className="check-row check-row-inline">
              <input
                type="checkbox"
                checked={applyAfterSave}
                onChange={(event) => setApplyAfterSave(event.target.checked)}
              />
              <span>保存后立即重载当前配置源</span>
            </label>
            <button
              type="button"
              className="btn btn-secondary btn-sm"
              disabled={busy !== null}
              onClick={() => void loadService(true)}
            >
              <RefreshCw size={14} /> 刷新
            </button>
          </div>
        }
        title={
          <span className="title-with-icon">
            <SlidersHorizontal size={18} /> 高级内核配置
          </span>
        }
        subtitle="写入本地 service.yaml 覆盖层并优先于当前配置源；每项均可恢复为跟随配置源"
      >
        <div className="hint-line">
          <AlertTriangle size={14} />
          <span>
            未保存「跟随配置源」的配置项来自当前生效的本地/远程配置源；保存后会固化为本地覆盖。若取消勾选「保存后立即重载」，改动仅持久化，下次重载或重启后生效。
          </span>
        </div>
      </Card>

      <Card
        title={
          <span className="title-with-icon">
            <Settings2 size={18} /> 高级运行设置 (General)
          </span>
        }
        subtitle="传输延迟统计、路由标记、认证、连接保活、Geo 数据库与 UA 等参数"
        actions={
          <div className="card-actions">
            <Badge tone={hasOverride.general ? 'accent' : 'info'}>{hasOverride.general ? '本地覆盖' : '跟随配置源'}</Badge>
            {hasOverride.general && (
              <button
                type="button"
                className="btn btn-ghost btn-sm"
                disabled={busy !== null}
                onClick={() => void resetOverride('reset-general', GENERAL_RESET_KEYS, '高级运行设置')}
              >
                {busy === 'reset-general' ? <Spinner size={14} /> : <RotateCcw size={14} />}
                跟随配置源
              </button>
            )}
          </div>
        }
      >
        {general && (
          <form className="settings-form" onSubmit={saveGeneral}>
            <div className="form-section">
              <div className="switch-grid">
                <SwitchRow
                  title="统一延迟 (unified-delay)"
                  description="用 TTFB 替代握手延迟统计，数值更接近真实体验"
                  checked={general.unifiedDelay}
                  onChange={(value) => setGeneral({ ...general, unifiedDelay: value })}
                />
                <SwitchRow
                  title="入站 TCP Fast Open (inbound-tfo)"
                  description="允许入站代理监听复用 TCP Fast Open"
                  checked={general.inboundTfo}
                  onChange={(value) => setGeneral({ ...general, inboundTfo: value })}
                />
                <SwitchRow
                  title="入站 MPTCP (inbound-mptcp)"
                  description="启用 Linux 多路径 TCP 支持"
                  checked={general.inboundMptcp}
                  onChange={(value) => setGeneral({ ...general, inboundMptcp: value })}
                />
                <SwitchRow
                  title="ETag 缓存支持 (etag-support)"
                  description="使用 ETag 减少订阅和 Provider 重复下载"
                  checked={general.etagSupport}
                  onChange={(value) => setGeneral({ ...general, etagSupport: value })}
                />
              </div>
              <div className="form-grid">
                <Field label="路由标记 (routing-mark)" hint="0 表示不设置，Linux 下用于策略路由">
                  <input
                    className="input"
                    inputMode="numeric"
                    value={general.routingMark}
                    onChange={(event) => setGeneral({ ...general, routingMark: event.target.value })}
                  />
                </Field>
                <Field label="全局 UA (global-ua)" hint="用于 Provider 和订阅拉取的 User-Agent">
                  <input
                    className="input mono"
                    value={general.globalUA}
                    onChange={(event) => setGeneral({ ...general, globalUA: event.target.value })}
                  />
                </Field>
                <Field label="入站认证 (authentication)" hint="每行一个，格式 user:password">
                  <textarea
                    className="textarea textarea-sm"
                    rows={3}
                    value={general.authentication}
                    onChange={(event) => setGeneral({ ...general, authentication: event.target.value })}
                    placeholder="user:password"
                  />
                </Field>
                <div className="form-grid form-grid-compact">
                  <Field label="Keep-Alive 空闲时间（秒）(keep-alive-idle)" hint="0 使用系统默认">
                    <input
                      className="input"
                      inputMode="numeric"
                      value={general.keepAliveIdle}
                      onChange={(event) => setGeneral({ ...general, keepAliveIdle: event.target.value })}
                    />
                  </Field>
                  <Field label="Keep-Alive 探测间隔（秒）(keep-alive-interval)" hint="0 使用系统默认">
                    <input
                      className="input"
                      inputMode="numeric"
                      value={general.keepAliveInterval}
                      onChange={(event) => setGeneral({ ...general, keepAliveInterval: event.target.value })}
                    />
                  </Field>
                </div>
              </div>
              <SwitchRow
                title="禁用 TCP Keep-Alive (disable-keep-alive)"
                description="关闭底层 TCP 连接保活探测"
                checked={general.disableKeepAlive}
                onChange={(value) => setGeneral({ ...general, disableKeepAlive: value })}
              />
            </div>

            <div className="form-section">
              <h4>Geo 数据与加载器</h4>
              <div className="form-grid">
                <Field label="Geo 自动更新 (geo-auto-update)" hint="定期自动更新 GeoIP / GeoSite / ASN 数据库">
                  <select
                    className="select"
                    value={general.geoAutoUpdate ? 'true' : 'false'}
                    onChange={(event) => setGeneral({ ...general, geoAutoUpdate: event.target.value === 'true' })}
                  >
                    <option value="false">关闭</option>
                    <option value="true">开启</option>
                  </select>
                </Field>
                <Field label="自动更新间隔（小时）(geo-update-interval)" hint="默认 24 小时">
                  <input
                    className="input"
                    inputMode="numeric"
                    value={general.geoUpdateInterval}
                    onChange={(event) => setGeneral({ ...general, geoUpdateInterval: event.target.value })}
                  />
                </Field>
                <Field label="GeoData 模式 (geodata-mode)" hint="开启使用 .dat 规则集，关闭使用 .mmdb">
                  <select
                    className="select"
                    value={general.geodataMode ? 'true' : 'false'}
                    onChange={(event) => setGeneral({ ...general, geodataMode: event.target.value === 'true' })}
                  >
                    <option value="false">关闭 (.mmdb)</option>
                    <option value="true">开启 (.dat)</option>
                  </select>
                </Field>
                <Field label="GeoData 加载器 (geodata-loader)" hint="memconservative 节省内存；standard 加载更快">
                  <select
                    className="select"
                    value={general.geodataLoader}
                    onChange={(event) => setGeneral({ ...general, geodataLoader: event.target.value })}
                  >
                    <option value="memconservative">memconservative</option>
                    <option value="standard">standard</option>
                  </select>
                </Field>
                <Field label="GeoSite 匹配器 (geosite-matcher)" hint="例如 succinct / mph，留空使用默认">
                  <input
                    className="input mono"
                    value={general.geositeMatcher}
                    onChange={(event) => setGeneral({ ...general, geositeMatcher: event.target.value })}
                    placeholder="succinct"
                  />
                </Field>
              </div>
            </div>

            <div className="form-actions">
              <button type="submit" className="btn btn-primary" disabled={busy !== null}>
                {busy === 'save-general' ? <Spinner /> : <Save size={15} />}
                保存高级运行设置
              </button>
              <span className="muted">修改会写入 service.yaml 并覆盖当前配置源的同名字段</span>
            </div>
          </form>
        )}
      </Card>

      <Card
        title={
          <span className="title-with-icon">
            <Globe2 size={18} /> 域名嗅探详细配置 (Sniffer)
          </span>
        }
        subtitle="协议嗅探端口、强制/跳过域名与地址、Fake-IP 映射等；总开关仍可在「配置」基本设置中快速切换"
        actions={
          <div className="card-actions">
            <Badge tone={hasOverride.sniffer ? 'accent' : 'info'}>{hasOverride.sniffer ? '本地覆盖' : '跟随配置源'}</Badge>
            {hasOverride.sniffer && (
              <button
                type="button"
                className="btn btn-ghost btn-sm"
                disabled={busy !== null}
                onClick={() => void resetOverride('reset-sniffer', ['sniffer'], '域名嗅探配置')}
              >
                {busy === 'reset-sniffer' ? <Spinner size={14} /> : <RotateCcw size={14} />}
                跟随配置源
              </button>
            )}
          </div>
        }
      >
        <form className="settings-form" onSubmit={saveSniffer}>
          <div className="form-section">
            <SwitchRow
              title="启用域名嗅探"
              description="从流量中提取真实域名，配合 Fake-IP 或 IP 规则使用（写入 service.yaml 的 sniffer.enable）"
              checked={sniffer.enable}
              onChange={(value) => setSniffer({ ...sniffer, enable: value })}
            />
            <div className="switch-grid">
              <SwitchRow
                title="覆盖目标地址 (override-destination)"
                description="嗅探出域名后覆盖连接目标，使规则可按域名匹配"
                checked={sniffer.overrideDest}
                onChange={(value) => setSniffer({ ...sniffer, overrideDest: value })}
              />
              <SwitchRow
                title="强制 DNS 映射 (force-dns-mapping)"
                description="对所有域名映射应用嗅探结果"
                checked={sniffer.forceDnsMapping}
                onChange={(value) => setSniffer({ ...sniffer, forceDnsMapping: value })}
              />
              <SwitchRow
                title="解析纯 IP 流量 (parse-pure-ip)"
                description="对直连 IP 的连接也尝试嗅探域名"
                checked={sniffer.parsePureIp}
                onChange={(value) => setSniffer({ ...sniffer, parsePureIp: value })}
              />
            </div>
          </div>

          <div className="form-section">
            <h4>嗅探协议与端口</h4>
            <div className="sniffer-protocol-list">
              {PROTOCOLS.map((proto) => {
                const cfg = sniffer.protocols[proto] ?? { enabled: false, ports: '' };
                return (
                  <div className="sniffer-protocol-row" key={proto}>
                    <label className="check-row check-row-inline">
                      <input
                        type="checkbox"
                        checked={cfg.enabled}
                        onChange={(event) =>
                          setSniffer({
                            ...sniffer,
                            protocols: {
                              ...sniffer.protocols,
                              [proto]: { ...cfg, enabled: event.target.checked },
                            },
                          })
                        }
                      />
                      <span className="mono">{proto}</span>
                    </label>
                    <input
                      className="input mono"
                      value={cfg.ports}
                      disabled={!cfg.enabled}
                      onChange={(event) =>
                        setSniffer({
                          ...sniffer,
                          protocols: {
                            ...sniffer.protocols,
                            [proto]: { ...cfg, ports: event.target.value },
                          },
                        })
                      }
                      placeholder={proto === 'HTTP' ? '80' : '443'}
                    />
                    <span className="muted">端口或范围，逗号/空格/换行分隔</span>
                  </div>
                );
              })}
            </div>
            <div className="field-hint">对应 YAML 的 sniffer.sniff 协议映射；至少保留一种协议启用。</div>
          </div>

          <div className="form-section">
            <h4>域名与地址过滤</h4>
            <div className="form-grid">
              <Field label="强制嗅探域名 (force-domain)" hint="每行一个域名规则，支持 geosite: 等">
                <textarea
                  className="textarea textarea-sm"
                  rows={3}
                  value={sniffer.forceDomain}
                  onChange={(event) => setSniffer({ ...sniffer, forceDomain: event.target.value })}
                />
              </Field>
              <Field label="跳过嗅探域名 (skip-domain)" hint="每行一个域名规则，命中则跳过嗅探">
                <textarea
                  className="textarea textarea-sm"
                  rows={3}
                  value={sniffer.skipDomain}
                  onChange={(event) => setSniffer({ ...sniffer, skipDomain: event.target.value })}
                />
              </Field>
              <Field label="跳过源地址 (skip-src-address)" hint="每行一个 IP/CIDR 或 geoip: 规则">
                <textarea
                  className="textarea textarea-sm"
                  rows={3}
                  value={sniffer.skipSrcAddress}
                  onChange={(event) => setSniffer({ ...sniffer, skipSrcAddress: event.target.value })}
                />
              </Field>
              <Field label="跳过目标地址 (skip-dst-address)" hint="每行一个 IP/CIDR 或 geoip: 规则">
                <textarea
                  className="textarea textarea-sm"
                  rows={3}
                  value={sniffer.skipDstAddress}
                  onChange={(event) => setSniffer({ ...sniffer, skipDstAddress: event.target.value })}
                />
              </Field>
            </div>
          </div>

          <div className="form-actions">
            <button type="submit" className="btn btn-primary" disabled={busy !== null}>
              {busy === 'save-sniffer' ? <Spinner /> : <Save size={15} />}
              保存嗅探详细配置
            </button>
            <span className="muted">保存时会同时同步基本设置中的「域名嗅探」总开关</span>
          </div>
        </form>
      </Card>

      <Card
        title={
          <span className="title-with-icon">
            <Server size={18} /> Hosts 主机映射
          </span>
        }
        subtitle="本地域名到 IP / 域名的静态映射，写入 service.yaml 后覆盖当前配置源 hosts"
        actions={
          <div className="card-actions">
            <Badge tone={hasOverride.hosts ? 'accent' : 'info'}>{hasOverride.hosts ? '本地覆盖' : '跟随配置源'}</Badge>
            {hasOverride.hosts && (
              <button
                type="button"
                className="btn btn-ghost btn-sm"
                disabled={busy !== null}
                onClick={() => void resetOverride('reset-hosts', ['hosts'], 'Hosts 配置')}
              >
                {busy === 'reset-hosts' ? <Spinner size={14} /> : <RotateCcw size={14} />}
                跟随配置源
              </button>
            )}
            <button
              type="button"
              className="btn btn-secondary btn-sm"
              onClick={() => {
                setHostImportText('');
                setHostImportError('');
                setHostImportOpen(true);
              }}
            >
              <CloudUpload size={14} /> 导入
            </button>
            <button type="button" className="btn btn-secondary btn-sm" onClick={openAddHost}>
              <Plus size={14} /> 添加映射
            </button>
            <button
              type="button"
              className="btn btn-primary btn-sm"
              disabled={busy !== null}
              onClick={() => void saveHosts()}
            >
              {busy === 'save-hosts' ? <Spinner size={14} /> : <Save size={14} />}
              保存 Hosts
            </button>
          </div>
        }
      >
        {hosts.length === 0 ? (
          <EmptyState
            icon={<Server size={24} />}
            title="暂无 Hosts 映射"
            description="点击「添加映射」为指定域名配置静态 IP 或目标域名。"
          />
        ) : (
          <div className="override-entry-list">
            {hosts.map((entry, index) => (
              <div className="override-entry" key={`${entry.domain}-${index}`}>
                <div className="override-entry-main">
                  <strong className="mono">{entry.domain}</strong>
                  <span className="mono override-entry-sub">{entry.values.split(/\r?\n/).filter(Boolean).join(', ') || '—'}</span>
                </div>
                <div className="override-entry-actions">
                  <button type="button" className="btn btn-ghost btn-xs" onClick={() => openEditHost(index)}>
                    <Pencil size={13} /> 编辑
                  </button>
                  <button
                    type="button"
                    className="btn btn-danger-ghost btn-xs"
                    onClick={() => setHosts(hosts.filter((_, i) => i !== index))}
                  >
                    <Trash2 size={13} /> 删除
                  </button>
                </div>
              </div>
            ))}
          </div>
        )}
      </Card>

      <Card
        title={
          <span className="title-with-icon">
            <Route size={18} /> 自定义入站监听 (Listeners)
          </span>
        }
        subtitle="通过 listeners 数组创建额外入站监听（mixed / socks / http / tunnel / vless / hy2 等任意内核支持类型）"
        actions={
          <div className="card-actions">
            <Badge tone={hasOverride.listeners ? 'accent' : 'info'}>{hasOverride.listeners ? '本地覆盖' : '跟随配置源'}</Badge>
            {hasOverride.listeners && (
              <button
                type="button"
                className="btn btn-ghost btn-sm"
                disabled={busy !== null}
                onClick={() => void resetOverride('reset-listeners', ['listeners'], '自定义监听配置')}
              >
                {busy === 'reset-listeners' ? <Spinner size={14} /> : <RotateCcw size={14} />}
                跟随配置源
              </button>
            )}
            <button type="button" className="btn btn-secondary btn-sm" onClick={openAddListener}>
              <Plus size={14} /> 添加监听
            </button>
            <button
              type="button"
              className="btn btn-primary btn-sm"
              disabled={busy !== null}
              onClick={() => void saveListeners()}
            >
              {busy === 'save-listeners' ? <Spinner size={14} /> : <Save size={14} />}
              保存监听配置
            </button>
          </div>
        }
      >
        {listeners.length === 0 ? (
          <EmptyState
            icon={<Server size={24} />}
            title="暂无自定义入站监听"
            description="点击「添加监听」使用 JSON 对象编辑一条 listeners 配置。"
          />
        ) : (
          <div className="override-entry-list">
            {listeners.map((item, index) => (
              <div className="override-entry" key={`${listenerSummary(item)}-${index}`}>
                <div className="override-entry-main">
                  <strong className="mono">{listenerSummary(item)}</strong>
                  <span className="mono override-entry-sub">{JSON.stringify(item)}</span>
                </div>
                <div className="override-entry-actions">
                  <button type="button" className="btn btn-ghost btn-xs" onClick={() => openEditListener(index)}>
                    <Pencil size={13} /> 编辑
                  </button>
                  <button
                    type="button"
                    className="btn btn-danger-ghost btn-xs"
                    onClick={() => setListeners(listeners.filter((_, i) => i !== index))}
                  >
                    <Trash2 size={13} /> 删除
                  </button>
                </div>
              </div>
            ))}
          </div>
        )}
      </Card>

      <Card
        title={
          <span className="title-with-icon">
            <Route size={18} /> 端口转发 (Tunnels)
          </span>
        }
        subtitle="将本地端口转发到目标地址并通过指定代理/出口发送"
        actions={
          <div className="card-actions">
            <Badge tone={hasOverride.tunnels ? 'accent' : 'info'}>{hasOverride.tunnels ? '本地覆盖' : '跟随配置源'}</Badge>
            {hasOverride.tunnels && (
              <button
                type="button"
                className="btn btn-ghost btn-sm"
                disabled={busy !== null}
                onClick={() => void resetOverride('reset-tunnels', ['tunnels'], '端口转发配置')}
              >
                {busy === 'reset-tunnels' ? <Spinner size={14} /> : <RotateCcw size={14} />}
                跟随配置源
              </button>
            )}
            <button type="button" className="btn btn-secondary btn-sm" onClick={openAddTunnel}>
              <Plus size={14} /> 添加隧道
            </button>
            <button
              type="button"
              className="btn btn-primary btn-sm"
              disabled={busy !== null}
              onClick={() => void saveTunnels()}
            >
              {busy === 'save-tunnels' ? <Spinner size={14} /> : <Save size={14} />}
              保存隧道配置
            </button>
          </div>
        }
      >
        {tunnels.length === 0 ? (
          <EmptyState
            icon={<Route size={24} />}
            title="暂无端口转发规则"
            description="点击「添加隧道」创建本地监听地址到目标地址的转发。"
          />
        ) : (
          <div className="override-entry-list">
            {tunnels.map((item, index) => (
              <div className="override-entry" key={`${item.address}-${item.target}-${index}`}>
                <div className="override-entry-main">
                  <strong className="mono">
                    {item.network.join('/')} · {item.address} → {item.target}
                  </strong>
                  <span className="muted">代理/出口：{item.proxy || '不指定（按规则）'}</span>
                </div>
                <div className="override-entry-actions">
                  <button type="button" className="btn btn-ghost btn-xs" onClick={() => openEditTunnel(index)}>
                    <Pencil size={13} /> 编辑
                  </button>
                  <button
                    type="button"
                    className="btn btn-danger-ghost btn-xs"
                    onClick={() => setTunnels(tunnels.filter((_, i) => i !== index))}
                  >
                    <Trash2 size={13} /> 删除
                  </button>
                </div>
              </div>
            ))}
          </div>
        )}
      </Card>

      <Card
        title={
          <span className="title-with-icon">
            <Clock size={18} /> NTP 时间同步
          </span>
        }
        subtitle="通过 NTP 校准系统时间并可通过代理访问 NTP 服务器"
        actions={
          <div className="card-actions">
            <Badge tone={hasOverride.ntp ? 'accent' : 'info'}>{hasOverride.ntp ? '本地覆盖' : '跟随配置源'}</Badge>
            {hasOverride.ntp && (
              <button
                type="button"
                className="btn btn-ghost btn-sm"
                disabled={busy !== null}
                onClick={() => void resetOverride('reset-ntp', ['ntp'], 'NTP 配置')}
              >
                {busy === 'reset-ntp' ? <Spinner size={14} /> : <RotateCcw size={14} />}
                跟随配置源
              </button>
            )}
          </div>
        }
      >
        <form className="settings-form" onSubmit={saveNtp}>
          <SwitchRow
            title="启用 NTP 服务"
            description="定期同步时间，避免依赖系统时间偏差"
            checked={ntp.enable}
            onChange={(value) => setNtp({ ...ntp, enable: value })}
          />
          <div className="form-grid">
            <Field label="NTP 服务器 (server)">
              <input
                className="input mono"
                value={ntp.server}
                onChange={(event) => setNtp({ ...ntp, server: event.target.value })}
                placeholder="time.apple.com"
              />
            </Field>
            <Field label="端口 (port)">
              <input
                className="input"
                inputMode="numeric"
                value={ntp.port}
                onChange={(event) => setNtp({ ...ntp, port: event.target.value })}
              />
            </Field>
            <Field label="同步间隔（分钟）(interval)" hint="单位分钟，默认 30">
              <input
                className="input"
                inputMode="numeric"
                value={ntp.interval}
                onChange={(event) => setNtp({ ...ntp, interval: event.target.value })}
              />
            </Field>
            <Field label="拨号代理 (dialer-proxy)" hint="可选：指定代理或代理组访问 NTP">
              <input
                className="input mono"
                value={ntp.dialerProxy}
                onChange={(event) => setNtp({ ...ntp, dialerProxy: event.target.value })}
              />
            </Field>
          </div>
          <SwitchRow
            title="写回系统时间 (write-to-system)"
            description="需要管理员/root 权限，谨慎开启"
            checked={ntp.writeToSystem}
            onChange={(value) => setNtp({ ...ntp, writeToSystem: value })}
          />
          <div className="form-actions">
            <button type="submit" className="btn btn-primary" disabled={busy !== null}>
              {busy === 'save-ntp' ? <Spinner /> : <Save size={15} />}
              保存 NTP 设置
            </button>
          </div>
        </form>
      </Card>

      <Card
        title={
          <span className="title-with-icon">
            <ShieldCheck size={18} /> IPTables 与 Profile
          </span>
        }
        actions={
          <div className="card-actions">
            <Badge tone={hasOverride.iptables ? 'accent' : 'info'}>{hasOverride.iptables ? '本地覆盖' : '跟随配置源'}</Badge>
            {hasOverride.iptables && (
              <button
                type="button"
                className="btn btn-ghost btn-sm"
                disabled={busy !== null}
                onClick={() => void resetOverride('reset-iptables', ['iptables'], 'IPTables 配置')}
              >
                {busy === 'reset-iptables' ? <Spinner size={14} /> : <RotateCcw size={14} />}
                跟随配置源
              </button>
            )}
          </div>
        }
      >
        <div className="form-grid">
          <form className="settings-form" onSubmit={saveIptables}>
            <div className="form-section">
              <h4>IPTables 透明代理（仅 Linux）</h4>
              <SwitchRow
                title="启用 IPTables"
                description="Linux 下通过 iptables 重定向流量"
                checked={iptables.enable}
                onChange={(value) => setIptables({ ...iptables, enable: value })}
              />
              <Field label="入站接口 (inbound-interface)" hint="默认 lo">
                <input
                  className="input mono"
                  value={iptables.inboundInterface}
                  onChange={(event) => setIptables({ ...iptables, inboundInterface: event.target.value })}
                />
              </Field>
              <Field label="绕过目标 (bypass)" hint="每行一个 IP/CIDR 或 geoip: 规则">
                <textarea
                  className="textarea textarea-sm"
                  rows={3}
                  value={iptables.bypass}
                  onChange={(event) => setIptables({ ...iptables, bypass: event.target.value })}
                />
              </Field>
              <SwitchRow
                title="重定向 DNS (dns-redirect)"
                description="将 DNS 请求重定向到内核 DNS"
                checked={iptables.dnsRedirect}
                onChange={(value) => setIptables({ ...iptables, dnsRedirect: value })}
              />
            </div>
            <div className="form-actions">
              <button type="submit" className="btn btn-primary" disabled={busy !== null}>
                {busy === 'save-iptables' ? <Spinner /> : <Save size={15} />}
                保存 IPTables 设置
              </button>
            </div>
          </form>

          <div className="settings-form">
            <div className="form-section">
              <h4>Profile 持久化</h4>
              <div className="card-actions">
                <Badge tone={hasOverride.profile ? 'accent' : 'info'}>{hasOverride.profile ? '本地覆盖' : '跟随配置源'}</Badge>
              </div>
              <form className="settings-form" onSubmit={saveProfile}>
                <SwitchRow
                  title="记住代理选择 (store-selected)"
                  description="重启后保留上次选择的代理节点"
                  checked={profile.storeSelected}
                  onChange={(value) => setProfile({ ...profile, storeSelected: value })}
                />
                <SwitchRow
                  title="记住 Fake-IP 映射 (store-fake-ip)"
                  description="重启后保留 Fake-IP 与域名映射关系"
                  checked={profile.storeFakeIp}
                  onChange={(value) => setProfile({ ...profile, storeFakeIp: value })}
                />
                <div className="form-actions">
                  <button type="submit" className="btn btn-primary" disabled={busy !== null}>
                    {busy === 'save-profile' ? <Spinner /> : <Save size={15} />}
                    保存 Profile 设置
                  </button>
                  {hasOverride.profile && (
                    <button
                      type="button"
                      className="btn btn-ghost"
                      disabled={busy !== null}
                      onClick={() => void resetOverride('reset-profile', ['profile'], 'Profile 配置')}
                    >
                      跟随配置源
                    </button>
                  )}
                </div>
              </form>
            </div>
          </div>
        </div>
      </Card>

      <Card
        title={
          <span className="title-with-icon">
            <Globe2 size={18} /> Geo 数据源 (geox-url)
          </span>
        }
        actions={
          <div className="card-actions">
            <Badge tone={hasOverride.geox ? 'accent' : 'info'}>{hasOverride.geox ? '本地覆盖' : '跟随配置源'}</Badge>
            {hasOverride.geox && (
              <button
                type="button"
                className="btn btn-ghost btn-sm"
                disabled={busy !== null}
                onClick={() => void resetOverride('reset-geox', ['geox-url'], 'Geo 数据源')}
              >
                {busy === 'reset-geox' ? <Spinner size={14} /> : <RotateCcw size={14} />}
                跟随配置源
              </button>
            )}
          </div>
        }
      >
        <form className="settings-form" onSubmit={saveGeox}>
          <div className="form-grid">
            <Field label="GeoIP (.dat) 地址">
              <input
                className="input mono"
                value={geox.geoip}
                onChange={(event) => setGeox({ ...geox, geoip: event.target.value })}
              />
            </Field>
            <Field label="GeoIP (.mmdb) 地址">
              <input
                className="input mono"
                value={geox.mmdb}
                onChange={(event) => setGeox({ ...geox, mmdb: event.target.value })}
              />
            </Field>
            <Field label="ASN (.mmdb) 地址">
              <input
                className="input mono"
                value={geox.asn}
                onChange={(event) => setGeox({ ...geox, asn: event.target.value })}
              />
            </Field>
            <Field label="GeoSite (.dat) 地址">
              <input
                className="input mono"
                value={geox.geosite}
                onChange={(event) => setGeox({ ...geox, geosite: event.target.value })}
              />
            </Field>
          </div>
          <div className="form-actions">
            <button type="submit" className="btn btn-primary" disabled={busy !== null}>
              {busy === 'save-geox' ? <Spinner /> : <Save size={15} />}
              保存 Geo 数据源
            </button>
            <span className="muted">修改后可在「配置」页维护区域更新 Geo 数据库</span>
          </div>
        </form>
      </Card>

      <Card
        title={
          <span className="title-with-icon">
            <SlidersHorizontal size={18} /> 实验功能 (Experimental)
          </span>
        }
        actions={
          <div className="card-actions">
            <Badge tone={hasOverride.experimental ? 'accent' : 'info'}>{hasOverride.experimental ? '本地覆盖' : '跟随配置源'}</Badge>
            {hasOverride.experimental && (
              <button
                type="button"
                className="btn btn-ghost btn-sm"
                disabled={busy !== null}
                onClick={() => void resetOverride('reset-experimental', ['experimental'], '实验功能配置')}
              >
                {busy === 'reset-experimental' ? <Spinner size={14} /> : <RotateCcw size={14} />}
                跟随配置源
              </button>
            )}
          </div>
        }
      >
        <form className="settings-form" onSubmit={saveExperimental}>
          <div className="switch-grid">
            <SwitchRow
              title="禁用 QUIC GSO (quic-go-disable-gso)"
              description="部分平台可避免 QUIC 的大包卸载问题"
              checked={experimental.quicDisableGso}
              onChange={(value) => setExperimental({ ...experimental, quicDisableGso: value })}
            />
            <SwitchRow
              title="禁用 QUIC ECN (quic-go-disable-ecn)"
              description="部分网络环境不支持 ECN，默认开启禁用"
              checked={experimental.quicDisableEcn}
              onChange={(value) => setExperimental({ ...experimental, quicDisableEcn: value })}
            />
            <SwitchRow
              title="IP4P 转换 (dialer-ip4p-convert)"
              description="启用 IP4P 地址拨号转换"
              checked={experimental.ip4pConvert}
              onChange={(value) => setExperimental({ ...experimental, ip4pConvert: value })}
            />
          </div>
          <Field label="TLS 指纹列表 (fingerprints)" hint="每行一个指纹名称，可留空">
            <textarea
              className="textarea textarea-sm"
              rows={2}
              value={experimental.fingerprints}
              onChange={(event) => setExperimental({ ...experimental, fingerprints: event.target.value })}
              placeholder="chrome"
            />
          </Field>
          <div className="form-actions">
            <button type="submit" className="btn btn-primary" disabled={busy !== null}>
              {busy === 'save-experimental' ? <Spinner /> : <Save size={15} />}
              保存实验功能设置
            </button>
          </div>
        </form>
      </Card>

      <Modal
        open={hostModalOpen}
        title={hostEditIndex !== null ? '编辑 Hosts 映射' : '添加 Hosts 映射'}
        onClose={() => setHostModalOpen(false)}
        footer={
          <>
            <button type="button" className="btn btn-ghost" onClick={() => setHostModalOpen(false)}>
              取消
            </button>
            <button type="button" className="btn btn-primary" onClick={submitHost}>
              确定
            </button>
          </>
        }
      >
        <div className="settings-form">
          <Field label="域名" hint="支持精确域名或通配符，例如 example.com、*.example.com">
            <input
              className="input mono"
              value={hostDomain}
              onChange={(event) => setHostDomain(event.target.value)}
              placeholder="example.com"
            />
          </Field>
          <Field label="目标值" hint="每行一个 IP 或目标域名；特殊值 lan 表示本机局域网地址">
            <textarea
              className="textarea textarea-sm mono"
              rows={4}
              value={hostValues}
              onChange={(event) => setHostValues(event.target.value)}
              placeholder={'127.0.0.1\n::1'}
            />
          </Field>
        </div>
      </Modal>

      <Modal
        open={hostImportOpen}
        title="批量导入 Hosts"
        onClose={() => setHostImportOpen(false)}
        width={620}
        footer={
          <>
            <button type="button" className="btn btn-ghost" onClick={() => setHostImportOpen(false)}>
              取消
            </button>
            <button type="button" className="btn btn-primary" onClick={submitHostImport}>
              导入到列表
            </button>
          </>
        }
      >
        <div className="settings-form">
          <Field
            label="Hosts 文本"
            hint="每行一条，支持「域名 IP [IP...]」「IP 域名」或「域名 = IP,IP」格式；# 开头为注释；同域名会覆盖已有列表项，导入后需点击「保存 Hosts」生效"
          >
            <textarea
              className={classNames('textarea code-textarea', hostImportError && 'input-error')}
              rows={10}
              value={hostImportText}
              onChange={(event) => {
                setHostImportText(event.target.value);
                setHostImportError('');
              }}
              placeholder={'# 示例\nexample.com 1.2.3.4\n1.2.3.4 hosts.example.com\nmulti.example.com = 1.1.1.1, 2.2.2.2'}
              spellCheck={false}
            />
          </Field>
          {hostImportError && <div className="form-error">{hostImportError}</div>}
        </div>
      </Modal>

      <Modal
        open={listenerModalOpen}
        title={listenerEditIndex !== null ? '编辑入站监听' : '添加入站监听'}
        onClose={() => setListenerModalOpen(false)}
        width={680}
        footer={
          <>
            <button type="button" className="btn btn-ghost" onClick={() => setListenerModalOpen(false)}>
              取消
            </button>
            <button type="button" className="btn btn-primary" onClick={submitListener}>
              确定
            </button>
          </>
        }
      >
        <div className="settings-form">
          <Field
            label="监听 JSON 配置"
            hint="使用内核原生 listeners 对象格式；必须包含 type，例如 mixed/socks/http/redir/tproxy/tun/vless/vmess/trojan/hysteria2/tuic 等"
          >
            <textarea
              className={classNames('textarea code-textarea', listenerError && 'input-error')}
              rows={12}
              value={listenerText}
              onChange={(event) => {
                setListenerText(event.target.value);
                setListenerError('');
              }}
              spellCheck={false}
            />
          </Field>
          {listenerError && <div className="form-error">{listenerError}</div>}
        </div>
      </Modal>

      <Modal
        open={tunnelModalOpen}
        title={tunnelEditIndex !== null ? '编辑端口转发' : '添加端口转发'}
        onClose={() => setTunnelModalOpen(false)}
        footer={
          <>
            <button type="button" className="btn btn-ghost" onClick={() => setTunnelModalOpen(false)}>
              取消
            </button>
            <button type="button" className="btn btn-primary" onClick={submitTunnel}>
              确定
            </button>
          </>
        }
      >
        <div className="settings-form">
          <div className="field">
            <span className="field-label">网络类型</span>
            <div className="flag-row">
              {['tcp', 'udp'].map((network) => (
                <label className="check-row check-row-inline" key={network}>
                  <input
                    type="checkbox"
                    checked={tunnelNetwork.includes(network)}
                    onChange={(event) => {
                      setTunnelNetwork((prev) =>
                        event.target.checked
                          ? Array.from(new Set([...prev, network]))
                          : prev.filter((item) => item !== network),
                      );
                    }}
                  />
                  <span className="mono">{network}</span>
                </label>
              ))}
            </div>
            <span className="field-hint">可同时选择 TCP 与 UDP</span>
          </div>
          <Field label="本地监听地址 (address)" hint="格式 host:port，例如 127.0.0.1:6666">
            <input
              className="input mono"
              value={tunnelAddress}
              onChange={(event) => setTunnelAddress(event.target.value)}
              placeholder="127.0.0.1:6666"
            />
          </Field>
          <Field label="目标地址 (target)" hint="格式 host:port，例如 example.com:443">
            <input
              className="input mono"
              value={tunnelTarget}
              onChange={(event) => setTunnelTarget(event.target.value)}
              placeholder="example.com:443"
            />
          </Field>
          <Field label="代理/出口 (proxy)" hint="可选：指定代理或代理组名称，留空按规则处理">
            <input
              className="input mono"
              value={tunnelProxy}
              onChange={(event) => setTunnelProxy(event.target.value)}
              placeholder="DIRECT / 代理组名称"
            />
          </Field>
        </div>
      </Modal>
    </div>
  );
}
