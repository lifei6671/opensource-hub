# P0 开发与恢复手册

## 运行前提

生产目标是 Linux 单机、本地磁盘、单应用写入者及单 Litestream 复制者。Windows 本地开发需 Go 1.27.4 和可用的 GCC/G++；容器构建包含工具链。数据库迁移仅由 ops 执行，服务不会自动建库或迁移。

```powershell
go test -tags sqlite_fts5 ./...
go test -race -tags sqlite_fts5 ./...
go vet -tags sqlite_fts5 ./...
go build -tags sqlite_fts5 -o .local/bin/server.exe ./cmd/server
go build -tags sqlite_fts5 -o .local/bin/ops.exe ./cmd/ops
docker build -f deployments/Dockerfile -t opensource-hub:p0 .
```

GoJieba 本地默认读取模块缓存中的固定版本词典；打包运行时设置 `JIEBA_DICT_DIR`。镜像包含五份 `*.utf8` 词典，运行用户为 `10001:10001`，根文件系统只读，只有数据卷和受限 `/tmp` 可写。P0 仅开放 `/healthz` 和 `/readyz`，业务接口留待后续阶段。

SQLite 数据卷必须是 Linux 本地文件系统。此次 Docker Desktop 实测中，将 Windows 主机目录 bind 到 Linux 容器首次创建 WAL 时触发 SIGBUS；同一镜像改用 Docker 本地命名卷后 init、启动、export 和 restore-check 通过。Windows 开发使用原生服务，或为 Linux 容器选择 Docker 命名卷；不要照搬下文生产 Linux 的目录 bind 示例到跨系统共享文件路径。

当前生产候选须使用现有Dockerfile的独立tool module安全重编及受限Compose，核对[最新安全处置记录](reports/security-refresh-2026-11-28.md)中的digest。CLI同为0.5.18的上游预编译包未包含本项目锁定的依赖升级。

## 首次部署

以下命令在 Linux 的 `deployments` 目录执行。复制 `env.example` 后分别创建权限为 0600 的 `app.env`、`backup.env`，以及供 Compose 插值使用的 `.env`。替换域名和 R2 配置；图片桶公开、备份桶私有。`backup.env` 包含 ops 所需的复制、快照及安全事件凭证；`app.env` 需要应用配置、安全事件凭证及相同的 `BACKUP_REPLICA_PREFIX`，不需要复制凭证。生产不得使用测试桶凭证。

```sh
mkdir -p data
chmod 700 data
sudo chown 10001:10001 data
docker compose build app
# 仅先检查结构，不在聊天、日志或 CI 输出展开后的含密钥配置。
docker compose config --quiet
# 从受保护的临时文件或安全标准输入提供 16–1024 字节独立密码。
docker compose run --rm -T ops init --username admin --password-stdin < /secure/initial-password
docker compose up -d app litestream caddy
```

init 先成功列举新复制前缀，确认完全为空，再声明 `_hub-owner.json`。凭证错误、网络错误、已有链、已有本地文件或锁冲突均失败退出。后续本地步骤失败可能留下远端所有权对象，不能删除对象后盲目重试；核对失败现场并使用新的唯一 generation。管理员创建完成后重放固定环境前缀中的安全事件；此步失败保留本地库和关闭门禁，修复配置后执行 `ops replay-events`。

`/healthz` 只表示进程在线；`/readyz` 检查数据库连接、DB/运维状态/配置的实例归属和安全事件重放状态，**不表示 R2 持续备份健康**。下载初始关闭。P1 下载实现必须每次检查外部运维门禁及实时数据库状态。

## 升级、快照与本地导出

```sh
# 一致性快照可在应用和复制者正常运行时执行。
docker compose run --rm ops export --out /data/exports
docker compose run --rm ops snapshot --out /data/exports
# 路径替换为上条命令输出的 manifest。
docker compose run --rm ops restore-check --manifest /data/exports/DATE-UUID.db.gz.json

# 迁移需要独占维护，不能与应用或复制者同时执行。
docker compose stop caddy app
docker compose stop litestream
docker compose run --rm ops migrate --out /data/pre-migration
docker compose up -d app litestream caddy
```

`export` 输出 SQLite Online Backup API 一致性快照、gzip 文件及最后发布的 JSON manifest；manifest 包含时间、应用版本、SQLite 版本、schema version、压缩/数据库大小与 SHA-256、关键表数量。`snapshot` 还上传独立 R2 快照前缀，回读并验证压缩文件；失败不覆盖之前成功对象。`restore-check` 在独立临时目录检查双哈希、SQLite 完整性、外键、schema version 和关键表数量，不连接调度器、不修改原库。

每天 UTC 02:00 由主机定时器调用 `snapshot`，每周选择一次成功快照执行 `restore-check` 并记录结果。重大迁移前另存一份导出到独立设备。快照前缀按运营策略单独保留至少 30 天，安全事件长期保留，Litestream 前缀不配置独立过期规则。P0 不执行远端删除或图片垃圾回收。

## 灾难恢复

1. 停止旧主机应用及 Litestream，确认不会重新启动。停止流量；本机互斥锁不能隔离另一台 VPS。
2. 保留原数据目录，包括 DB、WAL、SHM、隐藏复制状态及运维状态。将其整体移至明确的隔离位置，创建新的数据目录，不能直接删除或复用损坏现场。
3. 选择旧复制链或已下载并校验的独立快照，备份原配置；在 `backup.env` 和 `app.env` 中设置**新的唯一** `BACKUP_REPLICA_PREFIX`。安全事件前缀保持原环境值，不随 generation 改变。
4. 恢复到临时文件，验证并重放限制事件后安装至不存在的新 DB 路径。源文件失败时保留 `.recovery-*` 目录；下载门禁保持关闭。

快照恢复：将 `.db.gz` 和 `.json` 放在同一数据卷目录，然后执行：

```sh
docker compose run --rm ops restore \
  --manifest /data/recovery-source/DATE-UUID.db.gz.json \
  --stopped-old-writer
```

Litestream 恢复：在仓库外创建权限为 0600 的 `/secure/source-litestream.yml`，使用旧链的桶/路径/凭证及原数据库路径；确保 UID 10001 可读。原前缀必须固定为旧值，不能引用已经切换为新 generation 的环境变量。通过只读挂载提供源配置：

```sh
docker compose run --rm \
  -v /secure/source-litestream.yml:/etc/source-litestream.yml:ro ops restore \
  --litestream-config /etc/source-litestream.yml \
  --source-db /data/app.db \
  --stopped-old-writer
# 历史恢复可再指定 --timestamp 2026-11-27T08:00:00Z。
```

恢复完成会清会话、回收运行中任务租约、重建公开搜索索引，并为新链写入实例归属。远端事件与本地 outbox 均参与重放；未知目标保留于 `security_restrictions`。后续 P1 导入/同步必须在发布前调用 `security.MatchPendingTx`，来源事件同时校验 GitHub IDs、资产指纹、提供者 UUID 和配置指纹。

重放不会自动解除封禁。运营者复核当前上游撤回、提供者审核、未上传事件缺口及所有媒体引用后，显式开启下载并写审计：

```sh
docker compose run --rm ops enable-downloads --reviewed
docker compose up -d app litestream caddy
```

不要直接编辑状态文件绕过检查。R2 与 DB 不构成分布式事务，旧服务器永久丢失前尚未上传的事件可能无法恢复；人工复核仍然必要。恢复状态保存在 DB 外的 `OPS_STATE_PATH`，缺失、不匹配或重放失败均不能视为就绪。

## 真实 R2 测试

测试仅接受 `schema_version=1`、`environment=dedicated-test` 的本地 JSON（endpoint、region、bucket、prefix、primary/reader 的 access_key_id/secret_access_key）。每次在指定 prefix 下创建 `opensource-hub/<UUID>/`，不接触其他对象，不自动删除演练证据。凭证文件不应进入版本控制或构建上下文。

```powershell
$env:HUB_R2_TEST_CONFIG=(Resolve-Path s3-r2-test.local.json).Path
$env:HUB_LITESTREAM_BIN=(Resolve-Path .local/bin/litestream/litestream.exe).Path
$env:HUB_P0_ARTIFACT_DIR=Join-Path (Get-Location) ('.local/p0-live-'+(Get-Date -Format yyyyMMdd-HHmmss))
go test -tags sqlite_fts5 ./internal/integration -run TestR2P0Live -v -count=1
```

不设置变量时真实外部测试明确跳过。常规测试及容器构建不需要真实凭证。演练报告只包含非敏感前缀、耗时和验收结果；临时 Litestream 凭证配置在进程结束后删除。

## 备份观测与发布限制

仅容器内部暴露 Litestream `:9090/metrics`。0.5.18 已实测指标包括 `litestream_sync_count`、`litestream_sync_error_count`、`litestream_txid`、`litestream_wal_size`、`litestream_db_size`、`litestream_disk_full`、`litestream_replica_operation_total`、`litestream_compaction_verify_error_count`。本地 TXID 不等于远端复制水位，低写入情况下不能只用最后对象时间推断复制延迟；结合真实远端恢复探针与告警。0.5.18 未导出远端复制延迟，P2状态面板显示未知；不要把本地同步计数当作远端进度。复制持续失败、快照超过26h、磁盘超过80%需运维告警；90%维护策略、生产告警及远端恢复演练在P2上线验收中完成。

本地小型数据演练不代表目标 VPS 容量测试或全量 RPO/RTO 达标。7 天保留和 30 天快照窗口是配置/策略，仍需长期运行及历史恢复验证。禁止将 P0 完成视为公共网站可以上线。
