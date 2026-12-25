# 更新日志

## 0.1.1

- 修复 Windows 检查更新报 404：清单获取失败时回退到 GitHub API 定位最新 Release，并绕过 skate 自身的系统代理。
- 修复 Windows 设置页轮询时反复弹出黑框：隐藏 `certutil` 等子进程控制台窗口，并缓存 CA 证书信任状态。
- 默认代理内核切换为 sing-box，优化启停、TUN 切换与内核切换体验。
- 新增响应改写与 Python 脚本 hook，支持粘贴完整网址快速创建改写。
- 抓包排除支持按目标 IP、域名后缀与应用进程；活动连接支持按进程筛选及从单条连接添加分流。
- 订阅导入支持自动重试主流 User-Agent 并记忆成功的 UA。
- 新增 `build:win` / `build:mac` 脚本，按当前系统选择默认构建平台。

## 0.1.0

- 首个版本：mihomo / sing-box 双内核、系统代理与 TUN 模式、路由策略与规则集、订阅管理、抓包与诊断。
- 支持从 GitHub Releases 自动检查并安装签名更新，可自动使用 GitHub 加速站。
- macOS（Apple Silicon）与 Windows（x64）提供安装包与自动更新。
