import type { ReactNode } from 'react';
import {
  Activity,
  CloudDownload,
  Database,
  Globe2,
  History,
  LayoutDashboard,
  ListTree,
  Lock,
  Moon,
  RefreshCw,
  ScrollText,
  Settings2,
  ShieldCheck,
  SlidersHorizontal,
  Sun,
  Waypoints,
  Waves,
} from 'lucide-react';
import { useApp } from '../context/AppContext';
import { classNames } from '../lib/format';

export type RouteKey =
  | 'overview'
  | 'proxies'
  | 'connections'
  | 'rules'
  | 'providers'
  | 'sources'
  | 'logs'
  | 'audit'
  | 'dns'
  | 'diagnostics'
  | 'advanced'
  | 'settings';

interface NavItem {
  key: RouteKey;
  label: string;
  icon: typeof LayoutDashboard;
}

const NAV_ITEMS: NavItem[] = [
  { key: 'overview', label: '概览', icon: LayoutDashboard },
  { key: 'proxies', label: '代理', icon: Waypoints },
  { key: 'connections', label: '连接', icon: Activity },
  { key: 'rules', label: '规则', icon: ListTree },
  { key: 'providers', label: '订阅', icon: CloudDownload },
  { key: 'sources', label: '配置源', icon: Database },
  { key: 'logs', label: '日志', icon: ScrollText },
  { key: 'audit', label: '审计日志', icon: History },
  { key: 'dns', label: 'DNS', icon: Globe2 },
  { key: 'diagnostics', label: '配置体检', icon: ShieldCheck },
  { key: 'advanced', label: '高级配置', icon: SlidersHorizontal },
  { key: 'settings', label: '配置', icon: Settings2 },
];

const PAGE_META: Record<RouteKey, { title: string; subtitle: string }> = {
  overview: { title: '概览', subtitle: '实时流量、运行状态与快捷控制' },
  proxies: { title: '代理', subtitle: '切换节点、测试延迟并查看代理组状态' },
  connections: { title: '连接', subtitle: '实时查看并管理当前所有活动连接' },
  rules: { title: '规则', subtitle: '查看分流规则命中情况并动态启用或禁用' },
  providers: { title: '订阅', subtitle: '管理代理提供者与规则集提供者' },
  sources: { title: '配置源', subtitle: '管理本地/远程 Clash 配置源与本地服务配置' },
  logs: { title: '日志', subtitle: '实时查看内核日志输出' },
  audit: { title: '审计日志', subtitle: '查看配置源、服务设置、维护操作等写操作审计记录' },
  dns: { title: 'DNS', subtitle: '查询 DNS 记录、DNS 配置覆盖、Fake-IP 与缓存清理' },
  diagnostics: { title: '配置体检', subtitle: '聚合检查配置源、Provider、规则引用、端口监听、TUN 与 Geo 文件' },
  advanced: { title: '高级配置', subtitle: '高级内核参数、嗅探、Hosts、监听、端口转发与实验功能' },
  settings: { title: '配置', subtitle: '修改运行参数、TUN 与配置文件' },
};

export function Layout({ route, children }: { route: RouteKey; children: ReactNode }) {
  const { version, theme, toggleTheme, unauthorized } = useApp();
  const meta = PAGE_META[route];

  return (
    <div className="app-shell">
      <aside className="sidebar">
        <div className="brand">
          <span className="brand-mark">
            <Waves size={20} />
          </span>
          <div className="brand-text">
            <strong>mihomo</strong>
            <span>Meta Kernel</span>
          </div>
        </div>

        <nav className="nav">
          {NAV_ITEMS.map((item) => {
            const Icon = item.icon;
            return (
              <a key={item.key} href={`#/${item.key}`} className={classNames('nav-item', route === item.key && 'active')}>
                <Icon size={18} />
                <span>{item.label}</span>
              </a>
            );
          })}
        </nav>

        <div className="sidebar-foot">
          <div className="api-state">
            <span className={classNames('dot', unauthorized ? 'dot-red' : 'dot-green')} />
            <span>{unauthorized ? '未认证' : 'API 已连接'}</span>
          </div>
          <div className="version-line">
            <span>v{version?.version ?? '—'}</span>
            <button
              type="button"
              className="link-btn"
              onClick={() => {
                localStorage.removeItem('mihomo.secret');
                window.location.reload();
              }}
              title="清除密钥并重新连接"
            >
              <Lock size={12} />
              切换密钥
            </button>
          </div>
        </div>
      </aside>

      <div className="main">
        <header className="topbar">
          <div className="topbar-title">
            <div className="mobile-brand">
              <span className="brand-mark brand-mark-sm">
                <Waves size={16} />
              </span>
            </div>
            <div>
              <h1>{meta.title}</h1>
              <p>{meta.subtitle}</p>
            </div>
          </div>
          <div className="topbar-actions">
            <button type="button" className="icon-btn" onClick={() => window.location.reload()} title="刷新页面">
              <RefreshCw size={17} />
            </button>
            <button type="button" className="icon-btn" onClick={toggleTheme} title={theme === 'dark' ? '切换浅色主题' : '切换深色主题'}>
              {theme === 'dark' ? <Sun size={17} /> : <Moon size={17} />}
            </button>
          </div>
        </header>

        <main className="content">{children}</main>
      </div>
    </div>
  );
}
