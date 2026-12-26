import { useMemo, useState } from 'react';
import {
  ChevronDown,
  ChevronRight,
  CloudDownload,
  FileText,
  HeartPulse,
  RefreshCw,
  Route,
  Search,
  Server,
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
  hasRealTime,
  lastDelay,
} from '../lib/format';
import { useApp } from '../context/AppContext';
import { Badge, Card, EmptyState, Segmented, Spinner } from '../components/ui';
import type { ProxyProvider, RuleProvider, SubscriptionInfo } from '../types';

interface ProviderData {
  proxyProviders: Record<string, ProxyProvider>;
  ruleProviders: Record<string, RuleProvider>;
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

export function ProvidersPage() {
  const { toast } = useApp();
  const [tab, setTab] = useState<'proxy' | 'rule'>('proxy');
  const [search, setSearch] = useState('');
  const [showCompatible, setShowCompatible] = useState(false);
  const [expanded, setExpanded] = useState<Record<string, boolean>>({});
  const [busy, setBusy] = useState<Record<string, boolean>>({});
  const [updatingAll, setUpdatingAll] = useState(false);

  const poll = usePoll<ProviderData>(async () => {
    const [proxyRes, ruleRes] = await Promise.all([
      api.get<{ providers: Record<string, ProxyProvider> }>('/providers/proxies'),
      api.get<{ providers: Record<string, RuleProvider> }>('/providers/rules'),
    ]);
    return {
      proxyProviders: proxyRes.providers ?? {},
      ruleProviders: ruleRes.providers ?? {},
    };
  }, 30000);

  const proxyProviders = poll.data?.proxyProviders ?? {};
  const ruleProviders = poll.data?.ruleProviders ?? {};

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

  const setBusyKey = (key: string, value: boolean) => {
    setBusy((prev) => {
      const next = { ...prev };
      if (value) next[key] = true;
      else delete next[key];
      return next;
    });
  };

  const updateProvider = async (name: string, kind: 'proxy' | 'rule') => {
    const key = `update:${name}`;
    setBusyKey(key, true);
    try {
      const path = kind === 'proxy' ? `/providers/proxies/${encodeURIComponent(name)}` : `/providers/rules/${encodeURIComponent(name)}`;
      await api.put(path);
      toast(`${name} 更新成功`, 'success');
      poll.refresh();
    } catch (err) {
      toast((err as Error).message || '更新失败', 'error');
    } finally {
      setBusyKey(key, false);
    }
  };

  const healthCheck = async (name: string) => {
    const key = `hc:${name}`;
    setBusyKey(key, true);
    try {
      await api.get(`/providers/proxies/${encodeURIComponent(name)}/healthcheck`);
      toast(`${name} 健康检查完成`, 'success');
      poll.refresh();
    } catch (err) {
      toast((err as Error).message || '健康检查失败', 'error');
    } finally {
      setBusyKey(key, false);
    }
  };

  const updateAllProviders = async () => {
    const targets: Array<{ name: string; kind: 'proxy' | 'rule' }> = [
      ...Object.values(proxyProviders)
        .filter((provider) => provider.vehicleType !== 'Compatible')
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
      poll.refresh();
      if (failures.length === 0) {
        toast(`全部 Provider 更新完成（${success} 个）`, 'success');
      } else {
        toast(`更新完成：成功 ${success} 个，失败 ${failures.length} 个（${failures[0]}${failures.length > 1 ? ' 等' : ''}）`, 'error');
      }
    } finally {
      setUpdatingAll(false);
    }
  };

  const testProviderProxy = async (providerName: string, proxyName: string) => {
    const key = `test:${proxyName}`;
    setBusyKey(key, true);
    try {
      const url = encodeURIComponent('https://www.gstatic.com/generate_204');
      const result = await api.get<{ delay: number }>(
        `/providers/proxies/${encodeURIComponent(providerName)}/${encodeURIComponent(proxyName)}/healthcheck?url=${url}&timeout=5000`,
      );
      toast(`${proxyName}：${formatDelay(result.delay)}`, 'success');
      poll.refresh();
    } catch (err) {
      toast(`${proxyName} 测速失败：${(err as Error).message}`, 'error');
    } finally {
      setBusyKey(key, false);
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
              placeholder={tab === 'proxy' ? '搜索 Provider 或节点…' : '搜索规则 Provider…'}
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
        <label className="check-row">
          <input type="checkbox" checked={showCompatible} onChange={(event) => setShowCompatible(event.target.checked)} />
          <span>显示 Compatible 内置 Provider（每个代理组会生成一个）</span>
        </label>
      )}

      {poll.loading && !poll.data ? (
        <Card>
          <div className="center-loading">
            <Spinner size={22} /> 正在加载 Provider…
          </div>
        </Card>
      ) : tab === 'proxy' ? (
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
                        </div>
                      </div>
                    </div>
                    <div className="provider-actions">
                      {provider.vehicleType !== 'Compatible' && (
                        <>
                          <button
                            type="button"
                            className="btn btn-secondary btn-sm"
                            disabled={!!busy[`update:${provider.name}`] || updatingAll}
                            onClick={() => void updateProvider(provider.name, 'proxy')}
                          >
                            {busy[`update:${provider.name}`] ? <Spinner size={14} /> : <RefreshCw size={14} />}
                            更新
                          </button>
                          <button
                            type="button"
                            className="btn btn-secondary btn-sm"
                            disabled={!!busy[`hc:${provider.name}`] || updatingAll}
                            onClick={() => void healthCheck(provider.name)}
                          >
                            {busy[`hc:${provider.name}`] ? <Spinner size={14} /> : <HeartPulse size={14} />}
                            健康检查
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
                          {sub.expire > 0 && <span>到期：{formatDateTime(new Date(sub.expire * 1000).toISOString())}</span>}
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
                            return (
                              <div key={proxy.name} className="provider-proxy-row">
                                <span className={classNames('dot', proxy.alive === false ? 'dot-red' : 'dot-green')} />
                                <span className="provider-proxy-name">{proxy.name}</span>
                                <Badge>{proxy.type}</Badge>
                                <span className={classNames('delay-pill', `delay-${delayLevel(delay)}`)}>{formatDelay(delay)}</span>
                                <button
                                  type="button"
                                  className="btn btn-ghost btn-xs"
                                  disabled={!!busy[`test:${proxy.name}`]}
                                  onClick={() => void testProviderProxy(provider.name, proxy.name)}
                                >
                                  {busy[`test:${proxy.name}`] ? <Spinner size={12} /> : '测速'}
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
                        </div>
                      </div>
                    </div>
                    <div className="provider-actions">
                      {provider.vehicleType !== 'Inline' && (
                        <button
                          type="button"
                          className="btn btn-secondary btn-sm"
                          disabled={!!busy[`update:${provider.name}`] || updatingAll}
                          onClick={() => void updateProvider(provider.name, 'rule')}
                        >
                          {busy[`update:${provider.name}`] ? <Spinner size={14} /> : <RefreshCw size={14} />}
                          更新
                        </button>
                      )}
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
    </div>
  );
}
