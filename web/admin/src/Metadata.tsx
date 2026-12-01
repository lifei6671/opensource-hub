import { Link, useLocation } from 'react-router'
import { useEffect, useState } from 'react'
import { Plus, Save, Trash2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Empty, EmptyHeader, EmptyTitle } from '@/components/ui/empty'
import { Field, FieldGroup, FieldLabel } from '@/components/ui/field'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { useRecordRoute, useURLPage } from './routing'
import { api, mutation } from './api'
import type { References, ReferenceStates } from './App'
import { MediaPicker } from './MediaPicker'
import type { Article, MediaItem, Taxon } from './types'

type Kind='categories'|'tags'|'articles'|'media'
type Row=Taxon|Article|MediaItem
interface Edit { id?:number; name:string; slug:string; title:string; url:string; revision:number; parent_id:number|null; sort_order:number; published_at:string|null; cover_media_id:number|null; source_url:string; rights_note:string }
const empty:Edit={ name:'',slug:'',title:'',url:'',revision:0,parent_id:null,sort_order:0,published_at:null,cover_media_id:null,source_url:'',rights_note:'' }
const labels={ categories:'分类',tags:'标签',articles:'文章',media:'图片' }
function localTime(raw:string|null) { if(!raw) return '';const d=new Date(raw);const pad=(n:number)=>String(n).padStart(2,'0');return `${d.getFullYear()}-${pad(d.getMonth()+1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}` }
export function Metadata({kind,refs,refStates,refresh,onDirty,onPending,onComplete}:{kind:Kind;onComplete:(id:number|null)=>void;refs:References;refStates:ReferenceStates;refresh:()=>Promise<void>;onDirty:(dirty:boolean)=>void;onPending:(pending:boolean)=>void}) {
  const { selection, choose: navigateRecord } = useRecordRoute()
  const location = useLocation()
  const [editing,setEditing]=useState<Edit|null>(()=>selection==='new'?{...empty}:null),[busy,setBusy]=useState(false),[error,setError]=useState(''),[notice,setNotice]=useState('')
  const [page,setPage]=useURLPage(),[total,setTotal]=useState(0),[pictures,setPictures]=useState<MediaItem[]>([]),[epoch,setEpoch]=useState(0)
  useEffect(()=>{if(kind!=='media')return;const controller=new AbortController();api<MediaItem[]>(`/media?page=${page}`,{signal:controller.signal}).then(result=>{setPictures(result.data);setTotal(result.pagination?.total??0)}).catch(e=>{if(e.name!=='AbortError')setError(e.message)});return()=>controller.abort()},[kind,page,epoch])
  const referenceStatus = kind === 'media' ? null : refStates[kind]
  const rows:Row[]=kind==='media'?pictures:refs[kind]
  const [loading, setLoading] = useState(selection !== null && selection !== 'new')
  useEffect(() => {
    if (selection === null || selection === 'new') return
    const c = new AbortController()
    const request = kind === 'media' ? api<Row>(`/media/${selection}`, {signal:c.signal}).then(r => r.data) : api<Row[]>(`/${kind}`, {signal:c.signal}).then(r => r.data.find(row => row.id === selection))
    request.then(row => { if (!row) throw new Error('条目不存在'); setEditing({...empty,...row}) }).catch(e => { if(e.name !== 'AbortError') setError(e.message) }).finally(() => {if(!c.signal.aborted)setLoading(false)})
    return () => c.abort()
  }, [kind, selection])
  function choose(row?: Row) { void navigateRecord(row?.id ?? 'new') }

  function change<K extends keyof Edit>(key:K,value:Edit[K]) { setEditing(item=>item?{...item,[key]:value}:null);onDirty(true);setNotice('') }
  async function save(event:React.SubmitEvent) { event.preventDefault();if(!editing)return;setBusy(true);onPending(true);setError('');try {
    const payload=kind==='categories'?{ name:editing.name,slug:editing.slug,parent_id:editing.parent_id,sort_order:editing.sort_order }:kind==='tags'?{ name:editing.name,slug:editing.slug }:kind==='articles'?{ title:editing.title,url:editing.url,published_at:editing.published_at,cover_media_id:editing.cover_media_id }:{ rights_note:editing.rights_note,source_url:editing.source_url }
    const result=await api<Row>(`/${kind}${editing.id?`/${editing.id}`:''}`,mutation(editing.id?'PATCH':'POST',{...payload,...(editing.id?{revision:editing.revision}:{})}));setEditing({...empty,...result.data});onDirty(false);if(selection==='new')onComplete(result.data.id);await refresh();setEpoch(v=>v+1);setNotice('已保存')
  }catch(e){setError((e as Error).message)}finally{setBusy(false);onPending(false)} }
  async function remove() { if(!editing?.id||!window.confirm(`确认${kind==='media'?'移除':'删除'}这个${labels[kind]}？`))return;setBusy(true);onPending(true);setError('');try {await api(`/${kind}/${editing.id}`,mutation('DELETE',{revision:editing.revision,confirmed:true}));setEditing(null);onDirty(false);onComplete(null);await refresh();setEpoch(v=>v+1);setNotice('已移除')}catch(e){setError((e as Error).message)}finally{setBusy(false);onPending(false)} }
  if(loading)return <p role="status">正在加载…</p>
  if(selection!==null&&!editing)return <><Alert variant="destructive"><AlertDescription>{error || '无法加载条目'}</AlertDescription></Alert><Button onClick={()=>navigateRecord(null)}>返回列表</Button></>
  return <>
    <div className="section-toolbar">{kind!=='media'?<Button variant="outline" disabled={busy} onClick={()=>choose()}><Plus data-icon="inline-start" />新增{labels[kind]}</Button>:<span className="muted">{total} 张图片</span>}</div>
    {error?<Alert variant="destructive"><AlertDescription>{error}</AlertDescription></Alert>:null}{notice?<p className="notice" role="status">{notice}</p>:null}
    {referenceStatus?.loading ? <p role="status">正在加载{labels[kind]}…</p> : null}
    {referenceStatus?.error ? <><Alert variant="destructive"><AlertDescription>{referenceStatus.error}</AlertDescription></Alert><Button variant="outline" onClick={() => { void refresh() }}>重新加载{labels[kind]}</Button></> : null}
    <div className={editing?'metadata-grid':'metadata-list'}><div>
      {rows.length?<div className="table-wrap"><table><thead><tr><th>{labels[kind]}</th><th>{kind==='articles'?'链接':kind==='media'?'尺寸':'地址标识'}</th></tr></thead><tbody>{rows.map(row=><tr key={row.id}><td><Link className="record-link media-record" aria-disabled={busy} onClick={event => { if (busy) event.preventDefault() }} to={{ pathname:`/admin/${kind}/${row.id}/edit`, search:location.search }}>{'object_key'in row?<><img src={row.url} alt={`图片 ${row.id}`} width={48} height={48} onError={e=>e.currentTarget.classList.add('image-failed')} /><span>图片 {row.id}</span></>:'title'in row?row.title:row.name}</Link></td><td className="muted">{'object_key'in row?`${row.width} × ${row.height}`:'url'in row?row.url:row.slug}</td></tr>)}</tbody></table></div>:!referenceStatus?.loading && !referenceStatus?.error ? <Empty><EmptyHeader><EmptyTitle>暂无{labels[kind]}</EmptyTitle></EmptyHeader></Empty> : null}
      {kind==='media'?<div className="pagination"><span>第 {page} 页</span><Button variant="outline" disabled={page===1} onClick={()=>setPage(p=>p-1)}>上一页</Button><Button variant="outline" disabled={page*24>=total} onClick={()=>setPage(p=>p+1)}>下一页</Button></div>:null}
    </div>{editing?<form className="form-section metadata-form" onSubmit={save}><h2>{editing.id?'编辑':'新增'}{labels[kind]}</h2><fieldset disabled={busy}><FieldGroup>
      {kind==='categories'||kind==='tags'?<><Field><FieldLabel required htmlFor="metadata-name">名称</FieldLabel><Input id="metadata-name" aria-required={true} value={editing.name} onChange={e=>change('name',e.target.value)} maxLength={100} required /></Field><Field><FieldLabel required htmlFor="metadata-slug">地址标识</FieldLabel><Input id="metadata-slug" aria-required={true} value={editing.slug} onChange={e=>change('slug',e.target.value)} pattern="[a-z0-9]+(-[a-z0-9]+)*" maxLength={100} required /></Field></>:null}
      {kind==='categories'?<><Field><FieldLabel htmlFor="metadata-parent">父分类</FieldLabel><NativeSelect id="metadata-parent" value={editing.parent_id??''} onChange={e=>change('parent_id',e.target.value?Number(e.target.value):null)}><NativeSelectOption value="">无父分类</NativeSelectOption>{refs.categories.filter(c=>c.id!==editing.id).map(c=><NativeSelectOption key={c.id} value={c.id}>{c.name}</NativeSelectOption>)}</NativeSelect></Field><Field><FieldLabel htmlFor="metadata-order">排序</FieldLabel><Input id="metadata-order" type="number" value={editing.sort_order} onChange={e=>change('sort_order',Number(e.target.value))} /></Field></>:null}
      {kind==='articles'?<><Field><FieldLabel required htmlFor="article-title">文章标题</FieldLabel><Input id="article-title" aria-required={true} value={editing.title} onChange={e=>change('title',e.target.value)} maxLength={300} required /></Field><Field><FieldLabel required htmlFor="article-url">文章链接</FieldLabel><Input id="article-url" aria-required={true} type="url" value={editing.url} onChange={e=>change('url',e.target.value)} required /></Field><Field><FieldLabel htmlFor="article-date">发布时间</FieldLabel><Input id="article-date" type="datetime-local" value={localTime(editing.published_at)} onChange={e=>change('published_at',e.target.value?new Date(e.target.value).toISOString():null)} /></Field><div><p className="field-label">封面图片</p><MediaPicker key={editing.id ?? 'new'} value={editing.cover_media_id} onChange={m=>change('cover_media_id',m?.id??null)} disabled={busy} /></div></>:null}
      {kind==='media'?<><Field><FieldLabel htmlFor="media-rights">使用说明</FieldLabel><Textarea id="media-rights" value={editing.rights_note} onChange={e=>change('rights_note',e.target.value)} maxLength={2000} /></Field><Field><FieldLabel htmlFor="media-source">来源地址</FieldLabel><Input id="media-source" type="url" value={editing.source_url} onChange={e=>change('source_url',e.target.value)} /></Field></>:null}
      <div className="button-row"><Button type="submit"><Save data-icon="inline-start" />{busy?'正在保存…':'保存'}</Button>{editing.id?<Button type="button" variant="destructive" onClick={remove}><Trash2 data-icon="inline-start" />{kind==='media'?'移除':'删除'}</Button>:null}<Button type="button" variant="ghost" onClick={()=>{void navigateRecord(null)}}>取消</Button></div>
    </FieldGroup></fieldset></form>:null}</div>
  </>
}
