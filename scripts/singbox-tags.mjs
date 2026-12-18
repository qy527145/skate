// Optional build tags enabled for the embedded sing-box core.
//
// Every tag that produces working code in the current build mode is enabled:
// QUIC/HTTP3, gRPC, uTLS/REALITY, gVisor, WireGuard, DHCP DNS, ACME, Clash API,
// Tailscale, Cloudflared, OpenVPN, OpenConnect, V2Ray API, CCM, OCM and USBIP.
// `no_tailscale` disables mihomo's own Tailscale implementation because
// mihomo and sing-box carry separate Tailscale forks whose tsweb/varz init
// registers the same expvar name in one process. sing-box Tailscale remains on.
export const SINGBOX_BASE_TAGS = [
  "with_gvisor",
  "with_quic",
  "with_dhcp",
  "with_wireguard",
  "with_utls",
  "with_acme",
  "with_clash_api",
  "with_tailscale",
  "with_ccm",
  "with_ocm",
  "with_cloudflared",
  "with_usbip",
  "with_openvpn",
  "with_openconnect",
  "with_grpc",
  "with_v2ray_api",
  "no_tailscale",
];

// NaiveProxy links a prebuilt cronet static library and needs CGO on macOS.
export const SINGBOX_CGO_TAGS = ["with_naive_outbound"];

export function mergeTags(flags, tags) {
  const pattern = /(^|\s)-tags=(\S*)/;
  const match = flags.match(pattern);
  if (!match) {
    return `${flags} -tags=${tags.join(",")}`.trim();
  }
  const merged = match[2]
    .split(",")
    .map((t) => t.trim())
    .filter(Boolean);
  for (const tag of tags) {
    if (!merged.includes(tag)) merged.push(tag);
  }
  return flags.replace(match[0], `${match[1]}-tags=${merged.join(",")}`);
}

export function platformArg(args) {
  for (let i = 0; i < args.length; i++) {
    const arg = args[i];
    if (arg === "-platform" || arg === "--platform") return args[i + 1] ?? "";
    if (arg.startsWith("-platform=")) return arg.slice("-platform=".length);
    if (arg.startsWith("--platform=")) return arg.slice("--platform=".length);
  }
  return "";
}

export function targetsDarwin(args) {
  const platform = platformArg(args);
  if (!platform) return process.platform === "darwin";
  return platform.split(",").some((p) => p.trim().startsWith("darwin/"));
}
