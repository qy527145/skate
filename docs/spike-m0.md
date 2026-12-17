# M0 技术验证报告：内嵌 mihomo

日期：2026-12-17
结论：**内嵌方案可行，按计划采用 mihomo 内嵌作为首个内核。**

## 验证项与结果

| 验证项 | 方法 | 结果 |
| --- | --- | --- |
| `CGO_ENABLED=0` 构建 | `go build`（`github.com/metacubex/mihomo v1.19.35`） | macOS/arm64 通过；`GOOS=windows GOARCH=amd64`、`GOOS=linux GOARCH=amd64` 交叉编译均通过 |
| 二进制体积 | 极简 main vs 引入 `hub` 的 main（`-s -w`） | 1.5 MB → 19 MB；完整 app（mygo + 内核）`skate.app` 可执行文件约 14 MB（测试期间未全部链接内核符号） |
| 内存增量 | 进程最大 RSS | 4.3 MB → 18.8 MB（仅 import，未启动内核） |
| 冷启动 | 测试内嵌启动到控制器就绪 | 解析 + 应用配置 + 控制器可用约 20 ms |
| 启动/停止/热更新 | `internal/core/mihomo/runtime_test.go` | 启动、经混合端口访问测试源、`/proxies/DIRECT/delay`、热更新规则生效、非法配置不破坏运行态、停止后端口关闭——全部通过 |
| 控制器 API | REST `/version`、`/proxies/{name}/delay`、`PUT /proxies/{group}` | 均可从进程内通过回环地址调用 |
| `route.SetEmbedMode(true)` | 代码确认 + 运行测试 | 禁用配置 patch/规则禁用/升级等外部修改入口，节点选择与延迟测试可用 |
| SQLite | `modernc.org/sqlite`，`CGO_ENABLED=0` | 打开、迁移、持久化、重开读取通过 |
| 前端骨架 | Vite + React + Tailwind v4 + mygo bindings | `bun run build:web` 与 `mygo build` 通过；`mygo generate` 生成 `src/mygo.ts` |

## 关键发现

1. **入口顺序**：`constant.SetHomeDir(home)` + `config.Init(home)`，随后 `config.Parse(cfg)` → `hub.ApplyConfig(cfg)`。控制器地址来自配置里的 `external-controller`（不是单独参数），启动后通过回环 HTTP API 控制；`route.SetEmbedMode(true)` 只影响外部修改配置类接口，不影响节点选择与延迟测试。
2. **热更新**：`config.Parse` 失败时不会触碰运行态，自然满足“校验失败保留旧配置”。成功则 `hub.ApplyConfig` 原地替换 proxies/rules/listeners；停止用空配置（`mixed-port: 0`）关闭监听。mihomo 包级全局单例，同进程只能一个实例，探针需复用同一实例（独立入站绑定隐藏组）。
3. **版本号**：库方式构建时 `constant.Version` 为默认值（测试显示 `1.10.0`），正式构建时可通过 ldflags 注入 mihomo 版本号。
4. **体积/内存**：内嵌增量可控（单文件 app 约十余 MB 级）；移动端与桌面端共用同一适配层。
5. **风险**：核心 panic 仍会带崩进程，适配层负责输入校验、错误返回与回退；M2 起对调用入口补充 recover。

## 后续动作

- M0 骨架已落地：`internal/app`（服务、SQLite）、`internal/core/mihomo`（内嵌运行时原型）、React 前端（总览/节点/策略/设置页骨架与明暗主题）。
- 进入 M1：节点模型、分享链接/订阅解析、节点列表与导入界面。
