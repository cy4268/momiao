import { useState } from 'react';
import { ApiClient, errorText } from '../api';
import { Alert, Loading, useResource } from '../ui';
import { opsTime } from './OpsFacts';

type Slice = { key: string; domain: string; period: string; checked_at: string; expires_at: string; entries: number };
type Overview = { generated_at: string; slice_count: number; slices: Slice[] };
const labels: Record<string, string> = { GAMES: '游戏', RP: 'RP 调用', ASSETS: '资产', DAY: '日榜', WEEK: '周榜', ALL_TIME: '总榜', CURRENT: '当前' };
const endpoint = '/api/v1/ops/rankings';

export function OpsRankings({client}: {client: ApiClient}) {
  const {data, error, loading, reload} = useResource(() => client.request<Overview>(endpoint), [client]);
  const [busy, setBusy] = useState(false);
  const [flushError, setFlushError] = useState('');
  const [flushed, setFlushed] = useState(false);
  async function flush() {
    setBusy(true); setFlushError(''); setFlushed(false);
    try {
      await client.request<{flushed: true}>(endpoint + '/flush', 'POST');
      setFlushed(true); reload();
    } catch (e) { setFlushError(errorText(e)); }
    finally { setBusy(false); }
  }
  return <>
    <header className="page-heading"><div><h1>排行榜管理</h1><p>清空缓存后，榜单在下次访问时重算。</p></div>
      <div className="ops-actions"><button onClick={reload} disabled={busy || loading}>刷新状态</button><button onClick={flush} disabled={busy || loading}>清空缓存立即重算</button></div></header>
    {flushError && <Alert>{flushError}</Alert>}{flushed && <p role="status">缓存已清空。</p>}
    {loading ? <Loading/> : error ? <Alert>{error}</Alert> : data && <section className="panel">
      <h2>缓存切片</h2><p className="hint">共 {data.slice_count} 个 · 更新于 {opsTime(data.generated_at)}</p>
      {data.slices.length === 0 ? <p>暂无缓存切片。</p> : <div className="table-wrap" role="region" aria-label="缓存切片" tabIndex={0}><table>
        <thead><tr><th scope="col">切片</th><th scope="col">检查时间</th><th scope="col">到期时间</th><th scope="col">条目</th></tr></thead>
        <tbody>{data.slices.map(slice => <tr key={slice.key}>
          <td>{labels[slice.domain]} · {labels[slice.period]}<small>{slice.key}</small></td><td>{opsTime(slice.checked_at)}</td><td>{opsTime(slice.expires_at)}</td><td>{slice.entries}</td>
        </tr>)}</tbody></table></div>}</section>}</>;
}
