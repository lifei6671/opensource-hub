import { useEffect, useState } from 'react'
import { usePaged, healthLabel, timeLabel } from './operations'
import { api } from './api'
import { Button } from '@/components/ui/button'
import { ErrorNotice, Pager } from './OperationsShared'
import { Metric } from './Statistics'

interface Health {
  database:string; schema_version:number; wal_bytes:number; go_heap_bytes:number;
  apps:Record<string, number>; downloads_open:boolean; operations_state_valid:boolean; source_health_checks_enabled:boolean;
  media:{ configured:boolean; puts:number; errors:number; last_success_at:string | null; last_failure_at:string | null };
  github?:{ requests:number; not_modified:number; errors:number; limit:number; remaining:number; reset:string };
  queue?:{ pending:number; running:number; retry_wait:number; failed:number };
}
interface Receipt { last_success_at:string | null; succeeded:boolean; in_progress?:boolean }
interface Backup {
  replication:{ status:string; values:Record<string, number> };
  snapshot:Receipt | null; restore_check:Receipt | null;
  security_events:{ pending:number; unmatched_restrictions:number }; replay_complete:boolean;
}
interface Job { id:number; upstream_id:number; kind:string; state:string; next_run_at:string; last_error:string; request_count:number }
interface Audit { id:number; action:string; entity_type:string; entity_id:string; summary:string; before_json:string; after_json:string; created_at:string }
const jobLabels:Record<string, string> = { pending:'等待同步', running:'正在运行', retry_wait:'等待重试', success:'成功', failed:'失败' }
const receiptLabel = (receipt:Receipt | null) => !receipt ? '无记录' : receipt.in_progress ? '执行中' : receipt.succeeded ? '成功' : '失败'

export function Runtime() {
  const [health, setHealth] = useState<Health | null>(null), [backup, setBackup] = useState<Backup | null>(null)
  const [error, setError] = useState(''), [epoch, setEpoch] = useState(0)
  const jobs = usePaged<Job>('/jobs', epoch, 'jobs_page'), audit = usePaged<Audit>('/audit-logs', epoch, 'audit_page')
  useEffect(() => {
    const controller = new AbortController()
    void Promise.all([api<Health>('/system/health', { signal:controller.signal }), api<Backup>('/system/backup', { signal:controller.signal })])
      .then(([h, b]) => { setHealth(h.data); setBackup(b.data); setError('') })
      .catch(e => { if (e.name !== 'AbortError') { setError(e.message); setHealth(null); setBackup(null) } })
    return () => controller.abort()
  }, [epoch])
  const value = (key:string) => backup?.replication.values[key] ?? '未知'
  return <>
    <div className="section-toolbar"><Button variant="outline" onClick={() => setEpoch(value => value + 1)}>刷新运行状态</Button></div>
    <ErrorNotice error={error} />
    {!health && !error ? <p role="status">正在加载运行状态…</p> : null}
    {health ? <>
      <div className="metric-grid">
        <Metric label="已发布软件" value={health.apps.published} />
        <Metric label="草稿" value={health.apps.draft} />
        <Metric label="已下架" value={health.apps.blocked} />
      </div>
      <section className="form-section"><h2>服务状态</h2><dl className="runtime-facts">
        <div><dt>下载入口</dt><dd>{health.downloads_open ? '已开启' : '已关闭'}</dd></div>
        <div><dt>同步失败</dt><dd>{health.queue?.failed ?? '未知'}</dd></div>
        <div><dt>等待重试</dt><dd>{health.queue?.retry_wait ?? '未知'}</dd></div>
        <div><dt>最近备份验证</dt><dd>{backup ? receiptLabel(backup.restore_check) : '未知'}<span className="record-description">最近成功：{timeLabel(backup?.restore_check?.last_success_at)}</span></dd></div>
      </dl></section>
    </> : null}
    <section className="form-section"><h2>同步任务</h2><ErrorNotice error={jobs.error} />
      <div className="table-wrap"><table><thead><tr><th>任务 / 上游</th><th>状态</th><th>请求</th><th>下次执行</th><th>错误</th></tr></thead><tbody>
        {jobs.items.map(job => <tr key={job.id}><td>#{job.id} / #{job.upstream_id}<span className="record-description">{job.kind === 'releases' ? '版本同步' : '仓库信息'}</span></td><td>{jobLabels[job.state]}</td><td>{job.request_count}</td><td>{timeLabel(job.next_run_at)}</td><td className="muted">{job.last_error || '—'}</td></tr>)}
      </tbody></table></div><Pager page={jobs.page.page} total={jobs.page.total} onPage={page => jobs.setPage(previous => ({ ...previous, page }))} />
    </section>
    {health ? <details className="form-section runtime-details"><summary>技术诊断</summary>
      <dl className="runtime-facts">
        <div><dt>数据库版本</dt><dd>{health.schema_version}</dd></div>
        <div><dt>SQLite WAL</dt><dd>{(health.wal_bytes / 1048576).toFixed(2)} MiB</dd></div>
        <div><dt>Go 堆内存</dt><dd>{(health.go_heap_bytes / 1048576).toFixed(1)} MiB</dd></div>
        <div><dt>实例状态</dt><dd>{health.operations_state_valid ? '一致' : '异常'}</dd></div>
        <div><dt>来源自动检测</dt><dd>{health.source_health_checks_enabled ? '已开启' : '未开启'}</dd></div>
        <div><dt>GitHub 配额</dt><dd>{health.github && health.github.limit > 0 ? `${health.github.remaining} / ${health.github.limit}` : '尚未获得配额数据'}</dd></div>
        <div><dt>配额重置</dt><dd>{health.github && health.github.limit > 0 ? timeLabel(health.github.reset) : '未知'}</dd></div>
        <div><dt>请求 / 304 / 错误</dt><dd>{health.github ? `${health.github.requests} / ${health.github.not_modified} / ${health.github.errors}` : '未知'}</dd></div>
        <div><dt>排队 / 运行 / 重试 / 失败</dt><dd>{health.queue ? `${health.queue.pending} / ${health.queue.running} / ${health.queue.retry_wait} / ${health.queue.failed}` : '未知'}</dd></div>
      </dl>
      <h2>图片存储</h2><dl className="runtime-facts">
        <div><dt>R2 配置</dt><dd>{health.media.configured ? '已配置' : '未配置'}</dd></div>
        <div><dt>本进程写入 / 错误</dt><dd>{health.media.puts} / {health.media.errors}</dd></div>
        <div><dt>最近成功</dt><dd>{timeLabel(health.media.last_success_at)}</dd></div>
        <div><dt>最近失败</dt><dd>{timeLabel(health.media.last_failure_at)}</dd></div>
      </dl>
    </details> : null}
    {backup ? <details className="form-section runtime-details"><summary>备份与恢复详情</summary><dl className="runtime-facts">
      <div><dt>Litestream 指标</dt><dd>{healthLabel[backup.replication.status]}</dd></div>
      <div><dt>远端复制延迟</dt><dd>未知（0.5.18 未导出）</dd></div>
      <div><dt>本地 TXID</dt><dd>{value('litestream_txid')}</dd></div>
      <div><dt>同步次数 / 累计错误</dt><dd>{value('litestream_sync_count')} / {value('litestream_sync_error_count')}</dd></div>
      <div><dt>磁盘已满</dt><dd>{value('litestream_disk_full') === 0 ? '否' : value('litestream_disk_full') === 1 ? '是' : '未知'}</dd></div>
      <div><dt>最近独立快照上传</dt><dd>{timeLabel(backup.snapshot?.last_success_at)}</dd></div>
      <div><dt>最近快照验证成功</dt><dd>{timeLabel(backup.restore_check?.last_success_at)}</dd></div>
      <div><dt>最近快照任务</dt><dd>{receiptLabel(backup.snapshot)}</dd></div>
      <div><dt>最近验证任务</dt><dd>{receiptLabel(backup.restore_check)}</dd></div>
      <div><dt>安全事件待上传</dt><dd>{backup.security_events.pending}</dd></div>
      <div><dt>未匹配限制</dt><dd>{backup.security_events.unmatched_restrictions}</dd></div>
      <div><dt>安全事件重放</dt><dd>{backup.replay_complete ? '已完成' : '未完成'}</dd></div>
    </dl><p className="muted">恢复能力以独立校验和灾备演练记录为准。</p></details> : null}
    <details className="runtime-details"><summary>安全与操作审计</summary><ErrorNotice error={audit.error} />
      <div className="table-wrap"><table><thead><tr><th>时间 / 操作</th><th>对象</th><th>详情</th></tr></thead><tbody>
        {audit.items.map(item => <tr key={item.id}><td>{timeLabel(item.created_at)}<span className="record-description">{item.action}</span></td><td>{item.entity_type} #{item.entity_id}</td><td><details><summary>变更记录</summary><p>{item.summary}</p><pre>{item.before_json}</pre><pre>{item.after_json}</pre></details></td></tr>)}
      </tbody></table></div><Pager page={audit.page.page} total={audit.page.total} onPage={page => audit.setPage(previous => ({ ...previous, page }))} />
    </details>
  </>
}
