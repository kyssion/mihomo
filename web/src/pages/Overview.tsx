import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Activity,
  AlertTriangle,
  ArrowDownToLine,
  ArrowUpFromLine,
  CheckCircle2,
  Cpu,
  Database,
  Eraser,
  Globe2,
  Network,
  Pause,
  Play,
  RefreshCcw,
  ShieldCheck,
  Sparkles,
} from 'lucide-react';
import { api } from '../lib/api';
import { useNow, usePoll, useWebSocket } from '../lib/hooks';
import { classNames, formatBytes, formatDateTime, formatDurationFrom, formatRate, formatRelative } from '../lib/format';
import { useApp } from '../context/AppContext';
import { Badge, Card, EmptyState, Segmented, Spinner, SwitchRow } from '../components/ui';
import { CurrentSelectionBar } from '../components/CurrentSelectionBar';
import { TrafficChart, type TrafficPoint } from '../components/TrafficChart';
import type {
  ConfigSummary,
  ConnectionsSnapshot,
  HealthReport,
  MemoryData,
  Mode,
  ProxyControlStatus,
  TopStats,
  TrafficData,
  TrafficHistoryResponse,
  TrackerInfo,
} from '../types';

type TrafficRange = '60' | '300' | '1800' | '3600';
type TopTab = 'domains' | 'proxies' | 'rules';

const TRAFFIC_RANGE_LABELS: Record<TrafficRange, string> = {
  '60': '60 秒',
  '300': '5 分钟',
  '1800': '30 分钟',
  '3600': '1 小时',
};

const TRAFFIC_RANGE_OPTIONS: Array<{ value: TrafficRange; label: string }> = [
  { value: '60', label: '60 秒' },
  { value: '300', label: '5 分钟' },
  { value: '1800', label: '30 分钟' },
  { value: '3600', label: '1 小时' },
];

function severityTone(severity: string): 'danger' | 'warning' | 'info' {
  if (severity === 'error') return 'danger';
  if (severity === 'warning') return 'warning';
  return 'info';
}

function healthTone(status: string | undefined): 'success' | 'warning' | 'danger' | 'neutral' {
  if (status === 'ok') return 'success';
  if (status === 'warning') return 'warning';
  if (status === 'error') return 'danger';
  return 'neutral';
}

function healthLabel(status: string | undefined): string {
  if (status === 'ok') return '正常';
  if (status === 'warning') return '有警告';
  if (status === 'error') return '有错误';
  return '未知';
}

function chainDisplay(chains: string[] | null | undefined): string {
  const parts = (chains ?? []).filter(Boolean);
  if (!parts.length) return '—';
  return [...parts].reverse().join(' → ');
}

export function OverviewPage() {
  const { config, patchConfig, toast, version } = useApp();
  const [traffic, setTraffic] = useState<TrafficData>({ up: 0, down: 0, upTotal: 0, downTotal: 0 });
  const [history, setHistory] = useState<TrafficPoint[]>([]);
  const [trafficRange, setTrafficRange] = useState<TrafficRange>('60');
  const [topTab, setTopTab] = useState<TopTab>('domains');
  const [memory, setMemory] = useState<MemoryData>({ inuse: 0, oslimit: 0 });
  const [busy, setBusy] = useState<string | null>(null);
  const now = useNow(1000);

  const trafficStatus = useWebSocket<TrafficData>(
    '/traffic',
    useCallback(
      (data) => {
        setTraffic(data);
        if (trafficRange === '60') {
          setHistory((prev) => [...prev.slice(-59), { down: data.down, up: data.up }]);
        }
      },
      [trafficRange],
    ),
  );

  useEffect(() => {
    let active = true;
    const loadHistory = async () => {
      try {
        const res = await api.get<TrafficHistoryResponse>(`/traffic/history?range=${trafficRange}`);
        if (!active) return;
        setHistory((res.points ?? []).map((point) => ({ up: point.up, down: point.down })));
      } catch {
        // keep current chart data
      }
    };
    void loadHistory();
    if (trafficRange === '60') {
      return () => {
        active = false;
      };
    }
    const timer = window.setInterval(() => void loadHistory(), 5000);
    return () => {
      active = false;
      window.clearInterval(timer);
    };
  }, [trafficRange]);

  const memoryStatus = useWebSocket<MemoryData>(
    '/memory',
    useCallback((data) => setMemory(data), []),
  );

  const connections = usePoll(() => api.get<ConnectionsSnapshot>('/connections'), 3000);
  const proxyControl = usePoll<ProxyControlStatus>(() => api.get<ProxyControlStatus>('/configs/proxy'), 3000);
  const summaryPoll = usePoll<ConfigSummary>(() => api.get<ConfigSummary>('/configs/summary'), 15000);
  const healthPoll = usePoll<HealthReport>(() => api.get<HealthReport>('/configs/health'), 15000);
  const topPoll = usePoll<TopStats>(() => api.get<TopStats>('/overview/top?limit=5'), 15000);
  const proxyPaused = proxyControl.data?.paused ?? false;
  const proxyStatusReady = proxyControl.data !== undefined;
  const summary = summaryPoll.data;
  const health = healthPoll.data;
  const topStats = topPoll.data;
  const healthWarnings = health?.warnings ?? [];

  const snapshot = connections.data;
  const connectionCount = snapshot?.connections?.length ?? 0;
  const recentConnections = useMemo<TrackerInfo[]>(() => {
    const list = snapshot?.connections ?? [];
    return [...list]
      .sort((a, b) => new Date(b.start).getTime() - new Date(a.start).getTime())
      .slice(0, 6);
  }, [snapshot]);

  const applyPatch = async (patch: Record<string, unknown>, message: string) => {
    setBusy(Object.keys(patch).join(','));
    await patchConfig(patch, proxyPaused ? `${message}（代理恢复后生效）` : message);
    setBusy(null);
  };

  const toggleProxy = async () => {
    if (!proxyControl.data) return;
    const enabled = proxyControl.data.paused;
    setBusy('proxy-control');
    try {
      const result = await api.put<ProxyControlStatus>('/configs/proxy', { enabled });
      proxyControl.setData(result);
      toast(enabled ? '代理已启动' : '代理已暂停，控制面保持在线', enabled ? 'success' : 'info');
      connections.refresh();
      healthPoll.refresh();
      summaryPoll.refresh();
    } catch (err) {
      toast((err as Error).message || '切换代理状态失败', 'error');
    } finally {
      setBusy(null);
    }
  };

  const doAction = async (label: string, action: () => Promise<unknown>) => {
    setBusy(label);
    try {
      await action();
      toast(label + '成功', 'success');
      connections.refresh();
    } catch (err) {
      toast((err as Error).message || label + '失败', 'error');
    } finally {
      setBusy(null);
    }
  };

  const refreshOverview = () => {
    connections.refresh();
    summaryPoll.refresh();
    healthPoll.refresh();
    topPoll.refresh();
    toast('已刷新概览数据', 'info');
  };

  const tun = config?.tun;
  const mode = config?.mode ?? 'rule';
  const totalUp = traffic.upTotal || snapshot?.uploadTotal || 0;
  const totalDown = traffic.downTotal || snapshot?.downloadTotal || 0;

  const portItems = [
    { label: 'Mixed', value: config?.['mixed-port'] },
    { label: 'HTTP', value: config?.port },
    { label: 'SOCKS', value: config?.['socks-port'] },
    { label: 'Redir', value: config?.['redir-port'] },
    { label: 'TProxy', value: config?.['tproxy-port'] },
  ];

  const summaryItems = [
    { label: '代理节点', value: summary?.proxyCount, hint: '独立节点' },
    { label: '策略组', value: summary?.proxyGroupCount, hint: 'Proxy Group' },
    { label: '规则', value: summary?.ruleCount, hint: summary?.disabledRuleCount ? `已禁用 ${summary.disabledRuleCount}` : '全部启用' },
    { label: 'Provider', value: summary?.providerCount, hint: `代理 ${summary?.proxyProviderCount ?? 0} / 规则 ${summary?.ruleProviderCount ?? 0}` },
    { label: '监听 / 子规则', value: summary ? (summary.listenerCount ?? 0) + (summary.subRuleCount ?? 0) : undefined, hint: `监听 ${summary?.listenerCount ?? 0} / 子规则组 ${summary?.subRuleCount ?? 0}` },
    { label: '配置源', value: summary?.configSourceCount, hint: summary?.activeConfigSource ? `当前 ${summary.activeConfigSource}` : '—' },
  ];

  const visibleWarnings = healthWarnings.slice(0, 5);

  return (
    <div className="page-stack">
      <CurrentSelectionBar />

      <Card className={classNames('proxy-control-card', proxyPaused && 'proxy-control-paused')}>
        <div className="proxy-control-row">
          <div className="proxy-control-main">
            <span className={classNames('proxy-control-icon', proxyPaused && 'paused')}>
              {proxyPaused ? <Pause size={20} /> : <ShieldCheck size={20} />}
            </span>
            <div className="proxy-control-text">
              <div className="proxy-control-title">
                <strong>代理服务</strong>
                <Badge tone={proxyPaused ? 'warning' : 'success'}>{proxyPaused ? '已暂停' : '运行中'}</Badge>
                {proxyControl.error && <span className="muted">状态获取失败</span>}
              </div>
              <p className="proxy-control-desc">
                {proxyPaused
                  ? '代理端口、TUN 与现有连接已停止，控制面 API 和 Web 页面保持在线。暂停状态会保存在本地配置中，重启后保持暂停；点击「启动代理」后按最新配置恢复。'
                  : '关闭后只停止所有代理端口、TUN 与现有代理连接，控制面 API 和 Web 页面继续可用，可随时重新启动；状态会持久化，重启后保持不变。'}
              </p>
            </div>
          </div>
          <button
            type="button"
            className={classNames('btn', proxyPaused ? 'btn-primary' : 'btn-danger')}
            disabled={busy !== null || !proxyStatusReady}
            onClick={() => void toggleProxy()}
          >
            {busy === 'proxy-control' ? <Spinner size={15} /> : proxyPaused ? <Play size={15} /> : <Pause size={15} />}
            {proxyPaused ? '启动代理' : '暂停代理'}
          </button>
        </div>
      </Card>

      <div className="stats-grid">
        <div className="stat-card">
          <div className="stat-icon stat-cyan">
            <ArrowDownToLine size={20} />
          </div>
          <div className="stat-body">
            <span className="stat-label">实时下载</span>
            <strong className="stat-value">{formatRate(traffic.down)}</strong>
            <span className="stat-sub">累计 {formatBytes(totalDown)}</span>
          </div>
        </div>
        <div className="stat-card">
          <div className="stat-icon stat-accent">
            <ArrowUpFromLine size={20} />
          </div>
          <div className="stat-body">
            <span className="stat-label">实时上传</span>
            <strong className="stat-value">{formatRate(traffic.up)}</strong>
            <span className="stat-sub">累计 {formatBytes(totalUp)}</span>
          </div>
        </div>
        <div className="stat-card">
          <div className="stat-icon stat-emerald">
            <Activity size={20} />
          </div>
          <div className="stat-body">
            <span className="stat-label">活跃连接</span>
            <strong className="stat-value">{connectionCount}</strong>
            <span className="stat-sub">
              上行 {formatBytes(snapshot?.uploadTotal ?? 0)} / 下行 {formatBytes(snapshot?.downloadTotal ?? 0)}
            </span>
          </div>
        </div>
        <div className="stat-card">
          <div className="stat-icon stat-amber">
            <Cpu size={20} />
          </div>
          <div className="stat-body">
            <span className="stat-label">内存占用</span>
            <strong className="stat-value">{formatBytes(memory.inuse, 1)}</strong>
            <span className="stat-sub">
              运行时长 {version?.startedAt ? formatDurationFrom(version.startedAt, now) : '—'}
            </span>
          </div>
        </div>
      </div>

      <div className="grid-main-side">
        <Card
          title="实时流量"
          subtitle={`最近 ${TRAFFIC_RANGE_LABELS[trafficRange]}上下行速率`}
          actions={
            <div className="traffic-card-actions">
              <Segmented<TrafficRange>
                value={trafficRange}
                options={TRAFFIC_RANGE_OPTIONS}
                onChange={setTrafficRange}
              />
              <div className="stream-state">
                <span className={trafficStatus === 'open' ? 'dot dot-green' : 'dot dot-amber'} />
                <span>{trafficStatus === 'open' ? '实时连接中' : '重连中…'}</span>
              </div>
            </div>
          }
        >
          <TrafficChart points={history} />
        </Card>

        <Card
          title="快捷控制"
          subtitle={proxyPaused ? '代理已暂停：修改会保留并在启动代理后生效' : '改动会立即应用到运行中的内核'}
        >
          <div className="quick-mode">
            <div className="field-label">代理模式</div>
            <Segmented<Mode>
              value={mode}
              disabled={busy !== null}
              options={[
                { value: 'rule', label: '规则' },
                { value: 'global', label: '全局' },
                { value: 'direct', label: '直连' },
              ]}
              onChange={(next) => void applyPatch({ mode: next }, `模式已切换为 ${next}`)}
            />
          </div>

          <div className="switch-list">
            <SwitchRow
              title="TUN 模式"
              description="全局透明代理（需要管理员/root 权限）"
              checked={!!tun?.enable}
              disabled={busy !== null}
              onChange={(next) => void applyPatch({ tun: { enable: next } }, next ? 'TUN 已开启' : 'TUN 已关闭')}
            />
            <SwitchRow
              title="允许局域网"
              description="允许其他设备连接本机代理端口"
              checked={!!config?.['allow-lan']}
              disabled={busy !== null}
              onChange={(next) => void applyPatch({ 'allow-lan': next }, next ? '已允许局域网访问' : '已关闭局域网访问')}
            />
            <SwitchRow
              title="域名嗅探"
              description="通过 TLS/HTTP/QUIC 嗅探补全目标域名（默认 HTTP 80、TLS/QUIC 443，可在 sniffer 配置中自定义）"
              checked={!!config?.sniffing}
              disabled={busy !== null}
              onChange={(next) => void applyPatch({ sniffing: next }, next ? '已开启嗅探' : '已关闭嗅探')}
            />
            <SwitchRow
              title="IPv6"
              description="关闭后阻断 IPv6 连接并过滤 AAAA 查询"
              checked={!!config?.ipv6}
              disabled={busy !== null}
              onChange={(next) => void applyPatch({ ipv6: next }, next ? '已开启 IPv6' : '已关闭 IPv6')}
            />
            <SwitchRow
              title="TCP 并发"
              description="同时向所有解析 IP 发起连接，竞速取最快"
              checked={!!config?.['tcp-concurrent']}
              disabled={busy !== null}
              onChange={(next) => void applyPatch({ 'tcp-concurrent': next }, next ? '已开启 TCP 并发' : '已关闭 TCP 并发')}
            />
          </div>
        </Card>
      </div>

      <div className="grid-main-side">
        <Card
          title={
            <span className="title-with-icon">
              配置体检
              <Badge tone={healthTone(health?.status)}>{healthLabel(health?.status)}</Badge>
            </span>
          }
          subtitle={
            health
              ? `最近检查 ${formatDateTime(health.checkedAt)} · 共 ${healthWarnings.length} 条提示`
              : '聚合配置源、Provider、监听端口、TUN 与 Geo 数据检查'
          }
          actions={
            <div className="card-actions">
              <a className="btn btn-ghost btn-sm" href="#/diagnostics">
                完整体检
              </a>
              <button
                type="button"
                className="btn btn-ghost btn-sm"
                onClick={() => {
                  healthPoll.refresh();
                  summaryPoll.refresh();
                }}
              >
                <RefreshCcw size={14} />
                刷新
              </button>
            </div>
          }
        >
          <div className="overview-summary-grid">
            {summaryItems.map((item) => (
              <div className="overview-summary-item" key={item.label}>
                <span className="muted">{item.label}</span>
                <strong>{item.value === undefined ? '—' : item.value.toLocaleString()}</strong>
                <span className="overview-summary-hint">{item.hint}</span>
              </div>
            ))}
          </div>
          {healthWarnings.length === 0 ? (
            <div className="health-ok">
              <CheckCircle2 size={16} />
              <span>{health ? '未发现配置或运行异常' : '正在加载体检结果…'}</span>
            </div>
          ) : (
            <div className="health-warning-list">
              {visibleWarnings.map((warning, index) => (
                <div className={`health-warning-item health-warning-${warning.severity}`} key={`${warning.title}-${index}`}>
                  <div className="health-warning-head">
                    <AlertTriangle size={15} />
                    <strong>{warning.title}</strong>
                    <Badge tone={severityTone(warning.severity)}>{warning.category}</Badge>
                    {warning.time && <span className="muted">{formatRelative(warning.time)}</span>}
                  </div>
                  <p>{warning.message}</p>
                  <div className="health-warning-foot">
                    {warning.target && <span className="mono muted">{warning.target}</span>}
                    {warning.action && warning.action.startsWith('#') && (
                      <a className="link-btn" href={warning.action}>
                        前往处理
                      </a>
                    )}
                  </div>
                </div>
              ))}
              {healthWarnings.length > visibleWarnings.length && (
                <a className="link-btn" href="#/diagnostics">
                  还有 {healthWarnings.length - visibleWarnings.length} 条提示，查看完整体检 →
                </a>
              )}
            </div>
          )}
        </Card>

        <Card
          title="Top 统计"
          subtitle={topStats?.updatedAt ? `更新于 ${formatDateTime(topStats.updatedAt)}` : '统计活跃连接的流量与规则命中'}
          actions={
            <Segmented<TopTab>
              value={topTab}
              options={[
                { value: 'domains', label: '域名' },
                { value: 'proxies', label: '代理' },
                { value: 'rules', label: '规则' },
              ]}
              onChange={setTopTab}
            />
          }
        >
          {topTab === 'domains' && (
            (topStats?.topDomains ?? []).length === 0 ? (
              <EmptyState title="暂无域名统计" description="产生代理流量后会按目标域名聚合。" />
            ) : (
              <div className="top-stat-list">
                {(topStats?.topDomains ?? []).map((item, index) => (
                  <div className="top-stat-row" key={item.name}>
                    <span className="top-stat-rank">{index + 1}</span>
                    <div className="top-stat-main">
                      <span className="mono ellipsis" title={item.name}>{item.name}</span>
                      <span className="muted">{item.connections} 个连接 · ↑ {formatBytes(item.upload)} / ↓ {formatBytes(item.download)}</span>
                    </div>
                    <strong className="mono">{formatBytes(item.total)}</strong>
                  </div>
                ))}
              </div>
            )
          )}
          {topTab === 'proxies' && (
            (topStats?.topProxies ?? []).length === 0 ? (
              <EmptyState title="暂无代理统计" description="产生代理流量后会按代理线路聚合。" />
            ) : (
              <div className="top-stat-list">
                {(topStats?.topProxies ?? []).map((item, index) => (
                  <div className="top-stat-row" key={item.name}>
                    <span className="top-stat-rank">{index + 1}</span>
                    <div className="top-stat-main">
                      <span className="ellipsis" title={item.name}>{item.name}</span>
                      <span className="muted">{item.connections} 个连接 · ↑ {formatBytes(item.upload)} / ↓ {formatBytes(item.download)}</span>
                    </div>
                    <strong className="mono">{formatBytes(item.total)}</strong>
                  </div>
                ))}
              </div>
            )
          )}
          {topTab === 'rules' && (
            (topStats?.topRules ?? []).length === 0 ? (
              <EmptyState title="暂无规则命中" description="流量匹配规则后会显示命中排名。" />
            ) : (
              <div className="top-stat-list">
                {(topStats?.topRules ?? []).map((item, index) => (
                  <a className="top-stat-row top-stat-link" key={`${item.index}-${item.rule}`} href={`#/rules?search=${encodeURIComponent(item.target)}`}>
                    <span className="top-stat-rank">{index + 1}</span>
                    <div className="top-stat-main">
                      <span className="mono ellipsis" title={item.rule}>{item.rule}</span>
                      <span className="muted">目标 {item.target} · 命中 {item.hits.toLocaleString()} / 未命中 {item.misses.toLocaleString()}</span>
                    </div>
                    <strong className="mono">{item.hits.toLocaleString()}</strong>
                  </a>
                ))}
              </div>
            )
          )}
        </Card>
      </div>

      <div className="grid-main-side">
        <Card
          title="最近连接"
          subtitle={`共 ${connectionCount} 条活动连接`}
          actions={
            <a className="btn btn-ghost btn-sm" href="#/connections">
              查看全部
            </a>
          }
        >
          {recentConnections.length === 0 ? (
            <EmptyState icon={<Network size={22} />} title="暂无活动连接" description="当设备通过代理访问网络时，这里会实时显示连接信息。" />
          ) : (
            <div className="recent-list">
              {recentConnections.map((item) => (
                <div className="recent-item" key={item.id}>
                  <div className="recent-main">
                    <div className="recent-host">
                      <span className="mono">{item.metadata.host || item.metadata.destinationIP || '—'}</span>
                      <span className="muted">:{item.metadata.destinationPort}</span>
                      <Badge tone={item.metadata.network === 'udp' ? 'warning' : 'info'}>{String(item.metadata.network || '').toUpperCase()}</Badge>
                    </div>
                    <div className="recent-meta">
                      <span>{chainDisplay(item.chains)}</span>
                      {item.rule && (
                        <span className="muted">
                          {item.rule}
                          {item.rulePayload ? `(${item.rulePayload})` : ''}
                        </span>
                      )}
                    </div>
                  </div>
                  <div className="recent-side">
                    <span className="mono muted">
                      ↑ {formatBytes(item.upload)} · ↓ {formatBytes(item.download)}
                    </span>
                    <span className="muted">{formatDurationFrom(item.start, now)}</span>
                  </div>
                </div>
              ))}
            </div>
          )}
        </Card>

        <div className="stack">
          <Card
            title="运行状态"
            actions={<Badge tone={tun?.enable ? 'success' : 'neutral'}>{tun?.enable ? 'TUN 已启用' : 'TUN 未启用'}</Badge>}
          >
            <div className="info-grid">
              <div className="info-cell">
                <span>代理模式</span>
                <strong>{mode === 'rule' ? '规则 (Rule)' : mode === 'global' ? '全局 (Global)' : '直连 (Direct)'}</strong>
              </div>
              <div className="info-cell">
                <span>TUN 协议栈</span>
                <strong>{tun?.stack ?? '—'}</strong>
              </div>
              <div className="info-cell">
                <span>域名嗅探</span>
                <strong>{config?.sniffing ? '开启' : '关闭'}</strong>
              </div>
              <div className="info-cell">
                <span>IPv6</span>
                <strong>{config?.ipv6 ? '开启' : '关闭'}</strong>
              </div>
              <div className="info-cell">
                <span>版本</span>
                <strong className="mono">v{version?.version ?? '—'}</strong>
              </div>
              <div className="info-cell">
                <span>系统 / 架构</span>
                <strong className="mono">
                  {version?.os ? `${version.os}/${version.arch}` : '—'}
                </strong>
              </div>
              <div className="info-cell">
                <span>启动时间</span>
                <strong>{formatDateTime(version?.startedAt)}</strong>
              </div>
              <div className="info-cell">
                <span>运行时长</span>
                <strong>{version?.startedAt ? formatDurationFrom(version.startedAt, now) : '—'}</strong>
              </div>
              <div className="info-cell">
                <span>Go / PID</span>
                <strong className="mono">
                  {version?.goVersion ?? '—'}
                  {version?.pid ? ` · ${version.pid}` : ''}
                </strong>
              </div>
            </div>
            <div className="port-list">
              {portItems.map((item) => (
                <div className="port-chip" key={item.label}>
                  <span>{item.label}</span>
                  <strong>{item.value && item.value > 0 ? item.value : '未启用'}</strong>
                </div>
              ))}
            </div>
          </Card>

          <Card title="维护操作">
            <div className="action-grid">
              <button
                type="button"
                className="btn btn-secondary"
                disabled={busy !== null}
                onClick={() => void doAction('清空 DNS 缓存', () => api.post('/cache/dns/flush'))}
              >
                <Eraser size={15} /> 清空 DNS 缓存
              </button>
              <button
                type="button"
                className="btn btn-secondary"
                disabled={busy !== null}
                onClick={() => void doAction('清空 Fake-IP 缓存', () => api.post('/cache/fakeip/flush'))}
              >
                <Database size={15} /> 清空 Fake-IP
              </button>
              <button
                type="button"
                className="btn btn-secondary"
                disabled={busy !== null}
                onClick={() => void doAction('更新 Geo 数据库', () => api.post('/configs/geo'))}
              >
                <Globe2 size={15} /> 更新 Geo 数据
              </button>
              <button
                type="button"
                className="btn btn-secondary"
                disabled={busy !== null}
                onClick={refreshOverview}
              >
                <RefreshCcw size={15} /> 刷新状态
              </button>
            </div>
            <div className="hint-line">
              <Sparkles size={14} />
              <span>
                当前内核版本 <strong>v{version?.version ?? '—'}</strong>
                {version?.os ? ` · ${version.os}/${version.arch}` : ''}
              </span>
            </div>
          </Card>
        </div>
      </div>
    </div>
  );
}
