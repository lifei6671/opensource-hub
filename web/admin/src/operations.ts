import { useEffect, useState } from 'react'
import { api } from './api'
import type { Page } from './types'

export function usePaged<T>(path: string, epoch = 0) {
  const [items, setItems] = useState<T[]>([]), [page, setPage] = useState<Page>({ page: 1, page_size: 24, total: 0 }), [error, setError] = useState('')
  useEffect(() => { const c = new AbortController(); api<T[]>(`${path}${path.includes('?') ? '&' : '?'}page=${page.page}`, { signal: c.signal }).then(r => { setItems(r.data); setPage(p => ({ ...p, total: r.pagination?.total ?? 0 })); setError('') }).catch(e => { if (e.name !== 'AbortError') setError(e.message) }); return () => c.abort() }, [path, page.page, epoch])
  return { items, page, setPage, error }
}
export const timeLabel = (v: string | null | undefined) => v ? new Date(v).toLocaleString('zh-CN') : '未知'
export const healthLabel: Record<string, string> = { healthy: '正常', degraded: '连续失败', unavailable: '不可用', unknown: '未检测', available: '已连接', unconfigured: '未配置' }
