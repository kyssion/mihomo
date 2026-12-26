import { useCallback, useMemo, useState } from 'react';
import {
  Activity,
  ArrowDownToLine,
  ArrowUpFromLine,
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
import { usePoll, useWebSocket } from '../lib/hooks';
import { classNames, formatBytes, formatDurationFrom, formatRate } from '../lib/format';
import { useApp } from '../context/AppContext';
import { Badge, Card, EmptyState, Segmented, Spinner, SwitchRow } from '../components/ui';
import { CurrentSelectionBar } from '../components/CurrentSelectionBar';
import { TrafficChart, type TrafficPoint } from '../components/TrafficChart';
import type { ConnectionsSnapshot, MemoryData, Mode, ProxyControlStatus, TrafficData, TrackerInfo } from '../types';

function chainDisplay(chains: string[] | null | undefined): string {
  const parts = (chains ?? []).filter(Boolean);
  if (!parts.length) return '—';
  return [...parts].reverse().join(' → ');
}

export function OverviewPage() {
  const { config, patchConfig, toast, version } = useApp();
  const [traffic, setTraffic] = useState<TrafficData>({ up: 0, down: 0, upTotal: 0, downTotal: 0 });
  const [history, setHistory] = useState<TrafficPoint[]>([]);
  const [memory, setMemory] = useState<MemoryData>({ inuse: 0, oslimit: 0 });
  const [busy, setBusy] = useState<string | null>(null);

  const trafficStatus = useWebSocket<TrafficData>(
    '/traffic',
    useCallback((data) => {
      setTraffic(data);
      setHistory((prev) => [...prev.slice(-59), { down: data.down, up: data.up }]);
    }, []),
  );

  const memoryStatus = useWebSocket<MemoryData>(
    '/memory',
    useCallback((data) => setMemory(data), []),
  );

  const connections = usePoll(() => api.get<ConnectionsSnapshot>('/connections'), 3000);
  const proxyControl = usePoll<ProxyControlStatus>(() => api.get<ProxyControlStatus>('/configs/proxy'), 3000);
  const proxyPaused = proxyControl.data?.paused ?? false;
  const proxyStatusReady = proxyControl.data !== undefined;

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
            <span className="stat-sub">RSS 实时统计</span>
          </div>
        </div>
      </div>

      <div className="grid-main-side">
        <Card
          title="实时流量"
          subtitle="最近 60 秒上下行速率"
          actions={
            <div className="stream-state">
              <span className={trafficStatus === 'open' ? 'dot dot-green' : 'dot dot-amber'} />
              <span>{trafficStatus === 'open' ? '实时连接中' : '重连中…'}</span>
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
                    <span className="muted">{formatDurationFrom(item.start)}</span>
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
                onClick={() => {
                  connections.refresh();
                  toast('已刷新连接列表', 'info');
                }}
              >
                <RefreshCcw size={15} /> 刷新状态
              </button>
            </div>
            <div className="hint-line">
              <Sparkles size={14} />
              <span>
                当前内核版本 <strong>v{version?.version ?? '—'}</strong>
              </span>
            </div>
          </Card>
        </div>
      </div>
    </div>
  );
}
