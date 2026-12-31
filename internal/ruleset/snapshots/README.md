# 内置在线规则集快照

这些 `.txt` 文件是 `internal/ruleset/presets.go` 中各内置在线规则集的最新内容快照，
构建时通过 `go:embed` 打进二进制，作为首次安装（尤其是断网环境）的预置内容。
安装后用户可在「规则集」页刷新或开启自动刷新，从上游 URL 获取更新的列表；
在线刷新过的条目在版本升级时不会被快照覆盖。

格式：每行一条已归一化的规则条目（`+.example.com`、`keyword:xxx`、`re:...`、CIDR 等），
由解析器从上游原始格式（Mihomo YAML、Clash、gfwlist、AutoProxy 等）转换而来。

更新快照（需要能访问 GitHub）：

```sh
bun run rulesets:update
```

该命令会读取内置规则集的来源 URL，重新下载解析并覆盖这里的文件。
