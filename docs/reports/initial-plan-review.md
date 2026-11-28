# 初始技术方案审查归档

本报告针对2026-11-27版的五份初始技术文档，保留当时的核实结果、建议与待澄清项。它是历史输入资料，不代表当前实现仍存在所列缺陷，也不替代后续产品决定、专项验收或上线门槛。当前约定以本目录的架构、实施文档和开发进度为准。

来源：本机 `.workbudyy/opensource-hub-技术方案审查报告.md`。下文保留原报告正文，未将其中的建议作为本轮开发任务。

审查对象：`opensource-hub/docs` 下 5 份文档（architecture / implementation / deployment-and-recovery / delivery-plan / README，2026-11-27 版本）
审查方式：文档自洽性审查 + 外部事实核对（SQLite 约束语义本地实验、Litestream 官方配置参考、GitHub REST API 官方限额）
分级说明：P0–P3 为本报告的审查严重度，与 delivery-plan.md 中 P0–P2 交付阶段编号无关。

---

## 一、结论摘要

方案整体成熟度高于典型个人项目：幂等键、任务租约、启动/恢复状态机、内容寻址、信任边界等关键机制设计正确。未发现需要推翻重来的架构级错误。

问题集中在四类：
1. 一处 SQLite 约束语义与文档要求相悖，会静默产生脏统计数据（P0）；
2. 量化参数停留在"原则正确"，缺配额预算与资源上限推算，规模上来后集中暴露（P1/P2）；
3. 若干安全与正确性决策被"或 / 实施时决定"悬置到实现期（P2）；
4. 目标读者的大陆网络现实与下载源设计之间存在产品级张力，目前仅以监测应对（P2）。

---

## 二、已核实的证据（本报告的判断基线）

| 核实项 | 结论 | 来源 |
| --- | --- | --- |
| SQLite UNIQUE 约束对 NULL 的语义 | NULL 互不相等，含 NULL 维度的元组可重复插入，普通 UNIQUE 拦不住 | 本地 sqlite3 实验复现 |
| COALESCE 表达式唯一索引 / 哨兵值 NOT NULL | 两种修复方案均实测可阻止重复 | 同上 |
| GitHub REST API 认证配额 | 5,000 请求/小时（core），次要限制 ≤100 并发、≤900 points/分钟 | GitHub 官方文档 |
| Litestream 0.5.x 配置字段真实性 | deployment-and-recovery.md 示例中的全部字段（`addr`、`snapshot.*`、`l0-retention`、`validation.interval`、`shutdown-sync-timeout`、`sync-interval`、`auto-recover`、S3 四字段）均真实存在 | litestream.io/reference/config |
| 上述字段的版本门槛 | l0-retention ≥ 0.5.3；shutdown-sync-timeout ≥ 0.5.6；validation.interval 与 auto-recover ≥ 0.5.7 | 同上 |
| 条件请求 304 是否计入配额 | 本次核对未完成，标记「待查」；P1-1 的结论不依赖此项 | — |

---

## 三、问题清单

### P0 — 正确性缺陷（静默出错，必须修）

**P0-1 daily_stats 联合唯一约束对 NULL 维度失效**
- 位置：architecture.md L140（`daily_stats | … 联合唯一，NULL 维度不得导致重复累计`）
- 事实：SQLite 的 UNIQUE 约束视 NULL 互不相等。实测同一 `(date, NULL, 1, 'view')` 可无限重复插入。文档一边写"联合唯一"一边要求"NULL 维度不得导致重复累计"，二者在 SQLite 语义下不相容。
- 影响：站点/页面级统计（app_id/source_id 为 NULL 的维度）重复累计，点击趋势虚增；该缺陷无报错、只产生脏数据，测试矩阵（delivery-plan.md L34 "SQLite" 行）若不专门构造 NULL 维度用例会直接漏过。
- 修复（二选一，均已实测有效）：
  1. 维度列 `NOT NULL DEFAULT 0`，用哨兵值 0 表示"全站/整站"维度，冲突目标明确；
  2. 表达式唯一索引 `UNIQUE(date, COALESCE(app_id,0), COALESCE(source_id,0), metric)`。
  同时把"source_id（站点/页面统计需明确独立维度）"这句含糊口径写死为维度枚举，UPSERT 显式指定冲突列。

### P1 — 高风险（在既定规模/威胁下必然暴露）

**P1-1 GitHub 同步配额缺少预算模型，默认限速高于可持续上限**
- 位置：implementation.md L26（"并发 2、请求限速每秒 2（可配置）"）、delivery-plan.md L43（5000 软件 / 10 万安装包压测集）
- 事实：认证配额 5,000 请求/小时 ≈ 1.39 req/s。默认 2 req/s = 7,200/小时，满负荷 42 分钟耗尽配额，随后全站同步 403 直到配额重置。已有的 Retry-After 退避（implementation.md L26）能止血，但补不上预算缺口。
- 量化：全量核对（每 7 天一轮）按每库均 3 请求估，5000 库 ≈ 15,000 请求/轮 ≈ 3 小时配额；首次导入同量级。二者都需要显式匀速铺开（均摊 0.025 req/s）而非突发。
- 说明：测试矩阵已含"限额"场景（delivery-plan.md L28），缺的是参数预算而非测试盲区。若 304 条件请求不计配额（「待查」），稳态轮询压力大幅下降，但导入与全量核对窗口的结论不变。
- 修复：增加"配额预算"小节（全量核对摊开时长、导入队列速率、X-RateLimit-* 余量告警线）；默认限速下调至 ≤1.1 req/s（预留 20% 余量）；导入与常规同步共用一个令牌桶。

**P1-2 管理员信任根缺抗钓鱼因子，与站点核心价值不匹配**
- 位置：implementation.md L98（Argon2id + 会话 + "可选择 Cloudflare Access 作为第二层保护"）、L55–L57（来源 URL 可配置、302 跳转）
- 分析：本站的全部价值是"可信下载来源"。管理员凭据失窃 = 可批量把 asset_sources.url 替换为恶意链接，危害直接传导给公众号读者（供应链式风险）。登录限流、CSRF、会话撤销都是口令失窃后的减损手段，不是预防手段；Cloudflare Access 标注为"可选择"，等于默认无第二因子。
- 修复：单管理员场景下强制 TOTP 或 WebAuthn（成本极低）；download_providers / asset_sources 的 URL 变更强制二次确认 + 审计 diff；审计记录对 URL 变更保留前后值。
- 标注：口令失窃途径未做威胁建模，属文档盲区（疑似），但缺口本身确定。

**P1-3 乐观锁选型（updated_at 秒粒度）无法兑现"防并发覆盖"**
- 位置：implementation.md L92（"编辑采用 updated_at 版本号或 revision 防止并发覆盖"）
- 分析：updated_at 精度为秒（architecture.md L116 时间字段为 UTC Unix 秒），同一秒内的两次编辑互不可见，冲突检测失效；且 updated_at 会被任意字段变更刷新，语义混杂。测试矩阵的"编辑冲突"（delivery-plan.md L33）若不构造同秒双写，测不出该问题。
- 修复：收敛为独立 `revision` 整型列（每次写 +1），PATCH 携带 revision，冲突返回 409；删掉"或"。

**P1-4 恢复窗口内的撤回/下架决定会丢失，人工复核无数据支撑**
- 位置：architecture.md L151、deployment-and-recovery.md L78（"恢复后先核对撤回、下架、来源审核状态"）
- 分析：文档已识别该风险（值得肯定），但对策强度不足：audit_logs 在主库内，随旧快照一起回退，丢失窗口的撤回决定无法重建，复核依赖记忆。恢复到 T-2 天快照后，T-2→T 之间下架的恶意来源会重新上线。
- 修复：安全/撤回/停用类审计写入独立于主库的追加日志（R2 独立对象 append-only JSONL 或第二 SQLite 单独复制），恢复后自动重放。每天事件个位数，成本极低。

### P2 — 重要缺口（参数缺失或决策悬置）

**P2-1 图片处理内存预算与 2 GiB 单机不匹配**
- 位置：implementation.md L63（"像素（默认 40 MP）"）、deployment-and-recovery.md L5（2 vCPU / 2 GiB）
- 推算：40 MP RGBA 解码 ≈ 153 MiB/张，加转换中间缓冲峰值可能翻倍；同一台机器还跑 app + litestream + caddy。并发两张大图上传即有 OOM 风险（推算，随实现细节浮动，方向确定）。
- 修复：解码前用 DecodeConfig 预检尺寸、超限即拒；像素上限下调（如 16–24 MP）；转换并发闸门（信号量 1）；容器 memory limit + 明确拒绝行为而非被 OOM-kill。

**P2-2 多处"或 / 实施时决定"悬置了安全与正确性决策**
- 位置：implementation.md L73（"禁用原始 HTML 或通过严格白名单净化"）、L92（P1-3）、architecture.md L151（"实施时增加 upstream_state / visibility"，但 §7 表定义中无此两列）
- 分析：渲染策略与并发控制不该是二选一；§8"公开状态是两者交集"在 §7 数据模型里没有落点。
- 修复：渲染定为"禁用原始 HTML + 白名单净化"双保险（如 bluemonday）；upstream_state / visibility 补进 apps 表定义或索引说明。

**P2-3 Litestream 示例配置含版本门槛字段，未标注最低版本**
- 位置：deployment-and-recovery.md L30–L57
- 事实：字段全部真实（见核实表），这点文档准确。但示例整体要求 ≥ 0.5.7（validation.interval、auto-recover 的引入版本）；文档只说"固定经验证的具体 0.5.x 版本"，若锁到 0.5.3–0.5.6，字段会被拒绝或静默失效（取决于 YAML 解码严格性，疑似需按锁定版本实测）。
- 修复：写明"示例要求 Litestream ≥ 0.5.7"，交付物增加"锁定版本 + 字段生效清单"。

**P2-4 大陆访问现实与下载源设计之间存在产品级张力**
- 位置：architecture.md L5（服务公众号读者）、L54（"CDN 和海外部署不保证中国大陆稳定性"）、implementation.md L55（"不实现通用跨境文件转发"）、L59（"服务端检测不能代表大陆用户可用性"）
- 分析（推断，标注为推断）：目标读者在大陆，主下载路径指向 GitHub/海外来源，实际运营中多数用户大概率流向 external/mirror 第三方来源——即信任模型最弱的一环成为主路径。文档把第三方来源定位为辅助，但产品现实可能相反。
- 修复：增设"大陆可用性策略"小节：作者授权镜像作为一等 source 类型并留痕授权依据（authorization_note 字段已有）；详情页来源按可用性排序而非固定官方优先；首周监测结论（deployment-and-recovery.md L155 已要求）回写到推荐策略。

**P2-5 全量核对的事务粒度未规定，可能触发写锁超时**
- 位置：implementation.md L30（每 7 天全量核对）、deployment-and-recovery.md L11（"写事务短小"、busy_timeout=5000）
- 分析：5000 库全量核对若大批次单事务提交，写锁持有可能超过 5s 触发 SQLITE_BUSY 与重试风暴。"写事务短小"是原则，无批次参数（疑似，取决于实现，规范缺参数是确定的）。
- 修复：规定按上游分批提交（如单事务 ≤1s 写入量），测试矩阵补"长批量写入不阻塞统计写入"。

### P3 — 提示项

- `app_media` 无 UNIQUE(app_id, media_id, role)（architecture.md L135）→ 同图可重复关联。
- 管理 API 无版本前缀（`/api/admin` vs 公共 `/api/v1`，implementation.md L92）→ 后续接入 MCP/外部写入时补版本成本更高。
- 中文分词未选型（architecture.md L27）→ 词典型（CGO + 词典维护）与 bigram 在 5000 库规模差异显著；建议首版 bigram（主观建议）。
- Caddy + Cloudflare Full(strict) 的证书模式未定（deployment-and-recovery.md L5）→ 自动 TLS 与 Origin Cert 二选一，配错全站 52x；建议列入部署检查项。
- 边缘缓存清除机制未指明（implementation.md L102）→ 需要 CF API Token 与 cache.purge 权限，配置清单（deployment-and-recovery.md L137–L149）无对应变量。

---

## 四、审查中确认无问题的关键设计（简列）

- 启动/恢复状态机："R2 故障不视为空桶"、双写防护、generation 隔离（deployment-and-recovery.md L67–L78）——个人项目最常见的翻车点，此处处理到位。
- 幂等键使用平台侧数字 ID 而非 tag/文件名；任务租约 + 随机令牌防过期写者（implementation.md L13、L26）。
- 图片内容寻址 + 45 天宽限期 > 30 天快照恢复窗口（implementation.md L67）——跨文档一致性良好。
- digest 只用上游可信摘要、缺失则显示未提供（implementation.md L59）——克制且正确。
- 测试矩阵覆盖 SSRF（DNS 重绑定/IPv6/重定向）、WAL 增长、恢复双写（delivery-plan.md L22–L39），高于个人项目常见水平。
- Litestream 配置示例字段真实性经核对全部成立。

---

## 五、整体评估

不存在颠覆性架构错误，无需推翻重来。文档的风险意识很强（大量"须实测""不承诺""不假定"的表述是优点而非缺陷），但把风险写下来不等于给出对策——P1-4 与 P2-2 就属于"识别了风险、对策强度不足或留白"。修完 1 个 P0 与 4 个 P1 后具备开工条件；P2 建议在对应阶段开工前收敛，其中 P2-2（决策留白）越晚收敛返工成本越高。

## 六、优先修复清单

| 顺序 | 事项 | 级别 | 主要落点 |
| --- | --- | --- | --- |
| 1 | daily_stats 维度口径 + 哨兵值/表达式唯一索引 | P0 | architecture.md §7 + 迁移 |
| 2 | 管理员第二因子 + 来源 URL 变更强审计 | P1 | implementation.md §8 |
| 3 | 乐观锁改 revision（含同秒并发测试） | P1 | implementation.md §7 |
| 4 | 撤回/停用事件独立追加日志，恢复后可重放 | P1 | architecture.md §8 + 运维手册 |
| 5 | GitHub 配额预算小节 + 默认限速下调 | P1 | implementation.md §2.1 |
| 6 | 图片像素/内存上限与并发闸门 | P2 | implementation.md §5 |
| 7 | 收敛渲染/乐观锁两处"或"，补 upstream_state/visibility | P2 | architecture.md §7 / implementation.md |
| 8 | Litestream 示例标注最低版本 ≥ 0.5.7 | P2 | deployment-and-recovery.md §4 |

## 七、影响优先级的待澄清问题

1. delivery-plan.md L43 的"5000 个软件"是真实目标收录量，还是仅为压测造数？——决定 P1-1 是真实缺口还是纯压测参数问题。
2. 目标读者是否以大陆为主，是否接受"主下载路径走作者授权第三方镜像"？——决定 P2-4 的优先级与产品形态。
3. 管理员是否接受强制 TOTP（或已有 Cloudflare Access 全站前置）？——决定 P1-2 能否降级。
