import { useCallback, useEffect, useState } from 'react'
import { FolderTree, ImageIcon, LogOut, Moon, NotebookText, PackageOpen, Plus, Search, Sun, Tags, Library, Replace, ChartNoAxesCombined, Activity, Download } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Badge } from '@/components/ui/badge'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Empty, EmptyHeader, EmptyTitle, EmptyDescription } from '@/components/ui/empty'
import { Field, FieldGroup, FieldLabel } from '@/components/ui/field'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { api, mutation, setCSRF } from './api'
import type { AppRecord, Article, Page, Session, Taxon } from './types'
import { Editor } from './Editor'
import { Metadata } from './Metadata'
import { Groups } from './Groups'
import { Statistics } from './Statistics'
import { Runtime } from './Runtime'
import { Sources } from './Sources'

export interface References { categories: Taxon[]; tags: Taxon[]; articles: Article[] }
type Section = 'software' | 'categories' | 'tags' | 'articles' | 'media' | 'collections' | 'alternatives' | 'statistics' | 'runtime' | 'sources'
const navigation: { id: Section; title: string; icon: typeof PackageOpen }[] = [
  { id:'software', title:'软件', icon:PackageOpen }, { id:'categories', title:'分类', icon:FolderTree },
  { id:'tags', title:'标签', icon:Tags }, { id:'articles', title:'文章', icon:NotebookText }, { id:'media', title:'图片', icon:ImageIcon },
  { id:'collections', title:'合集', icon:Library }, { id:'alternatives', title:'替代方案', icon:Replace },
  { id:'statistics', title:'统计', icon:ChartNoAxesCombined }, { id:'sources', title:'下载来源', icon:Download }, { id:'runtime', title:'运行状态', icon:Activity },
]
const statusLabels = { draft:'草稿', published:'已发布', hidden:'已隐藏', blocked:'已下架' }

export default function App() {
  const [session, setSession] = useState<Session | null>(null)
  const [checking, setChecking] = useState(true)
  const [section, setSection] = useState<Section>('software')
  const [selection, setSelection] = useState<number | 'new' | null>(null)
  const [importedApp, setImportedApp] = useState<AppRecord | null>(null)
  const [dirty, setDirty] = useState(false)
  const [error, setError] = useState('')
  const [apps, setApps] = useState<AppRecord[]>([])
  const [listLoading, setListLoading] = useState(true)
  const [refs, setRefs] = useState<References>({ categories:[], tags:[], articles:[] })
  const [page, setPage] = useState<Page>({ page:1, page_size:24, total:0 })
  const [query, setQuery] = useState('')
  const [visibility, setVisibility] = useState('')
  const [epoch, setEpoch] = useState(0)
  const [importURL, setImportURL] = useState('')
  const [busy, setBusy] = useState(false)
  const [editorBusy, setEditorBusy] = useState(false)
  const pending = busy || editorBusy
  const [dark, setDark] = useState(() => localStorage.getItem('hub-theme') === 'dark' || (!localStorage.getItem('hub-theme') && matchMedia('(prefers-color-scheme: dark)').matches))
  useEffect(() => { document.documentElement.classList.toggle('dark', dark); localStorage.setItem('hub-theme', dark ? 'dark' : 'light') }, [dark])
  useEffect(() => {
    const expired = () => { setSession(null); setCSRF(''); setDirty(false); setSelection(null); setImportedApp(null) }
    window.addEventListener('hub-session-expired', expired)
    const controller = new AbortController()
    api<Session>('/auth/session', { signal:controller.signal }).then(result => { setSession(result.data); setCSRF(result.data.csrf_token) }).catch(e => { if (e.name !== 'AbortError' && e.status !== 401) setError(e.message) }).finally(() => setChecking(false))
    return () => { controller.abort(); window.removeEventListener('hub-session-expired', expired) }
  }, [])
  useEffect(() => { const prevent = (event: BeforeUnloadEvent) => { if (dirty) event.preventDefault() }; window.addEventListener('beforeunload', prevent); return () => window.removeEventListener('beforeunload', prevent) }, [dirty])
  const refreshRefs = useCallback(async () => {
    const [categories, tags, articles] = await Promise.all([api<Taxon[]>('/categories'), api<Taxon[]>('/tags'), api<Article[]>('/articles')])
    setRefs({ categories:categories.data, tags:tags.data, articles:articles.data })
  }, [])
  useEffect(() => { if (session) { void (async () => { await refreshRefs() })().catch(e => setError(e.message)) } }, [session, refreshRefs])
  useEffect(() => {
    if (!session) return
    const controller = new AbortController()
    const timer = setTimeout(() => { setListLoading(true); api<AppRecord[]>(`/apps?page=${page.page}&q=${encodeURIComponent(query)}&visibility=${visibility}`, { signal:controller.signal }).then(result => { setApps(result.data); setPage(p => ({ ...p, total:result.pagination?.total ?? 0 })) }).catch(e => { if (e.name !== 'AbortError') setError(e.message) }).finally(() => { if (!controller.signal.aborted) setListLoading(false) }) }, 200)
    return () => { clearTimeout(timer); controller.abort() }
  }, [session, page.page, query, visibility, epoch])
  function canLeave() { return !pending && (!dirty || window.confirm('有尚未保存的修改，确认离开？')) }
  function navigate(target: Section) { if (!canLeave()) return; setDirty(false); setImportedApp(null); setSelection(null); setSection(target); setError('') }
  function select(id: number | 'new' | null) { if (!canLeave()) return; setDirty(false); setImportedApp(null); setSelection(id); setError('') }
  async function importRepo(event: React.SubmitEvent) {
    event.preventDefault(); setBusy(true); setError('')
    try { const result = await api<AppRecord>('/apps/import', mutation('POST', { url:importURL })); setImportURL(''); setImportedApp(result.data); setDirty(Boolean(result.data.import_suggestions)); setSelection(result.data.id); setEpoch(v => v + 1) } catch (e) { setError((e as Error).message) } finally { setBusy(false) }
  }
  async function logout() { if (!canLeave()) return; setBusy(true); try { await api('/auth/logout', mutation('POST', {})); setSession(null); setSelection(null); setImportedApp(null); setDirty(false); setCSRF('') } catch (e) { setError((e as Error).message) } finally { setBusy(false) } }
  if (checking) return <div className="loading" role="status">正在加载…</div>
  if (!session) return <Login error={error} onLogin={s => { setSession(s); setCSRF(s.csrf_token); setError('') }} />
  const title = navigation.find(n => n.id === section)?.title
  return <div className="shell">
    <aside className="sidebar">
      <Brand />
      <nav aria-label="内容管理">{[navigation.slice(0,5),navigation.slice(5,7),navigation.slice(7)].map((group,index) => <div className="nav-group" key={index}>{group.map(n => <Button key={n.id} variant="ghost" disabled={pending} className="nav-button" aria-current={section === n.id ? 'page' : undefined} onClick={() => navigate(n.id)}><n.icon data-icon="inline-start" />{n.title}</Button>)}</div>)}</nav>
      <div className="sidebar-bottom"><span>管理员</span><div className="button-row"><Button variant="ghost" size="icon" aria-label={dark ? '切换浅色' : '切换深色'} onClick={() => setDark(v => !v)}>{dark ? <Sun /> : <Moon />}</Button><Button variant="ghost" disabled={pending} aria-label="退出登录" onClick={logout}><LogOut data-icon="inline-start" /><span className="nav-action-label">退出</span></Button></div></div>
    </aside>
    <main>
      {error ? <Alert variant="destructive"><AlertDescription>{error}</AlertDescription></Alert> : null}
      {section === 'software' && selection !== null ? <Editor key={selection} id={selection} importedApp={importedApp?.id === selection ? importedApp : undefined} refs={refs} onDirty={setDirty} onPending={setEditorBusy} onBack={() => select(null)} onSaved={() => { setEpoch(v => v + 1); setDirty(false) }} onDeleted={() => { setSelection(null); setImportedApp(null); setDirty(false); setEpoch(v => v + 1) }} /> : <>
        <header className="page-header"><h1>{title}{section === 'software' ? <span className="count">{page.total}</span> : null}</h1>{section === 'software' ? <Button disabled={pending} onClick={() => select('new')}><Plus data-icon="inline-start" />新建软件</Button> : null}</header>
        {section === 'software' ? <>
          <form className="import-bar" onSubmit={importRepo}><Field orientation="horizontal"><FieldLabel required htmlFor="repository">GitHub 仓库</FieldLabel><Input id="repository" aria-required={true} type="url" placeholder="https://github.com/owner/repo" value={importURL} onChange={e => setImportURL(e.target.value)} required /><Button type="submit" variant="outline" aria-busy={busy} disabled={busy}>{busy ? '正在收录…' : '收录'}</Button></Field></form>
          <div className="list-toolbar"><div className="search-field"><Search aria-hidden="true" /><Input aria-label="搜索软件" placeholder="搜索软件" value={query} onChange={e => { setQuery(e.target.value); setPage(p => ({ ...p, page:1 })) }} /></div><NativeSelect aria-label="公开状态" value={visibility} onChange={e => { setVisibility(e.target.value); setPage(p => ({ ...p, page:1 })) }}><NativeSelectOption value="">全部状态</NativeSelectOption>{Object.entries(statusLabels).map(([value,label]) => <NativeSelectOption value={value} key={value}>{label}</NativeSelectOption>)}</NativeSelect></div>
          {listLoading && apps.length === 0 ? <p className="list-loading" role="status">正在加载软件…</p> : apps.length === 0 ? <Empty><EmptyHeader><EmptyTitle>尚无匹配的软件</EmptyTitle><EmptyDescription>通过 GitHub 地址收录，或新建软件。</EmptyDescription></EmptyHeader></Empty> : <div className="table-wrap" aria-busy={listLoading}><table className="software-table"><thead><tr><th>软件</th><th>状态</th><th>上游</th><th>更新时间</th></tr></thead><tbody>{apps.map(a => <tr key={a.id}><td><button className="record-link" aria-label={a.name_zh || a.name} onClick={() => select(a.id)}><span className="record-name">{a.name_zh || a.name}</span><span className="record-description">{a.tagline || a.name}</span></button></td><td><Badge variant="secondary" data-status={a.visibility}>{statusLabels[a.visibility]}</Badge></td><td className="muted">{a.upstreams.length ? `${a.upstreams.length} 个仓库` : '未关联'}</td><td className="muted"><time dateTime={a.updated_at}>{new Date(a.updated_at).toLocaleDateString('zh-CN')}</time></td></tr>)}</tbody></table></div>}
          <div className="pagination"><span>第 {page.page} 页</span><Button variant="outline" disabled={listLoading || page.page === 1} onClick={() => setPage(p => ({ ...p, page:p.page-1 }))}>上一页</Button><Button variant="outline" disabled={listLoading || page.page * page.page_size >= page.total} onClick={() => setPage(p => ({ ...p, page:p.page+1 }))}>下一页</Button></div>
        </> : section === 'collections' || section === 'alternatives' ? <Groups key={section} kind={section} onDirty={setDirty} onPending={setEditorBusy} /> : section === 'statistics' ? <Statistics onApp={id => { if (!canLeave()) return; setSection('software'); setSelection(id); setDirty(false) }} /> : section === 'runtime' ? <Runtime onDirty={setDirty} onPending={setEditorBusy} /> : section === 'sources' ? <Sources onDirty={setDirty} onPending={setEditorBusy} /> : <Metadata key={section} kind={section} refs={refs} refresh={refreshRefs} onDirty={setDirty} onPending={setEditorBusy} />}
      </>}
    </main>
  </div>
}
function Brand() {
  return <div className="brand"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.5" aria-hidden="true"><path d="m12 2 9 5v10l-9 5-9-5V7zM3 7l9 5 9-5M12 12v10M7.5 4.5l9 5v5" /></svg><strong>OpenSource Hub</strong></div>
}
function Login({ onLogin, error: initialError }: { onLogin: (s: Session) => void; error: string }) {
  const [password, setPassword] = useState(''), [busy, setBusy] = useState(false), [error, setError] = useState(initialError)
  async function submit(e: React.SubmitEvent) { e.preventDefault(); setBusy(true); setError(''); try { const result = await api<Session>('/auth/login', mutation('POST', { password })); onLogin(result.data) } catch (e) { setError((e as Error).message) } finally { setBusy(false) } }
  return <main className="login-page"><div className="login-box"><Brand /><h1>管理员登录</h1>{error ? <Alert variant="destructive"><AlertDescription>{error}</AlertDescription></Alert> : null}<form onSubmit={submit}><FieldGroup><Field data-invalid={Boolean(error)}><FieldLabel required htmlFor="password">密码</FieldLabel><Input id="password" aria-required={true} type="password" autoComplete="current-password" value={password} onChange={e => setPassword(e.target.value)} maxLength={1024} aria-invalid={Boolean(error)} required /></Field><Button type="submit" disabled={busy}>{busy ? '正在登录…' : '登录'}</Button></FieldGroup></form></div></main>
}
