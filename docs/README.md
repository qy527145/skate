# skate 设计文档

skate 是一个跨平台代理客户端：只做客户端层（界面、节点与订阅管理、策略模型、规则测试、内核编排），代理内核复用 mihomo、sing-box、Xray 等成熟项目。

本目录文档顺序：

| 文档 | 内容 |
| --- | --- |
| [01-reference-analysis.md](01-reference-analysis.md) | 参考客户端与内核的源码分析，能借鉴什么、要避开什么 |
| [02-requirements.md](02-requirements.md) | 产品定义与核心需求（含范围、优先级、验收标准） |
| [03-architecture.md](03-architecture.md) | 技术架构、数据模型、内核适配、规则测试、界面设计 |
| [04-roadmap.md](04-roadmap.md) | 里程碑、开发计划、测试策略与风险 |
| [05-release-checklist.md](05-release-checklist.md) | 发布前用户操作验收清单（含 M6 sing-box 补充项） |
| [06-kernels.md](06-kernels.md) | 双内核适配结构、sing-box 能力矩阵、DNS 差异与构建标记 |

阅读顺序建议：需求方读 02 → 01 → 04；实现方读 03 为主线，其余作为背景。
