import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Download, Pause, Play, RefreshCw, ScrollText, Search, Trash2 } from 'lucide-react';
import { useWebSocket } from '../lib/hooks';
import { classNames, formatTime, LOG_LEVEL_LABELS } from '../lib/format';
import { Badge, Card, EmptyState } from '../components/ui';
import type { LogEntry, StructuredLogEntry } from '../types';

const MAX_LOGS = 2000;

function formatLogLine(entry: LogEntry): string {
  const time = entry.timeText || (entry.time ? formatTime(new Date(entry.time)) : '--:--:--');
  const level = (LOG_LEVEL_LABELS[entry.type] ?? entry.type).toUpperCase();
  const fields = entry.fields?.length ? ' ' + entry.fields.map((field) => `${field.key}=${field.value}`).join(' ') : '';
  return `${time} [${level}] ${entry.payload}${fields}`;
}

export function LogsPage() {
  const [logs, setLogs] = useState<LogEntry[]>([]);
  const [level, setLevel] = useState('debug');
  const [search, setSearch] = useState('');
  const [paused, setPaused] = useState(false);
  const [autoScroll, setAutoScroll] = useState(true);
  const pausedRef = useRef(paused);
  pausedRef.current = paused;
  const autoScrollRef = useRef(autoScroll);
  autoScrollRef.current = autoScroll;
  const containerRef = useRef<HTMLDivElement>(null);
  const pendingLogsRef = useRef<LogEntry[]>([]);

  const onData = useCallback((entry: StructuredLogEntry) => {
    const rawLevel = entry.level ?? 'info';
    const type = rawLevel === 'warn' ? 'warning' : rawLevel;
    const item: LogEntry = {
      type,
      payload: entry.message ?? '',
      time: Date.now(),
      timeText: entry.time,
      fields: entry.fields,
    };
    if (pausedRef.current) {
      pendingLogsRef.current.push(item);
      if (pendingLogsRef.current.length > MAX_LOGS) {
        pendingLogsRef.current.splice(0, pendingLogsRef.current.length - MAX_LOGS);
      }
      return;
    }
    setLogs((prev) => {
      const next = [...prev, item];
      if (next.length > MAX_LOGS) next.splice(0, next.length - MAX_LOGS);
      return next;
    });
  }, []);

  useEffect(() => {
    if (paused) return;
    const pending = pendingLogsRef.current;
    if (pending.length === 0) return;
    pendingLogsRef.current = [];
    setLogs((prev) => {
      const next = [...prev, ...pending];
      if (next.length > MAX_LOGS) next.splice(0, next.length - MAX_LOGS);
      return next;
    });
  }, [paused]);

  // The backend filters by level before sending logs; reconnect when level changes.
  const status = useWebSocket<StructuredLogEntry>(
    `/logs?level=${encodeURIComponent(level)}&format=structured`,
    onData,
  );

  useEffect(() => {
    setLogs([]);
  }, [level]);

  const filtered = useMemo(() => {
    const keyword = search.trim().toLowerCase();
    if (!keyword) return logs;
    return logs.filter((entry) => {
      if (entry.payload.toLowerCase().includes(keyword)) return true;
      if (entry.fields?.some((field) => `${field.key}=${field.value}`.toLowerCase().includes(keyword))) return true;
      return false;
    });
  }, [logs, search]);

  useEffect(() => {
    if (!autoScroll || paused) return;
    const el = containerRef.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [filtered, autoScroll, paused]);

  const exportLogs = () => {
    if (filtered.length === 0) return;
    const content = filtered.map(formatLogLine).join('\n') + '\n';
    const blob = new Blob([content], { type: 'text/plain;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const link = document.createElement('a');
    const stamp = new Date().toISOString().replace(/[:.]/g, '-');
    link.href = url;
    link.download = `mihomo-logs-${stamp}.log`;
    document.body.appendChild(link);
    link.click();
    document.body.removeChild(link);
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  };

  return (
    <div className="page-stack">
      <div className="toolbar">
        <div className="toolbar-actions toolbar-actions-left">
          <div className="stream-state">
            <span className={status === 'open' ? 'dot dot-green' : 'dot dot-amber'} />
            <span>
              {status === 'open' ? '实时接收中' : status === 'connecting' ? '连接中…' : '已断开，重试中…'}
            </span>
          </div>
          {status !== 'open' && (
            <button type="button" className="btn btn-ghost btn-sm" onClick={() => window.location.reload()}>
              <RefreshCw size={14} />
              重新连接
            </button>
          )}
          <select className="select" value={level} onChange={(event) => setLevel(event.target.value)}>
            <option value="debug">DEBUG 及以上</option>
            <option value="info">INFO 及以上</option>
            <option value="warning">WARNING 及以上</option>
            <option value="error">ERROR 及以上</option>
          </select>
          <div className="search-box">
            <Search size={16} />
            <input value={search} onChange={(event) => setSearch(event.target.value)} placeholder="搜索日志内容或字段…" />
          </div>
        </div>
        <div className="toolbar-actions">
          <label className="check-row check-row-inline">
            <input type="checkbox" checked={autoScroll} onChange={(event) => setAutoScroll(event.target.checked)} />
            <span>自动滚动</span>
          </label>
          <button type="button" className="btn btn-secondary" onClick={() => setPaused((v) => !v)}>
            {paused ? <Play size={15} /> : <Pause size={15} />}
            {paused ? '继续' : '暂停'}
          </button>
          <button type="button" className="btn btn-secondary" onClick={exportLogs} disabled={filtered.length === 0}>
            <Download size={15} />
            导出
          </button>
          <button type="button" className="btn btn-secondary" onClick={() => setLogs([])} disabled={logs.length === 0}>
            <Trash2 size={15} />
            清空
          </button>
        </div>
      </div>

      <Card padded={false} className="log-card">
        <div className="log-head">
          <div className="log-head-title">
            <ScrollText size={16} />
            <span>内核日志</span>
          </div>
          <div className="log-head-meta">
            <span>服务端级别 ≥ {level}</span>
            <span>·</span>
            <span>缓存 {logs.length} 条</span>
            <span>·</span>
            <span>当前显示 {filtered.length} 条</span>
            {paused && <Badge tone="warning">已暂停</Badge>}
          </div>
        </div>
        <div className="log-scroll" ref={containerRef}>
          {filtered.length === 0 ? (
            <EmptyState
              icon={<ScrollText size={24} />}
              title={logs.length === 0 ? '等待日志输出…' : '没有符合筛选条件的日志'}
              description={logs.length === 0 ? '内核产生日志时会实时显示在这里。' : '尝试修改搜索关键词或调整日志级别。'}
            />
          ) : (
            <div className="log-lines">
              {filtered.map((entry, index) => (
                <div key={`${entry.time}-${index}`} className={classNames('log-line', `log-${entry.type}`)}>
                  <span className="log-time">
                    {entry.timeText ?? (entry.time ? formatTime(new Date(entry.time)) : '--:--:--')}
                  </span>
                  <span className={classNames('log-level', `log-level-${entry.type}`)}>
                    {LOG_LEVEL_LABELS[entry.type] ?? entry.type.toUpperCase()}
                  </span>
                  <span className="log-payload">
                    {entry.payload}
                    {entry.fields && entry.fields.length > 0 && (
                      <span className="log-fields">
                        {entry.fields.map((field, fieldIndex) => (
                          <span className="log-field" key={`${field.key}-${fieldIndex}`}>
                            <span className="log-field-key">{field.key}</span>
                            <span>=</span>
                            <span className="log-field-value">{field.value}</span>
                          </span>
                        ))}
                      </span>
                    )}
                  </span>
                </div>
              ))}
            </div>
          )}
        </div>
      </Card>
    </div>
  );
}
