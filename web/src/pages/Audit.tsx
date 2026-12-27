import { useEffect, useMemo, useState } from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  History,
  RefreshCw,
  Search,
  ShieldCheck,
} from 'lucide-react';
import { api } from '../lib/api';
import { usePoll } from '../lib/hooks';
import { classNames, formatDateTime, formatDurationFrom } from '../lib/format';
import { Badge, Card, EmptyState, Spinner } from '../components/ui';
import type { AuditEntry, AuditResponse } from '../types';

const CATEGORY_OPTIONS = [
  { value: 'all', label: '全部分类' },
  { value: 'service', label: '服务配置' },
  { value: 'config', label: '运行配置' },
  { value: 'config-source', label: '配置源' },
  { value: 'proxy', label: '代理操作' },
  { value: 'rule', label: '规则' },
  { value: 'provider', label: '订阅 Provider' },
  { value: 'backup', label: '配置备份' },
  { value: 'storage', label: '持久化存储' },
  { value: 'maintenance', label: '维护操作' },
  { value: 'security', label: '安全' },
];

const ACTION_OPTIONS = [
  { value: '', label: '全部操作' },
  { value: 'config-source.activate', label: 'config-source.activate' },
  { value: 'config-source.content.update', label: 'config-source.content.update' },
  { value: 'config-source.refresh', label: 'config-source.refresh' },
  { value: 'config-source.update', label: 'config-source.update' },
  { value: 'config-source.delete', label: 'config-source.delete' },
  { value: 'config-source.rename', label: 'config-source.rename' },
  { value: 'config-source.test', label: 'config-source.test' },
  { value: 'config.patch', label: 'config.patch' },
  { value: 'config.apply', label: 'config.apply' },
  { value: 'config.reload', label: 'config.reload' },
  { value: 'service.update', label: 'service.update' },
  { value: 'service.overrides.update', label: 'service.overrides.update' },
  { value: 'provider.update', label: 'provider.update' },
  { value: 'provider.config.update', label: 'provider.config.update' },
  { value: 'proxy.select', label: 'proxy.select' },
  { value: 'proxy.toggle', label: 'proxy.toggle' },
  { value: 'proxy.unfix', label: 'proxy.unfix' },
  { value: 'rule.disable', label: 'rule.disable' },
  { value: 'rule.enable-all', label: 'rule.enable-all' },
  { value: 'rule.reset-stats', label: 'rule.reset-stats' },
  { value: 'backup.create', label: 'backup.create' },
  { value: 'backup.restore', label: 'backup.restore' },
  { value: 'backup.import', label: 'backup.import' },
  { value: 'backup.delete', label: 'backup.delete' },
  { value: 'storage.update', label: 'storage.update' },
  { value: 'storage.delete', label: 'storage.delete' },
  { value: 'maintenance.geo-update', label: 'maintenance.geo-update' },
  { value: 'maintenance.ui-update', label: 'maintenance.ui-update' },
  { value: 'maintenance.restart', label: 'maintenance.restart' },
  { value: 'diagnostics.export', label: 'diagnostics.export' },
  { value: 'cache.flush', label: 'cache.flush' },
];

const CATEGORY_LABELS: Record<string, string> = Object.fromEntries(
  CATEGORY_OPTIONS.filter((item) => item.value !== 'all').map((item) => [item.value, item.label]),
);

const CATEGORY_TONES: Record<string, 'accent' | 'info' | 'success' | 'warning' | 'danger' | 'neutral'> = {
  service: 'warning',
  config: 'accent',
  'config-source': 'info',
  proxy: 'success',
  rule: 'accent',
  provider: 'info',
  backup: 'warning',
  storage: 'info',
  maintenance: 'danger',
  security: 'danger',
};

function categoryLabel(category: string): string {
  return CATEGORY_LABELS[category] ?? category;
}

function AuditResultBadge({ entry }: { entry: AuditEntry }) {
  if (entry.result === 'ok') {
    return (
      <Badge tone="success">
        <CheckCircle2 size={11} /> 成功
      </Badge>
    );
  }
  return (
    <Badge tone="danger">
      <AlertTriangle size={11} /> 失败
    </Badge>
  );
}

export function AuditPage() {
  const [search, setSearch] = useState('');
  const [debouncedSearch, setDebouncedSearch] = useState('');
  const [category, setCategory] = useState('all');
  const [result, setResult] = useState('all');
  const [action, setAction] = useState('');
  const [limit, setLimit] = useState('200');

  useEffect(() => {
    const timer = window.setTimeout(() => setDebouncedSearch(search.trim()), 300);
    return () => window.clearTimeout(timer);
  }, [search]);

  const poll = usePoll<AuditResponse>(
    () => {
      const params = new URLSearchParams();
      params.set('limit', limit);
      if (category !== 'all') params.set('category', category);
      if (result !== 'all') params.set('result', result);
      if (action) params.set('action', action);
      if (debouncedSearch) params.set('query', debouncedSearch);
      return api.get<AuditResponse>(`/audit?${params.toString()}`);
    },
    10000,
    [category, result, action, limit, debouncedSearch],
  );

  const entries = poll.data?.entries ?? [];
  const stats = useMemo(() => {
    let ok = 0;
    let failed = 0;
    let duration = 0;
    for (const entry of entries) {
      if (entry.result === 'ok') ok++;
      else failed++;
      duration += entry.durationMs ?? 0;
    }
    return { ok, failed, durationMs: duration };
  }, [entries]);

  return (
    <div className="page-stack">
      <div className="summary-row">
        <div className="summary-chip">
          <span>匹配记录</span>
          <strong>{(poll.data?.total ?? 0).toLocaleString()}</strong>
        </div>
        <div className="summary-chip">
          <span>当前显示成功</span>
          <strong>{stats.ok}</strong>
        </div>
        <div className="summary-chip">
          <span>当前显示失败</span>
          <strong>{stats.failed}</strong>
        </div>
        <div className="summary-chip">
          <span>持久化</span>
          <strong>{poll.data?.persisted ? 'audit.jsonl' : '仅内存'}</strong>
        </div>
      </div>

      <div className="rules-persist-hint">
        <ShieldCheck size={15} />
        <span>
          审计日志记录配置源切换/刷新/编辑、服务配置与控制面密钥修改、运行参数变更、规则与 Provider 操作、备份恢复、扩展 UI/Geo 更新及重启等写操作；
          日志中的 URL 参数与密钥字段会自动脱敏，并持久化到本地配置目录的 <code>audit.jsonl</code>（最多保留最近 500 条）。
        </span>
      </div>

      <Card padded={false}>
        <div className="toolbar toolbar-padded">
          <div className="search-box">
            <Search size={16} />
            <input
              value={search}
              onChange={(event) => setSearch(event.target.value)}
              placeholder="搜索操作、目标、详情、路径或错误信息…"
            />
          </div>
          <div className="toolbar-actions">
            <select className="select" value={category} onChange={(event) => setCategory(event.target.value)}>
              {CATEGORY_OPTIONS.map((item) => (
                <option key={item.value} value={item.value}>
                  {item.label}
                </option>
              ))}
            </select>
            <select className="select" value={result} onChange={(event) => setResult(event.target.value)}>
              <option value="all">全部结果</option>
              <option value="ok">成功</option>
              <option value="error">失败</option>
            </select>
            <select className="select" value={action} onChange={(event) => setAction(event.target.value)}>
              {ACTION_OPTIONS.map((item) => (
                <option key={item.value || 'all'} value={item.value}>
                  {item.label}
                </option>
              ))}
            </select>
            <select className="select" value={limit} onChange={(event) => setLimit(event.target.value)}>
              <option value="200">显示 200 条</option>
              <option value="500">显示 500 条</option>
            </select>
            <button
              type="button"
              className="btn btn-secondary"
              onClick={() => poll.refresh()}
              disabled={poll.refreshing}
            >
              {poll.refreshing ? <Spinner size={14} /> : <RefreshCw size={14} />}
              刷新
            </button>
          </div>
        </div>

        <div className="toolbar-status">
          <span className="dot dot-green" />
          <span className="muted">每 10 秒自动刷新 · 按时间倒序显示最近 {limit} 条匹配记录</span>
        </div>

        {poll.loading && !poll.data ? (
          <div className="center-loading">
            <Spinner size={22} /> 正在加载审计日志…
          </div>
        ) : poll.error && !poll.data ? (
          <EmptyState icon={<History size={24} />} title="加载审计日志失败" description={poll.error.message} />
        ) : entries.length === 0 ? (
          <EmptyState
            icon={<History size={24} />}
            title="暂无匹配的审计记录"
            description="执行配置源切换、保存设置或重启等写操作后，记录会出现在这里。"
          />
        ) : (
          <div className="table-scroll">
            <table className="data-table audit-table">
              <thead>
                <tr>
                  <th>时间</th>
                  <th>分类</th>
                  <th>操作</th>
                  <th>目标</th>
                  <th>详情</th>
                  <th>结果</th>
                  <th>来源</th>
                </tr>
              </thead>
              <tbody>
                {entries.map((entry) => (
                  <tr key={entry.id}>
                    <td className="audit-time">
                      <div>{formatDateTime(entry.time)}</div>
                      <div className="target-sub muted">{formatDurationFrom(entry.time, Date.now())}前</div>
                    </td>
                    <td>
                      <Badge tone={CATEGORY_TONES[entry.category] ?? 'neutral'}>
                        {categoryLabel(entry.category)}
                      </Badge>
                    </td>
                    <td>
                      <span className="mono audit-action">{entry.action}</span>
                    </td>
                    <td>
                      <span className="mono ellipsis" title={entry.target}>
                        {entry.target || '—'}
                      </span>
                    </td>
                    <td className="audit-detail">
                      {entry.detail && <div>{entry.detail}</div>}
                      {entry.error && (
                        <div className="audit-error">
                          <AlertTriangle size={12} /> {entry.error}
                        </div>
                      )}
                      {!entry.detail && !entry.error && <span className="muted">—</span>}
                    </td>
                    <td>
                      <AuditResultBadge entry={entry} />
                    </td>
                    <td className="audit-source">
                      <div className="mono muted ellipsis" title={`${entry.method ?? ''} ${entry.path ?? ''}`}>
                        {entry.method} {entry.path}
                      </div>
                      <div className="target-sub muted">
                        {entry.remoteAddr || '—'}
                        {typeof entry.durationMs === 'number' && entry.durationMs > 0 ? ` · ${entry.durationMs}ms` : ''}
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Card>
    </div>
  );
}
