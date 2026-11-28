# 部署、SQLite 持续复制与灾难恢复

## 1. 部署模型

生产单 VPS（初始 2 vCPU、2 GiB RAM、20 GiB SSD），本地磁盘存储 SQLite；Docker Compose 启动 app、litestream、caddy。公共域名 apps.example.com，图片域名 assets.example.com，均由运营者替换。Cloudflare SSL Full (strict)，Caddy 自动申请和续期公开可信 TLS 证书（使用可达的 ACME 验证方式，部署时验证证书链、域名与 Full strict）；源站入口限制为必要端口，app 8080 与 Litestream 9090 仅容器内部可达。公网域名和大陆网络性能需上线前实测，不保证海外 CDN 在大陆可用。

镜像使用固定版本/摘要，多阶段构建前台 CSS、React 静态产物及 Go 服务，Go 构建启用 CGO 和 sqlite_fts5，构建阶段提供 C/C++ 工具链以支持 go-sqlite3 和 GoJieba；运行镜像包含对应运行库和固定词典。应用内存限制初始 1 GiB，Litestream 和 Caddy 分别设合理资源预算并预留主机余量，实测后调整。运行用户非 root，应用容器仅数据目录可写。Docker Compose 配置、环境变量示例及运维脚本纳入仓库，真实密钥不提交。

## 2. SQLite 配置

数据库 /data/app.db 位于本地持久化卷。WAL、synchronous=FULL、busy_timeout=5000、foreign_keys=ON；连接级参数对每个连接生效，通过驱动 DSN/初始化配置。业务读连接池4，写连接池1，写事务短小；不在事务内请求网络。应用不要主动执行激进 WAL truncate，监控 WAL 和磁盘空间并与 Litestream 检查点机制协调。读写池必须打开同一真实文件，迁移前停止服务或处于独占维护流程。

readiness另保留1个query-only探针连接，避免业务读事务耗尽读连接时发生健康检查排队饥饿。每次仍读取同一实际数据库的实例/复制代际并核对外部运维状态与重放门禁，2秒截止；不是缓存健康状态或无条件返回200。探针不承担业务查询，随DB一起关闭。

启用 FTS5 并在启动检查中验证。统计批量聚合，避免每次点击都产生备份写入。不可直接 cp 活跃的 app.db 作为备份，不把 SQLite 直接放到 R2、SMB 或其他对象存储挂载路径。

## 3. R2 存储与凭证

| 桶 | 用途 | 访问 |
| --- | --- | --- |
| opensource-media | 图标、截图、封面 | 自定义域名公开 GET，应用凭证写入 |
| opensource-backup | Litestream 复制、独立快照、安全事件 | 完全私有 |

建议备份桶内分路径 litestream/production/<generation>/app.db 、snapshots/production/ 与 security-events/production/。安全事件使用独立 UUID 对象键，不随数据库 generation 切换；长期保留，不设置自动过期。环境间必须隔离，恢复旧时间点后使用新 generation，保留原链以便回退。使用 S3 API endpoint https://<ACCOUNT_ID>.r2.cloudflarestorage.com，region auto；图片、复制、独立快照凭证按最小权限和桶隔离，尽可能为快照建立单独受控写入凭证。R2 账号开启多因素认证。安全事件写入凭证与复制权限尽可能隔离；仅在验证兼容性后为事件前缀配置防删保留策略。凭证不记录日志、不存业务 DB；配置和密钥通过权限受限的部署文件或密钥系统保存，并有独立的安全恢复渠道。

图片使用 R2 自定义域名及内容哈希 URL；禁止备份桶公共访问，禁止对 Litestream 路径设置独立过期规则。快照路径独立生命周期，按实际政策保留 30 天；若使用 Bucket Lock，须测试其与生命周期和运维操作的兼容性，不锁定 Litestream 自主管理的增量路径。

## 4. Litestream 持续复制

SQLite WAL 是本地日志，Litestream 将已提交变化异步复制到 R2（0.5.x 使用 LTX 格式）。正常网络下期望秒级 RPO，不等于同步提交或零数据丢失；备份异常不阻断公共读取，必须告警。

最低 Litestream 版本为 0.5.7（l0-retention 自 0.5.3、shutdown-sync-timeout 自 0.5.6、validation.interval 与 auto-recover 自 0.5.7 支持）。部署时固定经验证的具体稳定版本，启动前核对所有配置字段，并在测试桶进行复制、压缩及恢复测试；交付锁定版本及字段生效清单。

P0 实施锁定 **0.5.18**，实际配置以 `deployments/litestream.yml` 为准；镜像摘要同时固定。已验证 Windows 发行包输出 `0.5.18`，官方 Linux 镜像输出 `v0.5.18`，运维入口兼容两种版本输出。具体启动、导出、恢复和测试命令见 [p0-runbook.md](p0-runbook.md)，验收范围见 [progress.md](progress.md)。

```yaml
addr: ":9090"
snapshot:
  interval: 24h
  retention: 168h
l0-retention: 24h
validation:
  interval: 6h
shutdown-sync-timeout: 30s
dbs:
  - path: /data/app.db
    replica:
      type: s3
      bucket: ${BACKUP_R2_BUCKET}
      path: ${BACKUP_REPLICA_PREFIX}
      endpoint: https://${CF_ACCOUNT_ID}.r2.cloudflarestorage.com
      region: auto
      access-key-id: ${BACKUP_R2_ACCESS_KEY_ID}
      secret-access-key: ${BACKUP_R2_SECRET_ACCESS_KEY}
      force-path-style: true
      sync-interval: 1s
      auto-recover: false
```

保留目标为 7 天，L0 保留 24h，提供近期细粒度恢复点并控制对象数量；超过 L0 保留窗口使用仍可用的压缩边界。实际保留边界取决于快照、压缩及清理机制，时间点恢复只能恢复到仍存在的事务边界；通过 restore 验证，不承诺任意秒可恢复。备份成本过高时优先减少业务高频写入，其次评估同步间隔与 L0 保留窗口，不能未经验证删除增量文件。

配置文件采用单 replica，环境变量展开；生产通过私有配置文件或 secret 注入真实值。检查实际 metrics 名称再接入告警，不把单纯进程在线视为备份成功。

## 5. 独立快照

每天 UTC 02:00 生成一次 SQLite Online Backup API 一致性快照（或经验证的 VACUUM INTO 方式）；写入独立临时文件，执行 PRAGMA integrity_check、foreign_key_check，压缩并计算 SHA-256，上传日期/唯一 ID 路径及 manifest（时间、schema version、文件大小、哈希、应用版本），再验证对象存在。保留最近 30 天；失败不覆盖上次成功文件。手动重大升级或批量删除前追加独立快照。备份过程不使用运行库裸文件拷贝。提供 ops snapshot/export 命令，将一致性快照、manifest 和校验值输出到指定安全本地目录，管理员可定期保存至独立设备；两个 R2 桶仍属于同一账户故障域，不代表跨账户容灾。

每周恢复演练到独立目录，验证完整性、关键表数量、样本软件及图片引用；不连接生产调度器、不触发生产写入。备份状态面板展示最近成功复制/快照、错误、延迟、恢复验证日期；低写入情况下以真实复制水位而非最后对象时间单独判定延迟。

## 6. 启动与恢复状态机

启动操作必须显式选择 init（首次部署）或 restore（灾难恢复），默认正常启动只接受存在且校验通过的本地库。

| 状态 | 行为 |
| --- | --- |
| 本地数据库存在且正常 | 校验迁移版本；启动应用与唯一复制者 |
| 新部署，明确 init 且远端前缀为空 | 初始化 DB，执行迁移和管理员创建；开始复制 |
| 本地缺失，远端已有副本 | 进入维护模式，恢复至临时路径，验证后原子替换 |
| R2 查询失败或权限不足 | 失败退出，不将错误视为空桶 |
| 恢复失败/数据库损坏 | 停止写入，保留现场，告警并人工选择快照 |
| 本地库与远端链不一致 | 拒绝盲目重置；核对 generation、恢复点和实例归属 |

恢复前停止旧写实例及其 Litestream；不得多个写入者共享同一复制前缀。旧数据、WAL、SHM 和复制状态先隔离，验证新恢复文件后再切换。恢复历史时间点到新路径后，用新 generation 建立复制链；保留旧链及审计记录。恢复过程默认处于下载关闭的维护模式：读取并分页列举 security-events/production/ 下独立事件对象，校验格式与稳定资源标识，幂等重放所有适用限制事件（只施加封禁，不自动解除）；未知或尚未存在的目标保留待匹配限制，后续导入/同步不得绕过。事件对象缺失、读取失败或恢复来源不完整时，不自动开启下载。人工复核当前上游撤回、提供者审核、事件缺口及图片引用，确认并显式解除下载维护门禁；历史恢复中可能多封禁已重新批准的来源，须管理员复核重新启用。清除会话、恢复任务租约、重算搜索索引/缓存，完成检查后才对外服务。恢复门禁必须独立于恢复后的旧数据库（启动参数/本地运维状态，默认闭合）。

安全事件正常写入流程见 implementation.md §9。事件对象与本地 outbox 无跨系统事务；远端失败时本地封禁立即生效，持续重试及告警。若本地永久丢失且事件未上传，R2 无法重建该事件，必须通过恢复门禁和人工复核降低风险，不声称零丢失。每周恢复演练包含历史安全事件重放、重复执行、目标 ID 复用、R2 读取失败和未上传事件的维护门禁测试。

示例命令（参数以锁定版本的 --help 为准）：

```sh
litestream restore -config /etc/litestream.yml -o /data/recovered.db /data/app.db
litestream restore -config /etc/litestream.yml -timestamp 2026-11-27T08:00:00Z -o /data/recovered.db /data/app.db
sqlite3 /data/recovered.db 'PRAGMA integrity_check; PRAGMA foreign_key_check;'
```

恢复目标：正常网络且复制健康时 RPO <= 5s；小型数据库新服务器恢复 RTO <= 10min，包含启动与校验。实际由演练记录确认。Litestream 0.5.18 没有导出远端复制位置或延迟 gauge，后台显示未知；不能把本地 TXID、sync 耗时或对象修改时间当作远端复制延迟。部署运维须结合实际远端恢复演练确认 RPO；复制持续失败、快照超过 26h 未成功、磁盘使用率超过 80% 告警；超过 90% 进入维护并限制非关键写入。不要自动删除未确认的 WAL 或复制文件。

## 7. Compose 示例

```yaml
services:
  app:
    image: ${APP_IMAGE}
    restart: unless-stopped
    env_file: [app.env]
    volumes:
      - ./data:/data
    expose: ["8080"]
    stop_grace_period: 30s
  litestream:
    image: litestream/litestream:${LITESTREAM_VERSION}
    restart: unless-stopped
    command: ["replicate", "-config", "/etc/litestream.yml"]
    env_file: [backup.env]
    volumes:
      - ./data:/data
      - ./litestream.yml:/etc/litestream.yml:ro
    expose: ["9090"]
    stop_grace_period: 45s
  caddy:
    image: ${CADDY_IMAGE}
    restart: unless-stopped
    ports: ["80:80", "443:443"]
    volumes:
      - ./Caddyfile:/etc/caddy/Caddyfile:ro
      - caddy_data:/data
      - caddy_config:/config
volumes:
  caddy_data:
  caddy_config:
```

此示例描述运行拓扑，并非可直接上线的完整配置。部署脚本须先完成 init/restore/迁移门禁，确保数据目录 UID/GID、写权限及配置存在，再按顺序启动。应用提供 /healthz 和 /readyz；健康检查使用镜像中确实存在的命令。停机先阻止新流量、停止应用并刷新统计，再等待复制者最后同步后停止。使用定时器调用 ops snapshot 和 restore-check，禁止定时器与应用同时执行数据库迁移。

Caddy 示例：
```caddyfile
apps.example.com {
    encode zstd gzip
    reverse_proxy app:8080
}
```

## 8. 配置清单

| 变量 | 说明 |
| --- | --- |
| APP_ENV / APP_BASE_URL / APP_ADDR | 运行环境、公开 URL、监听 |
| SQLITE_PATH | /data/app.db |
| GITHUB_TOKEN | GitHub API 只读凭证 |
| CF_ACCOUNT_ID | Cloudflare 账户 ID |
| MEDIA_R2_BUCKET / MEDIA_R2_ACCESS_KEY_ID / MEDIA_R2_SECRET_ACCESS_KEY | 图片桶凭证 |
| MEDIA_BASE_URL | 图片 CDN 域名 |
| BACKUP_R2_BUCKET / BACKUP_R2_ACCESS_KEY_ID / BACKUP_R2_SECRET_ACCESS_KEY | 复制凭证 |
| BACKUP_REPLICA_PREFIX | 独立环境和 generation 路径 |
| SNAPSHOT_R2_* | 独立快照凭证（部署时定义完整字段） |
| SECURITY_EVENT_R2_* / SECURITY_EVENT_PREFIX | 独立事件凭证与固定环境前缀，不随 generation 变化 |
| APP_IMAGE / LITESTREAM_VERSION / CADDY_IMAGE | 固定镜像版本 |
| LITESTREAM_METRICS_URL | app.env 中固定内部 /metrics 地址，如 http://litestream:9090/metrics，不公开9090 |
| SOURCE_HEALTH_CHECKS_ENABLED | 可选抽样HEAD检测，默认false，审核来源后显式开启 |
| TRUSTED_PROXY_CIDRS | 可信代理范围 |

Cloudflare 缓存规则明确仅缓存静态资源及图片，动态页面、API 和下载路由绕过边缘缓存；应用缓存主动失效，不需要 Purge API Token。后台仅需密码，无需账号。在受保护的私有 `app.env` 配置 `ADMIN_PASSWORD`（16–1024 UTF-8 字节，无默认值）；Compose 通过现有 `env_file` 注入应用。不要向 `backup.env`、仓库或镜像写入管理密码。修改后重启应用，旧会话失效；恢复后仍以目标环境的配置密码为准。数据库仅缓存 Argon2id 哈希，不接受旧数据库密码作为替代凭据。数据库中只保存非敏感运行设置。后台备份状态可由内部指标读取，不暴露 R2 密钥。

## 9. 运维成本与风险

R2 费用取决于存储、A/B 类请求和增量压缩/列表操作；图片以 CDN 缓存降低回源。500 项目平均 2 MB 图片约 1 GB；数据库备份体积与写入量、L0 保留期和快照实际大小有关。不要用容量估算替代账单验证。部署首周监测真实请求数量、备份延迟、访问速度及大陆三网下载来源可用性。

参考官方文档（实施时复核）：
- https://litestream.io/reference/config/
- https://litestream.io/reference/restore/
- https://litestream.io/guides/cloudflare-r2/
- https://developers.cloudflare.com/r2/
- https://developers.cloudflare.com/r2/buckets/public-buckets/
- https://developers.cloudflare.com/r2/pricing/
- https://www.sqlite.org/wal.html
- https://www.sqlite.org/backup.html

- https://github.com/yanyiwu/gojieba
- https://gh-proxy.com/ （第三方候选下载来源，实际接入须核对条款及可用性）

P2 后台只读指标按锁定版本核验：[0.5.18 db.go](https://github.com/benbjohnson/litestream/blob/v0.5.18/db.go)、[replica.go](https://github.com/benbjohnson/litestream/blob/v0.5.18/replica.go)。`/debug/sync-status` 的本地 TXID 不代表远端确认，后台不调用有副作用的同步 IPC。独立快照上传和校验结果按实例/复制代际写入0600回执；失败保留最后成功，换代失效。现已提供systemd快照/远端校验/监控定时器及通用webhook，见[定时运维手册](scheduled-operations-runbook.md)；按用户本轮决定，远端校验默认复用快照写凭据，可选另一组只读凭据。生产实际启用、送达和跨时间窗观察、完整复制链灾备仍属于上线验收。

P2上线核验将应用及Litestream构建工具链更新到Go1.27.4，固定Litestream0.5.18模块源码重编，保留原配置/API和CGO构建参数；不再直接拷贝上游Go1.26.10预编译二进制。应用go.mod升级不会修补Litestream自己的传递依赖，完整镜像扫描和剩余风险见 [上线验收报告](reports/p2-launch-2026-11-28.md)。运行层更新Debian安全包，发布绑定本次验收镜像digest，不能以可移动tag或跨日期APT构建宣称逐字节复现。

真实历史恢复暴露了锁定SQLite版本中已打开reader在另一连接重建FTS后完整性校验误报的问题。恢复流程继续执行完整`integrity_check`及`foreign_key_check`，使用既有串行writer连接，校验失败仍拒绝安装；没有跳过FTS或用自动重建隐藏坏库。回归验证合法更新通过、真实FTS content/index不一致拒绝。RPO取真实写入确认与独立远端恢复结果，RTO必须包含恢复校验和服务启动；测试环境结果不代替生产切流或持续远端lag，具体边界见 [上线验收手册](p2-launch-runbook.md)。


第三方安全刷新后，生产候选为 `p2-security`：两个Go构建阶段统一Debian13/trixie、运行层Debian13.8；Litestream保持官方0.5.18源码/API，由 `tools/litestream` 独立tool module锁定已升级依赖，包含modernc1.63/SQLite3.54.1。CLI版本0.5.18不足以区分上游预编译与本次安全重编，应核对本次digest、三个二进制build-info和扫描。不能用带@version的go install绕过tool依赖覆盖。app/litestream/ops均移除ALL capabilities、开启no-new-privileges、UID10001及只读根，生产按当前Compose执行并保留数据卷权限。逐项OS不适用结论绑定这些条件，修改挂载/特权/执行工具后须重评。[安全处置记录](reports/security-refresh-2026-11-28.md)和台账保存实际证据与限制；性能及其他人工门槛仍开放。
