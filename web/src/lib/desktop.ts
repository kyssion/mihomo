import { invoke } from '@tauri-apps/api/core';
import { configureRuntime } from './api';

export interface CoreInfo {
  apiBase: string;
  wsBase: string;
  secret: string;
  configDir: string;
  logPath: string;
  logDir: string;
  pid: number | null;
  running: boolean;
  error?: string | null;
}

export interface DesktopStatus extends CoreInfo {
  platform: string;
  appVersion: string;
}

export function isDesktopRuntime(): boolean {
  return typeof window !== 'undefined' && '__TAURI_INTERNALS__' in window;
}

function applyCoreInfo(info: CoreInfo) {
  configureRuntime({
    apiBase: info.apiBase,
    wsBase: info.wsBase,
    secret: info.secret,
    desktop: true,
  });
}

export async function bootstrapDesktop(): Promise<boolean> {
  if (!isDesktopRuntime()) return false;
  const info = await invoke<CoreInfo>('get_core_info');
  if (!info.running) {
    throw new Error(info.error || 'mihomo 内核未运行');
  }
  applyCoreInfo(info);
  (window as unknown as { __mihomoDesktopRestart?: () => Promise<void> }).__mihomoDesktopRestart = async () => {
    const next = await invoke<CoreInfo>('restart_core');
    if (!next.running) {
      throw new Error(next.error || 'mihomo 内核重启失败');
    }
    applyCoreInfo(next);
    window.location.reload();
  };
  return true;
}

export async function retryDesktopBootstrap(): Promise<void> {
  if (!isDesktopRuntime()) return;
  const next = await invoke<CoreInfo>('restart_core');
  if (!next.running) {
    throw new Error(next.error || 'mihomo 内核重启失败');
  }
  applyCoreInfo(next);
}

export async function getDesktopStatus(): Promise<DesktopStatus> {
  return invoke<DesktopStatus>('desktop_status');
}

export async function restartDesktopCore(): Promise<CoreInfo> {
  const next = await invoke<CoreInfo>('restart_core');
  if (!next.running) {
    throw new Error(next.error || 'mihomo 内核重启失败');
  }
  applyCoreInfo(next);
  return next;
}

export async function openConfigDir(): Promise<void> {
  await invoke('open_config_dir');
}

export async function openLogDir(): Promise<void> {
  await invoke('open_log_dir');
}
