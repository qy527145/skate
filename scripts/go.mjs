#!/usr/bin/env bun
// Runs the Go toolchain with the same full sing-box tag set as mygo builds.
import { spawn } from "node:child_process";
import { SINGBOX_BASE_TAGS, SINGBOX_CGO_TAGS, mergeTags } from "./singbox-tags.mjs";

let cgo = process.env.CGO_ENABLED;
if (cgo === undefined || cgo === "") {
  cgo = process.platform === "darwin" ? "1" : "0";
}
const tags = [
  ...SINGBOX_BASE_TAGS,
  ...(process.platform === "darwin" && cgo !== "0" ? SINGBOX_CGO_TAGS : []),
];
const flags = mergeTags(process.env.GOFLAGS ?? "", tags);

const child = spawn("go", process.argv.slice(2), {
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
