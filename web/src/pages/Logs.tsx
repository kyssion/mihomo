import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Pause, Play, ScrollText, Search, Trash2 } from 'lucide-react';
import { useWebSocket } from '../lib/hooks';
import { classNames, formatTime, LOG_LEVEL_LABELS, LOG_LEVEL_ORDER } from '../lib/format';
import { Badge, Card, EmptyState } from '../components/ui';
import type { LogEntry } from '../types';

const MAX_LOGS = 2000;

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

  const onData = useCallback((entry: LogEntry) => {
    if (pausedRef.current) return;
    const item: LogEntry = { ...entry, time: Date.now() };
    setLogs((prev) => {
      const next = [...prev, item];
      if (next.length > MAX_LOGS) next.splice(0, next.length - MAX_LOGS);
      return next;
    });
  }, []);

  const status = useWebSocket<LogEntry>('/logs?level=debug', onData);

  const filtered = useMemo(() => {
    const minLevel = LOG_LEVEL_ORDER[level] ?? 0;
    const keyword = search.trim().toLowerCase();
    return logs.filter((entry) => {
      const entryLevel = LOG_LEVEL_ORDER[entry.type] ?? 1;
      if (entryLevel < minLevel) return false;
      if (keyword && !entry.payload.toLowerCase().includes(keyword)) return false;
      return true;
    });
  }, [logs, level, search]);

  useEffect(() => {
    if (!autoScroll || paused) return;
    const el = containerRef.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [filtered, autoScroll, paused]);

  return (
    <div className="page-stack">
      <div className="toolbar">
        <div className="toolbar-actions toolbar-actions-left">
          <div className="stream-state">
            <span className={status === 'open' ? 'dot dot-green' : 'dot dot-amber'} />
            <span>{status === 'open' ? '实时接收中' : '连接中…'}</span>
          </div>
          <select className="select" value={level} onChange={(event) => setLevel(event.target.value)}>
            <option value="debug">DEBUG 及以上</option>
            <option value="info">INFO 及以上</option>
            <option value="warning">WARNING 及以上</option>
            <option value="error">ERROR 及以上</option>
          </select>
          <div className="search-box">
            <Search size={16} />
            <input value={search} onChange={(event) => setSearch(event.target.value)} placeholder="搜索日志内容…" />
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
              description={logs.length === 0 ? '内核产生日志时会实时显示在这里。' : '尝试调低日志级别或修改搜索关键词。'}
            />
          ) : (
            <div className="log-lines">
              {filtered.map((entry, index) => (
                <div key={`${entry.time}-${index}`} className={classNames('log-line', `log-${entry.type}`)}>
                  <span className="log-time">{entry.time ? formatTime(new Date(entry.time)) : '--:--:--'}</span>
                  <span className={classNames('log-level', `log-level-${entry.type}`)}>
                    {LOG_LEVEL_LABELS[entry.type] ?? entry.type.toUpperCase()}
                  </span>
                  <span className="log-payload">{entry.payload}</span>
                </div>
              ))}
            </div>
          )}
        </div>
      </Card>
    </div>
  );
}
