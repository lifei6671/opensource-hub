# 业务实现规范

## 1. 项目导入和发布

输入标准 GitHub 仓库 URL（仅 github.com 的 owner/repo，不接受任意 URL）。解析并通过 GitHub API 获取仓库 ID、仓库名称、官网、许可证、Stars、归档状态及 Release。仓库 ID 去重；已有项目返回编辑入口。上游 README 只作编辑参考，未经人工确认不直接发布其全部内容。

实施边界：P1 内容阶段同步验证并取得仓库基础信息，创建待执行的 `releases` 持久任务，不在收录请求中拉取完整 Release 历史。完整分页、条件请求、配额预留及后台任务执行属于紧随其后的 P1 同步阶段。单条收录20秒截止；批量每次最多10项、整个请求25秒截止，逐项返回成功/失败，不回滚已成功项。重复收录/关联刷新已验证的上游 owner/name/URL/Stars/archived，保留本地 slug、人工字段及人工 revision，不解除已确认撤回。

软件 `approval_state` 默认 pending，人工审核发布时置 approved；公共查询同时要求 published 和 approved。初始简介最多500个Unicode字符，上游较长简介按字符截断，不切断UTF-8；名称最多200个字符，正文最多200000字节。schema 2 以迁移增加软件审核状态、媒体 revision/墓碑、登录限流表及当前/历史 slug 跨表保留约束，不重建业务库。

新项目进入 draft；管理员填写中文标题、简介、详细 Markdown、分类、标签、平台、图标、截图、许可证与文章关联，预览后发布。缺少许可证时明确标记，不能自动认定为开源。没有 Release 的仓库仍可作为软件/资源收录并展示官网和使用文档。发布前至少有名称、slug、简介、分类、有效上游来源及审核状态。隐藏、下架立即阻断公共查询与下载入口并失效缓存。

## 2. GitHub 上游接入

首版实现 GitHubProvider；接口按真实能力抽象 GetRepository、ListReleases、ListAssets。固定 API 版本请求头、User-Agent、只读最小权限 Token；Token 仅发送到 GitHub API，不随跨域重定向转发。响应大小受限，网络超时、错误分类、分页、ETag、Retry-After、配额重置时间均需处理。

GitHub 仓库唯一 ID、Release ID、Asset ID 是同步幂等键。不要把 tag、文件名或 owner/repo 当唯一 ID。仓库重命名或转移时更新元数据且保持本地软件地址。正式版与预发布版分别显示；非 SemVer 版本照常支持。普通 Git 标签不等于 Release。优先依据上游 latest 正式版及管理员指定的推荐策略，而非简单按字符串排序。多上游时默认主发布仓库，明确角色，不能将不同仓库的同名版本混为一条记录。

同步先校验仓库身份，再使用 `/repositories/{repository_id}/releases` 及其子路径请求 latest、分页和资产。GitHub 实际 `Link` 会返回数字仓库路径，即使命名路径请求没有发生HTTP重定向；不能将这种合法分页误判为跨集合跳转。旧任务的命名路径断点按已验证仓库ID转换后继续；仍限定同源、合法API路径和同一集合，不放宽任意主机或跨仓库链接。2026-11-28已用Prism真实Release完成核验，见 [专项验收](reports/prism-release-2026-11-28.md)。

### 2.1 调度策略

| 条件 | 初始周期 |
| --- | --- |
| 精选 | 1 小时 |
| 普通 | 6 小时 |
| 90 天无更新 | 24 小时 |
| 365 天无更新 | 72 小时 |
| 已归档 | 7 天 |
| 新导入 / 手动触发 | 立即 |

基础仓库信息每 24 小时刷新。每分钟扫描到期任务，初始 GitHub 请求并发 1、全局请求限速每秒 1（可配置），同一上游同类任务最多一个有效运行任务。任务采用 pending/running/retry_wait/success/failed，事务内领取并记录租约、随机租约令牌；写入前验证令牌以防止过期执行者覆盖新结果。重试退避 30s、2m、10m、30m 加随机抖动，最多 5 次，尊重服务端更长 Retry-After。运行期间续租，进程异常后回收到期租约。跨网络操作不持有写事务。

### 2.2 API 配额预算

所有导入、定时同步、历史核对及手动操作共用同一 GitHub API 请求限速器和 core 配额预算。默认每秒 1 次、burst=1、预留 20% 主配额。读取 X-RateLimit-Limit、Remaining、Reset、Resource 及 Retry-After；正确鉴权的条件请求返回 304 不消耗主配额，但仍经过限速及次要限额控制。根据实际剩余配额及距重置时间动态降低速率；余量低于 20% 暂缓历史核对和批量导入，低于 5% 暂停自动同步，耗尽后等待重置。403/429 结合响应头区分权限、主限额与次要限额，不无限重试。优先级为手动单条、近期更新、常规同步、历史核对/批量导入；低优先级任务保证跨周期推进。

按常见认证 core 配额 5000/h，默认 1 req/s 满载约 3600/h；实际 Token 配额以响应头为准。5000 个软件仅为压测规模，假设每库全量核对 3 次请求，则一轮约 15000 次请求，均匀分布七天约 90 次/小时（不含分页额外开销）。首次导入按持久化队列渐进执行，不在单个 HTTP 请求内全量导入。调度器记录实际调用、304 比例、队列积压及预计完成时间；配额不足时延长周期，不提高并发硬顶限额。每个项目初始核对时间加稳定散列抖动，避免同一时刻集中触发。

参考：https://docs.github.com/en/rest/using-the-rest-api/rate-limits-for-the-rest-api 和 https://docs.github.com/en/rest/using-the-rest-api/best-practices-for-using-the-rest-api 。

### 2.3 全量核对与删除

初次导入读取完整 Release 分页，支持断点重试。普通轮询可先检查最新页面和条件请求；定期完整核对（初始每 7 天）以发现历史编辑与撤回。资产列表必要时独立分页读取。每个请求 URL/参数单独记录 ETag，只有已确认对应数据一致时使用 304 缓存结果；完整扫描途中出现错误，不做缺失删除判定。

P1 实现中，条件请求必须同时持有对应已提交的响应体；完整 Release 集合及安装包集合使用无条件分页，避免旧末页 304 掩盖新尾页。历史缺失需两次完整扫描且至少间隔 5 分钟复核，第一次缺失保留有效数据并安排确认扫描。仓库请求使用稳定数字 ID 路径，私有结果先核对 ID；身份不同的响应不能触发限制事件。

对已知历史版本或文件，只有完整、成功且经必要的复核确认后才能标记撤回；403、429、超时、临时 404、私有化等需分类处理，不直接物理删除。明确的撤回停止下载。不能仅检查 release 发布时间，也要识别同版本 asset 增删、替换、digest 与大小变化；来源的安全审核结果与文件身份绑定，文件变化后重新审核第三方来源。

正常同步流程：拉取 -> 校验映射 -> 事务内 UPSERT -> 重算推荐版本、搜索索引与更新时间 -> 提交 -> 失效页面缓存。按上游、Release 或有限资产批次提交，禁止跨多个仓库的全局长事务；单批初始不超过 200 条资产，目标写事务 <=1s，依据压测调整。完整扫描使用 scan_id 标记已见记录，所有分页成功且确认缺失后再在短事务中标记撤回；未完成扫描不删除。批次之间允许管理和统计写入，推荐版本只引用已完整处理的 Release。同步失败保留最近成功数据并显示后台错误。定期清理同步日志及任务历史（初始 30 天）；安全审计按独立策略保留。

## 3. 安装包识别

平台：windows, macos, linux, android, ios, web, unknown。架构：x64, arm64, x86, armv7, universal, unknown。格式按扩展名和多后缀识别；类型：installer, portable, archive, source, checksum, signature, debug, other。

优先级：单个文件人工标注 > 项目专属规则 > 通用规则 > unknown。规则应使用边界匹配，避免 x86_64 被识别为 x86、arm64 被识别为 arm。识别示例：

| 文件 | 结果 |
| --- | --- |
| tool-win-x64-setup.exe | windows / x64 / installer |
| tool-darwin-aarch64.dmg | macos / arm64 / installer |
| tool-linux-amd64.deb | linux / x64 / installer |
| tool-universal.dmg | macos / universal / installer |
| checksums.txt | checksum |
| tool.zip | unknown（信息不足） |

平台可由 dmg/msi/deb/rpm/AppImage/apk 等扩展名辅助判断，zip、tar.gz 和 exe 不应推断全部信息。源码、校验、签名与调试文件不作为默认推荐。默认推荐 Windows 安装版、macOS 对应架构 dmg、Linux 发行版适配包；管理员可覆盖。浏览器仅猜测系统，架构不确定时明确让用户选择。首版不依赖 AI 判断安装包。

## 4. 下载来源

### 4.1 来源类型与 GitHub 下载加速

official（上游官方）、mirror（作者认可/授权镜像）、github_proxy（GH-Proxy 类 GitHub 文件代理）。中国大陆用户优先提供可用的已审核下载加速线路，并保留明确的官方原始下载选项。GH-Proxy（https://gh-proxy.com/）作为候选服务参考，可在后台配置多个供应商；使用前核对当前服务文档、使用条款、文件限制、可信度及合规要求，不硬编码或承诺公益服务永久可用。默认候选配置不自动启用，管理员完成审核后启用。

代理来源采用固定 HTTPS 主机和供应商文档约定的 URL 模板（例如前缀式 https://gh-proxy.com/{official_url}，具体格式须在启用前验证）。official_url 只能来自已同步且有效的公开 GitHub Release Asset 的 browser_download_url；只接受 github.com 的合法 Release 下载路径，拒绝凭证、任意查询参数、片段和非预期路径；按照供应商契约构造 URL，避免重复编码。本站只提供 302 跳转，浏览器直接连接第三方服务，不自行代理、下载、存储软件，也不转发 GitHub Token。不给访客提供通用 URL 加速入口。

提供者审核记录包含来源类型、固定主机、链接模板、授权/条款说明、版本及启用状态。GitHub 文件代理按提供者级审核自动生成已收录资产的来源记录，不要求管理员逐个文件录入；审核与 provider_revision 及 asset_fingerprint 绑定。资产指纹由 GitHub 仓库/Release/Asset ID、文件名、大小、digest（可能为空）、上游 updated_at 及官方地址组成。新版本或资产替换生成新来源绑定；只有提供者审核仍有效且项目未封禁，才可按规则生成待展示来源；官方摘要缺失的第三方文件不默认推荐，管理员可单独审核启用。资产被替换、上游地址或提供者模板变更时，旧来源审核失效，不直接沿用；正常新资产可按当前审核规则重新生成绑定。管理员可逐项禁用。

### 4.2 推荐与健康检测

先检查软件、版本、安装包可见性与安全状态，再筛选已启用且通过审核的来源；在符合条件的来源内按管理员优先级、大陆可用性及可信等级推荐，作者授权的国内镜像优先，GH-Proxy 类服务可作为大陆加速主入口。官方始终提供独立选项（上游仍可下载时）。未知、失效或未审核来源不标记为推荐。页面显示“国内加速（第三方）”“官方下载”等明确标签、官方文件大小及 SHA-256（上游提供时）。不得把速度或 HEAD 成功等同于真实性。

公开跳转路由 GET /download/:asset_id/:source_id：验证软件、版本、文件及来源实时状态，校验固定目标主机和 URL，记录点击并返回 302、Cache-Control: no-store。官方使用独立 source 记录；来源停用后返回明确错误和其他可选来源，不静默切换。所有链接来源和审核状态以服务端数据库为准。

健康检测使用 HEAD 或受限 Range GET，关闭自动重定向并逐跳校验（最多 3 跳），限制响应读取量及超时，禁止下载整个安装包。连续 3 次失败标记 degraded；仅自动恢复健康标记，不解除人工停用和安全封禁。对供应商配置探测及抽样资产检测设置频率和上限，避免逐文件大规模请求公共服务。后台支持查看各线路健康状态、批量停用及切换推荐顺序。大陆移动、联通、电信实际可用性通过人工抽测和反馈记录，服务器探测只代表自身网络。缺少可信摘要时显示未提供，不伪造校验值。

## 5. 图片资源

采用 R2 S3 接口，使用公开图片桶和自定义域名。上传流程：鉴权 -> 限制请求大小（默认 10 MiB） -> DecodeConfig 预检格式和宽高，最大 16 MP，校验乘法溢出 -> 解码并校验实际格式 -> 剥离元数据、按需转换 PNG/JPEG/WebP -> 计算最终字节 SHA-256 -> PutObject -> 确认成功 -> 保存媒体及引用。允许常见栅格图像；首版拒绝未经安全处理的 SVG、HTML 和其他非图片格式。远程图片导入仅在有合法使用依据时进行，保留 source_url 和 rights_note。

图片处理并发信号量 1，等待队列最多 4 个请求，满载返回 429/503；在读取或解码大文件前获取资源预算，避免等待队列占用无界内存。设置请求超时与应用容器内存上限，压测确认峰值。图标生成最大 256px 版本，截图最大宽度 640/1280 或 1600px；保留长宽比例，透明图标保留透明通道。避免放大低分辨率图。对象键以最终编码字节哈希生成，如 icons/{sha256}.webp；不同尺寸分别计算哈希。数据库只存 object_key、宽高、类型、大小、来源，不硬编码访问域名。

P1 固定最小实现：接收PNG/JPEG/WebP，JPEG输入重编码JPEG（质量85），PNG/WebP输入编码PNG以保留透明；图标最长边256，截图/文章封面最长边1600，不另存多规格。单文件10MiB、含multipart包装的请求11MiB，处理截止25秒；不支持远程图片拉取。媒体库移除只记录墓碑并校验所有引用，解除最后一个软件/文章/合集引用才设置宽限起点，仍保留R2对象；自动清理尚未启用。

Cache-Control: public,max-age=31536000,immutable；页面使用 srcset/sizes、loading=lazy（首屏关键图例外）。同一对象键禁止覆盖不同内容。替换图像只变更 DB 引用；孤儿对象标记 unreferenced_at，经过至少 45 天宽限（必须大于 30 天快照恢复窗口）后再复核所有引用并清理。删除操作先 dry-run 并记录清单；恢复旧 DB 后重新核对媒体，不运行立即清理任务。

## 6. 搜索与展示

使用 FTS5 BM25 + github.com/yanyiwu/gojieba（结巴中文分词 Go 版本），索引和查询复用统一词典及 CutForSearch 搜索模式（HMM 开启），将分词结果以空格连接后交给 FTS5 unicode61。保留原始英文软件名、别名及技术术语，查询按转义后的词元构造 MATCH；精确匹配优先。词典及自定义词表随构建产物固定版本，支持软件名、常见技术名词的自定义词；词典变化后重建索引。GoJieba 实例生命周期与进程一致，关闭时 Free，确认所锁定版本并发安全或使用互斥保护；镜像构建启用 CGO 并安装 C/C++ 编译工具链，验证运行时依赖和词典文件可读。精确名称、别名和短查询通过参数化 LIKE 或专门索引补充，转义通配符并安全构造 MATCH 表达式。名称与别名权重优先，其次替代软件、标签、简介和正文。初始权重 10/8/6/5/4/1，根据测试调整。过滤平台、分类、公开状态，相关性后按稳定 ID 排序。分页默认 24、上限 100，限长 100 字符；索引需支持全量重建并与可见内容一致。

页面 Markdown 渲染采用 Goldmark 禁用原始 HTML，并对生成 HTML 使用 bluemonday 白名单净化；外链仅允许 http/https，外部链接添加适当 rel 属性。避免从上游正文直接引入远程脚本、图片跟踪和任意 HTML。使用模板自动转义，不对用户可控字符串直接使用 template.HTML。

P1公共前台复用已选Tailwind/Vite构建，采用Alpine官方CSP包 `@alpinejs/csp 3.17.5`，交互逻辑外置，不放宽script-src到unsafe-eval。动态页面不启用应用缓存，统一no-store，直接查询当前发布状态；基础title/description/canonical与筛选noindex随SSR输出。完整SEO结构化数据、站点地图和RSS属P2。文件默认展示全部平台，浏览器系统识别只提供显式快捷筛选，避免猜测架构或隐藏可用文件。

压力优化保持动态no-store及实时状态判断。公开搜索将FTS匹配结果显式物化一次，计数不计算BM25，结果仍使用原权重、精确名称/别名优先和稳定分页排序；名称及历史slug通过各自索引定位，slug解析与完整软件读取共用同一事务，避免重复借用连接；精确别名优先使用lower(alias)覆盖索引。schema5覆盖索引降低公开筛选/计数的正文页读取；软件及关联数据、页内文件来源分别批量读取，count/分页/关联使用同一只读事务。来源批量查询仍逐项核对启用、审核、提供者版本及文件指纹，下载跳转每次独立查询实时状态。

搜索查询和索引使用同一GoJieba词典，FTS词元逐项按字符串转义，查询语法不由用户控制。名称和别名LIKE补短词/精确匹配；`ops reindex`在维护writer锁内事务重建，换自定义词典后同时重建并重启。来源重建每批200个文件，普通GET不产生业务写入；固定官方提供者按稳定保留UID建立。初次新资产可按当前提供者审核及官方摘要建立第三方绑定，既有资产身份变化后的第三方绑定必须重新人工复核，普通重建不恢复停用或旧审核。具体接口及边界见 [公共前台手册](p1-public-runbook.md)。

## 7. API 契约

公共只读 API /api/v1：

| 方法和路径 | 功能 |
| --- | --- |
| GET /apps | q、platform、category、tag、sort、page、page_size |
| GET /apps/:slug | 公开软件详情 |
| GET /apps/:slug/releases | 公开历史版本 |
| GET /apps/:slug/latest | 推荐版本 |
| GET /categories | 分类 |
| GET /alternatives/:slug | 替代关系 |
| GET /collections/:slug | 合集 |
| GET /updates | 更新列表 |

默认只返回公开字段，绝不返回下载源密钥、内部任务日志、管理员信息。列表返回 data、pagination(page,page_size,total)，错误返回 error(code,message,request_id)，语义化使用 400/401/403/404/409/429/500。时间 RFC3339 UTC。官方地址及已审核第三方来源可展示；跳转使用内部资源 ID。使用 OpenAPI 描述契约并测试。

管理 API /api/admin/v1（同源会话 + CSRF）：POST /apps/import；POST /apps；PATCH /apps/:id；POST /apps/:id/publish、/hide、/sync；GET/PATCH /releases/:id；PATCH /assets/:id；下载来源、规则、分类、合集、文章和媒体 CRUD；POST /media/upload；GET /jobs、/system/health、/system/backup。批量导入返回每条结果。人工可编辑实体采用独立 revision 整数（初始 1）；PATCH 携带当前 revision，SQL WHERE id=? AND revision=? 更新并递增，零行受影响返回 409，前端提示重新加载。发布、下架等状态变更同样校验 revision；批量操作明确每项冲突。仅更新上游独立字段不增加人工 revision。发布、下架及来源变更写审计，URL/模板变更记录前后值并要求管理员明确确认。

MCP 及对写作工作台、GitHub 雷达的外部授权写入接口安排在后续版本；首版内部 REST 保持清晰，避免提前实现尚未需要的协议和鉴权。

## 8. 安全、统计与缓存

后台仅密码登录，无需用户名；在私有 `app.env` 中配置 `ADMIN_PASSWORD`，长度16–1024 UTF-8 字节，无默认密码。`ops init` 仅初始化内部审计主体；应用启动时校验配置并缓存 Argon2id 哈希，缺少或无效密码拒绝启动。修改配置并重启后原子更新哈希、清空旧会话；相同密码重启保留未过期会话。恢复数据库后仍使用目标环境的配置密码。会话使用密码学随机令牌，仅存哈希；Cookie Secure、HttpOnly、SameSite=Lax，管理写操作校验 CSRF；登录限流、过期与登出撤销。首版使用单管理密码和会话，不要求 TOTP、WebAuthn 或 Cloudflare Access；后续按运营规模增强认证。管理密码应为独立强密码。登录尝试（含成功）持久化至 SQLite：固定15分钟窗口，每IP最多5次、全局最多30次，Argon2id并发最多2个，超限返回429及 Retry-After: 900。重启或修改密码不重置计数，窗口到期恢复。默认不信任代理头；仅在可信代理CIDR明确配置时使用其转发的客户端地址。

P1会话固定12小时，登录成功轮换当前Cookie对应旧会话，退出立即撤销；会话及绑定CSRF均为32字节随机值，仅存摘要，原始值封装于 `__Host-hub_session` HttpOnly Cookie，刷新后由同源 session 接口返回CSRF到前端内存。Argon2id参数64MiB/t=3/p=2；密码计算并发2。登录按IP摘要5次/15分钟、全局30次/15分钟持久限流；超出返回429。`TRUSTED_PROXY_CIDRS` 默认空，仅填写实际反向代理CIDR，不能信任任意客户端转发头。Cookie始终Secure，开发也使用HTTPS入口，不引入开发弱化分支。

SSRF 防护覆盖图片导入、下载源检测及任何远程拉取：仅 HTTPS、明确可访问主机策略、禁止用户信息和非标准端口（必要时管理员白名单）、逐跳校验 DNS 和实际连接地址、拒绝内网/回环/链路本地/保留地址及 IPv4-mapped IPv6，防 DNS rebinding，超时和体积限制。禁止跨域转发凭证。

统计为页面访问与下载链接点击，不声称完成下载。内存有界聚合，每 30s 批量写入，退出时尽力刷新；允许少量统计损失。分 daily_site_stats、daily_app_stats、daily_source_stats 三表聚合，日期使用统一 UTC，站点和软件 metric 固定为 page_view/download_click；来源表仅统计 download_click。各表主键列 NOT NULL，按明确联合主键 INSERT ... ON CONFLICT ... DO UPDATE SET count=count+excluded.count，避免 NULL 重复与外键哨兵值。全站、软件、来源层级分别累加，不跨表相加计算总数。，不存完整访问者 IP/用户指纹；代理日志按需最小保留。当前公共动态页面/API、后台与下载跳转统一 no-store，不启用应用响应缓存；下架及来源停用由实时查询立即生效，跳转每次重新校验状态。Cloudflare 仅缓存静态资源和图片；动态 HTML、公共动态 API、后台和下载跳转明确绕过边缘缓存，避免引入 CDN Purge API 及缓存登录响应。

反馈通过站点公开联系方式，管理员有项目/来源快速停用、审计和复核能力。上线前确认域名、备案及服务性质、第三方下载源使用条件；技术设计不替代法律评估。

## 9. 安全事件持久化

软件/版本/安装包封禁、确认撤回、来源/提供者停用及审核撤销是限制性安全事件。使用稳定 resource_uid 或 GitHub 平台 ID 组合、来源主机/配置指纹识别对象；禁止单独依赖可能因历史恢复而复用的 SQLite 自增 ID。事件包含 event_uid（UUID）、schema_version、resource_key、action、reason、created_at、旧/新审核状态与必要的非敏感身份字段。不得包含密钥、会话或带认证参数的 URL。

限制操作优先立即在本地事务提交封禁、审计和 outbox，再失效缓存并尽快上传 R2 独立对象；远端成功后记录 uploaded_at，失败指数退避并显著告警，禁止因此阻止本地封禁。R2 对象使用唯一事件 ID，重复上传必须校验内容一致，不能修改已有事件。远端存储及 DB 没有原子事务，服务器在未上传前完全损坏时仍可能丢失事件；因此历史恢复后所有下载默认关闭，先重放可读取的限制性事件，再人工复核并显式开启下载。恢复时不自动重放解除封禁，正常运营的重新启用需人工明确确认和审计。恢复门禁及 R2 保留策略见部署文档。

软件安全下架按本地UUID及当时每个已验证GitHub仓库ID分别生成不可变 app/block 事件，UUID事件按本地UUID匹配，每个仓库事件仅按对应仓库ID匹配；仓库尚未存在时继续保留未匹配状态，不能因同UUID软件存在而提前消费。这样恢复点即使早于首次收录，后续重新导入或关联相同仓库也会在同一事务应用未匹配事件，不能靠新UUID绕过下架。旧的仅含UUID事件继续按原契约匹配，不改写历史对象；没有已验证上游的纯手动草稿只能按其本地UUID定位。恢复旧schema时只迁移隔离副本，再重放事件、清会话及重建索引，保留原快照。

## 10. P2 运营实现约定

合集和替代关系沿用既有表，schema4补充历史slug、时间、合集稳定UUID和健康检测计数。旧schema3合集的UID用保留命名空间与完整64位ID确定性回填，保证同一历史库再次迁移仍匹配下架事件；P2新增合集使用随机UUID。合集发布须人工复核，blocked仅复核并说明原因后回到draft；所有成员对外查询时仍逐项限定published/approved。替代概念只在存在公开关联软件时公开，名称、关系删除及更改同事务重建受影响软件FTS，不覆盖人工软件正文。

主动健康检测使用 [doyensec/safeurl](https://github.com/doyensec/safeurl) v0.2.5（Apache-2.0），复用其实际socket IPv4/IPv6地址校验。仅HEAD，总截止8秒，单并发，最多3次固定主机重定向；禁用环境代理，不发送Cookie或凭据，不读取二进制响应正文。每分钟最多抽样5个、同来源间隔至少15分钟，默认关闭。连续3次失败degraded，恢复健康不解除人工停用/安全限制，provider与source revision及文件身份变更会拒绝过时写回。服务端探测不能证明大陆用户网络可用性。

统计只展示UTC最近30天（最多90天）的真实聚合，站点、软件、来源不跨表求和；30秒写入容许少量丢失。反馈仅配置一个公开HTTPS页面或无查询参数的mailto渠道，写入固定设置及审计，不建立匿名投稿、账号或投诉工作流。

SEO使用SSR、OG、符合真实kind的SoftwareApplication JSON-LD；未知价格和评分省略，不伪造Google富结果所需字段。结构化数据经encoding/json转义并使用CSP nonce。RSS为最近30个已发布软件条目的更新信息，站点地图按1000个URL分页，均现查可见性且no-store。参考 [Schema.org](https://schema.org/SoftwareApplication)、[Google官方软件结构化数据](https://developers.google.com/search/docs/appearance/structured-data/software-app)、[站点地图索引](https://developers.google.com/search/docs/crawling-indexing/sitemaps/large-sitemaps)。

后台指标包括GitHub预算、任务、WAL、Go堆、图片R2本进程写入/错误、安全事件积压、独立快照与验证回执。Litestream 0.5.18没有远端复制延迟指标，必须返回null/未知，不能由本地TXID或sync时间推算。回执绑定快照内实际实例与复制代际，不能用其他库验证结果填充成功。见 [部署恢复方案](deployment-and-recovery.md) 与 [P2运营手册](p2-operations-runbook.md)。
