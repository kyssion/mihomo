import { useState, type FormEvent } from 'react';
import { KeyRound, LoaderCircle, ShieldCheck, Waves } from 'lucide-react';
import { api, getSecret, setSecret, ApiError } from '../lib/api';

export function AuthScreen() {
  const [value, setValue] = useState(getSecret());
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(false);
  const [notice] = useState(() => {
    try {
      return sessionStorage.getItem('mihomo.authNotice') ?? '';
    } catch {
      return '';
    }
  });

  const onSubmit = async (event: FormEvent) => {
    event.preventDefault();
    setError('');
    setLoading(true);
    const previous = getSecret();
    setSecret(value);
    try {
      await api.get('/configs');
      try {
        sessionStorage.removeItem('mihomo.authNotice');
      } catch {
        // ignore storage errors
      }
      window.location.reload();
    } catch (err) {
      setSecret(previous);
      if (err instanceof ApiError && err.status === 401) {
        setError('密钥不正确，请检查 secret 配置后重试。');
      } else {
        setError((err as Error).message || '无法连接到内核 API。');
      }
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="auth-screen">
      <div className="auth-glow auth-glow-a" />
      <div className="auth-glow auth-glow-b" />
      <form className="auth-card" onSubmit={onSubmit}>
        <div className="auth-logo">
          <span className="brand-mark brand-mark-lg">
            <Waves size={26} />
          </span>
          <div>
            <h1>mihomo 控制台</h1>
            <p>Meta Kernel Web Dashboard</p>
          </div>
        </div>

        {notice && <div className="auth-notice">{notice}</div>}

        <div className="auth-tip">
          <ShieldCheck size={16} />
          <span>请输入内核配置中的 API 密钥（secret）。如果未设置 secret，直接连接即可。</span>
        </div>

        <label className="field">
          <span className="field-label">API Secret</span>
          <div className="input-with-icon">
            <KeyRound size={16} />
            <input
              type="password"
              value={value}
              onChange={(event) => setValue(event.target.value)}
              placeholder="留空表示服务端未设置 secret"
              autoFocus
              autoComplete="current-password"
            />
          </div>
        </label>

        {error && <div className="form-error">{error}</div>}

        <button type="submit" className="btn btn-primary btn-block" disabled={loading}>
          {loading ? <LoaderCircle size={16} className="spin" /> : <KeyRound size={16} />}
          {loading ? '正在连接…' : '连接内核'}
        </button>

        <div className="auth-foot">请求会发送到当前页面的 /configs 等 RESTful API</div>
      </form>
    </div>
  );
}
