import { Component, lazy, Suspense } from 'react'
import type { ErrorInfo, ReactNode } from 'react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Textarea } from '@/components/ui/textarea'
import { MarkdownPreview } from './MarkdownPreview'
import './markdown-editor.css'

export interface MarkdownEditorProps { value:string; disabled:boolean; onChange:(value:string)=>void }
const MarkdownEditor = lazy(() => import('./MarkdownEditor'))

function PlainEditor({ value, disabled, onChange }: MarkdownEditorProps) {
  return <div className="markdown-plain-editor"><Textarea id="app-description" aria-label="Markdown 正文" className="markdown-input" value={value} disabled={disabled} onChange={event => onChange(event.target.value)} maxLength={200000} placeholder="使用 Markdown 介绍软件的用途、功能与适用人群。" /><MarkdownPreview value={value} /></div>
}

class EditorBoundary extends Component<{ children:ReactNode; fallback:ReactNode }, { failed:boolean }> {
  state = { failed:false }
  static getDerivedStateFromError() { return { failed:true } }
  componentDidCatch(error:Error, info:ErrorInfo) { console.error('Markdown editor failed', error, info.componentStack) }
  render() {
    return this.state.failed ? <><Alert variant="destructive"><AlertDescription>编辑器加载失败，可继续编辑 Markdown 源码。</AlertDescription></Alert>{this.props.fallback}</> : this.props.children
  }
}

export function MarkdownField(props:MarkdownEditorProps) {
  const fallback = <PlainEditor {...props} />
  return <EditorBoundary fallback={fallback}><Suspense fallback={<p className="markdown-loading" role="status">正在加载编辑器…</p>}><MarkdownEditor {...props} /></Suspense></EditorBoundary>
}
