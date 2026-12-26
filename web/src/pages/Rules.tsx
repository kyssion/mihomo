import { useMemo, useState } from 'react';
import { ListTree, RefreshCw, RotateCcw, Search } from 'lucide-react';
import { api } from '../lib/api';
import { usePoll } from '../lib/hooks';
import { classNames, formatRelative } from '../lib/format';
import { useApp } from '../context/AppContext';
import { Badge, Card, EmptyState, Spinner, Toggle } from '../components/ui';
import type { RuleItem } from '../types';

function ruleTypeTone(type: string): 'neutral' | 'accent' | 'success' | 'warning' | 'danger' | 'info' {
  const upper = type.toUpperCase();
  if (upper.includes('DOMAIN') || upper === 'GEOSITE' || upper === 'RULE-SET' || upper === 'RULE-SET') return 'accent';
  if (upper.includes('IP') || upper === 'GEOIP' || upper === 'IP-ASN') return 'info';
  if (upper === 'MATCH' || upper === 'AND' || upper === 'OR' || upper === 'NOT' || upper === 'SUB-RULE') return 'warning';
  if (upper.includes('PROCESS') || upper.includes('UID')) return 'success';
  if (upper.includes('PORT') || upper === 'NETWORK' || upper === 'DSCP') return 'neutral';
  return 'neutral';
}

export function RulesPage() {
  const { toast } = useApp();
  const [search, setSearch] = useState('');
  const [typeFilter, setTypeFilter] = useState('all');
  const [statusFilter, setStatusFilter] = useState<'all' | 'enabled' | 'disabled'>('all');
  const [toggling, setToggling] = useState<number | null>(null);
  const [resetting, setResetting] = useState(false);
  const [limit, setLimit] = useState(200);

  const poll = usePoll(() => api.get<{ rules: RuleItem[] }>('/rules'), 10000);
  const rules = poll.data?.rules ?? [];

  const types = useMemo(() => {
    const set = new Set<string>();
    for (const rule of rules) set.add(rule.type);
    return Array.from(set).sort();
  }, [rules]);

  const filtered = useMemo(() => {
    const keyword = search.trim().toLowerCase();
    return rules.filter((rule) => {
      if (typeFilter !== 'all' && rule.type !== typeFilter) return false;
      const disabled = !!rule.extra?.disabled;
      if (statusFilter === 'enabled' && disabled) return false;
      if (statusFilter === 'disabled' && !disabled) return false;
      if (keyword) {
        const text = `${rule.type} ${rule.payload} ${rule.proxy}`.toLowerCase();
        if (!text.includes(keyword)) return false;
      }
      return true;
    });
  }, [rules, search, typeFilter, statusFilter]);

  const stats = useMemo(() => {
    let disabled = 0;
    let hits = 0;
    for (const rule of rules) {
      if (rule.extra?.disabled) disabled++;
      hits += rule.extra?.hitCount ?? 0;
    }
    return { total: rules.length, disabled, hits };
  }, [rules]);

  const toggleRule = async (rule: RuleItem) => {
    const nextDisabled = !rule.extra?.disabled;
    setToggling(rule.index);
    try {
      await api.patch('/rules/disable', { [rule.index]: nextDisabled });
      poll.setData((prev) =>
        prev
          ? {
              rules: prev.rules.map((item) =>
                item.index === rule.index && item.extra
                  ? { ...item, extra: { ...item.extra, disabled: nextDisabled } }
                  : item,
              ),
            }
          : prev,
      );
      toast(`${rule.type} 规则已${nextDisabled ? '禁用' : '启用'}`, 'success');
    } catch (err) {
      toast((err as Error).message || '更新规则失败', 'error');
    } finally {
      setToggling(null);
    }
  };

  const resetStats = async () => {
    setResetting(true);
    try {
      await api.post('/rules/reset');
      poll.refresh();
      toast('规则命中统计已重置', 'success');
    } catch (err) {
      toast((err as Error).message || '重置统计失败', 'error');
    } finally {
      setResetting(false);
    }
  };

  const visible = filtered.slice(0, limit);

  return (
    <div className="page-stack">
      <div className="summary-row">
        <div className="summary-chip">
          <span>规则总数</span>
          <strong>{stats.total}</strong>
        </div>
        <div className="summary-chip">
          <span>已禁用</span>
          <strong>{stats.disabled}</strong>
        </div>
        <div className="summary-chip">
          <span>累计命中</span>
          <strong>{stats.hits}</strong>
        </div>
        <div className="summary-chip">
          <span>当前筛选</span>
          <strong>{filtered.length}</strong>
        </div>
      </div>

      <Card padded={false}>
        <div className="toolbar toolbar-padded">
          <div className="search-box">
            <Search size={16} />
            <input
              value={search}
              onChange={(event) => setSearch(event.target.value)}
              placeholder="搜索规则类型、内容或目标代理…"
            />
          </div>
          <div className="toolbar-actions">
            <select className="select" value={typeFilter} onChange={(event) => setTypeFilter(event.target.value)}>
              <option value="all">全部类型</option>
              {types.map((type) => (
                <option key={type} value={type}>
                  {type}
                </option>
              ))}
            </select>
            <select
              className="select"
              value={statusFilter}
              onChange={(event) => setStatusFilter(event.target.value as 'all' | 'enabled' | 'disabled')}
            >
              <option value="all">全部状态</option>
              <option value="enabled">已启用</option>
              <option value="disabled">已禁用</option>
            </select>
            <button type="button" className="btn btn-secondary" onClick={() => void resetStats()} disabled={resetting}>
              {resetting ? <Spinner /> : <RotateCcw size={15} />}
              重置统计
            </button>
            <button type="button" className="btn btn-secondary" onClick={() => poll.refresh()} disabled={poll.refreshing}>
              {poll.refreshing ? <Spinner /> : <RefreshCw size={15} />}
              刷新
            </button>
          </div>
        </div>

        {poll.loading && !poll.data ? (
          <div className="center-loading">
            <Spinner size={22} /> 正在加载规则…
          </div>
        ) : rules.length === 0 ? (
          <EmptyState icon={<ListTree size={24} />} title="暂无规则" description="当前配置中没有加载任何规则。" />
        ) : filtered.length === 0 ? (
          <EmptyState title="没有匹配的规则" description="调整筛选条件或搜索关键词后重试。" />
        ) : (
          <div className="table-scroll">
            <table className="data-table rules-table">
              <thead>
                <tr>
                  <th>#</th>
                  <th>类型</th>
                  <th>匹配内容</th>
                  <th>目标</th>
                  <th>大小</th>
                  <th>命中 / 未命中</th>
                  <th>状态</th>
                </tr>
              </thead>
              <tbody>
                {visible.map((rule) => {
                  const disabled = !!rule.extra?.disabled;
                  return (
                    <tr key={rule.index} className={classNames(disabled && 'row-disabled')}>
                      <td className="mono muted">{rule.index}</td>
                      <td>
                        <Badge tone={ruleTypeTone(rule.type)}>{rule.type}</Badge>
                      </td>
                      <td className="cell-payload">
                        <span className="mono">{rule.payload || <span className="muted">（无，兜底规则）</span>}</span>
                      </td>
                      <td>
                        <Badge>{rule.proxy}</Badge>
                      </td>
                      <td className="mono muted">{rule.size >= 0 ? rule.size.toLocaleString() : '—'}</td>
                      <td>
                        {rule.extra ? (
                          <div className="hit-cell">
                            <span className="hit-count" title={`最后命中：${rule.extra.hitAt || '从未'}`}>
                              {rule.extra.hitCount.toLocaleString()}
                            </span>
                            <span className="muted">/ {rule.extra.missCount.toLocaleString()}</span>
                            {rule.extra.hitAt && new Date(rule.extra.hitAt).getTime() > 0 && (
                              <div className="target-sub muted">{formatRelative(rule.extra.hitAt)}</div>
                            )}
                          </div>
                        ) : (
                          <span className="muted">—</span>
                        )}
                      </td>
                      <td>
                        <div className="rule-status-cell">
                          <Toggle
                            checked={!disabled}
                            disabled={toggling === rule.index}
                            onChange={() => void toggleRule(rule)}
                            label={`${rule.type} 规则开关`}
                          />
                          <span className="muted">{disabled ? '已禁用' : '启用'}</span>
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}

        {filtered.length > limit && (
          <div className="load-more">
            <button type="button" className="btn btn-secondary" onClick={() => setLimit((v) => v + 200)}>
              显示更多（剩余 {filtered.length - limit} 条）
            </button>
          </div>
        )}
      </Card>
    </div>
  );
}
