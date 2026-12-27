import { useEffect, useMemo, useState, type ReactNode } from 'react';
import {
  AlertTriangle,
  CheckCheck,
  ChevronDown,
  ChevronRight,
  ExternalLink,
  Info,
  Layers,
  ListTree,
  RefreshCw,
  RotateCcw,
  Search,
} from 'lucide-react';
import { api } from '../lib/api';
import { usePoll } from '../lib/hooks';
import { classNames, formatRelative } from '../lib/format';
import { getHashQueryParam } from '../lib/navigation';
import { useApp } from '../context/AppContext';
import { Badge, Card, EmptyState, Segmented, Spinner, Toggle } from '../components/ui';
import type { RuleItem, RulesResponse } from '../types';

type StatsWindow = '0' | '60' | '300';

const WINDOW_LABELS: Record<StatsWindow, string> = {
  '0': '累计',
  '60': '近 1 分钟',
  '300': '近 5 分钟',
};

const BUILTIN_TARGETS = new Set(['DIRECT', 'REJECT', 'REJECT-DROP', 'PASS']);

function ruleTypeTone(type: string): 'neutral' | 'accent' | 'success' | 'warning' | 'danger' | 'info' {
  const upper = type.toUpperCase();
  if (upper.includes('DOMAIN') || upper === 'GEOSITE' || upper === 'RULESET') return 'accent';
  if (upper.includes('IP') || upper === 'GEOIP' || upper === 'IPASN') return 'info';
  if (upper === 'MATCH' || upper === 'AND' || upper === 'OR' || upper === 'NOT' || upper === 'SUBRULES') return 'warning';
  if (upper.includes('PROCESS') || upper.includes('UID')) return 'success';
  if (upper.includes('PORT') || upper === 'NETWORK' || upper === 'DSCP') return 'neutral';
  return 'neutral';
}

function ruleTargetHref(rule: RuleItem): string | null {
  if (!rule.proxy || BUILTIN_TARGETS.has(rule.proxy) || rule.type.toUpperCase() === 'SUBRULES') {
    return null;
  }
  return `#/proxies?search=${encodeURIComponent(rule.proxy)}`;
}

function ruleProviderHref(rule: RuleItem): string | null {
  if (rule.type.toUpperCase() !== 'RULESET' || !rule.payload) return null;
  return `#/providers?tab=rule&search=${encodeURIComponent(rule.payload)}`;
}

function TargetBadge({ rule }: { rule: RuleItem }) {
  const href = ruleTargetHref(rule);
  if (!href) return <Badge>{rule.proxy || '—'}</Badge>;
  return (
    <a className="badge-link" href={href} title="跳转到代理组 / 节点">
      <Badge>{rule.proxy}</Badge>
      <ExternalLink size={12} />
    </a>
  );
}

function PayloadCell({ rule }: { rule: RuleItem }) {
  const providerHref = ruleProviderHref(rule);
  return (
    <span className="rule-payload-wrap">
      <span className="mono">{rule.payload || <span className="muted">（无，兜底规则）</span>}</span>
      {providerHref && (
        <a className="payload-provider-link" href={providerHref} title="跳转到规则 Provider">
          <Badge tone="info">Provider</Badge>
          <ExternalLink size={12} />
        </a>
      )}
    </span>
  );
}

function SectionTitle({ icon, children }: { icon: ReactNode; children: ReactNode }) {
  return (
    <span className="title-with-icon">
      {icon}
      {children}
    </span>
  );
}

export function RulesPage() {
  const { toast } = useApp();
  const [search, setSearch] = useState(() => getHashQueryParam('search'));
  const [typeFilter, setTypeFilter] = useState('all');
  const [statusFilter, setStatusFilter] = useState<'all' | 'enabled' | 'disabled'>('all');
  const [statsWindow, setStatsWindow] = useState<StatsWindow>('60');
  const [toggling, setToggling] = useState<string | null>(null);
  const [resetting, setResetting] = useState(false);
  const [enablingAll, setEnablingAll] = useState(false);
  const [limit, setLimit] = useState(200);
  const [expandedGroups, setExpandedGroups] = useState<Record<string, boolean>>({});

  useEffect(() => {
    const onHashChange = () => setSearch(getHashQueryParam('search'));
    window.addEventListener('hashchange', onHashChange);
    return () => window.removeEventListener('hashchange', onHashChange);
  }, []);

  const poll = usePoll<RulesResponse>(
    () => api.get<RulesResponse>(`/rules?window=${statsWindow}`),
    10000,
    [statsWindow],
  );
  const rules = poll.data?.rules ?? [];
  const subRules = poll.data?.subRules ?? {};
  const subRuleNames = useMemo(() => Object.keys(subRules).sort((a, b) => a.localeCompare(b, 'zh-CN')), [subRules]);

  const types = useMemo(() => {
    const set = new Set<string>();
    for (const rule of rules) set.add(rule.type);
    for (const group of Object.values(subRules)) {
      for (const rule of group ?? []) set.add(rule.type);
    }
    return Array.from(set).sort();
  }, [rules, subRules]);

  const matchesKeywordType = (rule: RuleItem) => {
    if (typeFilter !== 'all' && rule.type !== typeFilter) return false;
    const keyword = search.trim().toLowerCase();
    if (keyword) {
      const text = `${rule.type} ${rule.payload} ${rule.proxy}`.toLowerCase();
      if (!text.includes(keyword)) return false;
    }
    return true;
  };

  const filtered = useMemo(() => {
    return rules.filter((rule) => {
      if (!matchesKeywordType(rule)) return false;
      const disabled = !!rule.extra?.disabled;
      if (statusFilter === 'enabled' && disabled) return false;
      if (statusFilter === 'disabled' && !disabled) return false;
      return true;
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [rules, search, typeFilter, statusFilter]);

  const stats = useMemo(() => {
    let disabled = 0;
    let hits = 0;
    let windowHits = 0;
    for (const rule of rules) {
      if (rule.extra?.disabled) disabled++;
      hits += rule.extra?.hitCount ?? 0;
      windowHits += rule.extra?.windowHits ?? 0;
    }
    return { total: rules.length, disabled, hits, windowHits };
  }, [rules]);

  const toggleRule = async (rule: RuleItem) => {
    const nextDisabled = !rule.extra?.disabled;
    const key = `top:${rule.index}`;
    setToggling(key);
    try {
      await api.patch('/rules/disable', { [rule.index]: nextDisabled });
      poll.setData((prev) =>
        prev
          ? {
              ...prev,
              rules: prev.rules.map((item) =>
                item.index === rule.index && item.extra
                  ? { ...item, extra: { ...item.extra, disabled: nextDisabled } }
                  : item,
              ),
            }
          : prev,
      );
      toast(`${rule.type} 规则已${nextDisabled ? '禁用并持久化' : '启用并同步'}`, 'success');
    } catch (err) {
      toast((err as Error).message || '更新规则失败', 'error');
    } finally {
      setToggling(null);
    }
  };

  const toggleSubRule = async (group: string, rule: RuleItem) => {
    const nextDisabled = !rule.extra?.disabled;
    const key = `sub:${group}:${rule.index}`;
    setToggling(key);
    try {
      await api.patch('/rules/disable', { subRules: { [group]: { [rule.index]: nextDisabled } } });
      poll.setData((prev) =>
        prev
          ? {
              ...prev,
              subRules: {
                ...(prev.subRules ?? {}),
                [group]: (prev.subRules?.[group] ?? []).map((item) =>
                  item.index === rule.index && item.extra
                    ? { ...item, extra: { ...item.extra, disabled: nextDisabled } }
                    : item,
                ),
              },
            }
          : prev,
      );
      toast(`子规则 ${group}[${rule.index}] 已${nextDisabled ? '禁用并持久化' : '启用并同步'}`, 'success');
    } catch (err) {
      toast((err as Error).message || '更新子规则失败', 'error');
    } finally {
      setToggling(null);
    }
  };

  const enableAllRules = async () => {
    setEnablingAll(true);
    try {
      await api.delete('/rules/disable');
      poll.setData((prev) => {
        if (!prev) return prev;
        const nextSubRules: Record<string, RuleItem[]> = {};
        for (const [group, items] of Object.entries(prev.subRules ?? {})) {
          nextSubRules[group] = items.map((item) =>
            item.extra ? { ...item, extra: { ...item.extra, disabled: false } } : item,
          );
        }
        return {
          ...prev,
          rules: prev.rules.map((item) =>
            item.extra ? { ...item, extra: { ...item.extra, disabled: false } } : item,
          ),
          subRules: nextSubRules,
        };
      });
      toast('已启用全部规则并清除持久化禁用状态', 'success');
      poll.refresh();
    } catch (err) {
      toast((err as Error).message || '启用全部规则失败', 'error');
    } finally {
      setEnablingAll(false);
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

  const jumpToSubRule = (name: string) => {
    setExpandedGroups((prev) => ({ ...prev, [name]: true }));
    window.requestAnimationFrame(() => {
      const target = document.getElementById(`subrule-${encodeURIComponent(name)}`);
      target?.scrollIntoView({ behavior: 'smooth', block: 'center' });
      target?.classList.add('subrule-group-highlight');
      window.setTimeout(() => target?.classList.remove('subrule-group-highlight'), 1500);
    });
  };

  const renderSubRuleGroups = () => {
    if (subRuleNames.length === 0) return null;
    return (
      <Card
        title={<SectionTitle icon={<Layers size={17} />}>子规则组 (sub-rules)</SectionTitle>}
        subtitle={`共 ${subRuleNames.length} 个子规则组；主规则中的 SubRules 匹配后按对应子规则组继续匹配`}
        padded={false}
      >
        <div className="subrule-groups">
          {subRuleNames.map((name) => {
            const allItems = subRules[name] ?? [];
            const items = allItems.filter((rule) => {
              if (!matchesKeywordType(rule)) return false;
              const disabled = !!rule.extra?.disabled;
              if (statusFilter === 'enabled' && disabled) return false;
              if (statusFilter === 'disabled' && !disabled) return false;
              return true;
            });
            const open = expandedGroups[name] ?? true;
            return (
              <div className="subrule-group" id={`subrule-${encodeURIComponent(name)}`} key={name}>
                <div className="subrule-head">
                  <button
                    type="button"
                    className="collapse-btn subrule-toggle"
                    onClick={() => setExpandedGroups((prev) => ({ ...prev, [name]: !open }))}
                  >
                    {open ? <ChevronDown size={16} /> : <ChevronRight size={16} />}
                    <strong className="mono">{name}</strong>
                    <Badge tone={open ? 'accent' : 'neutral'}>{allItems.length} 条</Badge>
                    {search.trim() && items.length !== allItems.length && (
                      <span className="muted">匹配 {items.length}</span>
                    )}
                  </button>
                </div>
                {open && (
                  items.length === 0 ? (
                    <div className="muted subrule-empty">
                      {allItems.length === 0 ? '该子规则组为空' : '没有匹配当前搜索或类型筛选的子规则'}
                    </div>
                  ) : (
                    <div className="table-scroll">
                      <table className="data-table rules-table subrules-table">
                        <thead>
                          <tr>
                            <th>#</th>
                            <th>类型</th>
                            <th>匹配内容</th>
                            <th>目标</th>
                            <th>大小</th>
                            <th>命中 / 未命中{statsWindow !== '0' ? `（${windowLabel}）` : ''}</th>
                            <th>状态</th>
                          </tr>
                        </thead>
                        <tbody>
                          {items.map((rule) => {
                            const disabled = !!rule.extra?.disabled;
                            const togglingKey = `sub:${name}:${rule.index}`;
                            return (
                              <tr key={`${name}-${rule.index}`} className={classNames(disabled && 'row-disabled')}>
                                <td className="mono muted">{rule.index}</td>
                                <td>
                                  <Badge tone={ruleTypeTone(rule.type)}>{rule.type}</Badge>
                                </td>
                                <td className="cell-payload">
                                  <PayloadCell rule={rule} />
                                </td>
                                <td>
                                  <TargetBadge rule={rule} />
                                </td>
                                <td className="mono muted">{rule.size >= 0 ? rule.size.toLocaleString() : '—'}</td>
                                <td>
                                  {rule.extra ? (
                                    <div className="hit-cell">
                                      <div>
                                        <span className="hit-count" title={`最后命中：${rule.extra.hitAt || '从未'}`}>
                                          {rule.extra.hitCount.toLocaleString()}
                                        </span>
                                        <span className="muted"> / {rule.extra.missCount.toLocaleString()}</span>
                                      </div>
                                      {statsWindow !== '0' && (
                                        <div className="window-hit-count">
                                          {windowLabel}：{(rule.extra.windowHits ?? 0).toLocaleString()} /{' '}
                                          {(rule.extra.windowMisses ?? 0).toLocaleString()}
                                        </div>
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
                                      disabled={toggling === togglingKey}
                                      onChange={() => void toggleSubRule(name, rule)}
                                      label={`${name} 子规则开关`}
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
                  )
                )}
              </div>
            );
          })}
        </div>
      </Card>
    );
  };

  const visible = filtered.slice(0, limit);
  const windowLabel = WINDOW_LABELS[statsWindow];

  return (
    <div className="page-stack">
      <div className="summary-row">
        <div className="summary-chip">
          <span>规则总数</span>
          <strong>{stats.total}</strong>
        </div>
        <div className="summary-chip">
          <span>已禁用（持久化）</span>
          <strong>{stats.disabled}</strong>
        </div>
        <div className="summary-chip">
          <span>累计命中</span>
          <strong>{stats.hits.toLocaleString()}</strong>
        </div>
        {statsWindow !== '0' && (
          <div className="summary-chip">
            <span>{windowLabel}命中</span>
            <strong>{stats.windowHits.toLocaleString()}</strong>
          </div>
        )}
        <div className="summary-chip">
          <span>当前筛选</span>
          <strong>{filtered.length}</strong>
        </div>
      </div>

      <div className="rules-persist-hint">
        <Info size={15} />
        <span>
          规则启用/禁用状态按「规则类型 + 匹配内容 + 目标」稳定标识保存在本地 <code>service.yaml</code>，
          配置重载或重启后仍保持；点击「全部启用」可清除持久化禁用状态并还原。
        </span>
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
            <Segmented<StatsWindow>
              value={statsWindow}
              options={[
                { value: '60', label: '近 1 分钟' },
                { value: '300', label: '近 5 分钟' },
                { value: '0', label: '累计' },
              ]}
              onChange={setStatsWindow}
            />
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
            <button
              type="button"
              className="btn btn-secondary"
              onClick={() => void enableAllRules()}
              disabled={enablingAll}
              title="启用全部规则并清除 service.yaml 中持久化的禁用记录"
            >
              {enablingAll ? <Spinner /> : <CheckCheck size={15} />}
              全部启用
            </button>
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
        ) : poll.error && !poll.data ? (
          <EmptyState
            icon={<AlertTriangle size={24} />}
            title="加载规则失败"
            description={poll.error.message}
          />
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
                  <th>命中 / 未命中{statsWindow !== '0' ? `（${windowLabel}）` : ''}</th>
                  <th>状态</th>
                </tr>
              </thead>
              <tbody>
                {visible.map((rule) => {
                  const disabled = !!rule.extra?.disabled;
                  const isSubRule = rule.type.toUpperCase() === 'SUBRULES';
                  return (
                    <tr key={rule.index} className={classNames(disabled && 'row-disabled')}>
                      <td className="mono muted">{rule.index}</td>
                      <td>
                        <Badge tone={ruleTypeTone(rule.type)}>{rule.type}</Badge>
                      </td>
                      <td className="cell-payload">
                        {isSubRule && subRules[rule.payload] ? (
                          <button
                            type="button"
                            className="link-btn subrule-jump-btn"
                            onClick={() => jumpToSubRule(rule.payload)}
                            title="跳转到对应子规则组"
                          >
                            <span className="mono">{rule.payload}</span>
                            <Layers size={13} />
                          </button>
                        ) : (
                          <PayloadCell rule={rule} />
                        )}
                      </td>
                      <td>
                        {isSubRule ? (
                          <Badge tone="warning">子规则组 {rule.proxy}</Badge>
                        ) : (
                          <TargetBadge rule={rule} />
                        )}
                      </td>
                      <td className="mono muted">{rule.size >= 0 ? rule.size.toLocaleString() : '—'}</td>
                      <td>
                        {rule.extra ? (
                          <div className="hit-cell">
                            <div>
                              <span className="hit-count" title={`最后命中：${rule.extra.hitAt || '从未'}`}>
                                {rule.extra.hitCount.toLocaleString()}
                              </span>
                              <span className="muted"> / {rule.extra.missCount.toLocaleString()}</span>
                            </div>
                            {statsWindow !== '0' && (
                              <div className="window-hit-count" title={`${windowLabel}内命中 / 未命中`}>
                                {windowLabel}：{(rule.extra.windowHits ?? 0).toLocaleString()} / {(rule.extra.windowMisses ?? 0).toLocaleString()}
                              </div>
                            )}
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
                            disabled={toggling === `top:${rule.index}`}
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

      {renderSubRuleGroups()}
    </div>
  );
}
