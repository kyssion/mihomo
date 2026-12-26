import { CheckCircle2, Info, TriangleAlert, X } from 'lucide-react';
import { useApp } from '../context/AppContext';
import { classNames } from '../lib/format';

export function ToastHost() {
  const { toasts, dismissToast } = useApp();
  if (!toasts.length) return null;
  return (
    <div className="toast-host">
      {toasts.map((item) => (
        <div key={item.id} className={classNames('toast', `toast-${item.tone}`)}>
          <span className="toast-icon">
            {item.tone === 'success' ? (
              <CheckCircle2 size={17} />
            ) : item.tone === 'error' ? (
              <TriangleAlert size={17} />
            ) : (
              <Info size={17} />
            )}
          </span>
          <span className="toast-text">{item.message}</span>
          <button type="button" className="toast-close" onClick={() => dismissToast(item.id)} aria-label="关闭">
            <X size={14} />
          </button>
        </div>
      ))}
    </div>
  );
}
