import { useEffect, useState } from 'react';
import { createRoot } from 'react-dom/client';
import App from './App';
import { bootstrapDesktop, isDesktopRuntime, openConfigDir, retryDesktopBootstrap } from './lib/desktop';
import './styles.css';

function Bootstrap() {
  const desktop = isDesktopRuntime();
  const [ready, setReady] = useState(!desktop);
  const [error, setError] = useState('');

  useEffect(() => {
    if (!desktop) {
      setReady(true);
      return;
    }
    let active = true;
    bootstrapDesktop()
      .then(() => {
        if (active) setReady(true);
      })
      .catch((err) => {
        if (active) setError((err as Error)?.message || String(err));
      });
    return () => {
      active = false;
    };
  }, [desktop]);

  if (error) {
    return (
      <div className="boot-screen">
        <span className="brand-mark brand-mark-lg">≈</span>
        <span>桌面内核启动失败：{error}</span>
        <div className="desktop-actions">
          <button
            type="button"
            className="btn btn-secondary btn-sm"
            onClick={() => void openConfigDir().catch(() => {})}
          >
            打开配置目录
          </button>
          <button
            type="button"
            className="btn btn-primary btn-sm"
            onClick={() => {
              setError('');
              retryDesktopBootstrap()
                .then(() => window.location.reload())
                .catch((err) => setError((err as Error)?.message || String(err)));
            }}
          >
            重试启动
          </button>
        </div>
      </div>
    );
  }

  if (!ready) {
    return (
      <div className="boot-screen">
        <span className="brand-mark brand-mark-lg">≈</span>
        <span>正在启动 mihomo 桌面内核…</span>
      </div>
    );
  }

  return <App />;
}

createRoot(document.getElementById('root')!).render(<Bootstrap />);
