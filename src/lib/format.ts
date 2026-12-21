import { t } from "./i18n";

export function formatBytes(n: number) {
  if (!n) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB"];
  let i = 0;
  let v = n;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v.toFixed(v >= 100 || i === 0 ? 0 : 1)} ${units[i]}`;
}

export function formatRate(bytesPerSecond: number) {
  return `${formatBytes(bytesPerSecond)}/s`;
}

export function formatMbps(mbps: number) {
  if (!Number.isFinite(mbps)) return "—";
  return `${mbps >= 100 ? mbps.toFixed(0) : mbps.toFixed(1)} Mbps`;
}

export function latencyClass(error: string | undefined, value: number | undefined) {
  if (error) return "border-danger/25 bg-danger/10 text-danger";
  if (value == null || value <= 0) return "border-line bg-panel-2 text-muted";
  if (value < 150) return "border-ok/25 bg-ok/10 text-ok";
  if (value < 400) return "border-warn/25 bg-warn/10 text-warn";
  return "border-orange-500/25 bg-orange-500/10 text-orange-500";
}

export function speedClass(error: string | undefined, value: number | undefined) {
  if (error) return "border-danger/25 bg-danger/10 text-danger";
  if (value == null || value <= 0) return "border-line bg-panel-2 text-muted";
  if (value >= 20) return "border-ok/25 bg-ok/10 text-ok";
  if (value >= 5) return "border-cyan/25 bg-cyan/10 text-cyan";
  if (value >= 1) return "border-warn/25 bg-warn/10 text-warn";
  return "border-orange-500/25 bg-orange-500/10 text-orange-500";
}

export function formatTime(unixSeconds?: number) {
  if (!unixSeconds) return "";
  return new Date(unixSeconds * 1000).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
}

// Map framework-level (English) errors from the mygo bridge to readable,
// localized messages. All UI error displays should go through errorMessage.
const FRAMEWORK_ERRORS: [RegExp, (...groups: string[]) => string][] = [
  [
    /^method (.+) is not bound$/,
    (method = "") =>
      t(
        "后端方法 {method} 未注册：当前运行的应用后端可能还是旧版本。请重启应用；开发模式下在 mygo dev 终端按 r 重新构建。",
        { method },
      ),
  ],
  [
    /^the (.+) plugin is not used:.*$/,
    (plugin = "") => t("后端未启用插件 {plugin}，请检查应用构建配置。", { plugin }),
  ],
  [/^this page is not allowed to call Go methods.*$/, () => t("当前页面没有调用后端方法的权限。")],
  [/^mygo: runtime not found.*$/, () => t("未连接到应用后端，请确认应用正在正常运行。")],
];

function localizeFrameworkError(raw: string): string {
  for (const [re, format] of FRAMEWORK_ERRORS) {
    const m = raw.match(re);
    if (m) return format(...m.slice(1));
  }
  return raw;
}

export function errorMessage(e: unknown) {
  const raw = e instanceof Error ? e.message : String(e);
  return localizeFrameworkError(raw);
}
