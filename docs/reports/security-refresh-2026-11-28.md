# 第三方安全告警处置 2026-11-28

本记录延续 [首次上线验收](p2-launch-2026-11-28.md)，保留当时失败证据，针对 Litestream 传递依赖和 Debian 运行层告警实施升级、适用性核查及新镜像回归。本轮涉及的Go依赖告警已修复；系统剩余告警已针对当前受限运行方式完成逐项不适用判定，原始扫描仍保留52条HIGH。生产上线还受既有性能、真实断网、目标VPS及运营人工门槛约束。

## 1. 版本与构建选择

2026-11-28通过Go模块代理/SumDB及官方发布页核实：Litestream最新正式版仍为v0.5.18，不能虚构一个上游修复版本。采用独立 `tools/litestream` Go tool module，保留官方源码和校验和，由Go MVS选择升级依赖；没有fork、replace/exclude或修改官方测试。

| 依赖 | 原Litestream版本 | 本轮锁定的最新正式版 | 目的 |
| --- | --- | --- | --- |
| golang.org/x/crypto | 0.57.0 | 0.59.0 | GO-2026-5932 |
| golang.org/x/net | 0.60.0 | 0.63.0 | HTML解析/渲染两项公告；应用模块也由0.62升级0.63 |
| github.com/klauspost/compress | 1.18.7 | 1.20.5 | 压缩帧panic |
| github.com/mark3labs/mcp-go | 0.32.0 | 1.6.0 | 重定向/SSE来源校验和凭据泄漏公告 |
| go.opentelemetry.io/otel及metric/trace/sdk/sdk/metric | 1.45.0 | 1.47.0 | baggage分配和属性限制公告；相关log模块同步1.47 |
| github.com/go-jose/go-jose/v4 | 4.1.4 | 4.1.9 | Trivy加密库HIGH告警 |
| modernc.org/sqlite | 1.49.1（SQLite3.53.0） | 1.63.0（SQLite3.54.1） | 额外发现的内置SQLite三项CVE，实际升级修复 |
| github.com/pierrec/lz4/v4 | 4.1.23 | 4.1.34 | 旧版本已由上游撤回，部分Read后的WriteTo可能丢数据 |

Go保持已修补1.27.4。Go builder与运行层统一Debian13/trixie：官方 `golang:1.27.4-trixie@sha256:430985542100b871e108ccc00e8dcc5eef08ca14ee5825e98ebf563d8ffec4ee`，runtime `debian:13.8-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0`，并更新发行版安全仓库包。这里“最新”指本轮受影响Go库的正式版及Debian stable安全仓库版本，不把其他未涉及依赖的版本误报为已全面升级。

CLI继续返回0.5.18，兼容现有ops精确版本门禁及配置/API；本次安全重编由tool锁文件、`go version -m`、二进制SHA256及新镜像digest区分。Docker从/tool执行无@version的`go build -mod=readonly`；`go install ...@v0.5.18`会绕过覆盖，禁止用于此制品。应用与工具依赖图分离。

官方依据：[Go工具依赖](https://go.dev/doc/modules/managing-dependencies#tools)、[独立go install规则](https://go.dev/ref/mod#go-install)、[Litestream发布](https://github.com/benbjohnson/litestream/releases/tag/v0.5.18)、[MCP1.6](https://github.com/mark3labs/mcp-go/releases/tag/v1.6.0)、[OTel1.47](https://github.com/open-telemetry/opentelemetry-go/releases/tag/v1.47.0)、[go-jose发布](https://github.com/go-jose/go-jose/releases)、[LZ4撤回原因](https://github.com/pierrec/lz4/pull/251)、[Debian官方镜像](https://hub.docker.com/_/debian)、[Go官方镜像](https://hub.docker.com/_/golang)。

## 2. Go告警逐项处置

| ID | 原风险 | 处理 |
| --- | --- | --- |
| [GO-2026-5932](https://pkg.go.dev/vuln/GO-2026-5932) | x/crypto/openpgp旧不维护实现 | 升级x/crypto0.59；复扫确认，不以模块名推测当前软件使用了OpenPGP |
| [GO-2026-6860](https://pkg.go.dev/vuln/GO-2026-6860) / CVE-2026-78661 | x/net HTML文本合并二次复杂度 | 升级x/net0.63；这是Trivy两个HIGH中的同一项，不重复计算 |
| [GO-2026-6866](https://pkg.go.dev/vuln/GO-2026-6866) | HTML raw-text祖先命名空间校验 | 升级x/net0.63 |
| [GO-2026-6865](https://pkg.go.dev/vuln/GO-2026-6865) | 两块压缩帧导致panic | 升级compress1.20.5，回归实际复制/恢复 |
| [GO-2026-6911](https://pkg.go.dev/vuln/GO-2026-6911) | MCP客户端SSRF及重定向/SSE凭据泄漏 | 升级mcp-go1.6；未依赖“MCP未启用”来免升级 |
| [GO-2026-6974](https://pkg.go.dev/vuln/GO-2026-6974) | OTel属性长度限制绕过 | 相关模块统一1.47 |
| [GO-2026-6975](https://pkg.go.dev/vuln/GO-2026-6975) | W3C baggage解析放大内存 | 相关模块统一1.47 |
| CVE-2026-116587 | go-jose旧版本HIGH | 升级4.1.9，按原Trivy记录与最终扫描比对 |

上轮govulncheck的63条是分层trace记录，合并7个不同Go advisory；Trivy的x/net与GO-2026-6860重叠。全部原始告警按ID保留在旧证据中，不能将空的source finding代替最终Linux二进制扫描。

## 3. OS告警逐项核实

升级包以最终dpkg清单和扫描为证。没有从其他发行版混装库，尚未获Debian修复的组件按实际代码、权限和输入路径核实。`not_affected`仅适用于所记录的镜像digest及当前Compose运行条件；后续增加本地工具、特权、fstab、宿主套接字或新执行路径须重评。

| CVE / Debian官方依据 | 触发条件 | 处置及所需实证 |
| --- | --- | --- |
| [CVE-2026-53613](https://security-tracker.debian.org/tracker/CVE-2026-53613) | 特权mount处理fstab授权且目标祖先可被替换 | Debian13 util-linux>=2.41.5-0+deb13u1已修复，核对实际版本 |
| [CVE-2026-53615](https://security-tracker.debian.org/tracker/CVE-2026-53615) | libblkid探测恶意DOS分区数据 | 同上已修复，核对实际版本 |
| [CVE-2026-41992](https://security-tracker.debian.org/tracker/CVE-2026-41992) | GNU gzip同次先解恶意LZW再解LZH | gzip>=1.13-1+deb13u1已修复；业务使用Go compress/gzip |
| [CVE-2023-45853](https://security-tracker.debian.org/tracker/CVE-2023-45853) | MiniZip写超长ZIP条目 | Debian13 zlib>=1:1.3.dfsg+really1.3.1-1+deb13u1已修复；旧bookworm未构建contrib/minizip的依据仅用于历史该项 |
| [CVE-2026-85091](https://security-tracker.debian.org/tracker/CVE-2026-85091) | zlib gz*写失败后继续写的失效指针 | 同上已修复，核对版本/ELF链接 |
| [CVE-2026-78410](https://security-tracker.debian.org/tracker/CVE-2026-78410) | SUID mount、fstab授权bind mount，攻击者替换源，X-mount.owner/group/mode触发特权修改 | 发行版仍标vulnerable；核对空fstab、无该挂载/执行路径、进程CapEff/CapBnd=0和NNP=1，UID10001及只读根。仅非root不足以判定不适用 |
| [CVE-2026-54369](https://security-tracker.debian.org/tracker/CVE-2026-54369) | 特权调用者通过旧acl_*_file处理可换路径/符号链接 | 发行版仍标vulnerable；三个ELF无libacl链接且业务/运维不调用ACL工具/API，需最终ldd与源码执行路径佐证；上游2.4新增安全API，旧API行为没有自动变安全 |
| [CVE-2026-16742](https://security-tracker.debian.org/tracker/CVE-2026-16742) | homed管理用户经systemd-homed身份记录路径提权 | 发行版仍标vulnerable；核对homed/homework组件、服务、用户及宿主套接字均不存在，单有libsystemd不能证明触发 |
| [CVE-2025-69720](https://security-tracker.debian.org/tracker/CVE-2025-69720) | infocmp -i分析恶意terminfo字符串 | 发行版仍标vulnerable；核对infocmp存在性及无调用、无HTTP输入到terminfo路径；不能将库包名字等同易受攻击的CLI |
| [CVE-2026-9538](https://security-tracker.debian.org/tracker/CVE-2026-9538) | Perl Archive::Tar读取恶意tar大字段 | 发行版仍标vulnerable；核对Archive::Tar实际未安装和无Perl执行路径；perl-base不代表Archive::Tar存在 |

对不适用项保留scanner原始告警及逐ID依据，不增加CVE通配忽略、不用ignore-unfixed删除记录。最终新镜像保留52条HIGH/13个CVE，CRITICAL为0，三个Go二进制均0。上述10个历史OS CVE中的5项通过发行版包升级修复，其余5项依据已取得的组件/调用/权限证据记录为当前部署不适用。以下列出新Debian13扫描额外识别的8项；18个不同OS CVE全部逐项覆盖，原始52条记录未抑制。

| 新识别CVE / 官方依据 | 实际处置依据 |
| --- | --- |
| [CVE-2026-76642](https://security-tracker.debian.org/tracker/CVE-2026-76642) | 特权mount helper失败后仍执行X-mount后置操作。mount虽保留SUID，但fstab仅有UNCONFIGURED注释、无调用/授权条目；实际复制者与恢复服务NNP1、CapEff/CapBnd0、UID10001且根只读，当前特权路径不成立 |
| [CVE-2026-78408](https://security-tracker.debian.org/tracker/CVE-2026-78408) | root nsenter --join-cgroup预开cgroup FD跨降权继承；应用只exec固定Litestream命令，没有nsenter/宿主PID或cgroup操作流程。降权后的cap0本身不能排除此漏洞；人工root nsenter流程不在本服务支持配置内。见[上游公告](https://github.com/util-linux/util-linux/security/advisories/GHSA-55fx-f4gg-cfhj) |
| [CVE-2026-78409](https://security-tracker.debian.org/tracker/CVE-2026-78409) | X-mount.subdir路径逃逸；以空fstab、无特权mount调用和实际权限约束判定部署不适用。Debian表与上游引入版本注记有差异，不用该差异直接豁免 |
| [CVE-2026-119373](https://security-tracker.debian.org/tracker/CVE-2026-119373) | FTS5 detail=none/负rowid/prefix越界：系统libsqlite3-0未被三个服务链接或调用；应用mattn1.14.53内嵌3.54.1，工具modernc已从3.53升级至3.54.1 |
| [CVE-2026-119374](https://security-tracker.debian.org/tracker/CVE-2026-119374) | FTS5损坏索引secure-delete越界：同上，内置实现已修；保留系统库的原始告警 |
| [CVE-2026-119379](https://security-tracker.debian.org/tracker/CVE-2026-119379) | session恶意changeset越界：同上，内置实现已修，不能因ldd静态而忽略内嵌SQLite。三项官方修复下限均[3.54.0](https://www.sqlite.org/cves.html) |
| [CVE-2026-107494](https://security-tracker.debian.org/tracker/CVE-2026-107494) | OpenSSL QUIC的连接ID重传导致队列无限增长；三个服务无libssl链接、无OpenSSL CLI/QUIC调用，TLS使用Go实现。见[OpenSSL公告](https://openssl-library.org/news/secadv/20261124.txt) |
| [CVE-2026-124709](https://security-tracker.debian.org/tracker/CVE-2026-124709) | OpenSSL QUIC拒绝流与RESET_STREAM交错泄漏状态；同上，无对应服务路径。见[OpenSSL公告](https://openssl-library.org/news/secadv/20261117.txt) |

实际组件证据：server/ops的ldd只有libstdc++/libm/libgcc_s/libc/动态加载器，Litestream静态链接；无libacl/libssl/系统libsqlite3。homed/homework四个候选路径均不存在；Perl加载Archive::Tar明确返回module not found；infocmp存在但业务无调用/terminfo输入路径。包名与源包匹配会产生多条记录，不能将52条当作52个独立漏洞。完整清单见 [处置台账](security-refresh-dispositions.json) 和 [证据摘要](security-refresh-evidence.json)。

## 4. 回归与失败记录

- 本机构建完整升级CLI、工具source及native binary govulncheck finding0，应用full race/vet通过。最终Linux扫描与真实R2回归另行记录。
- 第一次Docker中上游权限测试以root运行，chmod000仍能打开，导致PermissionDenied断言失败；file/s3/cmd单元测试通过。保留失败日志，改为构建普通用户运行完整目标测试，不跳过权限断言。
- 第二次构建中GCC12编译GoJieba C++产生内部Segmentation fault，应用未完成构建。保留原始错误；改用官方Go1.27.4-trixie固定镜像，使编译与运行层统一Debian13，保持原GoJieba源码和优化选项。未将其宣称为已确定的上游bug修复。
- 新Compose针对app/litestream/ops使用cap_drop ALL和no-new-privileges；真实演练会检查进程UID、CapEff/CapBnd、NNP与只读根，再运行复制、强杀、恢复及闭门HTTP验证。测试准备helper仅操作全新测试卷，生产运行进程使用上述限制。
- 真实R2仍使用授权的专用测试配置、随机UUID前缀及独立reader。当前Kiri不支持首网络断开，显式进程pause fallback继续标network_partition_tested=false；本轮不将其写成真实网络验收通过。

## 5. 最终镜像及验收证据

镜像 `sha256:8f9aab2c4477a58acfa2d3613602395005dd5c1a620ffd323b8c88a927498fad`，manifest `sha256:41022c4bfea3a3aef7793ec00c46d38897edb1bc98497e40f6f83e61c750ee67`，标签 `opensource-hub:p2-security`。Compose及env.example默认tag同步；生产发布须使用验收digest，不自动改动已有生产环境文件。

| 检查 | 实际结果 |
| --- | --- |
| 应用验证 | Windows full race/vet通过，应用source govulncheck0；新Linux镜像全量Go测试、server/ops CGO构建通过 |
| 工具构建和上游回归 | 非root执行root/file/s3/cmd短模式测试33.901/0.029/4.156/11.557秒通过，完整模块verify通过，官方源未改 |
| 内嵌SQLite门槛 | 实际query=3.54.1，FTS5/SESSION=1；同一测试在独立旧modernc1.49.1临时模块以3.53.0退出1，证明最低3.54.0门槛有效 |
| 最终source/二进制 | 应用source、tool source、Linux server/ops/litestream的govulncheck均0 finding；SBOM确认所有目标升级版本及modernc1.63/mattn1.14.53 |
| Trivy0.76.2 | 对最终image tar的vuln扫描，范围HIGH/CRITICAL，原始退出1；OS52 HIGH/13 CVE、0 CRITICAL，三个Go二进制均0。保留原始结果，不用忽略文件制造退出0 |
| 旧备份链兼容 | 新modernc1.63探针用独立只读凭据读取旧依赖生成的run-04 R2链，9.736秒；2软件/1封禁/8标记、integrity=ok/FK空，无远端写入。Windows仅为测试探针，不扩展生产平台支持 |
| 新镜像真实R2 | 最新run-02共89.85秒PASS，487424bytes快照小样本；快照/媒体独立读回、坏签名/坏哈希拒绝、事件失败保留封禁、历史下架重放、双复制者拒绝、进程暂停/恢复、SIGKILL和空新Linux卷恢复均通过 |
| RPO与恢复就绪 | 8个已确认标记丢1，观测RPO1.0785463秒；Linuxrestore/export/独立校验13.041秒，包含服务启动/readyz与公开200/下载503共14.560秒。13条审计含回放新增限制，独立标记8条正确。下载仍关闭，会话0/运行租约0，封禁软件/合集各1，完整性及FK通过 |
| 实际运行权限 | 新复制者和恢复服务的/proc/1/status均UID四项10001、CapEff/CapBnd全0、NNP1；实际根文件系统只读。审计sleep容器结果作为组件调查补充，不冒充实际应用运行证据 |
| 实际指标适配 | 新复制者真实/metrics经HTTP获取，保存原始输出并交给项目ReadReplicationMetrics；available、8个允许标量、lag=null，sync_error_count0。未用txid冒充远端延迟 |
| 范围/资源 | 所有本轮容器已停止，保留测试卷及UUID远端对象；未下载软件二进制、未操作生产数据；凭据通过进程环境内部读取及脱敏日志，不进入提交 |

中间候选0c72曾通过85.56秒R2回归，但当时内置modernc仍3.53.0；发现C层漏洞后继续升级到1.63并以最终8f9aab镜像重新构建、扫描及演练，未把中间候选当最终通过。Go漏洞数据库不一定覆盖内嵌C组件，因此额外加入了SQLite最低版本门槛。

原始文件与SHA256、三个Linux二进制完整build-info、所有52条OS记录、实际组件/权限调查、最终R2报告见配套JSON。旧首次扫描证据保持不变，新记录明确覆盖后续处置。

## 6. 结论与范围

本轮Go告警已由升级修复；首次OS10项中5项由发行版包修复，最终13个OS告警按当前支持配置逐项判定不适用，包含系统SQLite与已修复内置SQLite的明确区分。该结论只适用于上述digest、受限Compose及固定调用路径，保留的系统包自身仍可能受影响；没有宣称原始镜像漏洞扫描清零。

改变权限、root nsenter/挂载、宿主套接字、额外命令/API或系统库调用后，必须重新评估台账。新建不适用判定不会豁免以后新发现的漏洞。

既有压力性能未达标、真实网络中断重连未验证（显式pause fallback仍network_partition_tested=false）、生产量/切流RPO/RTO、目标VPS/域名/R2生产权限/定时器告警、三网微信及备案/版权/来源条款人工门槛继续阻断上线。本轮未执行性能复测，未提交、推送或部署。
