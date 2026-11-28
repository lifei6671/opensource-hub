import { useEffect, useState } from 'react'
import { api } from './api'
import type { AppRecord, MediaItem } from './types'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Alert, AlertDescription } from '@/components/ui/alert'

export function ErrorNotice({ error }: { error: string }) { return error ? <Alert variant="destructive"><AlertDescription>{error}</AlertDescription></Alert> : null }
export function Pager({ page, total, size = 24, onPage, disabled = false }: { page: number; total: number; size?: number; onPage: (n: number) => void; disabled?: boolean }) {
  return <div className="pagination"><span>共 {total} 项，第 {page} 页</span><Button variant="outline" disabled={disabled || page <= 1} onClick={() => onPage(page - 1)}>上一页</Button><Button variant="outline" disabled={disabled || page * size >= total} onClick={() => onPage(page + 1)}>下一页</Button></div>
}
export function AppSearch({ onPick, disabled = false }: { onPick: (a: AppRecord) => void; disabled?: boolean }) {
  const [query, setQuery] = useState(''), [page, setPage] = useState(1), [result, setResult] = useState<AppRecord[]>([]), [total, setTotal] = useState(0), [error, setError] = useState('')
  useEffect(() => { const c = new AbortController(); const timer = setTimeout(() => { api<AppRecord[]>(`/apps?q=${encodeURIComponent(query)}&page=${page}&page_size=10`, { signal: c.signal }).then(r => { setResult(r.data); setTotal(r.pagination?.total ?? 0); setError('') }).catch(e => { if (e.name !== 'AbortError') setError(e.message) }) }, 200); return () => { clearTimeout(timer); c.abort() } }, [query, page])
  return <div className="app-picker"><Input aria-label="查找软件" placeholder="查找软件名称或别名" value={query} disabled={disabled} onChange={e => { setQuery(e.target.value); setPage(1) }} /><ErrorNotice error={error} /><div className="pick-results">{result.map(a => <Button key={a.id} variant="ghost" disabled={disabled} onClick={() => onPick(a)}>{a.name_zh || a.name}<span className="muted">{a.slug}</span></Button>)}</div><Pager page={page} total={total} size={10} onPage={setPage} disabled={disabled} /></div>
}
export function MediaPicker({ value, onChange, disabled = false }: { value: number | null; onChange: (m: MediaItem | null) => void; disabled?: boolean }) {
  const [page, setPage] = useState(1), [items, setItems] = useState<MediaItem[]>([]), [total, setTotal] = useState(0), [selected, setSelected] = useState<MediaItem | null>(null), [error, setError] = useState('')
  useEffect(() => { const c = new AbortController(); api<MediaItem[]>(`/media?page=${page}&page_size=12`, { signal: c.signal }).then(r => { setItems(r.data); setTotal(r.pagination?.total ?? 0) }).catch(e => { if (e.name !== 'AbortError') setError(e.message) }); return () => c.abort() }, [page])
  useEffect(() => { const c = new AbortController(); if (value) api<MediaItem>(`/media/${value}`, { signal: c.signal }).then(r => setSelected(r.data)).catch(e => { if (e.name !== 'AbortError') { setSelected(null); setError(e.message) } });  return () => c.abort() }, [value])
  return <div><ErrorNotice error={error} />{value && selected?.id === value ? <div className="media-record"><img src={selected.url} width={selected.width} height={selected.height} alt={`已选图片 ${selected.id}`} /><span>图片 {selected.id}</span><Button variant="outline" disabled={disabled} onClick={() => onChange(null)}>移除</Button></div> : null}<div className="media-picker">{items.map(m => <button key={m.id} type="button" aria-label={`选择图片 ${m.id}`} aria-pressed={value === m.id} disabled={disabled} onClick={() => onChange(m)}><img src={m.url} width={m.width} height={m.height} alt="" loading="lazy" /><span>图片 {m.id}</span></button>)}</div><Pager page={page} total={total} size={12} onPage={setPage} disabled={disabled} /></div>
}
