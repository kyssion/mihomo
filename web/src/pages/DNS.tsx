import { useEffect, useState, type FormEvent } from 'react';
import {
  ChevronDown,
  ChevronRight,
  Database,
  Eraser,
  Globe2,
  History,
  RefreshCw,
  RotateCcw,
  Save,
  Search,
  Settings2,
  Star,
  StarOff,
  Trash2,
} from 'lucide-react';
import { api } from '../lib/api';
import { useLocalStorage, usePoll } from '../lib/hooks';
import {
  DNS_STATUS_NAMES,
  RR_TYPE_NAMES,
  classNames,
  formatDateTime,
  formatRelative,
  parseIntegerField,
  splitLines,
} from '../lib/format';
import { useApp } from '../context/AppContext';
import { Badge, Card, EmptyState, Field, Spinner, SwitchRow } from '../components/ui';
import type { DNSRecord, DNSResponse, DNSStatus, DnsConfig, FakeIPResponse, ServiceResponse } from '../types';

interface DnsHistoryItem {
  name: string;
  type: string;
  at: string;
  status: number;
  answerCount: number;
  summary?: string;
}

interface DnsFavorite {
  id: string;
  name: string;
  type: string;
  at: string;
  response: DNSResponse;
}

function favoriteKey(name: string, type: string): string {
  return `${name.trim().toLowerCase()}|${type.toUpperCase()}`;
}

function fakeIPCommandHint(listen: string): string {
  const trimmed = listen.trim();
  if (!trimmed) return '';
  const port = trimmed.includes(':') ? trimmed.split(':').pop() : trimmed;
  if (!port) return '';
  return `若监听失败，可检查端口占用：lsof -i :${port} / ss -ltnp | grep ${port}（Windows：netstat -ano | findstr :${port}）`;
}

const QUERY_TYPES = ['A', 'AAAA', 'CNAME', 'MX', 'TXT', 'NS', 'SOA', 'PTR', 'SRV', 'HTTPS', 'SVCB', 'CAA', 'ANY'];

interface DnsForm {
  enable: boolean;
  enhancedMode: string;
  fakeIpRange: string;
  fakeIpRange6: string;
  fakeIpFilter: string;
  fakeIpFilterMode: string;
  fakeIpTtl: string;
  fakeIpDisableMapping: boolean;
  nameserver: string;
  fallback: string;
  defaultNameserver: string;
  proxyServerNameserver: string;
  proxyServerPolicy: string;
  directNameserver: string;
  ipv6Timeout: string;
  listen: string;
  listenRoutingMark: string;
  cacheAlgorithm: string;
  cacheMaxSize: string;
  preferH3: boolean;
  ipv6: boolean;
  useHosts: boolean;
  useSystemHosts: boolean;
  respectRules: boolean;
  fallbackLazyQuery: boolean;
  directFollowPolicy: boolean;
  nameserverPolicy: string;
  fallbackFilterGeoip: boolean;
  fallbackFilterGeoipCode: string;
  fallbackFilterIpcidr: string;
  fallbackFilterDomain: string;
  fallbackFilterGeosite: string;
}

const DEFAULT_DNS: DnsConfig = {
  enable: false,
  'prefer-h3': false,
  ipv6: false,
  'ipv6-timeout': 100,
  'use-hosts': true,
  'use-system-hosts': true,
  'respect-rules': false,
  nameserver: ['https://doh.pub/dns-query', 'tls://223.5.5.5:853'],
  fallback: [],
  'fallback-filter': {
    geoip: true,
    'geoip-code': 'CN',
    ipcidr: [],
    domain: [],
    geosite: [],
  },
  'fallback-lazy-query': false,
  listen: '',
  'listen-routing-mark': 0,
  'enhanced-mode': 'redir-host',
  'fake-ip-range': '198.18.0.1/16',
  'fake-ip-range6': '',
  'fake-ip-filter': ['dns.msftncsi.com', 'www.msftncsi.com', 'www.msftconnecttest.com'],
  'fake-ip-filter-mode': 'blacklist',
  'fake-ip-disable-mapping': false,
  'fake-ip-ttl': 1,
  'default-nameserver': ['114.114.114.114', '223.5.5.5', '8.8.8.8', '1.0.0.1'],
  'cache-algorithm': '',
  'cache-max-size': 0,
  'nameserver-policy': null,
  'proxy-server-nameserver': [],
  'direct-nameserver': [],
  'direct-nameserver-follow-policy': false,
};

function joinLines(values: string[] | null | undefined): string {
  return (values ?? []).join('\n');
}

function policyToText(policy: Record<string, unknown> | null | undefined): string {
  return policy && typeof policy === 'object' && Object.keys(policy).length > 0 ? JSON.stringify(policy, null, 2) : '';
}

function dnsFormFrom(base: DnsConfig): DnsForm {
  return {
    enable: !!base.enable,
    enhancedMode: base['enhanced-mode'] || 'redir-host',
    fakeIpRange: base['fake-ip-range'] ?? '',
    fakeIpRange6: base['fake-ip-range6'] ?? '',
    fakeIpFilter: joinLines(base['fake-ip-filter']),
    fakeIpFilterMode: base['fake-ip-filter-mode'] || 'blacklist',
    fakeIpTtl: String(base['fake-ip-ttl'] ?? 1),
    fakeIpDisableMapping: !!base['fake-ip-disable-mapping'],
    nameserver: joinLines(base.nameserver),
    fallback: joinLines(base.fallback),
    defaultNameserver: joinLines(base['default-nameserver']),
    proxyServerNameserver: joinLines(base['proxy-server-nameserver']),
    proxyServerPolicy: policyToText(base['proxy-server-nameserver-policy']),
    directNameserver: joinLines(base['direct-nameserver']),
    ipv6Timeout: String(base['ipv6-timeout'] ?? 100),
    listen: base.listen ?? '',
    listenRoutingMark: String(base['listen-routing-mark'] ?? 0),
    cacheAlgorithm: base['cache-algorithm'] ?? '',
    cacheMaxSize: String(base['cache-max-size'] ?? 0),
    preferH3: !!base['prefer-h3'],
    ipv6: !!base.ipv6,
    useHosts: base['use-hosts'] !== false,
    useSystemHosts: base['use-system-hosts'] !== false,
    respectRules: !!base['respect-rules'],
    fallbackLazyQuery: !!base['fallback-lazy-query'],
    directFollowPolicy: !!base['direct-nameserver-follow-policy'],
    nameserverPolicy: policyToText(base['nameserver-policy']),
    fallbackFilterGeoip: base['fallback-filter']?.geoip !== false,
    fallbackFilterGeoipCode: base['fallback-filter']?.['geoip-code'] ?? 'CN',
    fallbackFilterIpcidr: joinLines(base['fallback-filter']?.ipcidr),
    fallbackFilterDomain: joinLines(base['fallback-filter']?.domain),
    fallbackFilterGeosite: joinLines(base['fallback-filter']?.geosite),
  };
}

function recordTypeName(type: number): string {
  return RR_TYPE_NAMES[type] ?? String(type);
}

function RecordTable({ title, records }: { title: string; records?: DNSRecord[] }) {
  if (!records?.length) return null;
  return (
    <div className="dns-section">
      <h4>{title}</h4>
      <div className="table-scroll">
        <table className="data-table dns-table">
          <thead>
            <tr>
              <th>名称</th>
              <th>类型</th>
              <th>TTL</th>
              <th>数据</th>
            </tr>
          </thead>
          <tbody>
            {records.map((record, index) => (
              <tr key={`${record.name}-${index}`}>
                <td className="mono">{record.name}</td>
                <td>
                  <Badge tone="accent">{recordTypeName(record.type)}</Badge>
                </td>
                <td className="mono">{record.TTL}s</td>
                <td className="mono cell-wrap">{record.data}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}

export function DNSPage() {
  const { toast, refreshConfig } = useApp();
  const [name, setName] = useState('www.google.com');
  const [type, setType] = useState('A');
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const [result, setResult] = useState<DNSResponse | null>(null);
  const [busy, setBusy] = useState<string | null>(null);

  const [serviceInfo, setServiceInfo] = useState<ServiceResponse | null>(null);
  const [serviceError, setServiceError] = useState('');
  const [dnsBase, setDnsBase] = useState<DnsConfig>(DEFAULT_DNS);
  const [dnsForm, setDnsForm] = useState<DnsForm>(() => dnsFormFrom(DEFAULT_DNS));
  const [showDnsConfig, setShowDnsConfig] = useState(false);
  const [showDnsAdvanced, setShowDnsAdvanced] = useState(false);
  const [applyAfterSave, setApplyAfterSave] = useState(true);
  const [dnsPolicyError, setDnsPolicyError] = useState('');
  const [dnsProxyPolicyError, setDnsProxyPolicyError] = useState('');
  const [fakeLimit, setFakeLimit] = useState(200);
  const [history, setHistory] = useLocalStorage<DnsHistoryItem[]>('mihomo.dns.history', []);
  const [favorites, setFavorites] = useLocalStorage<DnsFavorite[]>('mihomo.dns.favorites', []);
  const [fakeQuery, setFakeQuery] = useState('');
  const [fakeData, setFakeData] = useState<FakeIPResponse | null>(null);
  const [fakeLoading, setFakeLoading] = useState(false);
  const [fakeError, setFakeError] = useState('');

  const statusPoll = usePoll<DNSStatus>(() => api.get<DNSStatus>('/dns/status'), 10000);
  const dnsStatus = statusPoll.data;

  const syncDnsForm = (data: ServiceResponse) => {
    const serviceDns = data.service?.dns ?? null;
    const effectiveDns = data.effective?.dns ?? null;
    const base: DnsConfig = serviceDns ?? effectiveDns ?? DEFAULT_DNS;
    setDnsBase(base);
    setDnsForm(dnsFormFrom(base));
    setDnsPolicyError('');
    setDnsProxyPolicyError('');
  };

  const loadService = async (syncForm = false) => {
    try {
      const data = await api.get<ServiceResponse>('/service');
      setServiceInfo(data);
      setServiceError('');
      if (syncForm) syncDnsForm(data);
    } catch (err) {
      setServiceError((err as Error).message || '加载 DNS 服务配置失败');
    }
  };

  const loadFakeIP = async (queryValue = fakeQuery, limit = fakeLimit) => {
    setFakeLoading(true);
    setFakeError('');
    try {
      const data = await api.get<FakeIPResponse>(
        `/dns/fakeip?query=${encodeURIComponent(queryValue.trim())}&limit=${limit}`,
      );
      setFakeData(data);
    } catch (err) {
      setFakeError((err as Error).message || '加载 Fake-IP 映射失败');
    } finally {
      setFakeLoading(false);
    }
  };

  const loadMoreFakeIP = () => {
    const nextLimit = Math.min(1000, fakeLimit + 200);
    setFakeLimit(nextLimit);
    void loadFakeIP(fakeQuery, nextLimit);
  };

  useEffect(() => {
    void loadService(true);
    void loadFakeIP('');
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const isOverride = serviceInfo?.service?.dns != null;
  const effectiveDns = dnsBase;
  const answeredName = result?.Question?.[0]?.Name ?? name;
  const answeredType = result?.Question?.[0] ? recordTypeName(result.Question[0].Qtype) : type;
  const currentFavorite = result
    ? favorites.find((item) => favoriteKey(item.name, item.type) === favoriteKey(answeredName, answeredType))
    : undefined;

  const updateDns = <K extends keyof DnsForm>(key: K, value: DnsForm[K]) => {
    setDnsForm((prev) => ({ ...prev, [key]: value }));
  };

  const openDnsConfig = () => {
    setShowDnsConfig((value) => !value);
  };

  const saveDnsConfig = async (event: FormEvent) => {
    event.preventDefault();
    if (!dnsForm) return;
    if (!serviceInfo) {
      toast('DNS 配置尚未加载完成，请稍后重试', 'error');
      return;
    }
    const parsePolicyObject = (
      label: string,
      raw: string,
      onError: (message: string) => void,
    ): Record<string, unknown> | null | undefined => {
      const trimmed = raw.trim();
      if (!trimmed) return null;
      try {
        const parsed = JSON.parse(trimmed);
        if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
          throw new Error('必须是 JSON 对象');
        }
        return parsed as Record<string, unknown>;
      } catch (err) {
        const message = `${label} 不是合法 JSON 对象：${(err as Error).message}`;
        onError(message);
        toast(message, 'error');
        return undefined;
      }
    };
    const policy = parsePolicyObject('nameserver-policy', dnsForm.nameserverPolicy, setDnsPolicyError);
    if (policy === undefined) return;
    setDnsPolicyError('');
    const proxyPolicy = parsePolicyObject(
      'proxy-server-nameserver-policy',
      dnsForm.proxyServerPolicy,
      setDnsProxyPolicyError,
    );
    if (proxyPolicy === undefined) return;
    setDnsProxyPolicyError('');

    let fakeIpTtl: number;
    let listenRoutingMark: number;
    let cacheMaxSize: number;
    let ipv6Timeout: number;
    try {
      fakeIpTtl = parseIntegerField('Fake-IP TTL', dnsForm.fakeIpTtl, 0, 2147483647);
      listenRoutingMark = parseIntegerField('DNS 监听路由标记', dnsForm.listenRoutingMark, 0, 4294967295);
      cacheMaxSize = parseIntegerField('缓存最大条数', dnsForm.cacheMaxSize, 0, 2147483647);
      ipv6Timeout = parseIntegerField('IPv6 超时（毫秒）', dnsForm.ipv6Timeout, 0, 4294967295);
    } catch (err) {
      toast((err as Error).message, 'error');
      return;
    }

    const baseFilter = dnsBase['fallback-filter'] ?? DEFAULT_DNS['fallback-filter'];
    const payload: DnsConfig = {
      ...dnsBase,
      enable: dnsForm.enable,
      'enhanced-mode': dnsForm.enhancedMode,
      'fake-ip-range': dnsForm.fakeIpRange.trim(),
      'fake-ip-range6': dnsForm.fakeIpRange6.trim(),
      'fake-ip-filter': splitLines(dnsForm.fakeIpFilter),
      'fake-ip-filter-mode': dnsForm.fakeIpFilterMode,
      'fake-ip-disable-mapping': dnsForm.fakeIpDisableMapping,
      'fake-ip-ttl': fakeIpTtl,
      nameserver: splitLines(dnsForm.nameserver),
      fallback: splitLines(dnsForm.fallback),
      'default-nameserver': splitLines(dnsForm.defaultNameserver),
      'proxy-server-nameserver': splitLines(dnsForm.proxyServerNameserver),
      'proxy-server-nameserver-policy': proxyPolicy,
      'direct-nameserver': splitLines(dnsForm.directNameserver),
      'direct-nameserver-follow-policy': dnsForm.directFollowPolicy,
      'nameserver-policy': policy,
      listen: dnsForm.listen.trim(),
      'listen-routing-mark': listenRoutingMark,
      'cache-algorithm': dnsForm.cacheAlgorithm.trim(),
      'cache-max-size': cacheMaxSize,
      'prefer-h3': dnsForm.preferH3,
      ipv6: dnsForm.ipv6,
      'ipv6-timeout': ipv6Timeout,
      'use-hosts': dnsForm.useHosts,
      'use-system-hosts': dnsForm.useSystemHosts,
      'respect-rules': dnsForm.respectRules,
      'fallback-lazy-query': dnsForm.fallbackLazyQuery,
      'fallback-filter': {
        ...baseFilter,
        geoip: dnsForm.fallbackFilterGeoip,
        'geoip-code': dnsForm.fallbackFilterGeoipCode.trim() || 'CN',
        ipcidr: splitLines(dnsForm.fallbackFilterIpcidr),
        domain: splitLines(dnsForm.fallbackFilterDomain),
        geosite: splitLines(dnsForm.fallbackFilterGeosite),
      },
    };
    setBusy('save-dns');
    try {
      await api.patch('/service', { dns: payload, apply: applyAfterSave });
      toast(applyAfterSave ? 'DNS 配置已保存并应用' : 'DNS 配置已保存（尚未应用到运行配置）', 'success');
      await loadService(true);
      statusPoll.refresh();
      void loadFakeIP();
      if (applyAfterSave) await refreshConfig();
    } catch (err) {
      toast((err as Error).message || '保存 DNS 配置失败', 'error');
    } finally {
      setBusy(null);
    }
  };

  const resetDnsOverride = async () => {
    if (!serviceInfo) {
      toast('DNS 配置尚未加载完成，请稍后重试', 'error');
      return;
    }
    setBusy('reset-dns');
    try {
      await api.patch('/service', { reset: ['dns'], apply: true });
      toast('DNS 配置已恢复为跟随当前配置源', 'success');
      await loadService(true);
      statusPoll.refresh();
      void loadFakeIP();
      await refreshConfig();
    } catch (err) {
      toast((err as Error).message || '恢复跟随配置源失败', 'error');
    } finally {
      setBusy(null);
    }
  };

  const runQuery = async (targetName: string, targetType: string) => {
    const target = targetName.trim();
    if (!target) {
      setError('请输入要查询的域名');
      return;
    }
    setLoading(true);
    setError('');
    try {
      const data = await api.get<DNSResponse>(
        `/dns/query?name=${encodeURIComponent(target)}&type=${encodeURIComponent(targetType)}`,
      );
      setResult(data);
      const answerCount =
        (data.Answer?.length ?? 0) + (data.Authority?.length ?? 0) + (data.Additional?.length ?? 0);
      const historyItem: DnsHistoryItem = {
        name: target,
        type: targetType,
        at: new Date().toISOString(),
        status: data.Status,
        answerCount,
        summary: data.Answer?.[0]?.data,
      };
      const nextHistory = [
        historyItem,
        ...history.filter((item) => favoriteKey(item.name, item.type) !== favoriteKey(target, targetType)),
      ].slice(0, 20);
      setHistory(nextHistory);
    } catch (err) {
      setResult(null);
      setError((err as Error).message || '查询失败');
    } finally {
      setLoading(false);
    }
  };

  const query = async (event?: FormEvent) => {
    event?.preventDefault();
    await runQuery(name, type);
  };

  const replayQuery = (targetName: string, targetType: string) => {
    setName(targetName);
    setType(targetType);
    void runQuery(targetName, targetType);
  };

  const toggleFavorite = () => {
    if (!result) return;
    const key = favoriteKey(answeredName, answeredType);
    const existing = favorites.find((item) => favoriteKey(item.name, item.type) === key);
    if (existing) {
      setFavorites(favorites.filter((item) => item.id !== existing.id));
      toast('已取消收藏该查询结果', 'info');
      return;
    }
    const favorite: DnsFavorite = {
      id: `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
      name: answeredName,
      type: answeredType,
      at: new Date().toISOString(),
      response: result,
    };
    setFavorites([favorite, ...favorites].slice(0, 30));
    toast('已收藏查询结果', 'success');
  };

  const loadFavorite = (favorite: DnsFavorite) => {
    setName(favorite.name);
    setType(favorite.type);
    setResult(favorite.response);
    setError('');
    toast(`已载入收藏结果：${favorite.name} (${favorite.type})`, 'info');
    window.requestAnimationFrame(() => {
      document.getElementById('dns-result')?.scrollIntoView({ behavior: 'smooth', block: 'start' });
    });
  };

  const flush = async (label: string, path: string, key: string) => {
    setBusy(key);
    try {
      await api.post(path);
      toast(label + '成功', 'success');
      if (key === 'fakeip') void loadFakeIP();
      if (key === 'dns') statusPoll.refresh();
    } catch (err) {
      toast((err as Error).message || label + '失败', 'error');
    } finally {
      setBusy(null);
    }
  };

  const statusName = result ? DNS_STATUS_NAMES[result.Status] ?? String(result.Status) : '';
  const statusOk = result ? result.Status === 0 : false;
  const hasAnswers = !!(result?.Answer?.length || result?.Authority?.length || result?.Additional?.length);
  const currentListen = dnsStatus?.listen ?? effectiveDns.listen ?? '';
  const listenHint = fakeIPCommandHint(currentListen);

  return (
    <div className="page-stack">
      <Card
        title={
          <span className="title-with-icon">
            <Settings2 size={18} /> DNS 配置
          </span>
        }
        subtitle="编辑本地 DNS 覆盖配置（写入 service.yaml，优先于当前配置源并永久生效）"
        actions={
          <div className="card-actions">
            <Badge tone={isOverride ? 'accent' : 'info'}>{isOverride ? '本地覆盖' : '跟随配置源'}</Badge>
            {isOverride && (
              <button
                type="button"
                className="btn btn-ghost btn-sm"
                disabled={busy !== null}
                onClick={() => void resetDnsOverride()}
              >
                {busy === 'reset-dns' ? <Spinner size={14} /> : <RotateCcw size={14} />}
                跟随配置源
              </button>
            )}
            <button type="button" className="btn btn-secondary btn-sm" onClick={openDnsConfig}>
              {showDnsConfig ? <ChevronDown size={14} /> : <ChevronRight size={14} />}
              {showDnsConfig ? '收起配置' : '展开配置'}
            </button>
          </div>
        }
      >
        <div className="service-summary-grid">
          <div className="info-cell">
            <span>状态</span>
            <strong>
              <Badge tone={effectiveDns.enable ? 'success' : 'neutral'}>{effectiveDns.enable ? '已启用' : '未启用'}</Badge>
            </strong>
          </div>
          <div className="info-cell">
            <span>增强模式</span>
            <strong className="mono">{effectiveDns['enhanced-mode'] || '—'}</strong>
          </div>
          <div className="info-cell">
            <span>上游 DNS</span>
            <strong className="mono ellipsis" title={(effectiveDns.nameserver ?? []).join(', ')}>
              {(effectiveDns.nameserver ?? []).join(', ') || '—'}
            </strong>
          </div>
          <div className="info-cell">
            <span>Fake-IP 网段</span>
            <strong className="mono">{effectiveDns['fake-ip-range'] || '—'}</strong>
          </div>
        </div>
        {serviceError && (
          <div className="form-warning">
            <span>加载 DNS 服务配置失败：{serviceError}</span>
            <button type="button" className="link-btn" onClick={() => void loadService(true)}>
              重试
            </button>
          </div>
        )}
        {showDnsConfig && (
          <form className="settings-form dns-config-form" onSubmit={saveDnsConfig}>
            <div className="form-section">
              <SwitchRow
                title="启用内置 DNS 解析"
                description="关闭后内核不提供 DNS 解析服务，仅代理连接可正常工作"
                checked={dnsForm.enable}
                onChange={(value) => updateDns('enable', value)}
              />
              <div className="form-grid">
                <Field label="增强模式 (enhanced-mode)" hint="fake-ip 返回虚拟 IP；redir-host 通过映射还原域名">
                  <select
                    className="select"
                    value={dnsForm.enhancedMode}
                    onChange={(event) => updateDns('enhancedMode', event.target.value)}
                  >
                    <option value="redir-host">redir-host</option>
                    <option value="fake-ip">fake-ip</option>
                    <option value="normal">normal</option>
                  </select>
                </Field>
                <Field label="监听地址 (listen)" hint="例如 0.0.0.0:1053 或 127.0.0.1:1053；留空不监听。若启动失败请检查端口占用，可前往配置体检页查看。">
                  <input
                    className="input mono"
                    value={dnsForm.listen}
                    onChange={(event) => updateDns('listen', event.target.value)}
                    placeholder="0.0.0.0:1053"
                  />
                </Field>
                <Field label="Fake-IP 网段" hint="默认 198.18.0.1/16">
                  <input
                    className="input mono"
                    value={dnsForm.fakeIpRange}
                    onChange={(event) => updateDns('fakeIpRange', event.target.value)}
                    placeholder="198.18.0.1/16"
                  />
                </Field>
                <Field label="Fake-IP TTL（秒）">
                  <input
                    className="input"
                    inputMode="numeric"
                    value={dnsForm.fakeIpTtl}
                    onChange={(event) => updateDns('fakeIpTtl', event.target.value)}
                  />
                </Field>
              </div>
            </div>

            <div className="form-section">
              <h4>上游 DNS</h4>
              <div className="form-grid">
                <Field label="默认上游 (nameserver)" hint="每行一个，支持 UDP / DoH / DoT / DoQ 等；启用 DNS 时不能为空">
                  <textarea
                    className="textarea textarea-sm"
                    rows={4}
                    value={dnsForm.nameserver}
                    onChange={(event) => updateDns('nameserver', event.target.value)}
                    placeholder={'https://doh.pub/dns-query\ntls://223.5.5.5:853'}
                  />
                </Field>
                <Field label="Fallback 上游 (fallback)" hint="每行一个，按 fallback-filter 条件使用">
                  <textarea
                    className="textarea textarea-sm"
                    rows={4}
                    value={dnsForm.fallback}
                    onChange={(event) => updateDns('fallback', event.target.value)}
                    placeholder="tls://8.8.8.8:853"
                  />
                </Field>
                <Field label="默认 DNS (default-nameserver)" hint="每行一个，用于解析其他 DNS 服务器域名，必须是 IP">
                  <textarea
                    className="textarea textarea-sm"
                    rows={3}
                    value={dnsForm.defaultNameserver}
                    onChange={(event) => updateDns('defaultNameserver', event.target.value)}
                  />
                </Field>
                <Field label="代理解析上游 (proxy-server-nameserver)" hint="每行一个，解析代理节点域名时使用">
                  <textarea
                    className="textarea textarea-sm"
                    rows={3}
                    value={dnsForm.proxyServerNameserver}
                    onChange={(event) => updateDns('proxyServerNameserver', event.target.value)}
                  />
                </Field>
                <Field label="直连解析上游 (direct-nameserver)" hint="每行一个，直连出站解析域名时使用">
                  <textarea
                    className="textarea textarea-sm"
                    rows={3}
                    value={dnsForm.directNameserver}
                    onChange={(event) => updateDns('directNameserver', event.target.value)}
                  />
                </Field>
                <Field label="域名解析策略 (nameserver-policy)" hint="JSON 对象，键为域名/规则集，值为单个上游或上游数组">
                  <textarea
                    className={classNames('textarea textarea-sm code-textarea', dnsPolicyError && 'input-error')}
                    rows={4}
                    value={dnsForm.nameserverPolicy}
                    onChange={(event) => {
                      updateDns('nameserverPolicy', event.target.value);
                      setDnsPolicyError('');
                    }}
                    placeholder={'{\n  "geosite:cn": ["223.5.5.5"],\n  "example.com": "https://doh.pub/dns-query"\n}'}
                    spellCheck={false}
                  />
                </Field>
                <Field
                  label="代理域名解析策略 (proxy-server-nameserver-policy)"
                  hint="JSON 对象，需同时配置 proxy-server-nameserver"
                >
                  <textarea
                    className={classNames('textarea textarea-sm code-textarea', dnsProxyPolicyError && 'input-error')}
                    rows={4}
                    value={dnsForm.proxyServerPolicy}
                    onChange={(event) => {
                      updateDns('proxyServerPolicy', event.target.value);
                      setDnsProxyPolicyError('');
                    }}
                    placeholder={'{\n  "example.com": "223.5.5.5"\n}'}
                    spellCheck={false}
                  />
                </Field>
              </div>
              {dnsPolicyError && <div className="form-error">{dnsPolicyError}</div>}
              {dnsProxyPolicyError && <div className="form-error">{dnsProxyPolicyError}</div>}
            </div>

            <div className="form-section">
              <h4>Fake-IP 过滤与缓存</h4>
              <div className="form-grid">
                <Field label="Fake-IP 过滤列表 (fake-ip-filter)" hint="每行一个域名或规则，例如 geosite:cn、+.lan、*.msftconnecttest.com">
                  <textarea
                    className="textarea textarea-sm"
                    rows={4}
                    value={dnsForm.fakeIpFilter}
                    onChange={(event) => updateDns('fakeIpFilter', event.target.value)}
                  />
                </Field>
                <div className="form-grid form-grid-compact">
                  <Field label="过滤模式 (fake-ip-filter-mode)">
                    <select
                      className="select"
                      value={dnsForm.fakeIpFilterMode}
                      onChange={(event) => updateDns('fakeIpFilterMode', event.target.value)}
                    >
                      <option value="blacklist">blacklist - 列表内不使用 Fake-IP</option>
                      <option value="whitelist">whitelist - 仅列表内使用 Fake-IP</option>
                      <option value="rule">rule - 规则表达式</option>
                    </select>
                  </Field>
                  <Field label="缓存算法 (cache-algorithm)" hint="例如 lru / arc / simple，留空使用默认">
                    <input
                      className="input"
                      value={dnsForm.cacheAlgorithm}
                      onChange={(event) => updateDns('cacheAlgorithm', event.target.value)}
                      placeholder="lru"
                    />
                  </Field>
                  <Field label="缓存最大条数 (cache-max-size)" hint="0 使用默认值">
                    <input
                      className="input"
                      inputMode="numeric"
                      value={dnsForm.cacheMaxSize}
                      onChange={(event) => updateDns('cacheMaxSize', event.target.value)}
                    />
                  </Field>
                </div>
              </div>
              <div className="switch-grid">
                <SwitchRow
                  title="优先 HTTP/3 (prefer-h3)"
                  description="DoH/DoT 上游优先使用 HTTP/3"
                  checked={dnsForm.preferH3}
                  onChange={(value) => updateDns('preferH3', value)}
                />
                <SwitchRow
                  title="启用 IPv6 解析"
                  description="允许 DNS 解析 AAAA 记录"
                  checked={dnsForm.ipv6}
                  onChange={(value) => updateDns('ipv6', value)}
                />
                <SwitchRow
                  title="使用 Hosts (use-hosts)"
                  description="解析时优先使用 hosts 配置"
                  checked={dnsForm.useHosts}
                  onChange={(value) => updateDns('useHosts', value)}
                />
                <SwitchRow
                  title="使用系统 Hosts (use-system-hosts)"
                  description="解析时读取系统 hosts 文件"
                  checked={dnsForm.useSystemHosts}
                  onChange={(value) => updateDns('useSystemHosts', value)}
                />
              </div>
            </div>

            <div className="form-section">
              <button type="button" className="collapse-btn" onClick={() => setShowDnsAdvanced((value) => !value)}>
                {showDnsAdvanced ? <ChevronDown size={16} /> : <ChevronRight size={16} />}
                高级 DNS 选项（Fallback 过滤、Fake-IP 细节、直连策略）
              </button>
              {showDnsAdvanced && (
                <div className="advanced-grid">
                  <Field label="Fake-IP IPv6 网段 (fake-ip-range6)" hint="留空使用默认值">
                    <input
                      className="input mono"
                      value={dnsForm.fakeIpRange6}
                      onChange={(event) => updateDns('fakeIpRange6', event.target.value)}
                    />
                  </Field>
                  <Field label="DNS 监听路由标记 (listen-routing-mark)" hint="0 不设置，Linux 下用于策略路由">
                    <input
                      className="input"
                      inputMode="numeric"
                      value={dnsForm.listenRoutingMark}
                      onChange={(event) => updateDns('listenRoutingMark', event.target.value)}
                    />
                  </Field>
                  <Field label="IPv6 解析超时（毫秒）(ipv6-timeout)" hint="默认 100">
                    <input
                      className="input"
                      inputMode="numeric"
                      value={dnsForm.ipv6Timeout}
                      onChange={(event) => updateDns('ipv6Timeout', event.target.value)}
                    />
                  </Field>
                  <Field label="Fallback CIDR 列表 (fallback-filter.ipcidr)" hint="每行一个 CIDR">
                    <textarea
                      className="textarea textarea-sm"
                      rows={3}
                      value={dnsForm.fallbackFilterIpcidr}
                      onChange={(event) => updateDns('fallbackFilterIpcidr', event.target.value)}
                    />
                  </Field>
                  <Field label="Fallback 域名列表 (fallback-filter.domain)" hint="每行一个域名规则">
                    <textarea
                      className="textarea textarea-sm"
                      rows={3}
                      value={dnsForm.fallbackFilterDomain}
                      onChange={(event) => updateDns('fallbackFilterDomain', event.target.value)}
                    />
                  </Field>
                  <Field label="Fallback GeoSite (fallback-filter.geosite)" hint="每行一个 geosite 名称">
                    <textarea
                      className="textarea textarea-sm"
                      rows={3}
                      value={dnsForm.fallbackFilterGeosite}
                      onChange={(event) => updateDns('fallbackFilterGeosite', event.target.value)}
                    />
                  </Field>
                  <Field label="Fallback GeoIP 代码 (fallback-filter.geoip-code)">
                    <input
                      className="input mono"
                      value={dnsForm.fallbackFilterGeoipCode}
                      onChange={(event) => updateDns('fallbackFilterGeoipCode', event.target.value)}
                      placeholder="CN"
                    />
                  </Field>
                  <div className="switch-column">
                    <SwitchRow
                      title="Fallback 使用 GeoIP (fallback-filter.geoip)"
                      description="按 GeoIP 结果决定是否切换 Fallback 上游"
                      checked={dnsForm.fallbackFilterGeoip}
                      onChange={(value) => updateDns('fallbackFilterGeoip', value)}
                    />
                    <SwitchRow
                      title="遵循规则解析 (respect-rules)"
                      description="遵循规则决定 DNS 查询走代理还是直连"
                      checked={dnsForm.respectRules}
                      onChange={(value) => updateDns('respectRules', value)}
                    />
                    <SwitchRow
                      title="Fallback 延迟查询 (fallback-lazy-query)"
                      description="先查主上游，失败后再查 Fallback"
                      checked={dnsForm.fallbackLazyQuery}
                      onChange={(value) => updateDns('fallbackLazyQuery', value)}
                    />
                    <SwitchRow
                      title="禁用 Fake-IP 映射 (fake-ip-disable-mapping)"
                      description="不保留 Fake-IP 与真实域名的映射关系"
                      checked={dnsForm.fakeIpDisableMapping}
                      onChange={(value) => updateDns('fakeIpDisableMapping', value)}
                    />
                    <SwitchRow
                      title="直连 DNS 遵循策略 (direct-nameserver-follow-policy)"
                      description="direct-nameserver 同时遵循 nameserver-policy"
                      checked={dnsForm.directFollowPolicy}
                      onChange={(value) => updateDns('directFollowPolicy', value)}
                    />
                  </div>
                </div>
              )}
            </div>

            <div className="form-actions">
              <button type="submit" className="btn btn-primary" disabled={busy !== null}>
                {busy === 'save-dns' ? <Spinner /> : <Save size={15} />}
                保存 DNS 配置
              </button>
              <label className="check-row check-row-inline">
                <input
                  type="checkbox"
                  checked={applyAfterSave}
                  onChange={(event) => setApplyAfterSave(event.target.checked)}
                />
                <span>保存后立即重载当前配置源使其生效</span>
              </label>
              <span className="muted">取消勾选仅写入 service.yaml，下次重载或重启后生效</span>
            </div>
          </form>
        )}
      </Card>

      <Card
        title={
          <span className="title-with-icon">
            <Globe2 size={18} /> DNS 运行状态
          </span>
        }
        subtitle="当前生效的 DNS 监听、上游与 Fake-IP 状态（每 10 秒刷新）"
        actions={
          <div className="card-actions">
            <a className="btn btn-ghost btn-sm" href="#/diagnostics">
              配置体检
            </a>
            <button
              type="button"
              className="btn btn-ghost btn-sm"
              disabled={statusPoll.refreshing}
              onClick={() => statusPoll.refresh()}
            >
              {statusPoll.refreshing ? <Spinner size={14} /> : <RefreshCw size={14} />}
              刷新状态
            </button>
          </div>
        }
      >
        <div className="service-summary-grid">
          <div className="info-cell">
            <span>解析器状态</span>
            <strong>
              <Badge tone={dnsStatus?.running ? 'success' : dnsStatus?.enable ? 'warning' : 'neutral'}>
                {dnsStatus?.running ? '运行中' : dnsStatus?.enable ? '已配置未就绪' : '未启用'}
              </Badge>
            </strong>
          </div>
          <div className="info-cell">
            <span>监听地址</span>
            <strong className="mono">{currentListen || '未配置'}</strong>
          </div>
          <div className="info-cell">
            <span>增强模式</span>
            <strong className="mono">{dnsStatus?.['enhanced-mode'] ?? effectiveDns['enhanced-mode'] ?? '—'}</strong>
          </div>
          <div className="info-cell">
            <span>Fake-IP</span>
            <strong>{dnsStatus?.['fake-ip-enabled'] || effectiveDns['enhanced-mode'] === 'fake-ip' ? '已启用' : '未启用'}</strong>
          </div>
          <div className="info-cell">
            <span>上游 DNS</span>
            <strong className="mono ellipsis" title={(dnsStatus?.nameserver ?? effectiveDns.nameserver ?? []).join(', ')}>
              {(dnsStatus?.nameserver ?? effectiveDns.nameserver ?? []).join(', ') || '—'}
            </strong>
          </div>
          <div className="info-cell">
            <span>Fallback 上游</span>
            <strong className="mono ellipsis" title={(dnsStatus?.fallback ?? effectiveDns.fallback ?? []).join(', ')}>
              {(dnsStatus?.fallback ?? effectiveDns.fallback ?? []).join(', ') || '—'}
            </strong>
          </div>
          <div className="info-cell">
            <span>Fake-IP 网段</span>
            <strong className="mono">{dnsStatus?.['fake-ip-range'] || effectiveDns['fake-ip-range'] || '—'}</strong>
          </div>
          <div className="info-cell">
            <span>缓存配置</span>
            <strong className="mono">
              {dnsStatus
                ? `${dnsStatus['cache-algorithm'] || '默认'}${dnsStatus['cache-max-size'] > 0 ? ` / ${dnsStatus['cache-max-size']}` : ''}`
                : '—'}
            </strong>
          </div>
        </div>
        {dnsStatus && dnsStatus.enable && !dnsStatus.running && (
          <div className="form-warning">
            <span>DNS 已启用但解析器当前未就绪，请检查上游配置或日志输出。</span>
          </div>
        )}
        {listenHint && <div className="dns-port-hint">{listenHint}</div>}
      </Card>

      <Card
        title="DNS 查询"
        subtitle="使用当前配置的 DNS 解析器查询域名记录"
        actions={
          <div className="dns-actions">
            <button
              type="button"
              className="btn btn-secondary btn-sm"
              disabled={busy !== null}
              onClick={() => void flush('清空 DNS 缓存', '/cache/dns/flush', 'dns')}
            >
              {busy === 'dns' ? <Spinner size={14} /> : <Eraser size={14} />}
              清空 DNS 缓存
            </button>
            <button
              type="button"
              className="btn btn-secondary btn-sm"
              disabled={busy !== null}
              onClick={() => void flush('清空 Fake-IP 缓存', '/cache/fakeip/flush', 'fakeip')}
            >
              {busy === 'fakeip' ? <Spinner size={14} /> : <Database size={14} />}
              清空 Fake-IP
            </button>
          </div>
        }
      >
        <form className="dns-form" onSubmit={query}>
          <div className="search-box dns-input">
            <Globe2 size={16} />
            <input value={name} onChange={(event) => setName(event.target.value)} placeholder="输入域名，例如 example.com" />
          </div>
          <select className="select" value={type} onChange={(event) => setType(event.target.value)}>
            {QUERY_TYPES.map((item) => (
              <option key={item} value={item}>
                {item}
              </option>
            ))}
          </select>
          <button type="submit" className="btn btn-primary" disabled={loading}>
            {loading ? <Spinner /> : <Search size={15} />}
            查询
          </button>
        </form>
      </Card>

      {error && (
        <Card>
          <EmptyState icon={<Globe2 size={24} />} title="DNS 查询失败" description={error} />
        </Card>
      )}

      {result && (
        <div id="dns-result">
          <Card
            title="查询结果"
            subtitle={`${result.Question?.[0]?.Name ?? name} · ${recordTypeName(result.Question?.[0]?.Qtype ?? 1)}`}
            actions={
              <button
                type="button"
                className={classNames('btn btn-sm', currentFavorite ? 'btn-secondary' : 'btn-ghost')}
                onClick={toggleFavorite}
              >
                {currentFavorite ? <StarOff size={14} /> : <Star size={14} />}
                {currentFavorite ? '取消收藏' : '收藏结果'}
              </button>
            }
          >
            <div className="dns-status">
              <Badge tone={statusOk ? 'success' : 'danger'}>
                {result.Status} {statusName}
              </Badge>
              <div className="dns-flags">
                {result.TC && <Badge tone="warning">TC 截断</Badge>}
                <Badge tone={result.RD ? 'info' : 'neutral'}>RD {result.RD ? '1' : '0'}</Badge>
                <Badge tone={result.RA ? 'info' : 'neutral'}>RA {result.RA ? '1' : '0'}</Badge>
                <Badge tone={result.AD ? 'success' : 'neutral'}>AD {result.AD ? '1' : '0'}</Badge>
                <Badge tone={result.CD ? 'info' : 'neutral'}>CD {result.CD ? '1' : '0'}</Badge>
              </div>
            </div>

            {result.Question && result.Question.length > 0 && (
              <div className="dns-question">
                {result.Question.map((question, index) => (
                  <div key={index} className="dns-question-row">
                    <span className="mono">{question.Name}</span>
                    <Badge tone="accent">{recordTypeName(question.Qtype)}</Badge>
                    <span className="muted">Class {question.Qclass}</span>
                  </div>
                ))}
              </div>
            )}

            {!hasAnswers && statusOk && (
              <div className="dns-no-answer muted">该查询没有返回任何记录（可能域名不存在或没有对应类型的记录）。</div>
            )}

            <RecordTable title={`Answer (${result.Answer?.length ?? 0})`} records={result.Answer} />
            <RecordTable title={`Authority (${result.Authority?.length ?? 0})`} records={result.Authority} />
            <RecordTable title={`Additional (${result.Additional?.length ?? 0})`} records={result.Additional} />
          </Card>
        </div>
      )}

      {!result && !error && (
        <Card>
          <EmptyState
            icon={<Globe2 size={24} />}
            title="输入域名开始查询"
            description="查询会走 mihomo 内置 DNS 解析器，便于验证分流、Fake-IP 与上游配置是否符合预期。"
          />
        </Card>
      )}

      <Card
        title={
          <span className="title-with-icon">
            <History size={18} /> 查询历史与收藏
          </span>
        }
        subtitle={`最近 ${history.length} 条查询记录 · ${favorites.length} 条收藏（保存在本地浏览器）`}
        actions={
          history.length > 0 ? (
            <button
              type="button"
              className="btn btn-ghost btn-sm"
              onClick={() => {
                setHistory([]);
                toast('已清空 DNS 查询历史', 'info');
              }}
            >
              <Trash2 size={14} />
              清空历史
            </button>
          ) : undefined
        }
      >
        {history.length === 0 && favorites.length === 0 ? (
          <div className="muted">查询成功后会自动记录最近 20 条历史；查询结果可通过右上角星标收藏。</div>
        ) : (
          <div className="dns-memory-grid">
            <div className="dns-memory-panel">
              <h4>最近查询</h4>
              {history.length === 0 ? (
                <div className="muted">暂无查询历史</div>
              ) : (
                <div className="dns-history-list">
                  {history.map((item) => (
                    <button
                      key={`${item.name}-${item.type}-${item.at}`}
                      type="button"
                      className="dns-history-row"
                      onClick={() => replayQuery(item.name, item.type)}
                      title="点击重新查询"
                    >
                      <span className="mono dns-history-name">{item.name}</span>
                      <Badge tone="accent">{item.type}</Badge>
                      <Badge tone={item.status === 0 ? 'success' : 'danger'}>
                        {DNS_STATUS_NAMES[item.status] ?? item.status}
                      </Badge>
                      <span className="muted">{item.answerCount} 条记录</span>
                      <span className="muted dns-history-time">{formatRelative(item.at)}</span>
                      {item.summary && (
                        <span className="mono muted dns-history-summary" title={item.summary}>
                          {item.summary}
                        </span>
                      )}
                    </button>
                  ))}
                </div>
              )}
            </div>
            <div className="dns-memory-panel">
              <h4>收藏结果</h4>
              {favorites.length === 0 ? (
                <div className="muted">暂无收藏结果；在查询结果卡片右上角点击「收藏结果」。</div>
              ) : (
                <div className="dns-history-list">
                  {favorites.map((favorite) => (
                    <div key={favorite.id} className="dns-history-row dns-favorite-row">
                      <button
                        type="button"
                        className="dns-favorite-main"
                        onClick={() => loadFavorite(favorite)}
                        title="点击载入已收藏的查询结果"
                      >
                        <span className="mono dns-history-name">{favorite.name}</span>
                        <Badge tone="accent">{favorite.type}</Badge>
                        <span className="muted">{formatDateTime(favorite.at)}</span>
                      </button>
                      <button
                        type="button"
                        className="icon-btn icon-btn-danger"
                        title="取消收藏"
                        onClick={() => {
                          setFavorites(favorites.filter((item) => item.id !== favorite.id));
                          toast('已取消收藏', 'info');
                        }}
                      >
                        <StarOff size={14} />
                      </button>
                    </div>
                  ))}
                </div>
              )}
            </div>
          </div>
        )}
      </Card>

      <Card
        title={
          <span className="title-with-icon">
            <Database size={18} /> Fake-IP 映射
          </span>
        }
        subtitle={`${fakeData?.enabled ? 'Fake-IP 已启用' : 'Fake-IP 未启用'} · 共 ${fakeData?.total ?? 0} 条映射${
          fakeData && fakeData.total > (fakeData.entries?.length ?? 0)
            ? `（当前显示前 ${fakeData.entries?.length ?? 0} 条）`
            : ''
        }`}
        actions={
          <button
            type="button"
            className="btn btn-ghost btn-sm"
            disabled={fakeLoading}
            onClick={() => void loadFakeIP(fakeQuery)}
          >
            {fakeLoading ? <Spinner size={14} /> : <RefreshCw size={14} />}
            刷新
          </button>
        }
      >
        <form
          className="dns-form"
          onSubmit={(event) => {
            event.preventDefault();
            void loadFakeIP(fakeQuery);
          }}
        >
          <div className="search-box dns-input">
            <Search size={16} />
            <input
              value={fakeQuery}
              onChange={(event) => setFakeQuery(event.target.value)}
              placeholder="搜索域名或 Fake-IP，例如 example.com 或 198.18."
            />
          </div>
          <button type="submit" className="btn btn-secondary" disabled={fakeLoading}>
            {fakeLoading ? <Spinner /> : <Search size={15} />}
            查询映射
          </button>
        </form>
        {fakeError ? (
          <EmptyState icon={<Database size={22} />} title="加载 Fake-IP 映射失败" description={fakeError} />
        ) : fakeLoading && !fakeData ? (
          <div className="center-loading">
            <Spinner size={20} /> 正在读取 Fake-IP 映射…
          </div>
        ) : !fakeData || (fakeData.entries ?? []).length === 0 ? (
          <EmptyState
            icon={<Database size={22} />}
            title={fakeQuery.trim() ? '没有匹配的 Fake-IP 映射' : '暂无 Fake-IP 映射'}
            description="Fake-IP 映射保存在本地缓存文件中；启用 Fake-IP 并有域名解析后会出现在这里。"
          />
        ) : (
          <div className="table-scroll dns-fakeip-table-wrap">
            <table className="data-table dns-table">
              <thead>
                <tr>
                  <th>主机名</th>
                  <th>Fake-IP</th>
                  <th>协议族</th>
                </tr>
              </thead>
              <tbody>
                {(fakeData.entries ?? []).map((entry) => (
                  <tr key={`${entry.host}-${entry.ip}`}>
                    <td className="mono">{entry.host}</td>
                    <td className="mono">{entry.ip}</td>
                    <td>
                      <Badge tone="info">{entry.family}</Badge>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        {fakeData && fakeData.total > (fakeData.entries?.length ?? 0) && fakeLimit < 1000 && (
          <div className="load-more">
            <button type="button" className="btn btn-secondary" onClick={loadMoreFakeIP} disabled={fakeLoading}>
              {fakeLoading ? <Spinner size={14} /> : null}
              加载更多（已显示 {fakeData.entries?.length ?? 0} / {fakeData.total}）
            </button>
          </div>
        )}
      </Card>
    </div>
  );
}
