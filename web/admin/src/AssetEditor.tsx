import { useEffect, useState } from 'react'
import { api, mutation } from './api'
import { ErrorNotice } from './OperationsShared'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { Field, FieldGroup, FieldLabel } from '@/components/ui/field'

interface Asset {
  id:number; revision:number; filename:string; platform:string; architecture:string;
  format:string; package_type:string; recommended:boolean; visibility:string; upstream_state:string;
}
const platforms = [['windows','Windows'],['macos','macOS'],['linux','Linux'],['android','Android'],['ios','iOS'],['web','Web'],['unknown','未知平台']]
const architectures = [['x64','x64'],['arm64','arm64'],['x86','x86'],['armv7','armv7'],['universal','通用'],['unknown','未知架构']]
const packages = [['installer','安装版'],['portable','便携版'],['archive','压缩包'],['source','源码'],['checksum','校验文件'],['signature','签名'],['debug','调试文件'],['other','其他']]

export function AssetEditor({ id, onDirty, onPending, onBack }: { id:number; onDirty:(value:boolean)=>void; onPending:(value:boolean)=>void; onBack:()=>void }) {
  const [asset, setAsset] = useState<Asset | null>(null)
  const [error, setError] = useState(''), [notice, setNotice] = useState(''), [busy, setBusy] = useState(false)
  const [epoch, setEpoch] = useState(0)
  useEffect(() => {
    const controller = new AbortController()
    api<Asset>(`/assets/${id}`, { signal:controller.signal })
      .then(result => { setAsset(result.data); setError('') })
      .catch(e => { if (e.name !== 'AbortError') setError(e.message) })
    return () => controller.abort()
  }, [id, epoch])
  function change(key:'platform' | 'architecture' | 'format' | 'package_type' | 'recommended', value:string | boolean) {
    setAsset(previous => previous ? { ...previous, [key]:value, ...(key === 'package_type' && ['source','checksum','signature','debug'].includes(String(value)) ? { recommended:false } : {}) } : null)
    onDirty(true); setNotice('')
  }
  async function save(event:React.SubmitEvent) {
    event.preventDefault()
    if (!asset) return
    setBusy(true); onPending(true); setError(''); setNotice('')
    try {
      const { revision, platform, architecture, format, package_type, recommended } = asset
      const result = await api<Asset>(`/assets/${id}`, mutation('PATCH', { revision, platform, architecture, format, package_type, recommended }))
      setAsset(result.data); onDirty(false); setNotice('文件分类已保存')
    } catch (e) { setError((e as Error).message) }
    finally { setBusy(false); onPending(false) }
  }
  return <section className="form-section asset-editor">
    <div className="section-header"><h2>文件分类</h2><Button variant="outline" disabled={busy} onClick={onBack}>返回来源列表</Button></div>
    <ErrorNotice error={error} />
    {asset ? <form onSubmit={save}><fieldset disabled={busy}><FieldGroup>
      <p className="asset-editor-filename">{asset.filename}</p>
      <Field><FieldLabel htmlFor="asset-platform">平台</FieldLabel><NativeSelect id="asset-platform" value={asset.platform} onChange={e => change('platform', e.target.value)}>{platforms.map(([value,label]) => <NativeSelectOption key={value} value={value}>{label}</NativeSelectOption>)}</NativeSelect></Field>
      <Field><FieldLabel htmlFor="asset-architecture">架构</FieldLabel><NativeSelect id="asset-architecture" value={asset.architecture} onChange={e => change('architecture', e.target.value)}>{architectures.map(([value,label]) => <NativeSelectOption key={value} value={value}>{label}</NativeSelectOption>)}</NativeSelect></Field>
      <Field><FieldLabel htmlFor="asset-package">文件用途</FieldLabel><NativeSelect id="asset-package" value={asset.package_type} onChange={e => change('package_type', e.target.value)}>{packages.map(([value,label]) => <NativeSelectOption key={value} value={value}>{label}</NativeSelectOption>)}</NativeSelect></Field>
      <Field><FieldLabel htmlFor="asset-format">文件格式</FieldLabel><Input id="asset-format" maxLength={30} value={asset.format} onChange={e => change('format', e.target.value)} /></Field>
      <Field orientation="horizontal"><Checkbox id="asset-recommended" checked={asset.recommended} disabled={asset.visibility !== 'published' || asset.upstream_state !== 'active' || ['source','checksum','signature','debug'].includes(asset.package_type)} onCheckedChange={value => change('recommended', value === true)} /><FieldLabel htmlFor="asset-recommended">推荐下载文件</FieldLabel></Field>
      <Button type="submit" aria-busy={busy}>{busy ? '正在保存…' : '保存文件分类'}</Button>
      {notice ? <p className="notice" role="status">{notice}</p> : null}
    </FieldGroup></fieldset></form> : error ? <Button variant="outline" onClick={() => setEpoch(value => value + 1)}>重新加载文件</Button> : <p role="status">正在加载文件…</p>}
  </section>
}
