import { useEffect, useMemo, useRef, useState } from 'react';
import {
  AlertTriangle,
  ChevronDown,
  ChevronRight,
  CloudDownload,
  FileText,
  HeartPulse,
  RefreshCw,
  Route,
  Search,
  Server,
  Settings2,
} from 'lucide-react';
import { api } from '../lib/api';
import { usePoll } from '../lib/hooks';
import {
  classNames,
  delayLevel,
  formatBytes,
  formatDateTime,
  formatDelay,
  formatRelative,
  formatUnixTimestamp,
  hasRealTime,
  lastDelay,
  parseIntegerField,
} from '../lib/format';
import { getHashQueryParam } from '../lib/navigation';
import { useApp } from '../context/AppContext';
import { Badge, Card, EmptyState, Field, Modal, Segmented, Spinner } from '../components/ui';
import type { ProviderConfigInfo, Proxy, ProxyProvider, RuleProvider, SubscriptionInfo } from '../types';

interface ProviderData {
  proxyProviders: Record<string, ProxyProvider>;
  ruleProviders: Record<string, RuleProvider>;
}

interface ProviderNodeRow {
  provider: string;
  proxy: Proxy;
}

function subscriptionNumbers(info: SubscriptionInfo | null | undefined) {
  if (!info) return null;
  const upload = info.Upload ?? info.upload ?? 0;
  const download = info.Download ?? info.download ?? 0;
  const total = info.Total ?? info.total ?? 0;
  const expire = info.Expire ?? info.expire ?? 0;
  if (!upload && !download && !total && !expire) return null;
  return { upload, download, total, expire };
}

function configTextFromObject(config: Record<string, unknown>): string {
  return JSON.stringify(config, null, 2);
}

function parseConfigObject(text: string): Record<string, unknown> {
  const parsed = JSON.parse(text);
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
    throw new Error('配置必须是 JSON 对象');
  }
  return parsed as Record<string, unknown>;
}

function headerTextFromObject(config: Record<string, unknown>): string {
  const header = config.header;
  if (header && typeof header === 'object' && !Array.isArray(header)) {
    return JSON.stringify(header, null, 2);
  }
  return '';
}

export function ProvidersPage() {
  const { toast, refreshConfig } = useApp();
  const [tab, setTab] = useState<'proxy' | 'rule'>(() => (getHashQueryParam('tab') === 'rule' ? 'rule' : 'proxy'));
  const [search, setSearch] = useState(() => getHashQueryParam('search'));
  const [showCompatible, setShowCompatible] = useState(false);
  const [proxyView, setProxyView] = useState<'cards' | 'nodes'>('cards');
  const [nodeSort, setNodeSort] = useState<'delay' | 'alive' | 'provider' | 'name'>('delay');
  const [nodeFilter, setNodeFilter] = useState<'all' | 'alive' | 'failed'>('all');
  const [expanded, setExpanded] = useState<Record<string, boolean>>({});
  const [busy, setBusy] = useState<Record<string, boolean>>({});
  const [updatingAll, setUpdatingAll] = useState(false);
  const [fastPolling, setFastPolling] = useState(false);
  const [showCheckSettings, setShowCheckSettings] = useState(false);
  const [checkUrl, setCheckUrl] = useState('');
  const [checkTimeout, setCheckTimeout] = useState('');
  const [checkExpected, setCheckExpected] = useState('');

  const [configTarget, setConfigTarget] = useState<{ kind: 'proxy' | 'rule'; name: string } | null>(null);
  const [configInfo, setConfigInfo] = useState<ProviderConfigInfo | null>(null);
  const [configObject, setConfigObject] = useState<Record<string, unknown> | null>(null);
  const [configText, setConfigText] = useState('');
  const [configHeaderText, setConfigHeaderText] = useState('');
  const [configLoading, setConfigLoading] = useState(false);
  const [configError, setConfigError] = useState('');
  const [configJsonError, setConfigJsonError] = useState('');
  const [headerError, setHeaderError] = useState('');
  const [configSaving, setConfigSaving] = useState(false);
  const configRequestRef = useRef(0);

  useEffect(() => {
    const onHashChange = () => {
      setTab(getHashQueryParam('tab') === 'rule' ? 'rule' : 'proxy');
      setSearch(getHashQueryParam('search'));
    };
    window.addEventListener('hashchange', onHashChange);
    return () => window.removeEventListener('hashchange', onHashChange);
  }, []);

  const poll = usePoll<ProviderData>(async () => {
    const [proxyRes, ruleRes] = await Promise.all([
      api.get<{ providers: Record<string, ProxyProvider> }>('/providers/proxies'),
      api.get<{ providers: Record<string, RuleProvider> }>('/providers/rules'),
    ]);
    return {
      proxyProviders: proxyRes.providers ?? {},
      ruleProviders: ruleRes.providers ?? {},
    };
  }, fastPolling ? 1000 : 10000);

  const proxyProviders = poll.data?.proxyProviders ?? {};
  const ruleProviders = poll.data?.ruleProviders ?? {};

  useEffect(() => {
    const anyRunning = Object.values(proxyProviders).some((provider) => provider.healthCheck?.running);
    const pendingCheck = Object.keys(busy).some((key) => key.startsWith('hc:'));
    setFastPolling(anyRunning || pendingCheck || updatingAll);
  }, [proxyProviders, busy, updatingAll]);

  const proxyList = useMemo(() => {
    const keyword = search.trim().toLowerCase();
    return Object.values(proxyProviders)
      .filter((provider) => showCompatible || provider.vehicleType !== 'Compatible')
      .filter((provider) => {
        if (!keyword) return true;
        return (
          provider.name.toLowerCase().includes(keyword) ||
          provider.vehicleType.toLowerCase().includes(keyword) ||
          (provider.proxies ?? []).some((proxy) => proxy.name.toLowerCase().includes(keyword))
        );
      })
      .sort((a, b) => a.name.localeCompare(b.name, 'zh-CN'));
  }, [proxyProviders, search, showCompatible]);

  const ruleList = useMemo(() => {
    const keyword = search.trim().toLowerCase();
    return Object.values(ruleProviders)
      .filter((provider) => {
        if (!keyword) return true;
        return (
          provider.name.toLowerCase().includes(keyword) ||
          provider.behavior.toLowerCase().includes(keyword) ||
          provider.format.toLowerCase().includes(keyword)
        );
      })
      .sort((a, b) => a.name.localeCompare(b.name, 'zh-CN'));
  }, [ruleProviders, search]);

  const allNodes = useMemo<ProviderNodeRow[]>(() => {
    return proxyList.flatMap((provider) =>
      (provider.proxies ?? []).map((proxy) => ({ provider: provider.name, proxy })),
    );
  }, [proxyList]);

  const nodeRows = useMemo(() => {
    const keyword = search.trim().toLowerCase();
    const delayValue = (proxy: Proxy) => {
      const delay = lastDelay(proxy);
      return delay !== null && delay > 0 ? delay : Number.POSITIVE_INFINITY;
    };
    const list = allNodes.filter(({ provider, proxy }) => {
      const alive = proxy.alive !== false;
      if (nodeFilter === 'alive' && !alive) return false;
      if (nodeFilter === 'failed' && alive) return false;
      if (keyword) {
        const text = `${provider} ${proxy.name} ${proxy.type}`.toLowerCase();
        if (!text.includes(keyword)) return false;
      }
      return true;
    });
    return list.sort((a, b) => {
      if (nodeSort === 'delay') {
        return delayValue(a.proxy) - delayValue(b.proxy) || a.proxy.name.localeCompare(b.proxy.name, 'zh-CN');
      }
      if (nodeSort === 'alive') {
        const aliveA = a.proxy.alive !== false;
        const aliveB = b.proxy.alive !== false;
        if (aliveA !== aliveB) return aliveA ? -1 : 1;
        return delayValue(a.proxy) - delayValue(b.proxy) || a.proxy.name.localeCompare(b.proxy.name, 'zh-CN');
      }
      if (nodeSort === 'provider') {
        return (
          a.provider.localeCompare(b.provider, 'zh-CN') ||
          delayValue(a.proxy) - delayValue(b.proxy) ||
          a.proxy.name.localeCompare(b.proxy.name, 'zh-CN')
        );
      }
      return a.proxy.name.localeCompare(b.proxy.name, 'zh-CN');
    });
  }, [allNodes, nodeFilter, nodeSort, search]);

  const setBusyKey = (key: string, value: boolean) => {
    setBusy((prev) => {
      const next = { ...prev };
      if (value) next[key] = true;
      else delete next[key];
      return next;
    });
  };

  const updateProvider = async (name: string, kind: 'proxy' | 'rule') => {
    const key = `update:${kind}:${name}`;
    setBusyKey(key, true);
    try {
      const path =
        kind === 'proxy'
          ? `/providers/proxies/${encodeURIComponent(name)}`
          : `/providers/rules/${encodeURIComponent(name)}`;
      await api.put(path);
      toast(`${name} 更新成功`, 'success');
    } catch (err) {
      toast(`${name} 更新失败：${(err as Error).message || '未知错误'}`, 'error');
    } finally {
      setBusyKey(key, false);
      poll.refresh();
    }
  };

  const checkOptions = useMemo(() => {
    let timeout = '';
    let error = '';
    if (checkTimeout.trim()) {
      try {
        timeout = String(parseIntegerField('健康检查超时', checkTimeout, 100, 3600000));
      } catch (err) {
        error = (err as Error).message;
      }
    }
    return { url: checkUrl.trim(), timeout, expected: checkExpected.trim(), error };
  }, [checkUrl, checkTimeout, checkExpected]);

  const healthCheck = async (name: string) => {
    if (checkOptions.error) {
      toast(checkOptions.error, 'error');
      return;
    }
    const key = `hc:${name}`;
    setBusyKey(key, true);
    try {
      const params = new URLSearchParams();
      if (checkOptions.url) params.set('url', checkOptions.url);
      if (checkOptions.timeout) params.set('timeout', checkOptions.timeout);
      if (checkOptions.expected) params.set('expected', checkOptions.expected);
      const query = params.toString();
      const res = await api.get<{
        results?: Record<string, number>;
        total?: number;
        success?: number;
      }>(`/providers/proxies/${encodeURIComponent(name)}/healthcheck${query ? `?${query}` : ''}`);
      if (res?.results) {
        const success = res.success ?? Object.keys(res.results).length;
        const total = res.total ?? success;
        toast(`${name} 健康检查完成：成功 ${success} / 共 ${total}`, success > 0 ? 'success' : 'error');
      } else {
        toast(`${name} 健康检查完成`, 'success');
      }
    } catch (err) {
      toast((err as Error).message || '健康检查失败', 'error');
    } finally {
      setBusyKey(key, false);
      poll.refresh();
    }
  };

  const updateAllProviders = async () => {
    const targets: Array<{ name: string; kind: 'proxy' | 'rule' }> = [
      ...Object.values(proxyProviders)
        .filter((provider) => provider.vehicleType !== 'Compatible' && provider.vehicleType !== 'Inline')
        .map((provider) => ({ name: provider.name, kind: 'proxy' as const })),
      ...Object.values(ruleProviders)
        .filter((provider) => provider.vehicleType !== 'Inline')
        .map((provider) => ({ name: provider.name, kind: 'rule' as const })),
    ];
    if (targets.length === 0) {
      toast('没有可更新的 Provider', 'info');
      return;
    }
    setUpdatingAll(true);
    let success = 0;
    const failures: string[] = [];
    try {
      for (const target of targets) {
        const path =
          target.kind === 'proxy'
            ? `/providers/proxies/${encodeURIComponent(target.name)}`
            : `/providers/rules/${encodeURIComponent(target.name)}`;
        try {
          await api.put(path);
          success++;
        } catch (err) {
          failures.push(`${target.name}: ${(err as Error).message || '失败'}`);
        }
      }
      if (failures.length === 0) {
        toast(`全部 Provider 更新完成（${success} 个）`, 'success');
      } else {
        toast(
          `更新完成：成功 ${success} 个，失败 ${failures.length} 个（${failures[0]}${failures.length > 1 ? ' 等' : ''}）`,
          'error',
        );
      }
    } finally {
      setUpdatingAll(false);
      poll.refresh();
    }
  };

  const testProviderProxy = async (providerName: string, proxyName: string) => {
    const key = `test:${providerName}:${proxyName}`;
    setBusyKey(key, true);
    try {
      const provider = proxyProviders[providerName];
      const params = new URLSearchParams({
        url: provider?.testUrl || 'https://www.gstatic.com/generate_204',
        timeout: '5000',
      });
      if (provider?.expectedStatus && provider.expectedStatus !== '*') {
        params.set('expected', provider.expectedStatus);
      }
      const result = await api.get<{ delay: number }>(
        `/providers/proxies/${encodeURIComponent(providerName)}/${encodeURIComponent(proxyName)}/healthcheck?${params.toString()}`,
      );
      toast(`${proxyName}：${formatDelay(result.delay)}`, 'success');
      poll.refresh();
    } catch (err) {
      toast(`${proxyName} 测速失败：${(err as Error).message}`, 'error');
    } finally {
      setBusyKey(key, false);
    }
  };

  const openProviderConfig = async (kind: 'proxy' | 'rule', name: string) => {
    const requestId = ++configRequestRef.current;
    setConfigTarget({ kind, name });
    setConfigInfo(null);
    setConfigObject(null);
    setConfigText('');
    setConfigHeaderText('');
    setConfigError('');
    setConfigJsonError('');
    setHeaderError('');
    setConfigLoading(true);
    try {
      const endpoint =
        kind === 'proxy'
          ? `/providers/proxies/config/${encodeURIComponent(name)}`
          : `/providers/rules/config/${encodeURIComponent(name)}`;
      const info = await api.get<ProviderConfigInfo>(endpoint);
      if (requestId !== configRequestRef.current) return;
      setConfigInfo(info);
      setConfigObject(info.config);
      setConfigText(configTextFromObject(info.config));
      setConfigHeaderText(headerTextFromObject(info.config));
    } catch (err) {
      if (requestId !== configRequestRef.current) return;
      setConfigError((err as Error).message || '加载 Provider 配置失败');
    } finally {
      if (requestId === configRequestRef.current) setConfigLoading(false);
    }
  };

  const closeProviderConfig = () => {
    if (configSaving) return;
    configRequestRef.current += 1;
    setConfigTarget(null);
  };

  const configString = (key: string): string => {
    if (!configObject) return '';
    const value = configObject[key];
    if (value === undefined || value === null) return '';
    return typeof value === 'string' ? value : String(value);
  };

  const updateConfigField = (key: string, value: unknown) => {
    if (!configObject) return;
    const next = { ...configObject };
    if (value === undefined || value === '') {
      delete next[key];
    } else {
      next[key] = value;
    }
    setConfigObject(next);
    setConfigText(configTextFromObject(next));
    setConfigJsonError('');
  };

  const updateConfigNumberField = (key: string, raw: string) => {
    const trimmed = raw.trim();
    if (!trimmed) {
      updateConfigField(key, '');
      return;
    }
    const parsed = Number(trimmed);
    if (Number.isFinite(parsed)) {
      updateConfigField(key, parsed);
    }
  };

  const handleConfigTextChange = (text: string) => {
    setConfigText(text);
    try {
      const parsed = parseConfigObject(text);
      setConfigObject(parsed);
      setConfigJsonError('');
      setConfigHeaderText(headerTextFromObject(parsed));
      setHeaderError('');
    } catch (err) {
      setConfigJsonError((err as Error).message);
    }
  };

  const handleHeaderTextChange = (text: string) => {
    setConfigHeaderText(text);
    if (!configObject) return;
    const trimmed = text.trim();
    if (!trimmed) {
      setHeaderError('');
      const next = { ...configObject };
      delete next.header;
      setConfigObject(next);
      setConfigText(configTextFromObject(next));
      return;
    }
    try {
      const parsed = JSON.parse(trimmed);
      if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
        throw new Error('必须是 JSON 对象');
      }
      setHeaderError('');
      const next = { ...configObject, header: parsed };
      setConfigObject(next);
      setConfigText(configTextFromObject(next));
      setConfigJsonError('');
    } catch (err) {
      setHeaderError((err as Error).message);
    }
  };

  const saveProviderConfig = async () => {
    if (!configTarget) return;
    let parsed: Record<string, unknown>;
    try {
      parsed = parseConfigObject(configText);
    } catch (err) {
      setConfigJsonError((err as Error).message);
      toast(`配置 JSON 无效：${(err as Error).message}`, 'error');
      return;
    }
    if (headerError) {
      toast('请求头 JSON 无效，请先修正', 'error');
      return;
    }
    setConfigSaving(true);
    try {
      const endpoint =
        configTarget.kind === 'proxy'
          ? `/providers/proxies/config/${encodeURIComponent(configTarget.name)}`
          : `/providers/rules/config/${encodeURIComponent(configTarget.name)}`;
      const res = await api.put<{ status: string; applied: boolean; source?: unknown }>(endpoint, { config: parsed });
      toast(
        res.applied ? `${configTarget.name} 配置已保存并应用` : `${configTarget.name} 配置已保存（源非当前生效源或未应用）`,
        'success',
      );
      configRequestRef.current += 1;
      setConfigTarget(null);
      poll.refresh();
      if (res.applied) await refreshConfig();
    } catch (err) {
      toast((err as Error).message || '保存 Provider 配置失败', 'error');
    } finally {
      setConfigSaving(false);
    }
  };

  const proxyCount = Object.values(proxyProviders).filter((provider) => showCompatible || provider.vehicleType !== 'Compatible').length;
  const ruleCount = Object.keys(ruleProviders).length;

  return (
    <div className="page-stack">
      <div className="toolbar">
        <div className="tabs">
          <button type="button" className={classNames('tab', tab === 'proxy' && 'active')} onClick={() => setTab('proxy')}>
            <Server size={15} /> 代理 Provider <span className="tab-count">{proxyCount}</span>
          </button>
          <button type="button" className={classNames('tab', tab === 'rule' && 'active')} onClick={() => setTab('rule')}>
            <FileText size={15} /> 规则 Provider <span className="tab-count">{ruleCount}</span>
          </button>
        </div>
        <div className="toolbar-actions">
          <div className="search-box">
            <Search size={16} />
            <input
              value={search}
              onChange={(event) => setSearch(event.target.value)}
              placeholder={
                tab === 'proxy'
                  ? proxyView === 'nodes'
                    ? '搜索节点、Provider 或类型…'
                    : '搜索 Provider 或节点…'
                  : '搜索规则 Provider…'
              }
            />
          </div>
          <button type="button" className="btn btn-secondary" onClick={() => poll.refresh()} disabled={poll.refreshing || updatingAll}>
            {poll.refreshing ? <Spinner /> : <RefreshCw size={15} />}
            刷新
          </button>
          <button type="button" className="btn btn-primary" onClick={() => void updateAllProviders()} disabled={updatingAll}>
            {updatingAll ? <Spinner /> : <RefreshCw size={15} />}
            全部更新
          </button>
        </div>
      </div>

      {tab === 'proxy' && (
        <div className="provider-proxy-controls">
          <Segmented<'cards' | 'nodes'>
            value={proxyView}
            options={[
              { value: 'cards', label: 'Provider 卡片' },
              { value: 'nodes', label: '节点总览' },
            ]}
            onChange={setProxyView}
          />
          {proxyView === 'nodes' && (
            <>
              <Segmented<'all' | 'alive' | 'failed'>
                value={nodeFilter}
                options={[
                  { value: 'all', label: '全部节点' },
                  { value: 'alive', label: '仅存活' },
                  { value: 'failed', label: '仅失败' },
                ]}
                onChange={setNodeFilter}
              />
              <select className="select" value={nodeSort} onChange={(event) => setNodeSort(event.target.value as typeof nodeSort)}>
                <option value="delay">按延迟排序（低→高）</option>
                <option value="alive">按存活优先排序</option>
                <option value="provider">按 Provider 排序</option>
                <option value="name">按节点名称排序</option>
              </select>
            </>
          )}
          <label className="check-row">
            <input type="checkbox" checked={showCompatible} onChange={(event) => setShowCompatible(event.target.checked)} />
            <span>显示 Compatible 内置 Provider（每个代理组会生成一个）</span>
          </label>
          <button
            type="button"
            className="btn btn-ghost btn-sm"
            onClick={() => setShowCheckSettings((value) => !value)}
          >
            {showCheckSettings ? <ChevronDown size={14} /> : <ChevronRight size={14} />}
            健康检查参数
          </button>
        </div>
      )}

      {tab === 'proxy' && showCheckSettings && (
        <Card className="test-settings-card">
          <div className="test-settings-grid">
            <Field label="自定义健康检查 URL" hint="留空使用 Provider 自身的 health-check.url">
              <input
                className="input mono"
                value={checkUrl}
                onChange={(event) => setCheckUrl(event.target.value)}
                placeholder="https://www.gstatic.com/generate_204"
              />
            </Field>
            <Field label="超时（毫秒）" hint={checkOptions.error || '留空使用默认 5000ms，范围 100-3600000ms'}>
              <input
                className={classNames('input', checkOptions.error && 'input-error')}
                inputMode="numeric"
                value={checkTimeout}
                onChange={(event) => setCheckTimeout(event.target.value)}
                placeholder="5000"
              />
            </Field>
            <Field label="期望状态码" hint="留空表示任意，例如 200-299 或 204">
              <input
                className="input mono"
                value={checkExpected}
                onChange={(event) => setCheckExpected(event.target.value)}
                placeholder="留空任意"
              />
            </Field>
          </div>
          <div className="field-hint">
            填写任意参数后，健康检查会按自定义参数对 Provider 内全部节点并发测速；全部留空则使用 Provider 自身的健康检查配置。
          </div>
        </Card>
      )}

      {poll.loading && !poll.data ? (
        <Card>
          <div className="center-loading">
            <Spinner size={22} /> 正在加载 Provider…
          </div>
        </Card>
      ) : poll.error && !poll.data ? (
        <Card>
          <EmptyState
            icon={<AlertTriangle size={24} />}
            title="加载 Provider 失败"
            description={poll.error.message}
          />
        </Card>
      ) : tab === 'proxy' ? (
        proxyView === 'nodes' ? (
          <Card padded={false}>
            <div className="toolbar-status">
              <span className="muted">显示 {nodeRows.length} / {allNodes.length} 个节点</span>
              <span className="muted">· 可按延迟、存活状态、Provider 排序与筛选</span>
            </div>
            {allNodes.length === 0 ? (
              <EmptyState icon={<CloudDownload size={24} />} title="暂无节点" description="在配置中使用 proxy-providers 即可在此查看节点。" />
            ) : nodeRows.length === 0 ? (
              <EmptyState title="没有匹配的节点" description="调整搜索或存活状态筛选后重试。" />
            ) : (
              <div className="table-scroll">
                <table className="data-table provider-node-table">
                  <thead>
                    <tr>
                      <th>Provider</th>
                      <th>节点</th>
                      <th>类型</th>
                      <th>状态</th>
                      <th>延迟</th>
                      <th />
                    </tr>
                  </thead>
                  <tbody>
                    {nodeRows.map(({ provider, proxy }) => {
                      const delay = lastDelay(proxy);
                      const alive = proxy.alive !== false;
                      const testKey = `test:${provider}:${proxy.name}`;
                      return (
                        <tr key={`${provider}-${proxy.name}`}>
                          <td>
                            <Badge tone="accent">{provider}</Badge>
                          </td>
                          <td>
                            <span className="mono">{proxy.name}</span>
                          </td>
                          <td>
                            <Badge>{proxy.type}</Badge>
                          </td>
                          <td>
                            <Badge tone={alive ? 'success' : 'danger'}>{alive ? '存活' : '失败'}</Badge>
                          </td>
                          <td>
                            <span className={classNames('delay-pill', `delay-${delayLevel(delay)}`)}>{formatDelay(delay)}</span>
                          </td>
                          <td className="cell-action">
                            <button
                              type="button"
                              className="btn btn-ghost btn-xs"
                              disabled={!!busy[testKey]}
                              onClick={() => void testProviderProxy(provider, proxy.name)}
                            >
                              {busy[testKey] ? <Spinner size={12} /> : '测速'}
                            </button>
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>
            )}
          </Card>
        ) : (
          <div className="provider-grid">
            {proxyList.length === 0 ? (
              <Card className="span-full">
                <EmptyState icon={<CloudDownload size={24} />} title="暂无代理 Provider" description="在配置中使用 proxy-providers 即可在此管理订阅。" />
              </Card>
            ) : (
              proxyList.map((provider) => {
                const proxies = provider.proxies ?? [];
                const sub = subscriptionNumbers(provider.subscriptionInfo);
                const isOpen = !!expanded[provider.name];
                const percent = sub && sub.total > 0 ? Math.min(100, Math.round(((sub.upload + sub.download) / sub.total) * 100)) : null;
                const health = provider.healthCheck;
                const healthPercent = health && health.total > 0 ? Math.min(100, Math.round((health.completed / health.total) * 100)) : 0;
                return (
                  <Card key={provider.name} className="provider-card" padded={false}>
                    <div className="provider-head">
                      <div className="provider-title">
                        <div className="provider-icon">
                          <CloudDownload size={18} />
                        </div>
                        <div>
                          <h3>{provider.name}</h3>
                          <div className="provider-meta">
                            <Badge tone="accent">{provider.vehicleType}</Badge>
                            <Badge>{proxies.length} 个节点</Badge>
                            {hasRealTime(provider.updatedAt) && <span className="muted">更新于 {formatRelative(provider.updatedAt)}</span>}
                            {provider.lastError && <Badge tone="danger">最近更新失败</Badge>}
                          </div>
                        </div>
                      </div>
                      <div className="provider-actions">
                        {provider.vehicleType !== 'Compatible' && (
                          <>
                            <button
                              type="button"
                              className="btn btn-secondary btn-sm"
                              disabled={!!busy[`update:proxy:${provider.name}`] || updatingAll}
                              onClick={() => void updateProvider(provider.name, 'proxy')}
                            >
                              {busy[`update:proxy:${provider.name}`] ? <Spinner size={14} /> : <RefreshCw size={14} />}
                              更新
                            </button>
                            <button
                              type="button"
                              className="btn btn-secondary btn-sm"
                              disabled={!!busy[`hc:${provider.name}`] || updatingAll || !!health?.running}
                              onClick={() => void healthCheck(provider.name)}
                            >
                              {busy[`hc:${provider.name}`] || health?.running ? <Spinner size={14} /> : <HeartPulse size={14} />}
                              {health?.running ? '检查中' : '健康检查'}
                            </button>
                            <button
                              type="button"
                              className="btn btn-ghost btn-sm"
                              onClick={() => void openProviderConfig('proxy', provider.name)}
                              title="查看并快速编辑 Provider 配置"
                            >
                              <Settings2 size={14} />
                              配置
                            </button>
                          </>
                        )}
                        <button
                          type="button"
                          className="btn btn-ghost btn-sm"
                          onClick={() => setExpanded((prev) => ({ ...prev, [provider.name]: !isOpen }))}
                        >
                          {isOpen ? <ChevronDown size={15} /> : <ChevronRight size={15} />}
                          {isOpen ? '收起' : '节点'}
                        </button>
                      </div>
                    </div>

                    <div className="provider-details">
                      {provider.lastError && (
                        <div className="provider-error-box">
                          <AlertTriangle size={15} />
                          <div>
                            <strong>
                              失败原因{provider.lastErrorAt ? ` · ${formatRelative(provider.lastErrorAt)}` : ''}
                            </strong>
                            <p>{provider.lastError}</p>
                          </div>
                        </div>
                      )}
                      {provider.lastSuccessAt && (
                        <div className="provider-detail-line">
                          <span className="muted">上次成功</span>
                          <span>{formatDateTime(provider.lastSuccessAt)}</span>
                        </div>
                      )}
                      {provider.testUrl && (
                        <div className="provider-detail-line">
                          <span className="muted">测试地址</span>
                          <span className="mono ellipsis" title={provider.testUrl}>{provider.testUrl}</span>
                        </div>
                      )}
                      {provider.expectedStatus && provider.expectedStatus !== '*' && (
                        <div className="provider-detail-line">
                          <span className="muted">期望状态码</span>
                          <span className="mono">{provider.expectedStatus}</span>
                        </div>
                      )}
                      {hasRealTime(provider.updatedAt) && (
                        <div className="provider-detail-line">
                          <span className="muted">更新时间</span>
                          <span>{formatDateTime(provider.updatedAt)}</span>
                        </div>
                      )}
                      {health && (provider.testUrl || health.running || health.total > 0 || !!health.startedAt) && (
                        <div className="provider-health">
                          <div className="provider-detail-line">
                            <span className="muted">健康检查</span>
                            <span>
                              {health.running
                                ? `检查中 ${health.completed}/${health.total}`
                                : `最近完成：成功 ${health.success} / 失败 ${health.failed} / 共 ${health.total}`}
                            </span>
                          </div>
                          <div className="progress">
                            <div className="progress-bar" style={{ width: `${healthPercent}%` }} />
                          </div>
                          <div className="provider-health-stats">
                            <Badge tone="success">成功 {health.success}</Badge>
                            <Badge tone={health.failed > 0 ? 'danger' : 'neutral'}>失败 {health.failed}</Badge>
                            <span className="muted">进度 {health.completed}/{health.total}</span>
                            {health.finishedAt && hasRealTime(health.finishedAt) && (
                              <span className="muted">完成于 {formatRelative(health.finishedAt)}</span>
                            )}
                          </div>
                        </div>
                      )}
                      {sub && (
                        <div className="sub-usage">
                          <div className="sub-usage-head">
                            <span>订阅流量</span>
                            <span>
                              {formatBytes(sub.upload + sub.download)} / {sub.total > 0 ? formatBytes(sub.total) : '不限'}
                            </span>
                          </div>
                          <div className="progress">
                            <div className="progress-bar" style={{ width: `${percent ?? 0}%` }} />
                          </div>
                          <div className="sub-usage-foot">
                            <span>↑ {formatBytes(sub.upload)} · ↓ {formatBytes(sub.download)}</span>
                            {sub.expire > 0 && <span>到期：{formatUnixTimestamp(sub.expire)}</span>}
                          </div>
                        </div>
                      )}
                    </div>

                    {isOpen && (
                      <div className="provider-proxies">
                        {proxies.length === 0 ? (
                          <div className="muted provider-empty">没有节点</div>
                        ) : (
                          <div className="provider-proxy-list">
                            {proxies.map((proxy) => {
                              const delay = lastDelay(proxy);
                              const testKey = `test:${provider.name}:${proxy.name}`;
                              return (
                                <div key={proxy.name} className="provider-proxy-row">
                                  <span className={classNames('dot', proxy.alive === false ? 'dot-red' : 'dot-green')} />
                                  <span className="provider-proxy-name">{proxy.name}</span>
                                  <Badge>{proxy.type}</Badge>
                                  <span className={classNames('delay-pill', `delay-${delayLevel(delay)}`)}>{formatDelay(delay)}</span>
                                  <button
                                    type="button"
                                    className="btn btn-ghost btn-xs"
                                    disabled={!!busy[testKey]}
                                    onClick={() => void testProviderProxy(provider.name, proxy.name)}
                                  >
                                    {busy[testKey] ? <Spinner size={12} /> : '测速'}
                                  </button>
                                </div>
                              );
                            })}
                          </div>
                        )}
                      </div>
                    )}
                  </Card>
                );
              })
            )}
          </div>
        )
      ) : (
        <div className="provider-grid">
          {ruleList.length === 0 ? (
            <Card className="span-full">
              <EmptyState icon={<Route size={24} />} title="暂无规则 Provider" description="在配置中使用 rule-providers 即可在此管理规则集。" />
            </Card>
          ) : (
            ruleList.map((provider) => {
              const isOpen = !!expanded[`rule:${provider.name}`];
              const payload = provider.payload ?? [];
              return (
                <Card key={provider.name} className="provider-card" padded={false}>
                  <div className="provider-head">
                    <div className="provider-title">
                      <div className="provider-icon provider-icon-rule">
                        <FileText size={18} />
                      </div>
                      <div>
                        <h3>{provider.name}</h3>
                        <div className="provider-meta">
                          <Badge tone="info">{provider.behavior}</Badge>
                          <Badge>{provider.format}</Badge>
                          <Badge>{provider.vehicleType}</Badge>
                          <Badge tone="accent">{provider.ruleCount.toLocaleString()} 条规则</Badge>
                          {provider.lastError && <Badge tone="danger">最近更新失败</Badge>}
                        </div>
                      </div>
                    </div>
                    <div className="provider-actions">
                      {provider.vehicleType !== 'Inline' && (
                        <button
                          type="button"
                          className="btn btn-secondary btn-sm"
                          disabled={!!busy[`update:rule:${provider.name}`] || updatingAll}
                          onClick={() => void updateProvider(provider.name, 'rule')}
                        >
                          {busy[`update:rule:${provider.name}`] ? <Spinner size={14} /> : <RefreshCw size={14} />}
                          更新
                        </button>
                      )}
                      <button
                        type="button"
                        className="btn btn-ghost btn-sm"
                        onClick={() => void openProviderConfig('rule', provider.name)}
                        title="查看并快速编辑规则 Provider 配置"
                      >
                        <Settings2 size={14} />
                        配置
                      </button>
                      {payload.length > 0 && (
                        <button
                          type="button"
                          className="btn btn-ghost btn-sm"
                          onClick={() => setExpanded((prev) => ({ ...prev, [`rule:${provider.name}`]: !isOpen }))}
                        >
                          {isOpen ? <ChevronDown size={15} /> : <ChevronRight size={15} />}
                          {isOpen ? '收起' : '内容'}
                        </button>
                      )}
                    </div>
                  </div>
                  <div className="provider-details">
                    {provider.lastError && (
                      <div className="provider-error-box">
                        <AlertTriangle size={15} />
                        <div>
                          <strong>
                            失败原因{provider.lastErrorAt ? ` · ${formatRelative(provider.lastErrorAt)}` : ''}
                          </strong>
                          <p>{provider.lastError}</p>
                        </div>
                      </div>
                    )}
                    {provider.lastSuccessAt && (
                      <div className="provider-detail-line">
                        <span className="muted">上次成功</span>
                        <span>{formatDateTime(provider.lastSuccessAt)}</span>
                      </div>
                    )}
                    {hasRealTime(provider.updatedAt) && (
                      <div className="provider-detail-line">
                        <span className="muted">更新时间</span>
                        <span>{formatDateTime(provider.updatedAt)}</span>
                      </div>
                    )}
                  </div>
                  {isOpen && payload.length > 0 && (
                    <div className="provider-proxies">
                      <pre className="code-block">{payload.join('\n')}</pre>
                    </div>
                  )}
                </Card>
              );
            })
          )}
        </div>
      )}

      <Modal
        open={!!configTarget}
        title={`Provider 配置${configTarget ? ` · ${configTarget.name}` : ''}`}
        onClose={closeProviderConfig}
        width={780}
        footer={
          <>
            <button type="button" className="btn btn-ghost" onClick={closeProviderConfig} disabled={configSaving}>
              关闭
            </button>
            {configInfo?.editable && (
              <button
                type="button"
                className="btn btn-primary"
                onClick={() => void saveProviderConfig()}
                disabled={configSaving || !!configJsonError || !!headerError}
              >
                {configSaving ? <Spinner size={14} /> : <Settings2 size={14} />}
                保存并立即应用
              </button>
            )}
          </>
        }
      >
        {configLoading ? (
          <div className="center-loading">
            <Spinner size={20} /> 正在读取 Provider 配置…
          </div>
        ) : configError ? (
          <EmptyState icon={<AlertTriangle size={22} />} title="读取 Provider 配置失败" description={configError} />
        ) : configInfo && (
          <div className="provider-config-form">
            <div className="provider-config-meta">
              <Badge tone={configInfo.editable ? 'success' : 'warning'}>{configInfo.editable ? '可在线编辑' : '只读'}</Badge>
              <span className="muted">
                配置源：{configInfo.sourceName || '—'}（{configInfo.sourceType || '—'}）
              </span>
            </div>
            {!configInfo.editable && (
              <div className="form-warning">
                <AlertTriangle size={15} />
                <span>{configInfo.reason || '当前配置源为只读，不能在线编辑 Provider 配置。'}</span>
              </div>
            )}
            <div className="form-grid provider-config-fields">
              <Field label="类型 (type)">
                <input
                  className="input mono"
                  value={configString('type')}
                  disabled={!configInfo.editable}
                  onChange={(event) => updateConfigField('type', event.target.value)}
                />
              </Field>
              <Field label="更新时间间隔 (interval, 秒)">
                <input
                  className="input mono"
                  inputMode="numeric"
                  value={configString('interval')}
                  disabled={!configInfo.editable}
                  onChange={(event) => updateConfigNumberField('interval', event.target.value)}
                />
              </Field>
              <Field label="远程地址 (url)" hint="远程订阅或规则集合地址">
                <input
                  className="input mono"
                  value={configString('url')}
                  disabled={!configInfo.editable}
                  onChange={(event) => updateConfigField('url', event.target.value)}
                  placeholder="https://example.com/provider.yaml"
                />
              </Field>
              <Field label="本地路径 (path)" hint="type: file 时使用的本地文件路径">
                <input
                  className="input mono"
                  value={configString('path')}
                  disabled={!configInfo.editable}
                  onChange={(event) => updateConfigField('path', event.target.value)}
                />
              </Field>
              <Field label="下载代理 (proxy)" hint="拉取 Provider 时使用的代理组/节点">
                <input
                  className="input"
                  value={configString('proxy')}
                  disabled={!configInfo.editable}
                  onChange={(event) => updateConfigField('proxy', event.target.value)}
                  placeholder="DIRECT"
                />
              </Field>
              <Field label="包含过滤 (filter)" hint="正则表达式，只保留匹配的节点或规则">
                <input
                  className="input mono"
                  value={configString('filter')}
                  disabled={!configInfo.editable}
                  onChange={(event) => updateConfigField('filter', event.target.value)}
                />
              </Field>
              <Field label="排除过滤 (exclude-filter)" hint="正则表达式，排除匹配的节点或规则">
                <input
                  className="input mono"
                  value={configString('exclude-filter')}
                  disabled={!configInfo.editable}
                  onChange={(event) => updateConfigField('exclude-filter', event.target.value)}
                />
              </Field>
              <Field label="请求头 (header)" hint="JSON 对象，值为字符串数组，例如 Authorization / User-Agent">
                <textarea
                  className={classNames('textarea textarea-sm code-textarea', headerError && 'input-error')}
                  rows={3}
                  value={configHeaderText}
                  disabled={!configInfo.editable}
                  onChange={(event) => handleHeaderTextChange(event.target.value)}
                  placeholder={'{\n  "User-Agent": ["clash.meta"]\n}'}
                  spellCheck={false}
                />
              </Field>
            </div>
            {headerError && <div className="form-error">请求头 header 不是合法 JSON 对象：{headerError}</div>}
            <div className="form-section">
              <h4>完整配置 JSON（含 health-check、override 等高级字段）</h4>
              <textarea
                className={classNames('textarea code-textarea provider-json-editor', configJsonError && 'input-error')}
                rows={11}
                value={configText}
                readOnly={!configInfo.editable}
                onChange={(event) => handleConfigTextChange(event.target.value)}
                spellCheck={false}
              />
              {configJsonError && <div className="form-error">JSON 无效：{configJsonError}</div>}
            </div>
            {configInfo.editable && (
              <p className="provider-config-note muted">
                保存前会校验完整 Clash 配置并自动创建备份；保存成功后会立即重载当前本地配置源使修改生效。
              </p>
            )}
          </div>
        )}
      </Modal>
    </div>
  );
}
