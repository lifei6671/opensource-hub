import { useEffect, useState } from 'react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { api, mutation } from './api'

export function MarkdownPreview({ value }: { value:string }) {
  const [result, setResult] = useState<{ source:string; html:string; error:string } | null>(null)
  const [retry, setRetry] = useState(0)
  useEffect(() => {
    if (!value.trim()) return
    const controller = new AbortController()
    const timer = window.setTimeout(() => {
      api<{ description_html:string }>('/preview', { ...mutation('POST', { description_md:value }), signal:controller.signal })
        .then(response => { if (!controller.signal.aborted) setResult({ source:value, html:response.data.description_html, error:'' }) })
        .catch(error => { if (!controller.signal.aborted) setResult({ source:value, html:'', error:(error as Error).message }) })
    }, 250)
    return () => { window.clearTimeout(timer); controller.abort() }
  }, [value, retry])
  const empty = !value.trim()
  const current = result?.source === value ? result : null
  return <div className="markdown-live-preview" aria-label="正文预览" aria-busy={!empty && !current}>
    {empty ? <p className="muted">输入正文后自动预览</p> : current?.error ? <Alert variant="destructive"><AlertDescription>{current.error}</AlertDescription><Button type="button" variant="outline" size="sm" onClick={() => setRetry(n => n + 1)}>重试预览</Button></Alert> : <>
      {!current ? <span className="markdown-preview-pending" role="status">正在更新预览…</span> : null}
      <article className="prose-preview" dangerouslySetInnerHTML={{ __html:result?.html ?? '' }} />
    </>}
  </div>
}
