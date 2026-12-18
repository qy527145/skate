#!/usr/bin/env bun
// Runs the mygo CLI with the build tag sing-box needs for its Clash API.
// GOFLAGS is inherited by the Go toolchain that mygo invokes.
import { spawn } from "node:child_process";
import { binaryPath } from "mygo-cli";

let flags = process.env.GOFLAGS ?? "";
if (!/\bwith_clash_api\b/.test(flags)) {
  const match = flags.match(/-tags=([^\s]+)/);
  if (match) {
    flags = flags.replace(match[0], `-tags=${match[1]},with_clash_api`);
  } else {
    flags = `${flags} -tags=with_clash_api`.trim();
  }
}

const child = spawn(binaryPath(), process.argv.slice(2), {
  stdio: "inherit",
  env: { ...process.env, GOFLAGS: flags },
});
child.on("error", (err) => {
  console.error(err);
  process.exit(1);
});
child.on("exit", (code, signal) => {
  if (signal) process.kill(process.pid, signal);
  process.exit(code ?? 0);
});
