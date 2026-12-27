import { useEffect, useMemo, useRef, useState, type FormEvent } from 'react';
import {
  AlertTriangle,
  Bug,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  CloudUpload,
  Database,
  FileCode2,
  Globe2,
  HardDrive,
  Info,
  Power,
  RefreshCw,
  RotateCcw,
  Save,
  Settings2,
  SlidersHorizontal,
  Trash2,
} from 'lucide-react';
import { api, getSecret } from '../lib/api';
import {
  classNames,
  formatBytes,
  formatDateTime,
  formatRelative,
  hasRealTime,
  maskURL,
  parseIntegerField,
  parseNumberListField,
  splitLines,
} from '../lib/format';
import { useApp } from '../context/AppContext';
import { Badge, Card, Field, Modal, Segmented, Spinner, SwitchRow } from '../components/ui';
import { ConfigDiffView } from '../components/ConfigDiffView';
import type { ConfigDiff, LogLevel, Mode, ServiceResponse, StorageEntry, TuicServerConfig } from '../types';

interface GeneralForm {
  mode: Mode;
  logLevel: LogLevel;
  port: string;
  socksPort: string;
  mixedPort: string;
  redirPort: string;
  tproxyPort: string;
  ssConfig: string;
  vmessConfig: string;
  allowLan: boolean;
  bindAddress: string;
  skipAuthPrefixes: string;
  lanAllowedIPs: string;
  lanDisallowedIPs: string;
  ipv6: boolean;
  sniffing: boolean;
  tcpConcurrent: boolean;
  findProcessMode: 'strict' | 'always' | 'off';
  interfaceName: string;
}

interface TunForm {
  enable: boolean;
  stack: string;
  device: string;
  autoRoute: boolean;
  autoDetectInterface: boolean;
  strictRoute: boolean;
  autoRedirect: boolean;
  dnsMode: string;
  dnsHijack: string;
  mtu: string;
  gso: boolean;
  gsoMaxSize: string;
  endpointIndependentNat: boolean;
  udpTimeout: string;
  icmpTimeout: string;
  disableIcmpForwarding: boolean;
  congestionController: string;
  routeAddress: string;
  routeAddressSet: string;
  routeExcludeAddress: string;
  routeExcludeAddressSet: string;
  includeInterface: string;
  excludeInterface: string;
  includeUid: string;
  includeUidRange: string;
  excludeUid: string;
  excludeUidRange: string;
  excludeSrcPort: string;
  excludeSrcPortRange: string;
  excludeDstPort: string;
  excludeDstPortRange: string;
  includePackage: string;
  excludePackage: string;
  includeMacAddress: string;
  excludeMacAddress: string;
  inet6Address: string;
  iproute2TableIndex: string;
  iproute2RuleIndex: string;
  autoRedirectInputMark: string;
  autoRedirectOutputMark: string;
  autoRedirectFallbackRuleIndex: string;
  loopbackAddress: string;
  inet4RouteAddress: string;
  inet6RouteAddress: string;
  inet4RouteExcludeAddress: string;
  inet6RouteExcludeAddress: string;
  includeAndroidUser: string;
  fileDescriptor: string;
  recvmsgx: boolean;
  sendmsgx: boolean;
  processorsPerChannel: string;
}

interface TuicForm {
  enable: boolean;
  listen: string;
  token: string;
  users: string;
  certificate: string;
  privateKey: string;
  clientAuthType: string;
  clientAuthCert: string;
  echKey: string;
  congestionController: string;
  maxIdleTime: string;
  authenticationTimeout: string;
  alpn: string;
  maxUdpRelayPacketSize: string;
  maxDatagramFrameSize: string;
  cwnd: string;
  bbrProfile: string;
  muxOption: string;
}

function normalizeStack(stack: string | undefined): string {
  const value = (stack ?? 'mips').toLowerCase();
  if (value === 'gvisor' || value === 'mixed' || value === 'system' || value === 'mips') return value;
  return 'mips';
}

function joinList(values: string[] | null | undefined): string {
  return (values ?? []).join('\n');
}

export function SettingsPage() {
  const { config, configLoading, patchConfig, refreshConfig, toast } = useApp();
  const [general, setGeneral] = useState<GeneralForm | null>(null);
  const [tun, setTun] = useState<TunForm | null>(null);
  const [tuic, setTuic] = useState<TuicForm | null>(null);
  const [showAdvanced, setShowAdvanced] = useState(false);
  const [showTuic, setShowTuic] = useState(false);
  const [showYaml, setShowYaml] = useState(false);
  const [savingGeneral, setSavingGeneral] = useState(false);
  const [savingTun, setSavingTun] = useState(false);
  const [savingTuic, setSavingTuic] = useState(false);
  const [yaml, setYaml] = useState('');
  const [reloadPath, setReloadPath] = useState('');
  const [forceReload, setForceReload] = useState(false);
  const [busy, setBusy] = useState<string | null>(null);
  const [confirmRestart, setConfirmRestart] = useState(false);
  const [confirmRestore, setConfirmRestore] = useState(false);
  const [reloadConfirmOpen, setReloadConfirmOpen] = useState(false);
  const [reloadDiff, setReloadDiff] = useState<ConfigDiff | null>(null);
  const [reloadDiffLoading, setReloadDiffLoading] = useState(false);
  const [reloadDiffError, setReloadDiffError] = useState('');
  const [reloadError, setReloadError] = useState('');
  const [pendingApply, setPendingApply] = useState<{ kind: 'yaml' | 'file' } | null>(null);
  const [applyDiff, setApplyDiff] = useState<ConfigDiff | null>(null);
  const [applyDiffLoading, setApplyDiffLoading] = useState(false);
  const [applyDiffError, setApplyDiffError] = useState('');
  const [applyError, setApplyError] = useState('');
  const [showFileReload, setShowFileReload] = useState(false);
  const [serviceInfo, setServiceInfo] = useState<ServiceResponse | null>(null);
  const [yamlValidating, setYamlValidating] = useState(false);
  const [yamlValidation, setYamlValidation] = useState<{ ok: boolean; message: string } | null>(null);

  const [storageKey, setStorageKey] = useState('');
  const [storageValue, setStorageValue] = useState('');
  const [storageEntries, setStorageEntries] = useState<StorageEntry[]>([]);
  const [storageListLoading, setStorageListLoading] = useState(true);
  const [storageListError, setStorageListError] = useState<string | null>(null);
  const [storageDeleteTarget, setStorageDeleteTarget] = useState<string | null>(null);
  const dirtyRef = useRef({ general: false, tun: false, tuic: false });

  useEffect(() => {
    if (!config) return;
    const tunCfg = config.tun;
    const tuicCfg: Partial<TuicServerConfig> = config['tuic-server'] ?? {};
    if (!dirtyRef.current.general) setGeneral({
      mode: config.mode ?? 'rule',
      logLevel: config['log-level'] ?? 'info',
      port: String(config.port ?? 0),
      socksPort: String(config['socks-port'] ?? 0),
      mixedPort: String(config['mixed-port'] ?? 0),
      redirPort: String(config['redir-port'] ?? 0),
      tproxyPort: String(config['tproxy-port'] ?? 0),
      ssConfig: config['ss-config'] ?? '',
      vmessConfig: config['vmess-config'] ?? '',
      allowLan: !!config['allow-lan'],
      bindAddress: config['bind-address'] ?? '*',
      skipAuthPrefixes: joinList(config['skip-auth-prefixes']),
      lanAllowedIPs: joinList(config['lan-allowed-ips']),
      lanDisallowedIPs: joinList(config['lan-disallowed-ips']),
      ipv6: !!config.ipv6,
      sniffing: !!config.sniffing,
      tcpConcurrent: !!config['tcp-concurrent'],
      findProcessMode: config['find-process-mode'] ?? 'strict',
      interfaceName: config['interface-name'] ?? '',
    });
    if (!dirtyRef.current.tun) setTun({
      enable: !!tunCfg?.enable,
      stack: normalizeStack(tunCfg?.stack),
      device: tunCfg?.device ?? '',
      autoRoute: !!tunCfg?.['auto-route'],
      autoDetectInterface: !!tunCfg?.['auto-detect-interface'],
      strictRoute: !!tunCfg?.['strict-route'],
      autoRedirect: !!tunCfg?.['auto-redirect'],
      dnsMode: tunCfg?.['dns-mode'] ?? '',
      dnsHijack: joinList(tunCfg?.['dns-hijack']),
      mtu: String(tunCfg?.mtu ?? 0),
      gso: !!tunCfg?.gso,
      gsoMaxSize: String(tunCfg?.['gso-max-size'] ?? 0),
      endpointIndependentNat: !!tunCfg?.['endpoint-independent-nat'],
      udpTimeout: String(tunCfg?.['udp-timeout'] ?? 0),
      icmpTimeout: String(tunCfg?.['icmp-timeout'] ?? 0),
      disableIcmpForwarding: !!tunCfg?.['disable-icmp-forwarding'],
      congestionController: tunCfg?.['congestion-controller'] || 'cubic',
      routeAddress: joinList(tunCfg?.['route-address']),
      routeAddressSet: joinList(tunCfg?.['route-address-set']),
      routeExcludeAddress: joinList(tunCfg?.['route-exclude-address']),
      routeExcludeAddressSet: joinList(tunCfg?.['route-exclude-address-set']),
      includeInterface: joinList(tunCfg?.['include-interface']),
      excludeInterface: joinList(tunCfg?.['exclude-interface']),
      includeUid: joinList((tunCfg?.['include-uid'] ?? []).map(String)),
      includeUidRange: joinList(tunCfg?.['include-uid-range']),
      excludeUid: joinList((tunCfg?.['exclude-uid'] ?? []).map(String)),
      excludeUidRange: joinList(tunCfg?.['exclude-uid-range']),
      excludeSrcPort: joinList((tunCfg?.['exclude-src-port'] ?? []).map(String)),
      excludeSrcPortRange: joinList(tunCfg?.['exclude-src-port-range']),
      excludeDstPort: joinList((tunCfg?.['exclude-dst-port'] ?? []).map(String)),
      excludeDstPortRange: joinList(tunCfg?.['exclude-dst-port-range']),
      includePackage: joinList(tunCfg?.['include-package']),
      excludePackage: joinList(tunCfg?.['exclude-package']),
      includeMacAddress: joinList(tunCfg?.['include-mac-address']),
      excludeMacAddress: joinList(tunCfg?.['exclude-mac-address']),
      inet6Address: joinList(tunCfg?.['inet6-address']),
      iproute2TableIndex: String(tunCfg?.['iproute2-table-index'] ?? 0),
      iproute2RuleIndex: String(tunCfg?.['iproute2-rule-index'] ?? 0),
      autoRedirectInputMark: String(tunCfg?.['auto-redirect-input-mark'] ?? 0),
      autoRedirectOutputMark: String(tunCfg?.['auto-redirect-output-mark'] ?? 0),
      autoRedirectFallbackRuleIndex: String(tunCfg?.['auto-redirect-iproute2-fallback-rule-index'] ?? 0),
      loopbackAddress: joinList(tunCfg?.['loopback-address']),
      inet4RouteAddress: joinList(tunCfg?.['inet4-route-address']),
      inet6RouteAddress: joinList(tunCfg?.['inet6-route-address']),
      inet4RouteExcludeAddress: joinList(tunCfg?.['inet4-route-exclude-address']),
      inet6RouteExcludeAddress: joinList(tunCfg?.['inet6-route-exclude-address']),
      includeAndroidUser: joinList((tunCfg?.['include-android-user'] ?? []).map(String)),
      fileDescriptor: String(tunCfg?.['file-descriptor'] ?? 0),
      recvmsgx: !!tunCfg?.recvmsgx,
      sendmsgx: !!tunCfg?.sendmsgx,
      processorsPerChannel: String(tunCfg?.['processors-per-channel'] ?? 0),
    });
    if (!dirtyRef.current.tuic) setTuic({
      enable: !!tuicCfg.enable,
      listen: tuicCfg.listen ?? '',
      token: joinList(tuicCfg.token),
      users: Object.entries(tuicCfg.users ?? {})
        .map(([user, pass]) => `${user}:${pass}`)
        .join('\n'),
      certificate: tuicCfg.certificate ?? '',
      privateKey: tuicCfg['private-key'] ?? '',
      clientAuthType: tuicCfg['client-auth-type'] ?? '',
      clientAuthCert: tuicCfg['client-auth-cert'] ?? '',
      echKey: tuicCfg['ech-key'] ?? '',
      congestionController: tuicCfg['congestion-controller'] ?? '',
      maxIdleTime: String(tuicCfg['max-idle-time'] ?? 0),
      authenticationTimeout: String(tuicCfg['authentication-timeout'] ?? 0),
      alpn: joinList(tuicCfg.alpn),
      maxUdpRelayPacketSize: String(tuicCfg['max-udp-relay-packet-size'] ?? 0),
      maxDatagramFrameSize: String(tuicCfg['max-datagram-frame-size'] ?? 0),
      cwnd: String(tuicCfg.cwnd ?? 0),
      bbrProfile: tuicCfg['bbr-profile'] ?? '',
      muxOption: tuicCfg['mux-option'] ? JSON.stringify(tuicCfg['mux-option'], null, 2) : '',
    });
  }, [config]);

  const updateGeneral = <K extends keyof GeneralForm>(key: K, value: GeneralForm[K]) => {
    dirtyRef.current.general = true;
    setGeneral((prev) => (prev ? { ...prev, [key]: value } : prev));
  };

  const updateTun = <K extends keyof TunForm>(key: K, value: TunForm[K]) => {
    dirtyRef.current.tun = true;
    setTun((prev) => (prev ? { ...prev, [key]: value } : prev));
  };

  const updateTuic = <K extends keyof TuicForm>(key: K, value: TuicForm[K]) => {
    dirtyRef.current.tuic = true;
    setTuic((prev) => (prev ? { ...prev, [key]: value } : prev));
  };

  const saveGeneral = async (event: FormEvent) => {
    event.preventDefault();
    if (!general) return;
    let payload: Record<string, unknown>;
    try {
      payload = {
        mode: general.mode,
        'log-level': general.logLevel,
        port: parseIntegerField('HTTP 端口', general.port, 0, 65535),
        'socks-port': parseIntegerField('SOCKS 端口', general.socksPort, 0, 65535),
        'mixed-port': parseIntegerField('Mixed 端口', general.mixedPort, 0, 65535),
        'redir-port': parseIntegerField('Redir 端口', general.redirPort, 0, 65535),
        'tproxy-port': parseIntegerField('TProxy 端口', general.tproxyPort, 0, 65535),
        'ss-config': general.ssConfig.trim(),
        'vmess-config': general.vmessConfig.trim(),
        'allow-lan': general.allowLan,
        'bind-address': general.bindAddress,
        'skip-auth-prefixes': splitLines(general.skipAuthPrefixes),
        'lan-allowed-ips': splitLines(general.lanAllowedIPs),
        'lan-disallowed-ips': splitLines(general.lanDisallowedIPs),
        ipv6: general.ipv6,
        sniffing: general.sniffing,
        'tcp-concurrent': general.tcpConcurrent,
        'find-process-mode': general.findProcessMode,
        'interface-name': general.interfaceName,
      };
    } catch (err) {
      toast((err as Error).message, 'error');
      return;
    }
    setSavingGeneral(true);
    const ok = await patchConfig(payload, '基本设置已保存并应用');
    if (ok) dirtyRef.current.general = false;
    setSavingGeneral(false);
  };

  const saveTun = async (event: FormEvent) => {
    event.preventDefault();
    if (!tun) return;
    let payload: Record<string, unknown>;
    try {
      payload = {
        tun: {
          enable: tun.enable,
          stack: tun.stack,
          device: tun.device,
          'auto-route': tun.autoRoute,
          'auto-detect-interface': tun.autoDetectInterface,
          'strict-route': tun.strictRoute,
          'auto-redirect': tun.autoRedirect,
          'dns-mode': tun.dnsMode,
          'dns-hijack': splitLines(tun.dnsHijack),
          mtu: parseIntegerField('MTU', tun.mtu, 0, 4294967295),
          gso: tun.gso,
          'gso-max-size': parseIntegerField('GSO 最大尺寸', tun.gsoMaxSize, 0, 4294967295),
          'endpoint-independent-nat': tun.endpointIndependentNat,
          'udp-timeout': parseIntegerField('UDP 超时', tun.udpTimeout),
          'icmp-timeout': parseIntegerField('ICMP 超时', tun.icmpTimeout),
          'disable-icmp-forwarding': tun.disableIcmpForwarding,
          'congestion-controller': tun.congestionController,
          'route-address': splitLines(tun.routeAddress),
          'route-address-set': splitLines(tun.routeAddressSet),
          'route-exclude-address': splitLines(tun.routeExcludeAddress),
          'route-exclude-address-set': splitLines(tun.routeExcludeAddressSet),
          'include-interface': splitLines(tun.includeInterface),
          'exclude-interface': splitLines(tun.excludeInterface),
          'include-uid': parseNumberListField('包含 UID', tun.includeUid),
          'include-uid-range': splitLines(tun.includeUidRange),
          'exclude-uid': parseNumberListField('排除 UID', tun.excludeUid),
          'exclude-uid-range': splitLines(tun.excludeUidRange),
          'exclude-src-port': parseNumberListField('排除源端口', tun.excludeSrcPort, 0, 65535),
          'exclude-src-port-range': splitLines(tun.excludeSrcPortRange),
          'exclude-dst-port': parseNumberListField('排除目标端口', tun.excludeDstPort, 0, 65535),
          'exclude-dst-port-range': splitLines(tun.excludeDstPortRange),
          'include-package': splitLines(tun.includePackage),
          'exclude-package': splitLines(tun.excludePackage),
          'include-mac-address': splitLines(tun.includeMacAddress),
          'exclude-mac-address': splitLines(tun.excludeMacAddress),
          'inet6-address': splitLines(tun.inet6Address),
          'iproute2-table-index': parseIntegerField('iproute2 表索引', tun.iproute2TableIndex),
          'iproute2-rule-index': parseIntegerField('iproute2 规则索引', tun.iproute2RuleIndex),
          'auto-redirect-input-mark': parseIntegerField('自动重定向输入标记', tun.autoRedirectInputMark, 0, 4294967295),
          'auto-redirect-output-mark': parseIntegerField('自动重定向输出标记', tun.autoRedirectOutputMark, 0, 4294967295),
          'auto-redirect-iproute2-fallback-rule-index': parseIntegerField('auto-redirect 回退规则索引', tun.autoRedirectFallbackRuleIndex),
          'loopback-address': splitLines(tun.loopbackAddress),
          'inet4-route-address': splitLines(tun.inet4RouteAddress),
          'inet6-route-address': splitLines(tun.inet6RouteAddress),
          'inet4-route-exclude-address': splitLines(tun.inet4RouteExcludeAddress),
          'inet6-route-exclude-address': splitLines(tun.inet6RouteExcludeAddress),
          'include-android-user': parseNumberListField('包含 Android 用户', tun.includeAndroidUser),
          'file-descriptor': parseIntegerField('TUN 文件描述符', tun.fileDescriptor),
          recvmsgx: tun.recvmsgx,
          sendmsgx: tun.sendmsgx,
          'processors-per-channel': parseIntegerField('每通道处理器数', tun.processorsPerChannel),
        },
      };
    } catch (err) {
      toast((err as Error).message, 'error');
      return;
    }
    setSavingTun(true);
    const ok = await patchConfig(payload, tun.enable ? 'TUN 设置已保存并尝试启用' : 'TUN 设置已保存');
    if (ok) dirtyRef.current.tun = false;
    setSavingTun(false);
  };

  const saveTuic = async (event: FormEvent) => {
    event.preventDefault();
    if (!tuic) return;
    const users: Record<string, string> = {};
    for (const rawLine of tuic.users.split(/\r?\n/)) {
      const line = rawLine.trim();
      if (!line) continue;
      const index = line.indexOf(':');
      if (index > 0) {
        users[line.slice(0, index).trim()] = line.slice(index + 1).trim();
      }
    }
    let payload: Record<string, unknown>;
    try {
      let muxOption: Record<string, unknown> = {};
      if (tuic.muxOption.trim()) {
        const parsed = JSON.parse(tuic.muxOption);
        if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
          throw new Error('mux-option 必须是 JSON 对象');
        }
        muxOption = parsed as Record<string, unknown>;
      }
      payload = {
        'tuic-server': {
          enable: tuic.enable,
          listen: tuic.listen.trim(),
          token: splitLines(tuic.token),
          users,
          certificate: tuic.certificate.trim(),
          'private-key': tuic.privateKey.trim(),
          'client-auth-type': tuic.clientAuthType.trim(),
          'client-auth-cert': tuic.clientAuthCert.trim(),
          'ech-key': tuic.echKey.trim(),
          'congestion-controller': tuic.congestionController.trim(),
          'max-idle-time': parseIntegerField('最大空闲时间', tuic.maxIdleTime),
          'authentication-timeout': parseIntegerField('认证超时', tuic.authenticationTimeout),
          alpn: splitLines(tuic.alpn),
          'max-udp-relay-packet-size': parseIntegerField('UDP 中继最大包长', tuic.maxUdpRelayPacketSize),
          'max-datagram-frame-size': parseIntegerField('最大数据报帧长', tuic.maxDatagramFrameSize),
          cwnd: parseIntegerField('CWND', tuic.cwnd),
          'bbr-profile': tuic.bbrProfile.trim(),
          'mux-option': muxOption,
        },
      };
    } catch (err) {
      toast((err as Error).message, 'error');
      return;
    }
    setSavingTuic(true);
    const ok = await patchConfig(payload, 'TUIC 服务端设置已保存');
    if (ok) dirtyRef.current.tuic = false;
    setSavingTuic(false);
  };

  const resetOverrides = async (
    key: 'general' | 'tun' | 'tuic',
    resetKeys: string[],
    label: string,
  ) => {
    if (!serviceInfo) {
      toast('服务配置尚未加载，请稍后重试', 'error');
      return;
    }
    setBusy(`reset-${key}`);
    try {
      await api.patch('/service', { reset: resetKeys, apply: true });
      dirtyRef.current[key] = false;
      const next = await api.get<ServiceResponse>('/service');
      setServiceInfo(next);
      await refreshConfig();
      toast(`${label}已恢复为跟随当前配置源`, 'success');
    } catch (err) {
      toast((err as Error).message || `${label}恢复失败`, 'error');
    } finally {
      setBusy(null);
    }
  };

  const clearDirty = () => {
    dirtyRef.current = { general: false, tun: false, tuic: false };
  };

  const doJob = async (key: string, message: string, job: () => Promise<unknown>) => {
    setBusy(key);
    try {
      await job();
      toast(message, 'success');
    } catch (err) {
      toast((err as Error).message || '操作失败', 'error');
    } finally {
      setBusy(null);
    }
  };

  const forceQuery = forceReload ? '?force=true' : '';

  const openReloadConfirm = async () => {
    setReloadConfirmOpen(true);
    setReloadDiff(null);
    setReloadDiffError('');
    setReloadError('');
    const activeName = serviceInfo?.active;
    if (!activeName || serviceInfo?.explicit) return;
    setReloadDiffLoading(true);
    try {
      const diff = await api.post<ConfigDiff>('/configs/diff', { source: activeName });
      setReloadDiff(diff);
    } catch (err) {
      setReloadDiffError((err as Error).message || '无法计算配置差异');
    } finally {
      setReloadDiffLoading(false);
    }
  };

  const confirmReloadCurrentSource = async () => {
    setBusy('reload-source');
    setReloadError('');
    try {
      await api.post('/configs/reset');
      clearDirty();
      await refreshConfig();
      toast('当前配置源已重新加载', 'success');
      setReloadConfirmOpen(false);
      window.dispatchEvent(new Event('mihomo-backups-changed'));
    } catch (err) {
      const message = (err as Error).message || '重新加载当前配置源失败';
      setReloadError(message);
      toast(message, 'error');
    } finally {
      setBusy(null);
    }
  };

  const openApplyConfirm = async (kind: 'yaml' | 'file') => {
    if (kind === 'yaml' && !yaml.trim()) {
      toast('请先粘贴 YAML 配置内容', 'error');
      return;
    }
    const targetPath = reloadPath.trim() || serviceInfo?.['default-local'] || '';
    if (kind === 'file' && !targetPath) {
      toast('请填写 YAML 文件路径', 'error');
      return;
    }
    setPendingApply({ kind });
    setApplyDiff(null);
    setApplyDiffError('');
    setApplyError('');
    setApplyDiffLoading(true);
    try {
      const diff = await api.post<ConfigDiff>(
        '/configs/diff',
        kind === 'yaml' ? { payload: yaml } : { path: targetPath },
      );
      setApplyDiff(diff);
    } catch (err) {
      setApplyDiffError((err as Error).message || '无法计算配置差异');
    } finally {
      setApplyDiffLoading(false);
    }
  };

  const confirmPendingApply = async () => {
    if (!pendingApply) return;
    const kind = pendingApply.kind;
    setBusy(kind === 'yaml' ? 'yaml' : 'reload');
    setApplyError('');
    try {
      if (kind === 'yaml') {
        await api.put(`/configs${forceQuery}`, { payload: yaml });
        setYaml('');
        setYamlValidation(null);
        setShowYaml(false);
      } else {
        await api.put(`/configs${forceQuery}`, { path: reloadPath.trim() });
      }
      clearDirty();
      await refreshConfig();
      toast(kind === 'yaml' ? 'YAML 配置已临时应用（未保存到磁盘）' : '已从指定 YAML 文件加载配置', 'success');
      setPendingApply(null);
    } catch (err) {
      const message = (err as Error).message || '应用配置失败';
      setApplyError(message);
      toast(message, 'error');
    } finally {
      setBusy(null);
    }
  };

  const validateYaml = async () => {
    if (!yaml.trim()) {
      toast('请先粘贴 YAML 配置内容', 'error');
      return;
    }
    setYamlValidating(true);
    setYamlValidation(null);
    try {
      await api.post('/configs/validate', { payload: yaml });
      setYamlValidation({ ok: true, message: 'YAML 校验通过，可以应用到运行中的内核' });
    } catch (err) {
      const message = (err as Error).message || 'YAML 校验失败';
      setYamlValidation({ ok: false, message });
      toast(message, 'error');
    } finally {
      setYamlValidating(false);
    }
  };

  const restartCore = async () => {
    setConfirmRestart(false);
    void doJob('restart', '已发送重启指令', () => api.post('/restart'));
  };

  const restoreConfig = () => {
    setConfirmRestore(false);
    void doJob('restore', '已重新加载当前配置源并保留本地设置', async () => {
      await api.post('/configs/reset');
      clearDirty();
      await refreshConfig();
    });
  };

  const refreshStorageEntries = async (showLoading = false) => {
    if (showLoading) setStorageListLoading(true);
    try {
      const res = await api.get<{ entries: StorageEntry[] }>('/storage');
      setStorageEntries(res?.entries ?? []);
      setStorageListError(null);
    } catch (err) {
      setStorageListError((err as Error).message || '读取存储列表失败');
    } finally {
      setStorageListLoading(false);
    }
  };

  const fetchStorageValue = async (key: string, silent = false) => {
    const trimmed = key.trim();
    if (!trimmed) {
      toast('请输入存储键名', 'error');
      return;
    }
    setBusy('storage-get');
    try {
      const value = await api.get<unknown>(`/storage/${encodeURIComponent(trimmed)}`);
      if (value === null || value === undefined) {
        setStorageValue('');
        if (!silent) toast('该键不存在或为空，可以直接编辑后保存创建', 'info');
      } else {
        setStorageValue(JSON.stringify(value, null, 2));
        if (!silent) toast('已读取键值', 'success');
      }
    } catch (err) {
      toast((err as Error).message || '读取失败', 'error');
    } finally {
      setBusy(null);
    }
  };

  const selectStorageEntry = async (key: string) => {
    setStorageKey(key);
    await fetchStorageValue(key, true);
  };

  const formatStorageValue = () => {
    try {
      setStorageValue(JSON.stringify(JSON.parse(storageValue), null, 2));
    } catch (err) {
      toast(`无法格式化：${(err as Error).message}`, 'error');
    }
  };

  const saveStorage = async () => {
    const key = storageKey.trim();
    if (!key) {
      toast('请输入存储键名', 'error');
      return;
    }
    if (new TextEncoder().encode(key).length > 64) {
      toast('存储键名不能超过 64 字节', 'error');
      return;
    }
    let parsed: unknown;
    try {
      parsed = JSON.parse(storageValue);
    } catch (err) {
      toast(`存储值必须是合法的 JSON：${(err as Error).message}`, 'error');
      return;
    }
    const existed = storageEntries.some((entry) => entry.key === key);
    setBusy('storage-put');
    try {
      await api.put(`/storage/${encodeURIComponent(key)}`, parsed);
      setStorageKey(key);
      setStorageValue(JSON.stringify(parsed, null, 2));
      await refreshStorageEntries();
      toast(existed ? `键值 ${key} 已更新` : `键值 ${key} 已创建`, 'success');
    } catch (err) {
      toast((err as Error).message || '保存失败', 'error');
    } finally {
      setBusy(null);
    }
  };

  const openDebugEndpoint = async (path: string) => {
    const target = window.open('about:blank', '_blank');
    if (target) target.opener = null;
    const headers = new Headers();
    const secret = getSecret();
    if (secret) headers.set('Authorization', `Bearer ${secret}`);
    try {
      const res = await fetch(path, { headers });
      if (res.status === 401) {
        window.dispatchEvent(new Event('mihomo-unauthorized'));
        throw new Error('Unauthorized');
      }
      if (!res.ok) {
        const text = await res.text();
        throw new Error(text || `${res.status} ${res.statusText}`);
      }
      const blob = await res.blob();
      const url = URL.createObjectURL(blob);
      if (target) {
        target.location.href = url;
      } else {
        window.open(url, '_blank', 'noopener,noreferrer');
      }
      window.setTimeout(() => URL.revokeObjectURL(url), 60000);
    } catch (err) {
      target?.close();
      toast((err as Error).message || '打开调试接口失败', 'error');
    }
  };

  const deleteStorage = async () => {
    const key = storageDeleteTarget;
    if (!key) return;
    setStorageDeleteTarget(null);
    setBusy('storage-del');
    try {
      await api.delete(`/storage/${encodeURIComponent(key)}`);
      if (storageKey.trim() === key) {
        setStorageKey('');
        setStorageValue('');
      }
      await refreshStorageEntries();
      toast(`键值 ${key} 已删除`, 'success');
    } catch (err) {
      toast((err as Error).message || '删除失败', 'error');
    } finally {
      setBusy(null);
    }
  };

  useEffect(() => {
    void api
      .get<ServiceResponse>('/service')
      .then(setServiceInfo)
      .catch(() => {});
    void refreshStorageEntries(true);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const storageKeyTrimmed = storageKey.trim();
  const storageKeyBytes = new TextEncoder().encode(storageKeyTrimmed).length;
  const storageKeyValid = storageKeyTrimmed.length > 0 && storageKeyBytes <= 64;
  const storageKeyExists = storageEntries.some((entry) => entry.key === storageKeyTrimmed);
  const storageValidation = useMemo(() => {
    if (!storageValue.trim()) return { valid: false, message: '请输入 JSON 内容' };
    try {
      JSON.parse(storageValue);
      return { valid: true, message: 'JSON 格式正确' };
    } catch (err) {
      return { valid: false, message: (err as Error).message };
    }
  }, [storageValue]);

  const configuredSource = serviceInfo?.sources?.find((src) => src.name === serviceInfo.active) ?? null;
  const currentSource = serviceInfo?.sources?.find((src) => src.name === serviceInfo.current) ?? null;
  const activeSource = currentSource ?? configuredSource;
  const sourceFallback =
    !serviceInfo?.explicit && configuredSource && activeSource && configuredSource.name !== activeSource.name
      ? configuredSource
      : null;
  const activeSourceLocation = activeSource?.type === 'remote' ? maskURL(activeSource.url) : activeSource?.path || '';
  const activeSourceLabel = serviceInfo?.explicit
    ? 'CLI 显式配置（-f / -config / stdin）'
    : activeSource?.name || serviceInfo?.current || serviceInfo?.active || '—';

  if (configLoading && !config) {
    return (
      <Card>
        <div className="center-loading">
          <Spinner size={22} /> 正在加载配置…
        </div>
      </Card>
    );
  }

  if (!config || !general || !tun || !tuic) {
    return (
      <Card>
        <div className="center-loading">无法获取配置信息</div>
      </Card>
    );
  }

  return (
    <div className="page-stack">
      <Card
        title={
          <span className="title-with-icon">
            <Settings2 size={18} /> 基本设置
          </span>
        }
        subtitle="修改会立即生效并持久化到本地 service.yaml，重启后保持并覆盖远程配置中的同名字段"
        actions={
          <div className="card-actions">
            <Badge tone="success">本地持久化</Badge>
            <button
              type="button"
              className="btn btn-ghost btn-sm"
              disabled={busy !== null || savingGeneral || savingTun || savingTuic}
              onClick={() =>
                void resetOverrides(
                  'general',
                  [
                    'mode',
                    'log-level',
                    'ipv6',
                    'sniffer-enabled',
                    'tcp-concurrent',
                    'find-process-mode',
                    'interface-name',
                    'port',
                    'socks-port',
                    'redir-port',
                    'tproxy-port',
                    'mixed-port',
                    'ss-config',
                    'vmess-config',
                    'allow-lan',
                    'bind-address',
                    'skip-auth-prefixes',
                    'lan-allowed-ips',
                    'lan-disallowed-ips',
                  ],
                  '基本设置',
                )
              }
            >
              {busy === 'reset-general' ? <Spinner size={14} /> : <RotateCcw size={14} />} 恢复跟随配置源
            </button>
            <button
              type="button"
              className="btn btn-secondary btn-sm"
              disabled={busy !== null || savingGeneral || savingTun || savingTuic}
              onClick={() => setConfirmRestore(true)}
            >
              <RefreshCw size={14} /> 重载配置源
            </button>
          </div>
        }
      >
        <form className="settings-form" onSubmit={saveGeneral}>
          <div className="form-section">
            <h4>运行模式</h4>
            <div className="form-grid">
              <div className="field">
                <span className="field-label">代理模式</span>
                <Segmented<Mode>
                  value={general.mode}
                  options={[
                    { value: 'rule', label: '规则 Rule' },
                    { value: 'global', label: '全局 Global' },
                    { value: 'direct', label: '直连 Direct' },
                  ]}
                  onChange={(value) => updateGeneral('mode', value)}
                />
              </div>
              <Field label="日志级别">
                <select
                  className="select"
                  value={general.logLevel}
                  onChange={(event) => updateGeneral('logLevel', event.target.value as LogLevel)}
                >
                  <option value="debug">debug</option>
                  <option value="info">info</option>
                  <option value="warning">warning</option>
                  <option value="error">error</option>
                  <option value="silent">silent</option>
                </select>
              </Field>
              <Field label="进程匹配模式" hint="strict 由内核判断，always 强制查找，off 关闭">
                <select
                  className="select"
                  value={general.findProcessMode}
                  onChange={(event) => updateGeneral('findProcessMode', event.target.value as GeneralForm['findProcessMode'])}
                >
                  <option value="strict">strict</option>
                  <option value="always">always</option>
                  <option value="off">off</option>
                </select>
              </Field>
              <Field label="出口网卡" hint="留空表示自动 / 使用默认路由">
                <input
                  className="input"
                  value={general.interfaceName}
                  onChange={(event) => updateGeneral('interfaceName', event.target.value)}
                  placeholder="例如 en0"
                />
              </Field>
            </div>
          </div>

          <div className="form-section">
            <h4>入站端口</h4>
            <div className="form-grid form-grid-5">
              <Field label="Mixed 端口">
                <input className="input" inputMode="numeric" value={general.mixedPort} onChange={(event) => updateGeneral('mixedPort', event.target.value)} />
              </Field>
              <Field label="HTTP 端口">
                <input className="input" inputMode="numeric" value={general.port} onChange={(event) => updateGeneral('port', event.target.value)} />
              </Field>
              <Field label="SOCKS 端口">
                <input className="input" inputMode="numeric" value={general.socksPort} onChange={(event) => updateGeneral('socksPort', event.target.value)} />
              </Field>
              <Field label="Redir 端口">
                <input className="input" inputMode="numeric" value={general.redirPort} onChange={(event) => updateGeneral('redirPort', event.target.value)} />
              </Field>
              <Field label="TProxy 端口">
                <input className="input" inputMode="numeric" value={general.tproxyPort} onChange={(event) => updateGeneral('tproxyPort', event.target.value)} />
              </Field>
            </div>
            <div className="form-grid">
              <Field label="内嵌 ShadowSocks 服务 (ss-config)" hint="填写 ss:// 分享链接，留空关闭">
                <input
                  className="input"
                  value={general.ssConfig}
                  onChange={(event) => updateGeneral('ssConfig', event.target.value)}
                  placeholder="ss://..."
                />
              </Field>
              <Field label="内嵌 VMess 服务 (vmess-config)" hint="填写 vmess:// 分享链接，留空关闭">
                <input
                  className="input"
                  value={general.vmessConfig}
                  onChange={(event) => updateGeneral('vmessConfig', event.target.value)}
                  placeholder="vmess://..."
                />
              </Field>
            </div>
            <div className="field-hint">端口设为 0 表示关闭对应入站监听。</div>
          </div>

          <div className="form-section">
            <h4>访问与网络</h4>
            <Field label="绑定地址" hint="仅允许局域网开启时生效，* 表示所有地址">
              <input className="input" value={general.bindAddress} onChange={(event) => updateGeneral('bindAddress', event.target.value)} />
            </Field>
            <div className="switch-grid">
              <SwitchRow
                title="允许局域网连接"
                description="让其他设备使用本机代理"
                checked={general.allowLan}
                onChange={(value) => updateGeneral('allowLan', value)}
              />
              <SwitchRow
                title="启用 IPv6"
                description="全局 IPv6 开关，关闭后屏蔽 IPv6 流量"
                checked={general.ipv6}
                onChange={(value) => updateGeneral('ipv6', value)}
              />
              <SwitchRow
                title="域名嗅探"
                description="从 TLS/HTTP/QUIC 数据中嗅探目标域名（默认 HTTP 80、TLS/QUIC 443；详细端口与跳过规则在「高级配置」页）"
                checked={general.sniffing}
                onChange={(value) => updateGeneral('sniffing', value)}
              />
              <SwitchRow
                title="TCP 并发拨号"
                description="向多个解析 IP 同时发起连接并取最快成功者"
                checked={general.tcpConcurrent}
                onChange={(value) => updateGeneral('tcpConcurrent', value)}
              />
            </div>
            <div className="form-grid">
              <Field label="跳过认证的 IP 段 (skip-auth-prefixes)" hint="每行一个 CIDR，来自这些地址的连接无需认证">
                <textarea
                  className="textarea textarea-sm"
                  rows={3}
                  value={general.skipAuthPrefixes}
                  onChange={(event) => updateGeneral('skipAuthPrefixes', event.target.value)}
                  placeholder={'127.0.0.1/8\n::1/128'}
                />
              </Field>
              <Field label="允许的局域网 IP 段 (lan-allowed-ips)" hint="每行一个 CIDR，留空将拒绝所有局域网连接">
                <textarea
                  className="textarea textarea-sm"
                  rows={3}
                  value={general.lanAllowedIPs}
                  onChange={(event) => updateGeneral('lanAllowedIPs', event.target.value)}
                  placeholder={'0.0.0.0/0\n::/0'}
                />
              </Field>
              <Field label="禁止的局域网 IP 段 (lan-disallowed-ips)" hint="黑名单优先级高于白名单，每行一个 CIDR">
                <textarea
                  className="textarea textarea-sm"
                  rows={3}
                  value={general.lanDisallowedIPs}
                  onChange={(event) => updateGeneral('lanDisallowedIPs', event.target.value)}
                />
              </Field>
            </div>
          </div>

          <div className="form-actions">
            <button type="submit" className="btn btn-primary" disabled={savingGeneral}>
              {savingGeneral ? <Spinner /> : <Save size={15} />}
              保存并应用
            </button>
            <span className="muted">修改会立即生效并写入本地 service.yaml，重启后保持一致，并优先于远程 Clash YAML 的同名字段</span>
          </div>
        </form>
      </Card>

      <Card
        title={
          <span className="title-with-icon">
            <SlidersHorizontal size={18} /> TUN 模式
          </span>
        }
        subtitle="虚拟网卡透明代理，启用通常需要管理员 / root 权限"
        actions={
          <div className="card-actions">
            <Badge tone={tun.enable ? 'success' : 'neutral'}>{tun.enable ? '已启用' : '未启用'}</Badge>
            <button
              type="button"
              className="btn btn-ghost btn-sm"
              disabled={busy !== null || savingTun}
              onClick={() => void resetOverrides('tun', ['tun'], 'TUN 设置')}
            >
              {busy === 'reset-tun' ? <Spinner size={14} /> : <RotateCcw size={14} />} 恢复跟随配置源
            </button>
          </div>
        }
      >
        <form className="settings-form" onSubmit={saveTun}>
          <div className="form-section">
            <SwitchRow
              title="启用 TUN"
              description="接管系统流量，配合规则与 DNS 实现全局透明代理"
              checked={tun.enable}
              onChange={(value) => updateTun('enable', value)}
            />
            <div className="form-grid">
              <Field label="协议栈" hint="gVisor 需要编译时带 with_gvisor 标签；mips 为默认方案">
                <select className="select" value={tun.stack} onChange={(event) => updateTun('stack', event.target.value)}>
                  <option value="mips">mips</option>
                  <option value="mixed">mixed</option>
                  <option value="system">system</option>
                  <option value="gvisor">gvisor</option>
                </select>
              </Field>
              <Field label="设备名称" hint="留空自动选择（macOS 为 utunN）">
                <input className="input" value={tun.device} onChange={(event) => updateTun('device', event.target.value)} placeholder="Meta / utun / tun" />
              </Field>
              <Field label="MTU" hint="0 使用默认值 9000">
                <input className="input" inputMode="numeric" value={tun.mtu} onChange={(event) => updateTun('mtu', event.target.value)} />
              </Field>
              <Field label="DNS 模式">
                <select className="select" value={tun.dnsMode} onChange={(event) => updateTun('dnsMode', event.target.value)}>
                  <option value="">自动（默认）</option>
                  <option value="disabled">disabled - 不设置系统 DNS</option>
                  <option value="native">native - 将 TUN 地址设为系统 DNS</option>
                  <option value="hijack">hijack - 额外劫持 53 端口流量</option>
                </select>
              </Field>
              <Field label="拥塞控制" hint="仅 mips 协议栈生效">
                <select
                  className="select"
                  value={tun.congestionController}
                  onChange={(event) => updateTun('congestionController', event.target.value)}
                >
                  <option value="cubic">cubic</option>
                  <option value="reno">reno</option>
                  <option value="bbr">bbr</option>
                  <option value="bbr3">bbr3</option>
                </select>
              </Field>
            </div>
            <Field label="DNS 劫持地址" hint="每行一个，例如 any:53、0.0.0.0:53、[::]:53">
              <textarea
                className="textarea textarea-sm"
                rows={2}
                value={tun.dnsHijack}
                onChange={(event) => updateTun('dnsHijack', event.target.value)}
                placeholder="0.0.0.0:53"
              />
            </Field>
          </div>

          <div className="form-section">
            <h4>路由行为</h4>
            <div className="switch-grid">
              <SwitchRow
                title="自动路由 (auto-route)"
                description="自动配置系统路由表，将流量导入 TUN"
                checked={tun.autoRoute}
                onChange={(value) => updateTun('autoRoute', value)}
              />
              <SwitchRow
                title="自动识别出口网卡"
                description="避免 TUN 回环，自动绑定物理出口网卡"
                checked={tun.autoDetectInterface}
                onChange={(value) => updateTun('autoDetectInterface', value)}
              />
              <SwitchRow
                title="严格路由 (strict-route)"
                description="阻止流量绕过 TUN 泄漏，设备间可能无法互访"
                checked={tun.strictRoute}
                onChange={(value) => updateTun('strictRoute', value)}
              />
              <SwitchRow
                title="自动重定向 (auto-redirect)"
                description="仅 Linux，需要 auto-route，自动配置 iptables/nftables"
                checked={tun.autoRedirect}
                onChange={(value) => updateTun('autoRedirect', value)}
              />
              <SwitchRow
                title="端点无关 NAT"
                description="endpoint-independent-nat，便于部分 P2P/UDP 应用"
                checked={tun.endpointIndependentNat}
                onChange={(value) => updateTun('endpointIndependentNat', value)}
              />
              <SwitchRow
                title="禁用 ICMP 转发"
                description="避免某些环境下的 ICMP 环回问题"
                checked={tun.disableIcmpForwarding}
                onChange={(value) => updateTun('disableIcmpForwarding', value)}
              />
              <SwitchRow
                title="GSO"
                description="通用分段卸载，仅 Linux 支持"
                checked={tun.gso}
                onChange={(value) => updateTun('gso', value)}
              />
            </div>
            <div className="form-grid">
              <Field label="GSO 最大尺寸">
                <input className="input" inputMode="numeric" value={tun.gsoMaxSize} onChange={(event) => updateTun('gsoMaxSize', event.target.value)} />
              </Field>
              <Field label="UDP 超时（秒）" hint="0 使用默认值">
                <input className="input" inputMode="numeric" value={tun.udpTimeout} onChange={(event) => updateTun('udpTimeout', event.target.value)} />
              </Field>
              <Field label="ICMP 超时（秒）" hint="0 使用默认值">
                <input className="input" inputMode="numeric" value={tun.icmpTimeout} onChange={(event) => updateTun('icmpTimeout', event.target.value)} />
              </Field>
            </div>
          </div>

          <div className="form-section">
            <button type="button" className="collapse-btn" onClick={() => setShowAdvanced((v) => !v)}>
              {showAdvanced ? <ChevronDown size={16} /> : <ChevronRight size={16} />}
              高级路由与过滤选项
            </button>
            {showAdvanced && (
              <div className="advanced-grid">
                <Field label="自定义路由地址 (route-address)" hint="每行一个 CIDR；启用 auto-route 时替代默认路由">
                  <textarea
                    className="textarea textarea-sm"
                    rows={3}
                    value={tun.routeAddress}
                    onChange={(event) => updateTun('routeAddress', event.target.value)}
                    placeholder={'0.0.0.0/1\n128.0.0.0/1'}
                  />
                </Field>
                <Field label="路由地址规则集 (route-address-set)" hint="每行一个 rule-provider 名称，仅作用 Linux+nftables">
                  <textarea
                    className="textarea textarea-sm"
                    rows={3}
                    value={tun.routeAddressSet}
                    onChange={(event) => updateTun('routeAddressSet', event.target.value)}
                  />
                </Field>
                <Field label="排除路由地址 (route-exclude-address)" hint="每行一个 CIDR">
                  <textarea
                    className="textarea textarea-sm"
                    rows={3}
                    value={tun.routeExcludeAddress}
                    onChange={(event) => updateTun('routeExcludeAddress', event.target.value)}
                  />
                </Field>
                <Field label="排除路由规则集 (route-exclude-address-set)" hint="每行一个 rule-provider 名称">
                  <textarea
                    className="textarea textarea-sm"
                    rows={3}
                    value={tun.routeExcludeAddressSet}
                    onChange={(event) => updateTun('routeExcludeAddressSet', event.target.value)}
                  />
                </Field>
                <Field label="IPv4 路由地址 (inet4-route-address)" hint="每行一个 CIDR">
                  <textarea
                    className="textarea textarea-sm"
                    rows={2}
                    value={tun.inet4RouteAddress}
                    onChange={(event) => updateTun('inet4RouteAddress', event.target.value)}
                  />
                </Field>
                <Field label="IPv6 路由地址 (inet6-route-address)" hint="每行一个 CIDR">
                  <textarea
                    className="textarea textarea-sm"
                    rows={2}
                    value={tun.inet6RouteAddress}
                    onChange={(event) => updateTun('inet6RouteAddress', event.target.value)}
                  />
                </Field>
                <Field label="IPv4 排除路由地址 (inet4-route-exclude-address)" hint="每行一个 CIDR">
                  <textarea
                    className="textarea textarea-sm"
                    rows={2}
                    value={tun.inet4RouteExcludeAddress}
                    onChange={(event) => updateTun('inet4RouteExcludeAddress', event.target.value)}
                  />
                </Field>
                <Field label="IPv6 排除路由地址 (inet6-route-exclude-address)" hint="每行一个 CIDR">
                  <textarea
                    className="textarea textarea-sm"
                    rows={2}
                    value={tun.inet6RouteExcludeAddress}
                    onChange={(event) => updateTun('inet6RouteExcludeAddress', event.target.value)}
                  />
                </Field>
                <Field label="TUN IPv6 地址 (inet6-address)" hint="每行一个 CIDR，例如 fdfe:dcba:9876::1/126">
                  <textarea
                    className="textarea textarea-sm"
                    rows={2}
                    value={tun.inet6Address}
                    onChange={(event) => updateTun('inet6Address', event.target.value)}
                  />
                </Field>
                <Field label="回环地址 (loopback-address)" hint="每行一个 IP">
                  <textarea
                    className="textarea textarea-sm"
                    rows={2}
                    value={tun.loopbackAddress}
                    onChange={(event) => updateTun('loopbackAddress', event.target.value)}
                  />
                </Field>
                <Field label="包含接口 (include-interface)" hint="每行一个接口名，默认不限制">
                  <textarea
                    className="textarea textarea-sm"
                    rows={2}
                    value={tun.includeInterface}
                    onChange={(event) => updateTun('includeInterface', event.target.value)}
                  />
                </Field>
                <Field label="排除接口 (exclude-interface)" hint="每行一个接口名">
                  <textarea
                    className="textarea textarea-sm"
                    rows={2}
                    value={tun.excludeInterface}
                    onChange={(event) => updateTun('excludeInterface', event.target.value)}
                  />
                </Field>
                <Field label="包含 UID (include-uid)" hint="每行一个数字，仅 Linux">
                  <textarea
                    className="textarea textarea-sm"
                    rows={2}
                    value={tun.includeUid}
                    onChange={(event) => updateTun('includeUid', event.target.value)}
                  />
                </Field>
                <Field label="排除 UID (exclude-uid)" hint="每行一个数字，仅 Linux">
                  <textarea
                    className="textarea textarea-sm"
                    rows={2}
                    value={tun.excludeUid}
                    onChange={(event) => updateTun('excludeUid', event.target.value)}
                  />
                </Field>
                <Field label="包含 UID 范围 (include-uid-range)" hint="每行一个，例如 1000:9999，仅 Linux">
                  <textarea
                    className="textarea textarea-sm"
                    rows={2}
                    value={tun.includeUidRange}
                    onChange={(event) => updateTun('includeUidRange', event.target.value)}
                  />
                </Field>
                <Field label="排除 UID 范围 (exclude-uid-range)" hint="每行一个，例如 1000:9999">
                  <textarea
                    className="textarea textarea-sm"
                    rows={2}
                    value={tun.excludeUidRange}
                    onChange={(event) => updateTun('excludeUidRange', event.target.value)}
                  />
                </Field>
                <Field label="排除源端口 (exclude-src-port)" hint="每行一个端口号，0-65535">
                  <textarea
                    className="textarea textarea-sm"
                    rows={2}
                    value={tun.excludeSrcPort}
                    onChange={(event) => updateTun('excludeSrcPort', event.target.value)}
                  />
                </Field>
                <Field label="排除源端口范围 (exclude-src-port-range)" hint="每行一个范围，例如 1000:2000">
                  <textarea
                    className="textarea textarea-sm"
                    rows={2}
                    value={tun.excludeSrcPortRange}
                    onChange={(event) => updateTun('excludeSrcPortRange', event.target.value)}
                  />
                </Field>
                <Field label="排除目标端口 (exclude-dst-port)" hint="每行一个端口号，0-65535">
                  <textarea
                    className="textarea textarea-sm"
                    rows={2}
                    value={tun.excludeDstPort}
                    onChange={(event) => updateTun('excludeDstPort', event.target.value)}
                  />
                </Field>
                <Field label="排除目标端口范围 (exclude-dst-port-range)" hint="每行一个范围，例如 1000:2000">
                  <textarea
                    className="textarea textarea-sm"
                    rows={2}
                    value={tun.excludeDstPortRange}
                    onChange={(event) => updateTun('excludeDstPortRange', event.target.value)}
                  />
                </Field>
                <Field label="包含应用包名 (include-package)" hint="Android 专用，每行一个包名">
                  <textarea
                    className="textarea textarea-sm"
                    rows={2}
                    value={tun.includePackage}
                    onChange={(event) => updateTun('includePackage', event.target.value)}
                  />
                </Field>
                <Field label="排除应用包名 (exclude-package)" hint="Android 专用，每行一个包名">
                  <textarea
                    className="textarea textarea-sm"
                    rows={2}
                    value={tun.excludePackage}
                    onChange={(event) => updateTun('excludePackage', event.target.value)}
                  />
                </Field>
                <Field label="包含 Android 用户 (include-android-user)" hint="每行一个数字，Android 专用">
                  <textarea
                    className="textarea textarea-sm"
                    rows={2}
                    value={tun.includeAndroidUser}
                    onChange={(event) => updateTun('includeAndroidUser', event.target.value)}
                  />
                </Field>
                <Field label="包含 MAC 地址 (include-mac-address)" hint="每行一个 MAC">
                  <textarea
                    className="textarea textarea-sm"
                    rows={2}
                    value={tun.includeMacAddress}
                    onChange={(event) => updateTun('includeMacAddress', event.target.value)}
                  />
                </Field>
                <Field label="排除 MAC 地址 (exclude-mac-address)" hint="每行一个 MAC">
                  <textarea
                    className="textarea textarea-sm"
                    rows={2}
                    value={tun.excludeMacAddress}
                    onChange={(event) => updateTun('excludeMacAddress', event.target.value)}
                  />
                </Field>
                <Field label="iproute2 表索引 (iproute2-table-index)" hint="0 使用默认值">
                  <input
                    className="input"
                    inputMode="numeric"
                    value={tun.iproute2TableIndex}
                    onChange={(event) => updateTun('iproute2TableIndex', event.target.value)}
                  />
                </Field>
                <Field label="iproute2 规则索引 (iproute2-rule-index)" hint="0 使用默认值">
                  <input
                    className="input"
                    inputMode="numeric"
                    value={tun.iproute2RuleIndex}
                    onChange={(event) => updateTun('iproute2RuleIndex', event.target.value)}
                  />
                </Field>
                <Field label="自动重定向输入标记 (auto-redirect-input-mark)" hint="0 使用默认值，仅 Linux">
                  <input
                    className="input"
                    inputMode="numeric"
                    value={tun.autoRedirectInputMark}
                    onChange={(event) => updateTun('autoRedirectInputMark', event.target.value)}
                  />
                </Field>
                <Field label="自动重定向输出标记 (auto-redirect-output-mark)" hint="0 使用默认值，仅 Linux">
                  <input
                    className="input"
                    inputMode="numeric"
                    value={tun.autoRedirectOutputMark}
                    onChange={(event) => updateTun('autoRedirectOutputMark', event.target.value)}
                  />
                </Field>
                <Field label="auto-redirect 回退规则索引" hint="0 使用默认值，仅 Linux">
                  <input
                    className="input"
                    inputMode="numeric"
                    value={tun.autoRedirectFallbackRuleIndex}
                    onChange={(event) => updateTun('autoRedirectFallbackRuleIndex', event.target.value)}
                  />
                </Field>
                <Field label="TUN 文件描述符 (file-descriptor)" hint="0 不使用已有 fd">
                  <input
                    className="input"
                    inputMode="numeric"
                    value={tun.fileDescriptor}
                    onChange={(event) => updateTun('fileDescriptor', event.target.value)}
                  />
                </Field>
                <Field label="每通道处理器数 (processors-per-channel)" hint="gVisor 专用，默认 1">
                  <input
                    className="input"
                    inputMode="numeric"
                    value={tun.processorsPerChannel}
                    onChange={(event) => updateTun('processorsPerChannel', event.target.value)}
                  />
                </Field>
                <div className="switch-column">
                  <SwitchRow
                    title="recvmsgx (Darwin)"
                    description="使用 recvmsg_x 批量接收数据，仅 macOS"
                    checked={tun.recvmsgx}
                    onChange={(value) => updateTun('recvmsgx', value)}
                  />
                  <SwitchRow
                    title="sendmsgx (Darwin)"
                    description="使用 sendmsg_x 批量发送数据，部分环境可能卡顿，默认关闭"
                    checked={tun.sendmsgx}
                    onChange={(value) => updateTun('sendmsgx', value)}
                  />
                </div>
              </div>
            )}
          </div>

          <div className="form-actions">
            <button type="submit" className="btn btn-primary" disabled={savingTun}>
              {savingTun ? <Spinner /> : <Save size={15} />}
              保存 TUN 设置
            </button>
            <span className="muted">TUN 变更会重建虚拟网卡与路由</span>
          </div>
        </form>
      </Card>

      <Card
        title={
          <span className="title-with-icon">
            <CloudUpload size={18} /> TUIC 服务端
          </span>
        }
        subtitle="在内核中直接开启 TUIC 代理服务（设置会持久化到本地 service.yaml）"
        actions={
          <div className="card-actions">
            <Badge tone={tuic.enable ? 'success' : 'neutral'}>{tuic.enable ? '已启用' : '未启用'}</Badge>
            <button
              type="button"
              className="btn btn-ghost btn-sm"
              disabled={busy !== null || savingTuic}
              onClick={() => void resetOverrides('tuic', ['tuic-server'], 'TUIC 设置')}
            >
              {busy === 'reset-tuic' ? <Spinner size={14} /> : <RotateCcw size={14} />} 恢复跟随配置源
            </button>
            <button type="button" className="btn btn-ghost btn-sm" onClick={() => setShowTuic((v) => !v)}>
              {showTuic ? <ChevronDown size={15} /> : <ChevronRight size={15} />}
              {showTuic ? '收起' : '展开配置'}
            </button>
          </div>
        }
      >
        {showTuic ? (
          <form className="settings-form" onSubmit={saveTuic}>
            <div className="form-section">
              <SwitchRow
                title="启用 TUIC 服务端"
                description="需要配置证书与私钥（或使用 token/users 认证）"
                checked={tuic.enable}
                onChange={(value) => updateTuic('enable', value)}
              />
              <div className="form-grid">
                <Field label="监听地址 (listen)" hint="例如 0.0.0.0:443">
                  <input className="input" value={tuic.listen} onChange={(event) => updateTuic('listen', event.target.value)} placeholder="0.0.0.0:443" />
                </Field>
                <Field label="拥塞控制">
                  <input
                    className="input"
                    value={tuic.congestionController}
                    onChange={(event) => updateTuic('congestionController', event.target.value)}
                    placeholder="bbr / cubic"
                  />
                </Field>
                <Field label="ALPN" hint="每行一个，默认 h3">
                  <textarea
                    className="textarea textarea-sm"
                    rows={2}
                    value={tuic.alpn}
                    onChange={(event) => updateTuic('alpn', event.target.value)}
                  />
                </Field>
                <Field label="BBR Profile" hint="可选，例如 standard / conservative / aggressive">
                  <input className="input" value={tuic.bbrProfile} onChange={(event) => updateTuic('bbrProfile', event.target.value)} />
                </Field>
                <Field label="最大空闲时间 (ms)">
                  <input className="input" inputMode="numeric" value={tuic.maxIdleTime} onChange={(event) => updateTuic('maxIdleTime', event.target.value)} />
                </Field>
                <Field label="认证超时 (ms)">
                  <input
                    className="input"
                    inputMode="numeric"
                    value={tuic.authenticationTimeout}
                    onChange={(event) => updateTuic('authenticationTimeout', event.target.value)}
                  />
                </Field>
                <Field label="UDP 中继最大包长">
                  <input
                    className="input"
                    inputMode="numeric"
                    value={tuic.maxUdpRelayPacketSize}
                    onChange={(event) => updateTuic('maxUdpRelayPacketSize', event.target.value)}
                  />
                </Field>
                <Field label="CWND">
                  <input className="input" inputMode="numeric" value={tuic.cwnd} onChange={(event) => updateTuic('cwnd', event.target.value)} />
                </Field>
              </div>
              <div className="form-grid">
                <Field label="Token" hint="每行一个 token">
                  <textarea
                    className="textarea textarea-sm"
                    rows={3}
                    value={tuic.token}
                    onChange={(event) => updateTuic('token', event.target.value)}
                  />
                </Field>
                <Field label="Users" hint="每行一个，格式 user:password">
                  <textarea
                    className="textarea textarea-sm"
                    rows={3}
                    value={tuic.users}
                    onChange={(event) => updateTuic('users', event.target.value)}
                    placeholder="user:password"
                  />
                </Field>
              </div>
              <div className="form-grid">
                <Field label="证书 (certificate)" hint="PEM 内容或证书路径">
                  <textarea
                    className="textarea textarea-sm"
                    rows={3}
                    value={tuic.certificate}
                    onChange={(event) => updateTuic('certificate', event.target.value)}
                  />
                </Field>
                <Field label="私钥 (private-key)" hint="PEM 内容或私钥路径">
                  <textarea
                    className="textarea textarea-sm"
                    rows={3}
                    value={tuic.privateKey}
                    onChange={(event) => updateTuic('privateKey', event.target.value)}
                  />
                </Field>
                <Field label="客户端认证类型 (client-auth-type)" hint="例如 none / request / require-any / verify-if-given / require-and-verify">
                  <input
                    className="input"
                    value={tuic.clientAuthType}
                    onChange={(event) => updateTuic('clientAuthType', event.target.value)}
                    placeholder="none"
                  />
                </Field>
                <Field label="客户端 CA 证书 (client-auth-cert)" hint="启用客户端证书校验时使用的 CA PEM 或路径">
                  <textarea
                    className="textarea textarea-sm"
                    rows={2}
                    value={tuic.clientAuthCert}
                    onChange={(event) => updateTuic('clientAuthCert', event.target.value)}
                  />
                </Field>
                <Field label="ECH 密钥 (ech-key)" hint="可选；ECH 密钥 PEM 或路径">
                  <textarea
                    className="textarea textarea-sm"
                    rows={2}
                    value={tuic.echKey}
                    onChange={(event) => updateTuic('echKey', event.target.value)}
                  />
                </Field>
                <Field label="最大数据报帧长 (max-datagram-frame-size)" hint="0 使用默认值">
                  <input
                    className="input"
                    inputMode="numeric"
                    value={tuic.maxDatagramFrameSize}
                    onChange={(event) => updateTuic('maxDatagramFrameSize', event.target.value)}
                  />
                </Field>
                <Field label="复用选项 (mux-option)" hint='JSON 对象，可留空；例如 {"padding":true,"brutal":{"enabled":true,"up":"100 Mbps","down":"100 Mbps"}}'>
                  <textarea
                    className="textarea textarea-sm code-textarea"
                    rows={3}
                    value={tuic.muxOption}
                    onChange={(event) => updateTuic('muxOption', event.target.value)}
                    placeholder={'{\n  "padding": true\n}'}
                    spellCheck={false}
                  />
                </Field>
              </div>
            </div>
            <div className="form-actions">
              <button type="submit" className="btn btn-primary" disabled={savingTuic}>
                {savingTuic ? <Spinner /> : <Save size={15} />}
                保存 TUIC 设置
              </button>
              <span className="muted">修改后会自动重启 TUIC 监听</span>
            </div>
          </form>
        ) : (
          <div className="muted collapse-hint">
            当前监听地址：{tuic.listen || '未设置'} · 展开后可编辑证书、Token、用户、ALPN 与拥塞控制等选项。
          </div>
        )}
      </Card>

      <Card
        title={
          <span className="title-with-icon">
            <HardDrive size={18} /> 持久化存储 (Storage)
          </span>
        }
        subtitle="保存在本机 cache.db 中的自定义 JSON 键值；仅本机使用，不会同步到远程，也不是 Clash 配置入口"
        actions={
          <button
            type="button"
            className="btn btn-ghost btn-sm"
            disabled={busy !== null}
            onClick={() => void refreshStorageEntries(true)}
          >
            {storageListLoading ? <Spinner size={14} /> : <RefreshCw size={14} />}
            刷新列表
          </button>
        }
      >
        <div className="storage-info-box">
          <Info size={16} />
          <div>
            <strong>这是什么？</strong>
            <p>
              用于插件或脚本保存少量自定义 JSON 数据（例如状态、偏好设置）。代理节点选择、Fake-IP、ETag 等内核自动缓存不在这里显示。
              修改 Clash 代理、规则、端口等请使用「配置源」或上方设置。键名 1-64 字节，值必须是合法 JSON，单值不超过 1MB。
            </p>
          </div>
        </div>
        <div className="storage-layout">
          <div className="storage-list-panel">
            <div className="storage-list-head">
              <strong>已有键值</strong>
              <span className="muted">{storageEntries.length} 项</span>
            </div>
            {storageListLoading ? (
              <div className="storage-list-state">
                <Spinner size={15} /> 正在读取存储列表…
              </div>
            ) : storageListError ? (
              <div className="storage-list-state storage-list-error">
                <AlertTriangle size={15} /> {storageListError}
              </div>
            ) : storageEntries.length === 0 ? (
              <div className="storage-list-state">
                <span className="muted">暂无存储内容，可在右侧创建第一个键值。</span>
              </div>
            ) : (
              <div className="storage-entry-list">
                {storageEntries.map((entry) => (
                  <button
                    key={entry.key}
                    type="button"
                    className={classNames('storage-entry', storageKeyTrimmed === entry.key && 'active')}
                    onClick={() => void selectStorageEntry(entry.key)}
                    title={hasRealTime(entry.updatedAt) ? `更新于 ${formatDateTime(entry.updatedAt)}` : entry.key}
                  >
                    <span className="storage-entry-key mono">{entry.key}</span>
                    <span className="storage-entry-meta">
                      {formatBytes(entry.size)} · {hasRealTime(entry.updatedAt) ? formatRelative(entry.updatedAt) : '—'}
                    </span>
                  </button>
                ))}
              </div>
            )}
          </div>

          <div className="storage-editor-panel">
            <div className="storage-toolbar">
              <div className="field storage-key-field">
                <span className="field-label">
                  键名
                  <span className={classNames('storage-key-meter', storageKeyTrimmed && !storageKeyValid && 'over')}>
                    {storageKeyBytes}/64 字节
                  </span>
                </span>
                <input
                  className="input mono"
                  value={storageKey}
                  onChange={(event) => setStorageKey(event.target.value)}
                  placeholder="例如 my-plugin-config"
                />
              </div>
              <div className="storage-actions">
                <button
                  type="button"
                  className="btn btn-secondary btn-sm"
                  disabled={busy !== null || !storageKeyTrimmed}
                  onClick={() => void fetchStorageValue(storageKey)}
                >
                  {busy === 'storage-get' ? <Spinner size={14} /> : <Database size={14} />}
                  读取
                </button>
                {storageKeyExists && (
                  <button
                    type="button"
                    className="btn btn-danger-ghost btn-sm"
                    disabled={busy !== null}
                    onClick={() => setStorageDeleteTarget(storageKeyTrimmed)}
                  >
                    <Trash2 size={14} /> 删除该键
                  </button>
                )}
              </div>
            </div>
            <Field
              label={storageKeyExists ? `编辑已有键值：${storageKeyTrimmed}` : 'JSON 值'}
              hint="支持对象、数组、字符串、数字等；必须是合法 JSON，保存后立即写入本地 cache.db"
            >
              <textarea
                className="textarea code-textarea"
                rows={11}
                value={storageValue}
                onChange={(event) => setStorageValue(event.target.value)}
                placeholder={'{\n  "enabled": true,\n  "note": "示例数据"\n}'}
                spellCheck={false}
              />
            </Field>
            <div className="storage-editor-footer">
              <span
                className={classNames(
                  'storage-validation',
                  storageValue.trim() ? (storageValidation.valid ? 'ok' : 'invalid') : 'muted',
                )}
              >
                {storageValue.trim() ? (
                  storageValidation.valid ? (
                    <>
                      <CheckCircle2 size={14} /> {storageValidation.message}
                    </>
                  ) : (
                    <>
                      <AlertTriangle size={14} /> {storageValidation.message}
                    </>
                  )
                ) : (
                  '输入合法 JSON 后可保存'
                )}
              </span>
              <div className="storage-actions">
                <button
                  type="button"
                  className="btn btn-ghost btn-sm"
                  disabled={busy !== null || !storageValidation.valid}
                  onClick={formatStorageValue}
                >
                  <FileCode2 size={14} /> 格式化
                </button>
                <button
                  type="button"
                  className="btn btn-ghost btn-sm"
                  disabled={busy !== null}
                  onClick={() => {
                    setStorageKey('');
                    setStorageValue('');
                  }}
                >
                  新建 / 清空
                </button>
                <button
                  type="button"
                  className="btn btn-primary btn-sm"
                  disabled={busy !== null || !storageKeyValid || !storageValidation.valid}
                  onClick={() => void saveStorage()}
                >
                  {busy === 'storage-put' ? <Spinner size={14} /> : <Save size={14} />}
                  {storageKeyExists ? '更新键值' : '保存为新键'}
                </button>
              </div>
            </div>
          </div>
        </div>
      </Card>

      <Card
        title={
          <span className="title-with-icon">
            <FileCode2 size={18} /> 配置文件与维护
          </span>
        }
        subtitle="查看当前配置位置、重新加载配置源，以及内核维护操作"
      >
        <div className="config-location-panel">
          <div className="config-location-grid">
            <div className="config-location-item">
              <span>当前配置源</span>
              <strong>{activeSourceLabel}</strong>
              {sourceFallback && (
                <Badge tone="warning">当前回退运行（已启用 {sourceFallback.name}）</Badge>
              )}
              {activeSourceLocation && (
                <span className="mono config-location-target" title={activeSourceLocation}>
                  {activeSourceLocation}
                </span>
              )}
            </div>
            <div className="config-location-item">
              <span>本地 Clash 配置</span>
              <strong className="mono" title={serviceInfo?.['default-local']}>
                {serviceInfo?.['default-local'] || '—'}
              </strong>
            </div>
            <div className="config-location-item">
              <span>服务配置 (service.yaml)</span>
              <strong className="mono" title={serviceInfo?.['service-path']}>
                {serviceInfo?.['service-path'] || '—'}
              </strong>
            </div>
            <div className="config-location-item">
              <span>配置目录</span>
              <strong className="mono" title={serviceInfo?.['home-dir']}>
                {serviceInfo?.['home-dir'] || '—'}
              </strong>
            </div>
          </div>
        </div>

        <div className="maintenance-list">
          <div className="maintenance-row">
            <div>
              <strong>重新加载当前配置源</strong>
              <p className="muted">
                重新读取当前生效的本地或远程配置源，并按本地 service.yaml 中的客户端设置重新应用；不会重启控制面，本地保存的设置仍然优先。
              </p>
            </div>
            <button
              type="button"
              className="btn btn-primary"
              onClick={() => void openReloadConfirm()}
              disabled={busy !== null}
            >
              {busy === 'reload-source' ? <Spinner /> : <RotateCcw size={15} />}
              重新加载配置源
            </button>
          </div>

          <div className="maintenance-row maintenance-row-block">
            <div className="maintenance-row-head">
              <div>
                <strong>从指定 YAML 文件加载（高级）</strong>
                <p className="muted">
                  从配置目录或 SAFE_PATHS 允许的路径读取完整 Clash YAML 并临时应用；不会保存到磁盘，本地 service.yaml 设置仍然优先。
                </p>
              </div>
              <button type="button" className="btn btn-ghost btn-sm" onClick={() => setShowFileReload((v) => !v)}>
                {showFileReload ? <ChevronDown size={15} /> : <ChevronRight size={15} />}
                {showFileReload ? '收起' : '展开'}
              </button>
            </div>
            {showFileReload && (
              <div className="reload-panel">
                <div className="reload-row">
                  <input
                    className="input mono"
                    value={reloadPath}
                    onChange={(event) => setReloadPath(event.target.value)}
                    placeholder={`留空加载默认文件：${serviceInfo?.['default-local'] || 'mihomo_config/clash-config.yaml'}`}
                  />
                </div>
                <div className="reload-options">
                  <label className="check-row">
                    <input type="checkbox" checked={forceReload} onChange={(event) => setForceReload(event.target.checked)} />
                    <span>强制重建监听 (force)</span>
                  </label>
                  <span className="muted">即使监听地址未变化也重新创建端口 / TUN，通常无需勾选。</span>
                </div>
                <div className="form-actions">
                  <button
                    type="button"
                    className="btn btn-secondary"
                    onClick={() => void openApplyConfirm('file')}
                    disabled={busy !== null}
                  >
                    {busy === 'reload' ? <Spinner /> : <FileCode2 size={15} />}
                    从该文件加载
                  </button>
                </div>
              </div>
            )}
          </div>

          <div className="maintenance-row maintenance-row-block">
            <div className="maintenance-row-head">
              <div>
                <strong>粘贴并应用 YAML 配置（临时调试）</strong>
                <p className="muted">
                  仅临时应用到当前运行实例，不写入 clash-config.yaml / service.yaml，也不会切换配置源。应用后代理监听可能重建，但控制面 API 不重启；本地 service.yaml 设置仍覆盖同名字段。
                </p>
              </div>
              <button
                type="button"
                className="btn btn-ghost btn-sm"
                onClick={() => {
                  setShowYaml((v) => !v);
                  setYamlValidation(null);
                }}
              >
                {showYaml ? <ChevronDown size={15} /> : <ChevronRight size={15} />}
                {showYaml ? '收起' : '展开编辑'}
              </button>
            </div>
            {showYaml && (
              <div className="yaml-editor">
                <textarea
                  className="textarea code-textarea"
                  rows={14}
                  value={yaml}
                  onChange={(event) => {
                    setYaml(event.target.value);
                    setYamlValidation(null);
                  }}
                  placeholder={'在此粘贴完整的 Clash YAML 内容，例如：\nmixed-port: 7890\nmode: rule\nrules:\n  - MATCH,DIRECT'}
                  spellCheck={false}
                />
                {yamlValidation && (
                  <div className={classNames('yaml-validation', yamlValidation.ok ? 'ok' : 'invalid')}>
                    {yamlValidation.ok ? <CheckCircle2 size={14} /> : <AlertTriangle size={14} />}
                    {yamlValidation.message}
                  </div>
                )}
                <div className="form-actions">
                  <button
                    type="button"
                    className="btn btn-secondary"
                    onClick={() => void validateYaml()}
                    disabled={busy !== null || yamlValidating || !yaml.trim()}
                  >
                    {yamlValidating ? <Spinner size={15} /> : <CheckCircle2 size={15} />}
                    校验 YAML
                  </button>
                  <button
                    type="button"
                    className="btn btn-primary"
                    onClick={() => void openApplyConfirm('yaml')}
                    disabled={busy !== null || !yaml.trim() || yamlValidation?.ok === false}
                  >
                    {busy === 'yaml' ? <Spinner /> : <Save size={15} />}
                    预览差异并应用 YAML
                  </button>
                  <button
                    type="button"
                    className="btn btn-ghost"
                    onClick={() => {
                      setYaml('');
                      setYamlValidation(null);
                    }}
                    disabled={busy !== null}
                  >
                    清空内容
                  </button>
                </div>
              </div>
            )}
          </div>

          <div className="maintenance-row">
            <div>
              <strong>更新 Geo 数据库</strong>
              <p className="muted">
                按 geox-url 配置从网络下载 GeoIP / GeoSite / ASN 数据到配置目录；更新后建议重新加载配置使规则重新生效。
              </p>
            </div>
            <button
              type="button"
              className="btn btn-secondary"
              disabled={busy !== null}
              onClick={() => void doJob('geo', 'Geo 数据库更新成功', () => api.post('/configs/geo'))}
            >
              {busy === 'geo' ? <Spinner /> : <Globe2 size={15} />}
              更新 Geo
            </button>
          </div>

          <div className="maintenance-row">
            <div>
              <strong>重启内核进程</strong>
              <p className="muted">
                重新启动 mihomo 进程；会重新读取本地 service.yaml 和当前配置源，本地设置与代理开关状态保持，当前连接会短暂中断。
              </p>
            </div>
            <button
              type="button"
              className="btn btn-danger-ghost"
              disabled={busy !== null}
              onClick={() => setConfirmRestart(true)}
            >
              {busy === 'restart' ? <Spinner /> : <Power size={15} />}
              重启内核
            </button>
          </div>

          {config['log-level'] === 'debug' && (
            <div className="maintenance-row maintenance-row-block">
              <div className="maintenance-row-head">
                <div>
                  <strong>
                    <span className="title-with-icon">
                      <Bug size={15} /> 调试接口
                    </span>
                  </strong>
                  <p className="muted">当前日志级别为 debug，内核已挂载 /debug 接口（pprof 性能分析与 GC 触发）。</p>
                </div>
                <button
                  type="button"
                  className="btn btn-secondary"
                  disabled={busy !== null}
                  onClick={() => void doJob('gc', '已触发 GC', () => api.put('/debug/gc'))}
                >
                  {busy === 'gc' ? <Spinner /> : <RefreshCw size={15} />}
                  触发 GC
                </button>
              </div>
              <div className="debug-links">
                <button type="button" className="chip-btn" onClick={() => void openDebugEndpoint('/debug/pprof/')}>
                  pprof 首页
                </button>
                <button type="button" className="chip-btn" onClick={() => void openDebugEndpoint('/debug/pprof/goroutine?debug=2')}>
                  Goroutine 堆栈
                </button>
                <button type="button" className="chip-btn" onClick={() => void openDebugEndpoint('/debug/pprof/heap')}>
                  Heap Profile
                </button>
                <button type="button" className="chip-btn" onClick={() => void openDebugEndpoint('/debug/pprof/allocs')}>
                  Allocs Profile
                </button>
              </div>
            </div>
          )}
        </div>
      </Card>

      <Modal
        open={confirmRestart}
        title="重启内核"
        onClose={() => setConfirmRestart(false)}
        footer={
          <>
            <button type="button" className="btn btn-ghost" onClick={() => setConfirmRestart(false)}>
              取消
            </button>
            <button type="button" className="btn btn-danger" onClick={() => void restartCore()}>
              确认重启
            </button>
          </>
        }
      >
        <p className="modal-text">确定要重启 mihomo 内核吗？所有活动连接都会断开，页面可能需要重新加载。</p>
      </Modal>

      <Modal
        open={reloadConfirmOpen}
        title="重新加载当前配置源"
        onClose={() => {
          if (busy !== 'reload-source') setReloadConfirmOpen(false);
        }}
        width={820}
        footer={
          <>
            <button
              type="button"
              className="btn btn-ghost"
              disabled={busy === 'reload-source'}
              onClick={() => setReloadConfirmOpen(false)}
            >
              取消
            </button>
            <button
              type="button"
              className="btn btn-primary"
              disabled={busy !== null}
              onClick={() => void confirmReloadCurrentSource()}
            >
              {busy === 'reload-source' ? <Spinner size={14} /> : <RotateCcw size={14} />}
              确认重新加载
            </button>
          </>
        }
      >
        <div className="settings-form">
          <div className="hint-line">
            <AlertTriangle size={14} />
            <span>
              重新读取当前生效配置源（远程会重新拉取，本地会重新读取文件），并按本地 service.yaml 中的覆盖配置重新应用。应用失败会保留当前运行配置并显示错误原因；重新加载前会自动保存配置备份。
            </span>
          </div>
          {reloadDiffLoading ? (
            <div className="center-loading">
              <Spinner size={20} /> 正在计算与当前运行配置的差异…
            </div>
          ) : reloadDiffError ? (
            <div className="form-info">
              <AlertTriangle size={14} /> 无法计算差异：{reloadDiffError}（仍可确认重新加载）
            </div>
          ) : reloadDiff ? (
            <ConfigDiffView diff={reloadDiff} />
          ) : (
            <div className="muted">当前为 CLI 显式配置模式，无配置源差异信息，仍可确认重新加载。</div>
          )}
          {reloadError && (
            <div className="form-error">
              <AlertTriangle size={14} /> 重新加载失败（当前配置保持不变）：{reloadError}
            </div>
          )}
        </div>
      </Modal>

      <Modal
        open={pendingApply !== null}
        title={pendingApply?.kind === 'file' ? '从文件加载配置' : '应用临时 YAML 配置'}
        onClose={() => {
          if (busy !== 'yaml' && busy !== 'reload') setPendingApply(null);
        }}
        width={820}
        footer={
          <>
            <button
              type="button"
              className="btn btn-ghost"
              disabled={busy === 'yaml' || busy === 'reload'}
              onClick={() => setPendingApply(null)}
            >
              取消
            </button>
            <button
              type="button"
              className="btn btn-primary"
              disabled={busy !== null}
              onClick={() => void confirmPendingApply()}
            >
              {busy === 'yaml' || busy === 'reload' ? <Spinner size={14} /> : <Save size={14} />}
              {pendingApply?.kind === 'file' ? '确认加载并应用' : '确认临时应用'}
            </button>
          </>
        }
      >
        <div className="settings-form">
          <div className="hint-line">
            <AlertTriangle size={14} />
            <span>
              {pendingApply?.kind === 'file'
                ? `将读取文件 ${reloadPath.trim() || serviceInfo?.['default-local'] || ''} 并临时应用；不会保存到磁盘，本地 service.yaml 设置仍优先。`
                : '将把上方 YAML 临时应用到运行实例；不会保存到磁盘，本地 service.yaml 设置仍优先。'}
            </span>
          </div>
          {applyDiffLoading ? (
            <div className="center-loading">
              <Spinner size={20} /> 正在计算与当前运行配置的差异…
            </div>
          ) : applyDiffError ? (
            <div className="form-info">
              <AlertTriangle size={14} /> 无法计算差异：{applyDiffError}（仍可确认应用）
            </div>
          ) : applyDiff ? (
            <ConfigDiffView diff={applyDiff} />
          ) : (
            <div className="muted">暂无差异信息，可直接确认应用。</div>
          )}
          {applyError && (
            <div className="form-error">
              <AlertTriangle size={14} /> 应用失败（当前配置保持不变）：{applyError}
            </div>
          )}
        </div>
      </Modal>

      <Modal
        open={confirmRestore}
        title="一键还原配置"
        onClose={() => setConfirmRestore(false)}
        footer={
          <>
            <button type="button" className="btn btn-ghost" onClick={() => setConfirmRestore(false)}>
              取消
            </button>
            <button type="button" className="btn btn-primary" onClick={() => void restoreConfig()}>
              确认还原
            </button>
          </>
        }
      >
        <p className="modal-text">
          将重新加载当前生效配置源（本地配置文件或远程订阅）并按本地 service.yaml 中的客户端配置重新应用。已保存的本地设置（端口、模式、TUN、TUIC、嗅探等）仍然优先于配置源中的同名字段；若当前代理处于暂停状态，还原后仍保持暂停。
        </p>
      </Modal>

      <Modal
        open={storageDeleteTarget !== null}
        title="删除存储键值"
        onClose={() => setStorageDeleteTarget(null)}
        footer={
          <>
            <button type="button" className="btn btn-ghost" onClick={() => setStorageDeleteTarget(null)}>
              取消
            </button>
            <button type="button" className="btn btn-danger" onClick={() => void deleteStorage()}>
              确认删除
            </button>
          </>
        }
      >
        <p className="modal-text">
          确定删除键 <strong className="mono">{storageDeleteTarget}</strong> 的数据吗？此操作只删除该自定义存储键，不影响 Clash 配置，且无法恢复。
        </p>
      </Modal>
    </div>
  );
}
