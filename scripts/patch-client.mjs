#!/usr/bin/env bun
// The generated client imports bind/Channel from mygo-runtime by default.
// Keep it pointing at our transport-neutral client so desktop and web share
// the same generated bindings. `mygo build` and `mygo dev` regenerate
// src/mygo.ts before running buildCommand/devCommand, so the build commands
// must run this first: otherwise the desktop page talks to the bridge with
// mygo-runtime's bind and passes our own Channel instances, which the Go side
// rejects ("invalid argument 1: not a Channel").
import { existsSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

export function patchGeneratedClient() {
  const file = join(dirname(fileURLToPath(import.meta.url)), "..", "src", "mygo.ts");
  if (!existsSync(file)) return;
  const src = readFileSync(file, "utf8");
  const fixed = src.replace(
    'import { bind, type Channel } from "mygo-runtime";',
    'import { bind, type Channel } from "./lib/rpc";',
  );
  if (fixed !== src) writeFileSync(file, fixed);
}

if (import.meta.main) {
  patchGeneratedClient();
}
