import { useEffect, useRef, useState } from 'react';
import {
  AlertTriangle,
  CloudUpload,
  Download,
  HardDrive,
  RefreshCw,
  RotateCcw,
  Trash2,
} from 'lucide-react';
import { api, downloadFile, setSecret } from '../lib/api';
import { classNames, formatBytes, formatDateTime, formatRelative, hasRealTime } from '../lib/format';
import { useApp } from '../context/AppContext';
import { Badge, Card, EmptyState, Modal, Spinner } from './ui';
import type { BackupMeta } from '../types';

const KIND_LABELS: Record<string, string> = {
  'clash-config': '本地 Clash 配置',
  'service-config': '服务配置 service.yaml',
  'config-source': '本地配置源',
};

const REASON_LABELS: Record<string, string> = {
  manual: '手动备份',
  'before-activate': '切换配置源前',
  'before-reload': '重新加载配置源前',
  'before-edit': '编辑配置源前',
  'before-source-update': '修改配置源前',
  'before-source-rename': '重命名配置源前',
  'before-source-delete': '删除配置源前',
  'before-restore': '恢复配置前',
  imported: '导入的备份',
};

function backupKindLabel(backup: BackupMeta): string {
  const base = KIND_LABELS[backup.kind] ?? backup.kind;
  if (backup.kind === 'config-source' && backup.source) return `${base} (${backup.source})`;
  return base;
}

export function BackupsPanel() {
  const { toast, refreshConfig } = useApp();
  const [backups, setBackups] = useState<BackupMeta[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [restoreTarget, setRestoreTarget] = useState<BackupMeta | null>(null);
  const [restoreError, setRestoreError] = useState('');
  const [deleteTarget, setDeleteTarget] = useState<BackupMeta | null>(null);
  const [reauthPrompt, setReauthPrompt] = useState<{ applied: boolean } | null>(null);
  const [reauthBusy, setReauthBusy] = useState(false);
  const fileInputRef = useRef<HTMLInputElement>(null);

  const loadBackups = async (showLoading = false) => {
    if (showLoading) setLoading(true);
    try {
      const res = await api.get<{ backups: BackupMeta[] }>('/backups');
      setBackups(res?.backups ?? []);
      setError(null);
    } catch (err) {
      setError((err as Error).message || '读取备份列表失败');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    void loadBackups(true);
    const onChanged = () => void loadBackups();
    window.addEventListener('mihomo-backups-changed', onChanged);
    return () => window.removeEventListener('mihomo-backups-changed', onChanged);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const createBackup = async () => {
    setBusy('create');
    try {
      const res = await api.post<{ backups: BackupMeta[] }>('/backups', { reason: 'manual' });
      const count = res?.backups?.length ?? 0;
      toast(`已创建 ${count} 份本地配置备份`, 'success');
      await loadBackups();
    } catch (err) {
      toast((err as Error).message || '创建备份失败', 'error');
    } finally {
      setBusy(null);
    }
  };

  const openRestore = (backup: BackupMeta) => {
    setRestoreError('');
    setRestoreTarget(backup);
  };

  const restoreBackup = async () => {
    if (!restoreTarget) return;
    setBusy('restore');
    setRestoreError('');
    try {
      const res = await api.post<{
        applied: boolean;
        'restart-required'?: boolean;
        'secret-changed'?: boolean;
        'secret-applied'?: boolean;
        'reauth-required'?: boolean;
      }>(`/backups/${encodeURIComponent(restoreTarget.id)}/restore`);
      const secretChanged = !!res?.['secret-changed'];
      if (secretChanged && res?.['reauth-required']) {
        setRestoreTarget(null);
        if (res['secret-applied']) {
          try {
            sessionStorage.setItem(
              'mihomo.authNotice',
              '恢复的配置备份包含新的 API 密钥，旧密钥已失效，请使用备份中的新密钥重新认证。',
            );
          } catch {
            // ignore storage errors
          }
          setSecret('');
          setReauthPrompt(null);
          window.dispatchEvent(new Event('mihomo-unauthorized'));
          return;
        }
        await refreshConfig();
        setReauthPrompt({ applied: false });
        await loadBackups();
        return;
      }
      if (secretChanged && res?.['secret-applied']) {
        setSecret('');
        toast('备份已恢复并清除 API 密钥，控制面认证已关闭；请确认仅监听本机回环地址', 'info');
      } else {
        const restartNote = res?.['restart-required'] ? '（服务配置需重启内核后完全生效）' : '';
        toast(
          res?.applied ? `备份已恢复并应用到当前运行配置${restartNote}` : `备份已恢复${restartNote}`,
          'success',
        );
      }
      setRestoreTarget(null);
      await loadBackups();
      if (res?.applied) await refreshConfig();
    } catch (err) {
      const message = (err as Error).message || '恢复备份失败';
      setRestoreError(message);
      toast(message, 'error');
    } finally {
      setBusy(null);
    }
  };

  const handleReauth = async () => {
    if (!reauthPrompt) return;
    setReauthBusy(true);
    try {
      await api.post('/restart');
      toast('已发送重启指令，重启完成后将进入重新认证页面', 'info');
      window.setTimeout(() => {
        try {
          sessionStorage.setItem('mihomo.authNotice', '内核已重启，请使用恢复备份中的新 API 密钥重新认证。');
        } catch {
          // ignore storage errors
        }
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

  const deleteBackup = async () => {
    if (!deleteTarget) return;
    const target = deleteTarget;
    setDeleteTarget(null);
    setBusy('delete');
    try {
      await api.delete(`/backups/${encodeURIComponent(target.id)}`);
      toast('备份已删除', 'success');
      await loadBackups();
    } catch (err) {
      toast((err as Error).message || '删除备份失败', 'error');
    } finally {
      setBusy(null);
    }
  };

  const downloadBackup = async (backup: BackupMeta) => {
    setBusy(`download:${backup.id}`);
    try {
      await downloadFile(`/backups/${encodeURIComponent(backup.id)}/download`, `mihomo-backup-${backup.id}.json`);
      toast('备份文件已开始下载', 'success');
    } catch (err) {
      toast((err as Error).message || '下载备份失败', 'error');
    } finally {
      setBusy(null);
    }
  };

  const onImportFile = async (file: File | null) => {
    if (!file) return;
    setBusy('import');
    try {
      const text = await file.text();
      let parsed: unknown;
      try {
        parsed = JSON.parse(text);
      } catch (err) {
        throw new Error(`备份文件不是合法 JSON：${(err as Error).message}`);
      }
      if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
        throw new Error('备份文件格式不正确，需要 JSON 包装对象');
      }
      await api.post('/backups/import', parsed);
      toast('备份文件已导入到备份列表', 'success');
      await loadBackups();
    } catch (err) {
      toast((err as Error).message || '导入备份失败', 'error');
    } finally {
      setBusy(null);
      if (fileInputRef.current) fileInputRef.current.value = '';
    }
  };

  const latest = backups[0];

  return (
    <>
      <Card
        title={
          <span className="title-with-icon">
            <HardDrive size={18} /> 配置备份与回滚
          </span>
        }
        subtitle="备份 clash-config.yaml、service.yaml 与本地配置源；切换/编辑配置源前会自动生成轻量快照，支持导出/导入 JSON 备份与一键恢复"
        actions={
          <div className="card-actions">
            <input
              ref={fileInputRef}
              type="file"
              accept=".json,application/json"
              className="hidden-file-input"
              onChange={(event) => void onImportFile(event.target.files?.[0] ?? null)}
            />
            <button
              type="button"
              className="btn btn-secondary btn-sm"
              disabled={busy !== null}
              onClick={() => fileInputRef.current?.click()}
            >
              {busy === 'import' ? <Spinner size={14} /> : <CloudUpload size={14} />}
              导入备份
            </button>
            <button
              type="button"
              className="btn btn-secondary btn-sm"
              disabled={busy !== null}
              onClick={() => void createBackup()}
            >
              {busy === 'create' ? <Spinner size={14} /> : <HardDrive size={14} />}
              立即备份
            </button>
            <button
              type="button"
              className="btn btn-primary btn-sm"
              disabled={busy !== null || !latest}
              title={latest ? `恢复最近备份：${backupKindLabel(latest)}` : '暂无可用备份'}
              onClick={() => latest && openRestore(latest)}
            >
              <RotateCcw size={14} /> 恢复最近备份
            </button>
            <button
              type="button"
              className="btn btn-ghost btn-sm"
              disabled={busy !== null}
              onClick={() => void loadBackups(true)}
            >
              {loading ? <Spinner size={14} /> : <RefreshCw size={14} />}
              刷新
            </button>
          </div>
        }
      >
        {loading && backups.length === 0 ? (
          <div className="center-loading">
            <Spinner size={20} /> 正在读取备份列表…
          </div>
        ) : error ? (
          <div className="form-error">
            <AlertTriangle size={14} /> {error}
          </div>
        ) : backups.length === 0 ? (
          <EmptyState
            icon={<HardDrive size={24} />}
            title="暂无配置备份"
            description="点击「立即备份」保存当前本地配置与 service.yaml，或导入已有的 JSON 备份文件。"
          />
        ) : (
          <div className="override-entry-list">
            {backups.map((backup) => (
              <div className="override-entry backup-entry" key={backup.id}>
                <div className="override-entry-main">
                  <div className="backup-entry-title">
                    <strong>{backupKindLabel(backup)}</strong>
                    <Badge tone={backup.kind === 'service-config' ? 'accent' : 'info'}>
                      {REASON_LABELS[backup.reason ?? ''] ?? backup.reason ?? '备份'}
                    </Badge>
                  </div>
                  <div className="backup-entry-meta">
                    <span>
                      {hasRealTime(backup.createdAt)
                        ? `${formatDateTime(backup.createdAt)}（${formatRelative(backup.createdAt)}）`
                        : backup.createdAt}
                    </span>
                    <span className="mono">{backup.filename}</span>
                    <span>{formatBytes(backup.size)}</span>
                    <span className="mono" title={backup.sha256}>
                      SHA {backup.sha256.slice(0, 10)}…
                    </span>
                  </div>
                </div>
                <div className="override-entry-actions">
                  <button
                    type="button"
                    className="btn btn-ghost btn-xs"
                    disabled={busy !== null}
                    onClick={() => void downloadBackup(backup)}
                  >
                    {busy === `download:${backup.id}` ? <Spinner size={13} /> : <Download size={13} />}
                    下载
                  </button>
                  <button
                    type="button"
                    className="btn btn-secondary btn-xs"
                    disabled={busy !== null}
                    onClick={() => openRestore(backup)}
                  >
                    <RotateCcw size={13} /> 恢复
                  </button>
                  <button
                    type="button"
                    className="btn btn-danger-ghost btn-xs"
                    disabled={busy !== null}
                    onClick={() => setDeleteTarget(backup)}
                  >
                    <Trash2 size={13} /> 删除
                  </button>
                </div>
              </div>
            ))}
          </div>
        )}
      </Card>

      <Modal
        open={restoreTarget !== null}
        title="恢复配置备份"
        onClose={() => {
          if (busy !== 'restore') setRestoreTarget(null);
        }}
        footer={
          <>
            <button
              type="button"
              className="btn btn-ghost"
              disabled={busy === 'restore'}
              onClick={() => setRestoreTarget(null)}
            >
              取消
            </button>
            <button
              type="button"
              className="btn btn-primary"
              disabled={busy === 'restore'}
              onClick={() => void restoreBackup()}
            >
              {busy === 'restore' ? <Spinner size={14} /> : <RotateCcw size={14} />}
              确认恢复
            </button>
          </>
        }
      >
        {restoreTarget && (
          <div className="settings-form">
            <p className="modal-text">
              确定恢复备份 <strong>{backupKindLabel(restoreTarget)}</strong>（{restoreTarget.filename}，创建于{' '}
              {formatDateTime(restoreTarget.createdAt)}）吗？
            </p>
            <div className="hint-line">
              <AlertTriangle size={14} />
              <span>
                恢复前会自动备份当前目标配置；本地 Clash 配置备份会校验 YAML 并在属于当前生效本地源时重新应用，service.yaml
                备份会校验后重新应用当前配置源。应用失败会保留原配置并显示错误原因。
              </span>
            </div>
            {restoreError && (
              <div className={classNames('form-error', 'backup-restore-error')}>
                <AlertTriangle size={14} /> {restoreError}
              </div>
            )}
          </div>
        )}
      </Modal>

      <Modal
        open={deleteTarget !== null}
        title="删除配置备份"
        onClose={() => setDeleteTarget(null)}
        footer={
          <>
            <button type="button" className="btn btn-ghost" onClick={() => setDeleteTarget(null)}>
              取消
            </button>
            <button type="button" className="btn btn-danger" onClick={() => void deleteBackup()}>
              确认删除
            </button>
          </>
        }
      >
        <p className="modal-text">
          确定删除这份备份（{deleteTarget ? backupKindLabel(deleteTarget) : ''}）吗？删除后无法恢复。
        </p>
      </Modal>

      <Modal
        open={reauthPrompt !== null}
        title="恢复的服务配置包含新的 API 密钥，需要重新认证"
        onClose={() => {
          if (!reauthBusy) setReauthPrompt(null);
        }}
        footer={
          <>
            <button
              type="button"
              className="btn btn-ghost"
              disabled={reauthBusy}
              onClick={() => setReauthPrompt(null)}
            >
              稍后手动重启
            </button>
            <button
              type="button"
              className="btn btn-primary"
              disabled={reauthBusy}
              onClick={() => void handleReauth()}
            >
              {reauthBusy ? <Spinner size={14} /> : <RotateCcw size={14} />}
              立即重启并重新认证
            </button>
          </>
        }
      >
        <div className="modal-text">
          <p>
            备份已恢复并写入 service.yaml，其中包含新的 API 密钥。由于控制面启动时未启用认证，新密钥需要重启内核后才会生效并强制重新认证。
          </p>
          <p className="muted">可以点击「立即重启并重新认证」自动重启并进入登录页，或稍后手动重启内核并使用备份中的新密钥登录。</p>
        </div>
      </Modal>
    </>
  );
}
