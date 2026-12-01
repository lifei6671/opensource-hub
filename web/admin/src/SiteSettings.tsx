import { useEffect, useState } from 'react'
import { api, mutation } from './api'
import { ErrorNotice } from './OperationsShared'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Field, FieldGroup, FieldLabel } from '@/components/ui/field'

interface Contact { revision:number; contact_label:string; contact_url:string }

export function SiteSettings({ onDirty, onPending }: { onDirty:(value:boolean)=>void; onPending:(value:boolean)=>void }) {
  const [contact, setContact] = useState<Contact | null>(null)
  const [error, setError] = useState(''), [busy, setBusy] = useState(false), [notice, setNotice] = useState('')
  const [epoch, setEpoch] = useState(0)
  useEffect(() => {
    const controller = new AbortController()
    api<Contact>('/site-settings', { signal:controller.signal })
      .then(result => { setContact(result.data); setError('') })
      .catch(e => { if (e.name !== 'AbortError') setError(e.message) })
    return () => controller.abort()
  }, [epoch])

  async function save(event:React.SubmitEvent) {
    event.preventDefault()
    if (!contact) return
    setBusy(true); onPending(true); setError(''); setNotice('')
    try {
      const result = await api<Contact>('/site-settings', mutation('PATCH', contact))
      setContact(result.data); onDirty(false); setNotice('联系渠道已保存')
    } catch (e) { setError((e as Error).message) }
    finally { setBusy(false); onPending(false) }
  }

  return <section className="form-section site-settings">
    <h2>反馈与投诉</h2>
    <ErrorNotice error={error} />
    {contact ? <form onSubmit={save}><fieldset disabled={busy}><FieldGroup>
      <Field><FieldLabel required htmlFor="contact-label">入口名称</FieldLabel><Input id="contact-label" required maxLength={40} value={contact.contact_label} onChange={e => { setContact({ ...contact, contact_label:e.target.value }); onDirty(true); setNotice('') }} /></Field>
      <Field><FieldLabel htmlFor="contact-url">联系地址</FieldLabel><Input id="contact-url" value={contact.contact_url} placeholder="mailto:help@example.com 或 HTTPS 联系页面" onChange={e => { setContact({ ...contact, contact_url:e.target.value }); onDirty(true); setNotice('') }} /></Field>
      <Button type="submit" aria-busy={busy}>{busy ? '正在保存…' : '保存联系渠道'}</Button>
      {notice ? <p className="notice" role="status">{notice}</p> : null}
    </FieldGroup></fieldset></form> : error ? <Button variant="outline" onClick={() => setEpoch(value => value + 1)}>重新加载设置</Button> : <p role="status">正在加载设置…</p>}
  </section>
}
