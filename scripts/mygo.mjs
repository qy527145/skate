#!/usr/bin/env bun
// Runs the mygo CLI with the build tags and CGO setting needed by the embedded
// sing-box core.
import { spawn } from "node:child_process";
import { binaryPath } from "mygo-cli";
import {
  SINGBOX_BASE_TAGS,
  SINGBOX_CGO_TAGS,
  mergeTags,
  targetsDarwin,
} from "./singbox-tags.mjs";

const args = process.argv.slice(2);
const darwin = targetsDarwin(args);
let cgo = process.env.CGO_ENABLED;
if (cgo === undefined || cgo === "") {
  // Naive outbound needs CGO on macOS; other targets stay pure Go by default.
  cgo = darwin ? "1" : "0";
}
const tags = [...SINGBOX_BASE_TAGS, ...(darwin && cgo !== "0" ? SINGBOX_CGO_TAGS : [])];
const flags = mergeTags(process.env.GOFLAGS ?? "", tags);

const child = spawn(binaryPath(), args, {
  stdio: "inherit",
  env: { ...process.env, GOFLAGS: flags, CGO_ENABLED: cgo },
});
child.on("error", (err) => {
  console.error(err);
  process.exit(1);
});
child.on("exit", (code, signal) => {
  if (signal) process.kill(process.pid, signal);
  process.exit(code ?? 0);
});
