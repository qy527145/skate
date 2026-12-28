#!/usr/bin/env bun
// Build and run the headless web host (`skate serve`).
//
//   bun run web:dev                 # Go API server + Vite dev server (proxy /api)
//   bun run web:build               # build frontend into embed + server binary for host
//   bun run web:build -- -platform linux/amd64
//   bun run web:build -- -platform linux/amd64,linux/arm64,linux/armv7
//   bun run web:serve -- --listen 0.0.0.0:8080
//
// Linux targets understand x86 (amd64, 386) and ARM (arm64, armv7/armv6/armv5).
import { spawn, spawnSync } from "node:child_process";
import { cpSync, existsSync, mkdirSync, readdirSync, rmSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { SINGBOX_BASE_TAGS, SINGBOX_CGO_TAGS, mergeTags, platformArg } from "./singbox-tags.mjs";

const root = join(dirname(fileURLToPath(import.meta.url)), "..");
process.chdir(root);

function hostPlatform() {
  const archMap = { x64: "amd64", arm64: "arm64", ia32: "386", arm: "armv7" };
  const osMap = { darwin: "darwin", win32: "windows", linux: "linux" };
  return `${osMap[process.platform] ?? process.platform}/${archMap[process.arch] ?? process.arch}`;
}

// parseTarget accepts os/arch plus Linux ARM variants:
//   linux/arm64, linux/armv7, linux/armv6, linux/armv5, linux/arm/7, linux/arm
function parseTarget(raw) {
  const value = (raw || hostPlatform()).trim();
  const armSlash = value.match(/^linux\/arm\/([567])$/);
  if (armSlash) {
    return { goos: "linux", goarch: "arm", goarm: armSlash[1], label: `linux-armv${armSlash[1]}` };
  }
  const armV = value.match(/^linux\/armv([567])$/);
  if (armV) {
    return { goos: "linux", goarch: "arm", goarm: armV[1], label: `linux-armv${armV[1]}` };
  }
  if (value === "linux/arm") {
    return { goos: "linux", goarch: "arm", goarm: "7", label: "linux-armv7" };
  }
  const [goos, goarch] = value.split("/");
  if (!goos || !goarch) {
    throw new Error(`无效的目标平台：${value}（示例：linux/amd64、linux/arm64、linux/armv7）`);
  }
  return { goos, goarch, goarm: "", label: `${goos}-${goarch}` };
}

function goEnv(target) {
  let cgo = process.env.CGO_ENABLED;
  if (cgo === undefined || cgo === "") cgo = target.goos === "darwin" ? "1" : "0";
  const tags = [
    ...SINGBOX_BASE_TAGS,
    ...(target.goos === "darwin" && cgo !== "0" ? SINGBOX_CGO_TAGS : []),
    // Leave out the mygo desktop shell (and its purego/libdl dependency) so
    // the server binary is self-contained and static on Linux.
    "skate_server",
  ];
  const env = {
    ...process.env,
    GOOS: target.goos,
    GOARCH: target.goarch,
    CGO_ENABLED: cgo,
    GOFLAGS: mergeTags(process.env.GOFLAGS ?? "", tags),
  };
  if (target.goarm) env.GOARM = target.goarm;
  else delete env.GOARM;
  return env;
}

function binaryName(target) {
  const name = `skate-web-${target.label}`;
  return target.goos === "windows" ? `${name}.exe` : name;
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
  const platform = platformArg(args);
  const rawTargets = platform ? platform.split(",").map((s) => s.trim()).filter(Boolean) : [hostPlatform()];
  const targets = rawTargets.map(parseTarget);
  const web = spawnSync(process.execPath, ["run", "build:web"], { stdio: "inherit" });
  if (web.status !== 0) process.exit(web.status ?? 1);
  copyFrontend();

  const outDir = join(root, "build/web");
  mkdirSync(outDir, { recursive: true });
  for (const target of targets) {
    const out = join(outDir, binaryName(target));
    const arch = target.goarch + (target.goarm ? `/v${target.goarm}` : "");
    console.log(`[web] 构建服务端 ${target.goos}/${arch} -> ${out}`);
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
}

function dev(args) {
  const target = parseTarget(hostPlatform());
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
  const target = parseTarget(hostPlatform());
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
