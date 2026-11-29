import { useEffect, useState } from 'react'
import { useAdminQuery, useURLPage } from './routing'
import { api } from './api'
import type { AppRecord } from './types'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Alert, AlertDescription } from '@/components/ui/alert'

export function ErrorNotice({ error }: { error: string }) { return error ? <Alert variant="destructive"><AlertDescription>{error}</AlertDescription></Alert> : null }
export function Pager({ page, total, size = 24, onPage, disabled = false }: { page: number; total: number; size?: number; onPage: (n: number) => void; disabled?: boolean }) {
  return <div className="pagination"><span>共 {total} 项，第 {page} 页</span><Button type="button" variant="outline" disabled={disabled || page <= 1} onClick={() => onPage(page - 1)}>上一页</Button><Button type="button" variant="outline" disabled={disabled || page * size >= total} onClick={() => onPage(page + 1)}>下一页</Button></div>
}
export function AppSearch({ onPick, disabled = false }: { onPick: (a: AppRecord) => void; disabled?: boolean }) {
  const { params, update } = useAdminQuery()
  const query = params.get('app_q') ?? ''
  const [page, setPage] = useURLPage('app_page')
  const [result, setResult] = useState<AppRecord[]>([]), [total, setTotal] = useState(0), [error, setError] = useState('')
  useEffect(() => { const c = new AbortController(); const timer = setTimeout(() => { api<AppRecord[]>(`/apps?q=${encodeURIComponent(query)}&page=${page}&page_size=10`, { signal: c.signal }).then(r => { setResult(r.data); setTotal(r.pagination?.total ?? 0); setError('') }).catch(e => { if (e.name !== 'AbortError') setError(e.message) }) }, 200); return () => { clearTimeout(timer); c.abort() } }, [query, page])
  return <div className="app-picker"><Input aria-label="查找软件" placeholder="查找软件名称或别名" value={query} disabled={disabled} onChange={e => { update({ app_q: e.target.value, app_page: null }, true) }} /><ErrorNotice error={error} /><div className="pick-results">{result.map(a => <Button key={a.id} variant="ghost" disabled={disabled} onClick={() => onPick(a)}>{a.name_zh || a.name}<span className="muted">{a.slug}</span></Button>)}</div><Pager page={page} total={total} size={10} onPage={setPage} disabled={disabled} /></div>
}
