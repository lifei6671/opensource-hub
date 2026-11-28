# 开发进度

## 当前范围

2026-11-27 开始 P0，已完整阅读 docs 下 README、architecture、implementation、deployment-and-recovery、delivery-plan。按 P0 基础 → P0 备份 → P1 内容 → P1 同步 → P1 前台 → P2 运营及上线推进。以下按阶段保留实际验证记录；当前已推进至 P2 本机验收，生产上线阻断项仍未关闭，暂未部署生产。

本地配置、测试凭据、截图及缓存留在本机，不纳入版本库。生产凭证不进入构建上下文、示例或日志。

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

## 2026-11-28 P2 上线验收专项

### 基线与交付范围

按本轮授权先提交P2运营：`11bca710df7f682d21c9a18cb585de1dc20e6804`（`feat(operations): add editorial curation and operational controls`）。本阶段基线 `.local/p2-launch-baseline/manifest.json`，新增安全矩阵、合成压力夹具及k6运行器、真实R2/Docker灾备演练、结果报告及手册。保持schema4和业务/API契约；没有推送或生产部署。本轮上线专项代码保留工作区，未另行提交。

详细实际数据、失败记录、版本和范围见 [上线验收报告](reports/p2-launch-2026-11-28.md)、[证据摘要](reports/p2-launch-evidence.json) 及 [复现手册](p2-launch-runbook.md)。总体结论 **BLOCKED：不能上线**，不能把本轮验收工具交付和生产验收通过混同。

### 已完成及实际结果

| 项目 | 实际结果 |
| --- | --- |
| 安全动态矩阵 | 新增3项、109个匿名/缺CSRF路由案例；跨站写入、SQL/XSS、路径/任意URL、私有内容、超大/未知输入及敏感正文不回显通过；全量race还覆盖已有SSRF/DNS/跳转、会话/限流、发布/下载/限制边界 |
| 应用依赖修复 | Go1.27.4、quic-go0.59.1、x/crypto0.59.0；govulncheck1.10.0最终source/server/ops finding均0，pnpm audit0；JSON必须解析finding而不是仅看退出0 |
| 镜像安全 | Litestream固定0.5.18源码以Go1.27.4重编，Debian补丁更新；实际CLI版本0.5.18，pam1.5.2-6+deb12u3、libzstd1.5.4+dfsg2-5+deb12u1。仍有Litestream 7个Go advisory（63条分层记录）、Trivy Litestream2 HIGH及OS34条包告警（33 HIGH/1 CRITICAL），**未放行**，不得宣称镜像漏洞清零 |
| Go验证 | 修复后 `go test -race -tags sqlite_fts5 ./...` 和vet通过；database/ops/backup定向race4.024/4.583/3.808秒；最终harness默认skip的race编译通过。真实R2用例仅显式opt-in，不混入普通CI |
| Linux构建 | 固定基础镜像、Linux全量Go测试、server/ops CGO构建通过；candidate `sha256:cb828f0f63cff1920e8ef3a9797769c4f7c705a2f3005b72c6637906a1cea070`，manifest `sha256:733680fa5f44a12db87cbc465bcae5723dad44c8adf3f9da33d7a062e90c2b2d`；最终镜像扫描及R2强杀/恢复使用同一candidate |
| 压力测试 | 5000软件/100000资产/4500公开索引，app2CPU/1GiB，k6预热5VU20秒+50VU120秒；1035请求/8.50req/s、业务检查全通过，但首页p95 11478.92ms、详情20748.01ms、精确搜索9139.55ms、中文组合搜索10399.00ms，k6退出99，**未达标**，压力下readiness也失败 |
| 数据/内存 | 锁错误0、OOM=false、正常退出0；最终数量未丢、integrity=ok/FK空。26次含预热cgroup current163.23–278.27MiB、peak285.80MiB，末181.62MiB；短时样本不能证明长期无增长。WAL峰201912bytes，退出清空。宿主2CPU/31.22GiB，不是目标2GiB全栈VPS |
| 灾备失败记录 | 第1轮真实R2旧快照恢复暴露FTS校验误报，未安装库/开门；第2轮Kiri不能detach首网络；第3轮内部首网络无外部路由，baseline无法读回。均保留失败，不计通过 |
| FTS恢复修复 | 最小本地复现已有reader在writer更新FTS后误报，writer与重开连接校验正常；完整Integrity/FK改用现有串行writer，未删除FTS检查。实际篡改FTS content仍拒绝，发布内容恢复后可搜索；定向race及Linux测试通过 |
| 真实R2已执行场景 | 第4轮83.57秒通过：独立快照及旧图真实写读/哈希、坏签名拒绝空库、事件远端失败保留本地封禁、重试、历史软件/合集下架重放、坏事件读失败关闭、坏快照拒绝、同库双复制者锁、进程暂停恢复、SIGKILL及不同空Linux卷恢复 |
| RPO/RTO | 2软件/1合集、487424bytes快照小样本，8个已确认标记丢1，观测RPO1.0758535秒；Linux restore/export/独立校验12.538秒，含启动及readyz/公开200/下载503共13.952秒。恢复后标记8条=暂停1+8-丢失1，13条审计含重放新增2条限制审计；会话撤销/租约清理/索引及图片引用正确，下载保持关闭。不是生产量或DNS/TLS/切流RTO |
| 网络测试范围 | 当前Kiri无法完成真实断网重连；显式pause fallback仅记process_pause_resumed，network_partition_tested=false。进程暂停不等于网络故障，真实断网仍是人工阻断 |
| 资源及工作区 | 所有本轮演练容器已确认停止，保留命名卷、测试UUID远端对象及本地报告；不下载软件二进制、不触碰生产。用户原有暂存凭据和无关改动保持不变，凭据未提交 |

### 重要技术决定

1. 优先修补已验证的应用工具链/依赖与可修补系统包；Litestream保持官方最新已验证0.5.18的API/配置，以新工具链重编。应用go.mod不影响Litestream自己的依赖，不盲目跨升级/抑制上游告警；需按实际调用及权限核验、修补或证明不适用后才能放行。官方版本及Debian依据已链接到报告。
2. SQLite完整性校验继续检查FTS、表/索引和FK，使用现有单写连接避免锁定版本reader缓存误报。没有自动修库、忽略坏索引或修改恢复门禁；发现损坏仍拒绝安装。此现象为当前环境复现，未声称上游已有补丁。
3. k6验收使用checks/threshold，使默认VU错误真正导致非零；实际负向302期望503退出99。压测runner新增锁错误总gate和阶段内存字段，首轮失败仍如实记录旧runner及旧candidate，没有追认最新脚本/镜像性能达标。
4. 灾备报告将网络故障、进程暂停、崩溃丢失窗口与恢复就绪耗时分开。RPO不是本地TXID或对象时间；回放新增审计不能当作恢复的业务标记。默认网络故障注入失败就失败，只有显式启用且匹配Kiri限制才运行有标识的部分覆盖。
5. APT随时间更新，发布按通过验收的镜像digest保存制品、扫描和版本清单，不承诺跨日期逐字节构建一致。宿主执行的灾备harness测试环境适配不改变镜像内业务二进制；最终Go业务修复已在上述candidate实际执行复制和恢复。

### 未关闭事项及人工上线阻断

- [ ] 开发定位并修复压力性能/readiness饥饿，在最新digest与目标2CPU/2GiB完整拓扑重新验证120秒及长时间内存趋势；不能放宽目标替代修复。
- [ ] 审核并处置Litestream及OS剩余告警，结合S3实际调用/非root只读容器权限；不以源码扫描0代替镜像扫描，不接受已证实可利用漏洞带病上线。
- [ ] 运维在支持故障注入的目标Linux主机执行真实复制进程断网、持续本地写入、自动重连及远端恢复；当前网络项未完成。
- [ ] 运维配置生产VPS、真实域名/TLS/Cloudflare动态绕缓存/可信代理，确认9090内部可见、媒体自定义域名及私有备份桶、最小权限独立读凭据。
- [ ] 部署并实际观察快照/restore-check定时器、告警送达及跨实际时间窗保留；在生产量和新主机完成含故障处理及切流的RPO/RTO，停旧写者及人工复核开门。
- [ ] 运营完成大陆移动/联通/电信及微信内置浏览器、图片和逐可信来源实测，配置可达反馈地址，完成备案/版权/许可证及第三方代理条款评估和来源审批。

上述阻断已同步delivery-plan，组合发布清单未勾选。本轮完成已授权的实验室验收实施与实际记录，P2上线阶段整体仍未完成。

### 最终交付审查

Verdict：`APPROVED`；Review gate：`PASSED`；Coverage：`COMPLETE`；Freshness：`FRESH`。Standard Mode，`CHILD_AGENT`，`PARTITIONED_PLUS_INTEGRATION`。Foundation7项、Recovery5项、Deployment8项，共20项互斥完整覆盖，最终独立集成核对同镜像/三二进制/扫描/实际恢复证据链及27项原始证据哈希，无新增未修复审查发现P0/P1/P2。该gate覆盖本轮验收工具、必要修复及记录交付；生产Launch仍为`BLOCKED`。

Target identity：`af8a2ef62a7f4828247615dcfc09d25cd331fa5d02f05c6ca6d656ad6242b2f3`，清单 `.local/p2-launch-final-target.json`；按path排序的 `{path,sha256}` 数组canonical JSON（sort_keys及紧凑分隔）SHA256。分区identity：Foundation `d55cac16970c2c1c516ec30095a322215aede917669c05db4fd7f9a80b0b4307`，Recovery `a958d179006c8c9b9cbddee547508e5cebcd810086ed3995f3c7dc9c1ee8abcb`，Deployment `58a814a7d65d78350d46b4af640dfcae1024d40eae4c3d396fa0fd5267b2a81f`。进度为独立review context，不纳入代码身份；汇总 `.local/p2-launch-verification.md`。

审查阻断修复2轮解决总gate漏锁错误、Docker取消后容器继续运行、RTO漏服务启动和k6默认VU抛错不使进程失败；另1次真实灾备发现的FTS校验问题已修复并完成定向/全量race、Linux构建、独立复审和实际恢复。Kiri网络故障注入能力限制明确保留为外部验收阻断，未用fallback伪装网络成功。代码、文档和证据最终哈希匹配；未再次提交、推送或部署上线专项。

## 2026-11-28 第三方安全告警处置

### 范围与技术决定

本轮按用户授权升级涉及告警的最新正式Go依赖，核实每项系统告警适用性，重建镜像、重扫并回归。基线 `.local/security-refresh-baseline/manifest.json` 保存此前未提交的上线验收改动；沿用 `11bca71` HEAD，不混入提交、推送或生产部署。schema4、业务状态/API及Litestream0.5.18配置协议保持。

- [x] 保持官方最新Litestream0.5.18源码，使用独立 `tools/litestream` tool module和完整go.sum锁定安全升级，按Go MVS构建，无fork/replace/exclude；不用`go install ...@version`绕过覆盖。CLI继续0.5.18以兼容既有精确门禁，build-info/二进制SHA及镜像digest区分安全重编。
- [x] x/crypto0.59、x/net0.63、compress1.20.5、mcp-go1.6、OTel核心模块1.47、go-jose4.1.9升级至当前最新正式版；应用x/net由0.62升0.63并联动对应x/sys/sync/text版本。LZ4撤回版4.1.23升级4.1.34，避免上游已记录的部分Read后WriteTo丢数据。
- [x] 额外核实静态内置SQLite：应用实际mattn为1.14.53/SQLite3.54.1；中间候选的Litestream modernc1.49.1仍为3.53.0，虽然Go扫描0，仍在CVE-2026-119373/119374/119379受影响范围。升级最新modernc1.63/SQLite3.54.1，未按“静态链接”直接豁免。
- [x] 新增工具实际查询最低SQLite3.54.0的安全门槛，运行3.54.1/FTS5/SESSION1通过；独立旧1.49.1临时模块跑同测试明确报3.53.0而退出1。Go漏洞库不一定覆盖内嵌C组件，因此保留独立门槛。
- [x] 双Go builder统一固定1.27.4-trixie，runtime固定Debian13.8-slim，更新发行版安全包；生产按验收digest使用。app/litestream/ops均cap_drop ALL、no-new-privileges、UID10001、只读根；测试harness和压力runner同步这些条件，Compose/env.example默认p2-security。
- [x] 逐项台账覆盖首次10个及新镜像13个不同OS CVE，共18个不同ID。首次5项已由发行版包修复，最终13项按当前服务路径/组件及权限条件判定不适用；保留52条原始HIGH包记录，未添加忽略文件或使用ignore-unfixed制造扫描0。

详细依据见 [安全处置报告](reports/security-refresh-2026-11-28.md)、[逐CVE台账](reports/security-refresh-dispositions.json)、[最终证据](reports/security-refresh-evidence.json)。旧上线报告数值保持为历史记录，并链接后续处置。

### 实际验证

| 检查 | 结果 |
| --- | --- |
| 应用验证 | Windows全量race/vet通过；新Linux镜像全量Go测试及server/ops CGO编译通过。根应用模块source与三个最终Linux二进制govulncheck finding均0 |
| 工具验证 | 升级后的tool source finding0，完整CLI构建通过；非root上游root/file/s3/cmd短测试33.901/0.029/4.156/11.557秒通过，测试前后go mod verify通过；官方测试和源码未改 |
| 失败记录 | 首轮上游权限用例因构建root能读取chmod000文件失败，改普通构建用户后通过；第二轮GCC12内部RTL/bbro崩溃，保留日志，转官方trixie builder并保持GoJieba源/优化参数后完整构建通过。中间0c72候选虽通过R2，但嵌入SQLite未修，因此未当最终制品 |
| 最终制品 | image `sha256:8f9aab2c4477a58acfa2d3613602395005dd5c1a620ffd323b8c88a927498fad`，manifest `sha256:41022c4bfea3a3aef7793ec00c46d38897edb1bc98497e40f6f83e61c750ee67`，tag `opensource-hub:p2-security`。三binary build-info和SHA在证据JSON |
| 原始镜像扫描 | Trivy0.76.2针对最终tar、vuln/HIGH+CRITICAL，退出1；OS52 HIGH、13个不同CVE，CRITICAL0；server/ops/litestream均0。与适用性判定并列记录，没有称原始扫描清零 |
| OS实证 | 最终dpkg：util-linux2.41.5-0+deb13u1、gzip1.13-1+deb13u1、zlib1:1.3.dfsg+really1.3.1-1+deb13u1；三个ELF无libacl/libssl/系统libsqlite3链接，Litestream静态。fstab只有注释；homed/homework不存在；Archive::Tar加载明确module not found；infocmp存在但无执行/输入路径 |
| 挂载/继承FD风险 | SUID mount仍存在，不能仅靠非root豁免；已依据实际NNP/CapBnd及空fstab/无调用路径排除当前特权挂载。nsenter --join-cgroup继承特权FD风险另按无nsenter/宿主cgroup操作流程判断，不以降权后的cap0单独排除 |
| 旧备份链兼容 | 新modernc1.63原生只读探针使用独立reader读回旧依赖run-04链，9.736秒、2软件/1封禁/8标记、integrityok/FK空，无远端写入；Windows仅为测试探针 |
| 新镜像真实R2 | 最新run-02，89.85秒PASS，最终8f9aab镜像完成复制、独立快照/媒体读回、坏签名/坏哈希拒绝、事件失败保留限制、历史重放、双复制者拒绝、pause恢复、SIGKILL和不同空Linux卷恢复。不能沿用旧候选证据，已重跑 |
| 恢复数据/范围 | 487424bytes小样本，8确认标记丢1，观测RPO1.0785463秒；restore/export/独立验证13.041秒，含服务启动和HTTP检查14.560秒。独立audit13/enable标记8/封禁app及合集各1/会话0/运行租约0/integrityok/FK空；下载默认关闭，实际503 |
| 实际权限和指标 | 新复制者与恢复server实际/proc状态UID四项10001、CapEff/CapBnd0、NNP1且rootfsRO。真实/metrics经过项目适配available、8允许标量、sync_error0、lag=null；没有用本地txid冒充远端lag |
| 配套检查 | Compose测试域名config --no-env-resolution --quiet通过，新增压力runner参数Python AST通过；本轮未做性能复测，旧50并发未达标结论保留 |
| 凭据与资源 | 用户原有暂存R2凭据/无关改动保持；凭据不进入提交、镜像或报告。全部本轮容器已停止，保留命名卷、UUID远端对象和诊断记录；不触碰生产，不下载软件二进制 |

### 当前结论和仍需完成事项

本轮涉及的Go依赖及内嵌SQLite已升级修复；最终13项OS原始告警完成当前受限Compose和固定调用路径下的不适用判定，原始记录仍保留。该判定绑定镜像digest、UID/caps/NNP/只读根和当前挂载/命令范围；新增root nsenter、fstab/宿主套接字、特权、本地工具或系统库调用必须重评，不能扩展成包级漏洞不存在。

- [ ] 既有压力性能/readiness饥饿修复及最新digest目标2CPU/2GiB完整拓扑重测，长时内存趋势。
- [ ] 真实网络中断重连：Kiri仍不支持首网络detach，显式pause fallback的network_partition_tested=false，不将进程暂停当网络通过。
- [ ] 目标VPS、真实域名/TLS/Cloudflare、媒体自定义域名及私有备份桶/最小权限，生产定时器/告警/保留期、生产量与人工切流RPO/RTO。
- [ ] 大陆三网/微信及备案、版权、许可证、第三方来源条款与逐来源人工审核。

安全处置不代表P2生产上线完成；整体Launch仍BLOCKED。当前未提交、推送或部署本轮改动。

### 本轮最终交付审查

Verdict：`APPROVED`；Review gate：`PASSED`；Coverage：`COMPLETE`；Freshness：`FRESH`。Standard Mode，`CHILD_AGENT`，`PARTITIONED_PLUS_INTEGRATION`。Foundation11项、Recovery5项、Deployment5项共21项互斥覆盖，并完成跨分区集成；当前交付无剩余审查发现P0/P1/P2，最终冻结目标未产生审查修复轮次。

Target identity：`ef809c6fff0a3564df13d47cb3a9f9c415974635a51103a5ec7751efdac2aa77`，清单 `.local/security-refresh-final-target.json`。以按path排序的 `{path,sha256}` 数组canonical JSON（sort_keys及紧凑分隔）SHA256计算。分区identity：Foundation `9856f2ad8a0620960e40999e518508452217b9b4bb5ec15dcdd99ad6e3567996`，Recovery `0d035512d3fac352611a04530c0e6ba97fa12c82d1d8e1c72df840b11391c501`，Deployment `65ed84b9521f475f6437e18ab99f07c5d8d14d46190cf33f112ff5c18545f42c`。进度作为独立review context，不纳入代码身份。

独立终审确认：32份原始证据及4份锁文件哈希、三个最终二进制和实际R2/权限/指标均绑定同一8f9aab镜像；18项OS CVE=5已修+13有条件不适用，依据充分。当前安全处置项可在指定digest和受限Compose/固定执行路径内关闭；raw Trivy仍52 HIGH/exit1，不能扩展为系统包自身已无漏洞。生产Launch继续BLOCKED，旧压力失败、真实断网及人工上线门槛保留。实施中root权限用例、GCC12内部错误及内置SQLite发现均有真实失败/修正记录，无跳过有效测试、屏蔽告警或伪造通过。最终未提交、推送或部署。

## 2026-11-28 定时运维、告警与图片库补齐

### 已完成

本轮先将此前P2上线验收与安全处置代码提交为 `872888e12c507e9044f86caf9823d26124b649c6`（`fix(launch): harden dependencies and add acceptance tooling`），随后以该HEAD及 `.local/ops-automation-baseline/manifest.json` 为基线完成本轮开发。用户原有暂存凭据及无关改动保留；未推送、未部署生产，本轮新增代码暂未提交。

- [x] 每日UTC02:00快照、02:30远端恢复校验、每5分钟监控的systemd service/timer；支持错过日历补跑、失败重试、每任务锁、超时后停止执行容器。运行中回执及12分钟异常中断告警，后台显示执行中。
- [x] `snapshot --temporary`完成一致性导出、本地校验、R2上传/哈希读回、最后上传manifest并保存精确target；定时任务结束清理自己新建的scratch，不删除远端或运行库。
- [x] `restore-check --latest`下载本代最后成功上传的manifest/gzip，核对可信哈希、真实数据库身份、完整性/FK/schema/表数量；错误保留上次成功。不同代际不继承成功，不选择桶中任意最新对象，不安装库或开启下载。
- [x] 通用HTTPS JSON告警webhook，可选Bearer；首次、异常变化、30分钟持续异常、恢复通知，投递失败下次重试且不推进去重状态，测试通知不改历史。覆盖备份回执/中断/过期、R2读取、Litestream指标与新增sync错误、WAL/磁盘、安全事件积压和重放状态。
- [x] 软件图片、文章封面、合集封面共用每页12张的图片库；取消全局最近100张限制；已关联旧图按ID补载。加载状态、错误重试、迟到响应隔离、图片失败保留关联，上传后刷新第一页，文章内翻页不触发表单保存。
- [x] 更新OpenAPI可选回执字段、env示例及[定时运维手册](scheduled-operations-runbook.md)，同步开发基线文档。

### 实际验证

| 项目 | 实际结果与范围 |
| --- | --- |
| Go | 首轮 `go test -race -tags sqlite_fts5 ./...` 与vet通过；最后变更后config/ops/admin/integration定向race及全仓vet通过（admin39.931s，integration1.791s），无弱化有效断言。默认跳过真实R2和常驻浏览器夹具 |
| 后端边界 | 上传成功/失败保留旧target、gzip/manifest损坏、R2读取失败、任务重复、实例换代、scratch清理；告警投递失败重试/去重/恢复/重复提醒/重定向拒绝/敏感信息不回显、计数重置、中断/磁盘/WAL阈值通过 |
| 前端 | pnpm build与lint退出0；lint仅原有button/badge的2条Fast Refresh提示，无新增告警；生成后台静态文件同步更新 |
| 真实浏览器 | 125图翻到第11页、首100外旧图icon1/文章cover2补载、软件/文章/合集选择保存重开；详情503时保存仍保留关联、重试成功、迟到旧ID不回显、列表503清除旧页并可重试、有效PNG上传后出现126并重置第一页；文章分页revision未变。375/390/768/1440无横向溢出，明暗移动截图已查看；最后35分钟超时配置下重启烟测旧图与表单，POST204正常停止，夹具54.50s PASS |
| Linux制品 | `opensource-hub:ops-automation`最终镜像 `sha256:4564250bcc245a9bdfcd437ce151a7273841be74f293335dd47d6e1cc08cecf3`，Docker构建内Linux全量Go测试及CGO server/ops构建通过，已有Litestream安全依赖与受限权限配置保持 |
| 真实R2/CLI | 最终run `63a759ad-8bcf-4c21-977f-1022419a3cb8`，10.44s PASS；真实R2上传/读回，Windows受控webhook接收resolved→firing→resolved且重复异常不重复发；最终镜像Linux命名卷实际执行snapshot与latest校验通过，使用默认同凭据读回，临时scratch清理、下载始终关闭。结果 `.local/automation-final-r2-report.json`/日志 `.local/automation-final-r2-test.txt` |
| systemd/Compose | Debian13.8隔离工具容器systemd257.13，安装真实docker.io unit后6项verify退出0，三个UTC日历各解析2个触发时间；Compose测试域名config --no-env-resolution --quiet退出0。没有宿主systemd PID1调度实跑、没有生产服务启用或跨24小时观察 |
| 失败与修正 | 浏览器fixture初次SQL误用articles时间字段，按当前schema修正；上传测试坏PNG被拒绝后改用夹具有效PNG成功。真实R2初次相对配置路径不适用go test工作目录，改绝对路径；初次监控空库未完成重放而正确告警，夹具明确确认全新空历史基线后通过。仅安装docker-cli时verify缺docker.service，安装真实docker.io包后通过。浏览器流程通过后常驻fixture碰到Go默认10分钟超时，手册改显式35分钟并重启核验正常停止，不把超时记录伪装成通过 |

原始日志、浏览器脚本/截图及冻结清单保留于 `.local/automation-*` 和 `output/playwright/media-*`。浏览器及本轮全部Docker测试容器均已确认结束，仅保留命名卷和UUID远端对象供追溯。该R2回归使用最新镜像，不能用早先193c/46b0候选结果替代最终证据；R2对象仅写入测试配置允许的UUID命名空间，未访问生产、未下载软件二进制。

### 技术决定与剩余范围

1. 用户确认“就用一个就行”，默认复用快照写凭据读回；可选独立reader配置仍保留，部分配置不混用secret。本轮报告明确 `shared_test_reader=true`、`independent_reader_write_denied=false`，不声称独立权限验收；这不是本轮开发阻断。
2. 以systemd调用已有ops工具，不增加后台守护服务或外部告警数据库。通用webhook使用Go标准库及已有状态文件，项目当前无需另部署Alertmanager；接收端需接受指定JSON并转实际通知渠道。依据[systemd.timer官方说明](https://www.freedesktop.org/software/systemd/man/systemd.timer.html)核实Persistent/UTC/随机延迟语义；无依赖版本升级或schema迁移。
3. 监控不伪造Litestream0.5.18未导出的远端lag；sync累计错误观察增量，无法替代真实恢复RPO。日校验只验证独立快照，不等同复制链、断网重连、重放和切流灾备。
4. 压力优化按用户安排留到下一步，既有50并发失败结论保留。生产定时器安装/真实通知渠道与外部失联检测、30天生命周期跨窗、目标机资源/TLS/Cloudflare、大陆三网/微信、备案与来源审核及真实断网/生产量切流灾备仍需上线验收；本轮未部署生产。

### 交付审查

Verdict：`APPROVED`；Review gate：`PASSED`；Coverage：`COMPLETE`；Freshness：`FRESH`。Standard Mode、`CHILD_AGENT`、`PARTITIONED_PLUS_INTEGRATION`。Recovery11项、Frontend14项、Deployment13项互斥覆盖38项，最终集成审查独立核对并集、接口调用、状态传播、生成资源及验证证据；无剩余P0/P1/P2，阻断修复轮0。审查中一项调度文案P2已修正并复审关闭，没有为通过而弱化测试或放宽门禁。

最终目标identity：`46693b9b52a9f0d15efe3dc861dad7c61477aeeeb127514ed87359f62cca49a8`，清单 `.local/automation-final-target.json`（按path排序的path/sha256数组canonical JSON，sort_keys及紧凑分隔计算SHA256）；Recovery `8d433029a3f01cb44caa74ecad1325bca902943fc307ae0d32508eed03563e4a`、Frontend `e1425884c79006b3a0b66d884772467e3cbb0f17d0476bc2f707bd01c6a1b218`、Deployment `f75d684a58af7b6c551cf54f43a04c6f5a98fc4b235311b089dbf5f70e25e369`。审查context `.local/automation-review-context.json`，53件原始验证产物哈希已独立核对。进度作为单独context，不纳入代码身份。

交付前再次核对38项内容与删除项均匹配，原有.gitignore及暂存凭据blob保持；仅此前代码提交为872888e，本轮新增实现仍未提交、未推送、未部署。生产上线整体仍受上述人工验收和既有性能项阻断。

## 2026-11-28 性能瓶颈与 readiness 饥饿修复

### 基线、范围与实现

先按授权将上轮运维/图片库改动提交为 `f6bc1da1935e8ad5a895d37157333133ee000992`（`feat(operations): automate recovery checks and paginate media`）。新任务基线 `.local/performance-baseline/manifest.json`；保持用户暂存凭据及无关修改，不推送、不部署生产。本节以最终固定镜像的完整拓扑实测为准，以下校准失败仍保留。

- [x] 通过SQL执行计划与Go CPU/连接等待剖析定位FTS逐软件重复执行、正文页读取及多次借用读连接形成的尾等待；没有把本地微基准当作正式压测。
- [x] FTS匹配显式物化，计数省略BM25；保持原权重、精确名称/别名优先、字面量匹配及稳定分页。slug/历史别名经索引定位；别名匹配集合只读取一次。
- [x] 软件及7组关联、页内文件来源在各自同一读事务中批量获取，保持页序、空数组、来源顺序和全部公开/审核/指纹/提供者版本校验；跳转继续实时查询。
- [x] schema5仅新增公开更新、精选、名称搜索及精确别名四个覆盖索引，避免筛选/计数读取大段Markdown；不改业务字段和数据。schema4增量升级和旧快照隔离恢复验证通过，原件保留、恢复下载闭门。
- [x] readiness独立query-only单连接，仍实时核对真实库、外部运维状态及重放门禁，2秒截止。测试占满业务读池仍ready，身份变更/重放未完/探针失效仍503。业务读池最终保持4、写池1；8读连接试验变慢后已撤回。
- [x] 压测支持Caddy+应用+真实R2复制完整拓扑、独立1/s就绪探针及零漏发门槛；启动预检、预热、正式阶段分别记录。停止CLI失败仍inspect/kill/复查，失败不放行，保留各服务cgroup/WAL和资源日志。

### 已执行的校准与失败

| 阶段 | 首页 p95 ms | 详情 p95 ms | 精确/中文搜索 p95 ms | readiness p95 ms | 结果 |
| --- | --- | --- | --- | --- | --- |
| 历史P2首测（应用2CPU/1GiB） | 11478.92 | 20748.01 | 9139.55 / 10399.00 | 饥饿失败 | 历史失败保留 |
| FTS修复后单应用120秒，591ecd候选 | 324.54 | 490.73 | 229.57 / 258.15 | 27.26 | exit99，首页/详情未达200 |
| 完整拓扑120秒，963b候选/两个索引 | 195.65 | 291.75 | 152.10 / 173.99 | 42.56 | exit99，详情未达200 |
| 完整拓扑120秒，15936候选/三个索引/读4 | 157.31 | 226.84 | 110.95 / 130.06 | 28.63 | exit99，详情未达200 |
| 完整拓扑120秒，3ebb候选/三个索引/读8 | 275.51 | 392.35 | 198.07 / 301.47 | 50.56 | exit99，扩大读池变慢，撤回 |
| 外置原生k6完整拓扑120秒，7ce候选 | 138.55 | 206.71 | 102.56 / 116.94 | 30.71 | exit99，详情未达200 |
| 外置原生k6完整拓扑120秒，7614候选 | 138.21 | 197.07 | 91.93 / 105.73 | 40.92 | 短测PASS，不能替代长测 |
| 同7614镜像900秒 | 143.96 | 205.64 | 94.11 / 108.33 | 33.83 | exit99，详情未达200；其余门槛通过 |

前四轮校准由k6与服务共享Kiri的2个vCPU，后续明确改用VM外的Windows原生发生器。其原始结果保留于 `.local/performance-load-first-ready`、`.local/performance-stack-short-01/02/03`，未放宽首页/详情200ms、搜索500ms目标。另将全部筛选改为IN集合的局部试验导致SQLite改走主键回表，列表微基准从约1.9ms恶化到89ms，已撤回该筛选策略，保留实测有效的别名集合优化。

首轮Windows微基准中文搜索约399.7ms，最终索引/批量候选约8.2ms，精确搜索96.0ms→约2.2ms；数据集及平台与正式Linux压测不同，仅用于定位。完整HTTP诊断15秒50并发中SQLite/CGO约94% CPU、累计读池等待约693秒，证明主要CPU开销仍在SQL，不按猜测修改Markdown安全过滤或模板转义。

语句缓存试验：依据[锁定驱动官方源码](https://github.com/mattn/go-sqlite3/blob/v1.14.53/sqlite3.go)核实_stmt_cache_size后，本地15秒HTTP吞吐从14971降至8148，已完全撤回；没有为省编译而缓存结果。另精确别名覆盖索引本地SQL从约6.8ms降至6.3ms，加入未发布schema5；slug解析与完整读取改共用一读事务，减少详情二次排队。所有这些微基准只用于定位，新候选继续执行同条件完整拓扑120/900。

### 正式验收结果

最终不可变镜像 `sha256:2c958b3a0843762aeb66b6682f237da082ee4d96bea1db99d92c31dc59fd8b07`，同镜像依次执行独立120秒/900秒；各轮preflight、20秒预热、正式负载均exit0，总脚本gate通过。5000软件、100000安装包元数据、4500公开索引，50业务VU无think time、七类请求均匀轮换，另每秒readiness与真实Litestream指标抽样。没有放宽200/500ms目标。

| 负载 | 首页p95 ms | 详情p95 ms | 精确搜索p95 ms | 中文搜索p95 ms | readiness p95 ms | 脚本gate |
| --- | --- | --- | --- | --- | --- | --- |
| 120秒 | 137.55 | 184.91 | 92.85 | 106.22 | 45.64 | PASS |
| 900秒 | 148.26 | 193.36 | 95.69 | 108.03 | 29.95 | PASS |

- [x] 两轮全部业务状态/no-store/来源检查成功、HTTP失败率0、漏发0、复制sync累计错误0。900秒readiness共901次，检查失败0；锁错误0。
- [x] 最终数据库5000/100000/4500保持，integrity_check=ok，外键错误0。app/复制者/Caddy均正常退出0、未OOM、清理无错误，资源日志与卷保留，不删R2测试对象。
- [x] 全仓race/vet退出0；catalog/web/admin及database/ops/catalog定向race通过；最终Linux构建全量Go测试与CGO server/ops通过。原有Python5例（退出确认/超时kill/loopback/原生回收）通过，真实漏发负例25次触发exit99。未修改前端，无新增前端契约。
- [x] 核心21项、工具5项、文档8项独立分区及最终跨分区集成审查通过。源码冻结identity：core `8a6e3b83f297284e35ca87620c47ef4b473a42500a1efce10b5b8c126093387b`、runner `edf66d92fa533e8ab3d8ccf9cd0928e68c5df56045ddab90f09bdf3eb33ec6d6`。

900秒聚合当前内存最小/中位/最大 302.45/328.56/342.47MiB；最后5个60秒窗口中位范围333.63–337.79MiB。完整窗口及各服务历史峰值见[性能报告](reports/performance-2026-11-28.md)，不把15分钟观察推广为无限期无泄漏。原生Windows发生器v1.8.3在目标VM外、临时loopback端口、默认配置/遥测禁用；官方ZIP/二进制SHA、CPU/工作集采样与原始summary/日志哈希见[结构化证据](reports/performance-evidence.json)。此前失败、错误候选及撤回方案均保留。

### 未关闭的上线条件

- [ ] 目标物理2vCPU/2GiB VPS复测：本次Docker宿主实际2CPU/31.22GiB，app1GiB+Litestream384MiB+Caddy128MiB服务总限1.5GiB，未验证2GiB系统内核/页缓存与生产完整配置；同步导入/编辑/定时快照重叠负载亦需另验。
- [ ] 更换或重建最终生产候选digest后重新安全扫描；真实域名/TLS/Cloudflare、媒体域名与备份权限、真实断网、生产量恢复及切流RPO/RTO、定时器/告警/保留时间窗，以及大陆三网/微信、备案/版权/逐来源审核。当前2c958b3a的后续复扫已完成，见下一节。

此前运维/图片库代码已提交f6bc1da，本轮性能实现尚未提交、未推送、未部署生产；用户原暂存凭据及无关修改保留。生产Launch仍BLOCKED，物理2GiB及人工发布门槛维持未勾选。

### 交付审查

当前性能交付Verdict `APPROVED`、Review gate `PASSED`、Coverage `COMPLETE`、Freshness `FRESH`。Standard Mode，三个分区及集成都使用 `CHILD_AGENT`，策略 `PARTITIONED_PLUS_INTEGRATION`；21+5+8互斥完整覆盖34项，无剩余P0/P1/P2。阻断修复1轮：漏发迭代纳入零容忍门禁，停止CLI超时仍kill/inspect确认；已定向复验并复审通过。压测校准失败与撤回试验不计审查修复轮。

最终target identity `56280373dc81b07cf261ce97514d38b465e8dbcd3891394a183bbffd783bf45c`（`.local/performance-final-target.json`），docs分区 `44cc48e15f7f8544cf0e3074188c8e94eedda9ee6887a9e864b09e74561b6c56`。进度为独立context，不参与代码身份计算。独立集成核对31件验证产物、完整summary/资源样本/窗口与7次校准记录，身份及数值一致；原有.gitignore和暂存凭据blob保留，交付文本凭据泄露检查0，本轮全部压测容器已停止。上述批准仅覆盖当前性能交付，生产上线仍受前述未完成项阻断。

## 2026-11-28 性能制品安全复扫与回归

### 提交与固定制品

先按授权提交上轮性能优化35项为 `c9e40b3e37e3f8ae8e36308241883a705a26845c`（`perf(public): optimize queries and isolate readiness probes`），原有暂存凭据、.gitignore及无关工作保持。新任务基线 `.local/security-rescan-baseline/manifest.json`。

本轮直接复扫已通过120/900秒压测的 `sha256:2c958b3a0843762aeb66b6682f237da082ee4d96bea1db99d92c31dc59fd8b07`，没有重建、升级依赖或修改运行代码，继续使用同一性能制品。Docker构建上下文排除.git，Go build-info无VCS字段；以immutable image ID、tar/三个二进制SHA、性能冻结清单和提交建立可追溯关联。

### 已完成和实际结果

- [x] Trivy0.76.2使用新独立卷下载数据库；UpdatedAt `2026-11-28T07:04:51.381284779Z`，DownloadedAt `2026-11-28T08:06:54.387006624Z`。按既有发布门槛HIGH/CRITICAL扫描OS及三个Go产物，原始报告ImageID与固定制品一致。
- [x] 原始扫描仍exit1：52条OS HIGH、0 CRITICAL、13个不同CVE，与上次集合相同。逐项联网核实官方触发条件及当前镜像组件/执行路径，当前受限部署无剩余适用HIGH/CRITICAL；系统包自身仍受影响，未添加ignore/VEX或隐藏记录。
- [x] 应用源码、显式上游Litestream命令包、提取的Linux server/ops/litestream共5项govulncheck均0 finding；JSON已解析全部finding并保存SBOM，工具root确认为`github.com/benbjohnson/litestream/cmd/litestream`。两个Go模块verify通过，pnpm audit各严重度0，锁文件不变。
- [x] 同digest组件调查：服务ELF无libssl/libacl/系统libsqlite3链接，Litestream静态；fstab无授权条目、homed/homework和Archive::Tar缺失，infocmp存在但无调用路径。app mattn1.14.53、tool modernc1.63.0，嵌入SQLite3.54.1最低门槛count1通过。

| 回归 | 实际结果 |
| --- | --- |
| 上线安全 | `TestLaunch` race/count1通过：109个匿名/缺CSRF路由场景、公开XSS/SQL注入/跳转/路径遍历/私有字段及跨源错误泄漏 |
| 相关模块 | auth/download/security/media/database/ops/catalog/web共8包race/count1通过；包含实际DNS/IPv6拨号地址、来源停用/指纹、上传、恢复、四索引及readiness；vet退出0 |
| 最终镜像真实R2 | 新run `84a4da0e-ea2f-49f4-b685-1d94a43697d7`，96.54秒PASS；503808bytes小样本快照、媒体读回、坏签名/哈希拒绝、事件失败仍本地下架、历史封禁重放、双复制者拒绝、崩溃后空新Linux卷恢复、会话撤销/租约重置 |
| 恢复结果与权限 | 8个确认标记丢0、观测RPO0秒（仅本样本）；恢复导出/独立校验14.581秒，含服务启动/HTTP共16.670秒，不含人工切流。readyz/公开页200、下载503；实际app/复制者UID四项10001、CapEff/CapBnd0、NNP1、只读根true |
| 保留边界 | 明确pause fallback，network_partition_tested=false；真实断网未验收。用户已允许测试读写复用同凭据，不声称独立只读权限通过。测试仅新UUID前缀，不删远端对象 |

13项详细依据、安装包版本及官方链接见[新台账](reports/security-rescan-dispositions.json)，扫描/运行与原始产物哈希见[结构化证据](reports/security-rescan-evidence.json)，完整结论见[复扫报告](reports/security-rescan-2026-11-28.md)。该判定仅覆盖当前digest、UID10001/cap_drop ALL/NNP/只读根、固定命令及挂载；增加root nsenter、授权fstab、宿主FD/socket/device或系统库/ACL/terminfo/Perl入口必须重评。OpenSSL3.5.9仍未修复两项QUIC公告，不能把计划12月1日发布的修复当作已安装；nsenter预开FD风险也不能只靠cap0/NNP排除。

### 失败记录、决定与剩余范围

1. 首次扫描器/tmp256MiB不足，DB解包中止且无report，失效exit1未计漏洞结果；改独立卷TMPDIR后完整扫描生成report，原始漏洞exit1另行保留。首次回归命令误含不存在的internal/outbound，已改为实际8包并以count1重跑通过。
2. 工具模块初次`./...`源码扫描仅覆盖包装根/stdlib，未算生产工具覆盖；补扫显式上游命令包并核对SBOM及完整传递依赖。源码扫描在Windows，最终Linux产物另逐一binary扫描，内嵌C SQLite另按官方公告与实际版本验证。
3. 没有新增适用告警；这52条记录均无FixedVersion，按具体部署完成不适用评估。未为扫描清零改变依赖或制品，既有性能数值保持。当前2c958b3a的安全复扫待办可关闭；重建/换digest必须重新扫描。
4. 物理2vCPU/2GiB VPS、真实域名/TLS/Cloudflare、真实断网、生产量恢复切流、生产定时器/告警/保留时间窗、三网微信及备案/来源条款等仍未完成，生产Launch继续BLOCKED。

本轮新安全记录尚未提交，未推送、未部署生产；相关测试容器已确认停止，保留卷和UUID远端对象。用户原暂存凭据及无关修改仍保持。

### 验收记录审查

本轮无新增运行实现或可执行契约变更，新增代码审查为 `Review not required`；上轮性能实现已完成原独立审查并按授权提交。7项安全验收记录另经 `CHILD_AGENT / FULL_SCOPE` 独立审查，Verdict `APPROVED`、gate `PASSED`、Coverage `COMPLETE`、Freshness `FRESH`，无剩余P0/P1/P2，阻断修复0轮。

目标identity `e5c0e7a54ebdb00d5affec7372ee32abe788f92d92994b6dab591ca95159caa9`（`.local/security-rescan-target.json`）；进度作为独立context。核对44项context、21件原始产物、52包记录逐字段、5项Go扫描与显式工具root/114模块、当前镜像实际服务权限及恢复数据字节哈希，全部一致。导出tar留在远端扫描卷，审查核对其执行脚本与哈希记录，未独立重读整份tar；三个本地二进制和恢复数据已直接重算。交付文本凭据泄漏检查0，原暂存凭据blob/.gitignore保持；当前digest安全复扫项关闭，生产Launch仍BLOCKED。

## 2026-11-28 公共前台按 OpenUse 参考页重做

用户反馈现有UI没有达到照搬参考页的要求，本轮在既有Gin SSR公共前台替换结构与样式，保留本站品牌和业务契约。未提交本轮代码、未推送、未部署生产；不改变既有生产Launch阻断结论。

### 已完成

- 直接采集 https://openuse.app/zh 的桌面/手机、浅色/深色、菜单、分类和详情渲染及资源，使用同viewport截图成对对照。首页改为居中首屏、计数pill、576px搜索框、分类胶囊、最近更新优先、三列紧凑软件卡片；手机单列及折叠菜单。
- 详情正文与336px侧栏分列，手机侧栏前置；文件行收紧，保留平台/架构筛选、历史版本、版本说明和校验。侧栏只从当前页显式推荐的公开文件及已eligible来源投影下载按钮，优先已有健康推荐来源，其次官方来源，不推断URL。所有下载继续走原Resolve实时校验，保留官方/授权镜像/第三方身份。
- 分类、仓库、stars取已加载数据；首页新增一次按分类聚合，仅统计published+approved，未增加N+1或缓存。真实计数、许可证和值均来自当前数据，没有伪造原站总量。
- 使用现有Radix Sand/Olive/Green色阶，系统字体，0.5px边框。删除公共站不再使用的Geist字体产物；后台构建保持。新增Lucide/Feather完整许可随模板嵌入。
- 保留外观浅色/深色/跟随系统三态；aria标签报告当前及下一状态。粗指针设备关键触控区域至少44px；最窄320px头部不溢出。隐藏搜索submit退出Tab顺序，保留Enter提交。

### 实际验收

| 检查 | 实际结果 |
| --- | --- |
| 前端 | pnpm --dir web/admin build 通过；lint exit0，保留原后台button.tsx/badge.tsx两条FastRefresh warning |
| 回归 | go test -race -tags sqlite_fts5 ./internal/admin ./internal/web ./internal/site ./internal/download 通过；site无独立测试。此前同轮catalog/taxonomy race通过。最终隐藏按钮模板改动后相关Public搜索/别名/历史/投影5组count1回归通过4.103s |
| 新增行为测试 | 三项：公开分类计数与元数据隔离；侧栏仅eligible来源且受下载开关/禁用来源约束；多平台只投影显式推荐文件，隐藏文件立即消失 |
| 编译运行 | server.exe、ops.exe和最终preview-handoff.exe编译通过；隔离演示服务只监听127.0.0.1，公共HTTP18448、后台TLS18447，合成数据与本机图片存储，无真实R2/GitHub调用 |
| 视觉与交互 | 1440×1000、390×844逐对比较首页/详情/菜单/深浅色；320px scrollWidth305≤320，390px375≤390，768px两列352；无水平溢出。三态切换、搜索OpenCode1项、分类2项、历史页、合集、替代方案与反馈入口实际浏览器可用 |
| 触控/键盘 | CDP触控模拟确认pointer:coarse=true，筛选按钮/来源按钮/校验/侧栏/面包屑/标签等目标至少44px，最窄标签宽44。Tab从搜索框进入分类，未落到隐藏按钮。模拟已恢复 |

完整比较与保留差异见根目录 design-qa.md。品牌和演示数据、现有功能模块、Radix配色映射、44px触控及文件来源标识均与原站存在有意区别；没有新增网盘提取码、在线哈希或自托管/插件等非首版独立模块。本轮没有重新做最终容器安全扫描或全量压力测试，因此不能把此前镜像digest的安全结论套到本次新构建；本次仅供本机界面验收。

### 交付审查

code-delivery-review独立只读实现分区审查已通过，CHILD_AGENT / FULL_SCOPE，Coverage COMPLETE，目标identity cb17f652cd8bf7c1e7f7bd2c0d5615c73d7c7cd46e0b37d605f05db443ecd315（.local/openuse-ui-target.json，16项，9实存/7删除）。发现的44px触控P1、系统外观入口P2、隐藏搜索焦点P2均已修复并验证，无剩余实现发现。本文新增段落及design-qa.md作为交付context另行核验，不扩展到此前安全验收未提交文档。原暂存凭据blob及无关工作区修改保留。

## 2026-11-28：公共页面逐页对照续验（仅本机）

已按用户要求继续覆盖目录、更新、分类、软件详情、历史与指定版本、合集列表/详情、替代品列表/详情、关于、反馈及错误/空态；没有只改首页。逐页原站参照、截图比较及保留差异追加在根目录 `design-qa.md`。

- 目录统一面包屑、30px标题与紧凑节奏，复杂GET筛选使用原生details且有筛选时自动展开；保留全部URL字段。
- 替代品列表改4/2/1列条目并显示公开成员计数，详情增加当前页对比表；合集保留真实封面与推荐理由。计数单次有界批量查询，仅published+approved；软件卡片补齐已有taxonomy投影。
- 详情侧栏340px，1024px以下单列；分类/关系移入正文，文件按平台分组展示，历史/指定版本补齐面包屑。只重排当前分页中已有公开文件，下载来源身份/门控及实时Resolve保持。
- 关于/反馈移除首页hero，改用原站文本/反馈栏的排版；页脚、字体、边框、空态和长短页滚动条槽一并修正。
- 本轮更具体的配色对照要求覆盖上一轮保留色差的决定：页面/卡片/品牌/深色底使用原站实测基础值，语义颜色继续Radix，不引入新依赖或热链。

| 验收 | 实际结果 |
| --- | --- |
| 前端 | `pnpm --dir web/admin build`通过；lint exit0，保留原后台button/badge两条FastRefresh warning |
| 相关回归 | `go test -race -tags sqlite_fts5 ./internal/admin ./internal/web ./internal/site ./internal/editorial ./internal/download` exit0；admin45.033s、web12.186s，editorial/download通过，site无独立测试 |
| 新增行为测试 | 公开成员计数/对比表排除hidden与pending、即时下架；同平台文件分组唯一且筛选有效，两项count1通过2.074s。首次实现编译发现重复投影定义，合并后相关套件通过 |
| 编译运行 | server、ops、本机preview均成功；最终CSS边界修复后前端及server/preview重新编译。维持loopback隔离演示，无真实凭据接入 |
| 浏览器 | 桌面1440×1000与手机390×844原站/本机同输入比较；手机触控实开13路由，全部scrollWidth375≤390。320长分类名换行不越界，scrollWidth305≤320；对比表在自身容器滚动 |
| 可用性边界 | 长分类名、Star0短链接两项P2修复；实际链接44×44，CTA48px；触控面包屑留白补偿，分类标题y133；来源下架/下载门回归有效 |

原站没有站内历史页、其about路由404，本站对应页使用已观察的版本信息区/长文本排版；反馈沿用原联系入口，不新增表单后端。原站没有对应的本站合集模型，按目录组件对齐，未虚构新模块。未重新跑全量压测或容器扫描，不把此前镜像digest结论套到新候选构建；暂不部署生产。

本轮独立只读code-delivery-review实现审查：CHILD_AGENT / FULL_SCOPE，Coverage COMPLETE，最终identity `3c1cd90c0fd07874de6c6e83971304fb797c0c63f2cbc601ed11b1676f1c4c92`，11项相对 `.local/public-pages-baseline/files/`的改动（9实存/2删除），两个P2均已闭合，无剩余P0-P3。本文新增段与design-qa续验作为交付context核对；上轮实现和安全验收文档、原暂存凭据及其他无关修改保留。未提交、未推送。

## 2026-11-28：后台仅密码登录与防爆破（仅本机）

按本轮要求移除后台用户名输入及登录/会话接口中的username。密码统一由私有 `deployments/app.env` 的 `ADMIN_PASSWORD` 配置，通过现有 Compose `env_file` 注入，不新增依赖和配置加载器；示例见 `deployments/env.example`。直接运行二进制时由启动器注入同名环境变量，程序不自动读取工作目录中的env文件。密码16–1024 UTF-8字节、无默认值，缺少或无效配置拒绝启动。真实密码不进入仓库、镜像、API响应或日志，配置序列化排除密码。

`ops init` 不再接收用户名、密码参数或标准输入，只建立内部固定管理主体ID1；保留现有admins表及审计外键，避免无必要的迁移。应用启动时依据配置验证/更新Argon2id缓存哈希；旧数据库中的密码不是另一种登录凭据。修改密码并重启会原子更新哈希、清空旧会话；相同密码重启保留有效会话，灾备恢复仍以目标环境配置为准。保持12小时会话、随机令牌摘要存储、登录轮换、Secure/HttpOnly/__Host Cookie、SameSite=Lax、同源及CSRF验证。

防爆破复用数据库持久化固定15分钟窗口：所有登录尝试（含成功）每IP最多5次、全局最多30次，密码校验并发最多2个。超限429及 `Retry-After: 900`；重启和密码变更不清零，窗口到期恢复。默认忽略伪造的X-Forwarded-For/X-Real-IP；代理后区分访客需仅信任真实代理CIDR，并限制直连应用端口。OpenAPI、内容/初始化/恢复手册与配置示例已同步更新。

| 验收项 | 实际结果 |
|---|---|
| 认证与配置 | 新增配置密码初始化、旧密码拒绝、改密撤销旧会话、相同密码重启保留会话、无效配置不改变会话、缺失内部主体拒绝启动、配置序列化不泄露密码测试，通过 |
| 防爆破 | 5次后拒绝正确密码、重启不能绕过、900秒边界恢复；40个并发预留严格只接受5个，同全局30次上限均通过；密码校验槽满立即429；伪造代理头及Retry-After API回归通过 |
| 全量回归 | `go test -race -tags sqlite_fts5 ./...` exit0，admin35.790s，auth前次race执行4.212s且最终缓存通过，ops及恢复/搜索测试通过；外部R2专项为显式opt-in，本轮未接入真实桶 |
| 接口契约 | 仅password登录，携带旧username字段400；会话无username，OpenAPI路由/响应验证通过。初次执行发现YAML描述冒号解析失败，改块文本后全量回归通过 |
| 前端与编译 | `pnpm --dir web/admin build`、`pnpm --dir web/admin lint` exit0，保留原button/badge两条FastRefresh warning；server、ops以 `sqlite_fts5 nomsgpack` 构建通过，前端嵌入产物同步更新；公共前台产物哈希不变 |
| 浏览器 | 实际打开登录页仅一个密码框；错误密码显示“密码不正确”；正确密码进入11款软件列表，刷新会话保持，退出后回到登录页，无需用户名 |
| 验收启动器兼容 | 独立审查发现压测/灾备启动器缺少新必需密码配置的P1，现为隔离fixture和灾备子进程分别注入测试密码，Docker参数只传环境变量名。Python unittest 6项通过（0.009s），包含实际main启动命令截获、隔离密码覆盖宿主密码、不在参数暴露密码；integration race回归6.634s通过，包含恢复路径/secret参数校验。没有运行长压测或真实R2演练 |
| 本地预览 | 重新编译并启动隔离合成fixture，`http://localhost:18448/admin/`；公共页仍为同端口 `/apps`。仅localhost测试使用浏览器支持的Secure-cookie本机例外，未放宽生产HTTPS/Cookie策略，无真实密钥接入 |

本轮未提交、未推送、未部署生产，未重新压测或容器扫描。此前UI/安全验收未提交内容及原暂存凭据保持原样。

本轮认证实现继续采用[Go Argon2id API](https://pkg.go.dev/golang.org/x/crypto/argon2)，本机预览Secure Cookie例外依据[MDN Set-Cookie](https://developer.mozilla.org/en-US/docs/Web/HTTP/Reference/Headers/Set-Cookie)。

交付审查：APPROVED，CHILD_AGENT / FULL_SCOPE，Tier3，Review gate PASSED，Coverage COMPLETE（29/29），Freshness FRESH，最终identity `a357710de619c4c51ea793b3351cc0d9d3d712ed2ca3373c504099f7e47b4ca4`（`.local/password-auth-target.json`）。自动修复1轮，启动器密码注入P1已RESOLVED，跨模块复审通过，无剩余P0–P3。独立审查核对本轮基线及全部实现/配置/契约/生成产物；原暂存凭据blob和此前工作保持不变。

## 2026-11-28：详情下载区按用户截图重排（仅本机）

已移除软件详情及指定版本页的“平台/架构/当前系统”筛选UI和未使用的Alpine assetFilter。原站下载按Windows、macOS、Linux及其他平台分组，文件行显示文件名、格式、已知架构、推荐星标、musllinux文件提示、已有SHA-256摘要与可展开的完整值、十进制MB大小和图标下载入口。没有上游SHA-256时不虚构摘要。桌面采用60px紧凑文件行和32px平台标题；新样式使用Radix颜色、0.5px边框，手机触控下载44×44。

目录搜索筛选及既有HTML URL/API筛选契约、推荐优先/文件名/ID顺序、24条分页保留。官方下载仍走 `/download/:asset/:source`，已审核镜像/第三方来源保留明确标识，已关闭门禁或停用的来源不出现下载链接；没有绕过安全状态直接拼原始URL。无新增依赖、数据模型或业务状态变更。

| 验收项 | 实际结果 |
|---|---|
| 前端 | `pnpm --dir web/admin build` exit0，公共产物 `main-CFfsi6Pp.css` / `main-DsAg3E5z.js`，后台密码登录产物保持原样；`pnpm --dir web/admin lint` exit0，原button/badge两条FastRefresh warning仍在 |
| 相关回归 | `go test -race -tags sqlite_fts5 ./internal/admin ./internal/web ./internal/site ./internal/download` exit0，admin49.267s、web6.551s，site无独立测试、download缓存通过 |
| 重要行为 | 新增详情/指定版本无筛选、平台排序、文件格式/推荐/musl、短/完整SHA-256、MB和下载无障碍名称、停用来源/关闭门禁回归；旧URL筛选和侧栏推荐测试有效。最后仅CSS修正后相关公开页面回归count1通过4.186s |
| 视觉复验 | 参考图与真实浏览器截图统一732px内容宽对比，首轮发现标题灰底和行高P2，修复后复拍通过；桌面1440×1000、手机390×844和320×844实开，最终320触控+展开64位校验仍无横向溢出，下载44×44，控制台error为空。过程见 `design-qa.md` |
| 编译运行 | server和隔离preview重新编译成功，本机 `http://localhost:18448/apps/yt-dlp#downloads` 已启动并保留。视觉数据为隔离合成fixture，SHA前缀取自截图、其余为测试零值，不代表真实yt-dlp文件校验值，无真实R2凭据接入 |

未提交、未推送、未部署生产；未重跑长压测、真实R2演练或容器扫描。此前密码登录、UI及安全任务的工作区状态和原暂存凭据保留。

本轮交付审查：APPROVED，CHILD_AGENT / FULL_SCOPE，Tier2，Review gate PASSED，Coverage COMPLETE（10/10），Freshness FRESH，identity `3175b238c09f7295c256a1ea6c1b10f23d3c3fdf419680feee9499f01e6a5a3b`（`.local/detail-download-target.json`），阻断修复轮次0，无剩余P0–P3。独立复核同宽参考/渲染对照和手机截图，文档结果与实际验证一致。

## 2026-11-28：软件详情整页对照原站（仅本机）

本轮覆盖下载区以外的完整详情：面包屑/图标/页头及标签、介绍正文与现有截图、多分类/替代关系/标签/合集、推荐下载侧栏、版本链接/日期/官网、版权与授权面板、真实同类软件及报告问题入口。对照实际OpenUse yt-dlp与OpenCode页桌面首尾和手机顺序，没有只修改下载区。

正文/间距/侧栏对齐724/40/340px，区块节奏40px；页头30/36标题、18/28描述和图标64px，平台顺序Windows/macOS/Linux，正文Radix色阶混合对齐原站约64灰度，浅色/深色均复验。侧栏元数据统一SI大小与格式，保留真实来源、架构、内部指定版本链接、中文日期和官网域名。镜像/第三方主按钮同时显示来源类型和平台，继续走既有审核与Resolve门禁；原站下载区无筛选及24条分页不变。

版权面板只投影实际许可/项目组织/仓库/官网，不虚构核对日期、授权结论或未知许可证的“开源”标记。通过既有公开Catalog列表最多取4个候选，排除当前软件并展示至多3个同主分类条目，隐藏/待审/无关分类不进入推荐。复用现有卡片与R2图片，不新增依赖、Schema或公共API。

| 验收项 | 实际结果 |
|---|---|
| 前端和编译 | `pnpm --dir web/admin build` exit0，公共产物已更新，后台产物不变；`pnpm --dir web/admin lint` exit0，原button/badge两条FastRefresh warning保留；server与隔离preview重新编译成功 |
| 相关完整回归 | `go test -race -tags sqlite_fts5 ./internal/admin ./internal/web ./internal/site ./internal/download ./internal/catalog` exit0：admin44.234s、web12.231s，site无独立测试，download/catalog缓存通过 |
| 新增/修复行为 | 多分类、真实许可/日期/版本链接、同类软件排除自身/隐藏/待审/无关类别、最多3条和空态通过。独立审查P2短链接及非官方主按钮平台回归已修复；修复后相关race count1 11.040s通过，覆盖真实provider及source审核/摘要/健康状态推荐分支、侧栏和下载门禁 |
| 视觉验收 | `design-qa.md` 本轮final result passed；真实原站/本机同宽桌面、手机、深色配对截图，390/320触控无横向溢出。v1.0 44×44、MIT许可47.85×44；桌面正文/侧栏与整页下方内容均实看，控制台error为空 |
| 本机运行 | `http://localhost:18448/apps/opencode` 已重启并保留，yt-dlp/历史/指定版本路由继续可用。仅合成fixture，无真实R2凭据接入；演示说明、大小和摘要不代表实时上游 |

未提交、未推送、未部署生产，未重跑长压测/真实R2/镜像扫描；保留之前各轮改动及原暂存凭据。

本轮交付审查：APPROVED，CHILD_AGENT / FULL_SCOPE，Tier2，Review gate PASSED，Coverage COMPLETE（9/9），Freshness FRESH，最终identity `eee2515ab9bdce235d710579cd6a95b0bbf65051554f01c94a7858c735d75172`（`.local/detail-page-target.json`）。修复1轮，两项P2已闭合，剩余P0–P3为0；独立查看桌面、手机、深色及下半页截图，最终源码/生成产物与审查目标一致。

## 2026-11-28：首页、分类与软件目录继续对照（仅本机）

此前公共UI调整已单独提交为 `249366e`（`fix(public): align public pages with OpenUse reference`），包含详情及此前公共页面交付。提交候选隔离导出后，admin/web/site/download/catalog相关race回归通过；没有把密码认证、安全处置或原暂存配置纳入。

本轮继续对照实际OpenUse首页、开发工具分类及首页展开/搜索网格，完成首页计数胶囊、软件卡片图标背景和内边距、淡阴影、分类行高、描述行距、平台标签与统一显示顺序。分类和软件目录使用可换行标题/筛选工具栏，展开筛选独占下一行，解决窄屏长标题与入口重叠风险。使用现有Radix token、0.5px边框和系统字体；既有公共GET筛选/分页、审核状态、下载门禁及后台功能保持。

| 验收项 | 实际结果 |
|---|---|
| 前端与编译 | `pnpm --dir web/admin build`、`pnpm --dir web/admin lint` exit0；lint仍为原button/badge两条FastRefresh warning。公共产物 `main-CTjeNSXX.css` / `main-G6XavIQC.js`；server和隔离preview均以 `sqlite_fts5 nomsgpack` 编译通过 |
| 相关完整回归 | `go test -race -tags sqlite_fts5 ./internal/admin ./internal/web ./internal/catalog ./internal/editorial ./internal/download` exit0，admin39.267s，其余缓存通过；`.local/catalog-ui-tests-final.log` |
| 新增重要回归 | 首页/目录/分类卡片Windows→macOS→Linux显示顺序、原生GET表单契约、26条筛选结果24+2分页及前后URL参数保留通过；首页计数仍只计公开审核通过内容 |
| 浏览器 | 1440×1000首页/分类/目录及明暗配色实看；390px首页与展开筛选结果、320px长分类无横向溢出和标题重叠；实际筛选OpenCode结果1项、重置及空态有效。配对截图及差异依据见 `design-qa.md` 和 `.local/catalog-ui-qa/` |
| 本机启动 | `http://localhost:18448/` 已重编重启；分类 `/categories/development`、软件目录 `/apps`、后台 `/admin/` 同端口可用。继续使用隔离合成fixture，无真实R2凭据接入 |

原站未发现独立全软件目录页面，按实际观察的首页展开网格和分类页面复用视觉结构，本站保留既有筛选分页。手机44px触控、本站品牌及真实/演示数据差异明确保留，不虚构开源标识或原站数量。本轮新增修正暂未提交、未推送、未部署生产；未重跑长压测、真实R2或镜像扫描。原有无关改动和暂存配置保持原样。

独立审查发现并已修复P2：有效无空格英文长分类名在320px工具栏中溢出。为标题补充overflow-wrap:anywhere，重新构建前端及server/preview并重启；临时DOM使用CommunicationUtilities复拍，scrollWidth从355修正为305≤320，标题与筛选入口无交叠。截图local-category-english-before.jpg/final.jpg；测试后reload恢复真实分类与视口。仅CSS边界修复，既有完整相关race结果仍有效。

本轮交付审查：APPROVED，CHILD_AGENT / FULL_SCOPE，Tier2，Review gate PASSED，Coverage COMPLETE（9/9），Freshness FRESH，最终identity `90001c8ff2a9f2247efa77b0f32119e45eac62a90d04950bddf763cbbed65376`（`.local/catalog-ui-target.json`）。修复1轮，英文长词溢出P2已RESOLVED，剩余P0–P3为0。复核当前及基线哈希、完整源码/生成产物/截图/验证证据通过；原基线201项中范围外无额外变化，原暂存凭据blob不变。

## 2026-11-28：后台管理与前台风格统一（仅本机）

已统一登录、软件列表/编辑/发布、分类/标签/文章/图片、合集/替代方案、统计、下载来源和运行状态的视觉风格：系统字体及绿色立方体品牌与前台一致，Radix Sand/Gray暖灰表面、Green操作与选中态、轻0.5px边框、统一字号/间距/圆角。原蓝紫强调与Geist字体输出已移除；错误/下架红色、隐藏警告与发布成功色保持业务语义。统计灰实线与绿虚线及图例明确区分两条序列。未新增依赖或改变API、认证、安全会话及发布流程。

手机导航改为自然高度两行，退出文字在窄屏用有完整无障碍名称的图标呈现，320px品牌不与操作重叠。现有表格、原生选择、图片库分页/旧图补载及未保存保护保留，控件44px、键盘焦点可见。

| 验收项 | 实际结果 |
|---|---|
| 前端 | `pnpm --dir web/admin build`、`pnpm --dir web/admin lint` exit0，lint保留原button/badge两条FastRefresh warning。最终后台 `index-Cp_p5hQd.css` / `index-BR8jXdTE.js`，前台 `main-CTjeNSXX.css` / `main-G6XavIQC.js` 与本轮基线字节相同 |
| 相关完整回归 | `go test -race -tags sqlite_fts5 ./internal/admin ./internal/web` exit0，admin46.616s、web13.083s；日志 `.local/admin-style-tests.log`。最终CSS手机布局修正后重build，未改变Go或业务逻辑 |
| 真实浏览器 | 1440px桌面和390px触控逐一检查10个后台模块；390px scrollWidth375，320px登录/软件编辑305，768px平板编辑753，均未撑开页面。分类/合集/来源编辑、图片选择器及明暗主题均复核，控制台error空；过程见 `design-qa.md` / `.local/admin-style-qa/` |
| 操作回归 | 单密码登录、刷新会话、退出、错误密码提示有效；搜索OpenCode结果1项、保存原内容提示已保存、Markdown正文预览有效，审核勾选启用发布按钮且取消后禁用。未实际发布/隐藏/下架或调用外部同步/上传 |
| 编译与启动 | server及隔离preview以 `sqlite_fts5 nomsgpack` 重新编译，`http://localhost:18448/admin/` 已启动并保留。继续使用合成fixture，无真实R2凭据，公共页同端口可用 |

本轮未提交、未推送、未部署生产；未重跑压测、真实R2或镜像扫描。之前公共页面、密码认证、安全任务的工作区修改与原暂存配置保持原样。

最后自查补齐显式aria-invalid输入红色边框及焦点，避免统一控件表面样式覆盖组件错误态。已重新build并重编server/preview启动；390px真实错误密码输入的边框与焦点均为Radix Red8（rgb235/142/144），aria-invalid=true，错误提示可见，scrollWidth375≤390。证据login-error-mobile-final.jpg，随后正确登录并恢复默认视口。

统计手机截图复核发现既有SVG轴文字随viewBox缩小至约5px，现将最大值和日期移为相邻HTML 12px文本，曲线坐标、数值和报告计算不变。重新build/lint及编译server/preview通过；390/320实际标签均12px、高20px，320文档宽305，桌面/深色截图已更新（statistics-mobile-final / statistics-320-final / statistics-desktop-final / statistics-dark-final.jpg）。未新增请求、状态或依赖；其余布局及已通过相关race结论保持有效。

本轮交付审查：APPROVED，CHILD_AGENT / FULL_SCOPE，Tier2，Review gate PASSED，Coverage COMPLETE（13/13），Freshness FRESH，最终identity `7ce12a2247242a4d5e14560d343a302d57e6a62f7144ca3cf4cf615189b941a9`（`.local/admin-style-target.json`）。独立核对全部源码/生成产物/5项字体删除、明暗交互状态、手机与统计图标签；无剩余P0–P3，阻断修复轮次0。深色统计侧栏的早先截图偏位已确认是sticky滚动坐标取景问题，实际scrollY0时sidebar top0、品牌top24，最终首屏截图已更新，无需代码修复。原基线范围外无新增变化，原暂存凭据blob保持不变。

## 2026-11-28：本地后台登录密码写入私有配置

按用户要求将新生成密码写入被Git忽略的 `.local/ui-preview-20261128/app.local.json`，键为 `ADMIN_PASSWORD`，不在文档或版本库记录明文。当前本机预览在合成数据初始化结束、监听端口之前读取配置，复用 `auth.New` 验证长度并绑定新密码；缺失/无效配置拒绝启动，不回退到测试密码。没有修改正式服务的环境变量契约或任何生产配置。

本机preview重新编译并启动，`http://localhost:18448/admin/` 可用。真实浏览器验证旧测试密码拒绝、新配置密码成功登录，刷新会话保持，11款软件列表加载。首次启动因过早切换密码撤销了fixture内部初始化会话，已将认证绑定移至fixture写操作之后、公开监听之前，最终启动通过。原限流、CSRF、Secure/HttpOnly会话继续复用，无外部R2或生产操作。

本轮交付审查APPROVED，CHILD_AGENT / FULL_SCOPE，Tier2，PASSED / COMPLETE（2/2） / FRESH，identity `4924c65e363c0fb24d20476a9efe2ecb994d7739d36e9a6acfa1c813898e8b27`，无剩余P0–P3。仅核验私有配置结构/长度及哈希，未披露密码；未提交、未推送、未部署生产。

## 2026-11-28：修复本机收录仓库误跳到 OpenCode

根因是此前交付的本机演示预览沿用了单元测试GitHub响应器，任何仓库地址都返回同一个external_id，导入按已存在上游ID正确去重后却选中了合成OpenCode。此前把该预览用于手工收录时没有替换测试客户端，是本轮实际故障；前端按API返回软件ID打开编辑器的逻辑不变。

新增 `configureBrowserGitHub`，只用于显式opt-in的交互浏览器启动器及本机overlay，收录和同步引用共享真实GitHub客户端（匿名公开API，无固定仓库响应）。普通测试继续使用受控HTTP响应，不将真实网络依赖引入常规测试。未改正式业务接口、数据库模型或身份去重契约。

重启前使用SQLite在线backup保存当前完整数据库并复制实例状态；11张图片按数据库长度/SHA-256校验后保存。新预览复用已保存本地数据库及状态，在所有合成初始化结束、对外监听之前接回各服务共享的DB指针并装载旧图片，保留当前用户数据与私有密码。原库快照及图片位于被Git忽略的 `.local/import-repair-backup/`，运行库 `.local/ui-preview-20261128/local.db`；这些本机资料不作为生产备份/R2验收。

| 验收项 | 实际结果 |
|---|---|
| 新增回归 | `TestBrowserImportKeepsDistinctRepositoryIdentities` race count1通过10.346s，覆盖真实客户端地址/共享引用、两个不同仓库创建独立软件、重复返回同一ID、404不误选已有软件、旧条目不变及编辑器返回正确上游 |
| 相关完整回归 | `go test -race -tags sqlite_fts5 ./internal/admin ./internal/catalog ./internal/upstream/github` exit0，admin45.515s，其余缓存通过；`.local/import-repair-tests.log` |
| 本机编译启动 | sqlite_fts5/nomsgpack预览重新编译并启动，`http://localhost:18448/admin/`；沿用已配置私有密码，原会话刷新仍有效。未改前端产物 |
| 真实收录 | 浏览器输入 `https://github.com/FortoGraphy/prism-download-manager` 后进入同名编辑器，实际GitHub external_id=1420521458、本地ID12，上游/名称/网站对应Prism；状态draft/pending，无自动发布 |
| 重复与保留 | 再次输入同URL仍进入Prism；数据库只有1条该上游，软件数11→12。原OpenCode整行、11条媒体元数据与重启前快照完全一致，图片库仍可见；证据 `.local/import-repair-qa/result.json` / `prism-editor.jpg` |

本轮未提交、未推送、未部署生产；未执行外部安装包下载或真实R2上传，没有把真实仓库自动发布到公共前台。该仓库已作为草稿保留，可继续在本机编辑。

本轮交付审查APPROVED，CHILD_AGENT / FULL_SCOPE，Tier2，Review gate PASSED，Coverage COMPLETE（3/3），Freshness FRESH，identity `d6b1a1a7351a9e89e4bc2bc257fe2116c8703ab77206a8a1f42acdc94556e83c`（`.local/import-repair-target.json`）。独立核对真实客户端共享、不同仓库/重复/404回归、DB指针交接与关闭失败路径、状态文件及11项媒体长度/SHA、Prism截图；无剩余P0–P3，阻断修复轮次0。原有UI与认证改动、私有密码及原暂存凭据保持。

## 2026-11-28：Prism 真实版本同步与本机发布验收

已修复本机未启动Sync.Run导致队列一直pending的问题，交互启动器启动真实执行器并在退出时cancel/join；只禁用精确识别的合成仓库自动同步。使用真实GitHub客户端和本机已有gh凭据的进程环境，不将凭据落盘。正式服务原本已启动执行器，本轮没有用测试响应冒充实际数据。

真实API又暴露命名路由与数字仓库Link不一致的问题，现按已验证RepositoryID请求Release/资产，并兼容旧任务命名路径断点，未放宽同源/合法路径/同集合限制。`docs/implementation.md` 已同步技术修订。保守补齐Prism安装EXE、macOS `.app.tar.gz` 与SHA256SUMS分类，裸EXE及冲突/不明确平台仍unknown，校验文件不推荐为安装包。

| 验收项 | 实际结果 |
|---|---|
| 真实同步 | 29/29完整Release、401资产，latest v1.2.9为14个文件；名称/大小/原站URL/SHA逐条与真实API响应/缓存匹配。job1 success36请求（含修前失败），旧逻辑错误任务保留断点重新入队后成功 |
| 手动重复同步 | 后台“同步版本”实际触发job2，success33请求，版本29/文件401/推荐版本ID保持，无重复 |
| 官方文件 | Windows安装EXE、macOS ARM DMG、Linux AppImage的本站302和真实GitHub CDN206成功，各读取1KiB、Content-Range总长正确；SHA256SUMS完整1094字节，SHA验证通过，12清单条目与对应API摘要一致。未全量下载/执行大安装包 |
| 发布流程 | 缺分类阻断，改字段需重新勾审核；完成后本地发布成功。隐藏后详情及原下载入口显示404，重发恢复；历史页和v1.2.8文件正确。最终Prism本机published/approved，未自动发布到生产 |
| 回归 | 完整相关race scheduler23.887s/admin56.511s/release1.086s/GitHub缓存通过；最后补充旧断点恢复断言的定向race count1 7.137s通过。新执行器消费队列与分类用受控HTTP单测，真实验收以上游实际数据单列 |
| 编译启动 | server与实际preview以sqlite_fts5/nomsgpack重编并启动，前端未变；`http://localhost:18448/admin/`、`/apps/prism-download-manager` 可查看 |

详细证据和边界见 [Prism专项报告](reports/prism-release-2026-11-28.md) 与 `.local/prism-release-qa/verification.json`。匿名额度耗尽已按GitHub官方限流文档核实，本机复用已有认证而不改变限流/会话策略；未存储或输出token。未提交、未推送、未部署生产；未另跑压力/R2/镜像扫描，原有其他工作与暂存凭据保留。

本轮交付审查：APPROVED，CHILD_AGENT / FULL_SCOPE，Tier3，Review gate PASSED，Coverage COMPLETE（8/8），Freshness FRESH，identity `a7b24dab5b5ade831d082b5c9c56b3d0f978f252ef6cc450a537a2aad0afa526`（`.local/prism-release-target.json`）。独立核对worker生命周期、身份/分页/旧断点恢复、分类、真实文件大小/摘要、校验清单及两轮同步；剩余P0–P3无，阻断修复轮次0。当前本机Prism发布态及下载流程已验收，不代表生产上线门禁完成。

## 2026-11-28：后台必填字段统一标记

下载提供者和文件来源的必填标题统一追加红色 `*`，复用 FieldLabel / FieldLegend 的 required 属性，颜色采用 Radix Red11；控件补齐 aria-required，装饰星号不进入无障碍名称。来源授权说明、操作原因和审核确认按实际审批/启停/地址变更规则显示；可选备注、顺序和启用开关不误标。

同步巡检并补齐单密码登录、仓库收录、软件编辑、分类/标签、文章、合集/替代方案及联系配置。软件草稿允许空简介/分类，勾选发布审核或编辑已发布软件时才标为必填，分类按整组标记。发布/下架操作区的审核或原因按各自操作标记。没有更改保存请求、服务端验证、状态规则、依赖或数据模型。

验收：`pnpm --dir web/admin build` 和 `pnpm --dir web/admin lint` exit0，只有既有 button/badge 两条 FastRefresh warning。server 与本机 preview 以 sqlite_fts5/nomsgpack 重新编译，`http://localhost:18448/admin/` 已启动。真实浏览器核对新增待审核/批准来源、已有提供者停用、软件草稿/发布审核及各类新增表单；星号和 aria-required 对应，可选日期/图片元数据等保持可选，原有可访问名称未增加星号。本轮检查仅修改未保存的表单状态并离开，不写入测试来源或内容；证据 `.local/required-fields-qa/fields.json` / `source-required.png`，构建日志 `.local/required-fields-build.log` / `.local/required-fields-lint.log`。

后台产物更新为 index-CVf3lGak.css / index-C1THKgEW.js，公共前台构建产物与本轮基线字节相同。未提交、未推送、未部署生产；保留原有其他修改与暂存配置。

交付审查：APPROVED，CHILD_AGENT / FULL_SCOPE，Tier2，PASSED / COMPLETE（13/13） / FRESH，identity `ec85a193a3896f494ed044c25d2cca7af639dac7fb121ba80c79ca3d96a65980`（`.local/required-fields-target.json`），无P0–P3，修复轮次0。最终源码/生成物哈希与审查目标一致。只读逐行对比本轮快照，12项软件、2项提供者、822项下载来源及11项媒体均保持不变。

提交范围说明：以上浏览器及单密码登录记录对应保留的本机混合工作区。为单独提交必填标记，提交内容基于原HEAD，仅移植本轮标记和本节记录，保留HEAD原有用户名登录及UI；同时补齐该用户名字段的星号和aria-required，未包含删除账号的改造。提交版独立构建与lint通过，产物 index-BEdWNelj.css / index-5MneI32-.js；公共产物保持HEAD版本。没有对该隔离提交版另做浏览器验收，本机运行文件未替换。

## 2026-11-28：文档归档与本地文件忽略

已将剩余本地密码配置验收记录纳入进度，调整章节顺序和间隔；仅记录配置方式和验证结果，不记录密码。初始方案审查报告归档至 `docs/reports/initial-plan-review.md`，明确为历史输入，不将其中的建议视为当前未完成任务。

前述“未提交”描述保留各轮验收时状态，下列改动现已分别提交：

| 事项 | 提交 |
| --- | --- |
| 必填字段标记 | `85fb1f2` |
| 后台样式 | `56524b3` |
| 单密码登录 | `e527b0d` |
| 公共页面样式 | `1acd461` |
| Prism真实版本同步 | `882bf6e` |
| 安全复扫记录 | `22f66f9` |

忽略IDE/助手草稿、本地配置、截图输出和Python字节码。已有测试凭据只移出暂存区，本地文件保持；原始技术审查文件、运行数据库、配置、截图和缓存均保留。仅整理文档及Git规则，不改运行时代码，不重新构建或扫描，不推送或部署生产。
