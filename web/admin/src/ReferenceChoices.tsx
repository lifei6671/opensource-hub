import { useState } from 'react'
import { api, mutation } from './api'
import type { ReferenceKind, ReferenceStates } from './App'
import type { Article, Taxon } from './types'
import { ErrorNotice } from './OperationsShared'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Checkbox } from '@/components/ui/checkbox'
import { Field, FieldGroup, FieldLabel, FieldLegend, FieldSet } from '@/components/ui/field'

const labels = { categories:'分类', tags:'标签', articles:'关联文章' }

export function ReferenceChoices({ kind, items, selected, status, disabled, required, onToggle, onRefresh, onPending, onDraftChange }: {
  kind:ReferenceKind; items:(Taxon | Article)[]; selected:number[]; status:ReferenceStates[ReferenceKind]; disabled:boolean; required?:boolean;
  onToggle:(id:number, checked:boolean)=>void; onRefresh:()=>Promise<void>; onPending:(value:boolean)=>void;
  onDraftChange:(value:boolean)=>void;
}) {
  const [query, setQuery] = useState(''), [creating, setCreating] = useState(false)
  const [name, setName] = useState(''), [address, setAddress] = useState(''), [error, setError] = useState(''), [busy, setBusy] = useState(false)
  const label = labels[kind]
  const matches = items.filter(item => ('title' in item ? item.title : item.name).toLocaleLowerCase().includes(query.trim().toLocaleLowerCase()))

  async function create(event:React.SubmitEvent) {
    event.preventDefault(); setBusy(true); onPending(true); setError('')
    try {
      const payload = kind === 'articles' ? { title:name, url:address } : { name, slug:address, ...(kind === 'categories' ? { parent_id:null, sort_order:0 } : {}) }
      const result = await api<Taxon | Article>(`/${kind}`, mutation('POST', payload))
      onToggle(result.data.id, true)
      await onRefresh()
      setName(''); setAddress(''); setQuery(''); setCreating(false); onDraftChange(false)
    } catch (e) { setError((e as Error).message) }
    finally { setBusy(false); onPending(false) }
  }

  return <FieldSet className="reference-choices" aria-labelledby={`${kind}-legend`}>
    <FieldLegend><span id={`${kind}-legend`}>{label}{required ? <span className="required-indicator" aria-hidden="true">*</span> : null}</span>
      <Button className="reference-add" type="button" variant="ghost" size="sm" disabled={disabled || busy} aria-expanded={creating} onClick={() => { if (creating) { setName(''); setAddress(''); setError(''); onDraftChange(false) }; setCreating(value => !value) }}>{creating ? '取消新增' : '新增'}</Button>
    </FieldLegend>
    <Input aria-label={`查找${label}`} placeholder={`查找${label}`} value={query} disabled={disabled || busy} onChange={e => setQuery(e.target.value)} />
    {status.loading ? <p className="muted" role="status">正在加载{label}…</p> : null}
    {status.error ? <><ErrorNotice error={status.error} /><Button type="button" variant="outline" size="sm" disabled={status.loading || disabled} onClick={() => { void onRefresh() }}>重新加载{label}</Button></> : null}
    <div className="choices">{matches.map(item => <Field orientation="horizontal" key={item.id}>
      <Checkbox id={`${kind}-${item.id}`} disabled={disabled || busy} checked={selected.includes(item.id)} onCheckedChange={value => onToggle(item.id, value === true)} />
      <FieldLabel htmlFor={`${kind}-${item.id}`}>{'title' in item ? item.title : item.name}</FieldLabel>
    </Field>)}{!status.loading && !status.error && matches.length === 0 ? <span className="muted">{items.length ? '没有匹配项' : `暂无${label}`}</span> : null}</div>
    {creating ? <form className="reference-create" onSubmit={create}><FieldGroup>
      <Field><FieldLabel required htmlFor={`${kind}-new-name`}>{kind === 'articles' ? '文章标题' : '名称'}</FieldLabel><Input id={`${kind}-new-name`} required maxLength={kind === 'articles' ? 300 : 100} disabled={disabled || busy} value={name} onChange={e => { setName(e.target.value); onDraftChange(Boolean(e.target.value || address)) }} /></Field>
      <Field><FieldLabel required htmlFor={`${kind}-new-address`}>{kind === 'articles' ? '文章链接' : '地址标识'}</FieldLabel><Input id={`${kind}-new-address`} required type={kind === 'articles' ? 'url' : 'text'} pattern={kind === 'articles' ? undefined : '[a-z0-9]+(-[a-z0-9]+)*'} maxLength={kind === 'articles' ? 2000 : 100} disabled={disabled || busy} value={address} onChange={e => { setAddress(e.target.value); onDraftChange(Boolean(name || e.target.value)) }} /></Field>
      <ErrorNotice error={error} />
      <Button type="submit" variant="outline" disabled={disabled || busy} aria-busy={busy}>{busy ? '正在添加…' : '添加并选中'}</Button>
    </FieldGroup></form> : null}
  </FieldSet>
}
