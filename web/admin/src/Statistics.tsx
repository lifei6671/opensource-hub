import { useEffect, useState } from 'react'
import { positiveID, useAdminQuery } from './routing'
import { api } from './api'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Field, FieldLabel } from '@/components/ui/field'
import { AppSearch, ErrorNotice } from './OperationsShared'
import type { AppRecord } from './types'

interface Count { page_views: number; download_clicks: number }
interface Ranked extends Count { id: number; name: string }
interface Report extends Count { from: string; to: string; days: (Count & { date: string })[]; apps: Ranked[]; sources: Ranked[] }
const utcDate = (d: Date) => d.toISOString().slice(0, 10)
export function Statistics({ onApp }: { onApp: (id: number) => void }) {
  const {params,update}=useAdminQuery()
  const [defaults]=useState(()=>({from:utcDate(new Date(Date.now()-29*86400000)),to:utcDate(new Date())}))
  const from=params.get('from') ?? defaults.from, to=params.get('to') ?? defaults.to, appID=positiveID(params.get('app_id'))
  const setFrom=(value:string)=>update({from:value},true), setTo=(value:string)=>update({to:value},true)
  const [app, setApp] = useState<AppRecord | null>(null), [showPicker, setShowPicker] = useState(false), [epoch, setEpoch] = useState(0), [report, setReport] = useState<Report | null>(null), [error, setError] = useState(''), [loadedKey, setLoadedKey] = useState('')
  useEffect(()=>{if(!appID)return;const c=new AbortController();api<AppRecord>(`/apps/${appID}`,{signal:c.signal}).then(r=>setApp(r.data)).catch(e=>{if(e.name!=='AbortError')setError(e.message)});return()=>c.abort()},[appID])
  const currentApp=app?.id===appID?app:null
  const requestKey = `${from}/${to}/${appID ?? 0}/${epoch}`
  const loading = loadedKey !== requestKey
  useEffect(() => { const c = new AbortController(); api<Report>(`/stats?from=${from}&to=${to}${appID ? `&app_id=${appID}` : ''}`, { signal: c.signal }).then(r => { setReport(r.data); setError('') }).catch(e => { if (e.name !== 'AbortError') { setError(e.message); setReport(null) } }).finally(() => { if (!c.signal.aborted) setLoadedKey(requestKey) }); return () => c.abort() }, [from, to, appID, epoch, requestKey])
  const max = Math.max(1, ...(report?.days.map(d => Math.max(d.page_views, d.download_clicks)) ?? []))
  const points = (key: keyof Count) => report?.days.map((d, i) => `${20 + i / Math.max(1, report.days.length - 1) * 760},${170 - d[key] / max * 140}`).join(' ')
  return <><div className="stats-toolbar"><Field><FieldLabel htmlFor="stats-from">开始日期（UTC）</FieldLabel><Input id="stats-from" type="date" value={from} onChange={e => setFrom(e.target.value)} /></Field><Field><FieldLabel htmlFor="stats-to">结束日期（UTC）</FieldLabel><Input id="stats-to" type="date" value={to} onChange={e => setTo(e.target.value)} /></Field><Button variant="outline" onClick={() => setShowPicker(v => !v)}>{currentApp ? currentApp.name_zh || currentApp.name : '全部软件'}</Button>{appID ? <Button variant="outline" onClick={() => update({app_id:null})}>全站统计</Button> : null}<Button variant="outline" disabled={loading} onClick={() => setEpoch(v => v + 1)}>刷新</Button></div>{showPicker ? <AppSearch onPick={a => { update({app_id:a.id}); setShowPicker(false) }} /> : null}<ErrorNotice error={error} />{loading ? <p role="status">正在加载统计…</p> : null}{report && !loading ? <><div className="metric-grid"><Metric label={appID ? '软件页面访问' : '全站页面访问'} value={report.page_views} /><Metric label="下载链接点击" value={report.download_clicks} /></div><section className="form-section"><div className="section-header"><h2>访问与点击趋势</h2><span className="muted">UTC，最多 90 天，约 30 秒刷新入库</span></div><div className="chart-key"><span className="views-key">页面访问</span><span className="clicks-key">链接点击</span></div><p className="chart-scale">{max}</p><svg className="stats-chart" viewBox="0 0 800 200" role="img" aria-label="页面访问与下载链接点击趋势。逐日数据见下方表格。"><line x1="20" y1="170" x2="780" y2="170" /><polyline className="views-line" points={points('page_views')} /><polyline className="clicks-line" points={points('download_clicks')} /></svg><div className="chart-dates"><span>{report.from}</span><span>{report.to}</span></div><details><summary>逐日数据</summary><div className="table-wrap"><table><thead><tr><th>日期（UTC）</th><th>访问</th><th>点击</th></tr></thead><tbody>{report.days.map(d => <tr key={d.date}><td>{d.date}</td><td>{d.page_views}</td><td>{d.download_clicks}</td></tr>)}</tbody></table></div></details></section><div className="field-columns"><section><h2>软件排行</h2><table><thead><tr><th>软件</th><th>访问</th><th>点击</th></tr></thead><tbody>{report.apps.map(a => <tr key={a.id}><td><button className="record-link" onClick={() => onApp(a.id)}>{a.name}</button></td><td>{a.page_views}</td><td>{a.download_clicks}</td></tr>)}</tbody></table></section><section><h2>来源点击</h2><table><thead><tr><th>来源与文件</th><th>点击</th></tr></thead><tbody>{report.sources.map(s => <tr key={s.id}><td>{s.name}</td><td>{s.download_clicks}</td></tr>)}</tbody></table></section></div><p className="muted ops-section">点击记录表示打开下载链接，不代表文件下载完成。统计允许少量丢失，不记录访问者身份。</p></> : null}</>
}
export function Metric({ label, value }: { label: string; value: string | number }) { return <div className="metric"><span>{label}</span><strong>{value}</strong></div> }
