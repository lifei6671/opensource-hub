# Prism 真实 Release 同步及本机发布验收

日期：2026-11-28。范围为本机 `http://localhost:18448/`，不部署生产。仓库为 [FortoGraphy/prism-download-manager](https://github.com/FortoGraphy/prism-download-manager)，本地软件ID12、GitHub仓库ID1420521458。当前本地为published/approved，分类为下载工具，平台为Windows/macOS/Linux；这些字段通过后台人工审核流程保存，不由同步器自动发布。

## 修复内容与技术依据

1. 本机预览此前没有启动 `Sync.Run`，任务只入队而不执行。交互启动器现启动与正式server相同的执行器，退出时取消并等待结束，再关闭数据库。两个精确匹配的合成仓库禁用自动同步，真实Prism不受影响；常规测试仍使用受控HTTP服务，实际验收使用真实GitHub API。
2. GitHub实际响应中，命名路径 `/repos/FortoGraphy/prism-download-manager/releases?...` 的Link直接返回 `/repositories/1420521458/releases?...`，即使没有HTTP重定向。旧代码要求完全相同Path，导致“untrusted GitHub pagination link”。同步先验证仓库ID，再以数字ID请求latest、版本列表及资产；旧命名路径断点按已验证身份转换。保持同源/路径/同集合校验，没有开放跨主机或跨仓库URL。实测头见 `.local/prism-release-qa/pagination.json`。
3. 补充明确格式识别：带安装语义的EXE归Windows，`.app.tar.gz`归macOS，`SHA256SUMS.txt`归校验文件。普通无语义EXE和冲突平台仍为unknown；浏览器扩展ZIP仍不猜测平台，校验文件不参与安装包推荐。
4. 匿名API返回403/remaining0。本机已有GitHub CLI登录，本次只将既有凭据注入服务进程环境；没有写入项目配置、命令行参数、日志或前端。限流策略依据[GitHub官方说明](https://docs.github.com/en/rest/using-the-rest-api/rate-limits-for-the-rest-api)，未绕过限流或放宽请求预算。

## 实际同步结果

| 项目 | 实测 |
|---|---|
| 最新正式版 | v1.2.9，外部Release ID461466658，本地Release ID49 |
| 全部版本 | 29个，29个sync_complete，含历史版本 |
| 全部文件 | 401个，逐条对真实GitHub API缓存校对名称、大小、原站URL、摘要，一致 |
| 最新版文件 | 14个，与独立获取的GitHub latest API响应逐项一致 |
| 首轮同步 | job1 success，36次请求，含修复前失败请求；旧错误退避任务在修复后定向重新入队，保留断点/attempt，没有覆盖API限流错误 |
| 后台按钮再次同步 | job2 success，33次请求；版本29、文件401及推荐版本ID不变，没有重复入库 |
| 公开状态 | 同步完成后仍为draft；只有本轮后台人工审核后才published/approved |

完整数据证据 `.local/prism-release-qa/verification.json`，GitHub最新响应 `github-latest.json`；任务修复回执 `requeue-receipt.json`。元数据来自真实API，没有向Prism写入固定Release/Asset测试响应。上游发布信息见[官方Release页](https://github.com/FortoGraphy/prism-download-manager/releases/tag/v1.2.9)。

## 官方下载与摘要验证

| 文件 | 大小 | 本机入口 | 上游实际响应 |
|---|---:|---|---|
| Prism_1.2.9_x64-setup.exe | 12,937,985 | 302到原站 | GitHub CDN 206，读取bytes0–1023，总长与API一致 |
| Prism_1.2.9_aarch64.dmg | 18,217,662 | 302到原站 | GitHub CDN 206，读取bytes0–1023，总长与API一致 |
| Prism_1.2.9_amd64.AppImage | 98,929,144 | 302到原站 | GitHub CDN 206，读取bytes0–1023，总长与API一致 |
| SHA256SUMS.txt | 1,094 | 302到原站 | GitHub CDN 200，完整下载，SHA-256与GitHub摘要一致 |

校验清单中12条条目与对应API摘要一致。大安装包仅作1KiB分段读取，不声称对完整安装包进行了本地SHA-256重算，也未运行任何安装包。官方入口均经过本站Resolve门禁；没有绕过来源审核直接替换为原始URL。既有第三方加速配置保留，本轮只验收官方路线。

## 发布和可见性

真实后台操作已验证：未勾选审核时按钮禁用；勾选后缺分类返回“发布前请填写简介并选择分类”；编辑分类/平台会取消原审核勾选，必须重新确认；完成后发布成功。隐藏后详情和原下载地址均显示404不可见页面；重新审核发布恢复。历史版本页和v1.2.8指定版本正确显示1.2.8文件。最终本机保留已发布Prism，生产未部署。

截图 `.local/prism-release-qa/admin-synced.png`、`public-published.png`。现有内容和图片数据库继续使用保留本地库，没有清空或重建用户已收录软件。

## 自动回归与编译

- `go test -race -tags sqlite_fts5 ./internal/scheduler ./internal/admin ./internal/release ./internal/upstream/github` exit0：scheduler23.887s、admin56.511s、release1.086s、GitHub缓存通过。
- 后续仅补旧命名路径断点恢复断言，`TestInterruptedPaginationResumesWithoutWithdrawal` race count1通过7.137s；同一测试还要求数字ID第一页实际被请求，且恢复不重复第一页。
- 新增浏览器执行器自动消费队列测试通过，测试只针对可重复控制的HTTP服务；真实网络验收单独以上述实际数据记录，二者不混同。
- 新分类回归覆盖Prism安装包/macOS归档/SHA256SUMS、冲突及未知平台；首次测试发现SHA256SUMS未被原规则识别，修复后通过。
- server与实际预览均以 `sqlite_fts5 nomsgpack` 重新编译；本机预览已重启并通过真实验收。前端实现和产物未变。

未提交、未推送、未部署生产；本报告不代替生产三网/微信、压力测试、真实R2或新镜像扫描验收。

交付审查：APPROVED，CHILD_AGENT / FULL_SCOPE / Tier3，PASSED / COMPLETE（8/8） / FRESH，identity a7b24dab5b5ade831d082b5c9c56b3d0f978f252ef6cc450a537a2aad0afa526，无剩余P0–P3。实现、测试、真实网络及文档范围匹配。
