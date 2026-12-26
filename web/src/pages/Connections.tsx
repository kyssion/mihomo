import { useCallback, useMemo, useState } from 'react';
import {
  ArrowDownToLine,
  ArrowUpFromLine,
  Info,
  Network,
  Search,
  Trash2,
  XCircle,
} from 'lucide-react';
import { api } from '../lib/api';
import { useNow, usePoll, useWebSocket } from '../lib/hooks';
import { classNames, formatBytes, formatDateTime, formatDurationFrom } from '../lib/format';
import { useApp } from '../context/AppContext';
import { Badge, Card, EmptyState, Modal, Segmented, Spinner } from '../components/ui';
import { CurrentSelectionBar } from '../components/CurrentSelectionBar';
import type { ConnectionsSnapshot, TrackerInfo } from '../types';

function chainDisplay(chains: string[] | null | undefined): string {
  const parts = (chains ?? []).filter(Boolean);
  if (!parts.length) return '—';
  return [...parts].reverse().join(' → ');
}

function DetailItem({ label, value, mono }: { label: string; value: string; mono?: boolean }) {
  return (
    <div className="detail-item">
      <span className="detail-label">{label}</span>
      <span className={classNames('detail-value', mono && 'mono')} title={value}>
        {value}
      </span>
    </div>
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

export function ConnectionsPage() {
  const { toast } = useApp();
  const [wsSnapshot, setWsSnapshot] = useState<ConnectionsSnapshot | null>(null);
  const [search, setSearch] = useState('');
  const [network, setNetwork] = useState<'all' | 'tcp' | 'udp'>('all');
  const [sortBy, setSortBy] = useState<'start' | 'duration' | 'download' | 'upload'>('start');
  const [selected, setSelected] = useState<TrackerInfo | null>(null);
  const [confirmAll, setConfirmAll] = useState(false);
  const [closing, setClosing] = useState<string | null>(null);
  const now = useNow(1000);

  const wsStatus = useWebSocket<ConnectionsSnapshot>(
    '/connections?interval=1000',
    useCallback((data) => setWsSnapshot(data), []),
  );

  const poll = usePoll<ConnectionsSnapshot>(() => api.get<ConnectionsSnapshot>('/connections'), wsStatus === 'open' ? null : 3000);

  const snapshot = wsSnapshot ?? poll.data;
  const connections = snapshot?.connections ?? [];

  const filtered = useMemo(() => {
    const keyword = search.trim().toLowerCase();
    const list = connections.filter((item) => {
      if (network !== 'all' && item.metadata.network !== network) return false;
      if (keyword && !connectionSearchText(item).includes(keyword)) return false;
      return true;
    });
    return list.sort((a, b) => {
      if (sortBy === 'download') return b.download - a.download;
      if (sortBy === 'upload') return b.upload - a.upload;
      const startA = new Date(a.start).getTime();
      const startB = new Date(b.start).getTime();
      if (sortBy === 'duration') return startA - startB;
      return startB - startA;
    });
  }, [connections, network, search, sortBy]);

  const closeOne = async (id: string) => {
    setClosing(id);
    try {
      await api.delete(`/connections/${encodeURIComponent(id)}`);
      if (wsSnapshot) {
        setWsSnapshot({
          ...wsSnapshot,
          connections: (wsSnapshot.connections ?? []).filter((item) => item.id !== id),
        });
      }
      poll.refresh();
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
      if (wsSnapshot) setWsSnapshot({ ...wsSnapshot, connections: [] });
      poll.refresh();
      toast('已关闭全部连接', 'success');
    } catch (err) {
      toast((err as Error).message || '关闭全部连接失败', 'error');
    } finally {
      setClosing(null);
    }
  };

  const totalUpload = snapshot?.uploadTotal ?? 0;
  const totalDownload = snapshot?.downloadTotal ?? 0;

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
            <Segmented<'all' | 'tcp' | 'udp'>
              value={network}
              options={[
                { value: 'all', label: '全部' },
                { value: 'tcp', label: 'TCP' },
                { value: 'udp', label: 'UDP' },
              ]}
              onChange={setNetwork}
            />
            <select className="select" value={sortBy} onChange={(event) => setSortBy(event.target.value as typeof sortBy)}>
              <option value="start">最新连接</option>
              <option value="duration">持续时间最长</option>
              <option value="download">下载量最大</option>
              <option value="upload">上传量最大</option>
            </select>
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

        <div className="toolbar-status">
          <span className={wsStatus === 'open' ? 'dot dot-green' : 'dot dot-amber'} />
          <span className="muted">
            {wsStatus === 'open' ? '实时推送中（1 秒间隔）' : '轮询更新中（3 秒间隔）'}
          </span>
          <span className="muted">· 显示 {filtered.length} / {connections.length} 条</span>
        </div>

        {connections.length === 0 ? (
          <EmptyState
            icon={<Network size={24} />}
            title="当前没有活动连接"
            description="通过 mihomo 的代理访问网络后，连接会出现在这里。"
          />
        ) : filtered.length === 0 ? (
          <EmptyState title="没有匹配的连接" description="尝试调整搜索关键词或网络类型筛选。" />
        ) : (
          <div className="table-scroll">
            <table className="data-table connections-table">
              <thead>
                <tr>
                  <th>目标</th>
                  <th>网络 / 类型</th>
                  <th>规则</th>
                  <th>代理链</th>
                  <th>流量</th>
                  <th>时长</th>
                  <th>来源</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {filtered.map((item) => {
                  const meta = item.metadata;
                  const host = meta.host || meta.destinationIP || '—';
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
        width={720}
        footer={
          <button type="button" className="btn btn-secondary" onClick={() => setSelected(null)}>
            关闭
          </button>
        }
      >
        {selected && (
          <div className="connection-detail">
            <div className="connection-detail-grid">
              <DetailItem label="连接 ID" value={selected.id} mono />
              <DetailItem label="开始时间" value={formatDateTime(selected.start)} />
              <DetailItem label="持续时间" value={formatDurationFrom(selected.start, now)} />
              <DetailItem label="流量" value={`↑ ${formatBytes(selected.upload)} / ↓ ${formatBytes(selected.download)}`} mono />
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
              <DetailItem label="规则" value={`${selected.rule || '—'}${selected.rulePayload ? `(${selected.rulePayload})` : ''}`} />
              <DetailItem label="特殊代理" value={selected.metadata.specialProxy || '—'} />
              <DetailItem label="特殊规则集" value={selected.metadata.specialRules || '—'} />
              <DetailItem label="代理链" value={chainDisplay(selected.chains)} />
              <DetailItem label="Provider 链" value={chainDisplay(selected.providerChains)} />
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
    </div>
  );
}
