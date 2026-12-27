import { useState } from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  Database,
  Download,
  Globe2,
  Lock,
  Network,
  RefreshCw,
  ShieldCheck,
} from 'lucide-react';
import { api, downloadFile } from '../lib/api';
import { usePoll } from '../lib/hooks';
import { classNames, formatBytes, formatDateTime, formatRelative } from '../lib/format';
import { useApp } from '../context/AppContext';
import { Badge, Card, EmptyState, Spinner } from '../components/ui';
import type { HealthReport } from '../types';

function statusTone(status: string | undefined): 'success' | 'warning' | 'danger' | 'neutral' {
  if (status === 'ok') return 'success';
  if (status === 'warning') return 'warning';
  if (status === 'error') return 'danger';
  return 'neutral';
}

function statusLabel(status: string | undefined): string {
  if (status === 'ok') return '体检正常';
  if (status === 'warning') return '存在警告';
  if (status === 'error') return '存在错误';
  return '未知状态';
}

function severityTone(severity: string): 'danger' | 'warning' | 'info' {
  if (severity === 'error') return 'danger';
  if (severity === 'warning') return 'warning';
  return 'info';
}

function securityTone(level: string | undefined): 'success' | 'warning' | 'danger' | 'neutral' {
  if (level === 'ok') return 'success';
  if (level === 'warning') return 'warning';
  if (level === 'error') return 'danger';
  return 'neutral';
}

function securityLabel(level: string | undefined): string {
  if (level === 'ok') return '安全';
  if (level === 'warning') return '有风险提示';
  if (level === 'error') return '高风险';
  return '未知';
}

export function DiagnosticsPage() {
  const { toast } = useApp();
  const [updatingGeo, setUpdatingGeo] = useState(false);
  const [exporting, setExporting] = useState(false);
  const poll = usePoll<HealthReport>(() => api.get<HealthReport>('/configs/health'), 10000);
  const health = poll.data;
  const summary = health?.summary;
  const warnings = health?.warnings ?? [];
  const ports = health?.network?.ports ?? [];
  const geoFiles = health?.geoFiles ?? [];
  const ruleChecks = health?.ruleChecks;
  const network = health?.network;
  const security = health?.security;

  const updateGeo = async () => {
    setUpdatingGeo(true);
    try {
      await api.post('/configs/geo');
      toast('Geo 数据库更新成功', 'success');
      poll.refresh();
    } catch (err) {
      toast((err as Error).message || 'Geo 数据库更新失败', 'error');
    } finally {
      setUpdatingGeo(false);
    }
  };

  const exportDiagnostics = async () => {
    setExporting(true);
    try {
      const filename = await downloadFile('/diagnostics/export', 'mihomo-diagnostics.json');
      toast(`诊断信息包已导出：${filename}`, 'success');
    } catch (err) {
      toast((err as Error).message || '导出诊断信息包失败', 'error');
    } finally {
      setExporting(false);
    }
  };

  return (
    <div className="page-stack">
      <Card
        title={
          <span className="title-with-icon">
            <ShieldCheck size={18} /> 配置体检
            <Badge tone={statusTone(health?.status)}>{statusLabel(health?.status)}</Badge>
          </span>
        }
        subtitle={
          health
            ? `最近检查 ${formatDateTime(health.checkedAt)}（${formatRelative(health.checkedAt)}） · 每 10 秒自动刷新`
            : '聚合配置源、Provider、规则引用、监听端口、TUN、DNS 与 Geo 数据检查'
        }
        actions={
          <div className="card-actions">
            <button
              type="button"
              className="btn btn-secondary btn-sm"
              disabled={poll.refreshing}
              onClick={() => poll.refresh()}
            >
              {poll.refreshing ? <Spinner size={14} /> : <RefreshCw size={14} />}
              重新体检
            </button>
            <button
              type="button"
              className="btn btn-primary btn-sm"
              disabled={exporting}
              onClick={() => void exportDiagnostics()}
            >
              {exporting ? <Spinner size={14} /> : <Download size={14} />}
              导出诊断信息包
            </button>
          </div>
        }
      >
        {poll.loading && !health ? (
          <div className="center-loading">
            <Spinner size={22} /> 正在执行配置体检…
          </div>
        ) : poll.error && !health ? (
          <EmptyState icon={<AlertTriangle size={22} />} title="配置体检失败" description={poll.error.message} />
        ) : health ? (
          <>
            <div className="overview-summary-grid diagnostics-summary-grid">
              <div className="overview-summary-item">
                <span className="muted">代理节点 / 策略组</span>
                <strong>
                  {summary?.proxyCount ?? 0} / {summary?.proxyGroupCount ?? 0}
                </strong>
                <span className="overview-summary-hint">网络代理配置</span>
              </div>
              <div className="overview-summary-item">
                <span className="muted">规则</span>
                <strong>{summary?.ruleCount ?? 0}</strong>
                <span className="overview-summary-hint">
                  已禁用 {summary?.disabledRuleCount ?? 0} · 子规则组{' '}
                  {summary?.subRuleGroupCount ?? summary?.subRuleCount ?? 0}
                </span>
              </div>
              <div className="overview-summary-item">
                <span className="muted">Provider</span>
                <strong>{summary?.providerCount ?? 0}</strong>
                <span className="overview-summary-hint">
                  代理 {summary?.proxyProviderCount ?? 0} / 规则 {summary?.ruleProviderCount ?? 0}
                </span>
              </div>
              <div className="overview-summary-item">
                <span className="muted">配置源</span>
                <strong>{summary?.configSourceCount ?? 0}</strong>
                <span className="overview-summary-hint">当前 {summary?.currentConfigSource || summary?.activeConfigSource || '—'}</span>
              </div>
              <div className="overview-summary-item">
                <span className="muted">监听 / 子规则组</span>
                <strong>
                  {summary?.listenerCount ?? 0} /{' '}
                  {summary?.subRuleGroupCount ?? summary?.subRuleCount ?? 0}
                </strong>
                <span className="overview-summary-hint">自定义入站与子规则分组</span>
              </div>
              <div className="overview-summary-item">
                <span className="muted">代理状态</span>
                <strong>{summary?.proxyPaused ? '已暂停' : '运行中'}</strong>
                <span className="overview-summary-hint">控制面始终在线</span>
              </div>
            </div>
            <div className="diagnostics-status-line">
              <span className="muted">共 {warnings.length} 条聚合提示</span>
              {health.status === 'ok' && (
                <span className="health-ok">
                  <CheckCircle2 size={15} /> 未发现配置或运行异常
                </span>
              )}
            </div>
          </>
        ) : null}
      </Card>

      <Card
        title="聚合告警与错误"
        subtitle="配置源拉取失败、Provider 更新失败、端口监听异常、TUN 权限错误、Geo 缺失、规则引用缺失等"
        padded={false}
      >
        {warnings.length === 0 ? (
          <div className="diagnostics-empty">
            <EmptyState
              icon={<CheckCircle2 size={24} />}
              title="没有需要处理的告警"
              description="所有配置源、Provider、监听端口、TUN、Geo 文件与规则引用检查均通过。"
            />
          </div>
        ) : (
          <div className="health-warning-list diagnostics-warning-list">
            {warnings.map((warning, index) => (
              <div className={`health-warning-item health-warning-${warning.severity}`} key={`${warning.title}-${index}`}>
                <div className="health-warning-head">
                  <AlertTriangle size={15} />
                  <strong>{warning.title}</strong>
                  <Badge tone={severityTone(warning.severity)}>{warning.category}</Badge>
                  {warning.time && <span className="muted">{formatDateTime(warning.time)}</span>}
                </div>
                <p>{warning.message}</p>
                <div className="health-warning-foot">
                  {warning.target && <span className="mono muted">目标：{warning.target}</span>}
                  {warning.action && warning.action.startsWith('#') && (
                    <a className="link-btn" href={warning.action}>
                      前往处理 →
                    </a>
                  )}
                </div>
              </div>
            ))}
          </div>
        )}
      </Card>

      <Card
        title={
          <span className="title-with-icon">
            <Lock size={17} /> 安全与访问控制
            <Badge tone={securityTone(security?.riskLevel)}>{securityLabel(security?.riskLevel)}</Badge>
          </span>
        }
        subtitle="检查控制面监听地址暴露风险与 API 密钥状态；修改服务配置后请根据提示重新认证"
        actions={
          <a className="btn btn-ghost btn-sm" href="#/sources">
            管理服务配置
          </a>
        }
      >
        {security ? (
          <>
            <div className="security-overview">
              <span className="muted">
                API 密钥 (secret)：{security.secretSet ? '已设置' : '未设置'}
              </span>
              <span className="muted">
                控制面外网/局域网暴露：{security.exposed ? '存在' : '未发现（仅本机回环）'}
              </span>
            </div>
            {(security.checks ?? []).length === 0 ? (
              <div className="muted">当前未启用 HTTP/TLS/Unix/Pipe 控制面监听。</div>
            ) : (
              <div className="security-check-list">
                {(security.checks ?? []).map((check, index) => (
                  <div className="security-check-row" key={`${check.name}-${index}`}>
                    <div className="security-check-main">
                      <strong>{check.name}</strong>
                      <span className="mono muted ellipsis" title={check.address}>
                        {check.address}
                      </span>
                    </div>
                    <div className="flag-row">
                      <Badge tone={check.exposed ? (check.secretSet ? 'warning' : 'danger') : 'success'}>
                        {check.exposed ? '对外暴露' : check.loopback ? '仅本机回环' : '内部'}
                      </Badge>
                      {check.secretApplicable !== false && (
                        <Badge tone={check.secretSet ? 'success' : 'danger'}>
                          {check.secretSet ? '已设置密钥' : '未设置密钥'}
                        </Badge>
                      )}
                      {check.risk && (
                        <Badge tone={check.risk === 'error' ? 'danger' : 'warning'}>
                          {check.risk === 'error' ? '高风险' : '风险提示'}
                        </Badge>
                      )}
                    </div>
                    {check.message && <div className="security-check-message muted">{check.message}</div>}
                  </div>
                ))}
              </div>
            )}
            {(security.recommendations ?? []).length > 0 && (
              <ul className="security-recommendations">
                {(security.recommendations ?? []).map((item) => (
                  <li key={item}>{item}</li>
                ))}
              </ul>
            )}
          </>
        ) : (
          <span className="muted">暂无安全检查数据</span>
        )}
      </Card>

      <div className="grid-main-side">
        <Card
          title={
            <span className="title-with-icon">
              <Network size={17} /> 端口与监听诊断
            </span>
          }
          subtitle="对比配置目标端口与当前实际监听状态"
          padded={false}
        >
          <div className="diagnostics-padded">
            <div className="info-grid">
              <div className="info-cell">
                <span>代理状态</span>
                <strong>
                  <Badge tone={network?.proxyPaused ? 'warning' : 'success'}>
                    {network?.proxyPaused ? '代理已暂停' : '代理运行中'}
                  </Badge>
                </strong>
              </div>
              <div className="info-cell">
                <span>TUN 配置 / 运行</span>
                <strong>
                  {network?.tunDesired ? '启用' : '关闭'} / {network?.tunEnabled ? '已运行' : '未运行'}
                </strong>
              </div>
              <div className="info-cell">
                <span>TUN 协议栈</span>
                <strong className="mono">{network?.tunStack || '—'}</strong>
              </div>
              <div className="info-cell">
                <span>TUN 网卡</span>
                <strong className="mono">{network?.tunDevice || '—'}</strong>
              </div>
              <div className="info-cell">
                <span>DNS 解析器</span>
                <strong>
                  <Badge tone={network?.dnsRunning ? 'success' : 'neutral'}>
                    {network?.dnsRunning ? '运行中' : '未运行'}
                  </Badge>
                </strong>
              </div>
              <div className="info-cell">
                <span>DNS 监听</span>
                <strong className="mono">{network?.dnsListen || '未配置'}</strong>
              </div>
            </div>
          </div>
          <div className="table-scroll">
            <table className="data-table diagnostics-port-table">
              <thead>
                <tr>
                  <th>监听项</th>
                  <th>期望端口</th>
                  <th>实际端口</th>
                  <th>状态</th>
                  <th>监听地址</th>
                  <th>说明</th>
                </tr>
              </thead>
              <tbody>
                {ports.map((port) => (
                  <tr
                    key={port.name}
                    className={classNames(
                      port.desired > 0 && !port.listening && !network?.proxyPaused && 'row-warning',
                    )}
                  >
                    <td>{port.name}</td>
                    <td className="mono">{port.desired > 0 ? port.desired : '未启用'}</td>
                    <td className="mono">{port.actual > 0 ? port.actual : '—'}</td>
                    <td>
                      <Badge tone={port.listening ? 'success' : port.desired > 0 ? 'warning' : 'neutral'}>
                        {port.listening ? '监听中' : port.desired > 0 ? '未监听' : '未启用'}
                      </Badge>
                    </td>
                    <td className="mono">{port.address || '—'}</td>
                    <td className="muted">{port.note || '—'}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <div className="port-guide">
            <strong>端口占用检查指引</strong>
            <p>
              如果端口未监听，可能是被其他程序占用或缺少权限。macOS / Linux 可使用
              <code>lsof -i :端口</code> 或 <code>ss -ltnp | grep 端口</code>，Windows 可使用
              <code>netstat -ano | findstr :端口</code> 查找占用进程；TUN 相关失败请确认以管理员 / root 权限运行。
            </p>
            <p>
              当前未监听的期望端口：
              {ports.filter((port) => port.desired > 0 && !port.listening && !network?.proxyPaused).length === 0 ? (
                <span className="muted"> 无</span>
              ) : (
                ports
                  .filter((port) => port.desired > 0 && !port.listening && !network?.proxyPaused)
                  .map((port) => (
                    <code key={port.name}>
                      {port.name}:{port.desired}
                    </code>
                  ))
              )}
            </p>
          </div>
        </Card>

        <div className="stack">
          <Card
            title="规则引用检查"
            subtitle="验证规则目标代理与规则 Provider 是否仍存在"
          >
            {ruleChecks ? (
              <>
                <div className="info-grid">
                  <div className="info-cell">
                    <span>规则总数</span>
                    <strong>{ruleChecks.total.toLocaleString()}</strong>
                  </div>
                  <div className="info-cell">
                    <span>子规则组 / 规则</span>
                    <strong>
                      {ruleChecks.subRuleGroups} / {ruleChecks.subRuleCount}
                    </strong>
                  </div>
                </div>
                <div className="rule-check-block">
                  <span className="muted">缺失的规则 Provider</span>
                  {(ruleChecks.missingProviders ?? []).length === 0 ? (
                    <Badge tone="success">无缺失</Badge>
                  ) : (
                    <div className="flag-row">
                      {(ruleChecks.missingProviders ?? []).map((name) => (
                        <Badge key={name} tone="danger">
                          {name}
                        </Badge>
                      ))}
                    </div>
                  )}
                </div>
                <div className="rule-check-block">
                  <span className="muted">缺失的规则目标代理</span>
                  {(ruleChecks.missingTargets ?? []).length === 0 ? (
                    <Badge tone="success">无缺失</Badge>
                  ) : (
                    <div className="flag-row">
                      {(ruleChecks.missingTargets ?? []).map((name) => (
                        <Badge key={name} tone="danger">
                          {name}
                        </Badge>
                      ))}
                    </div>
                  )}
                </div>
                <div className="hint-line">
                  <a className="link-btn" href="#/rules">
                    查看全部规则与命中统计 →
                  </a>
                </div>
              </>
            ) : (
              <span className="muted">暂无规则检查数据</span>
            )}
          </Card>

          <Card
            title={
              <span className="title-with-icon">
                <Database size={17} /> Geo 数据文件
                <Badge tone={summary?.geoAutoUpdate ? 'success' : 'neutral'}>
                  {summary?.geoAutoUpdate ? `自动更新 · 每 ${summary.geoUpdateInterval || 24} 小时` : '自动更新关闭'}
                </Badge>
              </span>
            }
            subtitle="保存开关或间隔后立即重建后台更新任务，可在概览或高级配置中调整"
            actions={
              <button
                type="button"
                className="btn btn-secondary btn-sm"
                disabled={updatingGeo}
                onClick={() => void updateGeo()}
              >
                {updatingGeo ? <Spinner size={14} /> : <Globe2 size={14} />}
                更新 Geo
              </button>
            }
          >
            <div className="geo-file-list">
              {geoFiles.map((file) => (
                <div className="geo-file-row" key={file.name}>
                  <div className="geo-file-main">
                    <strong>{file.name}</strong>
                    <span className="mono muted ellipsis" title={file.path}>
                      {file.path || '未配置路径'}
                    </span>
                  </div>
                  <div className="geo-file-side">
                    {file.exists ? (
                      <>
                        <Badge tone="success">存在</Badge>
                        <span className="muted mono">{formatBytes(file.size, 1)}</span>
                      </>
                    ) : (
                      <Badge tone="danger">缺失</Badge>
                    )}
                  </div>
                </div>
              ))}
            </div>
          </Card>
        </div>
      </div>
    </div>
  );
}
