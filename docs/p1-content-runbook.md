# P1 内容管理操作手册

本阶段新增后台 `/admin/`、管理API及公开内容只读API。公共SSR页面、Release同步执行器、下载及运营页面尚未实现。所有生产部署仍须满足 delivery-plan 的上线门槛。

## 构建与测试

Go 1.27.4、CGO/GCC/G++；后台使用 Node 24.19.0、pnpm 12.5.1、React 19、Vite 8、TypeScript 7、Tailwind 4、shadcn radix-nova，颜色来自 Radix Colors。精确传递依赖由锁文件固定。

```powershell
pnpm --dir web/admin install --frozen-lockfile
pnpm --dir web/admin build
pnpm --dir web/admin lint
go test -tags sqlite_fts5 ./...
go test -race -tags sqlite_fts5 ./...
go vet -tags sqlite_fts5 ./...
go build -tags sqlite_fts5 -o .local/bin/server.exe ./cmd/server
go build -tags sqlite_fts5 -o .local/bin/ops.exe ./cmd/ops
docker build -f deployments/Dockerfile -t opensource-hub:p1-content .
```

Go嵌入 `web/admin/dist`。修改前端后先build再构建Go；Docker先独立构建后台，再嵌入二进制。Tailwind源扫描限定src，避免把上次dist作为输入造成重复构建不一致。后台CSP仅允许同源脚本/样式和HTTPS图片，动态接口及后台HTML为no-store，带哈希的静态资源长期缓存。lint中两个shadcn生成组件的Fast Refresh导出提示仅影响开发热更新。

## 升级与配置

保留现有数据库，按 [P0手册](p0-runbook.md) 先导出并验证快照，再停止入口、应用及复制者。更新镜像并执行独占迁移：

```sh
docker compose stop caddy app litestream
docker compose run --rm ops migrate --out /data/pre-migration
docker compose up -d app litestream caddy
```

`ops migrate` 在修改schema前自动导出备份；schema 1升级至2。正常server拒绝旧schema，不隐式迁移。回滚应用不能通过Down删除数据；需要回退时使用经验证的备份与新复制generation，遵守恢复门禁。旧schema快照恢复时，只在隔离副本执行前向迁移，原快照及哈希保持不变。

生产 `app.env` 配置 `APP_BASE_URL=https://实际域名`、媒体R2凭证/桶/前缀、`MEDIA_BASE_URL=https://图片自定义域名`、安全事件存储及既有数据库实例配置。`GITHUB_TOKEN` 可选，只授予读公共仓库所需权限；不配置时使用匿名配额，耗尽明确报错。`TRUSTED_PROXY_CIDRS` 仅指定实际反向代理网段，默认不信任转发头；Compose内部CIDR应由部署者核实，不能把公网全范围设为可信。

后台通过HTTPS访问，同源Cookie始终Secure。开发可使用本机可信TLS反向代理到127.0.0.1:8080；使用Vite时，仍以HTTPS开发入口为APP_BASE_URL并代理 `/api` 到Go。浏览器端不存储密码、会话或CSRF到localStorage，localStorage只保存主题。

后台登录过期会保留当前内存中的编辑内容，重新登录后可以继续保存；关闭页面或刷新仍须处理未保存提示。已发布软件的“保存并更新”直接更新公开内容，未发布条目的“保存草稿”不发布。隐藏或安全下架不会自动提交尚未保存的正文。分类、标签与文章可在软件编辑页查找并新增；“管理版本与文件”携带软件上下文，支持现有推荐版本与文件分类操作。联系渠道在 `/admin/settings` 维护，运行状态中的技术指标和审计按需展开。

后台只输入密码，无需账号。先运行P0手册的 `ops init` 初始化数据库，在私有 `app.env` 中设置 `ADMIN_PASSWORD`（16–1024 UTF-8 字节，无默认值），然后启动应用。Compose 的 `env_file` 会加载该文件；直接运行二进制时需由启动器将私有文件内容注入同名环境变量，应用不会自动读取当前目录的 env 文件。配置文件权限设为仅部署用户可读，不将真实密码写入命令行、终端历史、仓库或镜像；Compose env 文件内建议使用单引号保留 `$`、`#` 和空格。不能用测试fixture初始化生产。修改配置后重启应用会使旧会话失效，相同密码重启保留有效会话，恢复会清空会话。

单条新收录 GitHub 项目后，编辑表单自动预填分类、标签及支持平台建议，并标记未保存。分类和标签依据仓库名称、简介、Topics 与现有分类/标签名称、slug 及常用中英文词汇匹配，不自动创建新分类或标签。平台从按 `published_at` 最新的非草稿 Release（包括预发布）的全部已上传安装附件推断，排除源码、校验、签名及调试文件；无法识别的项留空，不默认推断 Web。确认或调整后点击保存，再人工审核发布。返回列表或刷新前，未保存建议按现有离开确认机制处理。重复收录保留已有人工值，不再生成建议；批量 API 沿用原有收录结果，不执行交互识别。识别在仓库导入事务提交后执行，GitHub 请求沿用共享预算和限流，平台扫描最多8秒；没有 Release、没有可识别附件、上游失败或超时均在表单提示，已创建草稿仍保留。

详细介绍已接入 [UIW Markdown Editor](https://github.com/uiwjs/react-md-editor) 4.2.5 的公开 headless 编辑命令，MIT许可，按需加载。提供标题、粗体、斜体、引用、链接、代码块、列表和分隔线工具，以及 Ctrl/Cmd+B、Ctrl/Cmd+I；保留原生中文输入、选区和撤销。默认边写边预览，可切换仅编辑或仅预览；手机上下排列。预览在输入停顿250ms后调用原有 `/api/admin/v1/preview`，复用发布页Goldmark和bluemonday规则，取消过期请求，失败显示错误并可重试。格式操作和预览不会自动保存或发布；点击保存才写入原始 `description_md`。编辑模块加载失败可继续使用源码输入和预览，不要求修改CSP或使用外部CDN。

防爆破使用持久化固定15分钟窗口，所有登录尝试（含成功）每IP最多5次、全局最多30次，Argon2id并发最多2个。超限返回429及 `Retry-After: 900`，重启或修改密码不能重置计数；等待窗口到期后重新尝试。默认忽略外部转发IP头，如需区分反向代理后的访客，在 `TRUSTED_PROXY_CIDRS` 中仅配置实际可信代理网段，保证应用端口仅由该代理访问。

## 收录与发布

1. 登录后台，先创建必要分类；标签、文章可按需添加。
2. 软件页输入标准GitHub仓库地址收录，重复仓库返回原编辑记录。也可手动创建草稿并验证关联上游；支持多个上游仓库。
3. 编辑名称、中文名、地址标识、简介、Markdown、分类/标签/平台/文章及图片。缺许可证保留“未提供”，不要自行推断开源许可。
4. 上传PNG/JPEG/WebP，图标最大256px，截图/文章封面最大1600px；填写来源/授权说明并保存。图片库支持元数据编辑，仍有引用的图片不能移除，移除不会删除R2对象。
5. 预览净化后的Markdown，确认内容和上游后勾选“已审核内容与来源”，发布。未满足简介、分类或有效上游条件时返回明确错误。
6. 隐藏立即从公开列表、详情及索引移除。安全下架还需原因，写入本地限制和持久outbox；解除下架必须复核及填写说明，仅回到待审草稿，重新审核后才能发布。

编辑冲突返回409，当前输入保留，重新加载最新记录再决定修改；不自动重试覆盖。切换页面或关闭时，未保存内容有确认提示。旧slug永久保留，公开时301指向新slug，隐藏/下架后旧新slug均404。仅无版本、合集和替代关系引用的草稿可确认删除。

写入、上传、批量/单条收录及退出请求进行期间锁定页面切换，防止迟到响应清除另一份未保存内容。图片库列表支持分页；首版编辑器图片/文章封面选择器仅载入最近100张，旧关联ID仍保留。超过此规模时，关联选择器分页及已关联旧图按ID补载列为后续界面改进，不通过无界拉全库解决。

公开内容API `/api/v1/apps` 和 `/api/v1/apps/:slug` 只返回published且approved的安全字段，不包含管理员、revision、内部UUID和任务数据。版本/下载路由尚未开放。具体字段、分页、状态及错误格式见 [OpenAPI](openapi.yaml)。

## 验收与外部测试

自动测试覆盖会话、CSRF、固定过期、登录限流、同revision并发、幂等导入/改名/缺许可证/无Release/多上游、图片格式/大小/像素/透明/去重/队列/存储与DB失败、引用宽限、发布隔离、slug及历史恢复事件。

专用R2测试显式启用，常规测试自动跳过：

```powershell
$env:HUB_R2_TEST_CONFIG=(Resolve-Path s3-r2-test.local.json).Path
$env:HUB_P1_ARTIFACT_DIR=Join-Path (Get-Location) '.local/p1-r2-content'
go test -tags sqlite_fts5 ./internal/integration -run '^TestR2P1ContentLive$' -v -count=1
```

配置必须声明dedicated-test并指定独立前缀。测试只写新的UUID子前缀，不删除旧对象；报告不含密钥。它验证S3读回，不证明生产图片自定义域名已配置或大陆网络可达。

真实浏览器本地fixture使用临时库、mock GitHub和内存图片存储，独立于真实R2验收：

```powershell
$env:HUB_P1_BROWSER_SERVER='1'
go test -tags sqlite_fts5 ./internal/admin -run '^TestBrowserServer$' -v -count=1 -timeout 25m
```

访问回环 `https://localhost:18443/admin/`，测试密码在测试源码/运行日志给出；仅在此隔离fixture接受自签证书。结束时POST回环 `/__test_stop` 或等待20分钟退出。截图见 `output/playwright/`；实际验收结论见 progress.md。微信内置浏览器、生产TLS/自定义域名、长期运行及目标机器总内存/性能仍须上线阶段验收。

依赖及实现依据：[Gin](https://github.com/gin-gonic/gin)、[Goldmark](https://github.com/yuin/goldmark)、[bluemonday](https://github.com/microcosm-cc/bluemonday)、[Go image](https://pkg.go.dev/image)、[Go CrossOriginProtection](https://pkg.go.dev/net/http#CrossOriginProtection)、[GitHub重定向](https://docs.github.com/en/rest/using-the-rest-api/best-practices-for-using-the-rest-api)、[shadcn](https://ui.shadcn.com/docs/installation/vite)、[Radix Colors](https://www.radix-ui.com/colors/docs/palette-composition/understanding-the-scale)、[Tailwind源扫描](https://tailwindcss.com/docs/detecting-classes-in-source-files)、[pnpm冻结安装](https://pnpm.io/cli/install)。沿用成熟库完成密码哈希、Markdown净化和图像编解码，未自研解析器或组件基础设施。


### 后台页面地址与离开保护

后台使用 [React Router](https://github.com/remix-run/react-router) 的浏览器路由与导航拦截，复用现有 Radix 组件，不自行维护 History 栈。默认入口 `/admin/` 跳转 `/admin/apps`；各管理模块有独立路径，新建为 `/<模块>/new`，编辑为 `/<模块>/<id>/edit`，例如 `/admin/apps/12/edit`。下载提供者使用 `/admin/sources/providers/3/edit`，文件来源使用 `/admin/sources/assets/10/sources/11/edit`。未登录时先登录，保留原地址。

软件列表使用 `q`、`visibility`、`page`；编辑和返回列表保留这些查询参数。统计使用 `from`、`to`、`app_id`；图片分页使用 `page`，表单图片库使用 `media_page`。其他选择器使用 `app_q`、`app_page`、`releases_page`、`files_page`，下载文件选择使用 `app_id`、`release_id`、`asset_id`；运行状态的两个分页分别使用 `jobs_page`、`audit_page`。输入搜索词替换当前历史条目，筛选和翻页产生可前进后退的记录。

切换页面及浏览器前进后退时，未保存修改需选择继续编辑或放弃。刷新、关闭页签和站外跳转使用浏览器原生确认；确认离开会丢弃未保存内容，不自动保存草稿。当前页内翻页保留表单。保存请求未结束时暂缓页面切换，结束后依保存结果继续导航或提示保留修改。新建保存成功后地址替换为记录的编辑地址，收录建议只在首次进入编辑页时消费。

验收脚本：`scripts/acceptance/admin-router-browser.js`，用已登录的 Playwright CLI 浏览器运行；写操作全部拦截，验证地址与历史、直达加载、离开保护、保存竞态和查询参数恢复。`internal/web/admin_routes_test.go` 验证深层地址返回入口 HTML、缺失静态资源保持 404 及 CSP。
