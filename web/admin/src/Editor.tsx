import { useEffect, useState } from 'react'
import { ArrowLeft, ExternalLink, Save, Trash2, Upload, X } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { Checkbox } from '@/components/ui/checkbox'
import { Badge } from '@/components/ui/badge'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Field, FieldGroup, FieldLabel, FieldLegend, FieldSet } from '@/components/ui/field'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { api, mutation } from './api'
import { blankApp, inputOf } from './types'
import type { AppInput, AppRecord, MediaItem } from './types'
import type { References, ReferenceStates, ReferenceKind } from './App'
import { Link } from 'react-router'
import { ReferenceChoices } from './ReferenceChoices'
import { MediaLibrary, MediaPreview } from './MediaPicker'
import { MarkdownField } from './MarkdownField'
const labels = { draft:'草稿', published:'已发布', hidden:'已隐藏', blocked:'已下架' }
const systems = [['windows','Windows'], ['macos','macOS'], ['linux','Linux'], ['android','Android'], ['ios','iOS'], ['web','Web']]

export function Editor({ id, importedApp, refs, refStates, refreshRefs, onDirty, onBack, onSaved, onDeleted, onPending }: {
  id:number | 'new'; importedApp?:AppRecord; refs:References; refStates:ReferenceStates; refreshRefs:(kind?:ReferenceKind)=>Promise<void>; onDirty:(dirty:boolean)=>void; onBack:()=>void; onSaved:(app:AppRecord)=>void; onDeleted:()=>void; onPending:(pending:boolean)=>void;
}) {
  const [record, setRecord] = useState<AppRecord | null>(importedApp ?? null)
  const [form, setForm] = useState<AppInput>(() => {
    if (!importedApp) return { ...blankApp }
    const input = inputOf(importedApp), suggestions = importedApp.import_suggestions
    return suggestions ? { ...input, category_ids:suggestions.category_ids, tag_ids:suggestions.tag_ids, platforms:suggestions.platforms } : input
  })
  const [loading, setLoading] = useState(id !== 'new' && !importedApp)
  const [dirty, setDirty] = useState(Boolean(importedApp?.import_suggestions)), [busy, setBusy] = useState(false), [uploading, setUploading] = useState(false)
  const [referenceBusy, setReferenceBusy] = useState(false)
  const [referenceDrafts, setReferenceDrafts] = useState<Partial<Record<ReferenceKind, boolean>>>({})
  const hasReferenceDrafts = Object.values(referenceDrafts).some(Boolean)
  useEffect(() => onDirty(dirty || hasReferenceDrafts), [dirty, hasReferenceDrafts, onDirty])
  const [error, setError] = useState(''), [notice, setNotice] = useState(() => {
    const suggestions = importedApp?.import_suggestions
    if (!suggestions) return ''
    const source = suggestions.release_tag ? `（Release ${suggestions.release_tag}）` : ''
    return `已生成收录建议${source}，请核对后保存。${suggestions.warnings.join('')}`
  })
  const [reviewed, setReviewed] = useState(false), [reason, setReason] = useState(''), [showReason, setShowReason] = useState(false)
  const [upstream, setUpstream] = useState('')
  const [aliasesText,setAliasesText] = useState(importedApp?.aliases.join('，') ?? '')
  const [imageRole, setImageRole] = useState<'icon' | 'screenshot'>('icon')
  const [rights, setRights] = useState('')
  const [mediaEpoch, setMediaEpoch] = useState(0)
  const [syncEpoch,setSyncEpoch]=useState(0)
  const [syncStates,setSyncStates]=useState<{job_state:string;upstream_state:string}[]>([])
  const [syncUnavailable,setSyncUnavailable]=useState(false)
  const appID=record?.id
  useEffect(()=>{
    if(!appID)return
    const controller=new AbortController();let timer:number|undefined
    async function load(){
      try{const result=await api<{job_state:string;upstream_state:string}[]>(`/apps/${appID}/sync`,{signal:controller.signal});if(controller.signal.aborted)return;setSyncStates(result.data);setSyncUnavailable(false);if(result.data.some(s=>!['success','failed'].includes(s.job_state)))timer=window.setTimeout(load,5000)}
      catch(e){if((e as Error).name!=='AbortError'&&!controller.signal.aborted){setSyncUnavailable(true);timer=window.setTimeout(load,30000)}}
    }
    void load();return()=>{controller.abort();window.clearTimeout(timer)}
  },[appID,syncEpoch])
  useEffect(() => {
    if (id === 'new' || importedApp) return
    const controller = new AbortController()
    api<AppRecord>(`/apps/${id}`, { signal:controller.signal }).then(result => { setRecord(result.data); setForm(inputOf(result.data));setAliasesText(result.data.aliases.join('，')) }).catch(e => { if (e.name !== 'AbortError') setError(e.message) }).finally(() => setLoading(false))
    return () => controller.abort()
  }, [id, importedApp])
  function change<K extends keyof AppInput>(key:K, value:AppInput[K]) { setForm(f => ({ ...f, [key]:value })); setDirty(true); onDirty(true); setReviewed(false); setNotice('') }
  function accept(a:AppRecord) { setRecord(a); setForm(inputOf(a));setAliasesText(a.aliases.join('，'));setDirty(false); onDirty(false); onSaved(a) }
  async function save():Promise<AppRecord> {
    if (hasReferenceDrafts) throw new Error('请先添加或取消新增资料')
    if (record && !dirty) return record
    const result = record ? await api<AppRecord>(`/apps/${record.id}`, mutation('PATCH', { ...form, revision:record.revision })) : await api<AppRecord>('/apps', mutation('POST', form))
    accept(result.data); return result.data
  }
  async function run(action:()=>Promise<void>) { setBusy(true); onPending(true); setError(''); setNotice(''); try { await action() } catch (e) { setError((e as Error).message) } finally { setBusy(false); onPending(false) } }
  async function publish() { await run(async () => { const a = await save(); const result = await api<AppRecord>(`/apps/${a.id}/publish`, mutation('POST', { revision:a.revision, reviewed })); accept(result.data); setNotice('已发布'); setReviewed(false) }) }
  async function state(action:'hide'|'block'|'unblock') { if (!record) return; await run(async () => { const result = await api<AppRecord>(`/apps/${record.id}/${action}`, mutation('POST', { revision:record.revision, reason, reviewed:action === 'unblock' })); if (dirty || hasReferenceDrafts) setRecord(result.data); else accept(result.data); setReviewed(false); setShowReason(false); setReason(''); setNotice(action === 'unblock' ? '已解除下架，请重新审核后发布' : action === 'hide' ? '已隐藏' : '已下架') }) }
  async function synchronize(){if(!record)return;await run(async()=>{await api(`/apps/${record.id}/sync`,mutation('POST',{revision:record.revision}));setSyncEpoch(v=>v+1);setNotice('已加入同步队列')})}
  function toggleIDs(key:'category_ids'|'tag_ids'|'article_ids', id:number, checked:boolean) { change(key, checked ? [...form[key], id] : form[key].filter(n => n !== id)) }
  function attach(item:MediaItem, role:'icon'|'screenshot') {
    const next = role === 'icon' ? form.media.filter(m => m.role !== 'icon') : [...form.media]
    if (!next.some(m => m.media_id === item.id && m.role === role)) next.push({ media_id:item.id, role, alt_text:form.name_zh || form.name || '软件截图', sort_order:next.length })
    change('media', next)
  }
  async function upload(file:File | undefined) { if (!file) return; setUploading(true); onPending(true); setError(''); try { const data = new FormData(); data.append('file', file); data.append('kind', imageRole === 'icon' ? 'icons' : 'screenshots'); data.append('rights_note', rights); const result = await api<MediaItem>('/media/upload', { method:'POST', body:data }); setMediaEpoch(n => n + 1); attach(result.data,imageRole) } catch (e) { setError((e as Error).message) } finally { setUploading(false); onPending(false) } }
  if (loading) return <p role="status">正在加载软件…</p>
  if (id !== 'new' && !record) return <><Alert variant="destructive"><AlertDescription>{error || '无法加载软件'}</AlertDescription></Alert><Button onClick={onBack}>返回软件列表</Button></>
  const publishRequired = reviewed || record?.visibility === 'published'
  return <>
    <header className="page-header editor-header"><div className="title-row"><Button variant="ghost" size="icon" aria-label="返回软件列表" disabled={busy || uploading || referenceBusy} onClick={onBack}><ArrowLeft /></Button><h1>{record ? record.name_zh || record.name : '新建软件'}</h1><Badge variant="secondary" data-status={record?.visibility ?? 'draft'}>{record ? labels[record.visibility] : '草稿'}</Badge>{dirty || hasReferenceDrafts ? <span className="muted">未保存</span> : null}</div><Button asChild variant="outline" className="mobile-editor-properties"><a href="#app-properties">发布与分类</a></Button><Button disabled={busy || uploading || referenceBusy || hasReferenceDrafts || Boolean(record && !dirty)} aria-busy={busy} onClick={() => run(async () => { await save(); setNotice('已保存') })}><Save data-icon="inline-start" />{busy ? '处理中…' : record?.visibility === 'published' ? '保存并更新' : '保存草稿'}</Button></header>
    {error ? <Alert variant="destructive"><AlertDescription>{error}</AlertDescription></Alert> : null}
    {notice ? <p className="notice" role="status">{notice}</p> : null}
    <fieldset disabled={busy || uploading || referenceBusy} className="editor-grid"><div className="editor-main">
      <section className="form-section"><h2>基本信息</h2><FieldGroup>
        <div className="field-columns"><Field><FieldLabel required htmlFor="app-name">软件名称</FieldLabel><Input id="app-name" aria-required={true} value={form.name} onChange={e => change('name',e.target.value)} required maxLength={200} /></Field><Field><FieldLabel htmlFor="app-name-zh">中文名称</FieldLabel><Input id="app-name-zh" value={form.name_zh} onChange={e => change('name_zh',e.target.value)} maxLength={200} /></Field></div>
        <Field><FieldLabel required htmlFor="app-slug">地址标识</FieldLabel><Input id="app-slug" aria-required={true} value={form.slug} onChange={e => change('slug',e.target.value)} placeholder="software-name" pattern="[a-z0-9]+(-[a-z0-9]+)*" maxLength={100} required /></Field>
        <Field><FieldLabel required={publishRequired} htmlFor="app-tagline">简介</FieldLabel><Input id="app-tagline" aria-required={publishRequired} value={form.tagline} onChange={e => change('tagline',e.target.value)} maxLength={500} /></Field>
        <div className="field-columns"><Field><FieldLabel required htmlFor="app-kind">收录类型</FieldLabel><NativeSelect id="app-kind" aria-required={true} value={form.kind} onChange={e => change('kind',e.target.value)}><NativeSelectOption value="software">软件</NativeSelectOption><NativeSelectOption value="resource">资源</NativeSelectOption></NativeSelect></Field><Field><FieldLabel required htmlFor="app-pricing">价格类型</FieldLabel><NativeSelect id="app-pricing" aria-required={true} value={form.pricing_type} onChange={e => change('pricing_type',e.target.value)}>{[['unknown','未知'],['free','免费'],['freemium','部分免费'],['paid','付费']].map(([value,label]) => <NativeSelectOption key={value} value={value}>{label}</NativeSelectOption>)}</NativeSelect></Field></div>
        <Field><FieldLabel htmlFor="app-website">官方网站</FieldLabel><Input id="app-website" type="url" value={form.website_url} onChange={e => change('website_url',e.target.value)} /></Field>
        <div className="field-columns"><Field><FieldLabel htmlFor="app-license">许可证</FieldLabel><Input id="app-license" value={form.license} onChange={e => change('license',e.target.value)} placeholder="未提供" /></Field><Field><FieldLabel htmlFor="app-license-url">许可证地址</FieldLabel><Input id="app-license-url" type="url" value={form.license_url} onChange={e => change('license_url',e.target.value)} /></Field></div>
        <Field><FieldLabel htmlFor="app-aliases">别名</FieldLabel><Input id="app-aliases" value={aliasesText} onChange={e => {setAliasesText(e.target.value);change('aliases',e.target.value.split(/[,，]/).map(s => s.trim()).filter(Boolean))}} placeholder="多个别名用逗号分隔" /></Field>
      </FieldGroup></section>
      <section className="form-section"><h2>详细介绍</h2><Field><FieldLabel className="sr-only" htmlFor="app-description">Markdown 正文</FieldLabel><MarkdownField value={form.description_md} disabled={busy || uploading || referenceBusy} onChange={value => change('description_md',value)} /></Field></section>
      <section className="form-section"><h2>图标与截图</h2><FieldGroup>
        <div className="field-columns"><Field><FieldLabel htmlFor="image-role">图片用途</FieldLabel><NativeSelect id="image-role" value={imageRole} onChange={e => setImageRole(e.target.value as 'icon'|'screenshot')}><NativeSelectOption value="icon">图标</NativeSelectOption><NativeSelectOption value="screenshot">截图</NativeSelectOption></NativeSelect></Field><Field><FieldLabel htmlFor="image-rights">使用说明</FieldLabel><Input id="image-rights" value={rights} onChange={e => setRights(e.target.value)} placeholder="图片来源或授权说明" maxLength={2000} /></Field></div>
        <Field><FieldLabel htmlFor="image-upload"><Upload aria-hidden="true" />{uploading ? '正在上传…' : '上传图片'}</FieldLabel><Input id="image-upload" type="file" accept="image/png,image/jpeg,image/webp" disabled={uploading || busy} onChange={e => { upload(e.target.files?.[0]); e.target.value='' }} /></Field>
        <details className="media-library-disclosure"><summary>从图片库选择</summary><MediaLibrary key={mediaEpoch} selected={form.media.filter(m => m.role === imageRole).map(m => m.media_id)} onPick={item => attach(item, imageRole)} disabled={busy || uploading || referenceBusy} /></details>
      </FieldGroup><div className="attached-media">{form.media.map((ref,index) => <div className="media-ref" key={`${ref.media_id}-${ref.role}`}><div className="image-frame"><MediaPreview id={ref.media_id} alt={ref.alt_text} disabled={busy || uploading || referenceBusy} /><Button type="button" variant="outline" size="icon" aria-label={`移除图片 ${ref.media_id}`} onClick={() => change('media',form.media.filter((_,i) => i!==index))}><X /></Button></div><span className="muted">{ref.role==='icon'?'图标':'截图'}</span><Input aria-label={`图片 ${ref.media_id} 替代文本`} value={ref.alt_text} onChange={e => change('media',form.media.map((m,i) => i===index?{...m,alt_text:e.target.value}:m))} /></div>)}</div></section>
      {record ? <section className="form-section"><h2>版本与下载</h2><div className="button-row"><Button asChild variant="outline"><Link to={`/admin/sources?app_id=${record.id}`}>管理版本与文件</Link></Button>{record.visibility === 'published' ? <Button asChild variant="outline"><a href={`/apps/${record.slug}`} target="_blank" rel="noopener noreferrer">查看公开页面<ExternalLink data-icon="inline-end" /></a></Button> : null}</div></section> : null}
      <section className="form-section"><div className="section-header"><h2>上游仓库</h2>{record?.upstreams.length?<Button variant="outline" disabled={busy||uploading||(syncStates.length>0&&syncStates.every(s=>s.upstream_state==='withdrawn'))} onClick={synchronize}>同步版本</Button>:null}</div>{syncStates.length||syncUnavailable?<p className="muted" role="status">{syncUnavailable?'同步状态暂不可用':syncStates.every(s=>s.upstream_state==='withdrawn')?'上游已撤回':syncStates.some(s=>s.job_state==='running')?'正在同步版本':syncStates.some(s=>s.job_state==='failed')?'同步失败，可重新尝试':syncStates.some(s=>s.job_state==='retry_wait')?'等待重试':syncStates.some(s=>s.job_state==='pending')?'等待同步':'版本已同步'}</p>:null}{record?.upstreams.map(r => <a className="upstream-link" key={r.external_id} href={r.repository_url} target="_blank" rel="noopener noreferrer">{r.repository_url}<ExternalLink aria-hidden="true" /></a>)}<FieldGroup><Field><FieldLabel htmlFor="additional-upstream">关联 GitHub 仓库</FieldLabel><Input id="additional-upstream" type="url" value={upstream} onChange={e => setUpstream(e.target.value)} placeholder="https://github.com/owner/repo" /></Field><Button variant="outline" disabled={busy || uploading || referenceBusy || hasReferenceDrafts || !upstream} onClick={() => run(async () => { const a=await save(); const result=await api<AppRecord>(`/apps/${a.id}/upstreams`,mutation('POST',{ url:upstream,revision:a.revision })); accept(result.data); setSyncEpoch(v=>v+1); setUpstream('');setNotice('已关联仓库') })}>验证并关联</Button></FieldGroup></section>
    </div><aside className="editor-side" id="app-properties" tabIndex={-1}>
      <section className="form-section publish-section"><h2>发布</h2>{hasReferenceDrafts ? <p className="muted">请先添加或取消新增资料。</p> : null}<FieldGroup>{record?.visibility !== 'published' ? <><Field orientation="horizontal"><Checkbox id="reviewed" aria-required={true} checked={reviewed} onCheckedChange={v => setReviewed(v===true)} /><FieldLabel required htmlFor="reviewed">已审核内容与来源</FieldLabel></Field><Button disabled={busy || uploading || referenceBusy || hasReferenceDrafts || !reviewed || record?.visibility==='blocked'} onClick={publish}>发布软件</Button></> : <p className="muted">保存后立即更新公开内容</p>}{record?.visibility==='published' ? <Button variant="outline" disabled={busy || uploading || referenceBusy} onClick={() => state('hide')}>隐藏软件</Button> : null}{record ? <Button variant="outline" disabled={busy || uploading || referenceBusy} onClick={() => setShowReason(v => !v)}>{record.visibility==='blocked'?'解除下架':'安全下架'}</Button> : null}{showReason ? <><Field><FieldLabel required htmlFor="safety-reason">{record?.visibility==='blocked'?'复核说明':'下架原因'}</FieldLabel><Textarea id="safety-reason" aria-required={true} value={reason} onChange={e => setReason(e.target.value)} maxLength={2000} /></Field><Button variant="destructive" disabled={busy || uploading || referenceBusy || !reason.trim()} onClick={() => state(record?.visibility==='blocked'?'unblock':'block')}>{record?.visibility==='blocked'?'确认解除下架':'确认下架'}</Button></> : null}</FieldGroup></section>
      <section className="form-section"><FieldGroup>
        {(['categories', 'tags'] as const).map(kind => <ReferenceChoices onDraftChange={value => setReferenceDrafts(previous => ({ ...previous, [kind]:value }))} key={kind} kind={kind} items={refs[kind]} selected={form[kind === 'categories' ? 'category_ids' : 'tag_ids']} required={kind === 'categories' && publishRequired} status={refStates[kind]} disabled={busy || uploading} onToggle={(id, checked) => toggleIDs(kind === 'categories' ? 'category_ids' : 'tag_ids', id, checked)} onRefresh={() => refreshRefs(kind)} onPending={value => { setReferenceBusy(value); onPending(value) }} />)}
        <FieldSet><FieldLegend>支持平台</FieldLegend><div className="choices platform-choices">{systems.map(([value,label]) => <Field orientation="horizontal" key={value}><Checkbox id={`platform-${value}`} checked={form.platforms.includes(value)} onCheckedChange={v => change('platforms',v===true?[...form.platforms,value]:form.platforms.filter(p => p!==value))} /><FieldLabel htmlFor={`platform-${value}`}>{label}</FieldLabel></Field>)}</div></FieldSet>
        <Field orientation="horizontal"><Checkbox id="featured" checked={form.featured} onCheckedChange={v => change('featured',v===true)} /><FieldLabel htmlFor="featured">精选软件</FieldLabel></Field>
      </FieldGroup></section>
      <section className="form-section"><ReferenceChoices onDraftChange={value => setReferenceDrafts(previous => ({ ...previous, articles:value }))} kind="articles" items={refs.articles} selected={form.article_ids} status={refStates.articles} disabled={busy || uploading} onToggle={(id, checked) => toggleIDs('article_ids', id, checked)} onRefresh={() => refreshRefs('articles')} onPending={value => { setReferenceBusy(value); onPending(value) }} /></section>
      {record?.visibility==='draft'?<Button variant="destructive" disabled={busy} onClick={() => { if(window.confirm('确认删除这个草稿？')) run(async () => { await api(`/apps/${record.id}`,mutation('DELETE',{ revision:record.revision,confirmed:true }));onDeleted() }) }}><Trash2 data-icon="inline-start" />删除草稿</Button>:null}
    </aside></fieldset>
  </>
}
