# 性能镜像安全复扫 2026-11-28

本轮先将已验收性能优化提交为 `c9e40b3e37e3f8ae8e36308241883a705a26845c`（35项），保留原有暂存凭据和无关修改。扫描固定性能制品 `sha256:2c958b3a0843762aeb66b6682f237da082ee4d96bea1db99d92c31dc59fd8b07`：应用/工具源码与三个Linux二进制govulncheck均0 finding；Trivy原始结果仍为52条HIGH、13个不同OS CVE、0 CRITICAL。逐项复核当前部署适用性后无剩余适用HIGH/CRITICAL；**系统包自身仍受影响，原始扫描exit1保留**。

## 1. 制品和扫描边界

沿用[120/900秒压测制品](performance-2026-11-28.md)，本轮没有运行时代码、依赖、锁文件或镜像重建变更，因此无需用另一镜像替代已验收制品。镜像在提交前构建，Docker上下文排除`.git`，Go build-info无VCS字段；通过固定image ID、导出tar哈希、三个二进制哈希、原性能冻结清单与c9提交建立关联。tag不作为验收身份，未推送、未部署生产。

Trivy固定0.76.2官方镜像，使用新独立卷下载漏洞库：UpdatedAt `2026-11-28T07:04:51.381284779Z`，DownloadedAt `2026-11-28T08:06:54.387006624Z`，范围按既有发布门槛为HIGH/CRITICAL、os和language漏洞；未启用忽略文件、ignore-unfixed、VEX或过滤原始告警。扫描器仅挂载导出tar/缓存/临时目录卷，无工作区、凭据或Docker socket。数据库行为依据[Trivy官方说明](https://trivy.dev/docs/latest/configuration/db/)。

| 检查 | 实际结果 |
| --- | --- |
| Trivy | raw exit1；52 HIGH、0 CRITICAL、13 distinct CVE；与上次集合一致，没有新增ID；三个Go二进制各0 |
| Go源码 | app与显式Litestream命令包govulncheck v1.10.0均0 finding；工具扫描root确认为`github.com/benbjohnson/litestream/cmd/litestream` |
| 最终Linux二进制 | 从同image ID提取server、ops、litestream，分别binary模式0 finding；完整build-info及SHA256见JSON |
| 前端依赖 | pnpm audit info/low/moderate/high/critical均0，锁文件不变 |
| 依赖真实性 | 两个Go模块`go mod verify`均通过；app mattn1.14.53、tool modernc1.63.0；实际嵌入SQLite最低版本测试3.54.1通过 |

govulncheck JSON已解析所有finding事件及SBOM，未用exit0或存在OSV说明推断漏洞数量；源码扫描在Windows，实际Linux目标另有三个二进制扫描。Go扫描不覆盖所有内嵌C组件，SQLite另按[官方CVE修复表](https://sqlite.org/cves.html)和实际依赖/运行版本核实。

## 2. 逐项处置

下列13项按当前digest及受限Compose判为`not_affected_under_supported_configuration`，不是包级已修复。该判断限UID/GID10001、只读根、cap_drop ALL、NNP、固定server/ops/Litestream命令及当前data/config挂载；增加root nsenter、授权fstab、宿主socket/device、系统库/ACL/terminfo/Perl调用必须重评。所有52条记录及安装版本、官方来源见[逐项台账](security-rescan-dispositions.json)。

| CVE及官方依据 | 包记录数 | 当前部署依据 |
| --- | --- | --- |
| [CVE-2025-69720](https://security-tracker.debian.org/tracker/CVE-2025-69720) | 3 | infocmp分析恶意terminfo字符串；工具存在，但服务不调用，也无对应输入路径。 |
| [CVE-2026-107494](https://openssl-library.org/news/secadv/20261124.txt) | 3 | OpenSSL QUIC重复连接ID帧导致队列增长；无libssl链接及OpenSSL QUIC调用路径。3.5.9仍受影响，官方计划2026-12-01发布修复，不能记为已修。 |
| [CVE-2026-119373](https://security-tracker.debian.org/tracker/CVE-2026-119373) | 1 | 系统SQLite FTS5/detail=none、负rowid及prefix MATCH组合越界；未加载系统库，应用与工具内嵌SQLite均为已修复3.54.1。 |
| [CVE-2026-119374](https://security-tracker.debian.org/tracker/CVE-2026-119374) | 1 | 系统SQLite损坏FTS索引在secure-delete路径越界；未加载系统库，内嵌3.54.1超过官方修复下限3.54.0。 |
| [CVE-2026-119379](https://security-tracker.debian.org/tracker/CVE-2026-119379) | 1 | 系统SQLite session处理恶意changeset越界；实际内嵌3.54.1已修复，系统包告警保留。 |
| [CVE-2026-124709](https://openssl-library.org/news/secadv/20261117.txt) | 3 | OpenSSL QUIC拒绝流与RESET_STREAM交错导致长期保留状态；当前服务使用Go网络/TLS实现，无OpenSSL QUIC路径。 |
| [CVE-2026-16742](https://github.com/systemd/systemd/security/advisories/GHSA-jm29-p7hh-vjhv) | 2 | homed管理用户通过未校验身份记录提权；镜像无homed/homework组件及相关管理用户，没有挂载宿主相关套接字。 |
| [CVE-2026-54369](https://security-tracker.debian.org/tracker/CVE-2026-54369) | 1 | 特权调用者通过旧pathname ACL API操作可替换路径；无libacl链接或ACL API/工具调用，升级2.4本身也不改变旧API语义。 |
| [CVE-2026-76642](https://github.com/util-linux/util-linux/security/advisories/GHSA-m25x-3hj9-m26f) | 9 | 特权mount helper失败后仍执行X-mount后置操作；当前fstab无授权条目，无mount调用，服务NNP1且cap0。 |
| [CVE-2026-78408](https://github.com/util-linux/util-linux/security/advisories/GHSA-55fx-f4gg-cfhj) | 9 | 特权nsenter --join-cgroup预开FD跨降权继承；服务及定时器无此流程、无相关宿主挂载。cap0/NNP单独不能排除继承FD风险，新增root运维流程须重评。 |
| [CVE-2026-78409](https://github.com/util-linux/util-linux/security/advisories/GHSA-8f2p-47x3-43mv) | 9 | X-mount.subdir路径逃逸需要授权特权挂载流程；当前无该流程，不仅依赖版本范围差异作豁免。 |
| [CVE-2026-78410](https://github.com/util-linux/util-linux/security/advisories/GHSA-rh77-686x-2f2m) | 9 | fstab授权bind源可被替换，owner/group/mode作用到错误inode；当前fstab仅注释且无特权挂载或调用路径。 |
| [CVE-2026-9538](https://security-tracker.debian.org/tracker/CVE-2026-9538) | 1 | Perl Archive::Tar读恶意尺寸字段耗尽内存；镜像缺少该模块，服务不调用Perl。 |

新镜像组件调查实证：server/ops仅链接libstdc++、libm、libgcc_s、libc和loader，Litestream静态；未链接系统libssl/libacl/libsqlite3。fstab仅注释，homed/homework及Archive::Tar缺失，infocmp存在但无执行路径。组件调查容器的PID1是sleep，仅用于组件调查；实际应用与复制者的权限以本轮真实R2演练的/proc/1与只读根结果为准，二者均UID四项10001、CapEff/CapBnd0、NNP1、RO=true。源码及systemd入口固定调用清单再次核对。

没有新增适用告警，扫描器对这52条记录均未提供FixedVersion。本轮据官方触发条件完成当前部署评估，保留已通过性能验收的依赖和制品；不宣称OS包或所有严重度扫描清零，将来官方补丁或执行范围变化仍需复扫复核。

## 3. 相关回归

- 管理接口109个匿名/缺CSRF场景，公开XSS/SQL注入/跳转/路径遍历/私有字段及跨源错误泄漏用例，race/count1通过。
- auth、download（含实际DNS/IPv6地址验证）、security、media、database、ops、catalog、web共8包race/count1通过，包含独立readiness与schema4→5/四索引恢复；vet通过。
- 最终镜像真实R2灾备回归96.54秒PASS：快照/媒体读回、坏签名/坏哈希拒绝、上传失败保留本地封禁、历史封禁重放、双复制者拒绝、崩溃后空新Linux卷恢复、会话撤销及租约重置；readyz/公共页200而下载503。小样本快照503808bytes；8个确认标记丢0个，观测RPO0秒；恢复/导出/独立校验14.581秒，含服务启动HTTP验证16.670秒，不含人工判断、DNS/TLS或切流。
- Kiri断开首网络限制仍存在，显式pause fallback成功，`network_partition_tested=false`；不能记为真实断网重连通过。延用用户允许的相同测试读写凭据，不声称独立只读最小权限已验收。只操作新的UUID测试前缀，不删除远端对象。
- 同一镜像无需重复压测；既有120/900结果与详情余量、2CPU/31.22GiB宿主及物理2GiB未验收边界保持。

## 4. 失败记录和追溯

首次Trivy扫描因人为配置的/tmp256MiB不足，在DB下载/解包时中止，缺失report；该exit1不作漏洞扫描结果。改用独立扫描卷TMPDIR后完整扫描成功并生成报告，漏洞raw exit1另行保留。首次回归命令误含不存在的internal/outbound包导致setup失败，已更正为当前download包等8包并以count1实际重跑通过。工具模块初次`./...`源码扫描只覆盖包装根/stdlib，未算生产工具覆盖，补扫显式上游Litestream命令包并校验SBOM roots/模块数。失败/范围不足产物均保留。

[结构化证据](security-rescan-evidence.json)保留扫描数据库时间、tar/二进制/锁文件/原始日志SHA256、Go扫描SBOM及finding数、52条OS记录关键字段、组件调查与实际服务权限、R2演练完整结果；大型原始产物在本机`.local/security-rescan-*`。

本次可关闭固定2c958b3a镜像的安全复扫待办；生产Launch仍BLOCKED：物理2vCPU/2GiB VPS、真实域名/TLS/Cloudflare与网络中断、生产量切流RPO/RTO、生产定时器/真实通知/保留时间窗、三网/微信及备案/来源审核等仍未完成。若重建或更换digest，重新扫描并验证，不继承本次判定。新验收记录尚未提交，本轮未推送、未部署生产。
