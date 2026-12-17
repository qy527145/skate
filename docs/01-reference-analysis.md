# 01 参考项目分析

分析对象位于 `~/code/ref/skate_ref`，分为客户端（`clients/`）与内核（`cores/`）两部分。本文只抽取与 skate 决策相关的结论。

## 1. 参考客户端对比

| 项目 | 技术栈 | 内核形态 | 配置/策略模型 | 订阅与导入 | 测活/测速 | 规则测试 |
| --- | --- | --- | --- | --- | --- | --- |
| v2rayN | C# / Avalonia | 外部进程（Xray、sing-box） | 节点列表 + 路由规则列表（规则条件 → outboundTag） | `Handler/Fmt/*.cs` 覆盖 vmess/vless/trojan/ss/hysteria2/tuic/anytls/wireguard/socks，以及 Clash YAML、sing-box JSON 导入 | `SpeedtestService.cs`：tcping / realping / udptest / speedtest / mixedtest，经本地代理端口发起 | 无 |
| v2rayNG | Kotlin / Android | Xray 库 | 同 v2rayN | 同 v2rayN 的分享链接体系 | 有延迟测试 | 无 |
| ClashMetaForAndroid | Kotlin / Android | **内嵌 mihomo**（Go mobile bindings） | Clash YAML + 覆写 | 订阅、本地文件 | 有延迟测试 | 无 |
| FlClash | Flutter | **内嵌 mihomo**（FFI） | Clash YAML profile + 自定义配置覆写 | 订阅、header 流量信息、导入前问题报告 | 节点延迟、测速 | 无 |
| Clash Verge Rev | Tauri（Rust）+ React | mihomo 子进程（sidecar）或系统服务（service mode） | profile 是 YAML 文件；`clash-verge-config-render` 做 merge / script / rules / proxies / groups 链式渲染，渲染日志逐项记录 | 订阅（含 `subscription-userinfo`）、merge/script 覆写 | 经 mihomo API 做延迟测试 | 无 |
| Clash Nyanpasu / clash-party | Tauri / Electron | mihomo 子进程 | 同 Verge 思路 | 同 Verge | 同 Verge | 无 |
| hiddify-app | Flutter | **内嵌 sing-box 分支**（hiddify-core，gRPC） | 选项模型 → 生成 sing-box JSON | 订阅、链接 | 有 | **有**：`testRoute` 在核内返回 DNS 答案、DNS 规则、命中路由规则下标与动作、outbound 链、阻断/hijack 状态 |
| karing | Flutter | **内嵌 sing-box** | profile + sing-box 配置 | 订阅、配置导入 | 有 | 无 |

补充观察：

- **桌面端成熟方案（Clash Verge Rev）**把大量精力花在“配置渲染管线”上：`crates/clash-verge-config-render/src/lib.rs` 依次应用 merge、script、rules、proxies、groups，记录每个环节改了哪些 key、哪些被覆盖；`src-tauri/src/core/manager/` 负责 sidecar/service 切换、配置写入前校验、失败回退。这条“编译 → 校验 → 应用 → 保留失败现场”的链路值得完整继承。
- **移动端成熟方案（ClashMetaForAndroid、FlClash、hiddify-app、karing）全部是内嵌内核**，不是子进程。内嵌能直接接触内核内部状态，也避免移动系统限制子进程。
- **规则测试**只有 hiddify-app 做了，而且是在 fork 的内核里加 RPC。原因是：命中哪条规则、走了哪个出站，只有内核的规则求值器知道；mihomo 与上游 sing-box 都没有对外的“匹配测试”接口（mihomo 的 `/rules` 只返回规则列表，见 `cores/mihomo/hub/route/rules.go`）。
- **测速**普遍分两层：延迟（能连、真实 HTTP 延迟）和吞吐（经代理下载）。v2rayN 的 `DoRealPing` 是经本地 socks 端口请求，`SpeedtestService` 依次切换节点测下载；这说明吞吐测试需要把流量导到指定节点。

## 2. 内核能力

### 2.1 mihomo（`cores/mihomo`）

**配置模型**：YAML。`proxies`、`proxy-groups`、`rules`、`rule-providers`、`proxy-providers`、`dns`、`tun`、`listeners` 等。

- **代理组**（`adapter/outboundgroup/parser.go` 的 `GroupCommonOption`）：
  - 类型：`select`、`url-test`、`fallback`、`load-balance`、`relay`。
  - 公共项：`proxies`（显式节点名）、`use`（provider）、`filter` / `exclude-filter`（正则筛选节点名，支持用反引号分隔多条）、`include-all` / `include-all-proxies` / `include-all-providers`、`interval`、`timeout`、`lazy`、`empty-fallback` 等。
  - `filter` 由内核在组解析时对全部节点名做正则匹配，说明“按正则从节点里提一组”在 mihomo 里有现成语义可参考。
- **规则类型**（`rules/parser.go`）：`DOMAIN`、`DOMAIN-SUFFIX`、`DOMAIN-KEYWORD`、`DOMAIN-REGEX`、`DOMAIN-WILDCARD`、`GEOSITE`、`GEOIP`、`SRC-GEOIP`、`IP-ASN`、`IP-CIDR`/`IP-CIDR6`、`IP-SUFFIX`、`SRC-IP-*`、`SRC-PORT`、`DST-PORT`、`IN-PORT`、`PROCESS-NAME/PATH/REGEX/WILDCARD`、`NETWORK`、`UID`、`IN-TYPE`、`IN-NAME`、`SUB-RULE`、`AND`/`OR`/`NOT`、`RULE-SET`、`MATCH`。
- **控制面**（`hub/route/`）：
  - `GET/PUT /proxies/{name}` 读取/切换选择型代理组当前节点；`GET /proxies/{name}/delay?url=&timeout=&expected=` 对任意节点做真实 HTTP 延迟测试；`GET /group/{name}/delay` 对整组测延迟。
  - `GET /rules` 只读；`PATCH /configs` 可改 mode 等。
  - `GET /connections`、`GET /traffic`、`GET /providers/*`、`GET /dns/query`。
  - 没有“输入目标返回命中规则”的接口。
- **可嵌入性**：`hub.Parse(configBytes)` + `hub/executor` 可直接在 Go 进程内启动内核；`route.SetEmbedMode(true)` 表示嵌入模式下禁用配置更新、规则禁用等（节点选择、延迟、连接查看仍可用）。
- **重要约束**：mihomo 的 `tunnel`、规则、代理表是包级全局单例（`tunnel.Rules()`、`tunnel.Proxies()`），同进程内不能起两个互相独立的实例。
- **测速相关的现成能力**：`listeners` 支持 `proxy:` 字段（`docs/config.yaml:2053`），可以让一个独立入站口把流量直接交给指定的代理组，不进规则引擎。这可以做“探针入站”：一个只给测速用、绑定隐藏 select 组的入站，不影响主规则与用户可见配置。

### 2.2 sing-box（`cores/sing-box`）

- **配置模型**：JSON。`inbounds`、`outbounds`、`route.rules`、`route.rule_set`、`dns`、`experimental.clash_api` 等。
- **出站组**（`option/group.go`）：只有 `selector` 与 `urltest`，**没有** `fallback`、`load-balance`。
- **路由规则**（`option/rule.go` 的 `RawDefaultRule`）：`domain`、`domain_suffix`、`domain_keyword`、`domain_regex`、`ip_cidr`、`port`/`port_range`、`network`、`process_name`/`process_path`/`process_path_regex`、`rule_set`、`inbound`、`protocol`、`clash_mode`、`invert`，以及 `logical`（`and`/`or` + `invert`）嵌套。`geoip`/`geosite` 字段已废弃，推荐用 `rule_set` + `.srs` 资源。
- **规则动作**（`option/rule_action.go`）：`route`、`reject`、`bypass`、`hijack-dns`、`route-options` 等。
- **控制面**（`experimental/clashapi/server.go`）：兼容 Clash API，提供 `/proxies`、`/proxies/{name}/delay`、`/rules`、`/providers/rules`、`/dns` 等；同样没有规则匹配测试。
- **可嵌入性**：`box.New(box.Options{...})` → `Start()`/`Close()`/`Router()`，是库形态。
- **对 skate 的影响**：策略模型里包含 `fallback`、`load-balance` 时，sing-box 适配器必须给出能力降级或校验错误；内置规则若用 geosite/geoip，需要为 sing-box 生成或下载对应的 `.srs` rule-set。

### 2.3 Xray-core / v2ray-core

- 配置是 JSON：`inbounds`、`outbounds`、`routing.rules`（domain/ip/port/network/inboundTag 等条件 → outboundTag）。
- **没有代理组概念，没有对外控制 API**，切节点与测速完全由客户端管理（v2rayN 通过“当前活动节点 + 本地 socks 入站”实现）。
- 结论：协议支持最广，但与“代理组 + 规则策略”的模型不匹配。skate 把它列为**第三个适配器、能力受限**，在 mihomo / sing-box 覆盖协议已足够时不作为首发内核。

## 3. 对 skate 的结论

### 要借鉴的

1. **v2rayN 的分享链接解析覆盖面**：`ServiceLib/Handler/Fmt/` 按协议拆分的解析器，以及 Clash / Sing-box 配置导入。可以按同样清单实现 Go 版解析器，并保留无法识别的原始字段。
2. **Clash Verge Rev 的编译管线**：生成内核配置前逐项校验、记录渲染/覆盖日志、失败时保留上一份可用配置并回退（`core/manager/config.rs`、`config-render`）。
3. **FlClash / Verge 的订阅体验**：`subscription-userinfo` 流量与到期信息、导入前解析预览、节点增量更新与去重。
4. **v2rayN 的测试分层**：TCP 连通、经代理真实延迟、吞吐测试分开，结果可解释。
5. **hiddify-app 的规则测试呈现**：输入目标后按“DNS 解析 → 路由规则 → 出站链”分行展示，命中规则带序号、动作，阻断单独标识；skate 把“出站链”落实为“规则 → 代理组 → 实际节点”。
6. **mihomo 的组过滤语义**（filter / exclude-filter）与 listener `proxy:` 能力。

### 要避开的

1. **不要把内核配置（YAML/JSON）当作用户的编辑对象**。Clash 系客户端的配置复杂度和 merge/script 脚本门槛正来自这里。skate 的唯一事实来源是“策略”结构化数据，内核配置只是编译产物。
2. **不要让全局/直连成为内核的特殊 mode**。Clash 的 `mode: global/direct/rule` 是内核特殊状态，导致“全局”无法有自己的组、规则项不可见。skate 的三档是同构策略数据，没有特例。
3. **不要依赖内核提供规则测试**。mihomo / sing-box 都不提供；fork 内核会失去跟随上游升级的能力。skate 自己实现与内核语义对齐的规则求值器（详见 [03-architecture.md](03-architecture.md#6-规则测试引擎)），并用一致性测试兜底。
4. **不要在客户端里再写一套“临时配置 + 重启内核”的测速方式**。对 mihomo 单例来说，用同一实例的隐藏探针组 + 专用入站口更稳定；内核未运行时才启动无系统代理的探针运行态。

### 需要新做的（参考项目没有现成实现）

- **策略抽象**：策略 = 代理组集合 + 有序路由规则 + 默认出口（final），三档内置策略同构；支持编辑、恢复默认、复制为自定义策略。
- **规则测试与“顺便加规则”闭环**：离线规则求值 + 当前策略下命中链 + 出口解析（代理组按模式解析到节点）+ 以输入为目标预填新规则并预览插入位置。
- **策略到多内核的编译层**：统一的规则/组词汇表编译为 mihomo YAML 与 sing-box JSON，带能力检查与语义差异说明。

## 4. 运行形态与许可

- 仓库许可证为 AGPL-3.0（`LICENSE`）。mihomo 与 sing-box 均为 GPL-3.0，AGPL-3.0 第 13 条允许与 GPLv3 代码组合，整体按 AGPL-3.0 分发即可；Xray 为 MPL-2.0，较宽松。内嵌分发不影响开源义务。
- mygo 是 Go 后端 + WebView 前端，桌面端默认 `CGO_ENABLED=0` 纯 Go。mihomo / sing-box 主体为纯 Go，天然适合在 mygo 进程内嵌入；是否能在 `CGO_ENABLED=0` 下全功能编译、以及二进制体积增量，需要在 M0 做一次技术验证（见 [04-roadmap.md](04-roadmap.md)）。验证不通过时回退到 sidecar 进程，适配层接口不变。
