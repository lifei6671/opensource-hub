import { useEffect, useState } from 'react'
import { useURLPage } from './routing'
import { api } from './api'
import type { MediaItem } from './types'
import { Button } from '@/components/ui/button'
import { ErrorNotice, Pager } from './OperationsShared'

export function MediaLibrary({ onPick, selected = [], disabled = false }: { onPick: (m: MediaItem) => void; selected?: number[]; disabled?: boolean }) {
  const [page, setPage] = useURLPage('media_page'), [retry, setRetry] = useState(0)
  const requestKey = `${page}:${retry}`
  const [result, setResult] = useState<{ key: string; items: MediaItem[]; total: number; error: string } | null>(null)
  useEffect(() => {
    const controller = new AbortController(); let active = true
    api<MediaItem[]>(`/media?page=${page}&page_size=12`, { signal: controller.signal }).then(r => {
      if (active) setResult({ key: requestKey, items: r.data, total: r.pagination?.total ?? 0, error: '' })
    }).catch(e => { if (active && e.name !== 'AbortError') setResult({ key: requestKey, items: [], total: 0, error: e.message }) })
    return () => { active = false; controller.abort() }
  }, [page, retry, requestKey])
  const current = result?.key === requestKey ? result : null
  const loading = current === null, error = current?.error ?? ''
  return <div className="media-library" aria-label="图片库" aria-busy={loading}>
    <ErrorNotice error={error} />{error ? <Button type="button" variant="outline" disabled={disabled || loading} onClick={() => setRetry(n => n + 1)}>重试图片列表</Button> : null}
    {loading ? <p role="status">正在加载图片…</p> : null}
    {current?.items.length === 0 ? <p className="muted">本页暂无图片</p> : null}
    <div className="media-picker">{current?.items.map(m => <button key={m.id} type="button" aria-label={`选择图片 ${m.id}`} aria-pressed={selected.includes(m.id)} disabled={disabled || loading} onClick={() => onPick(m)}><img src={m.url} width={m.width} height={m.height} alt="" loading="lazy" /><span>图片 {m.id}</span></button>)}</div>
    <Pager page={page} total={current?.total ?? 0} size={12} onPage={setPage} disabled={disabled || loading || !!error} />
  </div>
}

export function MediaPreview({ id, alt, disabled = false }: { id: number; alt?: string; disabled?: boolean }) {
  const [retry, setRetry] = useState(0), [failedKey, setFailedKey] = useState('')
  const requestKey = `${id}:${retry}`
  const [result, setResult] = useState<{ key: string; item: MediaItem | null; error: string } | null>(null)
  useEffect(() => {
    const controller = new AbortController(); let active = true
    api<MediaItem>(`/media/${id}`, { signal: controller.signal }).then(r => { if (active) setResult({ key: requestKey, item: r.data, error: '' }) }).catch(e => { if (active && e.name !== 'AbortError') setResult({ key: requestKey, item: null, error: e.message }) })
    return () => { active = false; controller.abort() }
  }, [id, retry, requestKey])
  const loaded = result?.key === requestKey, current = loaded && result?.item?.id === id ? result.item : null
  const error = loaded ? result?.error ?? '' : ''
  return <div className="media-preview" aria-label={`已选图片 ${id}`}>
    {current && failedKey !== requestKey ? <img key={requestKey} src={current.url} width={current.width} height={current.height} alt={alt || `图片 ${id}`} onError={() => setFailedKey(requestKey)} /> : <span>{!loaded ? `正在加载图片 ${id}…` : `图片 ${id} 暂不可用`}</span>}
    <ErrorNotice error={error} />
    {loaded && (error || failedKey === requestKey) ? <Button type="button" variant="outline" disabled={disabled} onClick={() => setRetry(n => n + 1)}>重试图片 {id}</Button> : null}
  </div>
}

export function MediaPicker({ value, onChange, disabled = false }: { value: number | null; onChange: (m: MediaItem | null) => void; disabled?: boolean }) {
  return <div>{value !== null ? <div className="media-record"><MediaPreview key={value} id={value} disabled={disabled} /><Button type="button" variant="outline" disabled={disabled} onClick={() => onChange(null)}>移除封面</Button></div> : null}<MediaLibrary onPick={onChange} selected={value === null ? [] : [value]} disabled={disabled} /></div>
}
