# P2 上线验收手册

本轮第三方告警处置及适用性依据见 [安全刷新记录](reports/security-refresh-2026-11-28.md)。当前上线结论及首次实际数值见 [2026-11-28 验收报告](reports/p2-launch-2026-11-28.md)。实验室验收不能替代生产 VPS、真实域名、大陆网络和运营审核。

已通过性能复测的固定2c958b3a镜像，最新安全扫描及回归见[性能镜像安全复扫](reports/security-rescan-2026-11-28.md)。该记录覆盖同一digest，不将旧8f9aab镜像的安全结论自动继承给新制品。

## 1. 安全与构建

Go 1.27.4、CGO/GCC/G++、Python 3 标准库及 Docker；前端使用已锁定的 Node/pnpm。命令在仓库根目录执行，PowerShell 中含逗号的 build tags 必须整体加引号。

```powershell
New-Item -ItemType Directory -Path .local -Force | Out-Null
go test -race -tags sqlite_fts5 ./...
go vet -tags sqlite_fts5 ./...
go -C tools/litestream mod verify
go -C tools/litestream test -mod=readonly -v .
go test -race -tags sqlite_fts5 ./internal/admin -run '^TestLaunch' -count=1 -v
go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 -json '-tags=sqlite_fts5,nomsgpack' ./... > .local/govulncheck.json
pnpm --dir web/admin audit --json
docker build -f deployments/Dockerfile -t opensource-hub:p2-security .
```

`govulncheck -json` 退出0不代表无漏洞，须解析全部 `finding` 记录，按 advisory 与 trace 层级区分模块、包及符号。发布前还须从最终镜像提取 server、ops、litestream 分别扫描，并扫描运行镜像的 OS 包。Trivy 使用官方 `aquasec/trivy:0.76.2@sha256:8f6bb947dbc528902e11f2f5be52f7b519f6a39d5d148f41166f2040499768fb`；仅扫描导出的候选镜像 tar，`--scanners vuln --severity HIGH,CRITICAL --exit-code 1 --format json`，不要向扫描器挂载工作区、凭据或 Docker socket。保存数据库时间、工具版本、镜像内容 digest、报告 SHA256 和未解决项。

Dockerfile 使用固定 Go 1.27.4-trixie和Debian13.8镜像，以独立tools/litestream模块锁定升级依赖，采用Litestream v0.5.18官方源码重编，保留已验证的配置/API，修复旧预编译工具链的标准库告警。运行层更新 Debian 安全包；APT 仓库随时间更新，因此不承诺不同日期构建逐字节一致。发布必须保存并使用本次通过验收的不可变镜像 digest，重建后重新扫描。Litestream 的传递依赖告警不会因为升级应用 go.mod 而消失。

工具源码须从`tools/litestream`模块显式扫描`github.com/benbjohnson/litestream/cmd/litestream`并核对SBOM roots；该包装模块的`./...`不能替代上游命令覆盖。Trivy的DB下载/解包临时空间使用独立扫描卷，例如设置`TMPDIR=/scan/tmp`，避免小容量tmpfs导致exit1却没有报告；只有原始JSON存在且ImageID匹配时才计作有效扫描。

## 2. 独立压力测试

生成器只接受全新目录，不接入生产服务，也不下载软件二进制。夹具包含5000软件/100000资产/4500公开索引；其余为草稿、隐藏或下架。仅元数据和合成摘要。测试专用管理员及外部开门状态只用于隔离夹具。

```powershell
go run -tags sqlite_fts5 ./cmd/acceptance-fixture --out .local/launch-fixture-new
python scripts/acceptance/run-load.py --context kiri --image opensource-hub:p2-security --fixture .local/launch-fixture-new --out .local/launch-load-new
```

使用实际 Docker context 替换 `kiri`。输出目录必须不存在。脚本创建 UUID 命名卷及内部网络，应用限制2 CPU/1 GiB、cap-drop ALL/禁止提权/只读根，k6限制512 MiB；不发布端口、不传入真实凭据。5 VU预热20秒，50 VU持续120秒，无 think time，每VU至多一个在途请求。七类请求均匀轮换，302不跟随，来源仅检查固定官方 URL。

最终 gate 要求 warmup/measured 均退出0、业务状态及 no-store 检查全通过、首页/详情p95<200ms、两类搜索p95<500ms、日志锁错误0、无OOM、正常退出、数据量/外键/完整性正确。任何断言失败返回非零。`report.json` 保存每阶段 cgroup current/peak、CPU统计及WAL，内存趋势须按测量窗口分析；短时无OOM不能证明长期无增长。脚本保留卷、日志和停止的容器用于诊断；仅停止本轮创建的资源，不清理既有实例。

这不是2 GiB VPS全栈测试：宿主还有数据库缓存、内核、Caddy、Litestream、备份定时器及负载发生器开销。最终必须在目标规格和完整部署链路重测。若镜像基础包更新而性能失败未修复，旧结果仍是失败证据，不能宣称新镜像达标。

### 完整服务拓扑与延长负载

性能修复后的schema5通过增量迁移增加公开查询覆盖索引，既有schema4必须停止应用/复制者并先执行`ops migrate --out /data/pre-performance`，保留其迁移前快照；不重建数据库。新生成器自动使用当前schema。恢复schema4快照仍先校验原件，再仅在隔离恢复副本迁移到5，下载保持关闭。

```powershell
go run -tags sqlite_fts5 ./cmd/acceptance-fixture --out .local/stack-fixture-new --r2-test-config s3-r2-test.local.json
docker --context kiri build -f deployments/Dockerfile -t opensource-hub:performance .
$candidate=(docker --context kiri image inspect opensource-hub:performance --format '{{.Id}}').Trim()
$k6='C:\tools\k6-v1.8.3\k6.exe'
python scripts/acceptance/run-load.py --context kiri --image $candidate --fixture .local/stack-fixture-new --out .local/stack-load-new --full-stack --r2-test-config s3-r2-test.local.json --native-k6 $k6 --duration 120
# 延长负载必须另建fixture/out，不能复用同一R2复制链。
go run -tags sqlite_fts5 ./cmd/acceptance-fixture --out .local/stack-fixture-long-new --r2-test-config s3-r2-test.local.json
python scripts/acceptance/run-load.py --context kiri --image $candidate --fixture .local/stack-fixture-long-new --out .local/stack-load-long-new --full-stack --r2-test-config s3-r2-test.local.json --native-k6 $k6 --duration 900
python -m unittest discover -s scripts/acceptance -p 'test_*.py' -v
```

显式配置仅接受`schema_version=1/environment=dedicated-test`，使用用户指定测试桶的UUID/performance前缀，创建immutable owner并读回；fixture单次claim避免多次启动共享复制链。真实密钥只经子进程环境传给复制者，报告不保存密钥；不读生产库、不删远端对象。默认模式仍不访问R2。

完整模式先执行最多60秒的应用/复制指标就绪等待，保留preflight结果，再进入预热及正式阶段；等待失败退出非零，初始化探针失败不混入正式延迟统计。完整模式包含app（1GiB）、固定Caddy（128MiB）和同候选镜像的Litestream（384MiB），合计服务上限1.5GiB。复用部署Caddyfile/Litestream配置与ops复制门禁，仅复制者有R2出口。

正式验收使用同版本的官方Windows k6，在Linux目标虚拟机外发压，避免生成器争用目标2个vCPU。`--native-k6`仅用于完整模式，严格校验v1.8.3版本，记录二进制SHA256；使用新空配置、清除继承的K6_*配置并禁用使用报告。只将Caddy和复制指标发布到随机`127.0.0.1`端口，拒绝其他映射，不开放80/443。原生进程没有512MiB容器限制，需独立记录CPU/工作集，不能套用Docker发生器预算。省略该参数时仍可运行内部Docker k6（512MiB），但须明确发生器与服务是否共享目标CPU，并检查发生器余量。依据[k6官方负载生成指南](https://grafana.com/docs/k6/latest/testing-guides/running-large-tests/)保留发生器CPU余量，正式结果见[性能记录](reports/performance-2026-11-28.md)。

Caddy使用内部HTTP入口，未验证真实域名、TLS、Cloudflare或大陆网络。报告记录实际宿主CPU/内存；容器预算不等于已经在物理2GiB VPS验证过内核/页缓存压力。

业务仍为50VU、七路由无think time，另以1次/秒探测readiness，完整模式同时抽样真实Litestream指标（必须可读且sync累计错误为0）。新增readiness p95<2秒、`dropped_iterations count==0`；任何漏发探针、HTTP/业务检查失败或既有首页/详情/搜索阈值失败均返回非零，不放宽原目标。`samples.jsonl`逐次落盘各服务cgroup memory.current/peak/events/cpu、聚合内存及WAL，持续采样并保留长跑窗口；不把单个峰值或短时无OOM当作长期无内存增长。停止/检查失败仍尝试kill与再次确认，无法确认或清理命令异常会使总gate失败。

## 3. 真实 R2 灾备演练

必须使用运营者指定的独立测试桶配置文件。不得把密钥粘贴到聊天、CLI参数、报告或仓库。沿用 P0 的 `schema_version=1`、`environment=dedicated-test`、非空 prefix、primary 与独立 reader 配置。每轮追加随机UUID前缀，不删除远端对象。Litestream原生探针仅作只读独立读回；真正复制与磁盘丢失恢复使用最终 Linux 镜像中的工具。

```powershell
$env:HUB_R2_TEST_CONFIG=(Resolve-Path s3-r2-test.local.json).Path
$env:HUB_LITESTREAM_BIN=(Resolve-Path .local/bin/litestream/litestream.exe).Path
$env:HUB_R2_LAUNCH_DRILL='1'
$env:HUB_ACCEPTANCE_IMAGE='opensource-hub:p2-security'
$env:HUB_ACCEPTANCE_DOCKER_CONTEXT='kiri'
$env:HUB_R2_LAUNCH_ARTIFACT_DIR=Join-Path (Get-Location) '.local/launch-drill-new'
go test -tags sqlite_fts5 ./internal/integration -run '^TestR2P2LaunchDisaster$' -v -count=1 -timeout=15m
```

依次执行：独立快照/媒体真实写读及哈希校验、坏签名拒绝初始化、事件上传失败保留本地下架、上传重试、旧快照重放软件与合集限制、坏事件读失败关闭、坏快照拒绝；然后 Linux 复制者断网/重连、同库复制锁、至少1秒间隔的8次已确认审计标记、SIGKILL后独立远端读回，最后在**另一个空Linux卷**恢复并建立新代际，撤销会话、重置任务租约、重建公开索引，启动恢复服务，检查readyz/公开页面200与下载503。

RPO按真实已确认标记时间及恢复数量计算；0仅表示本次样本无标记丢失，不能当作持续远端lag。RTO从空恢复卷的实际restore调用到校验、服务启动和HTTP检查结束；排除人工故障判断、DNS/TLS/流量切换。网络重连耗时包含读回探测耗时，不能当作纯复制延迟。不同数据集不可直接比较吞吐与恢复速度。

Kiri当前不能断开首网络，internal-first拓扑也无外部默认路由。默认测试遇到此错误仍失败；仅明确设置 `$env:HUB_R2_LAUNCH_PAUSE_FALLBACK='1'` 时，匹配该具体错误后运行进程暂停/恢复，报告 `network_partition_tested=false`，真实网络中断重连仍为目标Linux主机的阻断项。进程暂停不可写成网络验证通过。

所有会执行的Docker容器预先命名登记，即使CLI超时也先unpause再stop/inspect、必要时kill并确认退出；清理失败会使测试失败。成功或失败均保留本轮诊断目录及卷，不覆盖用户数据，不自动打开恢复后的下载，不删除远端对象。常规CI默认跳过真实R2路径。

## 4. 人工上线门槛

按[安全处置报告](reports/security-refresh-2026-11-28.md)使用已核验digest及受限配置，并关闭性能及真实断网阻断后，仍必须逐项留存人工证据：目标VPS完整拓扑与digest、域名/TLS/Cloudflare动态绕缓存与可信代理、媒体自定义域名和备份桶私有、独立读凭据最小权限、真实生产量恢复演练及断流切换、快照/校验定时器与告警送达、保留期时间窗、三网与微信实际流程、反馈地址可达、备案/版权/第三方代理条款及逐来源审批。当前会话没有生产部署授权，不能把实验室通过项直接勾选为全部发布通过。
