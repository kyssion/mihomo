import { useEffect, useState } from 'react';
import { AppProvider, useApp } from './context/AppContext';
import { Layout, type RouteKey } from './components/Layout';
import { AuthScreen } from './components/AuthScreen';
import { ToastHost } from './components/ToastHost';
import { OverviewPage } from './pages/Overview';
import { ProxiesPage } from './pages/Proxies';
import { ConnectionsPage } from './pages/Connections';
import { RulesPage } from './pages/Rules';
import { ProvidersPage } from './pages/Providers';
import { SourcesPage } from './pages/Sources';
import { LogsPage } from './pages/Logs';
import { AuditPage } from './pages/Audit';
import { DNSPage } from './pages/DNS';
import { DiagnosticsPage } from './pages/Diagnostics';
import { AdvancedPage } from './pages/Advanced';
import { SettingsPage } from './pages/Settings';

const ROUTES: RouteKey[] = [
  'overview',
  'proxies',
  'connections',
  'rules',
  'providers',
  'sources',
  'logs',
  'audit',
  'dns',
  'diagnostics',
  'advanced',
  'settings',
];

function readRoute(): RouteKey {
  const hash = window.location.hash.replace(/^#\/?/, '').split('?')[0];
  return ROUTES.includes(hash as RouteKey) ? (hash as RouteKey) : 'overview';
}

function Page({ route }: { route: RouteKey }) {
  switch (route) {
    case 'proxies':
      return <ProxiesPage />;
    case 'connections':
      return <ConnectionsPage />;
    case 'rules':
      return <RulesPage />;
    case 'providers':
      return <ProvidersPage />;
    case 'sources':
      return <SourcesPage />;
    case 'logs':
      return <LogsPage />;
    case 'audit':
      return <AuditPage />;
    case 'dns':
      return <DNSPage />;
    case 'diagnostics':
      return <DiagnosticsPage />;
    case 'advanced':
      return <AdvancedPage />;
    case 'settings':
      return <SettingsPage />;
    default:
      return <OverviewPage />;
  }
}

function AppShell() {
  const [route, setRoute] = useState<RouteKey>(readRoute);
  const { unauthorized, config, configLoading } = useApp();

  useEffect(() => {
    const onHashChange = () => setRoute(readRoute());
    window.addEventListener('hashchange', onHashChange);
    if (!window.location.hash) {
      window.history.replaceState(null, '', '#/overview');
    }
    return () => window.removeEventListener('hashchange', onHashChange);
  }, []);

  if (unauthorized) {
    return (
      <>
        <AuthScreen />
        <ToastHost />
      </>
    );
  }

  if (configLoading && !config) {
    return (
      <div className="boot-screen">
        <span className="brand-mark brand-mark-lg">≈</span>
        <span>正在连接 mihomo 内核…</span>
      </div>
    );
  }

  return (
    <>
      <Layout route={route}>
        <Page route={route} />
      </Layout>
      <ToastHost />
    </>
  );
}

export default function App() {
  return (
    <AppProvider>
      <AppShell />
    </AppProvider>
  );
}
