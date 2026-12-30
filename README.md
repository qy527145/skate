# skate

一个开箱即用的跨平台代理客户端：只做客户端层（界面、节点与订阅管理、策略模型、规则测试、内核编排），代理内核复用 mihomo、sing-box 等成熟项目。当前版本内嵌 mihomo 与 sing-box 两个内核（可在设置中切换），macOS 为首发平台。

## 功能

- **总览**：开启/停止代理、系统代理与 TUN 模式开关、策略切换、实时上下行速率与流量曲线、活动连接列表（可关闭单条或全部），并显示每条连接命中的规则与完整链路。
- **节点与订阅**：
  - 订阅链接导入（先解析预览，再确认保存）、单节点分享链接导入；
  - TCP 测活、真实延迟测试、测速，支持选中范围与测试进度；
  - 订阅卡片可编辑名称、User-Agent、是否经本地代理拉取、启用/停用，支持单个刷新与「刷新全部」；
  - 节点右键菜单或详情页可「复制分享链接」，将节点导出为标准代理分享字符串（`vless://`、`vmess://`、`trojan://`、`ss://`、`hysteria2://`、`tuic://`、`anytls://` 等）并通过系统剪贴板粘贴到其他客户端；在节点页按 `Ctrl+V` / `Cmd+V` 可直接把剪贴板中的分享链接加入节点池；
  - 订阅定时刷新（设置中配置间隔，0 表示关闭），到期自动刷新并热加载内核。
- **策略**：
  - 内置「规则 / 全局 / 直连」三种策略，与自定义策略结构一致，可编辑、恢复默认、复制、删除；
  - 代理组支持手动选择、自动测优（url-test）、故障转移、负载均衡四种模式，支持固定节点与包含/排除正则；使用 sing-box 内核时故障转移降级为自动测优、负载均衡会在保存/启动前提示不支持（详见 [docs/06-kernels.md](docs/06-kernels.md)）；
  - 路由规则支持域名后缀、精确域名、域名关键词、域名正则、域名通配符（如 `*.example.com`）、IP 段、IP 前缀通配（如 `172.16.0.*`）、IP 通配符（如 `192.168.52.*`、`192.168.48-55.*`）、IP + 端口组合（如 `192.168.145.16:80`、`192.168.145.0/24:8000-9000`、`192.168.20.*:80,443`，IPv6 写成 `[::1]:443`）、GeoSite、GeoIP、端口、端口段、网络协议、进程名以及 AND/OR/NOT 逻辑组合；
  - 保存前校验并定位问题，保存后热加载到运行中的内核。
- **规则测试**：输入域名、URL、IP 或 IP:端口，查看逐条规则链、跳过原因、可选系统 DNS 解析与最终出口；支持对比应用新规则前后的结果，并可一键「添加为规则」（自动预填条件、选择动作与插入位置）。
- **体验**：
  - 托盘菜单（状态、启停、系统代理、切换策略、打开主窗口、退出），关闭窗口默认最小化到托盘；
  - 单实例运行，再次启动会唤起已有窗口；
  - 开机自启；
  - 中文 / English 界面即时切换（规则测试摘要与出口说明已做英文映射，部分后端/内核诊断文本仍为中文）；
  - 键盘焦点样式、模态框焦点循环与 Esc 关闭、`prefers-reduced-motion` 减少动效。
- **设置**：混合端口、系统代理、TUN 模式、日志级别、界面语言、代理内核（默认 sing-box，mihomo 备选）、DNS 预设（系统 / 防污染 / 自定义）、订阅默认 User-Agent 与定时刷新、配置备份导出/导入、内核日志与导出、版本与数据目录信息。
- **自动更新**：启动时检查 GitHub Releases，下载签名更新包并自动安装重启；访问 GitHub 自动并发使用 gh-proxy 等加速站，可在设置中关闭自动检查或加速。
- **内核日志**：实时日志流（按级别过滤）、当前会话日志与落盘日志、导出/复制；日志输出前自动脱敏（隐藏订阅令牌、URL 凭据、Bearer 令牌与密码类字段）。
- **抓包**：把命中进程/域名范围的 TCP 流量（TUN 入站与代理端口入站）交给外部 mitmproxy 解密，再经专用回程代理端口回到 skate 按策略路由；mitmproxy 未启动时自动回落到默认路由并在界面与日志中提示（详见 [使用说明](#抓包mitmproxy)）。
- **响应改写**：按域名、方法、路径与响应条件匹配请求，修改请求/响应头、替换响应体、固定返回、重定向或阻断；也支持 Python `match` / `pre` / `post` hook。规则只解密自己声明的域名，保存后约 1 秒热加载到 mitmweb（详见 [使用说明](#响应改写)）。

## 平台范围

- **macOS**：支持系统代理设置与异常退出残留恢复、TUN 模式（按需请求管理员授权）、托盘、开机自启。
- **Windows**：支持 TUN 模式；首次开启时会请求一次管理员授权以安装并启动 `SkateKernelService` 辅助服务，之后（包括重启后）由该服务以 SYSTEM 身份启动内核，不再重复弹 UAC；辅助服务不可用时会回退到单次 UAC 提权启动。系统代理尚未支持，可通过本地混合端口使用。
- 其他平台目前不作为发布目标；系统代理在非 macOS 平台上为不支持状态，可通过本地混合端口使用。

## 快速上手

1. 打开 skate，进入 **节点**，点击 **导入订阅**，粘贴订阅链接（可选修改 User-Agent 或勾选「经本地代理拉取」），先预览再保存。
2. 在节点页选择测活 / 延迟测试 / 测速，确认节点可用。
3. 进入 **策略**，默认使用内置「规则」策略；可调整代理组与路由规则，或在 **规则测试** 中输入一个域名/网址验证命中链路。
4. 回到 **总览**，如需同时设置系统代理，在设置中开启「设为系统代理」（或在总览切换），然后点击 **开启代理**。
5. 点击 **总览** 的「策略」区域可在「规则 / 全局 / 直连」及自定义策略间切换，切换后热加载内核。

## 使用说明

### 订阅

- 导入订阅会先拉取并预览识别到的节点与错误条目，确认后才写入本地。
- 订阅设置中可单独设置 User-Agent（留空使用设置里的默认值），以及「经本地代理拉取」：该选项需要代理正在运行，否则会提示无法经代理拉取。
- 设置 → 订阅中的自动刷新间隔以分钟计；开启后按周期检查已启用的订阅，到期即刷新；刷新结果写入内核日志。

### 策略与规则

- 内置策略可以直接保存修改，也可以「恢复默认」；想保留内置内容时使用「复制为新策略」。
- 内置「规则」策略默认把 AI 服务与 Google 搜索（`builtin:ai`、`builtin:google`）路由到「美国」组，`linux.do` 路由到「香港」组，流媒体与开发服务走「全部节点」；订阅里没有对应地区节点时，这些规则自动回退到默认出口。内置规则集还包括广告拦截、私有域名、流媒体、开发与代码托管、国内常用网站与国内 IP 段。
- 策略由代理组、路由规则与默认出口组成。规则从上到下匹配，命中第一条即按其动作转发。
- 代理组可以选择手动固定节点，也可以用正则从订阅节点中筛选；组内模式与节点选择变更保存后应用到内核。
- 规则测试中的「解析域名后匹配 IP 规则」会调用系统 DNS；未解析域名时，依赖 IP 的规则显示为「跳过」。

### DNS

默认使用「防污染」预设；需要跟随系统解析或在设置页手动切换预设。

- **系统 DNS**：使用系统默认解析。
- **防污染**：fake-ip 模式 + 国内/国外分流解析（默认上游 223.5.5.5、119.29.29.29，fallback 为 Cloudflare / Google DoH）。
- **自定义**：逐行或逗号填写上游服务器（支持 `223.5.5.5`、`https://dns.alidns.com/dns-query` 等），可另设备用服务器。保存后热加载到运行中的内核。
- **内核差异**：sing-box 在 TUN 模式下对「系统 DNS / 防污染」预设启用 fake-ip 地址池（仅直连/国内域名走真实解析），真实解析走阿里/腾讯 DoT（不走明文 53，避免被网关的 fake-ip DNS 劫持干扰）；非 TUN 时防污染预设使用 DoH。自定义 DNS 的备用服务器列表在 sing-box 下不生效，会在内核日志中提示。

### 内核选择

- 默认使用 sing-box 内核；在 **设置 → 基础 → 代理内核** 可切换到 mihomo。
- 运行中切换会保留混合端口与当前策略并重启内核；若新内核启动失败会自动恢复原内核。代理停止时修改则在下次启动生效。
- sing-box 不支持负载均衡代理组（启动/热加载时返回可读错误），故障转移组按自动测优运行并在日志提示；`geosite`/`geoip` 规则会由内置地理数据生成 `.srs` 缓存，无需联网下载。完整能力矩阵与差异见 [docs/06-kernels.md](docs/06-kernels.md)。

### TUN 模式

- 在 **总览** 或 **设置 → 基础** 中开启「TUN 模式」，会用 TUN 入站接管系统流量，可与本地混合端口同时存在；代理停止时做节点测试不会启用 TUN。
- macOS 下创建 utun 需要管理员权限，首次开启或关闭时会弹出系统授权窗口；辅助进程以 root 运行内核，授权失败或取消会保持原运行状态。
- 运行中切换 TUN 模式时对当前内核热加载（mihomo 下已建立的代理连接保持可用）；已授权常驻 helper 会在同一个提权进程内切换内核，不会重复弹出管理员授权。停止代理或退出应用会清理 TUN 路由。Linux 使用 `pkexec` 提权。Windows 首次开启会通过 UAC 安装 `SkateKernelService` 辅助服务（开机自启、以 SYSTEM 运行内核辅助进程），取消授权会保持原运行状态；服务通过本机回环 TCP + 随机令牌通信，并限定只允许启动应用数据目录内的内核实例。
- TUN 模式下 DNS 预设仍然生效：mihomo 会通过 `dns-hijack` 处理 DNS，sing-box 使用其 TUN 默认 DNS 劫持行为。

### 抓包（mitmproxy）

- 在 **设置 → 抓包** 开启「启用抓包」（不依赖 TUN 模式，TUN 与代理端口入站都可抓包），skate 会在内核配置中加入抓包规则与一个仅监听回环地址的回程代理端口。命中抓包范围（进程名或域名后缀，留空则 TUN 与代理端口的全部 TCP）的流量会经本地 HTTP 代理出站送往 mitmweb 监听端口。
- 抓包端口不再可配置：抓包端口、回程代理端口与 mitmweb 的 Web 端口都由 skate 在临时端口范围（49152–65535）内随机挑选空闲端口，不占用 8080/8081 等常用端口；mitmweb 通过 `--listen-port` / `--web-port` 显式接收端口参数，上游代理固定指向 skate 分配的回程代理端口。端口被占用时由 skate 重新随机选择，不会导致启动失败。
- 抓包规则同时匹配 TUN 入站与用户混合代理端口（skate 代理端口）入站；回程端口不会被再次抓取。
- 设置页会显示当前实际使用的抓包端口、回程端口与 Web 端口；mitmweb 由 skate 统一管理启动，无需手动运行。

- mitmproxy 解包后的请求经回程端口重新进入 skate，按当前策略选择出口；该入站不会再次命中抓包规则。
- 抓包端口未启动（mitmproxy 未监听）时，skate 会在设置页与内核日志中提示，并自动回落到默认路由出口（与未开启抓包一致）；mitmproxy 启动或停止后约 1 秒内自动热加载切换。
- 抓包开启时会丢弃 TUN 与代理端口上的 QUIC（UDP 443）以促使应用回落到 TCP；解密 HTTPS 需把 mitmproxy CA 证书安装为系统受信任根证书，证书固定的应用会校验失败。

### 响应改写

- 侧边栏 **响应改写** 新建规则：先按域名（精确或后缀）匹配，再用请求方法、路径正则、响应 Content-Type 与状态码缩小范围。新建时可以直接粘贴完整网址，页面或编辑器会自动拆成域名与路径正则，不用手动拆。
- 规则里的域名会自动并入解密范围，即使没有开启全量抓包也只解密这些域名（该域名下的所有路径都会解密，路径条件只决定是否改写）；只在改写域名上拒绝 QUIC，其他应用仍可使用 HTTP/3。
- 动作按顺序执行，所有命中规则的动作依次叠加；**固定返回**、**重定向**、**阻断** 会终止后续处理。动作包括：增删改请求/响应头、响应体文本或正则替换（默认上限 2 MiB）、固定返回、重定向、阻断。
- **Python 脚本**动作提供 `match(req)`、`pre(req)`、`post(req, res)` 三个 hook，可访问 `req.headers`、`req.body`、`res.status`、`res.body` 与 `ctx.flow.meta`、`ctx.store`。脚本在本地 mitmweb 进程中执行，只能由用户自己安装；任何异常或超时都会原样放行流量。
- **试运行**只记录命中，不执行动作和脚本；编辑器内的「测试匹配」可按网址检查域名、方法与路径是否命中。保存后规则编译为 JSON，由 mitmweb 在约 1 秒内热加载，无需重启。
- 改写依赖 mitmproxy 解密 HTTPS：需要信任 mitmproxy CA；证书固定（pinning）的应用无法改写。规则按顺序执行，可用上下按钮调整优先级。

### 备份与恢复

- **导出配置**：导出设置、策略与选择状态，不包含节点凭据与订阅地址。
- **导出完整备份**：额外包含订阅和节点信息（含凭据），导出前会二次确认；请妥善保管文件。
- **导入备份**：按 ID 合并并覆盖已有项，导入后热加载内核。备份文件为 JSON 格式，默认以仅当前用户可读的权限写入。

### 托盘、单实例与开机自启

- 关闭窗口默认隐藏到托盘（可在设置中关闭）。托盘菜单可开启/停止代理、切换系统代理与策略、打开主窗口或退出。
- 再次启动应用时不会打开第二个实例，而是唤起已有窗口。
- 设置中的「开机自启」调用系统登录项接口；以登录项启动时主窗口默认隐藏。

### 内核日志

- 设置 → 内核日志实时显示内嵌内核与应用日志，可按级别过滤、清空、导出或在弹窗中复制。
- 日志与配置中的敏感字段在写入日志前会被替换为 `***`。

### 自动更新

- 安装版启动约 1.5 秒后检查 GitHub Releases（`releases/latest`）上的新版本，有更新时在右下角提示；**设置 → 关于** 也可以手动检查并查看更新说明。开发构建（`bun run dev`）与安装位置不可写的构建不提示。
- 更新包由 `mygo build` 用 Ed25519 私钥签名（`mygo.config.ts` 的 `updates.publicKey` 内嵌了公钥），下载后校验签名再替换应用，然后自动重启。签名不匹配的包不会被安装。
- 访问 GitHub 时自动并发尝试官方地址与 gh-proxy / ghproxy / ghfast 等加速站，谁先返回用谁；**设置 → 关于 → GitHub 加速站** 可关闭。查询与下载都走同一套加速逻辑。
- 「自动检查更新」可在 **设置 → 关于** 关闭；点「稍后」隐藏的是当前版本，出现更新的版本时仍会提示。
- 发版流程与签名密钥的保管见 [docs/07-release.md](docs/07-release.md)。

### Web 端（无界面服务端）

React 前端与全部 Go 服务也支持以无界面方式运行，适合部署在 Linux 主机、软路由或容器中；Linux 与 macOS 下支持「局域网网关模式」为局域网设备提供透明代理（无需 TPROXY）：

```bash
bun run web:build                 # 构建当前平台服务端（前端内嵌进单文件二进制）
bun run web:build:linux           # 交叉编译 linux/amd64（x86_64）
bun run web:build:linux-x86       # 交叉编译 linux/386（32 位 x86）
bun run web:build:linux-arm64     # 交叉编译 linux/arm64（aarch64）
bun run web:build:linux-armv7     # 交叉编译 linux/armv7（32 位 ARM，路由器常见）
bun run web:build:linux-armv6     # 交叉编译 linux/armv6
bun run web:build:linux-all       # 一次构建 amd64 / 386 / arm64 / armv7 / armv6
bun run web:serve -- --listen 127.0.0.1:8080                 # 运行已构建的服务端
bun run web:dev -- --data-dir /tmp/skate-dev                 # 开发：Go API(8080) + Vite(5173，代理 /api)
```

Web 服务端构建不包含 mygo 桌面壳，Linux 下为静态链接单文件（不依赖 glibc/libdl，可运行在 musl/OpenWrt 环境）。按路由器架构选择产物（用 `uname -m` 查看：`x86_64`→`linux-amd64`，`i686/i386`→`linux-386`，`aarch64`→`linux-arm64`，`armv7l`→`linux-armv7`，`armv6l`→`linux-armv6`；也支持 `-platform linux/armv5`）。直接运行：

```bash
./build/web/skate-web-linux-amd64 serve --listen 0.0.0.0:8080
# ARM 路由器示例
./build/web/skate-web-linux-armv7 serve --listen 0.0.0.0:8080
./build/web/skate-web-linux-arm64 serve --listen 0.0.0.0:8080
```

常用参数与环境变量：

- `--listen` / `SKATE_WEB_LISTEN`：监听地址，默认 `127.0.0.1:8080`。
- `--data-dir` / `SKATE_DATA_DIR`：数据目录，默认与桌面端相同的 `~/.skate`，因此可直接复用同一份策略、节点、订阅配置；也可以把桌面端导出的备份 JSON 在 Web 端导入（反之亦然）。
- `--reset-password`：清除已保存的 Web 管理密码；重启服务后重新打开控制台即可设置新密码。
- `--password` / `SKATE_WEB_PASSWORD`、`--insecure`：已废弃，仅为兼容旧启动脚本保留，不再生效。
- `--assets-dir`：从磁盘目录提供前端资源，默认使用构建时内嵌的前端。

**登录鉴权**：首次打开 Web 控制台会要求设置管理密码（至少 6 位，Argon2id 哈希后保存到数据目录的 `web-auth.json`，权限 0600），之后每次访问需登录，会话通过 HttpOnly Cookie 保持 7 天；登录接口对连续失败有节流限制，修改密码后其他设备的会话立即失效。忘记密码时在服务端执行 `skate serve --reset-password`，然后重启服务并重新打开页面设置新密码。桌面端无需登录，不受影响。

Web 端隐藏了桌面专属能力（托盘、开机自启、退出应用、应用内自动更新、原生文件对话框），备份与诊断报告改为浏览器下载/上传。系统代理目前仅 macOS/Windows 支持；Linux 上可使用 TUN 模式（以 root 运行或在有 polkit 的桌面会话下提权）或手动把流量指向混合端口。

### 局域网网关模式（路由器透明代理）

在 Linux 路由/软路由或 macOS 主机上运行 skate（`skate serve` 以 root 运行，桌面端在非 root 时会通过提权辅助进程安装规则），在 **设置 → 基础 → 局域网网关模式** 开启：

- 基于 TUN + 路由接管路由器本机、局域网接口与本地容器网桥的流量，不需要 TPROXY；Linux 使用 `iptables` 配置 DNS 劫持（将局域网/容器 53 端口的 UDP/TCP 查询 DNAT 到 TUN 内置 DNS）和 `FORWARD` 放行规则，macOS 使用 `pf`（`rdr` 重定向 53 端口到 TUN 内置 DNS，锚点位于系统 `com.apple/*` 命名空间）与 `pass` 规则，并自动开启 IPv4/IPv6 转发（退出或关闭时恢复）。
- 网关规则由提权辅助进程安装（与 TUN 模式共用同一授权，桌面端会弹出一次系统提权；`skate serve` 需以 root 运行）。Linux 需要 `/dev/net/tun`、`iptables` 与 `/proc/sys/net/ipv4/ip_forward`；macOS 需要系统自带的 `pfctl`/`route`/`sysctl`，TUN 接口名由系统分配为 `utunN`（自动按 TUN 地址识别，不再固定为 `skate0`），并依赖默认 `/etc/pf.conf` 中的 `com.apple/*` 锚点引用。Windows 暂不支持局域网网关模式。
- 「局域网接口」如 `br-lan, eth0, docker0`，留空自动识别（排除默认出口接口和 tun/wg/veth 等虚拟接口，包含 `docker0`、`br-*`、`virbr*` 等容器网桥）；若没有独立的局域网接口，而默认出口接口本身是私有网段地址且默认网关与其同网段，则自动识别为单臂旁路由并使用该接口（主路由即使 WAN 为私有地址，也因存在独立 LAN 接口而不会误判）；「局域网网段」如 `192.168.1.0/24`（可多个），留空按接口地址自动推算；各接口所在网段始终会被排除在 TUN 路由之外，局域网互访、容器访问局域网与管理页面保持直连。
- 将局域网设备的网关和 DNS 指向路由器（或在 DHCP 中下发路由器地址）即可透明代理全部 TCP/UDP 流量；旁路由部署时由主路由 DHCP 下发或逐台设备指向旁路由地址，旁路由无需再开 DHCP，且客户端 IPv6 默认路由仍需来自旁路由才能真正走代理；路由器自身流量（系统更新、本机命令等）与 Docker 等本地容器流量同样按 skate 策略分流。路由器上对 WAN 开放的入站服务（如远程管理）如需保持直连，应通过防火墙限制或另行配置。
- 显式填写「局域网接口」时不会自动加入容器网桥，需要把 `docker0` / `br-*` 等一并填入（其子网会自动加入直连网段）；留空则由 skate 自动识别。
- sing-box 与 mihomo 内核均支持；对不接受 TPROXY 的路由器更友好。
- 抓包/响应改写同样作用于经 TUN 进入的局域网流量。

## 数据与隐私

- 数据目录位置显示在 **设置 → 关于 → 数据目录**。常见内容包括：`skate.db`（策略/节点/订阅/设置）、`logs/skate.log`（脱敏日志，超过约 2MB 轮转为 `.1`）、`system-proxy.json`（系统代理恢复备份）、`helper/`（TUN 辅助进程配置与日志）。
- 所有数据保存在本机，应用不会上传节点或订阅信息；只有执行订阅拉取、测速或规则测试 DNS 解析时才会按你的配置发起网络请求。

## 构建与运行

环境要求：Go 1.27+、[bun](https://bun.sh/)、mygo CLI（作为开发依赖随 `bun install` 安装）。macOS 全功能打包（含 Naive outbound）还需要 Xcode Command Line Tools。

```bash
bun install
bun run dev          # 启动桌面应用开发模式（前端热更新）
bun run build        # 打包桌面应用，输出到 build/
bun run build:web    # 仅构建前端（dist/）
bun run web:build    # 构建 Web 服务端（前端内嵌，输出 build/web/）
bun run web:dev      # Web 开发模式（Go API + Vite 热更新）
bun run web:serve    # 运行已构建的 Web 服务端
bun x mygo generate  # Go 绑定方法变更后重新生成 src/mygo.ts
```

质量检查：

```bash
bun run test:go      # Go 测试（带完整 sing-box 构建标记）
bun run vet:go       # Go vet
bun run vet:mygo
bun run typecheck
bun run build:web
```

说明：sing-box 的可选能力统一由 `scripts/singbox-tags.mjs` 开启（QUIC、HTTP/3、gRPC、uTLS/REALITY、gVisor、WireGuard、DHCP DNS、ACME、Tailscale、Cloudflared、OpenVPN、OpenConnect、V2Ray API、Clash API 等）。`bun run dev` / `bun run build` / `bun run vet:mygo` 通过 `scripts/mygo.mjs` 自动注入；`bun run test:go` / `bun run vet:go` 通过 `scripts/go.mjs` 注入同一套标记。macOS 上默认以 `CGO_ENABLED=1` 构建并额外启用 `with_naive_outbound`（需要 Xcode Command Line Tools）；设置 `CGO_ENABLED=0` 可退回纯 Go 构建（自动省略 Naive）。`with_tailscale` 与 `no_tailscale` 搭配使用：sing-box 启用 Tailscale，同时避免 mihomo 的 Tailscale 依赖与 sing-box 在进程内重复注册 expvar。若从旧进程或旧安装包启动，可能仍看到旧版本提示；请完全退出后重新打开新打包的应用。

版本号位于 `internal/app/app.go` 与 `mygo.config.ts`，两处需保持一致；应用标识符见 `mygo.config.ts`。

## 目录结构

- `main.go` / `web.go`：桌面入口（单实例、窗口/托盘/退出处理）与 `serve` Web 服务端入口。
- `internal/app`：与传输无关的核心服务（设置、节点订阅、策略、规则测试、内核运行时、备份、日志）；通过 `FileDialog` / `UpdateBackend` 接口注入宿主能力。
- `internal/desktop`：mygo 桌面宿主适配（原生文件对话框、自更新、开机自启、流式 Channel 包装）。
- `internal/webui`：HTTP/JSON RPC、NDJSON 流式接口、鉴权与内嵌前端静态资源。
- `internal/node` / `internal/subscription`：节点模型与分享链接/订阅解析。
- `internal/strategy` / `internal/compiler`：策略模型、校验与内核配置编译（含 DNS）。
- `internal/ruleengine`：规则求值、规则链、出口解析。
- `internal/core/clashapi`：mihomo 与 sing-box 共用的 Clash API 客户端。
- `internal/core/mihomo` / `internal/core/singbox`：mihomo 与 sing-box 内嵌适配（生命周期、控制器 API、连接与日志、sing-box `.srs` 规则集生成）。
- `internal/kernelhost`：TUN 模式下的提权辅助进程（macOS osascript / Linux pkexec / Windows UAC 或 `SkateKernelService` 服务）、控制协议与清理逻辑。
- `internal/gateway`：Linux/macOS 局域网网关模式（接口/网段与主路由/旁路由探测、iptables 或 pf 的 DNS 劫持与转发放行、IP 转发开关与崩溃清理）。
- `scripts/mygo.mjs` / `scripts/go.mjs` / `scripts/web.mjs` / `scripts/singbox-tags.mjs`：桌面与 Web 构建脚本，以及 sing-box 构建标记与 CGO 默认值注入。
- `src/lib/rpc.ts`：前端传输无关的 RPC 客户端；桌面走 mygo 桥，浏览器走 `/api/rpc` 与 `/api/rpc/stream`。
- `internal/probe` / `internal/sysproxy` / `internal/store`：测活测速、系统代理、SQLite 存储。
- `src/`：React + TypeScript 前端（页面、组件、i18n、绑定封装）。
- `docs/`：需求、架构、路线图、发布验收清单与双内核能力矩阵。

## 许可

[GNU Affero General Public License v3.0](LICENSE)
