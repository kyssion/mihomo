import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import {
  ArrowDownToLine,
  ArrowUpFromLine,
  ExternalLink,
  History,
  Info,
  Network,
  RefreshCw,
  Search,
  Trash2,
  XCircle,
} from 'lucide-react';
import { api } from '../lib/api';
import { mergeFrame, type ConnectionFrame } from '../lib/streams';
import { useNow, usePoll, useWebSocket } from '../lib/hooks';
import { classNames, formatBytes, formatDateTime, formatDurationFrom, formatRate } from '../lib/format';
import { useApp } from '../context/AppContext';
import { Badge, Card, EmptyState, Modal, Spinner } from '../components/ui';
import { CurrentSelectionBar } from '../components/CurrentSelectionBar';
import type { ClosedConnection, ConnectionHistoryResponse, ConnectionsSnapshot, TrackerInfo } from '../types';

interface ConnectionRate {
  up: number;
  down: number;
}

interface FilterOption {
  value: string;
  label: string;
  count: number;
}

type QuickFilters = {
  proxy: string;
  rule: string;
  process: string;
  sourceIP: string;
};

const EMPTY_FILTERS: QuickFilters = { proxy: '', rule: '', process: '', sourceIP: '' };

function chainDisplay(chains: string[] | null | undefined): string {
  const parts = (chains ?? []).filter(Boolean);
  if (!parts.length) return '—';
  return [...parts].reverse().join(' → ');
}

function connectionRuleLabel(item: TrackerInfo): string {
  if (!item.rule) return '';
  return item.rulePayload ? `${item.rule}(${item.rulePayload})` : item.rule;
}

function connectionProcess(item: TrackerInfo): string {
  return item.metadata.process || item.metadata.processPath || '';
}

function DetailItem({ label, value, mono }: { label: string; value: ReactNode; mono?: boolean }) {
  return (
    <div className="detail-item">
      <span className="detail-label">{label}</span>
      <span className={classNames('detail-value', mono && 'mono')} title={typeof value === 'string' ? value : undefined}>
        {value}
      </span>
    </div>
  );
}

function JumpLink({ href, children, title }: { href: string; children: ReactNode; title?: string }) {
  return (
    <a className="detail-jump-link" href={href} title={title}>
      {children}
      <ExternalLink size={11} />
    </a>
  );
}

function ChainLinks({ chains, prefix }: { chains: string[] | null | undefined; prefix: string }) {
  const parts = (chains ?? []).filter(Boolean);
  if (!parts.length) return <>—</>;
  return (
    <span className="chain-link-list">
      {[...parts].reverse().map((part, index) => (
        <span key={`${part}-${index}`}>
          {index > 0 && <span className="muted"> → </span>}
          <JumpLink href={`${prefix}${encodeURIComponent(part)}`}>{part}</JumpLink>
        </span>
      ))}
    </span>
  );
}

function connectionSearchText(item: TrackerInfo): string {
  const meta = item.metadata;
  return [
    meta.host,
    meta.destinationIP,
    meta.remoteDestination,
    meta.sniffHost,
    meta.process,
    meta.processPath,
    meta.sourceIP,
    meta.type,
    meta.inboundName,
    item.rule,
    item.rulePayload,
    ...(item.chains ?? []),
    ...(item.providerChains ?? []),
  ]
    .filter(Boolean)
    .join(' ')
    .toLowerCase();
}

function buildOptions(connections: TrackerInfo[], iterate: (item: TrackerInfo) => string[]): FilterOption[] {
  const counts = new Map<string, number>();
  for (const item of connections) {
    const seen = new Set<string>();
    for (const value of iterate(item)) {
      if (!value || seen.has(value)) continue;
      seen.add(value);
      counts.set(value, (counts.get(value) ?? 0) + 1);
    }
  }
  return Array.from(counts.entries())
    .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0], 'zh-CN'))
    .map(([value, count]) => ({ value, label: value, count }));
}

function limitOptions(options: FilterOption[], active: string, limit = 8): FilterOption[] {
  const top = options.slice(0, limit);
  if (!active || top.some((option) => option.value === active)) {
    return top;
  }
  const activeOption = options.find((option) => option.value === active);
  return activeOption ? [...top, activeOption] : top;
}

function QuickFilterRow({
  label,
  options,
  value,
  onChange,
  allLabel = '全部',
  allCount,
}: {
  label: string;
  options: FilterOption[];
  value: string;
  onChange: (next: string) => void;
  allLabel?: string;
  allCount?: number;
}) {
  return (
    <div className="quick-filter-row">
      <span className="quick-filter-label">{label}</span>
      <div className="quick-filter-chips">
        <button type="button" className={classNames('chip-btn', !value && 'active')} onClick={() => onChange('')}>
          {allLabel}
          {allCount !== undefined && <span className="chip-count">{allCount}</span>}
        </button>
        {options.map((option) => (
          <button
            key={option.value}
            type="button"
            title={option.label}
            className={classNames('chip-btn', value === option.value && 'active')}
            onClick={() => onChange(value === option.value ? '' : option.value)}
          >
            <span className="chip-text">{option.label}</span>
            <span className="chip-count">{option.count}</span>
          </button>
        ))}
      </div>
    </div>
  );
}

export function ConnectionsPage() {
  const { toast } = useApp();
  const [wsSnapshot, setWsSnapshot] = useState<ConnectionsSnapshot | null>(null);
  const [search, setSearch] = useState('');
  const [network, setNetwork] = useState<'all' | 'tcp' | 'udp'>('all');
  const [filters, setFilters] = useState<QuickFilters>(EMPTY_FILTERS);
  const [sortBy, setSortBy] = useState<'start' | 'duration' | 'download' | 'upload' | 'rate'>('start');
  const [selected, setSelected] = useState<TrackerInfo | null>(null);
  const [confirmAll, setConfirmAll] = useState(false);
  const [confirmFiltered, setConfirmFiltered] = useState(false);
  const [closing, setClosing] = useState<string | null>(null);
  const [rates, setRates] = useState<Record<string, ConnectionRate>>({});
  const [historyOpen, setHistoryOpen] = useState(false);
  const [historyLoading, setHistoryLoading] = useState(false);
  const [historyError, setHistoryError] = useState('');
  const [history, setHistory] = useState<ClosedConnection[]>([]);
  const prevSamplesRef = useRef<{ items: TrackerInfo[]; byID: Map<string, TrackerInfo>; at: number } | null>(null);
  const [pollFallback, setPollFallback] = useState(false);
  const now = useNow(1000);

  const wsStatus = useWebSocket<ConnectionFrame>(
    '/connections?interval=1000&delta=true',
    useCallback((data) => setWsSnapshot((previous) => mergeFrame(previous, data)), []),
  );

  const streaming = wsStatus === 'open';
  useEffect(() => {
    if (streaming) {
      setPollFallback(false);
      return;
    }
    setWsSnapshot(null);
    // Give a new socket time to deliver its initial snapshot before doing
    // a second full fetch. Keep polling if the connection stalls or retries.
    const timer = window.setTimeout(() => setPollFallback(true), 1500);
    return () => window.clearTimeout(timer);
  }, [streaming]);

  const poll = usePoll<ConnectionsSnapshot>(
    () => api.get<ConnectionsSnapshot>('/connections'),
    pollFallback && !streaming ? 3000 : false,
  );

  const snapshot = streaming ? wsSnapshot ?? poll.data : poll.data;
  const connections = useMemo(() => snapshot?.connections ?? [], [snapshot]);

  useEffect(() => {
    const at = Date.now();
    const prev = prevSamplesRef.current;
    if (prev && prev.items === connections) {
      // An empty delta means all rates went to zero.
      prev.at = at;
      setRates({});
      return;
    }
    const dt = prev ? (at - prev.at) / 1000 : 0;
    const byID = new Map<string, TrackerInfo>();
    const nextRates: Record<string, ConnectionRate> = {};
    for (const item of connections) {
      const old = prev?.byID.get(item.id);
      if (old && old !== item && dt > 0.05) {
        nextRates[item.id] = {
          up: Math.max(0, (item.upload - old.upload) / dt),
          down: Math.max(0, (item.download - old.download) / dt),
        };
      }
      byID.set(item.id, item);
    }
    prevSamplesRef.current = { items: connections, byID, at };
    setRates(nextRates);
  }, [connections, snapshot]);

  const networkCounts = useMemo(() => {
    let tcp = 0;
    let udp = 0;
    for (const item of connections) {
      if (item.metadata.network === 'udp') udp++;
      else tcp++;
    }
    return { tcp, udp };
  }, [connections]);

  const proxyOptions = useMemo(
    () => limitOptions(buildOptions(connections, (item) => item.chains ?? []), filters.proxy),
    [connections, filters.proxy],
  );
  const ruleOptions = useMemo(
    () => limitOptions(buildOptions(connections, (item) => [connectionRuleLabel(item)]), filters.rule),
    [connections, filters.rule],
  );
  const processOptions = useMemo(
    () => limitOptions(buildOptions(connections, (item) => [connectionProcess(item)]), filters.process),
    [connections, filters.process],
  );
  const sourceOptions = useMemo(
    () => limitOptions(buildOptions(connections, (item) => [item.metadata.sourceIP]), filters.sourceIP),
    [connections, filters.sourceIP],
  );

  const sortRates = sortBy === 'rate' ? rates : null;
  const filtered = useMemo(() => {
    const keyword = search.trim().toLowerCase();
    const list = connections.filter((item) => {
      if (network !== 'all' && item.metadata.network !== network) return false;
      if (filters.proxy && !(item.chains ?? []).includes(filters.proxy)) return false;
      if (filters.rule && connectionRuleLabel(item) !== filters.rule) return false;
      if (filters.process && connectionProcess(item) !== filters.process) return false;
      if (filters.sourceIP && item.metadata.sourceIP !== filters.sourceIP) return false;
      if (keyword && !connectionSearchText(item).includes(keyword)) return false;
      return true;
    });
    const rateTotal = (item: TrackerInfo) => (sortRates?.[item.id]?.up ?? 0) + (sortRates?.[item.id]?.down ?? 0);
    if (sortBy === 'start' || sortBy === 'duration') {
      const times = new Map(list.map((item) => [item, Date.parse(item.start)]));
      const direction = sortBy === 'start' ? -1 : 1;
      return list.sort((a, b) => direction * (times.get(a)! - times.get(b)!));
    }
    return list.sort((a, b) => {
      if (sortBy === 'download') return b.download - a.download;
      if (sortBy === 'upload') return b.upload - a.upload;
      return rateTotal(b) - rateTotal(a);
    });
  }, [connections, network, filters, search, sortBy, sortRates]);

  const pageSize = 100;
  const [page, setPage] = useState(1);
  const pageCount = Math.max(1, Math.ceil(filtered.length / pageSize));
  const currentPage = Math.min(page, pageCount);
  const visible = filtered.slice((currentPage - 1) * pageSize, currentPage * pageSize);
  useEffect(() => setPage(1), [network, filters, search, sortBy]);
  useEffect(() => setPage((value) => Math.min(value, pageCount)), [pageCount]);

  const matchesProxyRule = useCallback(
    (item: TrackerInfo) => {
      if (filters.proxy && !(item.chains ?? []).includes(filters.proxy)) return false;
      if (filters.rule && connectionRuleLabel(item) !== filters.rule) return false;
      return true;
    },
    [filters.proxy, filters.rule],
  );

  const proxyRuleMatches = useMemo(
    () => (filters.proxy || filters.rule ? connections.filter((item) => matchesProxyRule(item)) : []),
    [connections, filters.proxy, filters.rule, matchesProxyRule],
  );

  const loadHistory = useCallback(async () => {
    setHistoryLoading(true);
    setHistoryError('');
    try {
      const res = await api.get<ConnectionHistoryResponse>('/connections/history?limit=200');
      setHistory(res.connections ?? []);
    } catch (err) {
      setHistoryError((err as Error).message || '加载连接历史失败');
    } finally {
      setHistoryLoading(false);
    }
  }, []);

  const openHistory = () => {
    setHistoryOpen(true);
    void loadHistory();
  };

  const closeOne = async (id: string) => {
    setClosing(id);
    try {
      await api.delete(`/connections/${encodeURIComponent(id)}`);
      poll.refresh();
      if (historyOpen) void loadHistory();
      setSelected((current) => (current?.id === id ? null : current));
      toast('已关闭连接', 'success');
    } catch (err) {
      toast((err as Error).message || '关闭连接失败', 'error');
    } finally {
      setClosing(null);
    }
  };

  const closeAll = async () => {
    setConfirmAll(false);
    setClosing('__all__');
    try {
      await api.delete('/connections');
      poll.refresh();
      if (historyOpen) void loadHistory();
      toast('已关闭全部连接', 'success');
    } catch (err) {
      toast((err as Error).message || '关闭全部连接失败', 'error');
    } finally {
      setClosing(null);
    }
  };

  const closeFiltered = async () => {
    setConfirmFiltered(false);
    if (!filters.proxy && !filters.rule) return;
    const params = new URLSearchParams();
    if (filters.proxy) params.set('proxy', filters.proxy);
    if (filters.rule) params.set('rule', filters.rule);
    setClosing('__filtered__');
    try {
      await api.delete(`/connections?${params.toString()}`);
      poll.refresh();
      if (historyOpen) void loadHistory();
      toast(`已关闭 ${proxyRuleMatches.length} 条匹配的代理/规则连接`, 'success');
    } catch (err) {
      toast((err as Error).message || '按条件关闭连接失败', 'error');
    } finally {
      setClosing(null);
    }
  };

  const clearFilters = () => {
    setSearch('');
    setNetwork('all');
    setFilters(EMPTY_FILTERS);
  };

  const hasActiveFilters = !!search.trim() || network !== 'all' || !!filters.proxy || !!filters.rule || !!filters.process || !!filters.sourceIP;
  const totalUpload = snapshot?.uploadTotal ?? 0;
  const totalDownload = snapshot?.downloadTotal ?? 0;
  const selectedRate = selected ? rates[selected.id] : undefined;
  const selectedRuleLabel = selected ? connectionRuleLabel(selected) : '';

  const filterSummary = [
    filters.proxy ? `代理 = ${filters.proxy}` : '',
    filters.rule ? `规则 = ${filters.rule}` : '',
  ]
    .filter(Boolean)
    .join('，');

  return (
    <div className="page-stack">
      <CurrentSelectionBar />

      <div className="stats-grid stats-grid-3">
        <div className="stat-card stat-card-compact">
          <div className="stat-icon stat-emerald">
            <Network size={19} />
          </div>
          <div className="stat-body">
            <span className="stat-label">活动连接</span>
            <strong className="stat-value">{connections.length}</strong>
          </div>
        </div>
        <div className="stat-card stat-card-compact">
          <div className="stat-icon stat-accent">
            <ArrowUpFromLine size={19} />
          </div>
          <div className="stat-body">
            <span className="stat-label">累计上传</span>
            <strong className="stat-value stat-value-sm">{formatBytes(totalUpload)}</strong>
          </div>
        </div>
        <div className="stat-card stat-card-compact">
          <div className="stat-icon stat-cyan">
            <ArrowDownToLine size={19} />
          </div>
          <div className="stat-body">
            <span className="stat-label">累计下载</span>
            <strong className="stat-value stat-value-sm">{formatBytes(totalDownload)}</strong>
          </div>
        </div>
      </div>

      <Card padded={false}>
        <div className="toolbar toolbar-padded">
          <div className="search-box">
            <Search size={16} />
            <input
              value={search}
              onChange={(event) => setSearch(event.target.value)}
              placeholder="搜索主机、IP、规则、进程或代理链…"
            />
          </div>
          <div className="toolbar-actions">
            <select className="select" value={sortBy} onChange={(event) => setSortBy(event.target.value as typeof sortBy)}>
              <option value="start">最新连接</option>
              <option value="duration">持续时间最长</option>
              <option value="download">下载量最大</option>
              <option value="upload">上传量最大</option>
              <option value="rate">实时速率最快</option>
            </select>
            {hasActiveFilters && (
              <button type="button" className="btn btn-ghost btn-sm" onClick={clearFilters}>
                清除筛选
              </button>
            )}
            <button type="button" className="btn btn-secondary" onClick={openHistory}>
              <History size={15} />
              最近关闭
            </button>
            <button
              type="button"
              className="btn btn-danger-ghost"
              onClick={() => setConfirmAll(true)}
              disabled={connections.length === 0 || closing !== null}
            >
              {closing === '__all__' ? <Spinner size={14} /> : <Trash2 size={15} />}
              关闭全部
            </button>
          </div>
        </div>

        <div className="quick-filter-panel">
          <QuickFilterRow
            label="网络类型"
            value={network === 'all' ? '' : network}
            allCount={connections.length}
            options={[
              { value: 'tcp', label: 'TCP', count: networkCounts.tcp },
              { value: 'udp', label: 'UDP', count: networkCounts.udp },
            ]}
            onChange={(next) => setNetwork((next || 'all') as 'all' | 'tcp' | 'udp')}
          />
          <QuickFilterRow
            label="代理"
            value={filters.proxy}
            options={proxyOptions}
            onChange={(next) => setFilters((prev) => ({ ...prev, proxy: next }))}
          />
          <QuickFilterRow
            label="规则"
            value={filters.rule}
            options={ruleOptions}
            onChange={(next) => setFilters((prev) => ({ ...prev, rule: next }))}
          />
          <QuickFilterRow
            label="进程"
            value={filters.process}
            options={processOptions}
            onChange={(next) => setFilters((prev) => ({ ...prev, process: next }))}
          />
          <QuickFilterRow
            label="来源 IP"
            value={filters.sourceIP}
            options={sourceOptions}
            onChange={(next) => setFilters((prev) => ({ ...prev, sourceIP: next }))}
          />
          {(filters.proxy || filters.rule) && (
            <div className="quick-filter-actions">
              <span className="muted">
                按 {filterSummary} 匹配到 <strong>{proxyRuleMatches.length}</strong> 条连接
              </span>
              <button
                type="button"
                className="btn btn-danger-ghost btn-sm"
                disabled={proxyRuleMatches.length === 0 || closing !== null}
                onClick={() => setConfirmFiltered(true)}
              >
                {closing === '__filtered__' ? <Spinner size={14} /> : <Trash2 size={14} />}
                关闭匹配连接
              </button>
            </div>
          )}
        </div>

        <div className="toolbar-status">
          <span className={wsStatus === 'open' ? 'dot dot-green' : 'dot dot-amber'} />
          <span className="muted">
            {streaming ? '实时推送中（1 秒间隔）' : pollFallback ? '轮询更新中（3 秒间隔）' : '连接中…'}
          </span>
          <span className="muted">· 匹配 {filtered.length} / {connections.length} 条</span>
          {pageCount > 1 && (
            <>
              <button type="button" className="btn btn-ghost btn-sm" disabled={currentPage === 1} onClick={() => setPage(currentPage - 1)}>上一页</button>
              <span className="muted">{currentPage} / {pageCount}</span>
              <button type="button" className="btn btn-ghost btn-sm" disabled={currentPage === pageCount} onClick={() => setPage(currentPage + 1)}>下一页</button>
            </>
          )}
          <span className="muted">· 实时速率基于相邻快照计算</span>
        </div>

        {!snapshot && !poll.error ? (
          <EmptyState title="正在获取连接…" />
        ) : connections.length === 0 ? (
          <EmptyState
            icon={<Network size={24} />}
            title="当前没有活动连接"
            description="通过 mihomo 的代理访问网络后，连接会出现在这里。"
          />
        ) : filtered.length === 0 ? (
          <EmptyState title="没有匹配的连接" description="尝试调整搜索关键词或快捷筛选条件。" />
        ) : (
          <div className="table-scroll">
            <table className="data-table connections-table">
              <thead>
                <tr>
                  <th>目标</th>
                  <th>网络 / 类型</th>
                  <th>规则</th>
                  <th>代理链</th>
                  <th>流量 / 实时速率</th>
                  <th>时长</th>
                  <th>来源</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {visible.map((item) => {
                  const meta = item.metadata;
                  const host = meta.host || meta.destinationIP || '—';
                  const rate = rates[item.id];
                  return (
                    <tr key={item.id}>
                      <td className="cell-target">
                        <div className="target-host mono">
                          {host}:{meta.destinationPort || '—'}
                        </div>
                        <div className="target-sub muted">
                          {meta.host && meta.destinationIP ? meta.destinationIP : null}
                          {meta.sniffHost ? ` · SNI: ${meta.sniffHost}` : ''}
                          {meta.remoteDestination && meta.remoteDestination !== host ? ` · 远端: ${meta.remoteDestination}` : ''}
                        </div>
                      </td>
                      <td>
                        <div className="flag-row">
                          <Badge tone={meta.network === 'udp' ? 'warning' : 'info'}>{String(meta.network || '').toUpperCase()}</Badge>
                          <Badge>{meta.type || '—'}</Badge>
                        </div>
                        {meta.inboundName && <div className="target-sub muted">入口: {meta.inboundName}</div>}
                      </td>
                      <td>
                        {item.rule ? (
                          <>
                            <Badge tone="accent">{item.rule}</Badge>
                            {item.rulePayload && <div className="target-sub mono muted">{item.rulePayload}</div>}
                          </>
                        ) : (
                          <span className="muted">—</span>
                        )}
                      </td>
                      <td>
                        <div className="chain-text">{chainDisplay(item.chains)}</div>
                        {meta.specialProxy && <div className="target-sub muted">强制代理: {meta.specialProxy}</div>}
                      </td>
                      <td>
                        <div className="traffic-cell">
                          <span className="up-text">↑ {formatBytes(item.upload)}</span>
                          <span className="down-text">↓ {formatBytes(item.download)}</span>
                        </div>
                        <div className="live-rate">
                          <span className="up-text">↑ {formatRate(rate?.up ?? 0)}</span>
                          <span className="down-text">↓ {formatRate(rate?.down ?? 0)}</span>
                        </div>
                      </td>
                      <td className="mono">{formatDurationFrom(item.start, now)}</td>
                      <td>
                        <div className="mono">
                          {meta.sourceIP}:{meta.sourcePort}
                        </div>
                        {(meta.process || meta.processPath) && (
                          <div className="target-sub muted" title={meta.processPath || meta.process}>
                            {meta.process || meta.processPath}
                            {meta.uid ? ` (uid=${meta.uid})` : ''}
                          </div>
                        )}
                        {meta.inboundUser && <div className="target-sub muted">用户: {meta.inboundUser}</div>}
                      </td>
                      <td className="cell-action">
                        <div className="action-buttons">
                          <button
                            type="button"
                            className="icon-btn"
                            title="查看连接详情"
                            onClick={() => setSelected(item)}
                          >
                            <Info size={16} />
                          </button>
                          <button
                            type="button"
                            className="icon-btn icon-btn-danger"
                            title="关闭此连接"
                            disabled={closing === item.id}
                            onClick={() => void closeOne(item.id)}
                          >
                            {closing === item.id ? <Spinner size={14} /> : <XCircle size={17} />}
                          </button>
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </Card>

      <Modal
        open={!!selected}
        title="连接详情"
        onClose={() => setSelected(null)}
        width={760}
        footer={
          <>
            <button
              type="button"
              className="btn btn-danger-ghost"
              disabled={!selected || closing === selected.id}
              onClick={() => selected && void closeOne(selected.id)}
            >
              <XCircle size={15} /> 关闭此连接
            </button>
            <button type="button" className="btn btn-secondary" onClick={() => setSelected(null)}>
              关闭
            </button>
          </>
        }
      >
        {selected && (
          <div className="connection-detail">
            <div className="connection-detail-grid">
              <DetailItem label="连接 ID" value={selected.id} mono />
              <DetailItem label="开始时间" value={formatDateTime(selected.start)} />
              <DetailItem label="持续时间" value={formatDurationFrom(selected.start, now)} />
              <DetailItem label="流量" value={`↑ ${formatBytes(selected.upload)} / ↓ ${formatBytes(selected.download)}`} mono />
              <DetailItem
                label="实时速率"
                value={`↑ ${formatRate(selectedRate?.up ?? 0)} / ↓ ${formatRate(selectedRate?.down ?? 0)}`}
                mono
              />
              <DetailItem label="网络 / 类型" value={`${String(selected.metadata.network).toUpperCase()} / ${selected.metadata.type}`} />
              <DetailItem label="目标" value={`${selected.metadata.host || selected.metadata.destinationIP || '—'}:${selected.metadata.destinationPort || '—'}`} mono />
              <DetailItem label="目标 IP" value={selected.metadata.destinationIP || '—'} mono />
              <DetailItem label="远端目标" value={selected.metadata.remoteDestination || '—'} mono />
              <DetailItem label="嗅探域名" value={selected.metadata.sniffHost || '—'} mono />
              <DetailItem label="DNS 模式" value={selected.metadata.dnsMode || '—'} />
              <DetailItem label="来源" value={`${selected.metadata.sourceIP || '—'}:${selected.metadata.sourcePort || '—'}`} mono />
              <DetailItem label="入站" value={`${selected.metadata.type || '—'}${selected.metadata.inboundName ? ` (${selected.metadata.inboundName})` : ''}${selected.metadata.inboundUser ? ` · 用户 ${selected.metadata.inboundUser}` : ''}`} />
              <DetailItem label="入站地址" value={selected.metadata.inboundIP ? `${selected.metadata.inboundIP}:${selected.metadata.inboundPort}` : '—'} mono />
              <DetailItem label="DSCP" value={selected.metadata.dscp !== undefined ? String(selected.metadata.dscp) : '—'} />
              <DetailItem label="进程" value={selected.metadata.process || '—'} />
              <DetailItem label="进程路径" value={selected.metadata.processPath || '—'} mono />
              <DetailItem label="UID" value={selected.metadata.uid ? String(selected.metadata.uid) : '—'} mono />
              <DetailItem
                label="规则"
                value={
                  selected.rule ? (
                    <JumpLink
                      href={`#/rules?search=${encodeURIComponent(selected.rulePayload || selected.rule)}`}
                      title="跳转到规则页面"
                    >
                      {selectedRuleLabel}
                    </JumpLink>
                  ) : (
                    '—'
                  )
                }
              />
              <DetailItem
                label="特殊代理"
                value={
                  selected.metadata.specialProxy ? (
                    <JumpLink href={`#/proxies?search=${encodeURIComponent(selected.metadata.specialProxy)}`}>
                      {selected.metadata.specialProxy}
                    </JumpLink>
                  ) : (
                    '—'
                  )
                }
              />
              <DetailItem label="特殊规则集" value={selected.metadata.specialRules || '—'} />
              <DetailItem label="代理链" value={<ChainLinks chains={selected.chains} prefix="#/proxies?search=" />} />
              <DetailItem label="Provider 链" value={<ChainLinks chains={selected.providerChains} prefix="#/providers?tab=proxy&search=" />} />
              <DetailItem label="规则页" value={<JumpLink href="#/rules">打开规则列表</JumpLink>} />
              <DetailItem
                label="代理页"
                value={
                  selected.chains?.length ? (
                    <JumpLink href={`#/proxies?search=${encodeURIComponent(selected.chains[selected.chains.length - 1])}`}>
                      打开代理节点
                    </JumpLink>
                  ) : (
                    <JumpLink href="#/proxies">打开代理列表</JumpLink>
                  )
                }
              />
            </div>
          </div>
        )}
      </Modal>

      <Modal
        open={confirmAll}
        title="关闭全部连接"
        onClose={() => setConfirmAll(false)}
        footer={
          <>
            <button type="button" className="btn btn-ghost" onClick={() => setConfirmAll(false)}>
              取消
            </button>
            <button type="button" className="btn btn-danger" onClick={() => void closeAll()}>
              确认全部关闭
            </button>
          </>
        }
      >
        <p className="modal-text">
          即将强制关闭当前的 <strong>{connections.length}</strong> 条活动连接，正在进行的下载或请求会被中断。确定继续吗？
        </p>
      </Modal>

      <Modal
        open={confirmFiltered}
        title="按代理 / 规则关闭连接"
        onClose={() => setConfirmFiltered(false)}
        footer={
          <>
            <button type="button" className="btn btn-ghost" onClick={() => setConfirmFiltered(false)}>
              取消
            </button>
            <button type="button" className="btn btn-danger" onClick={() => void closeFiltered()}>
              确认关闭 {proxyRuleMatches.length} 条
            </button>
          </>
        }
      >
        <p className="modal-text">
          即将关闭当前满足 <strong>{filterSummary}</strong> 的全部 <strong>{proxyRuleMatches.length}</strong> 条连接。
        </p>
        <p className="modal-text muted">仅按代理链与规则条件匹配，不受搜索关键词、进程、来源 IP 或网络类型筛选影响。</p>
      </Modal>

      <Modal
        open={historyOpen}
        title="最近关闭的连接"
        onClose={() => setHistoryOpen(false)}
        width={900}
        footer={
          <>
            <button type="button" className="btn btn-secondary" onClick={() => void loadHistory()} disabled={historyLoading}>
              {historyLoading ? <Spinner size={14} /> : <RefreshCw size={14} />}
              刷新
            </button>
            <button type="button" className="btn btn-ghost" onClick={() => setHistoryOpen(false)}>
              关闭
            </button>
          </>
        }
      >
        {historyError ? (
          <EmptyState icon={<History size={22} />} title="加载连接历史失败" description={historyError} />
        ) : historyLoading && history.length === 0 ? (
          <div className="center-loading">
            <Spinner size={20} /> 正在加载最近关闭记录…
          </div>
        ) : history.length === 0 ? (
          <EmptyState
            icon={<History size={22} />}
            title="暂无最近关闭记录"
            description="连接被关闭后会在本进程运行期间保留最近的关闭快照（最多 200 条）。"
          />
        ) : (
          <div className="table-scroll history-table-wrap">
            <table className="data-table connections-table">
              <thead>
                <tr>
                  <th>目标</th>
                  <th>网络</th>
                  <th>规则</th>
                  <th>代理链</th>
                  <th>流量</th>
                  <th>开始 / 关闭</th>
                </tr>
              </thead>
              <tbody>
                {history.map((item) => {
                  const meta = item.metadata;
                  const host = meta?.host || meta?.destinationIP || '—';
                  return (
                    <tr key={`${item.id}-${item.closedAt}`}>
                      <td>
                        <div className="mono">
                          {host}:{meta?.destinationPort || '—'}
                        </div>
                        <div className="target-sub muted">{meta?.sourceIP}:{meta?.sourcePort}</div>
                      </td>
                      <td>
                        <Badge tone={meta?.network === 'udp' ? 'warning' : 'info'}>{String(meta?.network || '').toUpperCase()}</Badge>
                      </td>
                      <td>
                        {item.rule ? (
                          <>
                            <Badge tone="accent">{item.rule}</Badge>
                            {item.rulePayload && <div className="target-sub mono muted">{item.rulePayload}</div>}
                          </>
                        ) : (
                          <span className="muted">—</span>
                        )}
                      </td>
                      <td>
                        <div className="chain-text">{chainDisplay(item.chains)}</div>
                      </td>
                      <td className="mono">
                        ↑ {formatBytes(item.upload)} / ↓ {formatBytes(item.download)}
                      </td>
                      <td>
                        <div>{formatDateTime(item.start)}</div>
                        <div className="target-sub muted">关闭于 {formatDateTime(item.closedAt)}</div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </Modal>
    </div>
  );
}
