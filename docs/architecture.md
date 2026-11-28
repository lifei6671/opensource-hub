# OpenSource Hub 产品与系统架构

## 1. 目标和范围

OpenSource Hub 是个人运营的响应式开源软件资源网站，服务微信公众号读者及搜索引擎用户。参考 OpenUse 的信息组织和软件下载体验，使用本站独立维护的中文内容及上游元数据。

### 1.1 首版范围

- 管理员导入 GitHub 仓库、编辑中文介绍、分类、标签、截图、文章链接并审核发布。
- 访客匿名浏览、搜索、筛选、查看版本及跳转至官方、作者授权镜像或经审核的 GitHub 文件加速来源（如 GH-Proxy 类服务）。
- 自动跟踪 GitHub Release 与安装包元数据；人工配置特殊识别规则。
- 软件图标、截图、合集封面保存至 Cloudflare R2；数据库本地 SQLite，通过 Litestream 持续复制至独立私有 R2 桶。
- 支持软件合集、商业软件替代关系、最近更新、公众号文章关联、下载链接点击统计。
- 管理后台仅单管理员，首版采用密码和安全会话认证。版权、安全及失效链接反馈可通过公开联系渠道处理，管理员可立即下架。

首版不建设访客账户、投稿推荐、评论、评分、移动小程序、客户端自动更新服务或任意 URL 下载代理。软件文件不下载、不缓存、不镜像；保存上游文件元数据与经审核的外部链接。AI 辅助编辑、外部写入 API、MCP、工作台与雷达集成在基本闭环稳定后实施。

## 2. 技术决策

| 层级 | 选型 |
| --- | --- |
| 服务 | Go + Gin 模块化单体 |
| 数据 | SQLite WAL、GORM、Goose SQL 迁移；显式事务 |
| SQLite 驱动 | mattn/go-sqlite3（启用 FTS5 构建标签），Linux 容器 CGO 构建，提供 C/C++ 工具链 |
| 公共前端 | Go html/template + Tailwind CSS + Alpine.js，服务端渲染 |
| 管理前端 | React + TypeScript + Vite + shadcn/ui |
| 搜索 | FTS5 + GoJieba（结巴分词，github.com/yanyiwu/gojieba）、名称/别名短词匹配 |
| 上游接入 | GitHub REST API，标准 HTTP 客户端或 Resty |
| 图片 | AWS SDK for Go v2，R2 S3 兼容接口 |
| 调度 | Go 定时调度 + SQLite 持久化任务 |
| 日志 | Zap 结构化日志 |
| 复制 | Litestream >= 0.5.7，固定实测稳定版本 |
| 部署 | Docker Compose、Caddy、Cloudflare DNS/CDN |

公共前端及后台构建产物由 Go 提供，同源部署；生产不运行 Node.js。首版单机单写实例，不引入 Redis、微服务、外部消息队列或向量数据库。具体 Go、Node、依赖及 SQLite 版本由实施时锁定并提交锁文件。

## 3. 系统拓扑

```mermaid
flowchart TD
    U[PC / 手机 / 微信内置浏览器] --> CF[Cloudflare DNS / CDN]
    CF --> C[Caddy HTTPS]
    C --> A[Go Gin 单体]
    A --> DB[(本地 SQLite WAL)]
    A --> GH[GitHub REST API]
    A --> M[(R2 图片桶)]
    DB --> L[Litestream]
    L --> B[(R2 私有备份桶)]
    U --> M
    A -. 302 跳转 .-> U
    U --> D[官方 / 授权镜像 / GitHub 文件加速来源]
```

应用负责元数据、页面、任务和统计，外部来源负责软件文件传输。下载源支持管理员配置 GH-Proxy 类公共服务的固定 HTTPS 主机及链接模板，按已收录 Release Asset 生成链接；浏览器直接请求外部服务，Go 仅 302 跳转。首版不自建文件转发节点。数据库不是共享网络文件；R2 不作为 SQLite 主存储或文件系统。图片域名与备份桶分离。CDN 和海外部署不保证中国大陆稳定性，须实测。

## 4. 前台信息架构

| 路径 | 内容 |
| --- | --- |
| / | 搜索、精选、分类、最近收录、最近更新 |
| /apps | 软件目录；关键词、系统、分类、标签筛选 |
| /apps/:slug | 简介、许可证、官网、仓库、截图、推荐版本、安装包、关联文章 |
| /apps/:slug/releases | 历史版本 |
| /apps/:slug/releases/:id | 指定版本及其安装包（稳定 ID） |
| /categories/:slug | 分类列表 |
| /alternatives/:slug | 人工维护的开源替代方案 |
| /collections/:slug | 人工精选合集 |
| /updates | 版本更新列表 |
| /about、/feedback | 站点说明、投诉及反馈联系方式 |
| /admin | 单管理员后台 |
| /sitemap.xml、/robots.txt、/feed.xml | 搜索收录和订阅 |

详情页优先显示可理解的软件用途、系统/架构选择、文件大小、发布版本、下载来源、官方摘要及教程链接。没有安装包的项目展示官方使用入口或部署文档。支持软件无正式版时由管理员选定预发布版本，明确标识。

响应式：手机单列，平板两列，桌面三至四列；详情页桌面双栏、手机单栏。触摸目标至少 44px，键盘可操作，图片有替代文本和尺寸，亮色/暗色/跟随系统。页面 URL 状态可分享；浏览器平台识别只用于默认筛选，始终允许手动切换。

SEO：SSR、唯一 title/description/canonical、站点地图、Open Graph、符合实际内容的 SoftwareApplication JSON-LD；筛选组合和后台禁止无意义索引。slug 变更使用永久重定向且不得与历史 slug 冲突。下架内容不出现在公共 API、搜索、RSS 或站点地图。

## 5. 管理后台

控制台展示项目数量、同步状态、GitHub 配额、R2 图片与备份状态及点击趋势。软件管理支持单条/批量仓库导入、中文内容编辑、图片上传、版本及安装包检查、手动同步、发布/下架。分类标签、替代关系、合集、文章、下载源、任务与审计使用独立模块。批量操作应明确结果，不隐式发布。

## 6. 工程结构

```text
cmd/server/              # 服务入口
cmd/ops/                 # 迁移、初始化、快照、恢复校验
internal/config/
internal/database/
internal/catalog/
internal/upstream/github/
internal/release/
internal/download/
internal/media/
internal/taxonomy/
internal/editorial/      # 合集、替代关系、文章
internal/search/
internal/scheduler/
internal/stats/
internal/auth/
internal/admin/
internal/web/
migrations/
web/templates/
web/static/
web/admin/              # React 源码
deployments/
scripts/
docs/
```

模块按业务职责拆分；接口仅用于真实替换边界（上游、媒体存储、外部下载来源），不要机械为每个类型增加抽象。配置统一加载、启动时校验。业务模块不直接拼接 R2 域名或读取环境变量。公共查询统一应用发布状态过滤。数据库迁移使用 Goose 单向编号 SQL；生产升级前备份，迁移失败不启动服务。

## 7. 数据模型

统一 INTEGER 主键；软件、下载服务商等本地实体另设不可复用 UUID（resource_uid）用于跨备份恢复的安全事件定位；GitHub 版本和资产另用上游平台 ID。人工可编辑实体使用独立 INTEGER NOT NULL DEFAULT 1 的 revision；更新由 revision 比较并递增，不依赖秒级时间。时间字段采用 UTC Unix 秒（API 输出 RFC3339），外部平台 ID 以 TEXT 存储以避免精度问题。布尔字段使用 INTEGER 0/1，明确 CHECK 约束。外键启用，所有查询参数绑定。软下架用于公共内容，物理删除仅经确认及引用检查。

| 表 | 主要字段 / 约束 |
| --- | --- |
| apps | id, resource_uid UNIQUE, slug UNIQUE, name, name_zh, tagline, description_md, kind, website_url, license, license_url, pricing_type, visibility, approval_state, revision, featured, preferred_release_id NULL, published_at, created_at, updated_at |
| app_slug_aliases | slug UNIQUE, app_id FK |
| app_upstreams | id, app_id FK, provider, external_id, owner, repository, repository_url, role, stars, upstream_state, sync_enabled, next_sync_at, last_success_at, sync_status; UNIQUE(provider,external_id) |
| app_platforms | app_id, platform; UNIQUE(app_id,platform) |
| categories | id, parent_id NULL, slug UNIQUE, name, sort_order |
| app_categories | app_id, category_id; 联合主键 |
| tags / app_tags | 标签 slug UNIQUE，关联联合主键 |
| app_aliases | app_id, alias; 联合唯一 |
| releases | id, app_id, upstream_id, external_release_id, tag_name, title, changelog_md, changelog_zh, prerelease, upstream_latest, published_at, visibility, upstream_state, revision, synced_at; UNIQUE(upstream_id,external_release_id) |
| release_assets | id, release_id, external_asset_id, filename, platform, architecture, format, package_type, size_bytes, sha256 NULL, checksum_source, official_url, upstream_updated_at, classification_source, recommended, visibility, upstream_state, revision; UNIQUE(release_id,external_asset_id) |
| asset_rules | id, app_id, priority, pattern, platform, architecture, package_type, enabled |
| download_providers | id, name, resource_uid UNIQUE, type, host, url_template NULL, priority, enabled, approval_state, authorization_note, revision, health_status, checked_at |
| asset_sources | id, asset_id, provider_id, url, enabled, approval_state, asset_fingerprint, provider_revision, revision, health_status, checked_at; UNIQUE(asset_id,provider_id,url) |
| media | id, object_key UNIQUE, sha256, content_type, size_bytes, width, height, source_url, rights_note, revision, created_at, unreferenced_at NULL, deleted_at NULL；删除仅墓碑，不立即删 R2 |
| app_media | app_id, media_id, role, sort_order, alt_text; UNIQUE(app_id,media_id,role) |
| alternatives / app_alternatives | id, slug, name, description; 软件关联及推荐理由 |
| collections / collection_apps | slug, title, description, visibility, revision, cover_media_id; 软件关联、排序 |
| articles / app_articles | title, url UNIQUE, published_at, cover_media_id; 关联及排序 |
| sync_jobs | id, upstream_id, kind, state, attempt, next_run_at, lease_until, lease_token, last_error, created_at, updated_at |
| sync_http_cache | upstream_id, request_key, etag, last_modified, checked_at; 联合唯一 |
| daily_site_stats | date, metric, count; PRIMARY KEY(date,metric)，所有主键列 NOT NULL |
| daily_app_stats | date, app_id FK, metric, count; PRIMARY KEY(date,app_id,metric)，所有主键列 NOT NULL |
| daily_source_stats | date, source_id FK, count; PRIMARY KEY(date,source_id)，所有主键列 NOT NULL；只统计来源点击 |
| security_event_outbox | event_uid UNIQUE, resource_key, action, reason, payload_json, created_at, uploaded_at NULL；安全事件补传及恢复校验 |
| admins / admin_sessions | 用户名、密码哈希；会话哈希、过期时间、撤销状态 |
| login_attempts | SHA-256 限流键、window_start、attempts；持久化15分钟窗口，不保存原始IP |
| audit_logs | actor_id, action, entity_type, entity_id, summary, before_json, after_json, created_at |
| settings | key UNIQUE, value；仅非敏感配置 |

索引：apps(visibility,published_at)、releases(app_id,visibility,published_at)、release_assets(release_id,visibility)、app_upstreams(sync_enabled,next_sync_at)、sync_jobs(state,next_run_at)、各外键和统计日期。避免循环外键初始化问题：preferred_release_id 可空，发布时校验版本确属当前软件且可见；同步后在同一事务内重算自动推荐。版本与上游/软件归属一致性需通过外键组合约束或明确服务层校验。

FTS5 使用独立索引表（以 app_id 映射 rowid）及 GoJieba 搜索模式分词；更新公开内容、标签和替代关系时同事务维护，提供可重建命令。搜索不作为事实数据来源。

## 8. 数据生命周期与一致性

编辑内容和上游同步字段分离：中文简介、人工分类、别名、规则、发布状态永远不被同步覆盖。仅同步 Stars 等上游专属字段不增加人工 revision；涉及人工可编辑字段的任何变更均遵守 revision 并发约束。

schema 3 增量保存完整核对期限、失联复核计数、分页响应缓存和任务阶段数据；`sync_stage` 按任务保留待应用元数据，`sync_logs` 保存有界任务历史。`releases.sync_complete` 表示文件批次是否已全部提交；有效 `preferred_release_id` 仅引用完整版本，`apps.preferred_release_override_id` 独立保存人工选择意图，避免处理期间丢失选择。文件另存人工推荐标记及完整扫描的已见/缺失计数，人工与自动判定分别维护。

schema 5 仅增量添加公开列表/更新时间、精选、名称搜索及精确别名的四个覆盖索引，避免公开筛选与计数逐行读取 Markdown 正文；不改变字段、状态、外键或稳定资源标识。软件页与文件来源按当前页在同一事务中批量读取，保持分页顺序、来源审核与指纹校验。

- visibility：draft、published、hidden、blocked；管理员维护。软件和版本、安装包必须分别满足公开条件。
- upstream_state：active、archived（仅适用仓库）、unavailable、withdrawn；由同步维护。归档不等于撤回；暂时的 API 故障仅更新 sync_status，不改变公开状态。确认撤回或私有化后禁止相应下载。
- sync_status：pending、running、success、failed；health_status：unknown、healthy、degraded、unavailable。健康检测不会解除人工封禁。
- approval_state：pending、approved、rejected。第三方代理按提供者审核及文件身份绑定规则控制启用；提供者配置变更时旧审核失效，官方来源不依赖第三方审核。

软件详情允许展示归档项目；下载必须同时满足软件、版本、安装包 visibility=published、上游未撤回/不可用、来源启用和适用审核。自动推荐版本不可指向隐藏或撤回版本。图片先上传验证再提交 DB 引用，失败产生的孤儿由延迟垃圾回收处理。

安全下架、撤回、来源禁用与审核撤销事件以稳定资源标识写入本地 outbox 和 R2 独立事件对象，长期保留；恢复旧数据库时按部署文档重放限制性事件。数据库与 R2 不具备分布式原子提交，恢复流程采用默认关闭下载的安全门禁。
