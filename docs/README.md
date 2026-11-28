# OpenSource Hub 技术文档

本目录是首版开发基线。参考 OpenUse（https://openuse.app/）的软件目录与版本下载体验，面向公众号读者提供精选开源软件索引、版本追踪及可信外部下载来源。

| 文档 | 内容 |
| --- | --- |
| [architecture.md](architecture.md) | 产品范围、架构、页面、工程结构、数据模型 |
| [初始技术方案审查归档](reports/initial-plan-review.md) | 2026-11-27初始文档的历史审查意见，当前状态以实施及验收记录为准 |
| [implementation.md](implementation.md) | 导入、同步、下载、图片、搜索、接口和安全 |
| [deployment-and-recovery.md](deployment-and-recovery.md) | SQLite、R2、Litestream、部署及灾难恢复 |
| [delivery-plan.md](delivery-plan.md) | 开发阶段、验收及发布门槛 |
| [progress.md](progress.md) | 已完成事项、待办、技术决策及验收记录 |
| [p0-runbook.md](p0-runbook.md) | P0 开发、部署门禁、快照与恢复命令 |
| [p1-content-runbook.md](p1-content-runbook.md) | 后台构建、升级、HTTPS、收录与发布流程 |
| [p1-sync-runbook.md](p1-sync-runbook.md) | 版本同步、配额、人工标注、升级及续跑 |
| [p1-public-runbook.md](p1-public-runbook.md) | 公共页面、搜索索引、可信下载来源及恢复门禁 |
| [p2-operations-runbook.md](p2-operations-runbook.md) | 合集、替代关系、统计、反馈、来源停用及运行状态 |
| [p2-launch-runbook.md](p2-launch-runbook.md) | 安全扫描、独立压力测试、真实R2灾备及生产人工门槛 |
| [scheduled-operations-runbook.md](scheduled-operations-runbook.md) | 快照与恢复校验定时器、告警webhook、配置及隔离验收 |
| [P2上线验收记录](reports/p2-launch-2026-11-28.md) | 实际结果、失败证据、测量范围及未关闭阻断项 |
| [第三方安全告警处置](reports/security-refresh-2026-11-28.md) | 最新依赖、逐CVE依据、新镜像扫描及回归证据 |
| [性能修复与复测](reports/performance-2026-11-28.md) | SQL瓶颈、readiness隔离、50并发实测及目标机验收边界 |
| [性能镜像安全复扫](reports/security-rescan-2026-11-28.md) | 同一压测制品的最新扫描、13项逐条依据与实际R2/安全回归 |
| [openapi.yaml](openapi.yaml) | 当前已实现的健康检查、管理及公共内容 API |

首版由单管理员通过密码及安全会话登录、独立收录和编辑，访客匿名浏览。下载支持官方、作者授权镜像及审核后启用的 GH-Proxy 类第三方文件加速来源；Go 服务仅负责跳转。中文搜索采用 GoJieba + SQLite FTS5。部署前须固定依赖版本并验证配置；文档中的性能、恢复及保留参数属于初始目标。
