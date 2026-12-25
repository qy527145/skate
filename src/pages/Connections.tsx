import { useCallback, useEffect, useMemo, useState } from "react";
import {
  GroupsService,
  RuntimeService,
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
import { Icon } from "../components/Icon";
import { Modal } from "../components/Modal";
import { useConfirm } from "../components/Confirm";
import { Alert, Segmented, Select, Spinner, cn, inputCls, primaryBtnCls, smallBtnCls } from "../components/ui";
import { useRuntime } from "../stores/useRuntime";
import { errorMessage, formatBytes } from "../lib/format";
import { localID } from "../lib/strategy";
import { useT } from "../lib/i18n";

const MAX_ROWS = 200;
const VIEW_KEY = "skate.connections.view";

type ViewMode = "conns" | "processes";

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
    const bundle = appBundle(c.processPath);
    const base = processBase(c.processPath);
    const key = bundle ? `app:${bundle.root}` : base ? `proc:${base.toLowerCase()}` : "unknown";
    let g = map.get(key);
    if (!g) {
      g = {
        key,
        kind: bundle ? "app" : base ? "process" : "unknown",
        name: bundle ? bundle.name : base || unknownLabel,
        appRoot: bundle?.root,
        paths: [],
        processNames: [],
        conns: [],
        upload: 0,
        download: 0,
        chains: [],
        rule: "—",
      };
      map.set(key, g);
      chainCounts.set(key, new Map());
      ruleCounts.set(key, new Map());
    }
    g.conns.push(c);
    g.upload += c.upload ?? 0;
    g.download += c.download ?? 0;
    if (c.processPath && !g.paths.includes(c.processPath)) g.paths.push(c.processPath);
    if (base && !g.processNames.includes(base)) g.processNames.push(base);
    const chain = connChain(c);
    const chainMap = chainCounts.get(key)!;
    chainMap.set(chain, (chainMap.get(chain) ?? 0) + 1);
    const rule = connRule(c);
    const ruleMap = ruleCounts.get(key)!;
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

function groupPathLabel(g: ProcGroup, t: (s: string, vars?: Record<string, string | number>) => string) {
  if (g.kind === "unknown") return t("内核没有识别到发起连接的进程");
  if (g.kind === "app") return g.appRoot ?? "";
  if (g.paths.length > 1) return t("{path} 等 {n} 个可执行文件", { path: g.paths[0] ?? "", n: g.paths.length });
  return g.paths[0] ?? g.name;
}

function ProcessChip({ path, onPick }: { path?: string; onPick?: (name: string) => void }) {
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
  return (
    <button
      type="button"
      title={t("点击按进程「{name}」筛选", { name })}
      onClick={() => onPick(name)}
      className={cn(cls, "transition-colors hover:border-accent/45 hover:text-fg")}
    >
      {inner}
    </button>
  );
}

function ConnectionRow({ c, onPickProcess }: { c: Connection; onPickProcess?: (name: string) => void }) {
  const rule = connRule(c);
  const chain = connChain(c);
  const meta = [c.type, c.sourceIp ? `${c.sourceIp}${c.sourcePort ? `:${c.sourcePort}` : ""}` : undefined]
    .filter(Boolean)
    .join(" · ");
  return (
    <li className="grid gap-1.5 px-4 py-2.5 text-[12px] transition-colors hover:bg-panel-2/40 md:grid-cols-[minmax(0,1.6fr)_minmax(0,1.1fr)_minmax(0,1fr)_auto] md:items-center md:gap-4">
      <div className="min-w-0">
        <div className="flex items-center gap-1.5">
          <span className="shrink-0 rounded border border-line bg-panel-2/60 px-1 py-0.5 font-mono text-[10px] uppercase text-muted">
            {c.network || "—"}
          </span>
          <span className="truncate font-mono text-[12px] text-fg">{connAddress(c)}</span>
        </div>
        {(c.processPath || meta) && (
          <div className="mt-0.5 flex min-w-0 items-center gap-1.5 text-[11px] text-faint">
            <ProcessChip path={c.processPath} onPick={onPickProcess} />
            {meta && <span className="truncate">{meta}</span>}
          </div>
        )}
      </div>
      <div className="min-w-0 truncate text-muted" title={rule}>
        {rule}
      </div>
      <div className="min-w-0 truncate font-mono text-[11px] text-muted" title={chain}>
        {chain}
      </div>
      <div className="shrink-0 font-mono text-[11px] whitespace-nowrap text-muted tabular-nums md:text-right">
        ↑ {formatBytes(c.upload ?? 0)} · ↓ {formatBytes(c.download ?? 0)}
      </div>
    </li>
  );
}

interface ScopeOption {
  id: string;
  label: string;
  hint?: string;
  match: Match;
  line: string;
}

function scopeOptions(g: ProcGroup, t: (s: string, vars?: Record<string, string | number>) => string): ScopeOption[] {
  const out: ScopeOption[] = [];
  if (g.kind === "app" && g.appRoot) {
    const re = `^${escapeRegex(g.appRoot)}/`;
    out.push({
      id: "app",
      label: t("整个应用"),
      hint: g.appRoot,
      match: { type: "process_path_regex", values: [re] },
      line: `PROCESS-PATH-REGEX,${re}`,
    });
  }
  for (const name of g.processNames) {
    out.push({
      id: `proc:${name}`,
      label: t("仅进程 {name}", { name }),
      hint: name,
      match: { type: "process_name", values: [name] },
      line: `PROCESS-NAME,${name}`,
    });
  }
  return out;
}

function sameMatch(a: Match, b: Match) {
  if (a.type !== b.type) return false;
  const norm = (m: Match) => [...(m.values ?? []).map((v) => v.trim())].sort().join("\u0000");
  return norm(a) === norm(b) && (a.value ?? "").trim() === (b.value ?? "").trim();
}

/** SplitDialog adds a process/app rule to the active routing strategy. */
function SplitDialog({
  group,
  onClose,
  onDone,
}: {
  group: ProcGroup;
  onClose: () => void;
  onDone: (message: string) => void;
}) {
  const { t } = useT();
  const [load, setLoad] = useState<{ groups: GroupSummary[]; strategy: Strategy } | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [scopeID, setScopeID] = useState("");
  const [actionType, setActionType] = useState<"direct" | "reject" | "proxy">("direct");
  const [groupId, setGroupId] = useState("");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const scopes = useMemo(() => scopeOptions(group, t), [group, t]);
  const scope = scopes.find((s) => s.id === scopeID) ?? scopes[0];

  useEffect(() => {
    setScopeID(scopes[0]?.id ?? "");
  }, [scopes]);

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

  const target =
    actionType === "direct"
      ? "DIRECT"
      : actionType === "reject"
        ? "REJECT"
        : (load?.groups.find((g) => g.id === groupId)?.name ?? "");

  const preview = scope ? `${scope.line},${target || t("代理组")}` : "";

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
      const base = t("已为「{name}」添加分流规则，新连接立即生效。", { name: group.name });
      onDone(replaced > 0 ? `${base} ${t("已替换 {n} 条同条件规则。", { n: replaced })}` : base);
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal
      title={t("为「{name}」分流", { name: group.name })}
      onClose={onClose}
      size="sm"
      footer={
        <>
          <button type="button" onClick={onClose} className={smallBtnCls}>
            {t("取消")}
          </button>
          <button
            type="button"
            onClick={() => void apply()}
            disabled={saving || !load || !scope}
            className={primaryBtnCls}
          >
            {saving ? <Spinner className="size-3.5" /> : <Icon name="plus" className="size-3.5" />}
            {t("添加规则")}
          </button>
        </>
      }
    >
      <div className="space-y-4">
        <p className="text-[12px] leading-relaxed text-muted">
          {t("把这一类流量固定交给指定出口。规则会加到当前路由策略顶部，保存后立即热重载内核。")}
        </p>

        <div>
          <p className="mb-1.5 text-[12px] font-medium text-muted">{t("匹配范围")}</p>
          <div role="radiogroup" aria-label={t("匹配范围")} className="space-y-1.5">
            {scopes.map((s) => {
              const active = scope?.id === s.id;
              return (
                <button
                  key={s.id}
                  type="button"
                  role="radio"
                  aria-checked={active}
                  onClick={() => setScopeID(s.id)}
                  className={cn(
                    "flex w-full min-w-0 items-center gap-2 rounded-lg border px-3 py-2 text-left transition-colors",
                    active
                      ? "border-accent/50 bg-accent/8"
                      : "border-line-strong bg-panel-2/40 hover:border-accent/35",
                  )}
                >
                  <span
                    className={cn(
                      "grid size-3.5 shrink-0 place-items-center rounded-full border",
                      active ? "border-accent" : "border-line-strong",
                    )}
                  >
                    {active && <span className="size-1.5 rounded-full bg-accent" />}
                  </span>
                  <span className="min-w-0 flex-1">
                    <span className="block truncate text-[13px] text-fg">{s.label}</span>
                    {s.hint && (
                      <span className="block truncate font-mono text-[11px] text-faint" title={s.hint}>
                        {s.hint}
                      </span>
                    )}
                  </span>
                </button>
              );
            })}
          </div>
        </div>

        <div>
          <p className="mb-1.5 text-[12px] font-medium text-muted">{t("去向")}</p>
          <Segmented
            value={actionType}
            onChange={setActionType}
            fill
            ariaLabel={t("去向")}
            options={[
              { id: "direct", label: t("直连") },
              { id: "reject", label: t("拒绝") },
              { id: "proxy", label: t("代理组") },
            ]}
          />
          {actionType === "proxy" && (
            <div className="mt-2">
              {load && load.groups.length > 0 ? (
                <Select value={groupId} onChange={(e) => setGroupId(e.target.value)} aria-label={t("代理组")}>
                  {load.groups.map((g) => (
                    <option key={g.id} value={g.id}>
                      {g.name}
                    </option>
                  ))}
                </Select>
              ) : (
                <p className="text-[11px] text-faint">{t("当前没有可用的代理组。")}</p>
              )}
            </div>
          )}
        </div>

        <div className="rounded-lg border border-line bg-panel-2/40 px-3 py-2">
          <p className="text-[11px] text-faint">
            {load
              ? t("将添加到路由策略「{name}」顶部，优先于其它规则：", { name: load.strategy.name })
              : t("正在读取当前路由策略…")}
          </p>
          <code className="mt-1 block break-all font-mono text-[11px] text-muted">{preview}</code>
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
}: {
  group: ProcGroup;
  expanded: boolean;
  onToggle: () => void;
  onSplit: () => void;
}) {
  const { t } = useT();
  const pathLabel = groupPathLabel(group, t);
  const topChain = group.chains[0];
  const chains =
    topChain && group.chains.length > 1 ? `${topChain} +${group.chains.length - 1}` : (topChain ?? "—");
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
        <span className="truncate font-mono text-[11px] text-muted" title={chains}>
          {chains}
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
            <ConnectionRow key={c.id} c={c} />
          ))}
        </ul>
      )}
    </li>
  );
}

function readView(): ViewMode {
  try {
    return localStorage.getItem(VIEW_KEY) === "processes" ? "processes" : "conns";
  } catch {
    return "conns";
  }
}

export function Connections() {
  const { t } = useT();
  const confirm = useConfirm();
  const runtime = useRuntime();
  const running = runtime.status?.running ?? false;
  const [snapshot, setSnapshot] = useState<ConnectionsSnapshot | null>(null);
  const [query, setQuery] = useState("");
  const [view, setView] = useState<ViewMode>(readView);
  const [refreshing, setRefreshing] = useState(false);
  const [closing, setClosing] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [expandedGroups, setExpandedGroups] = useState<string[]>([]);
  const [splitTarget, setSplitTarget] = useState<ProcGroup | null>(null);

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

  const list = snapshot?.connections ?? [];

  const filtered = useMemo(() => {
    const tokens = query.trim().toLowerCase().split(/\s+/).filter(Boolean);
    if (tokens.length === 0) return list;
    return list.filter((c) => {
      const hay = connSearchText(c);
      return tokens.every((tok) => hay.includes(tok));
    });
  }, [list, query]);

  const groups = useMemo(() => groupByProcess(filtered, t("未知进程")), [filtered, t]);

  const shown = filtered.slice(0, MAX_ROWS);
  const shownGroups = groups.slice(0, MAX_ROWS);

  const pickProcess = useCallback((name: string) => {
    setQuery(name);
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

  const splitDone = (message: string) => {
    setSplitTarget(null);
    setNotice(message);
  };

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
            {query.trim()
              ? t("匹配 {n} 条", { n: filtered.length })
              : view === "processes"
                ? t("共 {n} 个进程 · {m} 条连接", { n: groups.length, m: list.length })
                : t("共 {n} 条连接", { n: list.length })}
          </span>
          <div className="ml-auto flex items-center gap-1.5">
            <button type="button" onClick={() => void manualRefresh()} className={smallBtnCls}>
              {refreshing ? <Spinner className="size-3.5" /> : <Icon name="refresh" className="size-3.5" />}
              {t("刷新")}
            </button>
          </div>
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
        <p className="rounded-[var(--radius-card)] border border-dashed border-line px-4 py-10 text-center text-[13px] text-muted">
          {t("没有符合搜索条件的连接。")}
        </p>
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
                onSplit={() => {
                  setNotice(null);
                  setSplitTarget(g);
                }}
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
          <div className="hidden gap-4 border-b border-line px-4 py-2 text-[11px] font-medium text-faint md:grid md:grid-cols-[minmax(0,1.6fr)_minmax(0,1.1fr)_minmax(0,1fr)_auto]">
            <span>{t("主机")}</span>
            <span>{t("规则")}</span>
            <span>{t("出站链路")}</span>
            <span className="text-right">{t("流量")}</span>
          </div>
          <ul className="divide-y divide-line">
            {shown.map((c) => (
              <ConnectionRow key={c.id} c={c} onPickProcess={pickProcess} />
            ))}
          </ul>
          {filtered.length > shown.length && (
            <p className="border-t border-line px-4 py-2 text-[11px] text-faint">
              {t("仅显示前 {n} 条", { n: shown.length })}
            </p>
          )}
        </Card>
      )}

      <p className="mt-3 px-1 text-[11px] leading-relaxed text-faint">
        {t("搜索支持多个关键词（空格分隔，同时匹配）；可按主机、IP、端口、规则、出站链路或进程名定位。切到「按进程」可以把同一个应用（macOS 按 .app 归类）的流量一键分流，规则会加到当前路由策略顶部并立即生效。")}
      </p>

      {splitTarget && <SplitDialog group={splitTarget} onClose={() => setSplitTarget(null)} onDone={splitDone} />}
    </div>
  );
}
