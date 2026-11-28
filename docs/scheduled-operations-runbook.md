# 快照、恢复校验与告警

本轮仅提供可部署文件及隔离验收，未启用生产服务。使用 Docker Compose v2 插件、systemd Linux 宿主和已经通过 init/restore 门禁的 schema4 数据目录；不得在定时器中执行迁移或开启下载。所有命令在 `deployments/` 执行，镜像使用本轮验收制品的固定 digest。

## 配置

`backup.env` 配置现有 BACKUP/SNAPSHOT R2 参数、实例复制前缀及 `LITESTREAM_METRICS_URL=http://litestream:9090/metrics`。仅内部访问9090。

按本轮用户决定，默认复用 SNAPSHOT 写凭据执行远端读回。可选 `SNAPSHOT_READ_R2_ACCESS_KEY_ID` 和 `SNAPSHOT_READ_R2_SECRET_ACCESS_KEY` 同时配置时改用另一组凭据；两项均空才回退写凭据，部分配置不混用密钥。读写使用相同桶、endpoint和prefix，读取精确对象，无需列举或删除权限。使用同一凭据不能证明独立权限隔离；桶保持私有。

配置 `ALERT_WEBHOOK_URL`（生产必须 HTTPS）及可选 `ALERT_WEBHOOK_BEARER_TOKEN`。这是固定 schema 的通用 JSON webhook，需要接收端接受该格式并路由到实际通知渠道；不能直接填写要求不同消息格式的机器人地址。密钥只放私有环境文件，权限0600，不进入systemd单元、命令行或Git。

## 首次运行

先人工执行并确认退出0，再安装定时器：

```sh
docker compose --profile tools run --rm -T ops snapshot --temporary --out /data/maintenance --timeout 10m
docker compose --profile tools run --rm -T ops restore-check --latest --out /data/maintenance --timeout 10m
docker compose --profile tools run --rm -T ops monitor --test-notification --timeout 1m
docker compose --profile tools run --rm -T ops monitor --timeout 1m
```

快照通过 SQLite Online Backup API 导出，经本地完整性和实例校验，上传gzip并读回验证哈希，最后上传manifest；完成才写成功回执。`--temporary`清理本任务新建的临时目录，手动不加时保留导出供另存。

`restore-check --latest`读取本代最后一次成功上传回执指定的manifest与gzip，核对可信压缩哈希、数据库哈希、schema、integrity、外键、表数量和数据库内实例身份。失败保留最后成功时间和target；不会用桶里任意最新对象，不会安装数据库、启动业务调度、重放事件或开启下载。它验证独立快照，不等于Litestream连续复制链的灾备演练。`--manifest ... --record-status`仍可手动本地校验，但成功时不声明远端对象证明，监控会提示缺少远端引用。

## 安装和调度

单元默认项目目录 `/opt/opensource-hub/deployments`、Docker `/usr/bin/docker`。其他路径先通过service drop-in覆盖WorkingDirectory和必要的ExecStart/ExecStopPost，复核Compose读取的是同一数据目录/环境文件。不要在测试宿主盲目复制以下生产启用命令。

```sh
sudo install -m 0644 systemd/opensource-hub-*.service systemd/opensource-hub-*.timer /etc/systemd/system/
sudo systemd-analyze verify /etc/systemd/system/opensource-hub-*.service /etc/systemd/system/opensource-hub-*.timer
sudo systemctl daemon-reload
sudo systemctl enable --now opensource-hub-snapshot.timer opensource-hub-restore-check.timer opensource-hub-monitor.timer
systemctl list-timers 'opensource-hub-*'
journalctl -u opensource-hub-snapshot.service -u opensource-hub-restore-check.service -u opensource-hub-monitor.service
```

每天UTC02:00快照、02:30远端校验（北京时间10:00/10:30），随机延迟最多60秒；每5分钟监控，随机延迟最多10秒。各timer仍有默认`AccuracySec=1min`合并窗口，不把随机延迟上限当作实际执行时间保证。`Persistent=true`仅补一次错过的日历事件，不补齐所有历史时间点；独立随机延迟可能让check先触发，`After`仅在两项job同时排队时保证排序，否则check验证它启动时读取的最后成功target。snapshot/check失败重试间隔5分钟，1小时最多3次；monitor投递失败由下一次5分钟timer重试。修复后可 `systemctl reset-failed UNIT` 并手动start该service。

同一service不会并行重入，CLI另有每任务进程锁。快照与校验可以交错，校验绑定开始时读取的最后成功target，后续快照不改变已选对象。单任务CLI最多10分钟、systemd11分钟；超时/停止后ExecStopPost停止固定名称容器，防止仅Docker客户端退出而容器遗留。不要手工占用这些容器名称；需要并行另一套部署时更换所有unit和容器名。

任务开始写`in_progress`，结束写明确成功/失败；12分钟仍未完成则告警，后台显示执行中。SIGKILL后可能留有scratch，先保留现场并检查任务锁/容器及日志，再清理确定属于中断任务的子目录。不得删除运行库、WAL或整个数据目录。定时任务不删除R2对象；独立快照30天保留需运维配置仅作用于SNAPSHOT_PREFIX的生命周期并实际跨窗验证，不能套用到Litestream增量链或安全事件前缀。

## 通知语义与覆盖

POST的 `Content-Type: application/json`，可选 `Authorization: Bearer ...`，接收端返回任意2xx才确认；10秒请求截止、不跟随重定向，不在错误中输出URL、token或响应正文。

```json
{"schema_version":1,"status":"firing","instance_uid":"example-instance","observed_at":"2026-11-28T02:10:00Z","alerts":[{"code":"snapshot_failed","message":"独立快照最近执行失败"}]}
```

首次采样总是通知（健康为`resolved`），告警码集合变化立即通知；持续异常每30分钟重复，清除后发`resolved`。`test`始终发送但不改变告警历史。发送失败不推进去重/计数基线，下次定时器重试。接收端应允许重复消息，不承诺exactly-once；当前代际的状态持久化到状态文件旁`.alerts.json`（0600），换代重新发送初始状态。

覆盖数据库/实例/schema不可用，快照与校验缺失/失败/超26小时/异常中断/无远端引用，备份桶owner读取异常，Litestream指标不可读、磁盘满、校验错误及相邻采样sync错误增长，WAL大于256MiB、数据库所在文件系统使用率达到80%，安全事件待上传超过5分钟及重放未完成。阈值可通过monitor CLI参数调整；sync计数重置不当作新增错误，累计校验错误需排障并由复制者重启后重新观察。

该监控不推断远端复制lag，不覆盖GitHub实时配额或媒体请求计数（仍在后台观察），也不自动切换维护/删除文件。主机、Docker、网络或接收端全部失效时无法保证本机发出通知；生产须另行接入外部存活/失联检测，并观察真实渠道送达。严重磁盘压力及故障处理按部署恢复手册人工执行。

## 复现隔离验收

普通回归：`go test -race -tags sqlite_fts5 ./...`；前端在 `web/admin` 执行 `pnpm build`、`pnpm lint`。

125张合成图片的真实HTTPS浏览器夹具：设置 `HUB_MEDIA_BROWSER_SERVER=1`，执行 `go test -tags sqlite_fts5 ./internal/admin -run '^TestMediaBrowserServer$' -count=1 -timeout 35m -v`，访问 `https://localhost:18449/admin/`。凭据仅合成测试admin / correct-test-password；完成向本机`/__test_stop`发POST正常停止。显式超时大于夹具自身30分钟窗口，避免Go默认10分钟先中止；此夹具默认跳过，无真实R2访问。

真实R2测试显式设置 `HUB_R2_SCHEDULED_TEST=1`、`HUB_R2_TEST_CONFIG`配置绝对路径、`HUB_ACCEPTANCE_IMAGE`验收镜像、`HUB_ACCEPTANCE_DOCKER_CONTEXT`和可选`HUB_SCHEDULED_REPORT`绝对路径，然后执行 `go test -race -tags sqlite_fts5 ./internal/integration -run '^TestR2ScheduledAutomation$' -count=1 -v`。共享测试凭据需额外 `HUB_R2_ALLOW_SHARED_TEST_READER=1`，结果明确 `shared_test_reader=true`；只有独立凭据时才探测写入应被拒绝。配置必须`environment=dedicated-test`，每轮生成UUID远端前缀与Linux命名卷，不删除远端对象。初始化复制归属、快照和告警使用真实R2，通知接收端及metrics为本机受控HTTP，Linux容器实际执行snapshot/latest校验。测试不会声称生产接收端或定时器已启用。
