import { useRef, useState, type FormEvent } from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  Clock,
  CloudDownload,
  Copy,
  Database,
  FileCode2,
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
import { api, withPreview, setSecret } from '../lib/api';
import { sourceState } from '../lib/sourceState';
import { localCopyPath } from '../lib/sourceCopy';
import { usePoll } from '../lib/hooks';
import {
  classNames,
  formatBytes,
  formatDateTime,
  formatRelative,
  formatUnixTimestamp,
  hasRealTime,
  maskURL,
  parseIntegerField,
  splitLines,
} from '../lib/format';
import { useApp } from '../context/AppContext';
import { Badge, Card, EmptyState, Field, Modal, Spinner } from '../components/ui';
import { BackupsPanel } from '../components/BackupsPanel';
import { ConfigDiffView } from '../components/ConfigDiffView';
import type {
  ConfigDiff,
  ConfigSource,
  ServiceConfigInfo,
  ServiceResponse,
  ServiceUpdateResponse,
  SourceContentResponse,
  SourceStatus,
  SourceTestResponse,
} from '../types';

interface SourceForm {
  copyFrom?: SourceStatus;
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

function parseSubscriptionUserInfo(raw: string | undefined) {
  if (!raw) return null;
  const values: Record<string, number> = {};
  for (const part of raw.split(';')) {
    const idx = part.indexOf('=');
    if (idx <= 0) continue;
    const key = part.slice(0, idx).trim().toLowerCase();
    const value = Number(part.slice(idx + 1).trim());
    if (Number.isFinite(value)) values[key] = value;
  }
  const upload = values.upload ?? 0;
  const download = values.download ?? 0;
  const total = values.total ?? 0;
  const expire = values.expire ?? 0;
  if (!upload && !download && !total && !expire) return null;
  return { upload, download, total, expire };
}

function shortHash(hash: string | undefined): string {
  if (!hash) return '—';
  return hash.length > 12 ? `${hash.slice(0, 12)}…` : hash;
}

function controlAddressExposed(address: string | undefined): boolean {
  const raw = (address ?? '').trim();
  if (!raw) return false;
  let host = raw.replace(/^https?:\/\//i, '');
  if (host.startsWith('[')) {
    const end = host.indexOf(']');
    host = end > 0 ? host.slice(0, end + 1) : host;
  } else if (host.includes(':')) {
    host = host.slice(0, host.lastIndexOf(':'));
  }
  host = host.replace(/^\[|\]$/g, '').toLowerCase();
  if (!host || host === '*' || host === '0.0.0.0' || host === '::') return true;
  if (host === 'localhost' || host === '::1') return false;
  if (/^127\./.test(host) || host.startsWith('::ffff:127.')) return false;
  return true;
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
  const { toast, refreshConfig } = useApp();
  const [reauthPrompt, setReauthPrompt] = useState<{ applied: boolean } | null>(null);
  const [reauthBusy, setReauthBusy] = useState(false);
  const poll = usePoll<ServiceResponse>(() => api.get<ServiceResponse>('/service'), 5000);
  const data = poll.data;
  const explicit = !!data?.explicit;
  const sources = data?.sources ?? [];
  const currentSourceName = data?.current ?? '';
  const activeSource = sources.find((src) => src.active);

  const [busy, setBusy] = useState<string | null>(null);
  const [sourceModalOpen, setSourceModalOpen] = useState(false);
  const [editingName, setEditingName] = useState<string | null>(null);
  const [form, setForm] = useState<SourceForm>(emptyForm());
  const [deleteTarget, setDeleteTarget] = useState<string | null>(null);
  const [serviceModalOpen, setServiceModalOpen] = useState(false);
  const [confirmRestart, setConfirmRestart] = useState(false);

  const [testLoading, setTestLoading] = useState(false);
  const [testResult, setTestResult] = useState<{
    ok: boolean;
    message: string;
    size?: number;
    sha256?: string;
    subscriptionUserInfo?: string;
  } | null>(null);

  const [contentModalOpen, setContentModalOpen] = useState(false);
  const [contentName, setContentName] = useState('');
  const [contentType, setContentType] = useState<'local' | 'remote'>('local');
  const [contentIsActive, setContentIsActive] = useState(false);
  const [contentData, setContentData] = useState<SourceContentResponse | null>(null);
  const [contentText, setContentText] = useState('');
  const [contentLoading, setContentLoading] = useState(false);
  const [contentError, setContentError] = useState('');
  const [contentValidation, setContentValidation] = useState<{ ok: boolean; message: string } | null>(null);
  const [contentApply, setContentApply] = useState(true);
  const [contentDirty, setContentDirty] = useState(false);
  const [contentDiff, setContentDiff] = useState<ConfigDiff | null>(null);
  const [contentDiffLoading, setContentDiffLoading] = useState(false);
  const [contentDiffError, setContentDiffError] = useState('');
  const contentRequestRef = useRef(0);
  const activateDiffRequestRef = useRef(0);
  const refreshDiffRequestRef = useRef(0);

  const [activateTarget, setActivateTarget] = useState<string | null>(null);
  const [activateDiff, setActivateDiff] = useState<ConfigDiff | null>(null);
  const [activateDiffLoading, setActivateDiffLoading] = useState(false);
  const [activateDiffError, setActivateDiffError] = useState('');
  const [activateError, setActivateError] = useState('');

  const [refreshConfirmTarget, setRefreshConfirmTarget] = useState<string | null>(null);
  const [refreshError, setRefreshError] = useState('');
  const [refreshDiff, setRefreshDiff] = useState<ConfigDiff | null>(null);
  const [refreshDiffLoading, setRefreshDiffLoading] = useState(false);
  const [refreshDiffError, setRefreshDiffError] = useState('');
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
    setTestResult(null);
    setSourceModalOpen(true);
  };

  const openEditSource = (src: SourceStatus) => {
    setEditingName(src.name);
    setForm(formFromSource(src));
    setTestResult(null);
    setSourceModalOpen(true);
  };

  const openCopySource = (src: SourceStatus) => {
    const existing = new Set(sources.map((item) => item.name));
    let candidate = `${src.name}-copy`;
    let suffix = 2;
    while (existing.has(candidate)) {
      candidate = `${src.name}-copy-${suffix++}`;
    }
    setEditingName(null);
    const copy = { ...formFromSource(src), name: candidate, activate: false };
    if (src.type === 'local') {
      copy.copyFrom = src;
      copy.path = localCopyPath(src.path ?? '', sources.map((item) => item.path));
    }
    setForm(copy);
    setTestResult(null);
    setSourceModalOpen(true);
  };

  const buildSourcePayload = (nameOverride?: string): ConfigSource | null => {
    const name = (nameOverride ?? form.name).trim();
    if (!name) {
      toast('请输入配置源名称', 'error');
      return null;
    }
    const source: ConfigSource = { name, type: form.type };
    if (form.type === 'local') {
      if (!form.path.trim()) {
        toast('请输入本地配置路径', 'error');
        return null;
      }
      source.path = form.path.trim();
    } else {
      if (!form.url.trim()) {
        toast('请输入远程订阅 URL', 'error');
        return null;
      }
      source.url = form.url.trim();
      try {
        if (form.interval.trim()) {
          source.interval = parseIntegerField('自动刷新间隔', form.interval, 0, 2147483647);
        }
        if (form.timeout.trim()) {
          source.timeout = parseIntegerField('请求超时', form.timeout, 1, 2147483647);
        }
        if (form.sizeLimit.trim()) {
          source['size-limit'] = parseIntegerField('大小限制', form.sizeLimit, 1, 2147483647);
        }
      } catch (err) {
        toast((err as Error).message, 'error');
        return null;
      }
      if (form.proxy.trim()) source.proxy = form.proxy.trim();
      const headers = parseHeaders(form.headers);
      if (Object.keys(headers).length > 0) source.header = headers;
    }
    return source;
  };

  const submitSource = async (event: FormEvent) => {
    event.preventDefault();
    const name = form.name.trim();
    if (!name) {
      toast('请输入配置源名称', 'error');
      return;
    }
    if (!editingName && sources.some((src) => src.name === name)) {
      toast('配置源名称已存在，请选择其他名称', 'error');
      return;
    }
    const source = buildSourcePayload(name);
    if (!source) return;
    setBusy('save-source');
    let renamedFrom: string | null = null;
    try {
      const previous = editingName && name !== editingName ? editingName : null;
      const query = new URLSearchParams();
      if (form.copyFrom) query.set('copyFrom', form.copyFrom.name);
      else if (!editingName) query.set('create', 'true');
      if (form.activate) {
        query.set('activate', 'true');
        if (previous) query.set('previous', previous);
      } else if (previous) {
        await api.post(`/config-sources/${encodeURIComponent(previous)}/rename`, { 'new-name': name });
        renamedFrom = previous;
        setEditingName(name);
      }
      const path = `/config-sources/${encodeURIComponent(name)}`;
      await api.put(query.size ? `${path}?${query}` : path, source);
      toast(form.activate ? `配置源 ${name} 已保存并启用` : `配置源 ${name} 已保存`, 'success');
      setSourceModalOpen(false);
      setTestResult(null);
      poll.refresh();
      if (form.activate) await refreshConfig();
      window.dispatchEvent(new Event('mihomo-backups-changed'));
    } catch (err) {
      if (renamedFrom) {
        try {
          await api.post(`/config-sources/${encodeURIComponent(name)}/rename`, { 'new-name': renamedFrom });
          setEditingName(renamedFrom);
          poll.refresh();
          window.dispatchEvent(new Event('mihomo-backups-changed'));
        } catch {
          // keep the renamed name if rollback fails; the error below still surfaces the save failure
        }
      }
      toast((err as Error).message || '保存配置源失败', 'error');
    } finally {
      setBusy(null);
    }
  };

  const testSourceConnection = async () => {
    const source = buildSourcePayload(form.name.trim() || 'test');
    if (!source) return;
    if (form.copyFrom) source.path = form.copyFrom.path;
    setTestLoading(true);
    setTestResult(null);
    try {
      const res = await api.post<SourceTestResponse>('/config-sources/test', source);
      setTestResult({
        ok: true,
        message: `读取成功且 YAML 校验通过（${formatBytes(res.size)}）`,
        size: res.size,
        sha256: res.sha256,
        subscriptionUserInfo: res['subscription-user-info'],
      });
      toast('测试连接与 YAML 校验通过', 'success');
    } catch (err) {
      const message = (err as Error).message || '测试连接失败';
      setTestResult({ ok: false, message });
      toast(message, 'error');
    } finally {
      setTestLoading(false);
    }
  };

  const openActivateSource = async (name: string) => {
    if (explicit) {
      toast('CLI 显式配置模式下不能启用配置源', 'error');
      return;
    }
    const requestId = ++activateDiffRequestRef.current;
    setActivateTarget(name);
    setActivateDiff(null);
    setActivateDiffError('');
    setActivateError('');
    setActivateDiffLoading(true);
    try {
      const diff = await api.post<ConfigDiff>('/configs/diff', { source: name });
      if (requestId !== activateDiffRequestRef.current) return;
      setActivateDiff(diff);
    } catch (err) {
      if (requestId !== activateDiffRequestRef.current) return;
      setActivateDiffError((err as Error).message || '无法计算配置差异');
    } finally {
      if (requestId === activateDiffRequestRef.current) setActivateDiffLoading(false);
    }
  };

  const confirmActivateSource = async () => {
    if (!activateTarget || !activateDiff?.previewId) return;
    const name = activateTarget;
    setBusy(`activate:${name}`);
    setActivateError('');
    try {
      await api.post(withPreview(`/config-sources/${encodeURIComponent(name)}/activate`, activateDiff.previewId));
      toast(`已切换到配置源 ${name}`, 'success');
      setActivateTarget(null);
      poll.refresh();
      await refreshConfig();
      window.dispatchEvent(new Event('mihomo-backups-changed'));
    } catch (err) {
      const message = (err as Error).message || '切换配置源失败';
      setActivateError(message);
      toast(message, 'error');
    } finally {
      setBusy(null);
    }
  };

  const openRefreshConfirm = async (name: string) => {
    if (explicit) {
      toast('CLI 显式配置模式下不能刷新配置源', 'error');
      return;
    }
    const requestId = ++refreshDiffRequestRef.current;
    setRefreshConfirmTarget(name);
    setRefreshError('');
    setRefreshDiff(null);
    setRefreshDiffError('');
    setRefreshDiffLoading(true);
    try {
      const diff = await api.post<ConfigDiff>('/configs/diff', { source: name });
      if (requestId !== refreshDiffRequestRef.current) return;
      setRefreshDiff(diff);
    } catch (err) {
      if (requestId !== refreshDiffRequestRef.current) return;
      setRefreshDiffError((err as Error).message || '无法计算配置差异');
    } finally {
      if (requestId === refreshDiffRequestRef.current) setRefreshDiffLoading(false);
    }
  };

  const refreshSource = async (name: string, fromModal = false) => {
    if (explicit) {
      toast('CLI 显式配置模式下不能刷新配置源', 'error');
      return false;
    }
    setBusy(`refresh:${name}`);
    if (fromModal) setRefreshError('');
    try {
      const path = `/config-sources/${encodeURIComponent(name)}/refresh`;
      const result = await api.post<{ applied: boolean }>(fromModal ? withPreview(path, refreshDiff?.previewId ?? '') : path);
      if (fromModal && result.applied === false) {
        toast('订阅未变化，保留现有连接', 'info');
      } else {
        toast(`配置源 ${name} 已刷新`, 'success');
      }
      if (fromModal) setRefreshConfirmTarget(null);
      poll.refresh();
      if (fromModal) await refreshConfig();
      window.dispatchEvent(new Event('mihomo-backups-changed'));
      return true;
    } catch (err) {
      const message = (err as Error).message || '刷新配置源失败';
      if (fromModal) setRefreshError(message);
      toast(message, 'error');
      return false;
    } finally {
      setBusy(null);
    }
  };

  const openSourceContent = async (src: SourceStatus) => {
    if (explicit) {
      toast('CLI 显式配置模式下不能编辑配置源内容', 'error');
      return;
    }
    const requestId = ++contentRequestRef.current;
    setContentName(src.name);
    setContentType(src.type === 'local' ? 'local' : 'remote');
    setContentIsActive(!!src.active);
    setContentModalOpen(true);
    setContentLoading(true);
    setContentError('');
    setContentData(null);
    setContentText('');
    setContentValidation(null);
    setContentApply(!!src.active);
    setContentDirty(false);
    setContentDiff(null);
    setContentDiffLoading(false);
    setContentDiffError('');
    try {
      const res = await api.get<SourceContentResponse>(`/config-sources/${encodeURIComponent(src.name)}/content`);
      if (requestId !== contentRequestRef.current) return;
      setContentData(res);
      setContentText(res.content ?? '');
    } catch (err) {
      if (requestId !== contentRequestRef.current) return;
      setContentError((err as Error).message || '读取配置内容失败');
    } finally {
      if (requestId === contentRequestRef.current) setContentLoading(false);
    }
  };

  const validateSourceContent = async () => {
    if (!contentText.trim()) {
      setContentValidation({ ok: false, message: '配置内容不能为空' });
      return;
    }
    setBusy('validate-content');
    setContentValidation(null);
    try {
      await api.post('/configs/validate', { payload: contentText });
      setContentValidation({ ok: true, message: 'YAML 校验通过，可以保存到本地配置源' });
      toast('YAML 校验通过', 'success');
    } catch (err) {
      const message = (err as Error).message || 'YAML 校验失败';
      setContentValidation({ ok: false, message });
      toast(message, 'error');
    } finally {
      setBusy(null);
    }
  };

  const previewContentDiff = async () => {
    if (!contentText.trim()) {
      setContentDiffError('配置内容不能为空');
      return;
    }
    const requestId = contentRequestRef.current;
    setContentDiffLoading(true);
    setContentDiff(null);
    setContentDiffError('');
    try {
      const diff = await api.post<ConfigDiff>('/configs/diff', { payload: contentText });
      if (requestId === contentRequestRef.current) setContentDiff(diff);
    } catch (err) {
      if (requestId === contentRequestRef.current) setContentDiffError((err as Error).message || '无法计算配置差异');
    } finally {
      if (requestId === contentRequestRef.current) setContentDiffLoading(false);
    }
  };

  const closeContentModal = () => {
    if (busy === 'save-content') return;
    if (contentDirty && !window.confirm('配置内容尚未保存，确定关闭吗？')) return;
    contentRequestRef.current += 1;
    setContentModalOpen(false);
  };

  const saveSourceContent = async () => {
    if (!contentName) return;
    if (explicit) {
      toast('CLI 显式配置模式下不能编辑配置源内容', 'error');
      return;
    }
    if (!contentText.trim()) {
      setContentError('配置内容不能为空');
      return;
    }
    setBusy('save-content');
    setContentError('');
    try {
      const path = `/config-sources/${encodeURIComponent(contentName)}/content`;
      const res = await api.put<{ status: string; applied: boolean; source: SourceContentResponse }>(
        contentDiff ? withPreview(path, contentDiff.previewId) : path,
        { content: contentText, apply: contentApply && contentIsActive },
      );
      toast(
        res?.applied
          ? '本地配置源已保存并重新加载生效（编辑前已自动备份）'
          : '本地配置源已保存（编辑前已自动备份）',
        'success',
      );
      setContentModalOpen(false);
      setContentValidation(null);
      poll.refresh();
      if (res?.applied) await refreshConfig();
      window.dispatchEvent(new Event('mihomo-backups-changed'));
    } catch (err) {
      const message = (err as Error).message || '保存配置源内容失败';
      setContentError(message);
      toast(message, 'error');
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
      window.dispatchEvent(new Event('mihomo-backups-changed'));
    } catch (err) {
      toast((err as Error).message || '删除配置源失败', 'error');
    } finally {
      setBusy(null);
    }
  };

  const saveService = async (event: FormEvent) => {
    event.preventDefault();
    if (!service) {
      toast('服务配置尚未加载完成，请稍后重试', 'error');
      return;
    }
    let routingMark: number;
    try {
      routingMark = parseIntegerField('控制面路由标记', serviceForm.externalControllerRoutingMark, 0, 4294967295);
    } catch (err) {
      toast((err as Error).message, 'error');
      return;
    }
    const oldSecret = data?.service?.secret ?? '';
    setBusy('save-service');
    try {
      const res = await api.put<ServiceUpdateResponse>('/service', {
        'external-controller': serviceForm.externalController.trim(),
        'external-controller-tls': serviceForm.externalControllerTLS.trim(),
        'external-controller-unix': serviceForm.externalControllerUnix.trim(),
        'external-controller-pipe': serviceForm.externalControllerPipe.trim(),
        'external-controller-routing-mark': routingMark,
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
      setServiceModalOpen(false);
      if (res['secret-changed'] && res['reauth-required']) {
        if (res['secret-applied']) {
          // The control plane already accepts only the new secret. Force an
          // immediate re-auth instead of waiting for the next poll to fail.
          try {
            sessionStorage.setItem('mihomo.authNotice', 'API 密钥已变更，旧密钥已失效，请使用新密钥重新认证。');
          } catch {
            // ignore storage errors
          }
          setSecret('');
          setReauthPrompt(null);
          window.dispatchEvent(new Event('mihomo-unauthorized'));
          return;
        }
        await refreshConfig();
        poll.refresh();
        setReauthPrompt({ applied: false });
        return;
      }
      poll.refresh();
      if (res['secret-changed'] && oldSecret && !serviceForm.secret) {
        setSecret('');
        toast('API 密钥已清除，控制面认证已关闭；请确认控制面仅监听本机回环地址', 'info');
        return;
      }
      toast('服务配置已保存，控制面监听/前端/TLS 等变更需重启内核后生效', 'success');
    } catch (err) {
      toast((err as Error).message || '保存服务配置失败', 'error');
    } finally {
      setBusy(null);
    }
  };

  const handleReauth = async () => {
    if (!reauthPrompt) return;
    if (reauthPrompt.applied) {
      sessionStorage.setItem('mihomo.authNotice', 'API 密钥已变更，旧密钥已失效，请使用新密钥重新认证。');
      setSecret('');
      setReauthPrompt(null);
      window.dispatchEvent(new Event('mihomo-unauthorized'));
      return;
    }
    setReauthBusy(true);
    try {
      await api.post('/restart');
      toast('已发送重启指令，重启完成后将进入重新认证页面', 'info');
      window.setTimeout(() => {
        sessionStorage.setItem('mihomo.authNotice', '内核已重启，请使用新的 API 密钥重新认证。');
        setSecret('');
        setReauthPrompt(null);
        setReauthBusy(false);
        window.dispatchEvent(new Event('mihomo-unauthorized'));
      }, 1500);
    } catch (err) {
      setReauthBusy(false);
      toast((err as Error).message || '重启内核失败', 'error');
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
  const exposedControlAddresses = service
    ? [service['external-controller'], service['external-controller-tls']].filter(
        (address): address is string => !!address && controlAddressExposed(address),
      )
    : [];
  const secretMissing = service ? !service.secret : false;
  const controlEnabled = !!(service?.['external-controller'] || service?.['external-controller-tls']);

  const openServiceModal = () => {
    if (!service) {
      toast('服务配置尚未加载完成，请稍后重试', 'error');
      return;
    }
    setServiceForm(serviceFormFrom(service));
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
              {activeSource?.temporary ? '临时 YAML' : currentSourceName || '—'}
              {activeSource?.pending && !explicit && <Badge tone="warning">有待应用的更改</Badge>}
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
            远程 Clash 订阅 YAML 中的 external-controller、secret、external-ui、TLS 等服务级字段会被忽略。修改控制面地址或前端/TLS 地址后请重启内核生效；修改 API 密钥后需要重新认证。
            {data?.explicit && ' 当前通过 -f/-config 启动，命令行配置优先且远程自动刷新已暂停。'}
          </span>
        </div>
        {exposedControlAddresses.length > 0 && (
          <div className="security-alert">
            <AlertTriangle size={17} />
            <div>
              <strong>
                控制面监听地址暴露风险{secretMissing ? '（且未设置 API 密钥）' : ''}
              </strong>
              <p>
                检测到控制面监听在非回环地址 <code className="mono">{exposedControlAddresses.join(', ')}</code>，可被局域网或公网访问。
                {secretMissing
                  ? ' 当前 secret 为空，任何能访问该地址的客户端都可直接控制内核，存在严重未授权访问风险。'
                  : ' 请确认防火墙已限制来源并配置强 API 密钥。'}
                建议改为仅监听 <code className="mono">127.0.0.1</code> 或 <code className="mono">[::1]</code>。
              </p>
              <a className="link-btn" href="#/diagnostics">
                查看安全体检 →
              </a>
            </div>
          </div>
        )}
        {exposedControlAddresses.length === 0 && controlEnabled && secretMissing && (
          <div className="security-banner-soft">
            <AlertTriangle size={14} />
            <span>当前控制面仅监听本机回环地址，但仍建议设置 API 密钥（secret）以限制本机其他应用直接访问控制面 API。</span>
          </div>
        )}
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
        ) : poll.error && !data ? (
          <EmptyState
            icon={<AlertTriangle size={24} />}
            title="加载配置源失败"
            description={poll.error.message}
          />
        ) : sources.length === 0 ? (
          <EmptyState
            icon={<CloudDownload size={24} />}
            title="暂无配置源"
            description="点击右上角「添加配置源」创建本地或远程配置订阅。"
          />
        ) : (
          <div className="source-list">
            {sources.map((src) => {
              const state = sourceState(src, currentSourceName, explicit);
              const isRemote = src.type === 'remote';
              const isBusy = busy === `activate:${src.name}` || busy === `refresh:${src.name}` || busy === `delete:${src.name}`;
              const sub = parseSubscriptionUserInfo(src['subscription-user-info']);
              const subPercent =
                sub && sub.total > 0 ? Math.min(100, Math.round(((sub.upload + sub.download) / sub.total) * 100)) : null;
              const history = src.errorHistory ?? [];
              return (
                <div key={src.name} className={classNames('source-card', state === 'running' && 'source-active')}>
                  <div className="source-head">
                    <div className="source-title-wrap">
                      <span className={classNames('source-icon', isRemote ? 'source-icon-remote' : 'source-icon-local')}>
                        {isRemote ? <CloudDownload size={18} /> : <HardDrive size={18} />}
                      </span>
                      <div className="source-title">
                        <div className="source-name-row">
                          <h3>{src.name}</h3>
                          <Badge tone={isRemote ? 'accent' : 'info'}>{isRemote ? '远程订阅' : '本地文件'}</Badge>
                          {state === 'explicit' ? (
                            <Badge tone="warning">CLI 覆盖中（未生效）</Badge>
                          ) : state === 'temporary' ? (
                            <Badge tone="warning">正在使用临时 YAML</Badge>
                          ) : state === 'fallback' ? (
                            <Badge tone="warning">已启用 · 当前回退 {currentSourceName}</Badge>
                          ) : state === 'pending' ? (
                            <Badge tone="warning">已保存 · 待应用</Badge>
                          ) : (
                            state === 'running' && (
                              <Badge tone="success">
                                <CheckCircle2 size={11} /> 当前生效
                              </Badge>
                            )
                          )}
                          {src.fromCache && (src.active || src.name === currentSourceName) && (
                            <Badge tone="warning">使用缓存</Badge>
                          )}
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
                      <button
                        type="button"
                        className="btn btn-secondary btn-sm"
                        disabled={busy !== null || explicit}
                        title={explicit ? 'CLI 显式配置模式下不可操作配置源内容' : undefined}
                        onClick={() => void openSourceContent(src)}
                      >
                        <FileCode2 size={14} /> 内容
                      </button>
                      {(state === 'inactive' || state === 'pending' || state === 'temporary' || state === 'fallback') && (
                        <button
                          type="button"
                          className="btn btn-primary btn-sm"
                          disabled={busy !== null || explicit}
                          title={explicit ? 'CLI 显式配置模式下不可切换配置源' : undefined}
                          onClick={() => void openActivateSource(src.name)}
                        >
                          {busy === `activate:${src.name}` ? <Spinner size={14} /> : <Play size={14} />}
                          {src.active ? '应用' : '启用'}
                        </button>
                      )}
                      <button
                        type="button"
                        className="btn btn-secondary btn-sm"
                        disabled={busy !== null || explicit}
                        title={explicit ? 'CLI 显式配置模式下不可刷新配置源' : undefined}
                        onClick={() => {
                          if (src.active) {
                            void openRefreshConfirm(src.name);
                          } else {
                            void refreshSource(src.name);
                          }
                        }}
                      >
                        {busy === `refresh:${src.name}` ? <Spinner size={14} /> : <RefreshCw size={14} />}
                        刷新
                      </button>
                      <button
                        type="button"
                        className="btn btn-ghost btn-sm"
                        disabled={busy !== null}
                        onClick={() => openCopySource(src)}
                      >
                        <Copy size={14} /> 复制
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
                        title={src.active ? '已选配置源不能删除' : '删除配置源'}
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
                        {src.nextRefreshAt && hasRealTime(src.nextRefreshAt) && (
                          <span title={formatDateTime(src.nextRefreshAt)}>
                            <Clock size={12} /> 下次刷新：{formatDateTime(src.nextRefreshAt)}
                          </span>
                        )}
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
                    {src.lastSuccessAt && hasRealTime(src.lastSuccessAt) && (
                      <span title={formatDateTime(src.lastSuccessAt)}>上次成功：{formatRelative(src.lastSuccessAt)}</span>
                    )}
                    {src.size ? <span className="mono">{formatBytes(src.size)}</span> : null}
                    {src.sha256 && (
                      <span className="mono" title={src.sha256}>
                        SHA {shortHash(src.sha256)}
                      </span>
                    )}
                    {!sub && src['subscription-user-info'] && (
                      <span className="mono ellipsis">{src['subscription-user-info']}</span>
                    )}
                  </div>
                  {sub && (
                    <div className="source-sub-usage">
                      <div className="sub-usage-head">
                        <span>订阅流量</span>
                        <span>
                          {formatBytes(sub.upload + sub.download)} / {sub.total > 0 ? formatBytes(sub.total) : '不限'}
                        </span>
                      </div>
                      <div className="progress">
                        <div className="progress-bar" style={{ width: `${subPercent ?? 0}%` }} />
                      </div>
                      <div className="sub-usage-foot">
                        <span>
                          ↑ {formatBytes(sub.upload)} · ↓ {formatBytes(sub.download)}
                        </span>
                        {sub.expire > 0 && (
                          <span>到期：{formatUnixTimestamp(sub.expire)}</span>
                        )}
                      </div>
                    </div>
                  )}
                  {src.lastError && (
                    <div className="source-error">
                      <AlertTriangle size={13} /> {src.lastError}
                    </div>
                  )}
                  {history.length > 0 && (
                    <details className="source-error-history">
                      <summary>最近错误记录（{history.length}）</summary>
                      <ul>
                        {[...history]
                          .reverse()
                          .map((entry, index) => (
                            <li key={`${entry.time}-${index}`}>
                              <span className="mono">{formatDateTime(entry.time)}</span>
                              <span>{entry.error}</span>
                            </li>
                          ))}
                      </ul>
                    </details>
                  )}
                </div>
              );
            })}
          </div>
        )}
      </Card>

      <BackupsPanel />

      <Modal
        open={sourceModalOpen}
        title={form.copyFrom ? '复制本地配置源' : editingName ? `编辑配置源：${editingName}` : '添加配置源'}
        onClose={() => {
          if (busy !== 'save-source') {
            setSourceModalOpen(false);
            setTestResult(null);
          }
        }}
        width={680}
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
            <Field
              label="名称"
              hint={editingName ? '修改名称会重命名配置源并同步迁移缓存快照' : '用于标识配置源，支持随时重命名'}
            >
              <input
                className="input"
                value={form.name}
                onChange={(event) => {
                  setForm({ ...form, name: event.target.value });
                  setTestResult(null);
                }}
                placeholder="例如 airport-sub"
              />
            </Field>
            <Field label="类型">
              <select
                className="select"
                value={form.type}
                disabled={!!form.copyFrom}
                onChange={(event) => setForm({ ...form, type: event.target.value as SourceForm['type'] })}
              >
                <option value="remote">remote - 远程 Clash 订阅 URL</option>
                <option value="local">local - 本地 Clash YAML 文件</option>
              </select>
            </Field>
          </div>
          {form.type === 'local' ? (
            <Field label={form.copyFrom ? '副本文件路径' : '本地文件路径'} hint={form.copyFrom
              ? '保存时将原文件复制到新路径。已有文件不会被覆盖，校验时读取原文件。'
              : '相对于 home 目录或 home 目录/安全路径内的绝对路径'}>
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
          <div className="source-test-row">
            <button
              type="button"
              className="btn btn-secondary"
              disabled={testLoading || busy !== null}
              onClick={() => void testSourceConnection()}
            >
              {testLoading ? <Spinner size={14} /> : <ShieldCheck size={14} />}
              测试连接并校验 YAML
            </button>
            <span className="muted">仅读取测试并解析校验，不保存配置源或远程缓存</span>
          </div>
          {testResult && (
            <div className={classNames('source-test-result', testResult.ok ? 'ok' : 'invalid')}>
              {testResult.ok ? <CheckCircle2 size={14} /> : <AlertTriangle size={14} />}
              <div>
                <strong>{testResult.ok ? '测试通过' : '测试失败'}</strong>
                <div>{testResult.message}</div>
                {testResult.ok && (
                  <div className="source-test-meta mono">
                    {testResult.size !== undefined && <span>{formatBytes(testResult.size)}</span>}
                    {testResult.sha256 && <span title={testResult.sha256}>SHA {shortHash(testResult.sha256)}</span>}
                    {testResult.subscriptionUserInfo && <span>{testResult.subscriptionUserInfo}</span>}
                  </div>
                )}
              </div>
            </div>
          )}
          <div className="hint-line">
            <Server size={14} />
            <span>
              配置源只控制 Clash 数据面；服务控制面与前端地址不会被远程 YAML 覆盖。切换或重载配置源前会自动备份当前配置并展示差异确认。
            </span>
          </div>
        </form>
      </Modal>

      <Modal
        open={contentModalOpen}
        title={
          contentType === 'local'
            ? `配置源内容：${contentName}`
            : `远程快照预览（只读）：${contentName}`
        }
        onClose={closeContentModal}
        width={920}
        footer={
          contentType === 'remote' ? (
            <button type="button" className="btn btn-secondary" onClick={closeContentModal}>
              关闭
            </button>
          ) : (
            <>
              <button
                type="button"
                className="btn btn-ghost"
                disabled={busy === 'save-content'}
                onClick={closeContentModal}
              >
                取消
              </button>
              <button
                type="button"
                className="btn btn-secondary"
                disabled={busy !== null || contentLoading || !contentText.trim() || contentDiffLoading}
                onClick={() => void previewContentDiff()}
              >
                {contentDiffLoading ? <Spinner size={14} /> : <FileCode2 size={14} />}
                预览差异
              </button>
              <button
                type="button"
                className="btn btn-secondary"
                disabled={busy !== null || contentLoading || !contentText.trim()}
                onClick={() => void validateSourceContent()}
              >
                {busy === 'validate-content' ? <Spinner size={14} /> : <CheckCircle2 size={14} />}
                校验 YAML
              </button>
              <button
                type="button"
                className="btn btn-primary"
                disabled={busy !== null || contentLoading || !contentText.trim() || contentDiffLoading || !!contentDiffError}
                onClick={() => void saveSourceContent()}
              >
                {busy === 'save-content' ? <Spinner size={14} /> : <Save size={14} />}
                保存本地内容
              </button>
            </>
          )
        }
      >
        <div className="settings-form source-content-modal">
          {contentType === 'remote' ? (
            <div className="hint-line">
              <AlertTriangle size={14} />
              <span>
                远程配置源内容只读显示本地缓存快照（不会发起远端请求）。如需更新快照请在配置源卡片点击「刷新」；切换配置源前会自动备份当前配置。
              </span>
            </div>
          ) : (
            <div className="hint-line">
              <AlertTriangle size={14} />
              <span>
                保存前会校验完整 YAML 与本地 service.yaml 覆盖配置；保存采用原子写入，并自动把编辑前内容保存到「配置备份与回滚」。{contentIsActive && ' 这是已选配置源，可勾选保存后立即重载。'}
              </span>
            </div>
          )}
          {contentLoading ? (
            <div className="center-loading">
              <Spinner size={20} /> 正在读取配置内容…
            </div>
          ) : contentError && !contentData ? (
            <div className="form-error">
              <AlertTriangle size={14} /> {contentError}
            </div>
          ) : (
            <>
              <div className="source-content-meta">
                <Badge tone={contentType === 'local' ? 'info' : 'accent'}>
                  {contentType === 'local' ? '本地文件（可编辑）' : '远程缓存快照（只读）'}
                </Badge>
                {contentData?.path && (
                  <span className="mono ellipsis" title={contentData.path}>
                    {contentData.path}
                  </span>
                )}
                {contentData?.size !== undefined && <span>{formatBytes(contentData.size)}</span>}
                {contentData?.sha256 && (
                  <span className="mono" title={contentData.sha256}>
                    SHA {shortHash(contentData.sha256)}
                  </span>
                )}
                {contentData?.updatedAt && hasRealTime(contentData.updatedAt) && (
                  <span>更新于：{formatDateTime(contentData.updatedAt)}</span>
                )}
              </div>
              <textarea
                className={classNames('textarea code-textarea source-content-textarea', contentError && 'input-error')}
                rows={22}
                value={contentText}
                readOnly={contentType === 'remote' || contentDiffLoading}
                spellCheck={false}
                onChange={(event) => {
                  if (contentType === 'remote') return;
                  setContentText(event.target.value);
                  setContentDirty(true);
                  setContentValidation(null);
                  setContentDiff(null);
                  setContentDiffError('');
                  setContentError('');
                }}
              />
              {contentType === 'local' && contentValidation && (
                <div className={classNames('yaml-validation', contentValidation.ok ? 'ok' : 'invalid')}>
                  {contentValidation.ok ? <CheckCircle2 size={14} /> : <AlertTriangle size={14} />}
                  {contentValidation.message}
                </div>
              )}
              {contentError && contentData && (
                <div className="form-error">
                  <AlertTriangle size={14} /> {contentError}
                </div>
              )}
              {contentType === 'local' && contentDiffError && (
                <div className="form-info">
                  <AlertTriangle size={14} /> 无法计算差异：{contentDiffError}
                </div>
              )}
              {contentType === 'local' && contentDiff && (
                <div className="source-content-diff">
                  <ConfigDiffView diff={contentDiff} />
                </div>
              )}
              {contentType === 'local' && (
                <div className="source-content-foot">
                  {contentIsActive ? (
                    <label className="check-row check-row-inline">
                      <input
                        type="checkbox"
                        checked={contentApply}
                        onChange={(event) => setContentApply(event.target.checked)}
                      />
                      <span>保存后立即重载当前配置源使其生效</span>
                    </label>
                  ) : (
                    <span className="muted">当前不是生效配置源，保存只更新本地文件与状态，不会切换当前配置源。</span>
                  )}
                  {contentDirty && <Badge tone="warning">内容已修改但尚未保存</Badge>}
                </div>
              )}
            </>
          )}
        </div>
      </Modal>

      <Modal
        open={activateTarget !== null}
        title={`切换配置源：${activateTarget ?? ''}`}
        onClose={() => {
          if (busy !== `activate:${activateTarget}`) setActivateTarget(null);
        }}
        width={820}
        footer={
          <>
            <button
              type="button"
              className="btn btn-ghost"
              disabled={busy === `activate:${activateTarget}`}
              onClick={() => setActivateTarget(null)}
            >
              取消
            </button>
            <button
              type="button"
              className="btn btn-primary"
              disabled={busy !== null || activateDiffLoading || !activateDiff?.previewId}
              onClick={() => void confirmActivateSource()}
            >
              {busy === `activate:${activateTarget}` ? <Spinner size={14} /> : <Play size={14} />}
              确认切换并应用
            </button>
          </>
        }
      >
        <div className="settings-form">
          <div className="hint-line">
            <AlertTriangle size={14} />
            <span>
              切换前会自动快照当前 service.yaml 与生效中的本地配置源。若新配置解析或应用失败，当前运行配置和生效配置源保持不变；切换成功后会断开现有连接，让新配置立即生效。
            </span>
          </div>
          {activateDiffLoading ? (
            <div className="center-loading">
              <Spinner size={20} /> 正在计算与当前运行配置的差异…
            </div>
          ) : activateDiffError ? (
            <div className="form-error">
              <AlertTriangle size={14} /> 无法计算差异：{activateDiffError}
            </div>
          ) : activateDiff ? (
            <ConfigDiffView diff={activateDiff} />
          ) : (
            <div className="muted">请重新打开窗口获取预览。</div>
          )}
          {activateError && (
            <div className="form-error">
              <AlertTriangle size={14} /> 切换失败（当前配置保持不变）：{activateError}
            </div>
          )}
        </div>
      </Modal>

      <Modal
        open={refreshConfirmTarget !== null}
        title="刷新当前配置源"
        onClose={() => {
          if (busy !== `refresh:${refreshConfirmTarget}`) setRefreshConfirmTarget(null);
        }}
        footer={
          <>
            <button
              type="button"
              className="btn btn-ghost"
              disabled={busy === `refresh:${refreshConfirmTarget}`}
              onClick={() => setRefreshConfirmTarget(null)}
            >
              取消
            </button>
            <button
              type="button"
              className="btn btn-primary"
              disabled={busy !== null || refreshDiffLoading || !refreshDiff?.previewId || refreshDiff.candidate?.fromCache}
              onClick={() => {
                if (refreshConfirmTarget) void refreshSource(refreshConfirmTarget, true);
              }}
            >
              {busy === `refresh:${refreshConfirmTarget}` ? <Spinner size={14} /> : <RefreshCw size={14} />}
              确认刷新
            </button>
          </>
        }
      >
        <div className="settings-form">
          <p className="modal-text">
            确定刷新配置源 <strong>{refreshConfirmTarget}</strong> 吗？订阅内容和生效设置均未改变时会保留现有连接。
          </p>
          <div className="hint-line">
            <AlertTriangle size={14} />
            <span>需要应用配置时会先自动备份，成功后断开现有连接。需要强制重载时，请使用概览页的「重载配置源」。</span>
          </div>
          {refreshDiffLoading ? (
            <div className="center-loading">
              <Spinner size={20} /> 正在计算与当前运行配置的差异…
            </div>
          ) : refreshDiffError ? (
            <div className="form-info">
              <AlertTriangle size={14} /> 无法计算差异：{refreshDiffError}
            </div>
          ) : refreshDiff ? (
            <>
              {refreshDiff.candidate?.fromCache && <div className="form-error">远程获取失败，仅展示缓存。请稍后重新刷新。</div>}
              <ConfigDiffView diff={refreshDiff} />
            </>
          ) : (
            <div className="muted">请重新打开窗口获取预览。</div>
          )}
          {refreshError && (
            <div className="form-error">
              <AlertTriangle size={14} /> 刷新失败：{refreshError}
            </div>
          )}
        </div>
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
          <Field label="API 密钥 (secret)" hint="修改后立即生效并强制重新认证；设置为空会关闭控制面认证，请确保仅监听本机地址">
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

      <Modal
        open={reauthPrompt !== null}
        title="API 密钥已变更，需要重新认证"
        onClose={() => {
          if (!reauthPrompt?.applied && !reauthBusy) setReauthPrompt(null);
        }}
        footer={
          <>
            {reauthPrompt && !reauthPrompt.applied && (
              <button
                type="button"
                className="btn btn-ghost"
                disabled={reauthBusy}
                onClick={() => setReauthPrompt(null)}
              >
                稍后手动重启
              </button>
            )}
            <button
              type="button"
              className="btn btn-primary"
              disabled={reauthBusy}
              onClick={() => void handleReauth()}
            >
              {reauthBusy ? <Spinner size={14} /> : <ShieldCheck size={14} />}
              {reauthPrompt?.applied ? '清除旧密钥并重新认证' : '立即重启并重新认证'}
            </button>
          </>
        }
      >
        {reauthPrompt?.applied ? (
          <div className="modal-text">
            <p>
              新的 API 密钥已保存并立即生效，旧密钥与当前会话已失效。为防止旧密钥继续留在浏览器中，必须清除本地保存的密钥并使用新密钥重新登录。
            </p>
            <p className="muted">控制面监听地址或 TLS 等其他服务配置变更仍需重启内核后生效。</p>
          </div>
        ) : (
          <div className="modal-text">
            <p>
              新的 API 密钥已写入 service.yaml。由于控制面启动时未启用认证，新密钥需要重启内核后才会生效；重启后必须使用新密钥重新认证。
            </p>
            <p className="muted">可以点击「立即重启并重新认证」自动重启并进入登录页，或稍后手动重启内核并重新登录。</p>
          </div>
        )}
      </Modal>
    </div>
  );
}
