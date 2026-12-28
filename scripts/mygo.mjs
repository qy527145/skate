#!/usr/bin/env bun
// Runs the mygo CLI with the build tags and CGO setting needed by the embedded
// sing-box core.
import { spawn } from "node:child_process";
import { existsSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { binaryPath } from "mygo-cli";
import {
  SINGBOX_BASE_TAGS,
  SINGBOX_CGO_TAGS,
  mergeTags,
  platformArg,
  targetsDarwin,
} from "./singbox-tags.mjs";

const args = process.argv.slice(2);

// `mygo build` 默认目标是 darwin/arm64，不随宿主系统变化；没显式指定
// -platform 时按当前操作系统补齐，让 `bun run build` 打本机平台的包。
function hostPlatform() {
  const arch = { x64: "amd64", arm64: "arm64", ia32: "386" }[process.arch] ?? process.arch;
  const os = { darwin: "darwin", win32: "windows", linux: "linux" }[process.platform] ?? process.platform;
  return `${os}/${arch}`;
}
if (args[0] === "build" && platformArg(args) === "") {
  args.push("-platform", hostPlatform());
}

const darwin = targetsDarwin(args);
let cgo = process.env.CGO_ENABLED;
if (cgo === undefined || cgo === "") {
  // Naive outbound needs CGO on macOS; other targets stay pure Go by default.
  cgo = darwin ? "1" : "0";
}
const tags = [...SINGBOX_BASE_TAGS, ...(darwin && cgo !== "0" ? SINGBOX_CGO_TAGS : [])];
let flags = mergeTags(process.env.GOFLAGS ?? "", tags);
// 每次 `mygo dev` 重启都要重新链接内嵌了 sing-box/mihomo 的大二进制，
// 去掉 DWARF/符号表后链接快一截、产物更小；需要调试时用自定义 GOFLAGS 覆盖。
if (!/(^|\s)-ldflags=/.test(flags)) {
  // 值里带空格必须把整个参数用引号包住；GOFLAGS 只有在引号位于项首时
  // 才识别为带空格参数，否则会被拆成 `-ldflags='-s` 和 `-w'`，
  // 导致 `go env GOWORK` 报 "arguments must be KEY=VALUE"。
  flags = `${flags} '-ldflags=-s -w'`;
}

const env = { ...process.env, GOFLAGS: flags, CGO_ENABLED: cgo };
const command = args[0];

// `mygo dev` 每次启动都会先编译一个临时二进制来生成 src/mygo.ts（约 15s），
// 且构建时用裸 `-ldflags` 覆盖 GOFLAGS 导致产物不带 -s -w。
// .mygo/mygo-fast 是打过补丁的 CLI：构建时补上 -s -w，并在 SKIP_DEV_GENERATE=1
// 时跳过绑定生成。绑定改动后跑 `bun run generate` 即可。
let binary = binaryPath();
if (command === "dev") {
  const fast = join(dirname(fileURLToPath(import.meta.url)), "..", ".mygo", "mygo-fast");
  if (existsSync(fast)) {
    binary = fast;
    if (env.SKIP_DEV_GENERATE === undefined) env.SKIP_DEV_GENERATE = "1";
  }
}

const child = spawn(binary, args, { stdio: "inherit", env });
child.on("error", (err) => {
  console.error(err);
  process.exit(1);
});
// The generated client imports bind/Channel from mygo-runtime by default.
// Keep it pointing at our transport-neutral client so desktop and web share
// the same generated bindings.
function patchGeneratedClient() {
  const file = join(dirname(fileURLToPath(import.meta.url)), "..", "src", "mygo.ts");
  if (!existsSync(file)) return;
  const src = readFileSync(file, "utf8");
  const fixed = src.replace(
    'import { bind, type Channel } from "mygo-runtime";',
    'import { bind, type Channel } from "./lib/rpc";',
  );
  if (fixed !== src) writeFileSync(file, fixed);
}

child.on("exit", (code, signal) => {
  if (code === 0 && command === "generate") patchGeneratedClient();
  if (signal) process.kill(process.pid, signal);
  process.exit(code ?? 0);
});
