import { useCallback, useMemo, useState } from 'react';
import {
  Check,
  ChevronDown,
  ChevronRight,
  Gauge,
  LifeBuoy,
  ListChecks,
  Pin,
  RefreshCw,
  Search,
  Shuffle,
  Timer,
  Waypoints,
} from 'lucide-react';
import { api, proxyPath } from '../lib/api';
import { usePoll } from '../lib/hooks';
import {
  classNames,
  delayLevel,
  formatDelay,
  isGroupType,
  isSelectableGroup,
  lastDelay,
} from '../lib/format';
import { useApp } from '../context/AppContext';
import { Badge, Card, EmptyState, Spinner } from '../components/ui';
import { CurrentSelectionBar } from '../components/CurrentSelectionBar';
import type { GroupDelayResult, Proxy, ProxyProvider } from '../types';

const DEFAULT_TEST_URL = 'https://www.gstatic.com/generate_204';

interface ProxyData {
  proxies: Record<string, Proxy>;
  providers: Record<string, ProxyProvider>;
}

const GROUP_META: Record<string, { label: string; icon: typeof ListChecks; tone: 'accent' | 'info' | 'success' | 'warning' }> = {
  Selector: { label: '手动选择', icon: ListChecks, tone: 'accent' },
  URLTest: { label: '自动测速', icon: Gauge, tone: 'success' },
  Fallback: { label: '故障转移', icon: LifeBuoy, tone: 'warning' },
  LoadBalance: { label: '负载均衡', icon: Shuffle, tone: 'info' },
};

export function ProxiesPage() {
  const { toast } = useApp();
  const [search, setSearch] = useState('');
  const [proxySearch, setProxySearch] = useState('');
  const [showHidden, setShowHidden] = useState(false);
  const [showAllProxies, setShowAllProxies] = useState(false);
  const [delays, setDelays] = useState<Record<string, number>>({});
  const [localNow, setLocalNow] = useState<Record<string, string>>({});
  const [testing, setTesting] = useState<Record<string, boolean>>({});
  const [testingAll, setTestingAll] = useState(false);

  const poll = usePoll<ProxyData>(async () => {
    const [proxyRes, providerRes] = await Promise.all([
      api.get<{ proxies: Record<string, Proxy> }>('/proxies'),
      api.get<{ providers: Record<string, ProxyProvider> }>('/providers/proxies'),
    ]);
    return { proxies: proxyRes.proxies ?? {}, providers: providerRes.providers ?? {} };
  }, 10000);

  const proxiesMap = poll.data?.proxies ?? {};
  const providersMap = poll.data?.providers ?? {};

  const lookup = useMemo(() => {
    const map = new Map<string, Proxy>();
    for (const proxy of Object.values(proxiesMap)) map.set(proxy.name, proxy);
    for (const provider of Object.values(providersMap)) {
      for (const proxy of provider.proxies ?? []) {
        if (!map.has(proxy.name)) map.set(proxy.name, proxy);
      }
    }
    return map;
  }, [proxiesMap, providersMap]);

  const groups = useMemo(() => {
    const list = Object.values(proxiesMap).filter((proxy) => isGroupType(proxy.type) && (showHidden || !proxy.hidden));
    list.sort((a, b) => {
      if (a.name === 'GLOBAL') return 1;
      if (b.name === 'GLOBAL') return -1;
      return a.name.localeCompare(b.name, 'zh-CN');
    });
    const keyword = search.trim().toLowerCase();
    if (!keyword) return list;
    return list.filter(
      (group) =>
        group.name.toLowerCase().includes(keyword) ||
        (group.all ?? []).some((name) => name.toLowerCase().includes(keyword)),
    );
  }, [proxiesMap, search, showHidden]);

  const leafProxies = useMemo(() => {
    const keyword = proxySearch.trim().toLowerCase();
    return Array.from(lookup.values())
      .filter((proxy) => !isGroupType(proxy.type))
      .filter((proxy) => {
        if (!keyword) return true;
        return (
          proxy.name.toLowerCase().includes(keyword) ||
          proxy.type.toLowerCase().includes(keyword) ||
          (proxy['provider-name'] ?? '').toLowerCase().includes(keyword)
        );
      })
      .sort((a, b) => a.name.localeCompare(b.name, 'zh-CN'));
  }, [lookup, proxySearch]);

  const getProxyDelay = useCallback(
    (name: string): number | null => {
      if (Object.prototype.hasOwnProperty.call(delays, name)) return delays[name];
      return lastDelay(lookup.get(name));
    },
    [delays, lookup],
  );

  const selectProxy = async (group: Proxy, name: string) => {
    if (!isSelectableGroup(group.type)) return;
    if ((localNow[group.name] ?? group.now) === name) return;
    const previous = localNow[group.name] ?? group.now ?? '';
    setLocalNow((prev) => ({ ...prev, [group.name]: name }));
    try {
      await api.put(proxyPath(group.name), { name });
      toast(`已切换 ${group.name} → ${name}`, 'success');
      poll.refresh();
    } catch (err) {
      setLocalNow((prev) => ({ ...prev, [group.name]: previous }));
      toast((err as Error).message || '切换失败', 'error');
    }
  };

  const testProxy = async (name: string, url = DEFAULT_TEST_URL, silent = false) => {
    const key = `proxy:${name}`;
    setTesting((prev) => ({ ...prev, [key]: true }));
    try {
      const result = await api.get<{ delay: number }>(
        `${proxyPath(name)}/delay?url=${encodeURIComponent(url)}&timeout=5000`,
      );
      setDelays((prev) => ({ ...prev, [name]: result.delay ?? 0 }));
      if (!silent) toast(`${name}：${formatDelay(result.delay)}`, 'success');
    } catch (err) {
      setDelays((prev) => ({ ...prev, [name]: 0 }));
      if (!silent) toast(`${name} 测速失败：${(err as Error).message}`, 'error');
    } finally {
      setTesting((prev) => {
        const next = { ...prev };
        delete next[key];
        return next;
      });
    }
  };

  const testGroup = async (group: Proxy, silent = false) => {
    const key = `group:${group.name}`;
    const url = group.testUrl || DEFAULT_TEST_URL;
    setTesting((prev) => ({ ...prev, [key]: true }));
    try {
      const result = await api.get<GroupDelayResult>(
        `/group/${encodeURIComponent(group.name)}/delay?url=${encodeURIComponent(url)}&timeout=5000&keep-fixed=true`,
      );
      setDelays((prev) => {
        const next = { ...prev };
        for (const name of group.all ?? []) {
          next[name] = result?.[name] ?? 0;
        }
        return next;
      });
      if (!silent) toast(`${group.name} 测速完成`, 'success');
      return true;
    } catch (err) {
      if (!silent) toast(`${group.name} 测速失败：${(err as Error).message}`, 'error');
      return false;
    } finally {
      setTesting((prev) => {
        const next = { ...prev };
        delete next[key];
        return next;
      });
    }
  };

  const testAllGroups = async () => {
    setTestingAll(true);
    for (const group of groups) {
      await testGroup(group, true);
    }
    setTestingAll(false);
    toast('所有代理组测速完成', 'success');
  };

  const selectedGroupCount = groups.length;

  return (
    <div className="page-stack">
      <CurrentSelectionBar />

      <div className="toolbar">
        <div className="search-box">
          <Search size={16} />
          <input
            value={search}
            onChange={(event) => setSearch(event.target.value)}
            placeholder="搜索代理组或节点名称…"
          />
        </div>
        <div className="toolbar-actions">
          <label className="check-row">
            <input type="checkbox" checked={showHidden} onChange={(event) => setShowHidden(event.target.checked)} />
            <span>显示隐藏组</span>
          </label>
          <button type="button" className="btn btn-secondary" onClick={() => poll.refresh()} disabled={poll.refreshing}>
            {poll.refreshing ? <Spinner /> : <RefreshCw size={15} />}
            刷新
          </button>
          <button
            type="button"
            className="btn btn-primary"
            onClick={() => void testAllGroups()}
            disabled={testingAll || groups.length === 0}
          >
            {testingAll ? <Spinner /> : <Timer size={15} />}
            全部测速
          </button>
        </div>
      </div>

      {poll.error && !poll.data && (
        <Card>
          <EmptyState title="加载代理列表失败" description={poll.error.message} />
        </Card>
      )}

      {poll.loading && !poll.data && (
        <Card>
          <div className="center-loading">
            <Spinner size={22} /> 正在加载代理信息…
          </div>
        </Card>
      )}

      {poll.data && groups.length === 0 && (
        <Card>
          <EmptyState icon={<Waypoints size={22} />} title="没有找到代理组" description="请检查配置中的 proxy-groups 设置。" />
        </Card>
      )}

      <div className="group-list">
        {groups.map((group) => {
          const meta = GROUP_META[group.type] ?? GROUP_META.Selector;
          const Icon = meta.icon;
          const current = localNow[group.name] ?? group.now ?? '';
          const selectable = isSelectableGroup(group.type);
          const isTesting = !!testing[`group:${group.name}`];
          const currentDelay = current ? getProxyDelay(current) : null;
          const members = group.all ?? [];
          return (
            <Card key={group.name} className="group-card" padded={false}>
              <div className="group-head">
                <div className="group-title-wrap">
                  <span className={classNames('group-icon', `group-icon-${meta.tone}`)}>
                    <Icon size={19} />
                  </span>
                  <div className="group-title-text">
                    <div className="group-name-row">
                      <h2>{group.name}</h2>
                      <Badge tone={meta.tone}>{meta.label}</Badge>
                      {group.hidden && <Badge>隐藏</Badge>}
                      {group.fixed && (
                        <span className="fixed-pin" title={`已固定选择：${group.fixed}`}>
                          <Pin size={12} /> {group.fixed}
                        </span>
                      )}
                    </div>
                    <div className="group-sub">
                      <span>
                        当前：
                        <strong>{current || '—'}</strong>
                      </span>
                      {current && (
                        <span className={classNames('delay-pill', `delay-${delayLevel(currentDelay)}`)}>
                          {formatDelay(currentDelay)}
                        </span>
                      )}
                      <span className="muted">{members.length} 个节点</span>
                    </div>
                  </div>
                </div>
                <div className="group-actions">
                  {selectable && group.type !== 'Selector' && group.fixed && (
                    <button
                      type="button"
                      className="btn btn-ghost btn-sm"
                      onClick={() => void (async () => {
                        try {
                          await api.delete(proxyPath(group.name));
                          setLocalNow((prev) => {
                            const next = { ...prev };
                            delete next[group.name];
                            return next;
                          });
                          toast(`已取消固定 ${group.name}`, 'success');
                          poll.refresh();
                        } catch (err) {
                          toast((err as Error).message || '取消固定失败', 'error');
                        }
                      })()}
                    >
                      取消固定
                    </button>
                  )}
                  <button
                    type="button"
                    className="btn btn-secondary btn-sm"
                    disabled={isTesting}
                    onClick={() => void testGroup(group)}
                  >
                    {isTesting ? <Spinner size={14} /> : <Timer size={14} />}
                    测速
                  </button>
                </div>
              </div>

              <div className="group-body">
                {members.length === 0 ? (
                  <div className="muted group-empty">该代理组暂无可用节点</div>
                ) : (
                  <div className="proxy-grid">
                    {members.map((name) => {
                      const proxy = lookup.get(name);
                      const delay = getProxyDelay(name);
                      const active = current === name;
                      const alive = proxy?.alive !== false;
                      const type = proxy?.type ?? '';
                      return (
                        <button
                          key={name}
                          type="button"
                          className={classNames('proxy-chip', active && 'active', !selectable && 'readonly')}
                          onClick={() => void selectProxy(group, name)}
                          disabled={!selectable || active}
                          title={selectable ? `切换到 ${name}` : name}
                        >
                          <span className={classNames('dot', alive ? 'dot-green' : 'dot-red')} />
                          <span className="proxy-chip-name">{name}</span>
                          {type && <span className="proxy-chip-type">{type}</span>}
                          {active && <Check size={14} className="proxy-chip-check" />}
                          <span className={classNames('delay-pill', `delay-${delayLevel(delay)}`)}>
                            {formatDelay(delay)}
                          </span>
                        </button>
                      );
                    })}
                  </div>
                )}
              </div>
            </Card>
          );
        })}
      </div>

      {poll.data && (
        <Card
          className="all-proxies-card"
          title={`全部节点 (${lookup.size - Object.values(proxiesMap).filter((p) => isGroupType(p.type)).length})`}
          subtitle="包含配置文件与订阅 Provider 中的全部叶子节点"
          actions={
            <button type="button" className="btn btn-ghost btn-sm" onClick={() => setShowAllProxies((v) => !v)}>
              {showAllProxies ? <ChevronDown size={15} /> : <ChevronRight size={15} />}
              {showAllProxies ? '收起' : '展开'}
            </button>
          }
        >
          {showAllProxies && (
            <>
              <div className="search-box search-box-full">
                <Search size={16} />
                <input
                  value={proxySearch}
                  onChange={(event) => setProxySearch(event.target.value)}
                  placeholder="按节点名、类型或 Provider 筛选…"
                />
              </div>
              <div className="proxy-table-wrap">
                <table className="data-table">
                  <thead>
                    <tr>
                      <th>状态</th>
                      <th>名称</th>
                      <th>类型</th>
                      <th>Provider</th>
                      <th>协议</th>
                      <th>延迟</th>
                      <th />
                    </tr>
                  </thead>
                  <tbody>
                    {leafProxies.map((proxy) => {
                      const delay = getProxyDelay(proxy.name);
                      const isTesting = !!testing[`proxy:${proxy.name}`];
                      const flags = [
                        proxy.udp && 'UDP',
                        proxy.uot && 'UOT',
                        proxy.xudp && 'XUDP',
                        proxy.tfo && 'TFO',
                        proxy.mptcp && 'MPTCP',
                        proxy.smux && 'SMUX',
                      ].filter(Boolean) as string[];
                      return (
                        <tr key={proxy.name} className={proxy.alive === false ? 'row-dim' : undefined}>
                          <td>
                            <span className={classNames('dot', proxy.alive === false ? 'dot-red' : 'dot-green')} />
                          </td>
                          <td className="cell-name">{proxy.name}</td>
                          <td>
                            <Badge>{proxy.type}</Badge>
                          </td>
                          <td className="muted">{proxy['provider-name'] || '—'}</td>
                          <td>
                            <div className="flag-row">
                              {flags.length ? flags.map((flag) => <Badge key={flag}>{flag}</Badge>) : <span className="muted">—</span>}
                            </div>
                          </td>
                          <td>
                            <span className={classNames('delay-pill', `delay-${delayLevel(delay)}`)}>
                              {formatDelay(delay)}
                            </span>
                          </td>
                          <td className="cell-action">
                            <button
                              type="button"
                              className="btn btn-ghost btn-xs"
                              disabled={isTesting}
                              onClick={() => void testProxy(proxy.name)}
                            >
                              {isTesting ? <Spinner size={12} /> : <Timer size={13} />}
                              测速
                            </button>
                          </td>
                        </tr>
                      );
                    })}
                    {leafProxies.length === 0 && (
                      <tr>
                        <td colSpan={7}>
                          <div className="table-empty">没有匹配的节点</div>
                        </td>
                      </tr>
                    )}
                  </tbody>
                </table>
              </div>
            </>
          )}
        </Card>
      )}

      <div className="list-foot muted">
        共 {selectedGroupCount} 个代理组 · 数据每 10 秒自动刷新
      </div>
    </div>
  );
}
