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
- P1 前台：SSR、搜索筛选、可信来源及实时下载状态。
- P2 运营及上线：合集、替代关系、统计、SEO/RSS、可观测性、性能、安全及网络验收。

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

P1同步阶段完成。本轮先按用户要求提交了P0/P1内容代码 `320780f`，随后完成的同步阶段改动仍在工作区，未再次提交、推送或部署。用户原有暂存凭据及无关工作区改动保持不变。下一步为P1前台：公共SSR页面、搜索筛选、历史版本和可信来源跳转。
