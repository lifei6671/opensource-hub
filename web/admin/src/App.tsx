import { useCallback, useEffect, useRef, useState } from 'react'
import { Link, useLocation, useNavigate, useOutletContext, Outlet } from 'react-router'
import { sectionPath, useAdminQuery, useAdminRoute, useURLPage, type Section } from './routing'
import { LeaveProtection } from './LeaveProtection'
import { useLeaveProtection } from './useLeaveProtection'
import { FolderTree, ImageIcon, LogOut, Moon, NotebookText, PackageOpen, Plus, Search, Sun, Tags, Library, Replace, ChartNoAxesCombined, Activity, Download, Settings } from 'lucide-react'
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
import { SiteSettings } from './SiteSettings'

export interface References { categories: Taxon[]; tags: Taxon[]; articles: Article[] }
export type ReferenceKind = keyof References
export type ReferenceStates = Record<ReferenceKind, { loading: boolean; error: string }>
const navigation: { id: Section; title: string; icon: typeof PackageOpen }[] = [
  { id:'software', title:'软件', icon:PackageOpen }, { id:'categories', title:'分类', icon:FolderTree },
  { id:'tags', title:'标签', icon:Tags }, { id:'articles', title:'文章', icon:NotebookText }, { id:'media', title:'图片', icon:ImageIcon },
  { id:'collections', title:'合集', icon:Library }, { id:'alternatives', title:'替代方案', icon:Replace },
  { id:'statistics', title:'统计', icon:ChartNoAxesCombined }, { id:'sources', title:'下载来源', icon:Download }, { id:'runtime', title:'运行状态', icon:Activity }, { id:'settings', title:'站点设置', icon:Settings },
]
const statusLabels = { draft:'草稿', published:'已发布', hidden:'已隐藏', blocked:'已下架' }

interface WorkspaceContext { refs: References; refStates: ReferenceStates; refreshRefs: (kind?: ReferenceKind) => Promise<void>; dark: boolean; setDark: React.Dispatch<React.SetStateAction<boolean>>; onLogout: () => void }
export default function App() {
  const [session, setSession] = useState<Session | null>(null), [checking, setChecking] = useState(true), [error, setError] = useState('')
  const [refs, setRefs] = useState<References>({ categories: [], tags: [], articles: [] })
  const [refStates, setRefStates] = useState<ReferenceStates>({ categories: { loading:true, error:'' }, tags: { loading:true, error:'' }, articles: { loading:true, error:'' } })
  const [workspaceReady, setWorkspaceReady] = useState(false)
  const referenceRequests = useRef<Record<ReferenceKind, number>>({ categories:0, tags:0, articles:0 })
  const [dark, setDark] = useState(() => localStorage.getItem('hub-theme') === 'dark' || (!localStorage.getItem('hub-theme') && matchMedia('(prefers-color-scheme: dark)').matches))
  const location = useLocation()
  useEffect(() => { document.documentElement.classList.toggle('dark', dark); localStorage.setItem('hub-theme', dark ? 'dark' : 'light') }, [dark])
  useEffect(() => {
    const expired = () => { setSession(null); setCSRF('') }
    window.addEventListener('hub-session-expired', expired)
    const controller = new AbortController()
    api<Session>('/auth/session', { signal: controller.signal }).then(r => { setSession(r.data); setWorkspaceReady(true); setCSRF(r.data.csrf_token) }).catch(e => { if (e.name !== 'AbortError' && e.status !== 401) setError(e.message) }).finally(() => { if (!controller.signal.aborted) setChecking(false) })
    return () => { controller.abort(); window.removeEventListener('hub-session-expired', expired) }
  }, [])
  const refreshRefs = useCallback(async (kind?: ReferenceKind) => {
    const kinds: ReferenceKind[] = kind ? [kind] : ['categories', 'tags', 'articles']
    await Promise.all(kinds.map(async key => {
      const request = ++referenceRequests.current[key]
      setRefStates(states => ({ ...states, [key]: { loading:true, error:'' } }))
      try {
        if (key === 'articles') {
          const result = await api<Article[]>('/articles')
          if (request !== referenceRequests.current[key]) return
          setRefs(previous => ({ ...previous, articles:result.data }))
        } else {
          const result = await api<Taxon[]>(`/${key}`)
          if (request !== referenceRequests.current[key]) return
          setRefs(previous => ({ ...previous, [key]:result.data }))
        }
        setRefStates(states => ({ ...states, [key]: { loading:false, error:'' } }))
      } catch (e) {
        if (request !== referenceRequests.current[key]) return
        setRefStates(states => ({ ...states, [key]: { loading:false, error:(e as Error).message } }))
      }
    }))
  }, [])
  useEffect(() => { if (session) void refreshRefs() }, [session, refreshRefs])
  if (checking) return <div className="loading" role="status">正在加载…</div>
  return <>
    {workspaceReady ? <div hidden={!session} inert={!session}>
      {error ? <Alert variant="destructive"><AlertDescription>{error}</AlertDescription></Alert> : null}
      <Outlet key={location.pathname} context={{ refs, refStates, refreshRefs, dark, setDark, onLogout: () => { setSession(null); setWorkspaceReady(false); setCSRF('') } } satisfies WorkspaceContext} />
    </div> : null}
    {!session ? <Login reauthenticate={workspaceReady} error={error} onLogin={s => { setSession(s); setWorkspaceReady(true); setCSRF(s.csrf_token); setError('') }} /> : null}
  </>
}
export function AdminWorkspace() {
  const { refs, refStates, refreshRefs, dark, setDark, onLogout } = useOutletContext<WorkspaceContext>()
  const { section, selection, valid } = useAdminRoute()
  const location = useLocation(), go = useNavigate()
  const { params, update } = useAdminQuery()
  const [pageNumber, setPageNumber] = useURLPage()
  const [total, setTotal] = useState(0)
  const page: Page = { page: pageNumber, page_size: 24, total }
  const setPage = (value: (previous: Page) => Page) => setPageNumber(value(page).page)
  const query = params.get('q') ?? '', visibility = Object.hasOwn(statusLabels, params.get('visibility') ?? '') ? params.get('visibility')! : ''
  const [importedApp] = useState<AppRecord | null>(() => location.state?.initialApp ?? null)
  const [dirty, setDirty] = useState(Boolean(importedApp?.import_suggestions)), [busy, setBusy] = useState(false), [editorBusy, setEditorBusy] = useState(false)
  const [error, setError] = useState(''), [apps, setApps] = useState<AppRecord[]>([]), [listLoading, setListLoading] = useState(true), [epoch] = useState(0), [importURL, setImportURL] = useState('')
  const [completed, setCompleted] = useState<{ pathname: string; search: string; replace?: boolean; state?: { initialApp: AppRecord } } | null>(null)
  const pending = busy || editorBusy
  const blocker = useLeaveProtection(dirty, pending)
  useEffect(() => { if (location.state?.initialApp) void go({ pathname: location.pathname, search: location.search }, { replace: true, state: null }) }, [go, location.pathname, location.search, location.state])
  useEffect(() => { if (pending || dirty || !completed) return; if (blocker.state !== 'unblocked') return; void go({ pathname: completed.pathname, search: completed.search }, { replace: completed.replace, state: completed.state }) }, [pending, dirty, completed, blocker.state, go])
  useEffect(() => {
    if (section !== 'software' || selection !== null) return
    const controller = new AbortController()
    const timer = setTimeout(() => { setListLoading(true); api<AppRecord[]>(`/apps?page=${pageNumber}&q=${encodeURIComponent(query)}&visibility=${visibility}`, { signal: controller.signal }).then(result => { setApps(result.data); setTotal(result.pagination?.total ?? 0) }).catch(e => { if (e.name !== 'AbortError') setError(e.message) }).finally(() => { if (!controller.signal.aborted) setListLoading(false) }) }, 200)
    return () => { clearTimeout(timer); controller.abort() }
  }, [section, selection, pageNumber, query, visibility, epoch])
  function select(id: number | 'new' | null) { if (pending) return; void go({ pathname: `${sectionPath('software')}${id === null ? '' : id === 'new' ? '/new' : `/${id}/edit`}`, search: location.search }) }
  async function importRepo(event: React.SubmitEvent) {
    event.preventDefault(); setBusy(true); setError('')
    try { const r = await api<AppRecord>('/apps/import', mutation('POST', { url: importURL })); setCompleted({ pathname: `/admin/apps/${r.data.id}/edit`, search: location.search, state: { initialApp: r.data } }) } catch (e) { setError((e as Error).message) } finally { setBusy(false) }
  }
  async function logout() { if (pending || dirty && !window.confirm('放弃未保存的修改并退出登录？')) return; setBusy(true); try { await api('/auth/logout', mutation('POST', {})); onLogout() } catch (e) { setError((e as Error).message) } finally { setBusy(false) } }
  const title = navigation.find(n => n.id === section)?.title
  return <div className="shell">
    <aside className="sidebar">
      <Brand />
      <Field className="mobile-navigation"><FieldLabel className="sr-only" htmlFor="admin-section">管理模块</FieldLabel><NativeSelect id="admin-section" value={section} disabled={pending} onChange={e => { void go(sectionPath(e.target.value as Section)) }}>{navigation.map(item => <NativeSelectOption key={item.id} value={item.id}>{item.title}</NativeSelectOption>)}</NativeSelect></Field>
      <nav aria-label="内容管理">{[navigation.slice(0,5),navigation.slice(5,7),navigation.slice(7)].map((group,index) => <div className="nav-group" key={index}>{group.map(n => <Button key={n.id} variant="ghost" className="nav-button" asChild><Link to={sectionPath(n.id)} aria-disabled={pending} tabIndex={pending ? -1 : undefined} onClick={e => { if (pending) e.preventDefault() }} aria-current={section === n.id ? 'page' : undefined}><n.icon data-icon="inline-start" />{n.title}</Link></Button>)}</div>)}</nav>
      <div className="sidebar-bottom"><span>管理员</span><div className="button-row"><Button variant="ghost" size="icon" aria-label={dark ? '切换浅色' : '切换深色'} onClick={() => setDark(v => !v)}>{dark ? <Sun /> : <Moon />}</Button><Button variant="ghost" disabled={pending} aria-label="退出登录" onClick={logout}><LogOut data-icon="inline-start" /><span className="nav-action-label">退出</span></Button></div></div>
    </aside>
    <main>
      {error ? <Alert variant="destructive"><AlertDescription>{error}</AlertDescription></Alert> : null}
      {!valid ? <><h1>页面不存在</h1><Button asChild variant="outline"><Link to="/admin/apps">返回软件列表</Link></Button></> : section === 'software' && selection !== null ? <Editor key={selection} id={selection} importedApp={importedApp?.id === selection ? importedApp : undefined} refs={refs} refStates={refStates} refreshRefs={refreshRefs} onDirty={setDirty} onPending={setEditorBusy} onBack={() => select(null)} onSaved={app => { setDirty(false); if (selection === 'new') setCompleted({ pathname: `/admin/apps/${app.id}/edit`, search: location.search, replace: true, state: { initialApp: app } }) }} onDeleted={() => { setDirty(false); setCompleted({ pathname: '/admin/apps', search: location.search, replace: true }) }} /> : <>
        <header className="page-header"><h1>{title}{section === 'software' ? <span className="count">{page.total}</span> : null}</h1>{section === 'software' ? <Button disabled={pending} onClick={() => select('new')}><Plus data-icon="inline-start" />新建软件</Button> : null}</header>
        {section === 'software' ? <>
          <form className="import-bar" onSubmit={importRepo}><Field orientation="horizontal"><FieldLabel required htmlFor="repository">GitHub 仓库</FieldLabel><Input id="repository" aria-required={true} type="url" placeholder="https://github.com/owner/repo" value={importURL} onChange={e => setImportURL(e.target.value)} required /><Button type="submit" variant="outline" aria-busy={busy} disabled={busy}>{busy ? '正在收录…' : '收录'}</Button></Field></form>
          <div className="list-toolbar"><div className="search-field"><Search aria-hidden="true" /><Input aria-label="搜索软件" placeholder="搜索软件" value={query} onChange={e => { update({ q: e.target.value, page: null }, true) }} /></div><NativeSelect aria-label="公开状态" value={visibility} onChange={e => { update({ visibility: e.target.value, page: null }) }}><NativeSelectOption value="">全部状态</NativeSelectOption>{Object.entries(statusLabels).map(([value,label]) => <NativeSelectOption value={value} key={value}>{label}</NativeSelectOption>)}</NativeSelect></div>
          {listLoading && apps.length === 0 ? <p className="list-loading" role="status">正在加载软件…</p> : apps.length === 0 ? <Empty><EmptyHeader><EmptyTitle>尚无匹配的软件</EmptyTitle><EmptyDescription>通过 GitHub 地址收录，或新建软件。</EmptyDescription></EmptyHeader></Empty> : <div className="table-wrap" aria-busy={listLoading}><table className="software-table"><thead><tr><th>软件</th><th>状态</th><th>上游</th><th>更新时间</th></tr></thead><tbody>{apps.map(a => <tr key={a.id}><td><Link className="record-link" aria-label={a.name_zh || a.name} to={{ pathname:`/admin/apps/${a.id}/edit`, search:location.search }}><span className="record-name">{a.name_zh || a.name}</span><span className="record-description">{a.tagline || a.name}</span></Link></td><td><Badge variant="secondary" data-status={a.visibility}>{statusLabels[a.visibility]}</Badge></td><td className="muted">{a.upstreams.length ? `${a.upstreams.length} 个仓库` : '未关联'}</td><td className="muted"><time dateTime={a.updated_at}>{new Date(a.updated_at).toLocaleDateString('zh-CN')}</time></td></tr>)}</tbody></table></div>}
          <div className="pagination"><span>第 {page.page} 页</span><Button variant="outline" disabled={listLoading || page.page === 1} onClick={() => setPage(p => ({ ...p, page:p.page-1 }))}>上一页</Button><Button variant="outline" disabled={listLoading || page.page * page.page_size >= page.total} onClick={() => setPage(p => ({ ...p, page:p.page+1 }))}>下一页</Button></div>
        </> : section === 'collections' || section === 'alternatives' ? <Groups key={section} kind={section} onComplete={id => { setDirty(false); setCompleted({ pathname: `${sectionPath(section)}${id === null ? '' : `/${id}/edit`}`, search: location.search, replace: true }) }} onDirty={setDirty} onPending={setEditorBusy} /> : section === 'statistics' ? <Statistics onApp={id => { void go(`/admin/apps/${id}/edit`) }} /> : section === 'runtime' ? <Runtime /> : section === 'settings' ? <SiteSettings onDirty={setDirty} onPending={setEditorBusy} /> : section === 'sources' ? <Sources onComplete={assetID => { setDirty(false); const search=new URLSearchParams(location.search); if(assetID)search.set('asset_id',String(assetID)); setCompleted({ pathname: '/admin/sources', search: search.toString(), replace: true }) }} onDirty={setDirty} onPending={setEditorBusy} /> : <Metadata key={section} kind={section} onComplete={id => { setDirty(false); setCompleted({ pathname: `${sectionPath(section)}${id === null ? '' : `/${id}/edit`}`, search: location.search, replace: true }) }} refs={refs} refStates={refStates} refresh={refreshRefs} onDirty={setDirty} onPending={setEditorBusy} />}
      </>}
    </main>
    <LeaveProtection blocker={blocker} pending={pending} />
  </div>
}
function Brand() {
  return <div className="brand"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.5" aria-hidden="true"><path d="m12 2 9 5v10l-9 5-9-5V7zM3 7l9 5 9-5M12 12v10M7.5 4.5l9 5v5" /></svg><strong>OpenSource Hub</strong></div>
}
function Login({ onLogin, error: initialError, reauthenticate = false }: { onLogin: (s: Session) => void; error: string; reauthenticate?: boolean }) {
  const [password, setPassword] = useState(''), [busy, setBusy] = useState(false), [error, setError] = useState(initialError)
  async function submit(e: React.SubmitEvent) { e.preventDefault(); setBusy(true); setError(''); try { const result = await api<Session>('/auth/login', mutation('POST', { password })); onLogin(result.data) } catch (e) { setError((e as Error).message) } finally { setBusy(false) } }
  return <main className="login-page"><div className="login-box"><Brand /><h1>{reauthenticate ? '重新登录' : '管理员登录'}</h1>{reauthenticate ? <p role="status" className="muted">登录已过期，未保存的修改已保留。</p> : null}{error ? <Alert variant="destructive"><AlertDescription>{error}</AlertDescription></Alert> : null}<form onSubmit={submit}><FieldGroup><Field data-invalid={Boolean(error)}><FieldLabel required htmlFor="password">密码</FieldLabel><Input id="password" aria-required={true} type="password" autoComplete="current-password" value={password} onChange={e => setPassword(e.target.value)} maxLength={1024} aria-invalid={Boolean(error)} required /></Field><Button type="submit" disabled={busy}>{busy ? '正在登录…' : '登录'}</Button></FieldGroup></form></div></main>
}
