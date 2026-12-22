# 03 技术架构与设计方案

## 1. 总览

```
┌──────────────────────────── 前端（WebView，TypeScript + React） ────────────────────────────┐
│ 总览 │ 节点 │ 策略（代理组 / 路由规则 / 规则测试） │ 设置                                     │
│   ↑ 类型化绑定（mygo generate）与事件流（进度、流量、测试结果）                              │
└──────────────────────────────────────────────────────────────────────────────────────────┘
                                        │
┌──────────────────────────────────── Go 后端（mygo 单进程） ─────────────────────────────────┐
│  services（绑定给前端）                                                                       │
│   NodesService  StrategiesService  RuntimeService  RuleTestService  SettingsService          │
│                                                                                              │
│  domain                                                                                      │
│   node（规范节点 + 链接解析）     strategy（策略/组/规则模型 + 校验）                          │
│   ruleengine（规则求值 + 组解析）  compiler（IR → 内核配置）                                   │
│   subscription（拉取 + 解析 + 去重）  probe（测活/测速编排）                                   │
│                                                                                              │
│  infra                                                                                       │
│   store（SQLite，纯 Go）  assets（geosite/geoip/rule-set）  core（内核适配层）                 │
│                                                       ├─ mihomo adapter（内嵌，首批）        │
│                                                       ├─ sing-box adapter（M5）              │
│                                                       └─ xray adapter（评估）                │
└──────────────────────────────────────────────────────────────────────────────────────────┘
```

**核心数据流**

```
订阅/链接 ──parse──▶ Node ──┐
                            ├─ resolveGroups ─▶ IR（组内具体节点列表、编译后规则、final）
策略编辑 ──validate──▶ Strategy ┘         │
                                         ├─ compile ─▶ mihomo YAML / sing-box JSON
                                         │                 │
                                         │                 ├─ dry-run validate（内核校验）
                                         │                 └─ apply（热加载/重启，失败回退）
                                         │
                                         └─ ruleengine.Test(input) ─▶ 命中规则链 + 组解析 + 出口
```

约束与原则：

- **只在 Go 后端做业务逻辑**，前端负责交互与呈现；前端不拼内核配置。
- **策略层与内核无关**。内核差异收敛在 compiler 的每个适配器与 capability 声明中。
- **每次应用都是编译 → 校验 → 原子应用**，保留 last-known-good 配置。

## 2. 技术选型

| 层 | 选型 | 理由 |
| --- | --- | --- |
| 应用框架 | 现有 mygo（Go + WebView） | 已有骨架；Go 后端可直接内嵌 Go 内核；支持托盘、事件、移动端 |
| 前端 | TypeScript + React + Tailwind CSS（Vite） | 组件化复杂编辑界面；无头组件保证可访问性；按需引入 |
| 状态与列表 | Zustand + TanStack Virtual + dnd-kit | 轻量状态、万级列表虚拟化、规则拖拽排序 |
| 持久化 | SQLite（`modernc.org/sqlite` 纯 Go） | 结构化查询、事务、迁移；避免 cgo |
| 内核（M0–M4） | 内嵌 `github.com/metacubex/mihomo` | 与后端同语言；规则、组、API 能力最全；避免进程管理 |
| 内核（M5） | 内嵌 `github.com/sagernet/sing-box`（`box.New`） | 覆盖不同协议与平台需求；能力矩阵显式标注差异 |
| 内核后备 | 子进程 sidecar | M0 验证内嵌编译/体积不可接受时启用，接口不变 |
| 前端测试 | 既有 `mygo dev` + 自动化测试；Go 侧单测/集成测试 | 项目技能约定 |

**内嵌 vs 子进程（决策 D2）**：mygo 的后端就是 Go，内嵌优点是没有进程/端口/IPC 管理、可直接复用内核的规则与配置类型做校验与测试、单文件分发、移动端也可复用同一适配器。代价是内核 panic 可能导致应用崩溃、二进制体积增大、内核版本随应用发布。缓解：适配层包裹 recover、启动前校验、保留 last-known-good 配置、sidecar 适配器保留为后备。M0 设置技术验证门槛（见 roadmap）。

## 3. 数据模型

### 3.1 节点（Node）

规范节点要能无损往返 mihomo / sing-box 两端，未知字段不能丢：

```jsonc
{
  "id": "n_01H...",                 // 稳定 ID（导入时生成）
  "name": "HK 01",                 // 显示名（正则匹配用）；可被用户重命名
  "protocol": "vless",             // ss|vmess|vless|trojan|hysteria2|tuic|anytls|socks|http|wireguard
  "server": "hk.example.com",
  "port": 443,
  "enabled": true,
  "subscriptionId": "sub_...",     // 手动节点为 null
  "transport": { "type": "ws", "path": "/", "host": "..." },
  "tls": { "enabled": true, "sni": "...", "insecure": false, "fingerprint": "chrome", "reality": { "pbk": "...", "sid": "..." }, "alpn": ["h2"] },
  "credentials": { "uuid": "...", "password": "...", "method": "aes-256-gcm", "flow": "" },
  "udp": true,
  "extra": {},                     // 协议特有/未知字段，原样透传
  "createdAt": 0, "updatedAt": 0
}
```

- 指纹（去重与订阅增量对齐）：`protocol|server|port|关键凭据(Hash)`；订阅刷新时按指纹匹配旧节点，更新可变字段，保留 id 与用户覆盖（名称、启用状态）。
- 解析器按 v2rayN `Handler/Fmt` 的清单拆文件：`ss.go`、`ssr.go`、`vmess.go`、`vless.go`、`trojan.go`、`hysteria2.go`、`tuic.go`、`anytls.go`、`socks.go`、`clash_yaml.go`、`singbox_json.go`、`subscription.go`。每条链接解析独立返回结果或错误，批量导入汇总“成功 N / 失败 M + 原因”。
- 节点名称冲突：订阅里允许重名；策略内正则按显示名匹配；编译时生成唯一内核名（`name` 或 `name #2` 等），维护 `nodeID ↔ kernelName` 映射。组内节点列表在 IR 中已是具体节点集合，因此编译产物不依赖内核的 filter。规则只引用组名（由编译器分配命名空间，避免与节点名、`DIRECT`/`REJECT` 等保留名冲突）。

### 3.2 策略（Strategy）

```jsonc
{
  "id": "builtin:rule",             // 内置：builtin:global / builtin:rule / builtin:direct
  "name": "规则",
  "builtin": true,
  "basedOn": null,                  // 自定义策略的来源
  "groups": [
    {
      "id": "g_auto",
      "name": "自动选择",
      "source": {
        "includeRegex": [".*"],     // 任一命中即可（OR）
        "excludeRegex": ["过期|剩余|官网"],
        "subscriptionIds": [],      // 空 = 全部订阅 + 手动节点
        "protocols": [],            // 空 = 全部协议
        "nodeIds": []               // 手动补充/固定
      },
      "mode": "url-test",           // select | url-test | fallback | load-balance
      "options": {
        "url": "https://www.gstatic.com/generate_204",
        "intervalSec": 300,
        "toleranceMs": 50,
        "timeoutMs": 5000
      },
      "defaultNodeId": null         // select 组的初始选中
    }
  ],
  "rules": [
    {
      "id": "r_1",
      "enabled": true,
      "match": { "type": "ip_cidr", "values": ["10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"] },
      "action": { "type": "direct" }
    },
    {
      "id": "r_2",
      "enabled": true,
      "match": { "type": "geosite", "value": "cn" },
      "action": { "type": "direct" }
    },
    {
      "id": "r_3",
      "enabled": true,
      "match": { "type": "domain_suffix", "values": ["example.com"] },
      "action": { "type": "proxy", "groupId": "g_auto" }
    }
  ],
  "final": { "type": "proxy", "groupId": "g_auto" }   // 或 { "type": "direct" }
}
```

条件（`match`）统一类型：

| 类型 | 值 | mihomo 编译 | sing-box 编译 | 备注 |
| --- | --- | --- | --- | --- |
| `domain` | 域名数组 | `DOMAIN,x` | `domain` | 精确匹配 |
| `domain_suffix` | 后缀数组 | `DOMAIN-SUFFIX,x` | `domain_suffix` | 含本域及子域 |
| `domain_keyword` | 关键词数组 | `DOMAIN-KEYWORD,x` | `domain_keyword` | |
| `domain_regex` | 正则数组 | `DOMAIN-REGEX,x` | `domain_regex` | 正则语法需限制在两端共同子集（RE2 风格），校验时提示 |
| `domain_wildcard` | 通配符数组 | `DOMAIN-WILDCARD,x` | `domain_regex`（等价锚定正则） | `*` 任意多个字符、`?` 单个字符，小写匹配 |
| `ip_suffix` | IP 前缀数组 | `IP-CIDR,x`（按段换算 CIDR） | `ip_cidr` | `172.16.0.*` 匹配 172.16.0.0/24，仅支持末尾 `*` |
| `ip_wildcard` | IP 通配符数组 | `IP-CIDR,x` 集合（展开为 CIDR） | `ip_cidr` 集合 | 每段可为 `*`、数字或范围 `100-150`，如 `192.168.48-55.*` |
| `ip_cidr` | CIDR 数组 | `IP-CIDR,x,no-resolve` 可选 | `ip_cidr` | DOMAIN 输入需解析 IP 后才匹配；sing-box 无 `no-resolve` 开关，由内核按需解析 |
| `port` / `port_range` | 端口 | `DST-PORT,x` | `port` / `port_range` | |
| `network` | tcp/udp | `NETWORK,x` | `network` | |
| `geoip` | 国家代码 | `GEOIP,CN` | rule_set geoip-xx | 依赖资源 |
| `geosite` | 分类名 | `GEOSITE,cn` | rule_set geosite-cn | 依赖资源；sing-box 需 `.srs` |
| `process_name` | 进程名数组 | `PROCESS-NAME,x` | `process_name` | 桌面端；P1 |
| `logical` | `{op: and/or/not, rules: [match...]}` | `AND,((...),(...))` / `OR` / `NOT` | `logical{type,mode,rules,invert}` | P1 启用，模型先支持 |
| `rule_set` | 规则集 ID | `RULE-SET,name` | `rule_set` | P1 自定义规则集 |

动作（`action`）：`{type:"proxy", groupId}`、`{type:"direct"}`、`{type:"reject"}`。默认出口只允许 `proxy` / `direct`。

内置策略定义（数据，不是代码分支）：

- `builtin:global`：组 `全部节点`（`select`，includeRegex `.*`）；无规则；final → `全部节点`。
- `builtin:rule`：组 `代理`（`select`，全部节点）、`自动选择`（`url-test`，全部节点）、`故障转移`（`fallback`，全部节点）；规则模板：私有 IP 直连、`geosite:cn` 直连、`geoip:cn` 直连、其余 final → `自动选择`（具体模板在实现时固化为一组可编辑规则，并配 `geosite`/`geoip` 数据）。
- `builtin:direct`：无组；无规则；final → 直连。

### 3.3 其它实体

- `Subscription{id, name, url, enabled, fetchedAt, userAgent, useProxy, etag, lastModified, info{upload, download, total, expire}, nodeCount}`
- `StrategyState{strategyId, groupSelections: map[groupId]nodeId}`（选中节点按策略隔离，切换策略不串）
- `NodeTestResult{nodeId, kind: delay|tcping|speed, value, error, testedAt}`（每节点每类保留最新结果）
- `Settings{ports, systemProxy, kernel, dnsPreset, testUrls, language, tray...}`
- `ActiveState{strategyId, running}`

## 4. 内核适配层

### 4.1 接口

```go
type Kernel interface {
    Name() string
    Capabilities() Capabilities           // 支持的条件类型、组模式、功能
    Validate(cfg []byte) error            // 内核原生校验（不启动）
    Start(ctx context.Context, cfg []byte, opts RunOptions) error
    Stop()
    Reload(ctx context.Context, cfg []byte) error   // 热加载；失败保持旧配置

    Proxies() ([]ProxyInfo, error)        // 节点/组及当前选择、延迟历史
    SelectNode(group, node string) error  // 切换 select 组
    DelayTest(nodeOrGroup, url string, timeout time.Duration) (int, error)
    Rules() ([]RuleInfo, error)
    Connections() ([]Connection, error)   // P1
    Traffic(ctx) (<-chan Traffic, error)  // 实时上下行
    Logs(ctx) (<-chan LogEntry, error)
}
type Capabilities struct {
    GroupModes  map[string]bool           // mihomo: 全部；sing-box: select/url-test
    Conditions  map[string]bool
    ProbeInbound bool                     // 是否支持独立探针入站绑定隐藏组
}
```

### 4.2 mihomo 适配器（首批）

- **内嵌启动**：设置 mihomo 的 home 目录到应用数据目录 → `hub.Parse(configBytes)` 加载配置（mihomo 官方入口见 `cores/mihomo/hub/hub.go`、`hub/executor/executor.go`）；需要控制面时在回环地址上以随机端口 + 随机 secret 启动其 route server（`route.ReCreateServer`），客户端用 HTTP 客户端访问 `/proxies`、`/proxies/{name}/delay`、`/connections`、`/traffic`、`/dns/query`。启用 `route.SetEmbedMode(true)` 避免外部修改配置（节点切换、延迟测试仍可用）。
- **热切换策略**：预先编译并 `Validate` 新配置 → 写入临时文件/字节 → `executor.ApplyConfig`（mihomo 支持运行中更新 proxies/rules/listeners）→ 成功后更新 last-known-good 与持久化；失败则保留旧配置并把错误结构返回界面。若某些改动无法热更新，降级为“重启内核”并保持系统代理指向不中断。
- **延迟测试**：`GET /proxies/{name}/delay?url=...&timeout=...`（任意节点可测，不依赖组）。
- **组选择**：`PUT /proxies/{group}` 切换 select 节点；url-test/fallback 由内核自动选，界面通过 `/proxies/{group}` 的 `now`/`history` 读取。
- **探头（测速）**：编译器在运行时配置中固定注入：
  - 隐藏 select 组 `__skate_probe__`，包含全部启用节点（不出现在策略编辑与规则测试中）；
  - 专用监听器（如混合端口，仅回环），`proxy: __skate_probe__`（mihomo `listeners[].proxy`）；
  - 正常流量不经过它；测速时通过 API 选中目标节点，再经该端口发起下载；结束后恢复。
- **单例限制**：mihomo 全局单例，同一进程只有一个运行实例；探针复用它。代理未启动时做测活/测速，则启动一个“探针运行态”（无系统代理、无用户端口对外、仅回环 + 隐藏组），测试完释放。
- **TUN 与提权**：TUN 入站由编译器按 `tunMode` 注入。macOS 非 root 进程无法创建 utun，因此 TUN 启用时通过 `internal/kernelhost` 启动 root 辅助进程运行内核，应用仍经 Clash API 控制；运行中切换后端失败会恢复旧运行时（见 [06-kernels.md](06-kernels.md)）。
- **多内核**：sing-box 适配器遵循同一接口。sing-box 只有 `select` / `url-test` 两种组模式：`fallback` 降级为 `urltest`（启动日志给出提示），`load-balance` 在编译期给出可读错误；`geosite`/`geoip` 条件编译为 `rule_set`，由内置地理数据离线生成 `.srs`（见 [06-kernels.md](06-kernels.md)）。sing-box 的探针用一个独立入站 + `route.rules`（`inbound: [probe] → 隐藏 selector`）实现同样效果。

### 4.3 编译流程（compiler）

```
compile(strategy, nodes, settings, kernelCapabilities):
  1. 校验 strategy（字段、引用、空条件、组名）
  2. 解析每个组：按 source 过滤节点（正则匹配显示名；包含/排除；订阅/协议/手动），保持稳定顺序
     - 空组 → 错误（指出组名与原因）
  3. 名字分配：nodeID → kernelName（唯一、避开保留名与组名）；每组分配内部组名
  4. 检查 capability：规则条件、组模式是否被目标内核支持，不支持 → 带规则序号的错误/警告
  5. 生成 IR：proxies/outbounds、groups（具体成员列表）、rules（按序）、final
  6. 注入运行态配置：DNS、入站（主混合端口 + 探针端口）、控制器、TUN/系统代理相关项、流量/日志
  7. 序列化：mihomo YAML / sing-box JSON
  8. 内核原生校验 Validate；错误映射回源项（规则 id / 组 id / 节点 id）
  9. 产物保存为 last-good + 调试视图（带时间戳与编译摘要）
```

注意点：

- 规则语义差异必须有**一致性测试**：同一组规范规则在 mihomo 内核实测与规则引擎结果一致（尤其 `domain_suffix`、`ip_cidr` 的解析时机、reject 行为）。sing-box 接入时同样补一套。
- `domain_suffix` 等值的规范化：去除前后空格、统一小写、去前导点；`ip_cidr` 校验合法性；`port` 0–65535。
- 订阅里节点名可能包含逗号、换行、超长字符：kernelName 清洗后保证 YAML/JSON 与规则文本安全。
- 选中节点持久化：切换策略后，把 `StrategyState.groupSelections` 中该策略的 select 组选择在新配置启动后通过 API 重新设置。

### 4.4 依赖与许可

- 仓库 AGPL-3.0；内嵌 mihomo（GPL-3.0）整体按 AGPL-3.0 分发符合 AGPL 第 13 条。保留版权声明与源码获取方式。
- 内核升级随应用版本走；适配层依赖内核公开包（`hub`、`option`、`route` 等），升级时以一致性测试兜底。

## 5. 资源管理（geosite / geoip / rule-set）

- 应用数据目录下 `assets/` 保存地理数据与规则集，编译器与规则引擎引用同一份文件，保证测试与运行一致。
- MVP 内置一份常用资源（保证离线可用）：mihomo 需要的 `geosite.dat` / `geoip.dat`（或 mmdb）；sing-box 需要的 `.srs`（接入 sing-box 时生成/下载）。记录来源、版本、校验和。
- 更新：P1 提供手动/定时更新入口；下载失败保留旧版本。
- 规则引擎读取与 mihomo 相同格式的数据（见下节）；若个别数据格式解析困难，先只支持规则测试所用的子集并在文档标注。

## 6. 规则测试引擎

目标：在**当前策略（或编辑中的草稿）**下，对输入目标展示完整规则链与出口。内核不提供匹配 API，因此在客户端实现求值器；规则引擎与编译器共享同一规范模型，保证“测的就是跑的”。

### 6.1 输入标准化

```
input: "https://foo.example.com:8443/path?q=1" | "example.com" | "1.2.3.4" | "[::1]:443" | "host:port"
→ MatchInput{ Host, IP, Port, Network, SourceIP?, ProcessName? }
```

- 网址：解析 host/port（缺省 443/80），忽略路径查询；
- 裸域名 vs IP 自动判断（`net.ParseIP`）；
- 端口可选，不填时 IP 规则/端口规则按“未知”处理并标注；域名的 IP 解析：
  - 默认不解析；提供“解析域名”选项（使用策略/设置中的 DNS 解析器，记录 A/AAAA 结果与耗时）；
  - 未解析时，依赖 IP 的规则标记为“跳过（缺少 IP）”，而不是误报未命中；
  - 解析失败展示原因。

### 6.2 求值过程

1. 遍历 `strategy.rules`（仅启用的）：
   - 规则条件求值：域名类直接匹配 host；IP 类需要 IP（有则匹配，无则标记 skipped）；端口/网络类在已知时匹配；逻辑组合递归；
   - 记录每一步结果：`{index, ruleId, summary, status: match|miss|skipped, detail}`；
   - 第一条 `match` 生效，停止（与内核“首个命中”一致）。
2. 若均未命中：使用 `final`。
3. 出口解析（Group Resolution）：
   - `direct` → 直连；`reject` → 拒绝；
   - `proxy(group)`：
     - 组模式 `select`：取该策略下该组选中的节点（持久化状态或内核 `now`）；没有选中则给默认（第一个节点）并标注“未手动选择，默认使用 X”；
     - `url-test`：运行中时从内核读取组当前最优/延迟历史；离线时展示“运行时按延迟自动选择”+ 候选列表（带最近延迟测试结果）；
     - `fallback`：运行中读取内核当前选中（首个可用）；离线时展示顺序候选；
     - `load-balance`：展示“按负载均衡分发”+ 候选集合。
   - 输出：`RuleChain + Action + GroupResolution + Exit(Node | DIRECT | REJECT)`。
   - 若组为空：明确显示“该代理组当前没有节点（不会生效）”，并与编译校验一致。

### 6.3 与内核语义对齐

- 规则引擎是独立包 `internal/ruleengine`，其条件实现严格对照 mihomo 规则包语义（必要时在测试里引入 mihomo 的 `rules` 包做对照测试，只作为测试依赖，不进入正式构建路径）。
- 已知边界在界面明示：
  - 规则测试只针对 `host / ip / port / network` 维度；进程名、嗅探后的协议等未提供时显示“无法判定/跳过”；
  - 真实转发中 DNS 解析方式（fake-ip 等）与嗅探会改变 IP 匹配结果；在线实测校验（TEST-7，P2）用来闭环。
- 一致性测试：表驱动用例覆盖全部条件与边界（大小写、尾点、子域、CIDR 边界、端口段、逻辑组合、空值、非法值）；M2/M3 完成后与 mihomo 源码行为对照过一次。

### 6.4 “顺便添加规则”流程

```
测试结果 → 点击“不符合预期？添加规则”
→ 抽屉预填：
    条件类型（由输入智能建议：域名 → domain_suffix(主域名) 或 domain；IP → ip_cidr /32；host:port → 域名 + 端口组合 P1）
    值（可改）
    动作（走代理组 / 直连 / 拒绝；代理组下拉）
    插入位置（最前 / 在命中规则之前 / 最后）
→ 右侧即时预览：应用草稿后的规则测试结果（命中新规则、出口变化）
→ 保存：写回策略（内置策略提示将被修改，并提供“复制为自定义策略”快捷入口）
```

## 7. 测活与测速设计

- **tcping**：Go 直接拨号节点 `server:port`，并发池（默认 16，可调），超时可取消；不经过内核，反映“服务器端口是否可达”。
- **真实延迟**：经内核 `delay` API 并行测（默认并发 8–16），测试 URL 可配置；结果分类：成功 ms / 超时 / 内核返回错误。
- **吞吐测速**：
  - 经探针入站（绑定隐藏 `__skate_probe__` select 组）进行；每次 `SelectNode` 目标节点后通过本地回环端口下载；
  - 下载实现：`http.Client` 经该代理端口（HTTP 或 SOCKS5）请求测试 URL，限制时长（默认 10s）与字节上限（默认 25MB），统计有效字节/耗时；取消即停止并归还；
  - 结果记录 Mbps、已下载字节、测试时长、时间；测试 URL 默认值可配置；
  - 默认串行；并发测速需要多个隐藏组/入站，放 P1。
- **运行态选择**：代理运行中直接使用当前内核（探针组已注入）；未运行时启动“探针运行态”，仅编译节点 + 隐藏探针组 + 探针入站 + 控制器，不修改系统代理，结束后停止。
- **结果存储与展示**：`NodeTestResult` 按节点保留最新值；列表按延迟/速度排序，状态徽标区分“未测 / 可用 / 超时 / 不可用”，并展示测试时间。

## 8. 订阅与节点导入

- 拉取：`net/http` 带可配置 UA/超时/是否经本地代理；按内容自动识别格式：
  - JSON（sing-box）→ Clash YAML（有 `proxies:`）→ base64 解码后再判 → 逐行分享链接。
- 单个节点解析失败不阻塞整批，返回错误行与原因。
- 指纹去重与增量合并；被删除节点：标记为“已不在订阅中”或直接移除（保留用户状态需确认，MVP 采用“移除并清理组内引用状态”，在预览中说明）。
- 订阅流量与到期：解析响应头 `subscription-userinfo: upload=...; download=...; total=...; expire=...`。

## 9. 运行态与平台能力

- 端口：主混合端口默认从常用端口开始探测可用端口；探针端口单独自动分配（仅回环）；控制器端口自动分配（仅回环 + secret）。
- 系统代理：macOS 通过 `networksetup`（或原生网络配置 API）；启动/停止/退出时写入与恢复；保存原设置，异常退出后提供恢复。Windows/Linux 在 P1 按平台实现。
- TUN（P1）：需要平台辅助服务/权限授权；与系统代理互斥关系在界面说明。先评估 mygo 的 native modules 封装系统调用/辅助工具的可行性。
- 日志：内核日志写入应用数据目录并可在设置页查看最近日志（脱敏）。
- 单实例与托盘（P1）：mygo 自带 single instance 与 tray 能力。

## 10. 前端架构与界面设计

### 10.1 页面与路由

- **总览**：状态卡（开关、状态、当前策略切换 pill）、出口链卡片（策略 → 组 → 节点）、实时流量小图、快捷规则测试入口、最近错误。
- **节点**：订阅分组列表（组头：流量/到期/刷新/启停）；节点列表（名称、协议、地址、延迟/速度徽标、启用）；工具栏：搜索、筛选、导入、测活、测速、取消；批量选择。
- **策略**：策略列表卡片（内置/自定义标记、启用状态、编辑/复制/恢复默认/删除）；策略编辑器：
  - 顶部：策略名、启用按钮、校验状态条；
  - Tab「代理组」：组卡片列表（组内节点实时预览、模式说明、参数表单）；
  - Tab「路由规则」：可拖拽排序的规则句子列表（启用开关、动作徽标、序号）、新增规则按钮、最终出口行（固定末尾）；
  - 常驻规则测试条（在编辑器内或右侧面板）：“输入域名、IP 或网址试试”，展示规则链与出口，结果里提供“添加规则”入口。
- **设置**：基础（端口、系统代理、开机自启、托盘）、内核（版本、日志）、DNS（预设/高级折叠）、外观与语言、数据（导出/导入/重置）。

### 10.2 视觉与交互规范

- **设计目标**：安静、清晰、有层次；强调单一：用颜色语义区分动作（代理 = 强调色、直连 = 中性绿/灰、拒绝 = 红），不使用大面积渐变与装饰。
- **设计令牌**（详情在实现时落成 CSS 变量，适配明暗）：
  - 背景三级（窗口/面板/卡片），边框 1px 低对比，圆角 10–14px；
  - 字体：系统 UI 字体，正文 13–14px，标题 15–18px，数字等宽（延迟/流量）；
  - 间距 4px 栅格；
  - 动效 120–180ms ease-out，仅用于状态变化、面板出现、规则移动；遵守 `prefers-reduced-motion`；
  - 暗色为主题一等公民（跟随系统，可手动覆盖）。
- **产品即手册的具体做法**：
  - 每个模式/条件类型配一行说明（例如 `domain_suffix`：“匹配这个域名以及它的所有子域名”）；
  - 规则测试每条结果行都解释“为什么命中/跳过”；
  - 校验错误直接显示在对应组/规则卡片内并提供快捷修复；
  - 空状态给出下一步按钮（“还没有节点？导入订阅”）。
- **性能**：节点/规则列表虚拟化；批量测试用事件流增量更新行；搜索输入防抖；页面切换不做全量重渲染。

### 10.3 状态与 IPC

- Go 绑定服务按领域拆分（`NodesService`、`SubscriptionsService`、`StrategiesService`、`RuleTestService`、`RuntimeService`、`ProbeService`、`SettingsService`），`mygo generate` 生成类型化 TS。
- 长任务（订阅刷新、测活/测速、内核日志/流量）用 mygo `Event[T]`/`Channel[T]` 推送进度与结果；Go 侧 goroutine 不直接碰 UI。
- 所有变更接口返回结构化结果（成功 / 校验错误列表 / 错误），前端据此展示。

## 11. 测试策略

| 层 | 测试 |
| --- | --- |
| 解析器 | 每种协议的分享链接样例（含变体、异常输入、base64/Clash/sing-box 格式）表驱动单测 |
| 策略校验/组解析 | 正则包含/排除、订阅/协议过滤、空组、重名、非法值、逻辑组合 |
| 编译器 | golden 测试：策略 → mihomo YAML（再解析回结构比对关键字段），名字映射、规则顺序、final、注入项；能力不支持时报错信息 |
| 规则引擎 | 条件语义表驱动；与 mihomo 内核规则求值的一致性测试（测试依赖或真实内核运行时的样本请求） |
| 测活/测速 | 本地测试服务器模拟节点/下载端点；并发、超时、取消 |
| 内核适配 | 集成测试：内嵌 mihomo 用本地 mixed 端口 + 测试 HTTP 服务验证延迟/选择/热更新/回退；失败回退用例 |
| UI | 关键流程的组件测试与 `webapp-testing`/手测；界面交互按用户约定由用户验证 |

## 12. 目录结构建议

```
skate/
├── main.go                    # mygo 入口：绑定服务、创建窗口/托盘
├── internal/
│   ├── app/                   # 服务层（绑定给前端）
│   ├── model/                 # Node / Strategy / Group / Rule / Settings / TestResult
│   ├── store/                 # SQLite + 迁移
│   ├── node/                  # 规范化与分享链接/配置解析
│   ├── subscription/          # 拉取、识别、增量合并
│   ├── strategy/              # 校验、组解析、内置策略模板
│   ├── compiler/              # IR 与 mihomo/sing-box 编译
│   ├── ruleengine/            # 规则求值、组解析、测试结果
│   ├── assets/                # geosite/geoip/rule-set 管理
│   ├── core/                  # Kernel 接口；core/mihomo；core/singbox
│   ├── probe/                 # tcping / delay / speed 编排
│   └── sysproxy/              # 系统代理（按平台）
├── src/                       # 前端（React + TS）
│   ├── pages/  components/  stores/  lib/
│   └── mygo.ts                # 生成
└── docs/
```
