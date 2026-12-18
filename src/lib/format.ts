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

export function errorMessage(e: unknown) {
  if (e instanceof Error) return e.message;
  return String(e);
}
