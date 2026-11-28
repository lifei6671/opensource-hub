# OpenSource Hub

面向微信公众号读者的精选开源软件索引与版本追踪网站。采用 Go + Gin + SQLite 模块化单体，图片使用 Cloudflare R2，数据库使用 Litestream 持续备份。

当前已实现 P0 基础设施与备份恢复、P1 内容管理、GitHub 版本同步、公共前台及 P2 运营。访客可浏览、搜索、筛选、查看历史版本并通过已审核来源跳转下载。管理员可在 `/admin/` 收录和发布软件；后台支持合集、替代关系、统计、来源审核停用、任务与运行状态；公共页面提供反馈联系渠道、SEO 与 RSS。版本、安装包和规则也提供管理 API。生产上线专项另行验收。

本地开发需要 Go 1.27.4、CGO 和 GCC/G++：

```sh
go test -tags sqlite_fts5 ./...
go test -race -tags sqlite_fts5 ./...
go vet -tags sqlite_fts5 ./...
go build -tags sqlite_fts5 -o .local/bin/server ./cmd/server
go build -tags sqlite_fts5 -o .local/bin/ops ./cmd/ops
docker build -f deployments/Dockerfile -t opensource-hub:p2-security .
```

首次运行必须显式执行 `ops init`，正常启动不会创建空库；恢复必须使用新复制路径并保留关闭的下载门禁。配置示例见 [deployments/env.example](deployments/env.example)，完整命令和恢复流程见 [P0 运维手册](docs/p0-runbook.md)。

P2 上线专项的安全、压力及真实 R2 灾备命令见 [上线验收手册](docs/p2-launch-runbook.md)，实际结果与未关闭阻断项见 [验收报告](docs/reports/p2-launch-2026-11-28.md)。第三方依赖升级及系统告警适用性核验见 [安全处置记录](docs/reports/security-refresh-2026-11-28.md)。当前性能未达标，真实断网及生产人工验收尚未完成，整体上线仍被阻断。

后台源代码位于 `web/admin`，使用 Node 24.19.0 和 pnpm 12.5.1。执行 `pnpm --dir web/admin install --frozen-lockfile`、`pnpm --dir web/admin build` 和 `pnpm --dir web/admin lint`。生成资源随 Go 二进制嵌入，Docker 会重新构建前端，运行时无需 Node。安全 Cookie 要求通过 HTTPS 访问后台；升级、配置与操作步骤见 [P1 内容管理手册](docs/p1-content-runbook.md)。

同步配置见 [P1 同步手册](docs/p1-sync-runbook.md)，公共页面、索引重建及来源审核见 [公共前台手册](docs/p1-public-runbook.md)。后台构建命令同时生成公共Tailwind/Alpine CSP资源，均由Go嵌入。运营操作、指标限制与升级步骤见 [P2 运营手册](docs/p2-operations-runbook.md)。技术基线见 [docs](docs/README.md)，开发进度及实际验收结果见 [docs/progress.md](docs/progress.md)。真实 R2 测试需要专用测试桶和本地凭证文件，常规测试及容器构建不需要生产凭证。
