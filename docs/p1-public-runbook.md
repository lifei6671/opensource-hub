# P1 公共前台操作手册

## 构建和升级

运行 `pnpm --dir web/admin install --frozen-lockfile` 和 `pnpm --dir web/admin build`，一次构建 React 后台及公共 Tailwind/Alpine 资源；随后构建 Go 服务。Go 嵌入 `web/site/templates`、`web/site/dist` 及后台 dist，生产不运行 Node。测试命令见根 README。公共页面采用 Go html/template SSR，表单、检索、筛选及下载链接在关闭 JavaScript 时仍可使用。

本阶段沿用 schema 3，无新表或重建数据库。按 P0 手册停止旧写实例并备份后运行 `ops migrate`，启动 `opensource-hub:p1-public`；既有旧库迁移、恢复门禁及安全事件流程保持有效。不能把历史备份复制到正在运行的库。

公共页面动态响应全部 `Cache-Control: no-store`，不启用应用页面缓存；Cloudflare 绕过动态 HTML、API、管理及 download，只有哈希静态资源和图片可长期缓存。下架、停用、审核变化在后续请求直接查询当前状态，无需引入 CDN Purge 或缓存失效系统。

## 页面及搜索

| 页面 | 内容 |
| --- | --- |
| `/` | 搜索、精选、分类、最近收录与最近更新 |
| `/apps` | `q/platform/category/tag/sort/page` 可组合筛选 |
| `/categories/:slug` | 分类目录；变更筛选提交至软件目录 |
| `/updates` | 默认按最近内容或版本变化排序 |
| `/apps/:slug` | 人工介绍、图片、项目信息、推荐版本和安装包 |
| `/apps/:slug/releases` | 按发布时间及稳定ID分页的历史版本，标识预发布 |
| `/apps/:slug/releases/:id` | 稳定版本详情，支持平台、架构及文件分页 |
| `/about` | 站点范围、软件文件与第三方来源说明 |

目录每页24条；公共API允许 `page_size` 1至100。关键词最多100字符，使用 GoJieba CutForSearch 与索引一致分词，FTS5按10/8/6/5/4/1权重匹配，补名称和别名LIKE；精确名称及别名优先，稳定ID完成排序。平台、分类、标签独立组合，URL可分享。文件默认展示全部平台，浏览器识别只提供“仅看当前系统”的快捷筛选，架构始终由用户选择。没有有效推荐或安装包时仍提供项目官网及历史版本入口。

软件仅published/approved公开；版本及文件分别满足published/active，版本必须sync_complete，上游允许active/archived。草稿、隐藏、封禁、撤回和未完成版本不进入页面、公共版本API或下载。历史slug永久跳转至当前slug，过滤不公开对象后才重定向。

公共读API见 OpenAPI 0.4.0：`GET /api/v1/apps`、`/apps/:slug`、`/apps/:slug/releases`、`/apps/:slug/releases/:id`、`/apps/:slug/latest` 和 `/categories`。返回明确公开投影，不包含内部revision、租约、来源审核凭证。最新推荐不存在时latest返回404；指定版本接口的pagination作用于文件。

## 索引重建和词典

词典目录通过 `JIEBA_DICT_DIR` 配置，索引与查询共用该词典。修改自定义用户词典后，停止应用写实例，使用同一词典运行 `ops reindex` 并重新启动应用。命令校验实例归属并取得writer锁，在一个事务内重建派生索引；失败回滚，不改变内容或公开状态。正常发布、编辑、标签变化仍在业务事务内更新索引。不能仅更新查询词典而保留旧索引。

## 下载来源管理

配置通过同源管理API执行，必须安全会话和 `X-CSRF-Token`；字段及响应见 OpenAPI。当前前台展示与管理API已实现，完整来源管理界面、网络主动健康探测和运营控制台属P2。

1. 启动后来源worker幂等建立固定GitHub官方提供者。通过 `GET /api/admin/v1/download-providers` 查询其实际ID；保留UID的类型、主机和模板不可改写，允许人工停用。官方地址仅来自验证过的GitHub Release Asset，不访问或存储二进制。
2. 用 `POST /download-providers` 创建mirror或github_proxy，默认pending/disabled；提交name/type/host，代理再提供url_template。host为固定小写公开DNS主机，不含端口、IP、凭证及路径；代理只允许HTTPS前缀路径，结尾一个 `{official_url}` 或 `{official_url_encoded}`。前者保留收录URL原始编码，后者对整个地址进行一次路径编码，按提供者真实契约选择，不猜测规则。
3. 核对服务条款、授权及使用范围后，以当前revision `PATCH /download-providers/:id` 设置approved/enabled，并提供 `reviewed=true`、`authorization_note` 和 `reason`。不预置或自动审核任何公共代理服务。
4. 来源worker每批200个文件，在批间释放事务；一轮结束后1分钟再核对，新同步文件同事务建立候选来源。已审核提供者可为带上游官方摘要的新资产自动建立有效绑定；没有摘要的第三方文件为pending/disabled，必须 `PATCH /sources/:id` 逐项复核。用 `GET /assets/:id/sources` 读取ID、revision和审核状态。
5. 授权镜像通过 `POST /assets/:id/sources` 提供provider_id和该固定主机的文件HTTPS URL，再人工审核启用。拒绝凭证、查询、片段和跨主机地址。既有来源不能更换provider，官方/代理地址不能手工改写为任意URL。URL修改使旧审核失效。
6. 上游同ID资产身份变化时先记录旧来源撤销事件；第三方绑定保持pending/disabled，包含地址改变产生的新记录，不能因存在摘要自动恢复旧审核。新的实际内容须人工复核；官方绑定可按验证后的上游地址刷新。
7. 提供者主机、模板或类型变更会重置disabled/pending，需重新审核。停用或撤销审核需要原因，立即本地生效并写独立安全事件。普通重建不能解除人工停用，人工重新启用和审核均须明确复核。

以上管理路径均以 `/api/admin/v1` 开头。SHA-256缺失返回null并显示“上游未提供”，不伪造校验值。授权镜像、第三方加速和官方下载分开显示；未知健康状态不宣称线路可用或默认推荐，第三方无摘要也不自动推荐。服务端不探测外部下载站，因此不存在按用户输入服务器取文件的入口；未来加入探测时须按既有SSRF及逐跳验证规范实现。

## 跳转、停用和恢复

`GET /download/:asset_id/:source_id` 仅接受已收录内部ID，不接受任意URL或查询参数。每次重新检查软件、版本、文件、上游、来源及提供者当前状态，核对文件指纹和provider revision，再按固定配置生成并比较目标，成功返回302/no-store/noindex。来源停用后旧链接返回明确HTML错误及返回软件详情入口，不静默切换线路。第三方服务后续的浏览器端行为由其自身负责，本站不跟随下载站重定向、不转发Token。

下载同时检查库外运维状态、实例归属、ReplayComplete与DownloadsEnabled。恢复后默认关闭下载，即使页面中历史版本仍可查看，链接也不能绕过门禁；先重放限制事件，人工复核后执行既有 `ops enable-downloads --reviewed`。未上传的事件不可能保证从R2恢复，本阶段不改变P0灾备边界。

访问/点击使用UTC匿名计数，内存最多512组，每30秒短事务写入站点、软件及来源各层统计，退出尽力刷新；不保存IP或指纹。计数表示访问或点击，不是完成下载，进程崩溃、缓冲满或统计写失败可能损失少量数据，不影响跳转正确性。

## 验收边界

本阶段验证本地PC/手机尺寸、筛选和跳转链路，mock GitHub/对象存储、真实本机浏览器与Linux镜像分开记录。真实R2兼容性沿用P0/P1内容验收；公网图片域名、微信内置浏览器、大陆运营商网络、目标VPS性能及完整生产恢复时限仍须P2实测。合集、替代关系、完整SEO/订阅、反馈与上线评估按delivery-plan后续推进。
