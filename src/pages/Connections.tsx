import { useCallback, useEffect, useMemo, useState } from "react";
import {
  GroupsService,
  RuntimeService,
  SettingsService,
  StrategiesService,
  type Connection,
  type ConnectionsSnapshot,
  type GroupSummary,
  type Match,
  type Rule,
  type Strategy,
} from "../mygo";
import { Card, PageHeader } from "../components/Card";
import { EmptyState } from "../components/EmptyState";
import { Icon, type IconName } from "../components/Icon";
import { Modal } from "../components/Modal";
import { useConfirm } from "../components/Confirm";
import {
  Alert,
  Badge,
  Segmented,
  Select,
  Spinner,
  cn,
  ghostBtnCls,
  inputCls,
  primaryBtnCls,
  smallBtnCls,
  type Tone,
} from "../components/ui";
import { useRuntime } from "../stores/useRuntime";
import { errorMessage, formatBytes } from "../lib/format";
import { localID } from "../lib/strategy";
import { useT } from "../lib/i18n";

const MAX_ROWS = 200;
const VIEW_KEY = "skate.connections.view";
const SORT_KEY = "skate.connections.sort";

type TFn = (zh: string, params?: Record<string, string | number>) => string;
type ViewMode = "conns" | "processes";
type ActionType = "direct" | "reject" | "proxy";
type SortKey = "traffic" | "duration" | "conns" | "name" | "outbound";

const CONN_SORTS: { id: SortKey; label: string }[] = [
  { id: "traffic", label: "流量" },
  { id: "duration", label: "时长" },
  { id: "name", label: "主机" },
  { id: "outbound", label: "出口" },
];

const GROUP_SORTS: { id: SortKey; label: string }[] = [
  { id: "conns", label: "连接数" },
  { id: "traffic", label: "流量" },
  { id: "name", label: "名称" },
  { id: "outbound", label: "出口" },
];

function connAddress(c: Connection) {
  const host = c.host || c.destIp || "—";
  const port = c.destPort ? `:${c.destPort}` : "";
  return `${host}${port}`;
}

function connRule(c: Connection) {
  if (!c.rule) return "—";
  return c.rulePayload ? `${c.rule}(${c.rulePayload})` : c.rule;
}

function connChain(c: Connection) {
  const chains = c.chains ?? [];
  return chains.length > 0 ? [...chains].reverse().join(" → ") : "—";
}

/** connNode returns the final outbound the connection went through. */
function connNode(c: Connection) {
  return c.chains?.[0] ?? "";
}

function connElapsed(c: Connection) {
  if (!c.start) return 0;
  const start = Date.parse(c.start);
  return Number.isFinite(start) ? Math.max(0, Date.now() - start) : 0;
}

function formatElapsed(ms: number, t: TFn) {
  const secs = Math.max(0, Math.floor(ms / 1000));
  const hours = Math.floor(secs / 3600);
  const mins = Math.floor((secs % 3600) / 60);
  if (hours > 0) return t("{h} 时 {m} 分", { h: hours, m: mins });
  if (mins > 0) return t("{m} 分 {s} 秒", { m: mins, s: secs % 60 });
  return t("{s} 秒", { s: secs });
}

function connSearchText(c: Connection) {
  const parts: (string | undefined)[] = [
    c.host,
    c.destIp,
    c.destPort,
    connAddress(c),
    c.sourceIp,
    c.sourcePort,
    c.network,
    c.type,
    c.processPath,
    processBase(c.processPath),
    c.rule,
    c.rulePayload,
    ...(c.chains ?? []),
    c.chains?.length ? [...c.chains].reverse().join(" → ") : "",
  ];
  return parts.filter(Boolean).join(" ").toLowerCase();
}

/** processBase returns the executable name from a process path. */
function processBase(path?: string) {
  if (!path) return "";
  const parts = path.split("/");
  return parts[parts.length - 1] || path;
}

/**
 * appBundle derives the .app bundle root from a macOS executable path, so
 * every helper process of the same app lands in one group.
 */
function appBundle(path?: string): { root: string; name: string } | null {
  if (!path) return null;
  const idx = path.indexOf(".app/");
  if (idx < 0) return null;
  const root = path.slice(0, idx + 4);
  const name = root.slice(root.lastIndexOf("/") + 1, -4);
  return name ? { root, name } : null;
}

function escapeRegex(s: string) {
  return s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

function isIPAddress(host: string) {
  if (host.includes(":")) return true;
  const parts = host.split(".");
  return (
    parts.length === 4 &&
    parts.every((p) => /^\d{1,3}$/.test(p) && Number(p) <= 255)
  );
}

/** processIdentity maps a connection to its app/process grouping key. */
function processIdentity(path?: string) {
  const bundle = appBundle(path);
  if (bundle) return { key: `app:${bundle.root}`, kind: "app" as const, name: bundle.name, appRoot: bundle.root };
  const base = processBase(path);
  if (base) return { key: `proc:${base.toLowerCase()}`, kind: "process" as const, name: base, appRoot: undefined };
  return { key: "unknown", kind: "unknown" as const, name: "", appRoot: undefined };
}

/** parseCaptureExclude splits the stored capture exclusion setting. */
function parseCaptureExclude(raw: string) {
  return raw
    .split(/[\n,;]+/)
    .map((s) => s.trim())
    .filter(Boolean);
}

function isPathExclude(entry: string) {
  return entry.startsWith("/") || /^[a-zA-Z]:[\\/]/.test(entry);
}

function normExcludePath(path: string) {
  return path.replace(/[\\/]+$/, "").toLowerCase();
}

/** groupExcluded reports whether capture is already skipped for this group. */
function groupExcluded(g: ProcGroup, entries: string[]) {
  if (g.kind === "unknown") return false;
  const paths = new Set(entries.filter(isPathExclude).map(normExcludePath));
  const names = new Set(entries.filter((e) => !isPathExclude(e)).map((e) => e.toLowerCase()));
  if (g.kind === "app" && g.appRoot) {
    if (paths.has(normExcludePath(g.appRoot))) return true;
    if (g.paths.some((p) => paths.has(normExcludePath(p)))) return true;
    // A manually listed app counts as excluded when all its processes are.
    return g.processNames.length > 0 && g.processNames.every((n) => names.has(n.toLowerCase()));
  }
  if (g.processNames.some((n) => names.has(n.toLowerCase()))) return true;
  return g.paths.some((p) => paths.has(normExcludePath(p)));
}

/** groupExcludeEntry is the setting entry that excludes this whole group. */
function groupExcludeEntry(g: ProcGroup) {
  if (g.kind === "app" && g.appRoot) return `${g.appRoot.replace(/\/+$/, "")}/`;
  return g.processNames[0] ?? "";
}

/** withoutExcludes removes every entry that excludes this group. */
function withoutExcludes(g: ProcGroup, entries: string[]) {
  return entries.filter((e) => {
    if (isPathExclude(e)) {
      const path = normExcludePath(e);
      if (path === normExcludePath(groupExcludeEntry(g))) return false;
      return !g.paths.some((p) => normExcludePath(p) === path);
    }
    return !g.processNames.some((n) => n.toLowerCase() === e.toLowerCase());
  });
}

/** normHost lowercases a host and drops a trailing root dot. */
function normHost(host: string) {
  return host.trim().replace(/\.$/, "").toLowerCase();
}

/**
 * coveringDomain returns the most specific exclusion entry that covers the
 * host (the host itself or one of its parent suffixes), or "" when none does.
 */
function coveringDomain(host: string, domains: string[]) {
  const h = normHost(host);
  if (h === "") return "";
  return (
    domains
      .map((d) => d.toLowerCase())
      .filter((d) => h === d || h.endsWith(`.${d}`))
      .sort((a, b) => b.length - a.length)[0] ?? ""
  );
}

function ipv4ToInt(ip: string) {
  const parts = ip.split(".");
  if (parts.length !== 4) return null;
  let out = 0;
  for (const p of parts) {
    if (!/^\d{1,3}$/.test(p)) return null;
    const v = Number(p);
    if (v > 255) return null;
    out = out * 256 + v;
  }
  return out;
}

/** isIPEntry reports whether an exclusion entry is an IP or a CIDR. */
function isIPEntry(entry: string) {
  const base = entry.split("/")[0] ?? "";
  return base !== "" && isIPAddress(base);
}

/** ipPrefix is the single-address CIDR used when excluding one IP. */
function ipPrefix(ip: string) {
  return `${ip}${ip.includes(":") ? "/128" : "/32"}`;
}

/** cidrCoversIP reports whether an IP or CIDR entry covers the address. */
function cidrCoversIP(entry: string, ip: string) {
  const [base = "", bitsRaw] = entry.split("/");
  if (base.toLowerCase() === ip.toLowerCase()) return true;
  if (!bitsRaw) return false;
  const bits = Number(bitsRaw);
  const net = ipv4ToInt(base);
  const addr = ipv4ToInt(ip);
  if (net === null || addr === null || !Number.isInteger(bits) || bits < 0 || bits > 32) return false;
  const mask = bits === 0 ? 0 : (0xffffffff << (32 - bits)) >>> 0;
  return (addr & mask) === (net & mask);
}

/** coveringIPEntry returns the exclusion entry covering an IP, or "". */
function coveringIPEntry(ip: string, entries: string[]) {
  return entries.filter((e) => isIPEntry(e) && cidrCoversIP(e, ip))[0] ?? "";
}

/** CaptureState is the shared capture-exclusion state for list rows. */
interface CaptureState {
  on: boolean;
  /** captureExclude entries: process names and executable path prefixes. */
  excludes: string[];
  /** captureExcludeDomains entries: domain suffixes. */
  domains: string[];
  /** Key of the row currently saving, e.g. a group key or "domain:host". */
  busy: string | null;
  onToggleGroup: (g: ProcGroup) => void;
  onToggleConnection: (c: Connection) => void;
}

interface ProcGroup {
  key: string;
  kind: "app" | "process" | "unknown";
  name: string;
  appRoot?: string;
  paths: string[];
  processNames: string[];
  conns: Connection[];
  upload: number;
  download: number;
  chains: string[];
  rule: string;
}

function mostFrequent(counts: Map<string, number>, fallback = "—") {
  let best = fallback;
  let bestN = 0;
  for (const [k, n] of counts) {
    if (n > bestN) {
      best = k;
      bestN = n;
    }
  }
  return best;
}

/** groupByProcess aggregates connections into one row per app (macOS) or per process. */
function groupByProcess(list: Connection[], unknownLabel: string): ProcGroup[] {
  const map = new Map<string, ProcGroup>();
  const chainCounts = new Map<string, Map<string, number>>();
  const ruleCounts = new Map<string, Map<string, number>>();

  for (const c of list) {
    const id = processIdentity(c.processPath);
    const base = processBase(c.processPath);
    let g = map.get(id.key);
    if (!g) {
      g = {
        key: id.key,
        kind: id.kind,
        name: id.kind === "unknown" ? unknownLabel : id.name,
        appRoot: id.appRoot,
        paths: [],
        processNames: [],
        conns: [],
        upload: 0,
        download: 0,
        chains: [],
        rule: "—",
      };
      map.set(id.key, g);
      chainCounts.set(id.key, new Map());
      ruleCounts.set(id.key, new Map());
    }
    g.conns.push(c);
    g.upload += c.upload ?? 0;
    g.download += c.download ?? 0;
    if (c.processPath && !g.paths.includes(c.processPath)) g.paths.push(c.processPath);
    if (base && !g.processNames.includes(base)) g.processNames.push(base);
    const chain = connChain(c);
    const chainMap = chainCounts.get(id.key)!;
    chainMap.set(chain, (chainMap.get(chain) ?? 0) + 1);
    const rule = connRule(c);
    const ruleMap = ruleCounts.get(id.key)!;
    ruleMap.set(rule, (ruleMap.get(rule) ?? 0) + 1);
  }

  const out = [...map.values()];
  for (const g of out) {
    const chains = [...chainCounts.get(g.key)!.entries()]
      .filter(([chain]) => chain !== "—")
      .sort((a, b) => b[1] - a[1])
      .map(([chain]) => chain);
    g.chains = chains;
    g.rule = mostFrequent(ruleCounts.get(g.key)!);
  }
  // Busiest apps first; stable by name afterwards.
  out.sort((a, b) => b.conns.length - a.conns.length || a.name.localeCompare(b.name));
  return out;
}

function groupPathLabel(g: ProcGroup, t: TFn) {
  if (g.kind === "unknown") return t("内核没有识别到发起连接的进程");
  if (g.kind === "app") return g.appRoot ?? "";
  if (g.paths.length > 1) return t("{path} 等 {n} 个可执行文件", { path: g.paths[0] ?? "", n: g.paths.length });
  return g.paths[0] ?? g.name;
}

function sortConnections(list: Connection[], key: SortKey) {
  const out = [...list];
  switch (key) {
    case "duration":
      out.sort((a, b) => connElapsed(b) - connElapsed(a));
      break;
    case "name":
      out.sort((a, b) => (a.host || a.destIp || "").localeCompare(b.host || b.destIp || ""));
      break;
    case "outbound":
      out.sort((a, b) => connNode(a).localeCompare(connNode(b)));
      break;
    default:
      out.sort((a, b) => (b.upload + b.download) - (a.upload + a.download));
  }
  return out;
}

function sortGroups(list: ProcGroup[], key: SortKey) {
  const out = [...list];
  switch (key) {
    case "traffic":
      out.sort((a, b) => (b.upload + b.download) - (a.upload + a.download) || b.conns.length - a.conns.length);
      break;
    case "name":
      out.sort((a, b) => a.name.localeCompare(b.name));
      break;
    case "outbound":
      out.sort((a, b) => (a.chains[0] ?? "").localeCompare(b.chains[0] ?? ""));
      break;
    default:
      out.sort((a, b) => b.conns.length - a.conns.length || a.name.localeCompare(b.name));
  }
  return out;
}

function readView(): ViewMode {
  try {
    return localStorage.getItem(VIEW_KEY) === "processes" ? "processes" : "conns";
  } catch {
    return "conns";
  }
}

function readSort(view: ViewMode): SortKey {
  const allowed = view === "conns" ? CONN_SORTS : GROUP_SORTS;
  const fallback = view === "conns" ? "traffic" : "conns";
  try {
    const raw = localStorage.getItem(`${SORT_KEY}.${view}`);
    return allowed.some((o) => o.id === raw) ? (raw as SortKey) : fallback;
  } catch {
    return fallback;
  }
}

function ProcessChip({ path, onPick }: { path?: string; onPick?: () => void }) {
  const { t } = useT();
  const name = processBase(path);
  if (!name) return null;
  const inner = (
    <>
      <Icon name="cpu" className="size-3 shrink-0" />
      <span className="max-w-40 truncate">{name}</span>
    </>
  );
  const cls =
    "inline-flex min-w-0 items-center gap-1 rounded border border-line bg-panel-2/60 px-1 py-0.5 text-[10px] text-muted";
  if (!onPick) {
    return (
      <span className={cls} title={path}>
        {inner}
      </span>
    );
  }
  const bundle = appBundle(path);
  return (
    <button
      type="button"
      title={
        bundle
          ? t("点击按应用「{name}」筛选", { name: bundle.name })
          : t("点击按进程「{name}」筛选", { name })
      }
      onClick={onPick}
      className={cn(cls, "transition-colors hover:border-accent/45 hover:text-fg")}
    >
      {inner}
    </button>
  );
}

/** ChainSummary prints one aggregated chain with the node emphasized. */
function ChainSummary({ chains }: { chains: string[] }) {
  if (chains.length === 0) return <span className="text-faint">—</span>;
  const [top = "", ...rest] = chains;
  const parts = top.split(" → ");
  const node = parts.pop() ?? top;
  return (
    <span className="block min-w-0 truncate" title={chains.join("\n")}>
      {parts.length > 0 && <span className="text-faint">{parts.join(" → ")} → </span>}
      <span className="text-fg">{node}</span>
      {rest.length > 0 && <span className="text-faint"> +{rest.length}</span>}
    </span>
  );
}

/** ChainCell prints the outbound hops with the final node emphasized. */
function ChainCell({ chains }: { chains?: string[] }) {
  if (!chains || chains.length === 0) return <span className="text-faint">—</span>;
  const node = chains[0] ?? "";
  const groups = chains.slice(1).reverse();
  return (
    <span className="block min-w-0 truncate" title={[...chains].reverse().join(" → ")}>
      {groups.length > 0 && <span className="text-faint">{groups.join(" → ")} → </span>}
      <span className="text-fg">{node}</span>
    </span>
  );
}

function ConnectionRow({
  c,
  onPickProcess,
  onSplit,
  capture,
}: {
  c: Connection;
  onPickProcess?: (key: string) => void;
  onSplit: () => void;
  capture?: CaptureState;
}) {
  const { t } = useT();
  const rule = connRule(c);
  const elapsed = connElapsed(c);
  const host = (c.host ?? "").trim();
  const hostIsIP = host !== "" && isIPAddress(host);
  const isDomain = host !== "" && !hostIsIP;
  // Domain connections exclude by suffix; connections that only carry an IP
  // (raw IP targets or QUIC) exclude by destination address instead.
  const targetIP = isDomain ? "" : hostIsIP ? host : (c.destIp ?? "").trim();
  const canSkipCapture =
    Boolean(capture?.on) && (isDomain || (targetIP !== "" && isIPAddress(targetIP)));
  const busyKey = isDomain ? `domain:${host}` : `ip:${targetIP}`;
  const captureExcluded =
    canSkipCapture &&
    (isDomain
      ? coveringDomain(host, capture!.domains) !== ""
      : coveringIPEntry(targetIP, capture!.domains) !== "");
  const captureBusy = canSkipCapture && capture!.busy === busyKey;
  const captureLabel = isDomain
    ? captureExcluded
      ? t("恢复域名「{host}」的抓包", { host })
      : t("抓包时跳过域名「{host}」", { host })
    : captureExcluded
      ? t("恢复 IP「{ip}」的抓包", { ip: targetIP })
      : t("抓包时跳过目标 IP「{ip}」", { ip: targetIP });
  const meta = [
    c.type,
    c.sourceIp ? `${c.sourceIp}${c.sourcePort ? `:${c.sourcePort}` : ""}` : undefined,
    elapsed > 0 ? formatElapsed(elapsed, t) : undefined,
  ]
    .filter(Boolean)
    .join(" · ");
  return (
    <li className="grid gap-1.5 px-4 py-2.5 text-[12px] transition-colors hover:bg-panel-2/40 md:grid-cols-[minmax(0,1.6fr)_minmax(0,1.1fr)_minmax(0,1fr)_auto_auto] md:items-center md:gap-4">
      <div className="min-w-0">
        <div className="flex items-center gap-1.5">
          <span className="shrink-0 rounded border border-line bg-panel-2/60 px-1 py-0.5 font-mono text-[10px] uppercase text-muted">
            {c.network || "—"}
          </span>
          <span className="truncate font-mono text-[12px] text-fg">{connAddress(c)}</span>
        </div>
        {(c.processPath || meta) && (
          <div className="mt-0.5 flex min-w-0 items-center gap-1.5 text-[11px] text-faint">
            <ProcessChip
              path={c.processPath}
              onPick={onPickProcess ? () => onPickProcess(processIdentity(c.processPath).key) : undefined}
            />
            {meta && <span className="truncate">{meta}</span>}
          </div>
        )}
      </div>
      <div className="min-w-0 truncate text-muted" title={rule}>
        {rule}
      </div>
      <div className="min-w-0 font-mono text-[11px]">
        <ChainCell chains={c.chains} />
      </div>
      <div className="shrink-0 text-right font-mono text-[11px] whitespace-nowrap text-muted tabular-nums">
        ↑ {formatBytes(c.upload ?? 0)} · ↓ {formatBytes(c.download ?? 0)}
      </div>
      <span className="flex items-center gap-1 justify-self-start md:justify-self-end">
        <button
          type="button"
          onClick={onSplit}
          title={t("为这条连接添加分流规则")}
          aria-label={t("为这条连接添加分流规则")}
          className={cn(smallBtnCls, "h-7 px-2 text-[12px]")}
        >
          <Icon name="route" className="size-3.5" />
          <span className="hidden sm:inline">{t("分流")}</span>
        </button>
        {canSkipCapture && (
          <button
            type="button"
            onClick={() => capture?.onToggleConnection(c)}
            disabled={captureBusy}
            aria-pressed={captureExcluded}
            aria-label={captureLabel}
            title={captureLabel}
            className={cn(
              "grid size-7 place-items-center rounded-lg border transition-colors disabled:cursor-not-allowed disabled:opacity-40",
              captureExcluded
                ? "border-warn/40 bg-warn/10 text-warn hover:bg-warn/15"
                : "border-transparent text-muted hover:bg-panel-2 hover:text-fg",
            )}
          >
            {captureBusy ? (
              <Spinner className="size-3.5" />
            ) : (
              <Icon name={captureExcluded ? "eyeOff" : "eye"} className="size-3.5" />
            )}
          </button>
        )}
      </span>
    </li>
  );
}

interface ScopeOption {
  id: string;
  icon: IconName;
  label: string;
  hint?: string;
  /** mihomo rule type shown in the preview, e.g. PROCESS-NAME. */
  ruleType: string;
  ruleValue: string;
  match: Match;
}

interface SplitTarget {
  name: string;
  scopes: ScopeOption[];
}

function groupScopes(g: ProcGroup, t: TFn): ScopeOption[] {
  const out: ScopeOption[] = [];
  if (g.kind === "app" && g.appRoot) {
    const re = `^${escapeRegex(g.appRoot)}/`;
    out.push({
      id: "app",
      icon: "folder",
      label: t("整个应用「{name}」", { name: g.name }),
      hint: g.appRoot,
      ruleType: "PROCESS-PATH-REGEX",
      ruleValue: re,
      match: { type: "process_path_regex", values: [re] },
    });
  }
  for (const name of g.processNames) {
    out.push({
      id: `proc:${name}`,
      icon: "cpu",
      label: t("仅进程 {name}", { name }),
      hint: name,
      ruleType: "PROCESS-NAME",
      ruleValue: name,
      match: { type: "process_name", values: [name] },
    });
  }
  return out;
}

/** connectionScopes offers everything a single connection can be routed by. */
function connectionScopes(c: Connection, t: TFn): ScopeOption[] {
  const out: ScopeOption[] = [];
  const bundle = appBundle(c.processPath);
  const base = processBase(c.processPath);
  if (bundle) {
    const re = `^${escapeRegex(bundle.root)}/`;
    out.push({
      id: "app",
      icon: "folder",
      label: t("整个应用「{name}」", { name: bundle.name }),
      hint: bundle.root,
      ruleType: "PROCESS-PATH-REGEX",
      ruleValue: re,
      match: { type: "process_path_regex", values: [re] },
    });
  }
  if (base) {
    out.push({
      id: "proc",
      icon: "cpu",
      label: t("仅进程 {name}", { name: base }),
      hint: base,
      ruleType: "PROCESS-NAME",
      ruleValue: base,
      match: { type: "process_name", values: [base] },
    });
  }
  const host = (c.host ?? "").trim();
  if (host && !isIPAddress(host)) {
    out.push({
      id: "host",
      icon: "globe",
      label: t("域名 {host}", { host }),
      hint: t("同时匹配所有子域名"),
      ruleType: "DOMAIN-SUFFIX",
      ruleValue: host,
      match: { type: "domain_suffix", values: [host] },
    });
  }
  if (c.destIp) {
    const cidr = `${c.destIp}${c.destIp.includes(":") ? "/128" : "/32"}`;
    out.push({
      id: "ip",
      icon: "server",
      label: t("目标 IP {ip}", { ip: c.destIp }),
      hint: cidr,
      ruleType: "IP-CIDR",
      ruleValue: cidr,
      match: { type: "ip_cidr", values: [cidr] },
    });
  }
  if (c.destPort) {
    out.push({
      id: "port",
      icon: "link",
      label: t("目标端口 {port}", { port: c.destPort }),
      hint: connAddress(c),
      ruleType: "DST-PORT",
      ruleValue: c.destPort,
      match: { type: "port", values: [c.destPort] },
    });
  }
  return out;
}

function connectionSubject(c: Connection, t: TFn) {
  const bundle = appBundle(c.processPath);
  if (bundle) return bundle.name;
  const base = processBase(c.processPath);
  if (base) return base;
  if (c.host) return c.host;
  if (c.destIp) return `${c.destIp}${c.destPort ? `:${c.destPort}` : ""}`;
  return t("这条连接");
}

function sameMatch(a: Match, b: Match) {
  if (a.type !== b.type) return false;
  const norm = (m: Match) => [...(m.values ?? []).map((v) => v.trim())].sort().join("\u0000");
  return norm(a) === norm(b) && (a.value ?? "").trim() === (b.value ?? "").trim();
}

const ACTION_TONE: Record<ActionType, Tone> = {
  direct: "ok",
  reject: "danger",
  proxy: "accent",
};

/** SplitDialog adds a process/app/host rule to the active routing strategy. */
function SplitDialog({
  target,
  onClose,
  onDone,
}: {
  target: SplitTarget;
  onClose: () => void;
  onDone: (message: string) => void;
}) {
  const { t } = useT();
  const [load, setLoad] = useState<{ groups: GroupSummary[]; strategy: Strategy } | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [scopeID, setScopeID] = useState(target.scopes[0]?.id ?? "");
  const [actionType, setActionType] = useState<ActionType>("direct");
  const [groupId, setGroupId] = useState("");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const scope = target.scopes.find((s) => s.id === scopeID) ?? target.scopes[0];

  useEffect(() => {
    let stopped = false;
    (async () => {
      try {
        const [groups, list] = await Promise.all([GroupsService.list(), StrategiesService.list()]);
        const active = list.find((s) => s.active) ?? list[0];
        if (!active) throw new Error(t("没有可编辑的路由策略"));
        const detail = await StrategiesService.get(active.id);
        if (stopped) return;
        setLoad({ groups, strategy: detail.strategy });
        setGroupId((prev) => prev || groups[0]?.id || "");
      } catch (e) {
        if (!stopped) setLoadError(errorMessage(e));
      }
    })();
    return () => {
      stopped = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const targetName =
    actionType === "direct"
      ? "DIRECT"
      : actionType === "reject"
        ? "REJECT"
        : (load?.groups.find((g) => g.id === groupId)?.name ?? "");

  const actions: { id: ActionType; label: string; icon: IconName }[] = [
    { id: "direct", label: t("直连"), icon: "link" },
    { id: "reject", label: t("拒绝"), icon: "stop" },
    { id: "proxy", label: t("代理组"), icon: "route" },
  ];

  const missingGroup = actionType === "proxy" && !groupId;
  const canApply = Boolean(load && scope) && !missingGroup && !saving;

  const apply = async () => {
    if (!load || !scope) return;
    setSaving(true);
    setError(null);
    try {
      const action =
        actionType === "proxy"
          ? { type: "proxy", groupId }
          : { type: actionType };
      if (actionType === "proxy" && !groupId) throw new Error(t("请选择一个代理组"));
      const rule: Rule = { id: localID("r"), enabled: true, match: scope.match, action };
      // Replace an existing rule with the same condition so repeated splits
      // do not stack duplicates; the new rule goes first for priority.
      const kept = load.strategy.rules.filter((r) => !sameMatch(r.match, scope.match));
      const replaced = load.strategy.rules.length - kept.length;
      const next: Strategy = { ...load.strategy, rules: [rule, ...kept] };
      const res = await StrategiesService.save(next);
      if (!res.ok) throw new Error(res.error ?? t("保存失败，请稍后重试"));
      const base = t("已为「{name}」添加分流规则，新连接立即生效。", { name: target.name });
      onDone(replaced > 0 ? `${base} ${t("已替换 {n} 条同条件规则。", { n: replaced })}` : base);
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal
      title={t("为「{name}」分流", { name: target.name })}
      onClose={onClose}
      size="sm"
      footer={
        <>
          <button type="button" onClick={onClose} className={smallBtnCls}>
            {t("取消")}
          </button>
          <button type="button" onClick={() => void apply()} disabled={!canApply} className={primaryBtnCls}>
            {saving ? <Spinner className="size-3.5" /> : <Icon name="plus" className="size-3.5" />}
            {t("添加规则")}
          </button>
        </>
      }
    >
      <div className="space-y-5">
        <p className="text-pretty text-[12px] leading-relaxed text-muted">
          {t("把匹配到的流量固定到指定出口。规则会插到当前路由策略顶部，保存后立即生效。")}
        </p>

        <section>
          <h3 className="mb-2 text-[12px] font-medium text-fg">{t("匹配范围")}</h3>
          <div role="radiogroup" aria-label={t("匹配范围")} className="space-y-1.5">
            {target.scopes.map((s) => {
              const active = scope?.id === s.id;
              return (
                <button
                  key={s.id}
                  type="button"
                  role="radio"
                  aria-checked={active}
                  onClick={() => setScopeID(s.id)}
                  className={cn(
                    "flex w-full min-w-0 items-center gap-2.5 rounded-xl border px-3 py-2.5 text-left transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent/60 focus-visible:ring-offset-2 focus-visible:ring-offset-panel",
                    active
                      ? "border-accent/50 bg-accent/8"
                      : "border-line-strong bg-panel-2/30 hover:border-accent/30 hover:bg-panel-2/60",
                  )}
                >
                  <span
                    className={cn(
                      "grid size-7 shrink-0 place-items-center rounded-lg border",
                      active ? "border-accent/35 bg-accent/10 text-accent" : "border-line bg-panel-2 text-muted",
                    )}
                  >
                    <Icon name={s.icon} className="size-3.5" />
                  </span>
                  <span className="min-w-0 flex-1">
                    <span className="block truncate text-[13px] text-fg">{s.label}</span>
                    {s.hint && (
                      <span className="mt-0.5 block truncate font-mono text-[11px] text-faint" title={s.hint}>
                        {s.hint}
                      </span>
                    )}
                  </span>
                  <span
                    className={cn(
                      "grid size-4 shrink-0 place-items-center rounded-full border",
                      active ? "border-accent" : "border-line-strong",
                    )}
                  >
                    {active && <span className="size-1.5 rounded-full bg-accent" />}
                  </span>
                </button>
              );
            })}
          </div>
        </section>

        <section>
          <h3 className="mb-2 text-[12px] font-medium text-fg">{t("去向")}</h3>
          <div role="group" aria-label={t("去向")} className="grid grid-cols-3 gap-1.5">
            {actions.map((a) => {
              const active = actionType === a.id;
              return (
                <button
                  key={a.id}
                  type="button"
                  aria-pressed={active}
                  onClick={() => setActionType(a.id)}
                  className={cn(
                    "flex h-9 min-w-0 items-center justify-center gap-1.5 rounded-lg border text-[12px] font-medium whitespace-nowrap transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent/60 focus-visible:ring-offset-2 focus-visible:ring-offset-panel",
                    active
                      ? a.id === "reject"
                        ? "border-danger/45 bg-danger/10 text-danger"
                        : "border-accent/50 bg-accent/10 text-fg"
                      : "border-line-strong bg-panel-2/30 text-muted hover:border-accent/30 hover:text-fg",
                  )}
                >
                  <Icon name={a.icon} className="size-3.5 shrink-0" />
                  {a.label}
                </button>
              );
            })}
          </div>
          {actionType === "proxy" && (
            <div className="mt-2">
              {load && load.groups.length > 0 ? (
                <Select value={groupId} onChange={(e) => setGroupId(e.target.value)} aria-label={t("代理组")} className="w-full">
                  {load.groups.map((g) => (
                    <option key={g.id} value={g.id}>
                      {g.name}
                    </option>
                  ))}
                </Select>
              ) : (
                <p className="text-[11px] text-faint">
                  {load ? t("当前没有可用的代理组。") : t("正在读取代理组…")}
                </p>
              )}
            </div>
          )}
        </section>

        <div className="rounded-xl border border-line bg-panel-2/40 px-3 py-2.5">
          <div className="flex items-baseline justify-between gap-2">
            <span className="shrink-0 text-[11px] font-medium text-muted">{t("规则预览")}</span>
            <span className="min-w-0 truncate text-[11px] text-faint">
              {load
                ? t("加到「{name}」顶部", { name: load.strategy.name })
                : t("正在读取当前策略…")}
            </span>
          </div>
          <div className="mt-1.5 flex min-w-0 items-center gap-1.5">
            <span className="shrink-0 rounded-md border border-line bg-bg/60 px-1.5 py-0.5 font-mono text-[10px] text-muted">
              {scope?.ruleType ?? "—"}
            </span>
            <code className="min-w-0 flex-1 truncate font-mono text-[11px] text-fg" title={scope?.ruleValue}>
              {scope?.ruleValue ?? ""}
            </code>
            <Icon name="chevronRight" className="size-3 shrink-0 text-faint" />
            <Badge tone={ACTION_TONE[actionType]} className="shrink-0 font-mono">
              {targetName || t("代理组")}
            </Badge>
          </div>
        </div>

        {(error || loadError) && (
          <Alert
            tone="danger"
            onDismiss={() => {
              setError(null);
              setLoadError(null);
            }}
            dismissLabel={t("关闭")}
          >
            {error || loadError}
          </Alert>
        )}
      </div>
    </Modal>
  );
}

function ProcessGroupRow({
  group,
  expanded,
  onToggle,
  onSplit,
  onSplitConn,
  capture,
}: {
  group: ProcGroup;
  expanded: boolean;
  onToggle: () => void;
  onSplit: () => void;
  onSplitConn: (c: Connection) => void;
  capture?: CaptureState;
}) {
  const { t } = useT();
  const pathLabel = groupPathLabel(group, t);
  const captureExcluded = capture ? groupExcluded(group, capture.excludes) : false;
  const captureBusy = capture?.busy === group.key;
  const captureLabel =
    group.kind === "unknown"
      ? t("内核没有识别到这个进程，无法排除抓包")
      : captureExcluded
        ? t("恢复抓包「{name}」", { name: group.name })
        : t("抓包时跳过「{name}」", { name: group.name });
  return (
    <li>
      <div className="grid gap-1.5 px-4 py-2.5 text-[12px] transition-colors hover:bg-panel-2/40 md:grid-cols-[minmax(0,1.7fr)_auto_minmax(0,1.1fr)_auto_auto] md:items-center md:gap-4">
        <button type="button" onClick={onToggle} className="flex min-w-0 items-center gap-2 text-left">
          <span className="grid size-7 shrink-0 place-items-center rounded-md border border-line bg-panel-2 text-[12px] font-semibold text-muted">
            {group.kind === "unknown" ? <Icon name="info" className="size-3.5" /> : group.name.charAt(0).toUpperCase()}
          </span>
          <span className="min-w-0">
            <span className="block truncate text-[13px] text-fg">{group.name}</span>
            <span className="block truncate text-[11px] text-faint" title={group.paths.join("\n")}>
              {pathLabel}
            </span>
          </span>
        </button>
        <span className="font-mono text-[11px] whitespace-nowrap text-muted tabular-nums md:text-right">
          {group.conns.length}
        </span>
        <span className="min-w-0 font-mono text-[11px]">
          <ChainSummary chains={group.chains} />
        </span>
        <span className="font-mono text-[11px] whitespace-nowrap text-muted tabular-nums md:text-right">
          ↑ {formatBytes(group.upload)} · ↓ {formatBytes(group.download)}
        </span>
        <span className="flex items-center gap-1 md:justify-end">
          <button
            type="button"
            onClick={onSplit}
            disabled={group.kind === "unknown"}
            title={group.kind === "unknown" ? t("内核没有识别到这个进程，无法按进程分流") : t("为「{name}」添加分流规则", { name: group.name })}
            className={cn(smallBtnCls, "h-7 px-2 text-[12px]")}
          >
            <Icon name="route" className="size-3.5" />
            {t("分流")}
          </button>
          {capture && (
            <button
              type="button"
              onClick={() => capture.onToggleGroup(group)}
              disabled={group.kind === "unknown" || captureBusy}
              aria-pressed={captureExcluded}
              aria-label={captureLabel}
              title={captureLabel}
              className={cn(
                "grid size-7 place-items-center rounded-lg border transition-colors disabled:cursor-not-allowed disabled:opacity-40",
                captureExcluded
                  ? "border-warn/40 bg-warn/10 text-warn hover:bg-warn/15"
                  : "border-transparent text-muted hover:bg-panel-2 hover:text-fg",
              )}
            >
              {captureBusy ? (
                <Spinner className="size-3.5" />
              ) : (
                <Icon name={captureExcluded ? "eyeOff" : "eye"} className="size-3.5" />
              )}
            </button>
          )}
          <button
            type="button"
            onClick={onToggle}
            aria-expanded={expanded}
            aria-label={expanded ? t("收起") : t("展开")}
            title={expanded ? t("收起") : t("展开")}
            className="grid size-7 place-items-center rounded-lg text-muted transition-colors hover:bg-panel-2 hover:text-fg"
          >
            <Icon name="chevronDown" className={cn("size-3.5 transition-transform", expanded && "rotate-180")} />
          </button>
        </span>
      </div>
      {expanded && (
        <ul className="divide-y divide-line/60 border-t border-line/70 bg-panel-2/15">
          {group.conns.slice(0, MAX_ROWS).map((c) => (
            <ConnectionRow key={c.id} c={c} onSplit={() => onSplitConn(c)} capture={capture} />
          ))}
        </ul>
      )}
    </li>
  );
}

export function Connections() {
  const { t } = useT();
  const confirm = useConfirm();
  const runtime = useRuntime();
  const running = runtime.status?.running ?? false;
  const [snapshot, setSnapshot] = useState<ConnectionsSnapshot | null>(null);
  const [query, setQuery] = useState("");
  const [view, setView] = useState<ViewMode>(readView);
  const [procFilter, setProcFilter] = useState("");
  const [outFilter, setOutFilter] = useState("");
  const [connSort, setConnSort] = useState<SortKey>(() => readSort("conns"));
  const [groupSort, setGroupSort] = useState<SortKey>(() => readSort("processes"));
  const [refreshing, setRefreshing] = useState(false);
  const [closing, setClosing] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [expandedGroups, setExpandedGroups] = useState<string[]>([]);
  const [splitTarget, setSplitTarget] = useState<SplitTarget | null>(null);
  const [captureExcludes, setCaptureExcludes] = useState<string[]>([]);
  const [captureExcludeDomains, setCaptureExcludeDomains] = useState<string[]>([]);
  const [captureBusy, setCaptureBusy] = useState<string | null>(null);
  const captureOn = runtime.status?.captureEnabled ?? false;

  const load = useCallback(async () => {
    try {
      const snap = await RuntimeService.connections();
      setSnapshot(snap);
    } catch {
      // Keep the last snapshot while the kernel is reloading.
    }
  }, []);

  // Keep runtime status fresh so stopping the proxy elsewhere flips this page.
  useEffect(() => {
    const timer = window.setInterval(() => void runtime.refresh(), 3000);
    return () => window.clearInterval(timer);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    try {
      localStorage.setItem(VIEW_KEY, view);
    } catch {
      // Storage may be unavailable in some webviews; the toggle still works.
    }
  }, [view]);

  useEffect(() => {
    try {
      localStorage.setItem(`${SORT_KEY}.conns`, connSort);
    } catch {
      // Sorting still works without persistence.
    }
  }, [connSort]);

  useEffect(() => {
    try {
      localStorage.setItem(`${SORT_KEY}.processes`, groupSort);
    } catch {
      // Sorting still works without persistence.
    }
  }, [groupSort]);

  useEffect(() => {
    if (!running) {
      setSnapshot(null);
      return;
    }
    let stopped = false;
    const tick = async () => {
      try {
        const snap = await RuntimeService.connections();
        if (!stopped) setSnapshot(snap);
      } catch {
        // Keep the last snapshot while the kernel is reloading.
      }
    };
    void tick();
    const timer = window.setInterval(() => void tick(), 2000);
    return () => {
      stopped = true;
      window.clearInterval(timer);
    };
  }, [running]);

  const loadCaptureExcludes = useCallback(async () => {
    try {
      const all = await SettingsService.all();
      setCaptureExcludes(parseCaptureExclude(all.captureExclude ?? ""));
      setCaptureExcludeDomains(parseCaptureExclude(all.captureExcludeDomains ?? ""));
    } catch {
      // Capture exclusion is optional here; the toggle just stays as-is.
    }
  }, []);

  // Only load the exclusion list while capture is on: the toggle is hidden
  // otherwise. Refresh on focus so edits made on the Settings page show up.
  useEffect(() => {
    if (!captureOn) {
      setCaptureExcludes([]);
      setCaptureExcludeDomains([]);
      return;
    }
    void loadCaptureExcludes();
    const onFocus = () => void loadCaptureExcludes();
    window.addEventListener("focus", onFocus);
    return () => window.removeEventListener("focus", onFocus);
  }, [captureOn, loadCaptureExcludes]);

  const list = snapshot?.connections ?? [];

  const processFacets = useMemo(
    () =>
      groupByProcess(list, t("未知进程")).map((g) => ({
        id: g.key,
        label: g.name,
        count: g.conns.length,
      })),
    [list, t],
  );

  const outboundFacets = useMemo(() => {
    const counts = new Map<string, number>();
    for (const c of list) {
      const node = connNode(c);
      if (node) counts.set(node, (counts.get(node) ?? 0) + 1);
    }
    return [...counts.entries()]
      .sort((a, b) => b[1] - a[1])
      .map(([name, count]) => ({ id: name, label: name, count }));
  }, [list]);

  const filtered = useMemo(() => {
    const tokens = query.trim().toLowerCase().split(/\s+/).filter(Boolean);
    let rows = list;
    if (procFilter) rows = rows.filter((c) => processIdentity(c.processPath).key === procFilter);
    if (outFilter) rows = rows.filter((c) => connNode(c) === outFilter);
    if (tokens.length > 0) {
      rows = rows.filter((c) => {
        const hay = connSearchText(c);
        return tokens.every((tok) => hay.includes(tok));
      });
    }
    return sortConnections(rows, connSort);
  }, [list, query, procFilter, outFilter, connSort]);

  const groups = useMemo(
    () => sortGroups(groupByProcess(filtered, t("未知进程")), groupSort),
    [filtered, groupSort, t],
  );

  const shown = filtered.slice(0, MAX_ROWS);
  const shownGroups = groups.slice(0, MAX_ROWS);

  const hasFilters = query.trim() !== "" || procFilter !== "" || outFilter !== "";
  const clearFilters = () => {
    setQuery("");
    setProcFilter("");
    setOutFilter("");
  };

  const pickProcess = useCallback((key: string) => {
    setProcFilter((prev) => (prev === key ? "" : key));
  }, []);

  const toggleGroup = useCallback((key: string) => {
    setExpandedGroups((prev) => (prev.includes(key) ? prev.filter((k) => k !== key) : [...prev, key]));
  }, []);

  const manualRefresh = async () => {
    setRefreshing(true);
    try {
      await Promise.all([load(), runtime.refresh()]);
    } finally {
      setRefreshing(false);
    }
  };

  const closeAll = async () => {
    const ok = await confirm({
      title: t("关闭全部"),
      message: t("确定关闭全部活动连接吗？"),
      confirmLabel: t("关闭全部"),
      danger: true,
    });
    if (!ok) return;
    setClosing(true);
    setError(null);
    try {
      await RuntimeService.closeAllConnections();
      await load();
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setClosing(false);
    }
  };

  const openGroupSplit = (g: ProcGroup) => {
    setNotice(null);
    setSplitTarget({ name: g.name, scopes: groupScopes(g, t) });
  };

  const openConnSplit = (c: Connection) => {
    setNotice(null);
    setSplitTarget({ name: connectionSubject(c, t), scopes: connectionScopes(c, t) });
  };

  const splitDone = (message: string) => {
    setSplitTarget(null);
    setNotice(message);
  };

  // toggleConnectionCapture skips capture for one host or destination IP. It
  // is the per-connection counterpart of the app-level toggle and helps when
  // the pinned endpoints are known but the app itself is not.
  const toggleConnectionCapture = async (c: Connection) => {
    if (captureBusy) return;
    const host = (c.host ?? "").trim().replace(/\.$/, "");
    const hostIsIP = host !== "" && isIPAddress(host);
    const isDomain = host !== "" && !hostIsIP;
    const ip = hostIsIP ? host : (c.destIp ?? "").trim();
    if (!isDomain && (ip === "" || !isIPAddress(ip))) return;

    const entry = isDomain ? normHost(host) : ipPrefix(ip);
    const busyKey = `${isDomain ? "domain" : "ip"}:${entry}`;
    const covering = isDomain ? coveringDomain(host, captureExcludeDomains) : coveringIPEntry(ip, captureExcludeDomains);
    const excluded = covering !== "";
    const sameEntry = (value: string) =>
      isDomain
        ? value.toLowerCase() === entry
        : value.toLowerCase() === entry || normHost(value) === normHost(ip);
    if (excluded && !sameEntry(covering)) {
      // The target is covered by a broader suffix/CIDR; removing it would
      // re-enable capture for its siblings, so leave it to the settings page.
      setNotice(
        isDomain
          ? t("「{host}」已随「{domain}」一起排除抓包；要恢复请在设置里移除该域名后缀。", { host, domain: covering })
          : t("「{ip}」已随「{cidr}」一起排除抓包；要恢复请在设置里移除该网段。", { ip, cidr: covering }),
      );
      return;
    }

    const next = excluded
      ? captureExcludeDomains.filter((d) => !sameEntry(d))
      : [...captureExcludeDomains.filter((d) => !sameEntry(d)), entry];
    setCaptureBusy(busyKey);
    setError(null);
    setNotice(null);
    try {
      await SettingsService.set("captureExcludeDomains", next.join("\n"));
      setCaptureExcludeDomains(next);
      if (running) await RuntimeService.reload();
      setNotice(
        excluded
          ? isDomain
            ? t("已恢复域名「{host}」的抓包。", { host })
            : t("已恢复 IP「{ip}」的抓包。", { ip })
          : isDomain
            ? t("「{host}」已跳过抓包，新建立的连接不再经过 mitmproxy。", { host })
            : t("「{ip}」已跳过抓包，新建立的连接不再经过 mitmproxy。", { ip }),
      );
    } catch (e) {
      await SettingsService.set("captureExcludeDomains", captureExcludeDomains.join("\n")).catch(() => {});
      setError(errorMessage(e));
    } finally {
      setCaptureBusy(null);
    }
  };

  // toggleGroupCapture adds or removes an app/process from the capture
  // exclusion list. Excluded traffic skips mitmproxy but keeps normal routing,
  // which keeps certificate-pinned apps working while capture is on.
  const toggleGroupCapture = async (g: ProcGroup) => {
    if (captureBusy) return;
    const entry = groupExcludeEntry(g);
    if (!entry) return;
    const excluded = groupExcluded(g, captureExcludes);
    const next = excluded
      ? withoutExcludes(g, captureExcludes)
      : [...captureExcludes.filter((e) => normExcludePath(e) !== normExcludePath(entry)), entry];
    setCaptureBusy(g.key);
    setError(null);
    setNotice(null);
    try {
      await SettingsService.set("captureExclude", next.join("\n"));
      setCaptureExcludes(next);
      if (running) await RuntimeService.reload();
      setNotice(
        excluded
          ? t("已恢复「{name}」的抓包。", { name: g.name })
          : t("「{name}」已跳过抓包，新建立的连接不再经过 mitmproxy。", { name: g.name }),
      );
    } catch (e) {
      // Keep the stored list and the running kernel in agreement: if the
      // reload fails, restore the previous setting.
      await SettingsService.set("captureExclude", captureExcludes.join("\n")).catch(() => {});
      setError(errorMessage(e));
    } finally {
      setCaptureBusy(null);
    }
  };

  const captureState: CaptureState | undefined = captureOn
    ? {
        on: true,
        excludes: captureExcludes,
        domains: captureExcludeDomains,
        busy: captureBusy,
        onToggleGroup: (g) => void toggleGroupCapture(g),
        onToggleConnection: (c) => void toggleConnectionCapture(c),
      }
    : undefined;

  return (
    <div className="mx-auto w-full max-w-6xl min-w-0 px-4 py-6 sm:px-8 sm:py-8">
      <PageHeader
        icon={<Icon name="activity" className="size-4" />}
        title={t("活动连接")}
        subtitle={t("实时查看经代理转发的连接、发起进程、命中规则与出站链路。每 2 秒自动刷新。")}
        actions={
          running && list.length > 0 ? (
            <button type="button" disabled={closing} onClick={() => void closeAll()} className={smallBtnCls}>
              {closing ? <Spinner className="size-3.5" /> : <Icon name="x" className="size-3.5" />}
              {t("关闭全部")}
            </button>
          ) : undefined
        }
      />

      {error && (
        <div className="mb-4">
          <Alert tone="danger" onDismiss={() => setError(null)} dismissLabel={t("关闭")}>
            {error}
          </Alert>
        </div>
      )}

      {notice && (
        <div className="mb-4">
          <Alert tone="ok" onDismiss={() => setNotice(null)} dismissLabel={t("关闭")}>
            {notice}
          </Alert>
        </div>
      )}

      <div className="sticky top-0 z-20 -mx-4 mb-4 border-b border-line bg-bg px-4 py-3 sm:-mx-8 sm:px-8">
        <div className="flex flex-wrap items-center gap-2">
          <div className="relative min-w-56 flex-1 sm:max-w-md">
            <Icon name="search" className="pointer-events-none absolute top-1/2 left-3 size-3.5 -translate-y-1/2 text-faint" />
            <input
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder={t("搜索主机、IP、端口、规则、出站链路或进程")}
              aria-label={t("搜索主机、IP、端口、规则、出站链路或进程")}
              className={cn(inputCls, "h-8 py-0 pr-8 pl-8 text-[12px]")}
            />
            {query && (
              <button
                type="button"
                onClick={() => setQuery("")}
                aria-label={t("清除搜索")}
                className="absolute top-1/2 right-2 grid size-5 -translate-y-1/2 place-items-center rounded text-faint transition-colors hover:bg-panel-2 hover:text-fg"
              >
                <Icon name="x" className="size-3" />
              </button>
            )}
          </div>
          <Segmented
            value={view}
            onChange={setView}
            size="sm"
            ariaLabel={t("查看方式")}
            options={[
              { id: "conns", label: t("连接") },
              { id: "processes", label: t("按进程") },
            ]}
          />
          <span className="text-[12px] text-muted tabular-nums">
            {hasFilters
              ? t("匹配 {n} 条", { n: filtered.length })
              : view === "processes"
                ? t("共 {n} 个进程 · {m} 条连接", { n: groups.length, m: list.length })
                : t("共 {n} 条连接", { n: list.length })}
          </span>
          <div className="ml-auto flex items-center gap-1.5">
            {captureOn && (
              <Badge tone="warn" dot title={t("抓包已开启，可在行末用眼睛按钮把应用或域名排除在抓包之外")}>
                {t("抓包中")}
              </Badge>
            )}
            <button type="button" onClick={() => void manualRefresh()} className={smallBtnCls}>
              {refreshing ? <Spinner className="size-3.5" /> : <Icon name="refresh" className="size-3.5" />}
              {t("刷新")}
            </button>
          </div>
        </div>

        <div className="mt-2 flex flex-wrap items-center gap-x-3 gap-y-1.5">
          <label className="flex min-w-0 items-center gap-1.5">
            <span className="shrink-0 text-[11px] text-faint">{t("进程")}</span>
            <Select
              value={procFilter}
              onChange={(e) => setProcFilter(e.target.value)}
              aria-label={t("按进程筛选")}
              className="w-44 [&_select]:h-8 [&_select]:text-[12px]"
            >
              <option value="">{t("全部进程")}</option>
              {processFacets.map((f) => (
                <option key={f.id} value={f.id}>
                  {f.label} · {f.count}
                </option>
              ))}
            </Select>
          </label>
          <label className="flex min-w-0 items-center gap-1.5">
            <span className="shrink-0 text-[11px] text-faint">{t("出口")}</span>
            <Select
              value={outFilter}
              onChange={(e) => setOutFilter(e.target.value)}
              aria-label={t("按出口筛选")}
              className="w-44 [&_select]:h-8 [&_select]:text-[12px]"
            >
              <option value="">{t("全部出口")}</option>
              {outboundFacets.map((f) => (
                <option key={f.id} value={f.id}>
                  {f.label} · {f.count}
                </option>
              ))}
            </Select>
          </label>
          <label className="flex min-w-0 items-center gap-1.5">
            <span className="shrink-0 text-[11px] text-faint">{t("排序")}</span>
            <Select
              value={view === "conns" ? connSort : groupSort}
              onChange={(e) =>
                view === "conns" ? setConnSort(e.target.value as SortKey) : setGroupSort(e.target.value as SortKey)
              }
              aria-label={t("排序")}
              className="w-32 [&_select]:h-8 [&_select]:text-[12px]"
            >
              {(view === "conns" ? CONN_SORTS : GROUP_SORTS).map((s) => (
                <option key={s.id} value={s.id}>
                  {t(s.label)}
                </option>
              ))}
            </Select>
          </label>
          {hasFilters && (
            <button type="button" onClick={clearFilters} className={cn(ghostBtnCls, "h-7 px-2 text-[12px]")}>
              <Icon name="x" className="size-3" />
              {t("清除筛选")}
            </button>
          )}
        </div>
      </div>

      {!running ? (
        <EmptyState
          icon={<Icon name="activity" className="size-5" />}
          title={t("代理未运行")}
          description={t("开启代理后，这里会实时显示活动的连接、发起进程、命中规则与出站链路。")}
        />
      ) : list.length === 0 ? (
        <p className="rounded-[var(--radius-card)] border border-dashed border-line px-4 py-10 text-center text-[13px] text-muted">
          {t("暂无活动连接。")}
        </p>
      ) : filtered.length === 0 ? (
        <div className="rounded-[var(--radius-card)] border border-dashed border-line px-4 py-10 text-center">
          <p className="text-[13px] text-muted">{t("没有符合筛选条件的连接。")}</p>
          <button type="button" onClick={clearFilters} className={cn(smallBtnCls, "mt-3")}>
            {t("清除筛选")}
          </button>
        </div>
      ) : view === "processes" ? (
        <Card bodyClassName="p-0">
          <div className="hidden gap-4 border-b border-line px-4 py-2 text-[11px] font-medium text-faint md:grid md:grid-cols-[minmax(0,1.7fr)_auto_minmax(0,1.1fr)_auto_auto]">
            <span>{t("应用 / 进程")}</span>
            <span className="text-right">{t("连接数")}</span>
            <span>{t("出站链路")}</span>
            <span className="text-right">{t("流量")}</span>
            <span />
          </div>
          <ul className="divide-y divide-line">
            {shownGroups.map((g) => (
              <ProcessGroupRow
                key={g.key}
                group={g}
                expanded={expandedGroups.includes(g.key)}
                onToggle={() => toggleGroup(g.key)}
                onSplit={() => openGroupSplit(g)}
                onSplitConn={openConnSplit}
                capture={captureState}
              />
            ))}
          </ul>
          {groups.length > shownGroups.length && (
            <p className="border-t border-line px-4 py-2 text-[11px] text-faint">
              {t("仅显示前 {n} 个进程", { n: shownGroups.length })}
            </p>
          )}
        </Card>
      ) : (
        <Card bodyClassName="p-0">
          <div className="hidden gap-4 border-b border-line px-4 py-2 text-[11px] font-medium text-faint md:grid md:grid-cols-[minmax(0,1.6fr)_minmax(0,1.1fr)_minmax(0,1fr)_auto_auto]">
            <span>{t("主机")}</span>
            <span>{t("规则")}</span>
            <span>{t("出站链路")}</span>
            <span className="text-right">{t("流量")}</span>
            <span />
          </div>
          <ul className="divide-y divide-line">
            {shown.map((c) => (
              <ConnectionRow
                key={c.id}
                c={c}
                onPickProcess={pickProcess}
                onSplit={() => openConnSplit(c)}
                capture={captureState}
              />
            ))}
          </ul>
          {filtered.length > shown.length && (
            <p className="border-t border-line px-4 py-2 text-[11px] text-faint">
              {t("仅显示前 {n} 条", { n: shown.length })}
            </p>
          )}
        </Card>
      )}

      <p className="mt-3 px-1 text-[11px] text-pretty leading-relaxed text-faint">
        {t("搜索支持多个关键词（空格分隔，同时匹配）；可以按进程与出口筛选，按流量、时长或出口排序。切到「按进程」可按应用一键分流，行末的「分流」则能直接为这条连接添加规则——规则会加到当前路由策略顶部并立即生效。")}
      </p>

      {captureOn && (
        <p className="mt-1 px-1 text-[11px] text-pretty leading-relaxed text-faint">
          {t("抓包已开启：证书固定（SSL pinning）的应用可能无法正常连接。按进程视图点行末的眼睛按钮可让整个应用跳过 mitmproxy；在连接视图点连接行末的眼睛则只跳过该域名或 IP，流量仍按正常路由转发。")}
        </p>
      )}

      {splitTarget && <SplitDialog target={splitTarget} onClose={() => setSplitTarget(null)} onDone={splitDone} />}
    </div>
  );
}
