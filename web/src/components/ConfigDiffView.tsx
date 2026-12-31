import { CheckCircle2 } from 'lucide-react';
import { classNames, formatDateTime, hasRealTime } from '../lib/format';
import { Badge } from './ui';
import type { ConfigDiff, DiffSection, NamedListDiff } from '../types';

function formatValue(value: unknown): string {
  if (value === null || value === undefined) return '—';
  if (typeof value === 'string') return value || '(空)';
  if (typeof value === 'number' || typeof value === 'boolean') return String(value);
  if (Array.isArray(value)) {
    if (value.length === 0) return '(空)';
    return value.map((item) => (typeof item === 'string' ? item : JSON.stringify(item))).join('\n');
  }
  try {
    return JSON.stringify(value);
  } catch {
    return String(value);
  }
}

function SectionRow({
  title,
  section,
  labels,
}: {
  title: string;
  section: DiffSection;
  labels?: Record<string, string>;
}) {
  const fields = section.fields ?? [];
  if (!section.changed || fields.length === 0) {
    return (
      <div className="diff-row">
        <div className="diff-row-head">
          <strong>{title}</strong>
          <span className="muted">无变化</span>
        </div>
      </div>
    );
  }
  return (
    <div className="diff-row diff-row-changed">
      <div className="diff-row-head">
        <strong>{title}</strong>
        <Badge tone="warning">{fields.length} 项变化</Badge>
      </div>
      <div className="diff-field-list">
        {fields.map((change) => {
          const fromText = formatValue(change.from);
          const toText = formatValue(change.to);
          return (
            <div className="diff-field-row" key={change.field}>
              <code className="diff-field-name">{labels?.[change.field] ?? change.field}</code>
              <span className="diff-value diff-value-from" title={fromText}>
                {fromText}
              </span>
              <span className="diff-arrow">→</span>
              <span className="diff-value diff-value-to" title={toText}>
                {toText}
              </span>
            </div>
          );
        })}
      </div>
    </div>
  );
}

function NamedSection({
  title,
  diff,
  itemLabel,
}: {
  title: string;
  diff: NamedListDiff;
  itemLabel: string;
}) {
  const added = diff.added ?? [];
  const removed = diff.removed ?? [];
  const changed = diff.changed ?? [];
  const hasChanges =
    diff.fromCount !== diff.toCount ||
    diff.addedCount > 0 ||
    diff.removedCount > 0 ||
    diff.changedCount > 0 ||
    !!diff.reordered;
  if (!hasChanges) {
    return (
      <div className="diff-row">
        <div className="diff-row-head">
          <strong>{title}</strong>
          <span className="muted">{diff.toCount} 项 · 无变化</span>
        </div>
      </div>
    );
  }
  return (
    <div className="diff-row diff-row-changed">
      <div className="diff-row-head">
        <strong>{title}</strong>
        <div className="diff-head-meta">
          <span className="mono">
            {diff.fromCount} → {diff.toCount}
          </span>
          {diff.addedCount > 0 && <Badge tone="success">+{diff.addedCount} 新增</Badge>}
          {diff.removedCount > 0 && <Badge tone="danger">-{diff.removedCount} 移除</Badge>}
          {diff.changedCount > 0 && <Badge tone="warning">~{diff.changedCount} 修改</Badge>}
          {diff.reordered && <Badge tone="warning">顺序变化</Badge>}
        </div>
      </div>
      <div className="diff-samples">
        {added.length > 0 && (
          <div className="diff-sample-group">
            <span className="diff-sample-label">新增{itemLabel}</span>
            <div className="diff-item-list">
              {added.map((item, index) => (
                <code className="diff-item diff-item-add" key={`add-${item}-${index}`} title={item}>
                  {item}
                </code>
              ))}
              {diff.addedCount > added.length && <span className="muted">等共 {diff.addedCount} 项</span>}
            </div>
          </div>
        )}
        {removed.length > 0 && (
          <div className="diff-sample-group">
            <span className="diff-sample-label">移除{itemLabel}</span>
            <div className="diff-item-list">
              {removed.map((item, index) => (
                <code className="diff-item diff-item-remove" key={`remove-${item}-${index}`} title={item}>
                  {item}
                </code>
              ))}
              {diff.removedCount > removed.length && <span className="muted">等共 {diff.removedCount} 项</span>}
            </div>
          </div>
        )}
        {changed.length > 0 && (
          <div className="diff-sample-group">
            <span className="diff-sample-label">修改{itemLabel}</span>
            <div className="diff-item-list">
              {changed.map((item, index) => (
                <code className="diff-item diff-item-change" key={`change-${item}-${index}`} title={item}>
                  {item}
                </code>
              ))}
              {diff.changedCount > changed.length && <span className="muted">等共 {diff.changedCount} 项</span>}
            </div>
          </div>
        )}
      </div>
    </div>
  );
}

export function ConfigDiffView({ diff }: { diff: ConfigDiff }) {
  const candidate = diff.candidate;
  const candidateLabel = candidate
    ? candidate.kind === 'source'
      ? `配置源 ${candidate.name ?? ''}${candidate.fromCache ? '（缓存快照）' : ''}`
      : candidate.kind === 'path'
        ? `文件 ${candidate.name ?? candidate.path ?? ''}`
        : '粘贴的 YAML 配置'
    : '';
  return (
    <div className="config-diff">
      {candidate && (
        <div className="diff-candidate">
          <span>{candidateLabel}</span>
          {diff.previewId && <span>预览有效期 5 分钟，配置变化后需重新预览</span>}
          {candidate.updatedAt && hasRealTime(candidate.updatedAt) && (
            <span>快照时间：{formatDateTime(candidate.updatedAt)}</span>
          )}
          {candidate.sha256 && <span className="mono">SHA-256 {candidate.sha256.slice(0, 12)}…</span>}
        </div>
      )}
      {!diff.changed ? (
        <div className="diff-empty">
          <CheckCircle2 size={15} /> 与当前运行配置无差异
        </div>
      ) : (
        <div className="diff-grid">
          <div className={classNames('diff-row', diff.mode.changed && 'diff-row-changed')}>
            <div className="diff-row-head">
              <strong>运行模式</strong>
              {!diff.mode.changed && <span className="muted">无变化（{diff.mode.to}）</span>}
              {diff.mode.changed && <Badge tone="warning">已变化</Badge>}
            </div>
            {diff.mode.changed && (
              <div className="diff-field-row">
                <code className="diff-field-name">mode</code>
                <span className="diff-value diff-value-from">{diff.mode.from}</span>
                <span className="diff-arrow">→</span>
                <span className="diff-value diff-value-to">{diff.mode.to}</span>
              </div>
            )}
          </div>
          <NamedSection title="代理节点" diff={diff.proxies} itemLabel="节点" />
          <NamedSection title="策略组" diff={diff.proxyGroups} itemLabel="策略组" />
          <NamedSection title="规则" diff={diff.rules} itemLabel="规则" />
          <div className={classNames('diff-row', (diff.providers.proxyProviders.addedCount > 0 ||
            diff.providers.proxyProviders.removedCount > 0 ||
            diff.providers.proxyProviders.changedCount > 0 ||
            diff.providers.ruleProviders.addedCount > 0 ||
            diff.providers.ruleProviders.removedCount > 0 ||
            diff.providers.ruleProviders.changedCount > 0 ||
            diff.providers.proxyProviders.fromCount !== diff.providers.proxyProviders.toCount ||
            diff.providers.ruleProviders.fromCount !== diff.providers.ruleProviders.toCount) && 'diff-row-changed')}>
            <div className="diff-row-head">
              <strong>Provider</strong>
            </div>
            <div className="diff-provider-grid">
              <NamedSection title="代理 Provider" diff={diff.providers.proxyProviders} itemLabel="Provider" />
              <NamedSection title="规则 Provider" diff={diff.providers.ruleProviders} itemLabel="Provider" />
            </div>
          </div>
          <SectionRow title="端口" section={diff.ports} labels={{ 'mixed-port': 'mixed-port', port: 'port', 'socks-port': 'socks-port', 'redir-port': 'redir-port', 'tproxy-port': 'tproxy-port' }} />
          <SectionRow title="通用设置" section={diff.general} />
          <SectionRow title="TUN" section={diff.tun} />
          <SectionRow title="DNS" section={diff.dns} />
          <SectionRow title="Sniffer" section={diff.sniffer} />
          <SectionRow title="IPTables" section={diff.iptables} />
          <SectionRow title="NTP" section={diff.ntp} />
          <SectionRow title="Geo 数据源" section={diff.geoxUrl} />
          <SectionRow title="实验功能" section={diff.experimental} />
          <SectionRow title="Profile" section={diff.profile} />
          <SectionRow title="TUIC 服务端" section={diff.tuicServer} />
          <SectionRow title="TLS" section={diff.tls} />
          <NamedSection title="Hosts" diff={diff.hosts} itemLabel="域名" />
          <NamedSection title="自定义监听" diff={diff.listeners} itemLabel="监听" />
          <NamedSection title="端口转发" diff={diff.tunnels} itemLabel="隧道" />
          <NamedSection title="子规则组" diff={diff.subRules} itemLabel="子规则组" />
        </div>
      )}
    </div>
  );
}
