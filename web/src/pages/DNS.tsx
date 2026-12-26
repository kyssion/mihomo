import { useState, type FormEvent } from 'react';
import { Database, Eraser, Globe2, Search } from 'lucide-react';
import { api } from '../lib/api';
import { DNS_STATUS_NAMES, RR_TYPE_NAMES, classNames } from '../lib/format';
import { useApp } from '../context/AppContext';
import { Badge, Card, EmptyState, Spinner } from '../components/ui';
import type { DNSRecord, DNSResponse } from '../types';

const QUERY_TYPES = ['A', 'AAAA', 'CNAME', 'MX', 'TXT', 'NS', 'SOA', 'PTR', 'SRV', 'HTTPS', 'SVCB', 'CAA', 'ANY'];

function recordTypeName(type: number): string {
  return RR_TYPE_NAMES[type] ?? String(type);
}

function RecordTable({ title, records }: { title: string; records?: DNSRecord[] }) {
  if (!records?.length) return null;
  return (
    <div className="dns-section">
      <h4>{title}</h4>
      <div className="table-scroll">
        <table className="data-table dns-table">
          <thead>
            <tr>
              <th>名称</th>
              <th>类型</th>
              <th>TTL</th>
              <th>数据</th>
            </tr>
          </thead>
          <tbody>
            {records.map((record, index) => (
              <tr key={`${record.name}-${index}`}>
                <td className="mono">{record.name}</td>
                <td>
                  <Badge tone="accent">{recordTypeName(record.type)}</Badge>
                </td>
                <td className="mono">{record.TTL}s</td>
                <td className="mono cell-wrap">{record.data}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}

export function DNSPage() {
  const { toast } = useApp();
  const [name, setName] = useState('www.google.com');
  const [type, setType] = useState('A');
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const [result, setResult] = useState<DNSResponse | null>(null);
  const [busy, setBusy] = useState<string | null>(null);

  const query = async (event?: FormEvent) => {
    event?.preventDefault();
    const target = name.trim();
    if (!target) {
      setError('请输入要查询的域名');
      return;
    }
    setLoading(true);
    setError('');
    try {
      const data = await api.get<DNSResponse>(`/dns/query?name=${encodeURIComponent(target)}&type=${encodeURIComponent(type)}`);
      setResult(data);
    } catch (err) {
      setResult(null);
      setError((err as Error).message || '查询失败');
    } finally {
      setLoading(false);
    }
  };

  const flush = async (label: string, path: string, key: string) => {
    setBusy(key);
    try {
      await api.post(path);
      toast(label + '成功', 'success');
    } catch (err) {
      toast((err as Error).message || label + '失败', 'error');
    } finally {
      setBusy(null);
    }
  };

  const statusName = result ? DNS_STATUS_NAMES[result.Status] ?? String(result.Status) : '';
  const statusOk = result ? result.Status === 0 : false;
  const hasAnswers = !!(result?.Answer?.length || result?.Authority?.length || result?.Additional?.length);

  return (
    <div className="page-stack">
      <Card
        title="DNS 查询"
        subtitle="使用当前配置的 DNS 解析器查询域名记录"
        actions={
          <div className="dns-actions">
            <button
              type="button"
              className="btn btn-secondary btn-sm"
              disabled={busy !== null}
              onClick={() => void flush('清空 DNS 缓存', '/cache/dns/flush', 'dns')}
            >
              {busy === 'dns' ? <Spinner size={14} /> : <Eraser size={14} />}
              清空 DNS 缓存
            </button>
            <button
              type="button"
              className="btn btn-secondary btn-sm"
              disabled={busy !== null}
              onClick={() => void flush('清空 Fake-IP 缓存', '/cache/fakeip/flush', 'fakeip')}
            >
              {busy === 'fakeip' ? <Spinner size={14} /> : <Database size={14} />}
              清空 Fake-IP
            </button>
          </div>
        }
      >
        <form className="dns-form" onSubmit={query}>
          <div className="search-box dns-input">
            <Globe2 size={16} />
            <input value={name} onChange={(event) => setName(event.target.value)} placeholder="输入域名，例如 example.com" />
          </div>
          <select className="select" value={type} onChange={(event) => setType(event.target.value)}>
            {QUERY_TYPES.map((item) => (
              <option key={item} value={item}>
                {item}
              </option>
            ))}
          </select>
          <button type="submit" className="btn btn-primary" disabled={loading}>
            {loading ? <Spinner /> : <Search size={15} />}
            查询
          </button>
        </form>
      </Card>

      {error && (
        <Card>
          <EmptyState icon={<Globe2 size={24} />} title="DNS 查询失败" description={error} />
        </Card>
      )}

      {result && (
        <Card title="查询结果" subtitle={`${result.Question?.[0]?.Name ?? name} · ${recordTypeName(result.Question?.[0]?.Qtype ?? 1)}`}>
          <div className="dns-status">
            <Badge tone={statusOk ? 'success' : 'danger'}>
              {result.Status} {statusName}
            </Badge>
            <div className="dns-flags">
              {result.TC && <Badge tone="warning">TC 截断</Badge>}
              <Badge tone={result.RD ? 'info' : 'neutral'}>RD {result.RD ? '1' : '0'}</Badge>
              <Badge tone={result.RA ? 'info' : 'neutral'}>RA {result.RA ? '1' : '0'}</Badge>
              <Badge tone={result.AD ? 'success' : 'neutral'}>AD {result.AD ? '1' : '0'}</Badge>
              <Badge tone={result.CD ? 'info' : 'neutral'}>CD {result.CD ? '1' : '0'}</Badge>
            </div>
          </div>

          {result.Question && result.Question.length > 0 && (
            <div className="dns-question">
              {result.Question.map((question, index) => (
                <div key={index} className="dns-question-row">
                  <span className="mono">{question.Name}</span>
                  <Badge tone="accent">{recordTypeName(question.Qtype)}</Badge>
                  <span className="muted">Class {question.Qclass}</span>
                </div>
              ))}
            </div>
          )}

          {!hasAnswers && statusOk && (
            <div className="dns-no-answer muted">该查询没有返回任何记录（可能域名不存在或没有对应类型的记录）。</div>
          )}

          <RecordTable title={`Answer (${result.Answer?.length ?? 0})`} records={result.Answer} />
          <RecordTable title={`Authority (${result.Authority?.length ?? 0})`} records={result.Authority} />
          <RecordTable title={`Additional (${result.Additional?.length ?? 0})`} records={result.Additional} />
        </Card>
      )}

      {!result && !error && (
        <Card>
          <EmptyState
            icon={<Globe2 size={24} />}
            title="输入域名开始查询"
            description="查询会走 mihomo 内置 DNS 解析器，便于验证分流、Fake-IP 与上游配置是否符合预期。"
          />
        </Card>
      )}
    </div>
  );
}
