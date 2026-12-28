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
import { cpSync, existsSync, mkdirSync, readdirSync, rmSync, statSync } from "node:fs";
import { createConnection } from "node:net";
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

function devListen(extra) {
  for (let i = 0; i < extra.length; i++) {
    if (extra[i] === "--listen" && extra[i + 1]) return extra[i + 1];
    if (extra[i].startsWith("--listen=")) return extra[i].slice("--listen=".length);
  }
  return process.env.SKATE_WEB_LISTEN || "127.0.0.1:8080";
}

function connectHostPort(listen) {
  const idx = listen.lastIndexOf(":");
  let host = idx >= 0 ? listen.slice(0, idx) : listen;
  const port = Number(idx >= 0 ? listen.slice(idx + 1) : "8080");
  if (!host || host === "0.0.0.0" || host === "[::]") host = "127.0.0.1";
  if (host === "::" || host === "[::1]") host = "::1";
  return { host, port: Number.isInteger(port) ? port : 8080 };
}

function killTree(child, signal = "SIGTERM") {
  if (!child || child.exitCode !== null) return;
  try {
    // A detached child leads its own process group; kill go run's compiled
    // binary together with it.
    if (process.platform !== "win32" && child.pid) process.kill(-child.pid, signal);
    else child.kill(signal);
  } catch {
    try {
      child.kill(signal);
    } catch {
      // Already gone.
    }
  }
}

function portOpen(host, port) {
  return new Promise((resolve) => {
    const sock = createConnection({ host, port });
    let done = false;
    const finish = (ok) => {
      if (done) return;
      done = true;
      sock.destroy();
      resolve(ok);
    };
    sock.setTimeout(400);
    sock.once("connect", () => finish(true));
    sock.once("error", () => finish(false));
    sock.once("timeout", () => finish(false));
  });
}

function waitForPort(host, port, timeoutMs, proc) {
  const deadline = Date.now() + timeoutMs;
  return new Promise((resolve, reject) => {
    const attempt = () => {
      if (proc.exitCode !== null) {
        reject(new Error(`后端进程已退出（code ${proc.exitCode}）`));
        return;
      }
      if (Date.now() > deadline) {
        reject(new Error(`等待后端启动超时（${host}:${port}）`));
        return;
      }
      const sock = createConnection({ host, port });
      let settled = false;
      const retry = () => {
        sock.destroy();
        if (settled) return;
        settled = true;
        setTimeout(attempt, 250);
      };
      sock.setTimeout(500);
      sock.once("connect", () => {
        if (settled) return;
        settled = true;
        sock.end();
        resolve();
      });
      sock.once("error", retry);
      sock.once("timeout", retry);
    };
    attempt();
  });
}

// latestGoMtime returns the newest modification time among Go sources and
// module files, so web:dev can reuse its compiled backend when nothing
// backend-side changed (linking the embedded kernels takes ~15s).
function latestGoMtime() {
  let newest = 0;
  const skip = new Set([".git", "node_modules", "build", ".mygo", "dist", "docs", ".agents", "resources"]);
  const visitFile = (file) => {
    try {
      const t = statSync(file).mtimeMs;
      if (t > newest) newest = t;
    } catch {
      // Ignore files removed while walking.
    }
  };
  for (const name of ["go.mod", "go.sum"]) visitFile(join(root, name));
  const walk = (dir) => {
    let entries;
    try {
      entries = readdirSync(dir, { withFileTypes: true });
    } catch {
      return;
    }
    for (const entry of entries) {
      if (entry.isDirectory()) {
        if (skip.has(entry.name)) continue;
        walk(join(dir, entry.name));
      } else if (entry.isFile() && entry.name.endsWith(".go")) {
        visitFile(join(dir, entry.name));
      }
    }
  };
  walk(root);
  return newest;
}

function ensureDevBackend(target) {
  const outDir = join(root, "build/web/.dev");
  mkdirSync(outDir, { recursive: true });
  const bin = join(outDir, `skate-dev-${target.label}`);
  const needsBuild = !existsSync(bin) || statSync(bin).mtimeMs < latestGoMtime();
  if (!needsBuild) {
    console.log("[web] Go 源码未变化，复用已编译的后端");
    return bin;
  }
  console.log("[web] 编译后端（首次或 Go 源码有变化，需要十几秒）…");
  const go = spawnSync("go", ["build", "-ldflags", "-s -w", "-o", bin, "."], {
    stdio: "inherit",
    env: goEnv(target),
  });
  if (go.error) {
    console.error(go.error);
    process.exit(1);
  }
  if (go.status !== 0) process.exit(go.status ?? 1);
  return bin;
}

async function dev(args) {
  const target = parseTarget(hostPlatform());
  const extra = args.filter((a) => !a.startsWith("-platform"));
  const listen = devListen(extra);
  const { host, port } = connectHostPort(listen);
  if (await portOpen(host, port)) {
    console.error(`[web] 端口 ${host}:${port} 已被占用；请先停止占用它的进程，或用 --listen 指定其他地址`);
    process.exit(1);
  }
  const backend = ensureDevBackend(target);
  console.log(`[web] 启动 Go 服务（${listen}）…`);
  const server = spawn(
    backend,
    ["serve", "--listen", "127.0.0.1:8080", ...extra],
    { stdio: "inherit", detached: process.platform !== "win32" },
  );
  let vite = null;
  let stopping = false;
  const stop = () => {
    stopping = true;
    killTree(server, "SIGINT");
    if (vite) killTree(vite, "SIGINT");
  };
  process.on("SIGINT", stop);
  process.on("SIGTERM", stop);
  server.on("exit", (code) => {
    if (stopping) return;
    // The API server going away leaves the UI without a backend.
    if (vite) killTree(vite, "SIGINT");
    process.exit(code ?? 0);
  });

  // Go compiles the embedded kernels before the API starts listening (often
  // 10-20s). Wait for it before starting Vite so the dev proxy does not log
  // ECONNREFUSED for every early /api request.
  try {
    await waitForPort(host, port, 180000, server);
    if (stopping || server.exitCode !== null) return;
    console.log("[web] 后端已就绪，启动 Vite（http://localhost:5173）…");
    vite = spawn(process.execPath, ["run", "dev:web"], { stdio: "inherit" });
    vite.on("exit", (code) => {
      stopping = true;
      killTree(server, "SIGINT");
      process.exit(code ?? 0);
    });
  } catch (err) {
    console.error(`[web] ${err.message}`);
    stopping = true;
    killTree(server, "SIGINT");
    process.exit(1);
  }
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
