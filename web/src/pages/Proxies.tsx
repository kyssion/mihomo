import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Check,
  ChevronDown,
  ChevronRight,
  Gauge,
  Info,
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
import { useLocalStorage, usePoll } from '../lib/hooks';
import { getHashQueryParam } from '../lib/navigation';
import {
  classNames,
  delayLevel,
  formatDateTime,
  formatDelay,
  isGroupType,
  isSelectableGroup,
  lastDelay,
  parseIntegerField,
} from '../lib/format';
import { useApp } from '../context/AppContext';
import { Badge, Card, EmptyState, Field, Modal, Spinner } from '../components/ui';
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
  const [search, setSearch] = useState(() => getHashQueryParam('search'));
  const [proxySearch, setProxySearch] = useState(() => getHashQueryParam('search'));
  const [showHidden, setShowHidden] = useState(false);
  const [showAllProxies, setShowAllProxies] = useState(() => !!getHashQueryParam('search'));
  const [delays, setDelays] = useState<Record<string, number>>({});
  const [localNow, setLocalNow] = useState<Record<string, string>>({});
  const [testing, setTesting] = useState<Record<string, boolean>>({});
  const [testingAll, setTestingAll] = useState(false);
  const [showTestSettings, setShowTestSettings] = useState(false);
  const [detailName, setDetailName] = useState<string | null>(null);
  const [testUrl, setTestUrl] = useLocalStorage<string>('mihomo.testUrl', '');
  const [testTimeout, setTestTimeout] = useLocalStorage<string>('mihomo.testTimeout', '5000');
  const [testExpected, setTestExpected] = useLocalStorage<string>('mihomo.testExpected', '');
  const [closeOnSwitch, setCloseOnSwitch] = useLocalStorage<boolean>('mihomo.closeConnectionsOnSwitch', true);

  useEffect(() => {
    const onHashChange = () => {
      const query = getHashQueryParam('search');
      setSearch(query);
      setProxySearch(query);
      if (query) setShowAllProxies(true);
    };
    window.addEventListener('hashchange', onHashChange);
    return () => window.removeEventListener('hashchange', onHashChange);
  }, []);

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

  useEffect(() => {
    setLocalNow((prev) => {
      let changed = false;
      const next = { ...prev };
      for (const [groupName, selected] of Object.entries(prev)) {
        const group = proxiesMap[groupName];
        if (!group || group.now === selected) {
          delete next[groupName];
          changed = true;
        }
      }
      return changed ? next : prev;
    });
  }, [proxiesMap]);

  useEffect(() => {
    setDelays((prev) => {
      let changed = false;
      const next = { ...prev };
      for (const [name, delay] of Object.entries(prev)) {
        const proxy = lookup.get(name);
        if (!proxy || lastDelay(proxy) === delay) {
          delete next[name];
          changed = true;
        }
      }
      return changed ? next : prev;
    });
  }, [lookup]);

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

  const closeGroupConnections = async (groupName: string): Promise<boolean> => {
    if (!closeOnSwitch) return false;
    try {
      await api.delete(`/connections?proxy=${encodeURIComponent(groupName)}`);
      return true;
    } catch {
      // Failure to close old connections must not undo a successful switch.
      return false;
    }
  };

  const selectProxy = async (group: Proxy, name: string) => {
    if (!isSelectableGroup(group.type)) return;
    if ((localNow[group.name] ?? group.now) === name) return;
    const previous = localNow[group.name] ?? group.now ?? '';
    setLocalNow((prev) => ({ ...prev, [group.name]: name }));
    try {
      await api.put(proxyPath(group.name), { name });
      const closed = await closeGroupConnections(group.name);
      toast(
        closed
          ? `已切换 ${group.name} → ${name}，已断开该组旧连接`
          : `已切换 ${group.name} → ${name}`,
        'success',
      );
      poll.refresh();
    } catch (err) {
      setLocalNow((prev) => ({ ...prev, [group.name]: previous }));
      toast((err as Error).message || '切换失败', 'error');
    }
  };

  const testOptions = useMemo(() => {
    const customUrl = testUrl.trim();
    let timeout = 5000;
    let timeoutError = '';
    if (testTimeout.trim()) {
      try {
        timeout = parseIntegerField('测速超时', testTimeout, 100, 3600000);
      } catch (err) {
        timeoutError = (err as Error).message;
      }
    }
    const expected = testExpected.trim();
    return { customUrl, timeout, timeoutError, expected };
  }, [testUrl, testTimeout, testExpected]);

  const delayQuery = (url: string, extra = '') => {
    const expected = testOptions.expected ? `&expected=${encodeURIComponent(testOptions.expected)}` : '';
    return `url=${encodeURIComponent(url)}&timeout=${testOptions.timeout}${expected}${extra}`;
  };

  const testProxy = async (name: string, url?: string, silent = false) => {
    if (testOptions.timeoutError) {
      if (!silent) toast(testOptions.timeoutError, 'error');
      return;
    }
    const key = `proxy:${name}`;
    setTesting((prev) => ({ ...prev, [key]: true }));
    try {
      const targetUrl = url || testOptions.customUrl || DEFAULT_TEST_URL;
      const result = await api.get<{ delay: number }>(`${proxyPath(name)}/delay?${delayQuery(targetUrl)}`);
      setDelays((prev) => ({ ...prev, [name]: result.delay ?? 0 }));
      if (!silent) toast(`${name}：${formatDelay(result.delay)}`, 'success');
      poll.refresh();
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
    if (testOptions.timeoutError) {
      if (!silent) toast(testOptions.timeoutError, 'error');
      return false;
    }
    const key = `group:${group.name}`;
    const url = testOptions.customUrl || group.testUrl || DEFAULT_TEST_URL;
    setTesting((prev) => ({ ...prev, [key]: true }));
    try {
      const result = await api.get<GroupDelayResult>(
        `/group/${encodeURIComponent(group.name)}/delay?${delayQuery(url, '&keep-fixed=true')}`,
      );
      setDelays((prev) => {
        const next = { ...prev };
        for (const name of group.all ?? []) {
          next[name] = result?.[name] ?? 0;
        }
        return next;
      });
      if (!silent) toast(`${group.name} 测速完成`, 'success');
      poll.refresh();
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
    if (testOptions.timeoutError) {
      toast(testOptions.timeoutError, 'error');
      return;
    }
    setTestingAll(true);
    let success = 0;
    let failed = 0;
    for (const group of groups) {
      if (await testGroup(group, true)) success++;
      else failed++;
    }
    setTestingAll(false);
    if (failed === 0) {
      toast(`所有代理组测速完成（${success} 个）`, 'success');
    } else {
      toast(`测速完成：成功 ${success} 个，失败 ${failed} 个`, 'error');
    }
  };

  const selectedGroupCount = groups.length;
  const detailProxy = detailName ? lookup.get(detailName) : undefined;
  const detailHistory = useMemo(
    () => [...(detailProxy?.history ?? [])].reverse(),
    [detailProxy],
  );
  const detailMaxDelay = Math.max(
    1,
    ...detailHistory.map((item) => (item.delay > 0 ? item.delay : 0)),
  );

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
          <label className="check-row" title="切换后断开仍走该代理组的旧连接，让新连接立即使用新节点">
            <input
              type="checkbox"
              checked={closeOnSwitch}
              onChange={(event) => setCloseOnSwitch(event.target.checked)}
            />
            <span>切换后断开旧连接</span>
          </label>
          <label className="check-row">
            <input type="checkbox" checked={showHidden} onChange={(event) => setShowHidden(event.target.checked)} />
            <span>显示隐藏组</span>
          </label>
          <button
            type="button"
            className="btn btn-ghost btn-sm"
            onClick={() => setShowTestSettings((value) => !value)}
          >
            {showTestSettings ? <ChevronDown size={14} /> : <ChevronRight size={14} />}
            测速设置
          </button>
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

      {showTestSettings && (
        <Card className="test-settings-card">
          <div className="test-settings-grid">
            <Field label="自定义测速 URL" hint={`留空使用默认地址：${DEFAULT_TEST_URL}`}>
              <input
                className="input mono"
                value={testUrl}
                onChange={(event) => setTestUrl(event.target.value)}
                placeholder={DEFAULT_TEST_URL}
              />
            </Field>
            <Field
              label="超时（毫秒）"
              hint={testOptions.timeoutError || '默认 5000ms，范围 100-3600000ms'}
            >
              <input
                className={classNames('input', testOptions.timeoutError && 'input-error')}
                inputMode="numeric"
                value={testTimeout}
                onChange={(event) => setTestTimeout(event.target.value)}
                placeholder="5000"
              />
            </Field>
            <Field label="期望状态码" hint="留空表示任意，例如 200-299 或 204">
              <input
                className="input mono"
                value={testExpected}
                onChange={(event) => setTestExpected(event.target.value)}
                placeholder="留空任意"
              />
            </Field>
          </div>
        </Card>
      )}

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
                          const closed = await closeGroupConnections(group.name);
                          setLocalNow((prev) => {
                            const next = { ...prev };
                            delete next[group.name];
                            return next;
                          });
                          toast(
                            closed ? `已取消固定 ${group.name}，已断开该组旧连接` : `已取消固定 ${group.name}`,
                            'success',
                          );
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
                              onClick={() => setDetailName(proxy.name)}
                            >
                              <Info size={13} />
                              详情
                            </button>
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

      <Modal
        open={detailName !== null}
        title={`节点详情${detailProxy ? `：${detailProxy.name}` : ''}`}
        onClose={() => setDetailName(null)}
        width={720}
        footer={
          <div className="modal-foot-actions">
            {detailProxy && (
              <button
                type="button"
                className="btn btn-secondary"
                disabled={!!testing[`proxy:${detailProxy.name}`]}
                onClick={() => void testProxy(detailProxy.name)}
              >
                {testing[`proxy:${detailProxy.name}`] ? <Spinner size={14} /> : <Timer size={14} />}
                使用当前设置测速
              </button>
            )}
            <button type="button" className="btn btn-ghost" onClick={() => setDetailName(null)}>
              关闭
            </button>
          </div>
        }
      >
        {!detailProxy ? (
          <div className="muted">节点不存在或配置已更新。</div>
        ) : (
          <div className="proxy-detail">
            <div className="info-grid">
              <div className="info-cell">
                <span>状态</span>
                <strong>
                  <span className={classNames('dot', detailProxy.alive === false ? 'dot-red' : 'dot-green')} />{' '}
                  {detailProxy.alive === false ? '不可用' : '可用'}
                </strong>
              </div>
              <div className="info-cell">
                <span>类型</span>
                <strong>{detailProxy.type || '—'}</strong>
              </div>
              <div className="info-cell">
                <span>地址</span>
                <strong className="mono">{detailProxy.addr || (detailProxy.server ? `${detailProxy.server}:${detailProxy.port ?? ''}` : '—')}</strong>
              </div>
              <div className="info-cell">
                <span>Provider</span>
                <strong>{detailProxy['provider-name'] || '—'}</strong>
              </div>
              <div className="info-cell">
                <span>当前延迟</span>
                <strong>
                  <span className={classNames('delay-pill', `delay-${delayLevel(getProxyDelay(detailProxy.name))}`)}>
                    {formatDelay(getProxyDelay(detailProxy.name))}
                  </span>
                </strong>
              </div>
              <div className="info-cell">
                <span>出口接口 / 路由标记</span>
                <strong className="mono">
                  {detailProxy.interface || '—'}
                  {detailProxy['routing-mark'] !== undefined ? ` / ${detailProxy['routing-mark']}` : ''}
                </strong>
              </div>
              <div className="info-cell">
                <span>启动器代理 (dialer-proxy)</span>
                <strong>{detailProxy['dialer-proxy'] || '—'}</strong>
              </div>
              <div className="info-cell">
                <span>特性</span>
                <div className="flag-row">
                  {[
                    detailProxy.udp && 'UDP',
                    detailProxy.uot && 'UOT',
                    detailProxy.xudp && 'XUDP',
                    detailProxy.tfo && 'TFO',
                    detailProxy.mptcp && 'MPTCP',
                    detailProxy.smux && 'SMUX',
                  ]
                    .filter(Boolean)
                    .map((flag) => (
                      <Badge key={String(flag)}>{String(flag)}</Badge>
                    ))}
                  {!detailProxy.udp && !detailProxy.uot && !detailProxy.xudp && !detailProxy.tfo && !detailProxy.mptcp && !detailProxy.smux && (
                    <span className="muted">—</span>
                  )}
                </div>
              </div>
            </div>

            <div className="proxy-history-section">
              <h4>最近测速记录</h4>
              {detailHistory.length === 0 ? (
                <div className="muted">暂无测速记录，点击「使用当前设置测速」可立即生成记录。</div>
              ) : (
                <div className="latency-history-list">
                  {detailHistory.map((item, index) => (
                    <div className="latency-history-row" key={`${item.time}-${index}`}>
                      <span className="latency-history-time">{formatDateTime(item.time)}</span>
                      <div className="latency-history-bar-wrap">
                        <div
                          className={classNames('latency-history-bar', `delay-bg-${delayLevel(item.delay > 0 ? item.delay : 0)}`)}
                          style={{
                            width: `${item.delay > 0 ? Math.max(4, Math.min(100, (item.delay / detailMaxDelay) * 100)) : 4}%`,
                          }}
                        />
                      </div>
                      <span className={classNames('delay-pill', `delay-${delayLevel(item.delay > 0 ? item.delay : 0)}`)}>
                        {formatDelay(item.delay)}
                      </span>
                    </div>
                  ))}
                </div>
              )}
            </div>

            {Object.entries(detailProxy.extra ?? {}).length > 0 && (
              <div className="proxy-history-section">
                <h4>按测试 URL 的历史</h4>
                <div className="latency-extra-list">
                  {Object.entries(detailProxy.extra ?? {}).map(([url, state]) => (
                    <div className="latency-extra-item" key={url}>
                      <div className="latency-extra-url mono" title={url}>
                        {url}
                      </div>
                      <div className="latency-extra-values">
                        <span className={classNames('dot', state.alive ? 'dot-green' : 'dot-red')} />
                        <span className="muted">{state.alive ? '可用' : '不可用'}</span>
                        <span className="mono">
                          {[...(state.history ?? [])]
                            .reverse()
                            .slice(0, 5)
                            .map((item) => formatDelay(item.delay))
                            .join(' · ') || '暂无记录'}
                        </span>
                      </div>
                    </div>
                  ))}
                </div>
              </div>
            )}

            <details className="proxy-raw-details">
              <summary>原始节点数据</summary>
              <pre className="code-block">{JSON.stringify(detailProxy, null, 2)}</pre>
            </details>
          </div>
        )}
      </Modal>
    </div>
  );
}
