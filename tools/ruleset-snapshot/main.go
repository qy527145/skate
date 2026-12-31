// Command ruleset-snapshot fetches the latest content of every built-in
// online rule set and writes normalized snapshots to internal/ruleset/snapshots.
//
// Run from the repository root: bun run rulesets:update
package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"skate/internal/ruleset"
)

const outDir = "internal/ruleset/snapshots"

func main() {
	client := &http.Client{Timeout: 120 * time.Second}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "创建快照目录失败：%v\n", err)
		os.Exit(1)
	}
	total := 0
	for _, rs := range ruleset.Builtin() {
		src := rs.Source
		if src.Type != ruleset.SourceRemote || src.URL == "" {
			continue
		}
		entries, _, err := ruleset.FetchSource(client, rs.Kind, src.Format, src.URL)
		if err != nil {
			fmt.Fprintf(os.Stderr, "拉取 %s 失败（%s）：%v\n", rs.ID, src.URL, err)
			os.Exit(1)
		}
		path := filepath.Join(outDir, ruleset.SnapshotFileName(rs.ID))
		tmp := path + ".tmp"
		if err := os.WriteFile(tmp, []byte(strings.Join(entries, "\n")+"\n"), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "写入 %s 失败：%v\n", path, err)
			os.Exit(1)
		}
		if err := os.Rename(tmp, path); err != nil {
			fmt.Fprintf(os.Stderr, "写入 %s 失败：%v\n", path, err)
			os.Exit(1)
		}
		fmt.Printf("%-30s %7d 条 -> %s\n", rs.ID, len(entries), path)
		total += len(entries)
	}
	fmt.Printf("已更新 %d 个内置规则集快照，共 %d 条\n", len(ruleset.Builtin()), total)
}
