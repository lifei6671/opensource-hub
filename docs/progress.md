# 开发进度

## 当前范围

2026-11-27 开始 P0，已完整阅读 docs 下 README、architecture、implementation、deployment-and-recovery、delivery-plan。按 P0 基础 → P0 备份 → P1 内容 → P1 同步 → P1 前台 → P2 运营及上线推进。本次仅实施和验收 P0，不部署生产。

原有 docs、IDE 配置及本地测试凭证属于输入资料，保留现状。生产凭证不进入构建上下文、示例或日志。

## P0 实施状态

- [x] Go 1.27.1、Gin、Zap、GORM 与 mattn/go-sqlite3，go.mod/go.sum 固定依赖。
- [x] Goose 初始 SQL：业务状态、外键、统计联合主键、图片关系及 FTS5 约束。
- [x] SQLite WAL、FULL、5000ms busy_timeout，读池 4、写池 1；正常启动拒绝缺库及迁移不匹配。
- [x] GoJieba 固定词典、生命周期及互斥分词；恢复索引重建。
- [x] R2 SDK、不可变对象及重复内容校验；图片哈希键及 CDN URL 组合。
- [x] Online Backup API 快照、本地压缩导出、manifest、双哈希及独立恢复检查。
- [x] init/restore 门禁、实例标识、远端前缀所有权及本机写入互斥。
- [x] 限制性安全事件事务、outbox、重试、稳定标识重放及未匹配事件保留。
- [x] 恢复关闭下载、清会话、回收租约、重建搜索；独立运维状态及人工开启。
- [x] 真实 R2 测试桶：图片写入/读回、只读凭证、快照上传及远端下载校验、旧库事件重放与历史图片引用。
- [x] Litestream 0.5.18 字段实测、持续复制、初始/增量恢复及强杀后恢复。
- [x] Docker 构建、非 root/只读启动、本地命名卷 CLI 初始化、导出与恢复校验。
- [x] 完整测试、race、vet、三个独立分区审查。
- [x] 最终集成审查及覆盖新鲜度确认；P0 对应验收完成，未部署生产。

## 已执行验证

| 检查 | 状态 | 结果 |
| --- | --- | --- |
| `go test -tags sqlite_fts5 ./internal/database ./internal/backup ./internal/search` | 通过 | 迁移、约束、PRAGMA、并发读写、快照损坏拒绝、词典及索引 |
| `go test -tags sqlite_fts5 ./internal/security ./internal/ops ./internal/web` | 通过 | 远端失败本地封禁、补传、重放、稳定标识、门禁和健康检查 |
| 基础分区独立只读审查 | 通过 | 无 P0/P1；不支持 schema 回滚已改为明确失败，增量复核通过 |

### 最终验证（2026-11-27）

| 检查 | 状态 | 结果 |
| --- | --- | --- |
| `go test -tags sqlite_fts5 ./...` | 通过 | Windows 全量测试；真实外部测试未显式配置时跳过 |
| `go test -race -tags sqlite_fts5 ./...` | 通过 | 数据库并发、分词互斥、安全事件、恢复、HTTP；修复后针对 ops/security/cmd/ops 再验证通过 |
| `go vet -tags sqlite_fts5 ./...` | 通过 | 静态检查；修复后对应包再次通过 |
| `docker build -f deployments/Dockerfile -t opensource-hub:p0 .` | 通过 | 固定 Go/基础镜像/Litestream 摘要；Linux 全量测试及两个 CGO 二进制构建通过，运行 SQLite 3.54.1 |
| Compose `config --no-env-resolution --quiet` | 通过 | 不展开/输出真实凭证；实际域名和 TLS 尚未部署 |
| Windows 原生服务 | 通过 | 127.0.0.1:18080 启动，readyz=200，恢复门禁下载关闭；原生探针使用虚拟存储凭证，真实 R2 单独验收 |
| Linux 容器服务 | 通过 | UID/GID 10001，根文件系统只读，healthz/readyz=200，下载关闭，停止退出码 0 |
| 容器复制包装命令 | 通过 | 真 R2 复制、metrics 可读且 sync_error_count=0；第二复制者和并行迁移均被拒绝；SIGTERM 后最终同步，退出码 0 |
| 信号转发失败回归 | 通过 | 真实子进程证明 Windows 不支持 Interrupt/Linux 非法信号路径先 Kill/Wait，再释放锁 |
| 实际 `ops init/export/restore-check` | 通过 | Docker 本地命名卷 + 真 R2；初始化重放远端未匹配事件后就绪，下载保持关闭，在线导出完整性及数量检查通过 |
| Windows 目录 bind 到 Linux 容器首次 init | 失败（环境限制） | 首次 WAL 创建触发 CGO SIGBUS；保留现场于 `.local/p0-cli-smoke`，同镜像改用 Linux 本地命名卷通过。不支持此跨系统共享路径部署数据库 |

最终真实 R2 演练：`go test -tags sqlite_fts5 ./internal/integration -run TestR2P0Live -v -count=1`，通过，用时约 46.3s。输入为用户指定的专用测试配置，仅写入其授权前缀下新的 `opensource-hub/<UUID>/`；未访问生产数据，也未删除其他对象。

非敏感报告及证据保留于 `.local/p0-live-final-20261127-205250/`：

- `report.json`，run ID `6d91b2a4-e7d7-40d9-84a7-181cae8e2267`。
- 图片内容哈希键、重复上传、读回和历史 DB 引用完整；快照以独立只读凭证下载并验证双哈希。
- 历史软件封禁恢复、重复事件、未匹配稳定身份、下载默认关闭通过。
- 小型库独立快照恢复步骤 2.30s；Litestream 强杀后恢复步骤 16.29s。均不包含完整新服务器部署，不能当作全流程 RTO。
- 初次提交至确认可恢复 10.14s，稳定运行时提交至确认可恢复 11.58s；包含轮询、远端恢复与下载耗时，只是本次端到端探测上界。**RPO ≤5s 尚未证明**，需要目标 VPS 的真实复制水位测量。
- `litestream-metrics.txt` 与 `litestream.log` 保留实际指标和启动字段证据；临时凭证配置在测试结束后删除。

### Litestream 0.5.18 配置生效清单

| 字段 | 核对与实测 |
| --- | --- |
| `addr` | metrics 实际响应，仅部署内部暴露；本机测试使用回环端口 |
| `snapshot.interval: 24h` | 启动日志显示 L9 24h，首次 snapshot complete；并不声称已运行 24h |
| `snapshot.retention: 168h` | 锁定版本官方字段及严格配置校验通过；7 天历史窗口须长期运行验证 |
| `l0-retention: 24h` | 日志显示 24h 保留监控；长期边界恢复尚未到期验证 |
| `validation.interval: 6h` | 日志显示 6h validation monitor |
| `shutdown-sync-timeout: 30s` | 严格字段校验，容器最终同步并正常退出；不声称实测了恰好 30s 的远端故障 |
| 单 `replica`、R2 endpoint、region auto、path style、`sync-interval: 1s` | 真 R2 复制与恢复通过，启动日志核对类型、路径、间隔 |
| `auto-recover: false` | 严格配置禁止 true；本地/远端归属冲突拒绝，不自动 reset |

已核对 [Litestream 官方配置](https://litestream.io/reference/config/)、[恢复命令](https://litestream.io/reference/restore/)、[Cloudflare R2 Go SDK](https://developers.cloudflare.com/r2/examples/aws/aws-sdk-go/)、[GoJieba](https://github.com/yanyiwu/gojieba)。文件锁复用 [gofrs/flock](https://github.com/gofrs/flock)，保留依赖许可，无自研跨平台锁。

### 交付审查

Standard Mode，`CHILD_AGENT`，`PARTITIONED_PLUS_INTEGRATION`。基础/存储、恢复/安全、部署/HTTP 三个分区均完整覆盖并通过；P1 修复 1 轮：信号转发失败不能遗留子进程。迁移 Down、旧状态审计、复制者完整性检查及运维文档问题已修复。

最终交付审查：`APPROVED`，Review gate `PASSED`，Coverage `COMPLETE`，Freshness `FRESH`，无剩余 P0/P1/P2。43 个实施文件逐项 SHA-256 及跨模块集成审查通过。Target identity：`2afb305d15db35549f40e507dcb1dbad2e9aef486d03d7a21f84bc96aa7d06fc`；清单保留于 `.local/delivery-review-target.json`。本进度文件为验收上下文，不纳入实施内容哈希。未执行 commit、push 或生产部署，保留用户原有暂存和未跟踪内容。

## 重要技术决策

1. init 先成功列举远端并确认新 generation 前缀为空，再声明不可覆盖的实例归属；远端失败不建库。
2. 本机单写复用 gofrs/flock。跨 VPS 旧写实例须运营者停止并确认，本机锁不提供分布式隔离。
3. 恢复只安装到不存在的新目标，保留失败恢复目录。原 DB/WAL/SHM/Litestream 元数据先隔离；新 generation 不重用旧链。
4. 下载门禁位于 DB 外，默认关闭。远端事件重放成功后仍须人工复核并开启，不声称未上传事件可零丢失恢复。
5. Litestream 锁定 0.5.18。官方配置支持单 replica、snapshot、l0-retention、validation、shutdown-sync-timeout 和 auto-recover；禁止盲目 reset。
6. 初始迁移建立首版表和状态，业务 API 分阶段实现；P0 不提前开放内容、管理或下载接口。
7. Linux 容器的数据库使用 Linux 本地磁盘或 Docker 本地命名卷；Windows 共享目录的 Linux bind 不作为支持的 SQLite 存储。Windows 原生开发不受此挂载限制影响。
8. P0 的桶兼容性、可恢复能力和失败门禁已验收，不等于公网发布就绪。目标 VPS RPO/完整 RTO、长期保留窗口、生产告警、容量/安全/大陆网络及域名合规仍属 P2 发布门槛。

## 后续阶段

- P1 内容：已完成登录及安全会话、CSRF、revision、收录编辑、图片处理、发布与公共过滤；验收记录见下文。
- P1 同步：已完成GitHub幂等同步、共享预算、分页及完整扫描、租约续跑、分类及撤回；验收记录见下文。
- P1 前台：已完成SSR公共页面、搜索筛选、历史版本、可信来源及实时下载门禁；验收记录见下文。
- P2 运营：合集、替代关系、统计、SEO/RSS、运行状态及反馈下架已实现，最新验收见文末。P2 上线专项仍待安全、性能、灾备及网络验收。

## P1 内容管理（2026-11-27）

### 已完成事项

- [x] 单管理员Argon2id登录；12小时固定安全会话、登录轮换、过期/退出撤销、仅存摘要、持久登录限流和CSRF/同源校验。
- [x] React后台 `/admin/`：软件列表及筛选、草稿编辑、Markdown净化预览、审核发布/隐藏/安全下架/人工解除、未保存提示和请求期间导航锁定。
- [x] GitHub固定API基础信息收录，数字字符串仓库ID去重、改名/转移刷新、多上游关联；单条/有界批量逐项结果，创建pending Release任务。
- [x] 分类层级及循环拒绝、标签、文章和图片元数据CRUD，引用拒绝删除，revision并发冲突和前后审计。
- [x] 图片PNG/JPEG/WebP接收、10MiB/16MP预检、图标256/截图封面1600缩放、透明与元数据处理、最终哈希键、R2成功后提交DB、并发1/等待4。
- [x] 解除最后引用才开始媒体宽限；移除媒体只留墓碑，不删除R2对象。
- [x] 公共API仅published且approved，安全字段投影，当前/历史slug隔离，发布/编辑/标签变更同事务维护FTS。
- [x] schema 2前向迁移；旧schema快照仅迁移隔离恢复副本，原快照保持不变。
- [x] 历史软件封禁同时保存UUID事件及各已验证GitHub仓库事件；后出现的仓库保持待匹配，重新收录不能绕过历史限制。
- [x] Go内嵌后台资源、固定Node/pnpm多阶段构建、OpenAPI、配置示例、README及P1操作手册。
- [x] P1内容阶段测试、真实R2及浏览器验收、容器验证、三个独立分区和最终集成审查完成；保留一项已记录的非阻断P2界面限制。

### 实际验证

| 检查 | 结果 |
| --- | --- |
| Windows `go test -tags sqlite_fts5 ./...` | 通过；无外部配置时真实R2和浏览器fixture显式跳过 |
| Windows `go test -race -tags sqlite_fts5 ./...` | 通过；修复后admin/security针对性race再次通过 |
| `go vet -tags sqlite_fts5 ./...` | 通过 |
| 前端 `pnpm build`、TypeScript检查 | 通过；生产资源由Go嵌入，Tailwind限定src扫描 |
| `pnpm lint` | 通过（无错误）；保留两个shadcn生成组件variant导出的开发热更新警告 |
| HTTP/业务回归 | 无效会话、CSRF、跨站来源、持久限流、同revision并发仅一成功、发布/隐藏/封禁公共隔离、slug、审计、批量结果及创建/PATCH白名单通过 |
| 导入回归 | 无效地址、同仓库ID、跨域跳转拒绝、合法改名301、长中文描述、缺许可证、无Release、多上游、重复刷新不改人工revision通过 |
| 图片故障回归 | 假格式、超字节/像素及乘法溢出、透明保留、去重、队列满/取消、R2失败不建记录、DB失败只留孤儿、最后引用宽限通过 |
| 16MP PNG内存采样 | 本机非race运行，Go live heap基线1.79MiB、峰值269.28MiB、增量267.50MiB，单图预算384MiB内；不是总RSS/CGO或目标VPS压测 |
| 真实专用R2 | `TestR2P1ContentLive`通过，8.13s；处理后图片写入/读回、最终字节SHA、透明缩放、重复ID、独立快照恢复后原引用再次读回。报告 `.local/p1-r2-content/report.json`，run `b5337e4e-958f-4b1e-a821-f491ef550a27`，未验证公网CDN |
| 历史恢复限制回归 | “收录前快照→收录block并Flush→恢复Replay→重收录仍blocked”及“第二上游出现前快照→多上游block→恢复→第二仓库另行导入仍blocked”均通过；解除封禁不自动重放 |
| OpenAPI契约 | 已实现路径全覆盖、session字段、单条收录201的data/created、metadata非法创建字段及文章秒精度UTC响应回归通过；保留P0探针具体200/503契约 |
| Edge真实浏览器 | HTTPS隔离fixture完成登录、分类/标签/文章创建、mock仓库收录、中文编辑、图片上传读回、保存、预览、审核发布、退出；与真实R2分开验证 |
| 响应式/交互 | 375/390/768/1440宽度无页面横向溢出；明暗主题、Tab、图片404替代文本、44px图标触摸尺寸通过。截图 `output/playwright/`；微信内置浏览器未验证 |
| 延迟响应回归 | 保存/导入/上传/metadata保存/退出期间导航锁定；展开下架后再编辑时确认禁用，输入保留。证据 `.local/p1-browser-races-result.txt`、`.local/p1-browser-pending-result.txt`；实测HTML资源hash与当时dist一致 |
| 批量导入补验 | `TestBatchImportRetainsSuccessfulItemsAcrossFailureAndDuplicate` race通过，失败项不回滚成功项，重复项的apps/upstreams/jobs各仅1条，双模式及超过10项拒绝 |
| 最终Linux Docker构建 | 通过；固定Node/pnpm冻结安装、前端构建、Linux全量Go测试（含批量补验）和双CGO二进制构建；CSS/JS哈希与Windows本地产物一致，日志 `.local/p1-docker-final.txt` |
| 实际容器及迁移 | 旧P0本地测试命名卷由ops自动导出后迁移schema2，启动成功；UID/GID10001、只读根文件系统，health/ready/admin/静态资源200，无会话API401，下载false；最新镜像再次启动后HTML与dist一致，正常退出0。测试使用占位存储配置，真实R2另行验收；报告 `.local/p1-container-report.json` |
| Compose及差异检查 | `config --no-env-resolution --quiet`、`git diff --check`通过，未展开真实密钥；原有暂存凭证保持不变 |

### 重要决定及后续边界

1. P1内容只取得GitHub基础元数据并排队，不提前实现完整版本同步；分页/ETag/统一预留配额/调度租约/资产识别继续按P1同步阶段推进。重复验证只刷新上游字段，不覆盖人工编辑。
2. 发布前人工审核状态落库；旧schema的published记录迁移后默认pending，复核前不进入公共API或索引。
3. 原始会话和绑定CSRF封装于Secure/HttpOnly Cookie，DB只存摘要，前端只在内存持有CSRF；不为HTTP开发弱化Cookie。
4. 软件UUID限制和各仓库身份限制独立记录、独立匹配，避免恢复后凭新UUID重导入或提前消费未来上游事件。历史UID-only对象不改写，未验证上游的纯手动草稿仍只能按UUID定位。
5. 首版采用标准库/x/image编解码，JPEG保留JPEG，PNG/WebP转PNG；不提前建设多规格及远程图片拉取。媒体清理未启用。
6. 后台图片列表可分页CRUD；编辑器和文章封面选择器暂限最近100张，旧关联ID不丢失。非阻断P2：后续补选择器分页和已关联旧图按ID补载，避免无界加载。
7. 生产TLS、图片自定义域名、微信浏览器、目标VPS总内存与性能、大陆网络及P0未证明的RPO/完整RTO仍为上线门槛，本阶段未部署生产。

### 最终交付审查

Verdict：`APPROVED_WITH_FOLLOWUPS`；Review gate：`PASSED`；Coverage：`COMPLETE`；Freshness：`FRESH`。Standard Mode，`CHILD_AGENT`，`PARTITIONED_PLUS_INTEGRATION`；核心业务15文件、API/认证/恢复19文件、前端/部署/契约54文件均由独立只读子Agent覆盖，集成审查再次确认88文件无重复、遗漏或哈希不一致。所有分区及集成均使用CHILD_AGENT，未以实现者自审代替独立审查。

Target identity：`b716a19b4b66a67dbcdae644d33382833a2e1ec7b347ff8169819e28a731ad19`。逐文件SHA-256清单 `.local/p1-final-target.json`，分区清单同目录，14份验证证据清单 `.local/p1-evidence-target.json`。本进度文件作为验收上下文，不纳入实施内容哈希。

审查中修复了历史封禁重导入及多上游匹配、重复仓库元数据刷新、长中文简介、OpenAPI/metadata创建契约、UTC输出及前端迟到响应丢输入问题；核心修复2轮，受影响测试与增量审查通过。无剩余P0/P1。唯一非阻断P2为上文图片关联选择器最近100张限制，定位 `web/admin/src/App.tsx` 的 `refreshRefs`。

P1内容管理阶段完成。未执行commit、push或生产部署，保留用户原有暂存凭证与无关工作区内容。下一阶段按delivery-plan推进P1同步。

## P1 同步阶段（2026-11-28）

已按用户后续授权提交P0/P1内容代码与文档：`320780f29a9909cf401e9c23da73e8f150bfd7fc`。提交不含本地R2凭据、浏览器产物及无关编辑器配置；原凭据暂存保持不变，未推送。同步阶段基线保存于 `.local/p1-sync-baseline/`。

- [x] GitHub共用HTTP入口、单并发/1req/s、手动优先、20%历史/批量预留及5%自动暂停、条件请求及合法数字仓库跳转；第一检查点独立审查通过。
- [x] 文件名通用及项目规则分类、字符串平台ID与官方下载地址边界；x86-64/x86_64与aarch64、universal、歧义文件回归通过。
- [x] schema3、持久分页与阶段数据、90秒租约/令牌校验、断点续跑、每批最多200文件、5次有界重试及30天任务/日志保留。
- [x] 初步同步回归：重复/304、文件替换使旧来源审核失效、人工分类保留、两次完整扫描间隔复核、250文件分页、旧租约拒绝；对应race通过。
- [x] 接口与后台同步入口、版本编辑/人工文件标注、项目规则CRUD及契约验证。
- [x] 完整错误、恢复、调度及API回归；Linux构建、隔离旧库升级和真实后台流程验收。
- [x] OpenAPI 0.3.0、schema3数据模型补充、README及P1同步操作手册。

已核实GitHub官方Release/Asset、分页及限额文档；go-github成熟SDK可提供同类HTTP模型，但项目已选标准HTTP客户端且当前需要本地事务绑定的缓存/预算策略，因此在既有客户端上扩展，不新增SDK。预算延迟返回RetryAt交调度器，不能占住请求槽阻塞手动请求。缺失记录先保留，完整核对后至少间隔5分钟再次确认才生成限制性撤回事件，源数据不因中途503/403或不完整分页删除。

### 实际验证

| 检查 | 结果 |
| --- | --- |
| Windows全量Go测试及race | `go test -tags sqlite_fts5 ./...`、`go test -race -tags sqlite_fts5 ./...`通过；真实R2与浏览器fixture默认显式跳过，独立执行情况分开记录 |
| 代码及前端 | vet、前端build/TypeScript、lint通过；lint仅两个既有shadcn variant热更新警告，最终JS `index-E9ru7a97.js` |
| HTTP及预算 | 固定鉴权/版本头、请求体上限、同源301数字仓库路径、分页URL校验、304缓存、权限403与限额403/429区分、20%/5%预算、手动预留、队列取消及动态退避通过；所有请求共用入口 |
| 幂等及部分失败 | 稳定字符串ID、非SemVer、同tag元数据编辑、分页503断点续跑、重复同步无重复记录、无Release、资产digest预校验通过；250文件分页且每批不超过200，未完成Release不作有效推荐 |
| 数据及人工编辑 | 上游更新不增加人工revision，不覆盖中文说明、人工分类、可见性或推荐意图；资产替换先撤销旧来源审核；无效/隐藏/撤回及源码、校验、签名、debug文件取消推荐 |
| 恢复与限制事件 | 租约过期回收、旧令牌拒绝、独立快照导出恢复后阶段续跑、待匹配限制阻止后出现资产、同稳定仓库ID先于私有判断、两次完整缺失复核均通过 |
| 调度与写入 | 完整扫描截止优先于长普通周期、稳定散列分散核对、近期任务优先、日志独立30天清理、每批200文件及批间统计写入通过；单机测试耗时不冒充目标VPS性能结果 |
| 管理API | 任务合并、GET只读、内部租约/阶段不外泄、缺失/非法revision400与过期409、版本和软件双revision、规则正则及精确枚举、人工标注、下架审计旧状态及解除复核通过 |
| 批量导入 | 逐项成功不回滚、ID去重、后续持久任务保留History预算优先级；针对性race通过 |
| GitHub实际版本 | 真实只读请求200，`X-GitHub-Api-Version-Selected=2022-11-28`与锁定请求一致，无依赖版本冲突；报告 `.local/p1-sync-github-api-version.json` |
| Edge真实后台 | HTTPS隔离fixture完成登录、收录自动同步、终态后关联刷新、未保存内容期间手动同步、保存和API结果核对；两次同步仅1个版本/文件，人工名称保留、完整标记true、SHA缺失为null；实际加载JS与最终dist一致 |
| 响应式 | 375/390/768/1440无页面横向溢出，同步按钮44px；截图 `output/playwright/p1-sync-*.png`；浏览器使用mock GitHub/内存对象存储，未声称真实R2/CDN或微信验收 |
| 最终Linux镜像 | Kiri本地引擎构建通过，固定Node/pnpm与镜像摘要，Linux全量测试、两个CGO二进制及前端构建成功；最新JS哈希与Windows一致，日志 `.local/p1-sync-docker-final.txt` |
| 实际容器升级 | 合成schema2数据库复制到独立Linux命名卷，以最新镜像`ops migrate`升级schema3并自动留下升级前导出，`ops restore-check`验证导出通过；原软件revision7/草稿/待审核保持，integrity_check=ok、无外键错误。只读根文件系统、UID/GID10001；health/ready/admin/JS200，匿名jobs401，下载false，正常退出0；报告 `.local/p1-sync-container-report.json` 和 `.local/p1-sync-container/verification.json`。使用占位存储配置，无真实R2连接 |
| Compose及差异 | 设置测试域名后`config --no-env-resolution --quiet`和`git diff --check`通过，未展开真实密钥；原有暂存凭据及无关改动保留 |

### 技术决定

1. 复用既有标准HTTP客户端及 `golang.org/x/time/rate`，未引入GitHub SDK。已对照 [go-github](https://github.com/google/go-github)、[GitHub分页/请求规范](https://docs.github.com/en/rest/using-the-rest-api/best-practices-for-using-the-rest-api)和[限额规范](https://docs.github.com/en/rest/using-the-rest-api/rate-limits-for-the-rest-api)；小范围元数据接入保持当前依赖及本地缓存事务一致性。
2. schema3分别保存有效推荐与人工意图；批次处理中有效推荐为空或其他完整候选，完成后恢复人工选择。上游/文件集合不完整时不会错误推荐半成品。
3. 普通轮询使用对应已提交响应体的条件请求，完整集合无条件分页，避免旧末页304掩盖新增尾页；安全撤回使用独立持久事件，普通健康恢复不解除限制。
4. 后台增加手动同步入口和状态；版本、安装包和规则本阶段通过管理API维护。公共版本展示及实际下载来源跳转按下一阶段P1前台实施，P2完整任务/运营控制台尚未实施。
5. 新增接口与配置不触碰生产Token/R2数据，未部署生产。本阶段未重复执行未修改的真实R2路径，沿用P0/P1内容阶段兼容性证据；目标VPS性能、生产RPO/RTO、微信及大陆网络仍按P2验收。

### 最终交付审查

Verdict：`APPROVED`；Review gate：`PASSED`；Coverage：`COMPLETE`；Freshness：`FRESH`。Standard Mode，`CHILD_AGENT`，`PARTITIONED_PLUS_INTEGRATION`。45项变化由HTTP及分类7项、持久化13项、API/前端/部署25项独立只读分区覆盖，最终集成核对无重复、遗漏或哈希差异。未变化的HTTP测试另作检查上下文。

Target identity：`47729d8ed0ad5a441c0a5203b0228a40ef95a8c1bee7b96905b3d32ef7d183fc`；清单 `.local/p1-sync-final-target.json`，验收证据 `.local/p1-sync-verification.md`。本进度文件为验收上下文，不纳入实施哈希。HTTP最终分区identity `98bcd645141937208e8264724d58395176c934a95b932910469e2669f605288b`，持久分区 `7260d9d1feb141194ec64f3881a30be2390e3e0bc3b714adb31d2f52f02acce4`，API等分区 `4794bd1b8a386f71ecce5afbef2155a2f61fd8bca0c7404adb9b7f9aaef09e2c`。

持久化阻断修复1轮：完整版本推荐与人工意图区分、下架旧状态及revision、分类枚举精确匹配、无效包取消推荐、已撤回记录人工编辑、仓库ID先于私有判断、完整核对期限及日志保留。另修复关联成功刷新同步状态、非法revision400及预算文案三项P2；受影响race、真实浏览器及最终Linux构建均已复验。无剩余P0/P1/P2。

P1同步阶段完成。P0/P1内容此前提交为 `320780f`；同步阶段交付后保留的工作区改动，已按后续用户授权在公共前台阶段起始提交为 `fa12b59`。未推送或部署。公共前台验收见下文。

## P1 公共前台（2026-11-28）

按用户要求先提交P1同步代码：`fa12b59e54c46f84aeb8705387bb2083acf73dc7`（`feat(sync): add resumable GitHub release synchronization`）。提交前核对已审45项内容哈希并纳入progress记录，使用独立索引保留原暂存凭据；未推送。本阶段基线 `.local/p1-public-baseline/manifest.json`。

### 已完成事项

- [x] Go html/template SSR：首页、目录、分类目录、最近更新、详情、历史版本、稳定版本详情及关于页；公共状态过滤与历史slug永久跳转。
- [x] GoJieba与FTS5查询、10/8/6/5/4/1权重、精确名称及别名优先、LIKE短词补充、词元转义、平台/分类/标签组合、稳定分页及可分享URL。
- [x] `ops reindex`维护锁与事务重建；与查询共用固定词典，自定义词典更新后重建并重启。
- [x] 公共版本/文件/推荐API，文件平台及架构筛选；预发布标识、无版本或无文件时的官方使用入口、净化Markdown及图片失败回退。
- [x] 官方独立来源、提供者与文件来源审核管理API、200文件/批候选绑定；固定HTTPS主机及模板、身份指纹和provider revision核对。
- [x] 仅302可信跳转，每次校验发布/上游/文件/来源及库外恢复门禁，明确错误返回详情，不接受任意URL、不传输二进制。
- [x] 同ID资产替换先撤销旧来源审核，第三方绑定保持pending/disabled，包含URL变化新建行；人工复核后可启用，重建不能解除停用。
- [x] UTC匿名访问/点击聚合，最多512组，30秒刷新，退出尽力刷新；不保存IP/指纹，不将点击当作完成下载。
- [x] Tailwind公共构建、Alpine官方CSP 3.17.5、Radix配色、明暗/系统主题；静态哈希资源和模板嵌入Go，生产无Node依赖。
- [x] OpenAPI 0.4.0、README、公共前台手册及部署镜像配置更新；沿用schema3，无重建业务库。
- [x] 单元/HTTP/业务回归、Windows全量测试/race/vet、前端build/lint及真实Edge有/无JavaScript流程通过。
- [x] 最终Linux容器运行、运维命令及三个独立分区与最终集成审查通过。

### 实际验证

| 检查 | 结果 |
| --- | --- |
| Windows Go | `go test -tags sqlite_fts5 ./...`、`go test -race -tags sqlite_fts5 ./...`、vet通过；全量race admin29.832s、scheduler30.935s；真实R2/浏览器fixture默认显式跳过 |
| 修复后定向回归 | API/OpenAPI/公开页race9.440s、download全量race2.093s、真实同步资产替换及人工重审race9.572s通过；无重复执行无关测试 |
| 搜索 | 中文正文/标签、中文短词、英文原名、别名、精确匹配优先、百分号/下划线LIKE转义、FTS运算符/引号/注入字符串、组合筛选、隐藏内容隔离及索引重建通过 |
| 页面/API隔离 | 草稿/隐藏/未审核软件，隐藏/未完成/撤回版本与文件均被隔离；旧slug跳转保留查询，跨软件/无效版本ID拒绝，Markdown脚本/危险链接/跟踪图不进入公开HTML |
| 可信来源 | 固定主机、模板及一次编码、任意URL/查询/凭证/端口/IP拒绝、revision冲突、无摘要第三方待审核、指纹变化后失效、官方保留身份、提供者配置变化、停用后不能绕过、来源停用事件及恢复门禁通过 |
| 停用交互 | 提供者停止后仍允许进一步停用单个文件来源；启用/通过审核必须提供者可用且人工复核，避免把安全收紧操作错误拒绝 |
| 统计 | 并发100次访问仅聚合100，重复flush不重复累加，有界512组通过；允许崩溃/缓冲满/写失败的少量统计损失 |
| 前端构建 | pnpm build含TypeScript、后台及公共资源；pnpm lint无错误，仅两个既有shadcn variant开发热更新警告。最终公共JS `main-B1qsPvUG.js`、CSS `main-C-HeTyAr.css` |
| Edge真实流程 | HTTPS本机独立fixture，别名搜索→组合筛选→详情→历史/预发布→指定版本→官方302；实际停用后原链接403并提供详情返回，页面不再展示来源；jsErrors为空，HTML加载最终bundle |
| 响应式/主题 | 375/390/768/1440无页面横向溢出，主表单控件最小44px；主题切换/持久化/跟随系统、Tab跳至正文、图标404回退、长文件名及缺摘要展示通过；截图 `output/playwright/p1-public-*.png` |
| 关闭JavaScript | 新浏览器上下文禁用JS后实际完成首页→搜索→详情→历史，核心表单和链接依赖SSR，不依赖客户端接口拼页 |
| Compose与差异 | 使用测试域名 `config --no-env-resolution --quiet`及diff检查通过，不展开真实密钥；原有暂存凭据及无关工作区改动保持不变 |
| 最终Linux镜像 | 固定Node/pnpm双前端构建、Linux全量Go测试及server/ops双CGO编译通过，最终资源名与Windows一致；镜像 `sha256:2dc039ba4e7899df762e7795bbcb5de76bc7dbf2640ab9195eed63062bf09e28`，日志 `.local/p1-public-docker-final.txt` |
| 实际容器与运维 | 独立Linux命名卷，沿用schema3并保留原草稿revision7；ops migrate、reindex、升级前导出restore-check及显式enable-downloads通过。最新镜像非root UID/GID10001、只读根文件系统、正常退出0；health/ready/首页/搜索/详情/版本/公共API200、匿名管理401；闭门503→人工开启→固定官方302/no-store，查询URL400、跨资源404。报告 `.local/p1-public-container/` |
| 数据及退出刷新 | 最新运行后integrity_check=ok、无外键错误、公开FTS1条；两次独立运行各一次302点击合计2条计数，退出正常刷新；原revision保持。仅使用合成数据及占位存储配置，无真实R2或二进制网络请求 |
| 恢复限制匹配 | 历史mirror限制尚未匹配→新来源创建→同事务限制落库，管理返回enabled=false及实际revision2，审计after亦一致；不会用匹配前局部状态伪装启用成功 |

### 技术决定与范围

1. 复用已有GoJieba、FTS5、Tailwind/Vite和Radix颜色，不引入搜索服务或页面缓存。动态HTML/API/download均no-store，后续请求直接应用停用状态；CSS/JS/字体为哈希静态资源。
2. 采用官方 [Alpine CSP构建](https://alpinejs.dev/advanced/csp)（[MIT仓库](https://github.com/alpinejs/alpine)），版本锁定3.17.5，只承担外观和当前系统快捷筛选，不放宽unsafe-eval。依据 [SQLite官方FTS5文档](https://www.sqlite.org/fts5.html)使用rank/BM25和词元字符串转义。
3. 下载只产生重定向，从不由服务器拉取文件或跟随下载站跳转。固定主机及收录地址边界与未来网络探测的DNS/连接层SSRF约束分开；主动健康探测及来源管理完整界面属P2，本阶段未知线路不宣称可用或默认推荐。
4. 来源管理API具备审核、停用、前后审计和独立限制事件；官方提供者保留UID与类型/主机/模板双向锁定。新资产可按当前提供者审核及摘要绑定，资产替换不能沿用第三方审核。
5. 本阶段复用schema3已有表，不新增迁移；恢复仍默认关闭下载并要求重放及人工复核。不重复运行未修改的真实R2路径，沿用P0/P1内容兼容性证据。浏览器mock数据、Linux测试卷和生产环境相互隔离。
6. 公共页面基础title/description/canonical和筛选noindex已实现；完整SEO结构化数据、RSS/站点地图、合集/替代关系、反馈、完整运营控制台及上线性能/安全/大陆网络/微信/生产RPO和RTO仍按P2推进，本阶段未部署生产。

### 最终交付审查

Verdict：`APPROVED`；Review gate：`PASSED`；Coverage：`COMPLETE`；Freshness：`FRESH`。Standard Mode，`CHILD_AGENT`，`PARTITIONED_PLUS_INTEGRATION`。域12项、API/SSR/装配9项、前端/部署24项，共45项变化由独立只读分区及最终集成覆盖，无重叠、遗漏或哈希差异，无剩余P0/P1/P2。

Target identity：`b3681cb36498a4db227e5a690826bf6ec26a620fed6318532d5325c8664e73af`。逐文件清单 `.local/p1-public-final-target.json`，分区清单同目录；身份使用按path排序的 `{path,sha256}` 数组canonical JSON（sort_keys及紧凑分隔）计算SHA256。验收汇总 `.local/p1-public-verification.md`；本进度文档为验收上下文，不纳入代码哈希。

阻断修复1轮解决官方提供者保留身份及资产替换后第三方自动恢复审核；另完成管理输入拒绝、301契约、提供者停止后允许单文件继续收紧限制，以及限制匹配后同事务重读最终状态再审计/返回。定向race、最终Linux构建及最新镜像实际运行均通过，独立复审和集成确认修复闭合。

P1公共前台阶段完成。本轮已提交P1同步 `fa12b59`；随后公共前台改动保留在工作区，未再次提交、推送或部署。用户原有暂存凭据与无关文件保持不变。下一阶段按delivery-plan进入P2运营；生产上线门槛仍需独立验收。


## 2026-11-28 P2 运营阶段

### 阶段基线与已完成事项

按用户授权先提交 P1 公共前台：`9a344d7c19dd1085088c867cea24be66a0e03d53`（`feat(site): add public discovery and trusted download flows`）。P2 基线 `.local/p2-ops-baseline/manifest.json`，沿用 Go/Gin/SQLite 模块化单体，不扩展匿名账号、投稿系统、二进制托管或 P2 上线专项。

- [x] schema4 增量迁移：合集稳定身份、时间及历史 slug，替代概念历史 slug、来源健康计数；旧内容和人工 revision 保留。
- [x] 合集 CRUD、封面、关联软件及人工排序、审核发布/隐藏/安全下架/复核回草稿；限制、审计、outbox、封面引用同事务。
- [x] 替代概念和关联理由 CRUD；名称及关系变化同事务维护受影响公开软件 FTS；公共成员逐项过滤，草稿和私有理由不外泄。
- [x] 公共合集、替代方案、软件详情关联与反馈入口、旧 slug 301、组合搜索/平台筛选及分页；动态 no-store。
- [x] UTC 访问/链接点击统计、30天默认与90天上限、趋势/逐日表/软件及来源排行；不跨统计维度累加，不声称完成下载。
- [x] OG、真实软件类型 JSON-LD、RSS30条、1000条/页的站点地图索引、robots与筛选noindex；下架实时移出公开入口和索引。
- [x] 后台提供者审核、授权说明、配置变更重审、逐文件来源管理、批量停用逐项结果；单来源安全 HEAD 探测和可选抽样 worker。
- [x] 后台运行状态：GitHub预算/任务、SQLite WAL/Go堆、图片R2本进程错误、安全事件积压、Litestream已导出指标、快照和验证回执、分页审计。
- [x] 反馈使用文档约定的公开联系方式；固定设置键、revision、HTTPS/mailto校验和审计；不新增匿名投诉存储。
- [x] OpenAPI 0.5、配置示例、Docker镜像阶段标识、README及P2运营手册；已按锁定依赖修订备份可观测性方案。

### 实际测试与验收

| 项目 | 结果及证据 |
| --- | --- |
| Windows Go | `go test -race -tags sqlite_fts5 ./...` 全量通过，`go vet -tags sqlite_fts5 ./...` 退出0；race日志`.local/p2-all-race-tests.txt`；vet无输出，证据为本会话工具返回exit_code=0，未生成日志文件 |
| 域及恢复 | 合集状态/revision/slug/封面、替代FTS、统计维度、socket级IPv4/IPv6/映射地址拒绝、HEAD三跳/超时、健康恢复不解禁、schema3同历史数据两次迁移及同限制事件重放通过；`.local/p2-domain-repair-tests.txt` |
| 备份身份 | 同次解压的快照内settings实例/代际核对；其他实例/代际及操作中换代不能记成功；失败保留最近成功，普通Verify保持可移植；`.local/p2-backup-receipt-tests.txt` |
| API/公开隔离 | 运营CRUD认证与CSRF、输入null/缺字段/revision冲突、成员投影、下架从RSS/地图即时消失、资源不标记为软件、公开联系方式及HTML/XML/JSON转义通过；`.local/p2-operations-api-tests.txt`、`p2-api-contract-repair-tests.txt`、`p2-resource-seo-tests.txt` |
| 前端构建 | TypeScript和两个Vite入口通过，lint无错误，仅既有button/badge variant两条开发热更新警告；`.local/p2-frontend-build.txt`、`.local/p2-frontend-lint.txt` |
| Edge真实管理流程 | HTTPS独立fixture完成登录、合集排序发布、替代关系、联系渠道、统计、提供者审核与批量停用；四宽度无页面溢出/44px按钮，pageErrors为空；`.local/p2-browser-admin-results.txt` |
| 公共页面 | 合集顺序和FTS、替代理由、JSON-LD、反馈渠道；四页面×375/390/768/1440无横向溢出/44px关键控件；明暗主题、6个feed/map/robots响应及no-store、禁用JavaScript仍可浏览通过；`.local/p2-browser-public-results.txt` |
| 实际停用及下架 | 真实管理操作停用单来源后原链接403；合集下架404，软件下架后详情/API/替代/下载404并及时移出RSS和地图；`.local/p2-browser-takedown-results.txt` |
| 来源请求隔离 | 延迟及503后不显示上一文件来源，加载/失败禁止新增；刷新恢复，检测期间新增与导航锁定；实际字体14/20/16/12四档，替代状态正确；`.local/p2-browser-source-isolation-results.txt` |
| 创建请求契约 | 最新Edge捕获合集/提供者/文件来源3个POST均省略revision，编辑PATCH携带revision1，全部真实成功；加载最终`index-ChpulGDv.js`；`.local/p2-browser-create-contract-results.txt` |
| Compose及差异 | 使用测试域名执行`config --no-env-resolution --quiet`及`git diff --check`通过，没有展开真实密钥；用户原暂存凭据及无关工作保持不变 |

| 最终 Linux 镜像 | 固定Node/pnpm双入口重建、Linux全量Go测试、server/ops双CGO编译通过；后台`index-ChpulGDv.js`与Windows一致，公共JS`main-7iXrQac6.js`/CSS`main-DTO5L54Y.css`；image `sha256:c4480b12d0881ad1f3260606439ce9b7dfa05936c6537ba05025d978a135cc93`，manifest `sha256:3f302d5a40b467cc702cc28e9ba558a29ed92bea6dc8d953801ce0ee00e6a707`；`.local/p2-docker-final.txt` |
| 同镜像实际容器 | 独立Linux卷从schema3升级4并自动备份；保留原草稿revision7，旧合集UID稳定。export与`restore-check --record-status`通过且后台读取同代成功回执；匿名管理401，健康/SSR/SEO200；门禁503→人工开启→固定官方302，合集下架立即404且移出地图；UID/GID10001、只读根、退出0。`.local/p2-ops-container/closed-report.json`、`open-report.json`、`final-runtime.txt` |
| 退出及持久数据 | 最新镜像退出后integrity=ok、FK无错误；旧草稿revision7保留，合集block事件1条和实际blocked/revision8保留；原站点点击2+本轮302点击1=3，退出刷新正确；`.local/p2-ops-container/final-verification.json` |

浏览器及容器均使用隔离合成数据和占位存储配置，不执行真实软件二进制下载。容器验证的准备过程中曾因临时工具所在tmpfs禁止执行、服务尚未就绪、旧合成fixture没有管理员而失败；均修正测试工具/fixture后重测，失败不计入通过。自动审批曾拒绝包含覆盖测试状态文件的批量命令，改用新建独立卷，没有覆盖用户状态。

### 技术决定、限制和待办

1. 复用现有认证、事务、FTS、媒体引用、安全事件、统计和调度；schema4不重建库。旧合集用保留命名空间加完整64位ID确定性回填，P2新合集仍随机UUID，避免历史库恢复产生新UID绕过限制。
2. 网络探测引入成熟 [doyensec/safeurl](https://github.com/doyensec/safeurl) v0.2.5（Apache-2.0），固定HTTPS主机，实际socket公共IP校验，禁用环境代理；仅HEAD，8秒/单槽/最多3跳，不读安装包正文。默认关闭自动抽样，审核后可显式启用；健康成功不解除人工安全限制。
3. 核对 [Litestream 0.5.18 db.go](https://github.com/benbjohnson/litestream/blob/v0.5.18/db.go) 与 [replica.go](https://github.com/benbjohnson/litestream/blob/v0.5.18/replica.go)，未导出远端复制位置/延迟，后台返回null/未知，不把本地TXID、sync计数/耗时或对象时间伪装为RPO。技术方案和运维手册已同步修订；实际远端恢复演练及生产告警仍是上线专项。
4. 独立快照上传与显式 `restore-check --record-status` 写0600回执，绑定真实快照内实例和复制代际，换代失效；不存路径、URL和SDK错误中的敏感内容。回执表示命令结果，不证明持续远端复制水位。
5. 首版反馈按基线采用公开联系方式，生产联系地址仍由运营者配置。统计及R2写入计数不冒充下载完成/全进程RSS/跨重启累计；未知数据明确显示未知。
6. P2运营未修改真实R2对象传输协议，本轮真实外部R2路径未重复运行，沿用P0/P1内容已记录兼容性证据；新增快照计数/身份校验及限制重放使用本地/内存Store与真实Linux命名卷验证。
7. P1已有的编辑器/文章封面最近100张选择器限制属于既有非阻断后续项，本轮新增合集封面和软件成员选择器均分页；未扩大本次任务去改写此前编辑器。
8. 待办仅P2上线专项：目标VPS安全与压力测试、实际生产灾备/RPO/RTO、告警/定时器部署、大陆三网与微信实测、备案及第三方来源条款审核。当前未推送、部署或宣称生产验收通过。


### 最终交付审查与状态

Verdict：`APPROVED`；Review gate：`PASSED`；Coverage：`COMPLETE`；Freshness：`FRESH`。Standard Mode，`CHILD_AGENT`，`PARTITIONED_PLUS_INTEGRATION`。域27项、API/SSR11项、前端/部署29项共67项由三个独立只读分区及最终跨模块集成覆盖，分区互斥且无遗漏，当前交付无剩余P0/P1/P2。

Target identity：`2d6bb36e9f83935fa1868bc7f3f490c8c706616b7963bde754e584c3383408ec`。清单 `.local/p2-final-target.json`，分区 `.local/p2-{domain,api,frontend}-partition.json`；使用按path排序的 `{path,sha256}` 数组canonical JSON（sort_keys及紧凑分隔）计算SHA256，删除项sha256=null。进度文档及验收日志作为独立review context，不计入代码身份。

域identity `86ad75e382b84c81665389130b90cd1774c548042ab8fce72cc5976358b39bd5`，API identity `ee9d62d86d5270ec577260b47e300db048a4021816987b68168c147a4d1d7093`，前端identity `fee61c863425ee536ac8988d42537414476bef18b9725e77acc648eeec53a903`。验收汇总 `.local/p2-verification.md`。

阻断修复2轮：域检查点解决历史合集UID和FTS关联参数次序；前端检查点解决来源跨文件迟到/失败结果和pending锁。非阻断契约/状态文案/字号/资源类型及POST多余revision也已修正并通过对应测试和独立增量审查，最终集成确认闭环。

P2运营阶段完成，P2上线专项另行验收。本轮已提交P1公共前台 `9a344d7`；P2运营改动留在工作区，未另行提交、推送或部署。用户原有暂存R2凭据及无关工作区内容保持不变。隔离浏览器fixture和本轮测试容器已正常停止；保留命名卷及本地报告用于追溯。
