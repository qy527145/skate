# 内核适配与能力矩阵（M6）

skate 当前内嵌两个代理内核，均以纯 Go 静态链接进应用进程：

- **sing-box 1.14.9**（默认内核，通过 `option.Options` + `box.New` 内嵌）；
- **mihomo 1.19.x**（备选内核，沿用 M2 起的适配与规则测试）。

在 **设置 → 基础 → 代理内核** 切换（默认 sing-box，mihomo 备选）。运行中切换会保持混合端口与探针端口，重编译当前策略并重启内核；新内核启动失败时恢复原内核与原策略。代理停止时切换，下次启动生效。TUN 辅助进程已授权时，切换内核会在同一提权 helper 进程内完成，不再重复弹窗授权。

## 实现结构

- `internal/core/clashapi`：两个内核共用的 Clash API 客户端（`/version`、`/proxies`、延迟测试、切换节点、流量、日志、连接管理）。
- `internal/core/mihomo`：内嵌 mihomo 运行时，控制器类型复用 `clashapi`。
- `internal/core/singbox`：
  - `runtime.go`：解析配置（`singjson.UnmarshalExtendedContext[option.Options]`）、`box.New` 启停、失败回退到上一份可用配置、等待控制器就绪；明文 `http://` 延迟地址通过探针入站测速（sing-box Clash API 会忽略非 HTTPS 测试地址）。
  - `ruleset.go`：把内置 `GeoSite.dat` 与 `geoip.metadb` 转换为 sing-box 二进制规则集（`.srs`），缓存在数据目录的 `singbox/rulesets/`；`geoip:lan` 使用固定内网/回环/组播 CIDR 列表。
- `internal/compiler/singbox.go`：策略 → sing-box JSON 配置（日志、混合入站、探针入站、节点出站、代理组、隐藏探针 selector、路由规则、final、DNS、Clash API 控制面）。
- 探针：配置中固定注入隐藏 selector `__skate_probe__`、独立混合入站 `skate-probe`，并放在路由规则第一条（`inbound: [skate-probe] → __skate_probe__`）。代理停止时测活/测速会启动临时的仅探针配置，结束后释放。

## 构建标记

sing-box 的可选能力通过 Go 构建标记开启，标记列表维护在 `scripts/singbox-tags.mjs`：

- 默认启用：`with_gvisor`、`with_quic`、`with_dhcp`、`with_wireguard`、`with_utls`、`with_acme`、`with_clash_api`、`with_tailscale`、`with_ccm`、`with_ocm`、`with_cloudflared`、`with_usbip`、`with_openvpn`、`with_openconnect`、`with_grpc`、`with_v2ray_api`；另有 `no_tailscale` 只作用于 mihomo，用来避免 mihomo 与 sing-box 各自的 Tailscale 实现重复注册 `process_start_unix_time` expvar 导致启动 panic。
- `with_naive_outbound` 需要 CGO（macOS 链接 cronet 静态库），因此 macOS 上 `bun run build` / `bun run dev` 默认设置 `CGO_ENABLED=1` 一并启用，需要本机安装 Xcode Command Line Tools。显式设置 `CGO_ENABLED=0` 时自动省略该标记，使用纯 Go 构建；此时 `with_ccm` 与 `with_usbip` 在 macOS 上也会退化为带错误提示的占位实现。
- `with_ech`、`with_reality_server` 在 sing-box 1.14 中已废弃（合并进 `with_utls`），不作为标记列表的一部分。
- `bun run dev` / `bun run build` / `bun run vet:mygo` / `bun run generate` 通过 `scripts/mygo.mjs` 自动注入上述标记；`bun run test:go` / `bun run vet:go` 通过 `scripts/go.mjs` 使用同一套标记与 CGO 设置。直接运行 `go test ./...` 时（未带标记）会跳过 sing-box 相关用例，应用内选择 sing-box 启动会返回明确错误。

## 能力矩阵

| 能力 | mihomo | sing-box | 说明 |
| --- | --- | --- | --- |
| 代理组 `select` | 支持 | 支持 | 手动选择、保存的选择项会放到首位并设为默认 |
| 代理组 `url-test` | 支持 | 支持 | 间隔、容差、测试地址；测试超时仅 mihomo 生效 |
| 代理组 `fallback` | 支持 | 降级为 `urltest` | 启动/热加载日志给出降级提示；sing-box 没有按顺序故障转移语义 |
| 代理组 `load-balance` | 支持 | 编译期报错 | 定位到组模式的字段错误，提示改用自动测优或手动选择 |
| `domain` | 支持 | 支持 | 精确域名 |
| `domain_suffix` | 支持 | 支持 | 本域及子域 |
| `domain_keyword` | 支持 | 支持 | |
| `domain_regex` | 支持 | 支持 | 使用两边共同支持的 RE2 风格语法 |
| `domain_wildcard` | 支持 | 支持（编译为 `domain_regex`） | `*` 任意多个字符、`?` 单个字符；sing-box 无原生通配符规则，编译为锚定大小写不敏感的等价正则 |
| `ip_suffix` | 支持（编译为 `IP-CIDR`） | 支持（编译为 `ip_cidr`） | 172.16.0.* 这类 IP 前缀，按前导段匹配 |
| `ip_wildcard` | 支持（编译为 `IP-CIDR` 集合） | 支持（编译为 `ip_cidr` 集合） | 四段通配符，每段可 `*`/数字/范围（`192.168.48-55.*`），编译为等价的 CIDR 集合 |
| `ip_cidr` | 支持 | 支持 | `no-resolve` 仅 mihomo 生效；sing-box 由内核在需要时解析目标地址 |
| `port` / `port_range` | 支持 | 支持 | sing-box 使用 `port` / `port_range`（`start:end`） |
| `network` | 支持 | 支持 | tcp / udp |
| `geosite` | 支持 | 支持（生成 `.srs`） | 内置数据离线转换；domain 类型映射为 keyword/regex/suffix/domain |
| `geoip` | 支持 | 支持（生成 `.srs`） | 国家/地区从内置 mmdb 转换；`lan` 使用内置私网 CIDR |
| `process_name` | 支持 | 支持 | sing-box 配置开启 `route.find_process`；进程名匹配取决于系统权限 |
| `logical` and / or / not | 支持 | 支持 | not 编译为带 `invert` 的逻辑规则 |
| `rule_set`（自定义） | 未支持 | 未支持 | 校验阶段提示暂未支持 |
| 动作 proxy / direct / reject | 支持 | 支持 | reject 在 sing-box 使用 `action: reject` |
| 控制面 | Clash API | Clash API（`experimental.clash_api`） | 两端共用 `clashapi` 客户端 |
| 流量 / 日志 / 活动连接 / 关闭连接 | 支持 | 支持 | 日志在切换策略/内核后会重新挂接流 |
| 协议：ss / vmess / vless / trojan / hysteria2 / tuic / anytls / socks / http | 支持 | 支持 | |
| Shadowsocks 插件 `obfs-local` / `v2ray-plugin` | 支持 | 支持 | 常见 Clash/SIP002 选项会做名称与键名适配 |
| 传输：ws / grpc / http(h2) / httpupgrade / quic | 支持 | 支持 | |
| 传输：xhttp | 支持 | 编译期报错 | |
| SOCKS over TLS | 支持 | 编译期报错 | sing-box SOCKS 出站没有 TLS 容器 |
| TLS：SNI / insecure / ALPN / uTLS / REALITY | 支持 | 支持 | |
| 探针入站 + 隐藏 selector | 支持 | 支持 | 测速时切换到目标节点后经探针端口下载 |
| TUN 模式 | 支持 | 支持 | 需管理员权限；非 root 时由 `internal/kernelhost` 启动辅助进程；探针会话不启用 TUN |

## TUN 模式与辅助进程

- 设置中的 `tunMode` 控制是否在编译时加入 TUN 入站。mihomo 使用 `tun.enable`、`auto-route`、`auto-detect-interface` 与 `dns-hijack`；sing-box 使用 `tun` 入站（`auto_route`/`strict_route`/`auto_detect_interface`）。
- macOS 非 root 进程无法创建 utun。启用 TUN 且当前进程不是 root 时，应用通过 `osascript ... with administrator privileges` 启动同可执行文件的隐藏辅助模式（`--skate-kernel-helper <spec>`）；Linux 使用 `pkexec`；其他平台会返回明确的不支持提示。
- 辅助进程以 root 运行内核并通过 Clash API 提供控制面；应用用带随机密钥的本地 TCP 控制通道发送 `reload`/`stop`，并有两秒一次父进程存活检查。辅助进程创建的内核文件会归还原属主。同一个常驻 helper 可以在 mihomo / sing-box 之间原地切换内核；运行中切换 TUN 或内核失败时恢复原内核与原策略。混合端口的可用性探测也在 helper 内执行，避免 root 内核残留的 TIME_WAIT 连接被普通用户态误判为被其他程序占用。
- 代理停止时做节点测速使用仅探针配置（`CompileProbeOnly` 不带 TUN），不会触发提权。
- TUN 模式在 macOS 上首次切换会弹出系统管理员授权窗口；取消授权会返回可读错误并保留原状态。

## DNS 差异

| 预设 | mihomo | sing-box |
| --- | --- | --- |
| 系统 DNS | `system` | 本地 DNS 服务（`type: local`）；TUN 模式改用 ali/tencent DoT（223.5.5.5 / 1.12.12.12:853）做真实解析 |
| 防污染 | fake-ip + 国内/国外 fallback 分流 | TUN 模式：fake-ip + 国内域名走 ali/tencent DoT（223.5.5.5 / 1.12.12.12:853，固定 IP + SNI）；非 TUN：DoH 解析（Cloudflare/Google DoH 作为默认出口，ali/tencent DoT 作为回落），DoH 不可达时回落 ali/tencent DoT |
| 自定义 | 主服务器 + fallback 过滤 | 支持 `udp/tcp/tls/quic/https/http/dhcp` 与裸 IP/host 写法；域名上游自动引用本地解析器；**fallback 列表不生效**并在启动日志给出提示 |

sing-box 下所有带域名的节点出站都会固定 `domain_resolver` 指向 DNS 块中的本地/加密上游（优先 `local`，其次 UDP/TCP 上游，再次 `final` 的 DoT/DoH；不指向 fake-ip）。否则节点服务器域名会走 DNS 块的 `final`；防污染预设下 `final` 是 DoH，在拦截或阻断 DoH 的网络里会直接解析失败，导致所有节点不可用。

编译时先探测本机是否存在全局 IPv6 地址（`internal/app/runtime.go` 的 `hostHasGlobalIPv6`：跳过 loopback、link-local、组播与 `fc00::/7` ULA）。没有全局 IPv6 时给 sing-box 的 DNS 块加 `strategy: ipv4_only`，AAAA 查询返回空应答，等价于 mihomo 的 `dns.ipv6: false`。否则国内 DoT 仍会返回 AAAA（例如 `cdnres.115.com` 的 `2408:874f:...`），客户端优先连 IPv6，而本机没有 IPv6 出口，直连拨号报 `no route to host`，表现为只有开启 TUN 时部分地址请求失败。检测到全局 IPv6 的主机保持双栈应答。

sing-box 的「系统 DNS（TUN）/防污染」预设不使用明文 UDP 53：当网关本身跑透明代理并启用 fake-ip DNS 劫持（如 OpenWrt/OpenClash）时，内核发往任意公网 DNS 的明文 53 查询都会被网关截走并返回网关自己 fake-ip 池里的地址（同一 `198.18.0.0/15` 段，TTL 1），内核会把它们误认成自己的 fake-ip 记录而报 `missing fakeip record`，国内域名的真实解析也会失效。因此真实解析统一走 DoT（`type: tls`，`server` 使用 IP 字面量、`tls.server_name` 显式指定证书域名，无需 bootstrap 解析），端口 853 不受网关 53 劫持影响。

TUN + 「系统 DNS / 防污染」的 fake-ip 模式下，非直连域名的 A/AAAA 查询由 fake-ip 池应答；其它查询类型（HTTPS/SVCB/TXT 等，fake-ip 无法应答）会追加一条规则，路由到经策略默认出口代理的 DoH 服务器 `remote`（`type: https`、`detour` 为默认代理组），避免这些查询落到 `final` 的国内解析器而泄漏给本地 DNS/ISP。若策略默认出口是直连，则不生成 `remote`。

## 验证与测试

- `internal/compiler/singbox_test.go`：内置规则策略编译、组与命名、逻辑/端口条件、负载均衡拒绝、协议字段、探针专用配置、DNS 预设；所有配置通过 sing-box 原生 `ParseOptions` 校验。
- `internal/app/runtime_helper_test.go`：辅助进程生命周期（mihomo / sing-box）、启动失败错误回传、TUN 权限错误、TUN 后端选择。
- `internal/app/runtime_singbox_test.go`：
  - 启动 sing-box 内核后经混合端口实测代理转发、节点切换、策略热加载；
  - 运行中在 mihomo / sing-box 之间切换内核；
  - 规则引擎与 sing-box 实际路由结果的一致性用例（域名、后缀、关键词、正则、CIDR、geosite、geoip、端口/端口段、逻辑组合）；
  - 运行中与代理停止后的探测（延迟/测速）及真实 `.srs` 加载。
- 手动验收项见 [05-release-checklist.md](05-release-checklist.md) 的 M6 与 M7 部分。

## 数据目录

- `mihomo/`：mihomo home 与内置 `GeoSite.dat` / `geoip.metadb`。
- `singbox/`：sing-box 运行日志 `kernel.log`、调试配置 `runtime.json`、生成的地理数据 `geo/` 与 `.srs` 缓存 `rulesets/`。
- `helper/`：TUN 辅助进程的配置文件、spec 与 helper 日志。
