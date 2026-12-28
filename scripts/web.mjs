#!/usr/bin/env bun
// Build and run the headless web host (`skate serve`).
//
//   bun run web:dev                 # Go API server + Vite dev server (proxy /api)
//   bun run web:build               # build frontend into embed + server binary for host
//   bun run web:build -- -platform linux/amd64
//   bun run web:serve -- --listen 0.0.0.0:8080
import { spawn, spawnSync } from "node:child_process";
import { cpSync, existsSync, mkdirSync, readdirSync, rmSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { SINGBOX_BASE_TAGS, SINGBOX_CGO_TAGS, mergeTags, platformArg } from "./singbox-tags.mjs";

const root = join(dirname(fileURLToPath(import.meta.url)), "..");
process.chdir(root);

function hostPlatform() {
  const archMap = { x64: "amd64", arm64: "arm64", ia32: "386" };
  const osMap = { darwin: "darwin", win32: "windows", linux: "linux" };
  return `${osMap[process.platform] ?? process.platform}/${archMap[process.arch] ?? process.arch}`;
}

function goEnv(target) {
  const [goos, goarch] = target.split("/");
  let cgo = process.env.CGO_ENABLED;
  if (cgo === undefined || cgo === "") cgo = goos === "darwin" ? "1" : "0";
  const tags = [
    ...SINGBOX_BASE_TAGS,
    ...(goos === "darwin" && cgo !== "0" ? SINGBOX_CGO_TAGS : []),
  ];
  return {
    ...process.env,
    GOOS: goos,
    GOARCH: goarch,
    CGO_ENABLED: cgo,
    GOFLAGS: mergeTags(process.env.GOFLAGS ?? "", tags),
  };
}

function binaryName(target) {
  const name = `skate-web-${target.replace("/", "-")}`;
  return target.startsWith("windows/") ? `${name}.exe` : name;
}

function copyFrontend() {
  const dist = join(root, "dist");
  if (!existsSync(join(dist, "index.html"))) {
    console.error("dist/index.html 不存在，请先构建前端");
    process.exit(1);
  }
  const dest = join(root, "internal/webui/assets");
  mkdirSync(dest, { recursive: true });
  for (const entry of readdirSync(dest)) {
    if (entry === ".gitkeep") continue;
    rmSync(join(dest, entry), { recursive: true, force: true });
  }
  cpSync(dist, dest, {
    recursive: true,
    filter: (src) => !src.endsWith(".DS_Store"),
  });
}

function build(args) {
  const target = platformArg(args) || hostPlatform();
  const web = spawnSync(process.execPath, ["run", "build:web"], { stdio: "inherit" });
  if (web.status !== 0) process.exit(web.status ?? 1);
  copyFrontend();

  const outDir = join(root, "build/web");
  mkdirSync(outDir, { recursive: true });
  const out = join(outDir, binaryName(target));
  console.log(`[web] 构建服务端 ${target} -> ${out}`);
  const go = spawnSync(
    "go",
    ["build", "-trimpath", "-ldflags", "-s -w", "-o", out, "."],
    { stdio: "inherit", env: goEnv(target) },
  );
  if (go.error) {
    console.error(go.error);
    process.exit(1);
  }
  if (go.status !== 0) process.exit(go.status ?? 1);
  console.log(`[web] 完成：${out}`);
}

function dev(args) {
  const target = hostPlatform();
  const extra = args.filter((a) => !a.startsWith("-platform"));
  console.log("[web] 启动 Go 服务（127.0.0.1:8080）与 Vite（http://localhost:5173）…");
  const server = spawn(
    "go",
    ["run", ".", "serve", "--listen", "127.0.0.1:8080", ...extra],
    { stdio: "inherit", env: goEnv(target) },
  );
  const vite = spawn(process.execPath, ["run", "dev:web"], { stdio: "inherit" });
  const stop = () => {
    server.kill("SIGINT");
    vite.kill("SIGINT");
  };
  process.on("SIGINT", stop);
  process.on("SIGTERM", stop);
  vite.on("exit", (code) => {
    server.kill("SIGINT");
    process.exit(code ?? 0);
  });
  server.on("exit", (code) => {
    // The API server going away leaves the UI without a backend.
    vite.kill("SIGINT");
    process.exit(code ?? 0);
  });
}

function serve(args) {
  const target = hostPlatform();
  const bin = join(root, "build/web", binaryName(target));
  if (!existsSync(bin)) {
    console.error(`未找到 ${bin}，请先运行 bun run web:build`);
    process.exit(1);
  }
  const child = spawn(bin, ["serve", ...args], { stdio: "inherit" });
  const stop = () => child.kill("SIGTERM");
  process.on("SIGINT", stop);
  process.on("SIGTERM", stop);
  child.on("exit", (code) => process.exit(code ?? 0));
}

const [command, ...rawRest] = process.argv.slice(2);
const rest = rawRest.filter((a) => a !== "--");
switch (command) {
  case "build":
    build(rest);
    break;
  case "dev":
    dev(rest);
    break;
  case "serve":
    serve(rest);
    break;
  default:
    console.error("用法：bun scripts/web.mjs <build|dev|serve> [...args]");
    process.exit(1);
}
