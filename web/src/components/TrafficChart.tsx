import { useId, useMemo } from 'react';
import { formatBytes, formatRate } from '../lib/format';

export interface TrafficPoint {
  down: number;
  up: number;
}

export function TrafficChart({ points }: { points: TrafficPoint[] }) {
  const uid = useId().replace(/:/g, '');
  const width = 720;
  const height = 190;
  const padding = { top: 14, right: 8, bottom: 8, left: 8 };

  const { downPath, upPath, downArea, maxValue } = useMemo(() => {
    const series = points.length > 0 ? points : [{ down: 0, up: 0 }];
    const max = Math.max(1024, ...series.map((p) => Math.max(p.down, p.up))) * 1.12;
    const innerW = width - padding.left - padding.right;
    const innerH = height - padding.top - padding.bottom;
    const x = (index: number) => {
      if (series.length === 1) return padding.left + innerW;
      return padding.left + (index / (series.length - 1)) * innerW;
    };
    const y = (value: number) => padding.top + innerH - (value / max) * innerH;

    const toLine = (key: 'down' | 'up') =>
      series
        .map((point, index) => `${index === 0 ? 'M' : 'L'} ${x(index).toFixed(1)} ${y(point[key]).toFixed(1)}`)
        .join(' ');

    const downLine = toLine('down');
    const upLine = toLine('up');
    const baseline = padding.top + innerH;
    const area = `${downLine} L ${x(series.length - 1).toFixed(1)} ${baseline} L ${x(0).toFixed(1)} ${baseline} Z`;

    return { downPath: downLine, upPath: upLine, downArea: area, maxValue: max };
  }, [points]);

  const latestDown = points.length ? points[points.length - 1].down : 0;
  const latestUp = points.length ? points[points.length - 1].up : 0;

  return (
    <div className="traffic-chart">
      <div className="chart-legend">
        <div className="chart-legend-item">
          <span className="legend-dot legend-down" />
          <span className="legend-label">下载</span>
          <strong>{formatRate(latestDown)}</strong>
        </div>
        <div className="chart-legend-item">
          <span className="legend-dot legend-up" />
          <span className="legend-label">上传</span>
          <strong>{formatRate(latestUp)}</strong>
        </div>
        <div className="chart-max">峰值参考 {formatBytes(maxValue, 1)}/s</div>
      </div>
      <svg viewBox={`0 0 ${width} ${height}`} className="chart-svg" preserveAspectRatio="none" role="img" aria-label="流量曲线">
        <defs>
          <linearGradient id={`down-${uid}`} x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stopColor="var(--cyan)" stopOpacity="0.38" />
            <stop offset="100%" stopColor="var(--cyan)" stopOpacity="0" />
          </linearGradient>
          <linearGradient id={`up-${uid}`} x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stopColor="var(--accent)" stopOpacity="0.32" />
            <stop offset="100%" stopColor="var(--accent)" stopOpacity="0" />
          </linearGradient>
        </defs>
        {[0.25, 0.5, 0.75].map((ratio) => (
          <line
            key={ratio}
            x1={padding.left}
            x2={width - padding.right}
            y1={padding.top + (height - padding.top - padding.bottom) * ratio}
            y2={padding.top + (height - padding.top - padding.bottom) * ratio}
            className="chart-grid"
          />
        ))}
        <path d={downArea} fill={`url(#down-${uid})`} />
        <path d={downPath} fill="none" stroke="var(--cyan)" strokeWidth="2.2" strokeLinejoin="round" strokeLinecap="round" />
        <path d={upPath} fill="none" stroke="var(--accent)" strokeWidth="2" strokeLinejoin="round" strokeLinecap="round" />
      </svg>
    </div>
  );
}
