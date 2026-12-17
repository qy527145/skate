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
  if (error) return "bg-red-500/12 text-red-600 dark:text-red-400";
  if (value == null || value <= 0) return "bg-panel-2 text-muted";
  if (value < 150) return "bg-emerald-500/15 text-emerald-700 dark:text-emerald-400";
  if (value < 400) return "bg-amber-500/15 text-amber-700 dark:text-amber-400";
  return "bg-orange-500/15 text-orange-700 dark:text-orange-400";
}

export function speedClass(error: string | undefined, value: number | undefined) {
  if (error) return "bg-red-500/12 text-red-600 dark:text-red-400";
  if (value == null || value <= 0) return "bg-panel-2 text-muted";
  if (value >= 20) return "bg-emerald-500/15 text-emerald-700 dark:text-emerald-400";
  if (value >= 5) return "bg-sky-500/15 text-sky-700 dark:text-sky-400";
  if (value >= 1) return "bg-amber-500/15 text-amber-700 dark:text-amber-400";
  return "bg-orange-500/15 text-orange-700 dark:text-orange-400";
}

export function formatTime(unixSeconds?: number) {
  if (!unixSeconds) return "";
  return new Date(unixSeconds * 1000).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
}

export function errorMessage(e: unknown) {
  if (e instanceof Error) return e.message;
  return String(e);
}
