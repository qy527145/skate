# 发版与自动更新

## 产物

每个 `v*` tag 触发 `.github/workflows/release.yml`，在 GitHub Actions 上构建两个平台：

| 平台 | 安装包 | 自更新文件 |
| --- | --- | --- |
| macOS（Apple Silicon） | `skate-<version>-arm64.dmg` | `skate-<version>-darwin-arm64.tar.gz`、`update-darwin-arm64.json`、增量包 `*.delta` |
| Windows（x64） | `skate-<version>-setup-<arch>.exe` | `skate-<version>-windows-amd64.tar.gz`、`update-windows-amd64.json`、增量包 `*.delta` |

Linux 尚未实测，流水线暂不构建。

`mygo build` 用 `updates.publicKey` 对应的私钥给归档签名，并把每个平台的清单写成
`update-<target>.json`。应用只会安装签名与内置公钥匹配的包。

## 签名密钥

- 生成：`bun x mygo keygen`，默认写到
  `~/Library/Application Support/mygo/update-keys/`（`mygo-update.key` 是私钥，
  `mygo-update.pub` 是公钥）。
- 公钥：把 `mygo-update.pub` 的内容填进 `mygo.config.ts` 的
  `updates.publicKey`（已配置，不要随意更换）。
- 私钥：**只放在**仓库 secret `MYGO_UPDATER_PRIVATE_KEY`，或本地构建时的同名环境
  变量：

  ```bash
  gh secret set MYGO_UPDATER_PRIVATE_KEY \
    < "$HOME/Library/Application Support/mygo/update-keys/mygo-update.key"

  # 本地打带签名的更新包
  MYGO_UPDATER_PRIVATE_KEY="$(cat "$HOME/Library/Application Support/mygo/update-keys/mygo-update.key")" \
    bun run build
  ```

- **私钥丢了就无法再给已安装的版本发更新**（已安装的应用只认这把公钥），请把
  `mygo-update.key` 另行备份。轮换密钥意味着用户必须手动安装一次新版本。

## 更新检查与加速

- 应用启动约 1.5 秒后请求
  `https://github.com/qy527145/skate/releases/latest/download/update-<target>.json`；
  `releases/latest` 永远指向最新的正式 Release，所以**每个 Release 都要带上两个
  平台的清单和归档**，否则对应平台查不到更新。
- 检查与下载都经过 `internal/app/githubaccel.go` 的 RoundTripper：对 `github.com`
  与 `api.github.com` 的 GET 同时请求官方地址与 gh-proxy / ghproxy / ghfast，第一个
  非错误响应胜出，其余立即取消。加速站返回的是文件本身（不是 302 到
  `release-assets.githubusercontent.com`），因此不受该 CDN 是否可达影响。
- 更新清单由 `internal/app/updatesource.go` 获取：`releases/latest/download` 返回
  404 或无效内容时，会通过 GitHub API 查找最新 tag，再按
  `releases/download/<tag>/update-<target>.json` 取清单；两者都失败时错误信息会同时
  带上两个原因。系统代理若指向 skate 自己的混合端口，更新请求会绕过它直连（或走
  加速站），避免更新检查依赖当前策略和节点。
- 设置 → 关于里可以关闭「自动检查更新」或「GitHub 加速站」（`updateAutoCheck`、
  `updateAccel`，默认都开启）。排障时也可把 `updateAccel` 置 0 只看官方源。
- 开发构建（`bun run dev`）与安装位置不可写时 `mygo.Updater.Enabled()` 为 false，
  设置页会显示说明，不会发起检查。

## 发版步骤

1. 改版本号：`mygo.config.ts` 的 `version`、`internal/app/app.go` 的 `Version`
   （以及文档里的版本说明），三处保持一致。
2. 在 `CHANGELOG.md` 写 `## <version>` 段落：`mygo build` 会把它放进清单，
   应用更新弹窗里展示的就是这段文字。
3. 提交后打 tag 并推送：

   ```bash
   git tag -a v0.1.3 -m "v0.1.3"
   git push origin v0.1.3
   ```

4. Actions 里跑 `Release`：先校验 tag 与 `mygo.config.ts` 的版本一致，再在两个平台上
   构建；`release` job 创建 Release 并上传全部产物。手动触发时把 tag 填成
   `v0.1.3`；填 `dry-run` 只构建不发版。
5. 若仓库把默认 `GITHUB_TOKEN` 限制成只读，配一个带 `contents: write` 的 secret
   `RELEASE_TOKEN`，工作流会自动优先使用它。

## 常见问题

- **macOS 构建一直 `Job is waiting for a hosted runner to come online`，约 15 分钟后
  被取消**：GitHub 托管 macOS arm64 runner 间歇性容量不足（见
  `actions/runner-images#15291`），作业在分配到机器前就被取消，日志里没有任何步骤。
  `.github/workflows/release-rerun.yml` 会在 Release 失败后自动检查：如果失败/取消
  的作业全部是「0 步骤、未分配 runner」的获取失败，就自动重跑失败作业及其依赖（最多
  到第 8 次尝试）；有步骤执行后失败的属于真实构建错误，不会自动重试。超时仍未成功时
  在 Actions 页面手动 Re-run 即可，也可在 Actions → Release → Run workflow 用同一个
  tag 重新触发（`release` job 会覆盖已有 Release 的附件）。
- **Release 里只有安装包，没有 `update-*.json`**：构建时没有私钥。检查
  `MYGO_UPDATER_PRIVATE_KEY` 是否配置、是否与 `updates.publicKey` 匹配；工作流的
  「收集产物」步骤会因此直接失败。
- **检查更新超时**：先确认 `github.com` 与所用加速站可达；应用会并发尝试，单个源
  慢不会拖住整次检查（响应头超过 30 秒才判失败）。
- **增量包**：`mygo build` 会从上一个 Release 的清单下载历史归档做 bsdiff；第一个
  版本没有历史归档，不生成增量包，属正常现象。
