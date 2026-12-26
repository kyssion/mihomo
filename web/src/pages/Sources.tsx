import { useState, type FormEvent } from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  Clock,
  CloudDownload,
  Database,
  FileText,
  HardDrive,
  Link2,
  Pencil,
  Play,
  Plus,
  Power,
  RefreshCw,
  Save,
  Server,
  Settings2,
  ShieldCheck,
  Trash2,
} from 'lucide-react';
import { api } from '../lib/api';
import { usePoll } from '../lib/hooks';
import { classNames, formatBytes, formatDateTime, formatRelative, hasRealTime, maskURL, splitLines } from '../lib/format';
import { useApp } from '../context/AppContext';
import { Badge, Card, EmptyState, Field, Modal, Spinner } from '../components/ui';
import type { ConfigSource, ServiceConfigInfo, ServiceResponse, SourceStatus } from '../types';

interface SourceForm {
  name: string;
  type: 'local' | 'remote';
  path: string;
  url: string;
  interval: string;
  timeout: string;
  sizeLimit: string;
  proxy: string;
  headers: string;
  activate: boolean;
}

interface ServiceForm {
  externalController: string;
  externalControllerTLS: string;
  externalControllerUnix: string;
  externalControllerPipe: string;
  externalControllerRoutingMark: string;
  corsAllowOrigins: string;
  corsAllowPrivateNetwork: boolean;
  secret: string;
  externalUI: string;
  externalUIName: string;
  externalUIURL: string;
  externalDohServer: string;
  tlsCertificate: string;
  tlsPrivateKey: string;
  tlsClientAuthType: string;
  tlsClientAuthCert: string;
  tlsEchKey: string;
  tlsCustomTrust: string;
}

function emptyForm(): SourceForm {
  return {
    name: '',
    type: 'remote',
    path: '',
    url: '',
    interval: '3600',
    timeout: '',
    sizeLimit: '',
    proxy: '',
    headers: '',
    activate: true,
  };
}

function formFromSource(src: SourceStatus): SourceForm {
  const headers = Object.entries(src.header ?? {})
    .map(([key, value]) => `${key}: ${value}`)
    .join('\n');
  return {
    name: src.name,
    type: src.type === 'local' ? 'local' : 'remote',
    path: src.path ?? '',
    url: src.url ?? '',
    interval: src.interval ? String(src.interval) : '',
    timeout: src.timeout ? String(src.timeout) : '',
    sizeLimit: src['size-limit'] ? String(src['size-limit']) : '',
    proxy: src.proxy ?? '',
    headers,
    activate: false,
  };
}

function parseHeaders(text: string): Record<string, string> {
  const headers: Record<string, string> = {};
  for (const raw of text.split('\n')) {
    const line = raw.trim();
    if (!line) continue;
    const idx = line.indexOf(':');
    if (idx <= 0) continue;
    headers[line.slice(0, idx).trim()] = line.slice(idx + 1).trim();
  }
  return headers;
}

function serviceFormFrom(service: ServiceConfigInfo): ServiceForm {
  return {
    externalController: service['external-controller'] ?? '',
    externalControllerTLS: service['external-controller-tls'] ?? '',
    externalControllerUnix: service['external-controller-unix'] ?? '',
    externalControllerPipe: service['external-controller-pipe'] ?? '',
    externalControllerRoutingMark:
      service['external-controller-routing-mark'] !== undefined
        ? String(service['external-controller-routing-mark'])
        : '0',
    corsAllowOrigins: (service['external-controller-cors']?.['allow-origins'] ?? []).join('\n'),
    corsAllowPrivateNetwork: service['external-controller-cors']?.['allow-private-network'] ?? true,
    secret: service.secret ?? '',
    externalUI: service['external-ui'] ?? '',
    externalUIName: service['external-ui-name'] ?? '',
    externalUIURL: service['external-ui-url'] ?? '',
    externalDohServer: service['external-doh-server'] ?? '',
    tlsCertificate: service.tls?.certificate ?? '',
    tlsPrivateKey: service.tls?.['private-key'] ?? '',
    tlsClientAuthType: service.tls?.['client-auth-type'] ?? '',
    tlsClientAuthCert: service.tls?.['client-auth-cert'] ?? '',
    tlsEchKey: service.tls?.['ech-key'] ?? '',
    tlsCustomTrust: (service.tls?.['custom-certifactes'] ?? []).join('\n'),
  };
}

export function SourcesPage() {
  const { toast } = useApp();
  const poll = usePoll<ServiceResponse>(() => api.get<ServiceResponse>('/service'), 5000);
  const data = poll.data;
  const sources = data?.sources ?? [];

  const [busy, setBusy] = useState<string | null>(null);
  const [sourceModalOpen, setSourceModalOpen] = useState(false);
  const [editingName, setEditingName] = useState<string | null>(null);
  const [form, setForm] = useState<SourceForm>(emptyForm());
  const [deleteTarget, setDeleteTarget] = useState<string | null>(null);
  const [serviceModalOpen, setServiceModalOpen] = useState(false);
  const [confirmRestart, setConfirmRestart] = useState(false);
  const [serviceForm, setServiceForm] = useState<ServiceForm>({
    externalController: '',
    externalControllerTLS: '',
    externalControllerUnix: '',
    externalControllerPipe: '',
    externalControllerRoutingMark: '0',
    corsAllowOrigins: '*',
    corsAllowPrivateNetwork: true,
    secret: '',
    externalUI: '',
    externalUIName: '',
    externalUIURL: '',
    externalDohServer: '',
    tlsCertificate: '',
    tlsPrivateKey: '',
    tlsClientAuthType: '',
    tlsClientAuthCert: '',
    tlsEchKey: '',
    tlsCustomTrust: '',
  });

  const openAddSource = () => {
    setEditingName(null);
    setForm(emptyForm());
    setSourceModalOpen(true);
  };

  const openEditSource = (src: SourceStatus) => {
    setEditingName(src.name);
    setForm(formFromSource(src));
    setSourceModalOpen(true);
  };

  const submitSource = async (event: FormEvent) => {
    event.preventDefault();
    const name = form.name.trim();
    if (!name) {
      toast('请输入配置源名称', 'error');
      return;
    }
    const source: ConfigSource = { name, type: form.type };
    if (form.type === 'local') {
      if (!form.path.trim()) {
        toast('请输入本地配置路径', 'error');
        return;
      }
      source.path = form.path.trim();
    } else {
      if (!form.url.trim()) {
        toast('请输入远程订阅 URL', 'error');
        return;
      }
      source.url = form.url.trim();
      const interval = Number.parseInt(form.interval, 10);
      if (Number.isFinite(interval) && interval > 0) source.interval = interval;
      const timeout = Number.parseInt(form.timeout, 10);
      if (Number.isFinite(timeout) && timeout > 0) source.timeout = timeout;
      const sizeLimit = Number.parseInt(form.sizeLimit, 10);
      if (Number.isFinite(sizeLimit) && sizeLimit > 0) source['size-limit'] = sizeLimit;
      if (form.proxy.trim()) source.proxy = form.proxy.trim();
      const headers = parseHeaders(form.headers);
      if (Object.keys(headers).length > 0) source.header = headers;
    }
    setBusy('save-source');
    try {
      const query = form.activate ? '?activate=true' : '';
      await api.put(`/config-sources/${encodeURIComponent(name)}${query}`, source);
      toast(form.activate ? `配置源 ${name} 已保存并启用` : `配置源 ${name} 已保存`, 'success');
      setSourceModalOpen(false);
      poll.refresh();
    } catch (err) {
      toast((err as Error).message || '保存配置源失败', 'error');
    } finally {
      setBusy(null);
    }
  };

  const activateSource = async (name: string) => {
    setBusy(`activate:${name}`);
    try {
      await api.post(`/config-sources/${encodeURIComponent(name)}/activate`);
      toast(`已切换到配置源 ${name}`, 'success');
      poll.refresh();
    } catch (err) {
      toast((err as Error).message || '切换配置源失败', 'error');
    } finally {
      setBusy(null);
    }
  };

  const refreshSource = async (name: string) => {
    setBusy(`refresh:${name}`);
    try {
      await api.post(`/config-sources/${encodeURIComponent(name)}/refresh`);
      toast(`配置源 ${name} 已刷新`, 'success');
      poll.refresh();
    } catch (err) {
      toast((err as Error).message || '刷新配置源失败', 'error');
    } finally {
      setBusy(null);
    }
  };

  const deleteSource = async () => {
    if (!deleteTarget) return;
    const name = deleteTarget;
    setDeleteTarget(null);
    setBusy(`delete:${name}`);
    try {
      await api.delete(`/config-sources/${encodeURIComponent(name)}`);
      toast(`配置源 ${name} 已删除`, 'success');
      poll.refresh();
    } catch (err) {
      toast((err as Error).message || '删除配置源失败', 'error');
    } finally {
      setBusy(null);
    }
  };

  const saveService = async (event: FormEvent) => {
    event.preventDefault();
    const routingMark = Number.parseInt(serviceForm.externalControllerRoutingMark, 10);
    setBusy('save-service');
    try {
      await api.put('/service', {
        'external-controller': serviceForm.externalController.trim(),
        'external-controller-tls': serviceForm.externalControllerTLS.trim(),
        'external-controller-unix': serviceForm.externalControllerUnix.trim(),
        'external-controller-pipe': serviceForm.externalControllerPipe.trim(),
        'external-controller-routing-mark': Number.isFinite(routingMark) ? routingMark : 0,
        'external-controller-cors': {
          'allow-origins': splitLines(serviceForm.corsAllowOrigins),
          'allow-private-network': serviceForm.corsAllowPrivateNetwork,
        },
        secret: serviceForm.secret,
        'external-ui': serviceForm.externalUI.trim(),
        'external-ui-name': serviceForm.externalUIName.trim(),
        'external-ui-url': serviceForm.externalUIURL.trim(),
        'external-doh-server': serviceForm.externalDohServer.trim(),
        tls: {
          certificate: serviceForm.tlsCertificate.trim(),
          'private-key': serviceForm.tlsPrivateKey.trim(),
          'client-auth-type': serviceForm.tlsClientAuthType.trim(),
          'client-auth-cert': serviceForm.tlsClientAuthCert.trim(),
          'ech-key': serviceForm.tlsEchKey.trim(),
          'custom-certifactes': splitLines(serviceForm.tlsCustomTrust),
        },
      });
      toast('服务配置已保存，控制面监听/密钥/前端/TLS 变更需重启内核后生效', 'success');
      setServiceModalOpen(false);
      poll.refresh();
    } catch (err) {
      toast((err as Error).message || '保存服务配置失败', 'error');
    } finally {
      setBusy(null);
    }
  };

  const restartCore = async () => {
    setConfirmRestart(false);
    setBusy('restart');
    try {
      await api.post('/restart');
      toast('已发送重启指令', 'success');
    } catch (err) {
      toast((err as Error).message || '重启失败', 'error');
    } finally {
      setBusy(null);
    }
  };

  const service = data?.service;

  const openServiceModal = () => {
    if (service) {
      setServiceForm(serviceFormFrom(service));
    }
    setServiceModalOpen(true);
  };

  return (
    <div className="page-stack">
      <Card
        title={
          <span className="title-with-icon">
            <ShieldCheck size={18} /> 服务配置（本地拥有）
          </span>
        }
        subtitle="控制面、API 密钥、前端地址与配置源本身只来自本地 service.yaml，远程 Clash YAML 无法覆盖"
        actions={
          <div className="card-actions">
            <button type="button" className="btn btn-secondary btn-sm" onClick={openServiceModal}>
              <Settings2 size={14} /> 编辑服务配置
            </button>
            <button
              type="button"
              className="btn btn-danger-ghost btn-sm"
              disabled={busy !== null}
              onClick={() => setConfirmRestart(true)}
            >
              {busy === 'restart' ? <Spinner size={14} /> : <Power size={14} />} 重启内核
            </button>
          </div>
        }
      >
        <div className="service-summary-grid">
          <div className="info-cell">
            <span>控制面监听地址</span>
            <strong className="mono">{service?.['external-controller'] || '未启用'}</strong>
          </div>
          <div className="info-cell">
            <span>控制面 TLS / Unix / Pipe</span>
            <strong className="mono ellipsis">
              {[
                service?.['external-controller-tls'],
                service?.['external-controller-unix'],
                service?.['external-controller-pipe'],
              ]
                .filter(Boolean)
                .join(' · ') || '未启用'}
            </strong>
          </div>
          <div className="info-cell">
            <span>API 密钥 (secret)</span>
            <strong>{service?.secret ? '已设置' : '未设置'}</strong>
          </div>
          <div className="info-cell">
            <span>路由标记 / CORS</span>
            <strong className="mono">
              {service?.['external-controller-routing-mark'] ?? 0} ·{' '}
              {(service?.['external-controller-cors']?.['allow-origins'] ?? []).join(', ') || '未限制'}
            </strong>
          </div>
          <div className="info-cell">
            <span>前端页面地址</span>
            <strong className="mono" title={service?.['external-ui'] || ''}>
              {service?.['external-ui'] || '内置 UI (/ui/)'}
            </strong>
          </div>
          <div className="info-cell">
            <span>当前生效配置源</span>
            <strong>
              {data?.current || data?.active || '—'}
              {data?.explicit && <Badge tone="warning">CLI 覆盖模式</Badge>}
            </strong>
          </div>
          <div className="info-cell">
            <span>本地配置文件</span>
            <strong className="mono ellipsis" title={data?.['default-local']}>
              {data?.['default-local'] || '—'}
            </strong>
          </div>
          <div className="info-cell">
            <span>服务配置文件</span>
            <strong className="mono ellipsis" title={data?.['service-path']}>
              {data?.['service-path'] || '—'}
            </strong>
          </div>
        </div>
        <div className="hint-line">
          <AlertTriangle size={14} />
          <span>
            远程 Clash 订阅 YAML 中的 external-controller、secret、external-ui、TLS 等服务级字段会被忽略。修改控制面地址、密钥或前端地址后请重启内核生效。
            {data?.explicit && ' 当前通过 -f/-config 启动，命令行配置优先且远程自动刷新已暂停。'}
          </span>
        </div>
      </Card>

      <Card
        title={
          <span className="title-with-icon">
            <Database size={18} /> 配置源 / 远程订阅
          </span>
        }
        subtitle="整份 Clash YAML 配置可以从本地文件或远程订阅 URL 加载；刷新会更新代理数据面，不影响服务/前端控制面配置"
        actions={
          <div className="card-actions">
            <button type="button" className="btn btn-secondary btn-sm" onClick={() => poll.refresh()} disabled={poll.refreshing}>
              {poll.refreshing ? <Spinner size={14} /> : <RefreshCw size={14} />}
              刷新
            </button>
            <button type="button" className="btn btn-primary btn-sm" onClick={openAddSource}>
              <Plus size={15} /> 添加配置源
            </button>
          </div>
        }
      >
        {poll.loading && !data ? (
          <div className="center-loading">
            <Spinner size={22} /> 正在加载配置源…
          </div>
        ) : sources.length === 0 ? (
          <EmptyState
            icon={<CloudDownload size={24} />}
            title="暂无配置源"
            description="点击右上角「添加配置源」创建本地或远程配置订阅。"
          />
        ) : (
          <div className="source-list">
            {sources.map((src) => {
              const isRemote = src.type === 'remote';
              const isBusy = busy === `activate:${src.name}` || busy === `refresh:${src.name}` || busy === `delete:${src.name}`;
              return (
                <div key={src.name} className={classNames('source-card', src.active && 'source-active')}>
                  <div className="source-head">
                    <div className="source-title-wrap">
                      <span className={classNames('source-icon', isRemote ? 'source-icon-remote' : 'source-icon-local')}>
                        {isRemote ? <CloudDownload size={18} /> : <HardDrive size={18} />}
                      </span>
                      <div className="source-title">
                        <div className="source-name-row">
                          <h3>{src.name}</h3>
                          <Badge tone={isRemote ? 'accent' : 'info'}>{isRemote ? '远程订阅' : '本地文件'}</Badge>
                          {src.active && (
                            <Badge tone="success">
                              <CheckCircle2 size={11} /> 当前生效
                            </Badge>
                          )}
                          {src.fromCache && <Badge tone="warning">使用缓存</Badge>}
                        </div>
                        <div className="source-target mono" title={isRemote ? undefined : src.path}>
                          {isRemote ? (
                            <>
                              <Link2 size={12} /> {maskURL(src.url)}
                            </>
                          ) : (
                            <>
                              <FileText size={12} /> {src.path}
                            </>
                          )}
                        </div>
                      </div>
                    </div>
                    <div className="source-actions">
                      {!src.active && (
                        <button
                          type="button"
                          className="btn btn-primary btn-sm"
                          disabled={busy !== null}
                          onClick={() => void activateSource(src.name)}
                        >
                          {busy === `activate:${src.name}` ? <Spinner size={14} /> : <Play size={14} />}
                          启用
                        </button>
                      )}
                      <button
                        type="button"
                        className="btn btn-secondary btn-sm"
                        disabled={busy !== null}
                        onClick={() => void refreshSource(src.name)}
                      >
                        {busy === `refresh:${src.name}` ? <Spinner size={14} /> : <RefreshCw size={14} />}
                        刷新
                      </button>
                      <button
                        type="button"
                        className="btn btn-ghost btn-sm"
                        disabled={busy !== null}
                        onClick={() => openEditSource(src)}
                      >
                        <Pencil size={14} /> 编辑
                      </button>
                      <button
                        type="button"
                        className="btn btn-danger-ghost btn-sm"
                        disabled={src.active || isBusy || busy !== null}
                        title={src.active ? '当前生效的配置源不能删除' : '删除配置源'}
                        onClick={() => setDeleteTarget(src.name)}
                      >
                        <Trash2 size={14} /> 删除
                      </button>
                    </div>
                  </div>
                  <div className="source-meta">
                    {isRemote && (
                      <>
                        <span>
                          <Clock size={12} /> 自动刷新：{src.interval && src.interval > 0 ? `${src.interval} 秒` : '关闭'}
                        </span>
                        {src.timeout ? <span>超时：{src.timeout} 秒</span> : null}
                        {src.proxy ? <span>拉取代理：{src.proxy}</span> : null}
                        {src['size-limit'] ? <span>大小限制：{formatBytes(src['size-limit'], 0)}</span> : null}
                      </>
                    )}
                    {src.updatedAt && hasRealTime(src.updatedAt) && (
                      <span title={formatDateTime(src.updatedAt)}>
                        <Clock size={12} /> 更新于 {formatRelative(src.updatedAt)}
                      </span>
                    )}
                    {src.size ? <span className="mono">{formatBytes(src.size)}</span> : null}
                    {src['subscription-user-info'] && <span className="mono ellipsis">{src['subscription-user-info']}</span>}
                  </div>
                  {src.lastError && (
                    <div className="source-error">
                      <AlertTriangle size={13} /> {src.lastError}
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        )}
      </Card>

      <Modal
        open={sourceModalOpen}
        title={editingName ? `编辑配置源：${editingName}` : '添加配置源'}
        onClose={() => setSourceModalOpen(false)}
        width={640}
        footer={
          <>
            <button type="button" className="btn btn-ghost" onClick={() => setSourceModalOpen(false)}>
              取消
            </button>
            <button type="submit" form="source-form" className="btn btn-primary" disabled={busy === 'save-source'}>
              {busy === 'save-source' ? <Spinner size={14} /> : <Save size={14} />}
              保存配置源
            </button>
          </>
        }
      >
        <form id="source-form" className="settings-form" onSubmit={submitSource}>
          <div className="form-grid">
            <Field label="名称" hint="用于标识配置源，创建后不建议修改">
              <input
                className="input"
                value={form.name}
                disabled={editingName !== null}
                onChange={(event) => setForm({ ...form, name: event.target.value })}
                placeholder="例如 airport-sub"
              />
            </Field>
            <Field label="类型">
              <select
                className="select"
                value={form.type}
                onChange={(event) => setForm({ ...form, type: event.target.value as SourceForm['type'] })}
              >
                <option value="remote">remote - 远程 Clash 订阅 URL</option>
                <option value="local">local - 本地 Clash YAML 文件</option>
              </select>
            </Field>
          </div>
          {form.type === 'local' ? (
            <Field label="本地文件路径" hint="相对于 home 目录或 home 目录/安全路径内的绝对路径">
              <input
                className="input mono"
                value={form.path}
                onChange={(event) => setForm({ ...form, path: event.target.value })}
                placeholder="clash-config.yaml"
              />
            </Field>
          ) : (
            <>
              <Field label="远程 Clash 订阅 URL" hint="返回完整 Clash YAML 配置的 HTTP(S) 地址，请勿使用本地未受信的明文配置">
                <input
                  className="input mono"
                  value={form.url}
                  onChange={(event) => setForm({ ...form, url: event.target.value })}
                  placeholder="https://example.com/api/v1/client/subscribe?token=..."
                />
              </Field>
              <div className="form-grid">
                <Field label="自动刷新间隔（秒）" hint="0 或留空表示不自动刷新">
                  <input
                    className="input"
                    inputMode="numeric"
                    value={form.interval}
                    onChange={(event) => setForm({ ...form, interval: event.target.value })}
                    placeholder="3600"
                  />
                </Field>
                <Field label="请求超时（秒）" hint="留空默认 20 秒">
                  <input
                    className="input"
                    inputMode="numeric"
                    value={form.timeout}
                    onChange={(event) => setForm({ ...form, timeout: event.target.value })}
                    placeholder="20"
                  />
                </Field>
                <Field label="大小限制（字节）" hint="留空默认 8 MiB">
                  <input
                    className="input"
                    inputMode="numeric"
                    value={form.sizeLimit}
                    onChange={(event) => setForm({ ...form, sizeLimit: event.target.value })}
                    placeholder="8388608"
                  />
                </Field>
                <Field label="拉取使用的代理/出口" hint="可选：填代理组或节点名称，留空直连">
                  <input
                    className="input"
                    value={form.proxy}
                    onChange={(event) => setForm({ ...form, proxy: event.target.value })}
                    placeholder="DIRECT / 代理名称"
                  />
                </Field>
              </div>
              <Field label="自定义请求头" hint="每行一个，格式 Key: Value（例如 User-Agent: clash.meta）">
                <textarea
                  className="textarea textarea-sm"
                  rows={3}
                  value={form.headers}
                  onChange={(event) => setForm({ ...form, headers: event.target.value })}
                  placeholder="User-Agent: mihomo"
                />
              </Field>
            </>
          )}
          <label className="check-row">
            <input
              type="checkbox"
              checked={form.activate}
              onChange={(event) => setForm({ ...form, activate: event.target.checked })}
            />
            <span>保存后立即启用此配置源</span>
          </label>
          <div className="hint-line">
            <Server size={14} />
            <span>配置源只控制 Clash 数据面；服务控制面与前端地址不会被远程 YAML 覆盖。</span>
          </div>
        </form>
      </Modal>

      <Modal
        open={deleteTarget !== null}
        title="删除配置源"
        onClose={() => setDeleteTarget(null)}
        footer={
          <>
            <button type="button" className="btn btn-ghost" onClick={() => setDeleteTarget(null)}>
              取消
            </button>
            <button type="button" className="btn btn-danger" onClick={() => void deleteSource()}>
              确认删除
            </button>
          </>
        }
      >
        <p className="modal-text">
          确定删除配置源 <strong>{deleteTarget}</strong> 吗？其本地缓存快照也会一并移除。
        </p>
      </Modal>

      <Modal
        open={confirmRestart}
        title="重启内核"
        onClose={() => setConfirmRestart(false)}
        footer={
          <>
            <button type="button" className="btn btn-ghost" onClick={() => setConfirmRestart(false)}>
              取消
            </button>
            <button type="button" className="btn btn-danger" onClick={() => void restartCore()}>
              确认重启
            </button>
          </>
        }
      >
        <p className="modal-text">服务配置中的控制面监听、TLS、Unix/Pipe、CORS、密钥或前端地址变更需要重启内核后生效。重启会短暂断开所有连接，是否继续？</p>
      </Modal>

      <Modal
        open={serviceModalOpen}
        title="编辑服务配置（本地 service.yaml）"
        onClose={() => setServiceModalOpen(false)}
        width={760}
        footer={
          <>
            <button type="button" className="btn btn-ghost" onClick={() => setServiceModalOpen(false)}>
              取消
            </button>
            <button type="submit" form="service-form" className="btn btn-primary" disabled={busy === 'save-service'}>
              {busy === 'save-service' ? <Spinner size={14} /> : <Save size={14} />}
              保存服务配置
            </button>
          </>
        }
      >
        <form id="service-form" className="settings-form" onSubmit={saveService}>
          <Field label="控制面监听地址 (external-controller)" hint="例如 127.0.0.1:9090；修改后需重启内核生效">
            <input
              className="input mono"
              value={serviceForm.externalController}
              onChange={(event) => setServiceForm({ ...serviceForm, externalController: event.target.value })}
              placeholder="127.0.0.1:9090"
            />
          </Field>
          <div className="form-grid">
            <Field label="TLS 控制面地址 (external-controller-tls)" hint="例如 127.0.0.1:9443，需配置下方 TLS 证书">
              <input
                className="input mono"
                value={serviceForm.externalControllerTLS}
                onChange={(event) => setServiceForm({ ...serviceForm, externalControllerTLS: event.target.value })}
                placeholder="127.0.0.1:9443"
              />
            </Field>
            <Field label="Unix Socket (external-controller-unix)" hint="macOS/Linux 本地 socket 路径">
              <input
                className="input mono"
                value={serviceForm.externalControllerUnix}
                onChange={(event) => setServiceForm({ ...serviceForm, externalControllerUnix: event.target.value })}
                placeholder="/tmp/mihomo.sock"
              />
            </Field>
            <Field label="命名管道 (external-controller-pipe)" hint="Windows 命名管道，例如 \\\\.\\pipe\\mihomo">
              <input
                className="input mono"
                value={serviceForm.externalControllerPipe}
                onChange={(event) => setServiceForm({ ...serviceForm, externalControllerPipe: event.target.value })}
                placeholder="\\\\.\\pipe\\mihomo"
              />
            </Field>
            <Field label="控制面路由标记 (routing-mark)" hint="0 表示不设置，Linux 下用于策略路由">
              <input
                className="input"
                inputMode="numeric"
                value={serviceForm.externalControllerRoutingMark}
                onChange={(event) => setServiceForm({ ...serviceForm, externalControllerRoutingMark: event.target.value })}
                placeholder="0"
              />
            </Field>
          </div>
          <div className="form-grid">
            <Field label="CORS 允许来源 (allow-origins)" hint="每行一个来源，* 表示允许任意来源">
              <textarea
                className="textarea textarea-sm"
                rows={2}
                value={serviceForm.corsAllowOrigins}
                onChange={(event) => setServiceForm({ ...serviceForm, corsAllowOrigins: event.target.value })}
                placeholder="*"
              />
            </Field>
            <label className="check-row check-row-top">
              <input
                type="checkbox"
                checked={serviceForm.corsAllowPrivateNetwork}
                onChange={(event) => setServiceForm({ ...serviceForm, corsAllowPrivateNetwork: event.target.checked })}
              />
              <span>允许私有网络跨域访问 (allow-private-network)</span>
            </label>
          </div>
          <div className="form-section">
            <h4>TLS 证书配置</h4>
            <div className="form-grid">
              <Field label="证书 (tls.certificate)" hint="PEM 内容或证书文件路径">
                <textarea
                  className="textarea textarea-sm"
                  rows={3}
                  value={serviceForm.tlsCertificate}
                  onChange={(event) => setServiceForm({ ...serviceForm, tlsCertificate: event.target.value })}
                />
              </Field>
              <Field label="私钥 (tls.private-key)" hint="PEM 内容或私钥文件路径">
                <textarea
                  className="textarea textarea-sm"
                  rows={3}
                  value={serviceForm.tlsPrivateKey}
                  onChange={(event) => setServiceForm({ ...serviceForm, tlsPrivateKey: event.target.value })}
                />
              </Field>
              <Field label="客户端认证类型 (client-auth-type)" hint="例如 none / request / require / verify-if-given">
                <input
                  className="input"
                  value={serviceForm.tlsClientAuthType}
                  onChange={(event) => setServiceForm({ ...serviceForm, tlsClientAuthType: event.target.value })}
                  placeholder="none"
                />
              </Field>
              <Field label="客户端 CA 证书 (client-auth-cert)" hint="启用客户端证书校验时使用的 CA PEM/路径">
                <input
                  className="input mono"
                  value={serviceForm.tlsClientAuthCert}
                  onChange={(event) => setServiceForm({ ...serviceForm, tlsClientAuthCert: event.target.value })}
                />
              </Field>
              <Field label="ECH 密钥 (ech-key)" hint="可选；PEM 或路径">
                <input
                  className="input mono"
                  value={serviceForm.tlsEchKey}
                  onChange={(event) => setServiceForm({ ...serviceForm, tlsEchKey: event.target.value })}
                />
              </Field>
              <Field label="自定义信任证书 (custom-certifactes)" hint="每行一个证书 PEM 或路径，用于出站连接校验">
                <textarea
                  className="textarea textarea-sm"
                  rows={2}
                  value={serviceForm.tlsCustomTrust}
                  onChange={(event) => setServiceForm({ ...serviceForm, tlsCustomTrust: event.target.value })}
                />
              </Field>
            </div>
          </div>
          <Field label="API 密钥 (secret)" hint="修改后需重启内核生效，重启后需使用新密钥登录">
            <input
              className="input"
              type="password"
              value={serviceForm.secret}
              onChange={(event) => setServiceForm({ ...serviceForm, secret: event.target.value })}
              placeholder="留空表示不使用密钥"
            />
          </Field>
          <Field label="外部前端目录 (external-ui)" hint="留空使用内置前端；修改后需重启内核生效">
            <input
              className="input mono"
              value={serviceForm.externalUI}
              onChange={(event) => setServiceForm({ ...serviceForm, externalUI: event.target.value })}
              placeholder="ui"
            />
          </Field>
          <div className="form-grid">
            <Field label="外部 UI 子目录 (external-ui-name)">
              <input
                className="input"
                value={serviceForm.externalUIName}
                onChange={(event) => setServiceForm({ ...serviceForm, externalUIName: event.target.value })}
              />
            </Field>
            <Field label="DOH 服务路径 (external-doh-server)">
              <input
                className="input mono"
                value={serviceForm.externalDohServer}
                onChange={(event) => setServiceForm({ ...serviceForm, externalDohServer: event.target.value })}
                placeholder="/dns-query"
              />
            </Field>
          </div>
          <Field label="外部 UI 下载地址 (external-ui-url)" hint="仅更新外部 UI 时使用，内置前端随内核发布">
            <input
              className="input mono"
              value={serviceForm.externalUIURL}
              onChange={(event) => setServiceForm({ ...serviceForm, externalUIURL: event.target.value })}
            />
          </Field>
        </form>
      </Modal>
    </div>
  );
}
