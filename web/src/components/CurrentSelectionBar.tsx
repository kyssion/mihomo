import { useMemo } from 'react';
import { ArrowRight, CloudDownload, FileText, HardDrive, Link2, Waypoints } from 'lucide-react';
import { api } from '../lib/api';
import { usePoll } from '../lib/hooks';
import { isGroupType, maskURL } from '../lib/format';
import { useApp } from '../context/AppContext';
import { Badge, Card, Spinner } from './ui';
import type { ConfigSourcesResponse, Proxy } from '../types';

interface SelectionData {
  source: ConfigSourcesResponse;
  proxies: Record<string, Proxy>;
}

function buildSelectionChain(name: string, proxies: Record<string, Proxy>, seen: Set<string>): string[] {
  if (!name) return [];
  if (seen.has(name)) return [name];
  seen.add(name);
  const proxy = proxies[name];
  if (!proxy) return [name];
  if (isGroupType(proxy.type) && proxy.now) {
    return [name, ...buildSelectionChain(proxy.now, proxies, seen)];
  }
  return [name];
}

export function CurrentSelectionBar() {
  const { config } = useApp();
  const mode = config?.mode ?? 'rule';

  const poll = usePoll<SelectionData>(async () => {
    const [source, proxyRes] = await Promise.all([
      api.get<ConfigSourcesResponse>('/config-sources'),
      api.get<{ proxies: Record<string, Proxy> }>('/proxies'),
    ]);
    return { source, proxies: proxyRes.proxies ?? {} };
  }, 5000);

  const data = poll.data;

  const { activeSource, fallbackFrom } = useMemo(() => {
    if (!data?.source) return { activeSource: null, fallbackFrom: null };
    const list = data.source.sources ?? [];
    const configured = list.find((src) => src.name === data.source.active) ?? list.find((src) => src.active) ?? null;
    const running = list.find((src) => src.name === data.source.current) ?? configured;
    const fallback =
      !data.source.explicit && configured && running && configured.name !== running.name
        ? configured
        : null;
    return { activeSource: running, fallbackFrom: fallback };
  }, [data]);

  const selections = useMemo(() => {
    const proxies = data?.proxies ?? {};
    let groups = Object.values(proxies).filter((proxy) => isGroupType(proxy.type) && !proxy.hidden && !!proxy.now);
    if (mode !== 'global') {
      const withoutGlobal = groups.filter((group) => group.name !== 'GLOBAL');
      if (withoutGlobal.length > 0) groups = withoutGlobal;
    }
    return groups.map((group) => {
      const chain = buildSelectionChain(group.name, proxies, new Set());
      return {
        group: group.name,
        value: chain.length > 1 ? chain.slice(1).join(' → ') : group.now || '—',
        full: chain.join(' → '),
      };
    });
  }, [data, mode]);

  if (!data) {
    if (poll.error) return null;
    return (
      <Card className="selection-summary-card">
        <div className="selection-loading">
          <Spinner size={14} /> 正在读取当前选择…
        </div>
      </Card>
    );
  }

  const explicit = data.source.explicit;
  const sourceName = explicit ? 'CLI 显式配置' : activeSource?.name || data.source.active || '—';
  const sourceTarget = explicit
    ? '使用启动参数 -f / -config / stdin 指定的配置'
    : activeSource?.type === 'remote'
      ? maskURL(activeSource.url)
      : activeSource?.path || '';
  const sourceBadge = explicit ? (
    <Badge tone="warning">CLI 覆盖</Badge>
  ) : activeSource ? (
    <Badge tone={activeSource.type === 'remote' ? 'accent' : 'info'}>
      {activeSource.type === 'remote' ? '远程订阅' : '本地文件'}
    </Badge>
  ) : null;
  const modeLabel = mode === 'global' ? '全局模式' : mode === 'direct' ? '直连模式' : '规则模式';

  return (
    <Card className="selection-summary-card">
      <div className="selection-summary-grid">
        <div className="selection-block">
          <div className="selection-block-head">
            <span className="selection-icon">
              {explicit ? (
                <Link2 size={15} />
              ) : activeSource?.type === 'remote' ? (
                <CloudDownload size={15} />
              ) : (
                <HardDrive size={15} />
              )}
            </span>
            <span className="selection-label">当前配置源</span>
            {sourceBadge}
            {activeSource?.fromCache && <Badge tone="warning">使用缓存</Badge>}
          {fallbackFrom && (
            <Badge tone="warning" className="fallback-badge">回退运行（已启用 {fallbackFrom.name}）</Badge>
          )}
          </div>
          <div className="selection-source-main">
            <strong title={sourceName}>{sourceName}</strong>
            {sourceTarget && (
              <span className="mono selection-source-target" title={sourceTarget}>
                {activeSource?.type === 'local' && <FileText size={11} />} {sourceTarget}
              </span>
            )}
          </div>
        </div>

        <div className="selection-block selection-block-proxies">
          <div className="selection-block-head">
            <span className="selection-icon selection-icon-proxy">
              <Waypoints size={15} />
            </span>
            <span className="selection-label">当前代理线路</span>
            <Badge tone={mode === 'global' ? 'accent' : 'neutral'}>{modeLabel}</Badge>
          </div>
          <div className="selection-chips">
            {selections.length > 0 ? (
              selections.map((item) => (
                <span key={item.group} className="selection-chip" title={`${item.group} → ${item.full}`}>
                  <span className="selection-chip-group">{item.group}</span>
                  <ArrowRight size={11} />
                  <strong className="selection-chip-value">{item.value}</strong>
                </span>
              ))
            ) : (
              <span className="muted selection-empty">
                {mode === 'direct' ? '当前为直连模式 (DIRECT)' : '暂无代理组选择'}
              </span>
            )}
          </div>
        </div>
      </div>
    </Card>
  );
}
