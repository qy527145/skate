import { useCallback, useEffect, useId, useMemo, useState, type ReactNode } from "react";
import {
  NodesService,
  RuntimeService,
  SettingsService,
  StrategiesService,
  type ConnectionsSnapshot,
  type GroupView,
  type NodeTest,
  type StrategyDetail,
  type StrategySummary,
  type Subscription,
  type TrafficSample,
} from "../mygo";
import { Card, PageHeader } from "../components/Card";
import { Modal } from "../components/Modal";
import { NodeList } from "../components/NodeList";
import { Toggle } from "../components/Toggle";
import { Icon } from "../components/Icon";
import {
  Alert,
  Badge,
  CopyButton,
  IconButton,
  PortInput,
  Skeleton,
  Spinner,
  cn,
  primaryBtnCls,
  smBtn,
  smallBtnCls,
} from "../components/ui";
import type { PageId } from "../components/Sidebar";
import { useRuntime } from "../stores/useRuntime";
import { errorMessage, formatBytes, formatRate, formatTime } from "../lib/format";
import { t, useT } from "../lib/i18n";

const GROUP_TYPE_LABEL: Record<string, string> = {
  select: "手动选择",
  "url-test": "自动测优",
  fallback: "故障转移",
  "load-balance": "自动测优",
  selector: "手动选择",
  urltest: "自动测优",
};

function kindOfGroup(g: GroupView): "select" | "auto" | "fallback" {
  if (g.type === "fallback") return "fallback";
  if (g.type === "url-test" || g.type === "load-balance" || g.type === "urltest") return "auto";
  return "select";
}

function DelayBadge({ test }: { test?: NodeTest }) {
  if (!test) return null;
  if (test.error) {
    return (
      <Badge tone="danger" className="rounded-md px-1.5 py-0 text-[10px]">
        {t("失败")}
      </Badge>
    );
  }
  if (!(test.value > 0)) return null;
  const tone = test.value <= 200 ? "ok" : test.value <= 500 ? "warn" : "danger";
  return (
    <Badge tone={tone} className="rounded-md px-1.5 py-0 font-mono text-[10px] tabular-nums">
      {Math.round(test.value)} ms
    </Badge>
  );
}

function GroupRow({
  group,
  busy,
  pendingNodeId,
  tests,
  onSelect,
}: {
  group: GroupView;
  busy: boolean;
  pendingNodeId: string | null;
  tests: Record<string, Record<string, NodeTest>>;
  onSelect: (groupID: string, nodeID: string) => void;
}) {
  const members = group.members ?? [];
  const kind = kindOfGroup(group);
  const isSelect = kind === "select" || kind === "fallback";
  if (!isSelect) {
    return (
      <li className="flex flex-wrap items-center gap-x-4 gap-y-2 py-3 first:pt-0 last:pb-0">
        <div className="min-w-0 flex-1 basis-40">
          <div className="flex flex-wrap items-center gap-2">
            <span className="truncate text-[13px] font-medium text-fg">{group.name}</span>
            <Badge tone="cyan">{t(GROUP_TYPE_LABEL[group.type] ?? group.type)}</Badge>
            <span className="text-[11px] text-faint">{t("{n} 个节点", { n: members.length })}</span>
          </div>
          <p className="mt-1 truncate text-[11px] text-muted">
            {t("当前")} <span className="font-medium text-fg">{group.now || "—"}</span>
          </p>
        </div>
        <Badge
          tone="neutral"
          className="max-w-full truncate rounded-lg px-2.5 py-1 font-mono text-[12px] sm:max-w-64"
        >
          {group.now || "—"}
        </Badge>
      </li>
    );
  }
  const options = members
    .filter((m) => !!m.nodeId)
    .map((m) => ({
      id: m.nodeId ?? "",
      name: m.name,
      meta: <DelayBadge test={tests[m.nodeId ?? ""]?.delay} />,
    }));
  return (
    <li className="py-3 first:pt-0 last:pb-0">
      <div className="flex flex-wrap items-center gap-2">
        <span className="truncate text-[13px] font-medium text-fg">{group.name}</span>
        <Badge tone={kind === "fallback" ? "ok" : "accent"}>{t(GROUP_TYPE_LABEL[group.type] ?? group.type)}</Badge>
        <span className="text-[11px] text-faint">{t("{n} 个节点", { n: members.length })}</span>
        <span className="ml-auto text-[11px] text-muted">{t("点击节点即可切换")}</span>
      </div>
      {members.length > 0 ? (
        <NodeList
          className="mt-2"
          value={group.nowNodeId ?? ""}
          options={options}
          onChange={(nodeID) => {
            onSelect(group.id, nodeID);
          }}
          disabled={busy}
          pending={pendingNodeId}
          ariaLabel={t("切换「{name}」的节点", { name: group.name })}
          maxHeightClassName="max-h-48"
        />
      ) : (
        <div className="mt-2">
          <Badge tone="warn">{t("组内没有可用节点")}</Badge>
        </div>
      )}
    </li>
  );
}

function TrafficSparkline({ samples }: { samples: TrafficSample[] }) {
  const id = useId().replace(/[^a-zA-Z0-9_-]/g, "");
  if (samples.length < 2) {
    return (
      <div className="mt-4 flex h-24 items-center justify-center rounded-xl border border-dashed border-line text-[12px] text-muted">
        {t("等待流量数据…")}
      </div>
    );
  }
  const w = 480;
  const h = 88;
  const max = Math.max(1, ...samples.map((s) => Math.max(s.up, s.down)));
  const linePoints = (key: "up" | "down") =>
    samples
      .map((s, i) => {
        const x = (i / Math.max(1, samples.length - 1)) * w;
        const y = h - 4 - (s[key] / max) * (h - 12);
        return `${x.toFixed(1)},${y.toFixed(1)}`;
      })
      .join(" ");
  const areaPoints = (key: "up" | "down") => `${linePoints(key)} ${w},${h} 0,${h}`;
  return (
    <svg viewBox={`0 0 ${w} ${h}`} preserveAspectRatio="none" className="mt-4 h-24 w-full" aria-hidden="true">
      <defs>
        <linearGradient id={`down-${id}`} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" stopColor="var(--color-accent)" stopOpacity="0.28" />
          <stop offset="100%" stopColor="var(--color-accent)" stopOpacity="0" />
        </linearGradient>
        <linearGradient id={`up-${id}`} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" stopColor="var(--color-ok)" stopOpacity="0.22" />
          <stop offset="100%" stopColor="var(--color-ok)" stopOpacity="0" />
        </linearGradient>
      </defs>
      {[0.25, 0.5, 0.75].map((f) => (
        <line
          key={f}
          x1="0"
          y1={h * f}
          x2={w}
          y2={h * f}
          stroke="var(--color-line)"
          strokeWidth="1"
          strokeDasharray="3 4"
          vectorEffect="non-scaling-stroke"
        />
      ))}
      <line x1="0" y1={h - 4} x2={w} y2={h - 4} stroke="var(--color-line-strong)" strokeWidth="1" vectorEffect="non-scaling-stroke" />
      <polygon points={areaPoints("down")} fill={`url(#down-${id})`} />
      <polygon points={areaPoints("up")} fill={`url(#up-${id})`} />
      <polyline
        points={linePoints("down")}
        fill="none"
        stroke="var(--color-accent)"
        strokeWidth="1.8"
        strokeLinejoin="round"
        strokeLinecap="round"
        vectorEffect="non-scaling-stroke"
      />
      <polyline
        points={linePoints("up")}
        fill="none"
        stroke="var(--color-ok)"
        strokeWidth="1.5"
        strokeDasharray="4 3"
        strokeLinejoin="round"
        strokeLinecap="round"
        vectorEffect="non-scaling-stroke"
      />
    </svg>
  );
}

function ConnectionsCard({
  running,
  snapshot,
  onCloseAll,
  closing,
}: {
  running: boolean;
  snapshot: ConnectionsSnapshot | null;
  onCloseAll: () => void;
  closing: boolean;
}) {
  const list = snapshot?.connections ?? [];
  const shown = list.slice(0, 50);
  return (
    <Card
      className="md:col-span-2"
      icon={<Icon name="activity" className="size-4" />}
      title={t("活动连接")}
      subtitle={running ? t("每 2 秒刷新，显示命中的规则与出站链路。") : t("开启代理后显示活动连接。")}
      actions={
        running && list.length > 0 ? (
          <button type="button" disabled={closing} onClick={onCloseAll} className={cn(smallBtnCls, smBtn)}>
            {t("关闭全部")}
          </button>
        ) : undefined
      }
    >
      {!running ? (
        <p className="text-[13px] text-muted">{t("开启代理后在这里显示各组与当前出口。")}</p>
      ) : list.length === 0 ? (
        <p className="text-[13px] text-muted">{t("暂无活动连接。")}</p>
      ) : (
        <>
          <div className="mb-1 text-[11px] text-faint">
            {t("活动连接")} · {list.length}
            {list.length > shown.length ? `（${t("仅显示前 50 条")}）` : ""}
          </div>
          <ul className="max-h-[420px] divide-y divide-line overflow-y-auto pr-1">
            {shown.map((c) => {
              const host = c.host || c.destIp || "—";
              const port = c.destPort ? `:${c.destPort}` : "";
              const rule = c.rule ? `${c.rule}${c.rulePayload ? `(${c.rulePayload})` : ""}` : "—";
              const chain = (c.chains ?? []).length > 0 ? [...(c.chains ?? [])].reverse().join(" → ") : "—";
              return (
                <li
                  key={c.id}
                  className="grid gap-1.5 py-2.5 text-[12px] md:grid-cols-[minmax(0,1.5fr)_minmax(0,1fr)_minmax(0,1fr)_auto] md:items-center md:gap-4"
                >
                  <div className="min-w-0">
                    <div className="flex items-center gap-1.5">
                      <span className="shrink-0 rounded border border-line bg-panel-2/60 px-1 py-0.5 font-mono text-[10px] uppercase text-muted">
                        {c.network || "—"}
                      </span>
                      <span className="truncate font-mono text-[12px] text-fg">
                        {host}
                        {port}
                      </span>
                    </div>
                    {(c.type || c.processPath) && (
                      <div className="mt-0.5 truncate text-[11px] text-faint">
                        {[c.type, c.processPath].filter(Boolean).join(" · ")}
                      </div>
                    )}
                  </div>
                  <div className="min-w-0 truncate text-muted" title={rule}>
                    {rule}
                  </div>
                  <div className="min-w-0 truncate font-mono text-[11px] text-muted" title={chain}>
                    {chain}
                  </div>
                  <div className="shrink-0 font-mono text-[11px] whitespace-nowrap text-muted tabular-nums">
                    ↑ {formatBytes(c.upload ?? 0)} · ↓ {formatBytes(c.download ?? 0)}
                  </div>
                </li>
              );
            })}
          </ul>
        </>
      )}
    </Card>
  );
}

export function Dashboard({ onNavigate }: { onNavigate?: (p: PageId) => void }) {
  useT();
  const runtime = useRuntime();
  const { status, error, busy, traffic, samples } = runtime;
  const [prefSystemProxy, setPrefSystemProxy] = useState(false);
  const [prefTun, setPrefTun] = useState(false);
  const [prefAllowLan, setPrefAllowLan] = useState(false);
  const [prefPort, setPrefPort] = useState(7890);
  const [prefLoaded, setPrefLoaded] = useState(false);
  const [strategies, setStrategies] = useState<StrategySummary[]>([]);
  const [connections, setConnections] = useState<ConnectionsSnapshot | null>(null);
  const [closingConns, setClosingConns] = useState(false);
  const [subs, setSubs] = useState<Subscription[]>([]);
  const [nodeTests, setNodeTests] = useState<Record<string, Record<string, NodeTest>>>({});
  const [offlineGroups, setOfflineGroups] = useState<GroupView[]>([]);
  const [nodePending, setNodePending] = useState<string | null>(null);
  const [portOpen, setPortOpen] = useState(false);
  const [portDraft, setPortDraft] = useState("");
  const [portError, setPortError] = useState<string | null>(null);
  const [portBusy, setPortBusy] = useState(false);
  const [subBusy, setSubBusy] = useState(false);
  const [lanBusy, setLanBusy] = useState(false);
  const [actionNotice, setActionNotice] = useState<{ tone: "ok" | "warn" | "danger"; text: string } | null>(null);

  useEffect(() => {
    SettingsService.all()
      .then((all) => {
        setPrefSystemProxy(all.systemProxy === "1");
        setPrefTun(all.tunMode === "1");
        setPrefAllowLan(all.allowLan === "1");
        const parsed = Number(all.mixedPort);
        setPrefPort(Number.isInteger(parsed) && parsed > 0 && parsed <= 65535 ? parsed : 7890);
        setPrefLoaded(true);
      })
      .catch(() => setPrefLoaded(true));
    NodesService.listSubscriptions()
      .then(setSubs)
      .catch(() => {});
    NodesService.listTests()
      .then(setNodeTests)
      .catch(() => {});
  }, []);

  const activeStrategy = status?.strategy ?? "";
  const loadStrategies = useCallback(async () => {
    try {
      setStrategies(await StrategiesService.list());
    } catch {
      // The list is only used for the switcher; keep the last known one.
    }
  }, []);
  useEffect(() => {
    void loadStrategies();
  }, [loadStrategies, activeStrategy]);

  const strategy = activeStrategy;
  const strategyMeta = useMemo(
    () => strategies.find((s) => s.id === strategy) ?? null,
    [strategies, strategy],
  );
  const running = status?.running ?? false;
  const sysSupported = status?.systemProxySupported ?? false;
  const sysChecked = running ? (status?.systemProxy ?? false) : prefLoaded && prefSystemProxy;
  const tunChecked = running ? (status?.tun ?? false) : prefLoaded && prefTun;
  const allowLanChecked = status?.allowLan ?? (prefLoaded && prefAllowLan);
  const currentPort = running && status?.mixedPort ? status.mixedPort : prefPort;
  const listenHost = allowLanChecked ? status?.lanIp || "0.0.0.0" : "127.0.0.1";
  const enabledSubs = subs.filter((s) => s.enabled).length;

  const loadOfflineGroups = useCallback(async (strategyID: string) => {
    if (!strategyID) {
      setOfflineGroups([]);
      return;
    }
    try {
      const detail: StrategyDetail = await StrategiesService.get(strategyID);
      const previews = new Map((detail.validation.groups ?? []).map((p) => [p.groupId, p.nodes ?? []]));
      const selections = detail.selections ?? {};
      const groups: GroupView[] = (detail.strategy.groups ?? [])
        .filter((g) => g.mode === "select")
        .map((g) => {
          const members = (previews.get(g.id) ?? []).map((n) => ({ nodeId: n.id, name: n.name }));
          const chosen = selections[g.id] || g.defaultNodeId || members[0]?.nodeId || "";
          const now = members.find((m) => m.nodeId === chosen)?.name ?? "";
          return {
            id: g.id,
            name: g.name,
            type: g.mode,
            now,
            nowNodeId: chosen,
            all: members.map((m) => m.name),
            members,
          };
        });
      setOfflineGroups(groups);
    } catch {
      setOfflineGroups([]);
    }
  }, []);

  useEffect(() => {
    if (running) {
      setOfflineGroups([]);
      return;
    }
    void loadOfflineGroups(activeStrategy);
  }, [running, activeStrategy, loadOfflineGroups]);

  useEffect(() => {
    if (!running) {
      setConnections(null);
      return;
    }
    let stopped = false;
    const load = async () => {
      try {
        const snap = await RuntimeService.connections();
        if (!stopped) setConnections(snap);
      } catch {
        // Keep the last snapshot if the kernel is reloading.
      }
    };
    void load();
    const timer = window.setInterval(() => void load(), 2000);
    return () => {
      stopped = true;
      window.clearInterval(timer);
    };
  }, [running]);

  const toggleProxy = async () => {
    if (running) {
      await runtime.stop();
    } else {
      await runtime.start(strategy, prefSystemProxy);
    }
  };
  const toggleSystemProxy = async () => {
    if (!sysSupported) return;
    if (running) {
      await runtime.setSystemProxy(!status?.systemProxy);
    } else {
      const next = !prefSystemProxy;
      setPrefSystemProxy(next);
      void SettingsService.set("systemProxy", next ? "1" : "0").catch(() => {});
    }
  };

  const toggleTun = async () => {
    if (running) {
      const res = await runtime.setTun(!status?.tun);
      if (res) setPrefTun(!!res.tun);
    } else {
      const next = !prefTun;
      setPrefTun(next);
      void SettingsService.set("tunMode", next ? "1" : "0").catch(() => {});
    }
  };

  const openPortModal = () => {
    setPortDraft(String(currentPort));
    setPortError(null);
    setPortOpen(true);
  };

  const savePort = async () => {
    const port = Number(portDraft);
    if (!Number.isInteger(port) || port <= 0 || port > 65535) {
      setPortError(t("混合端口需为 1–65535 的整数。"));
      return;
    }
    setPortBusy(true);
    setPortError(null);
    try {
      await RuntimeService.setMixedPort(port);
      setPrefPort(port);
      await runtime.refresh();
      setPortOpen(false);
      setActionNotice({
        tone: "ok",
        text: running
          ? t("混合端口已切换为 {port}", { port })
          : t("混合端口已保存为 {port}，下次开启代理时生效", { port }),
      });
    } catch (e) {
      setPortError(errorMessage(e));
    } finally {
      setPortBusy(false);
    }
  };

  const toggleAllowLan = async () => {
    const next = !allowLanChecked;
    setLanBusy(true);
    setActionNotice(null);
    try {
      const res = await runtime.setAllowLan(next);
      if (res) {
        setPrefAllowLan(!!res.allowLan);
        setActionNotice({
          tone: "ok",
          text: res.allowLan ? t("局域网可见已开启") : t("局域网可见已关闭"),
        });
      }
    } finally {
      setLanBusy(false);
    }
  };

  const refreshSubscriptions = async () => {
    setSubBusy(true);
    setActionNotice(null);
    try {
      const results = await NodesService.refreshSubscriptions(false);
      const ok = results.filter((r) => r.ok);
      const failed = results.filter((r) => !r.ok);
      if (results.length === 0) {
        setActionNotice({ tone: "warn", text: t("没有启用的订阅可更新。") });
      } else if (failed.length === 0) {
        const totalNodes = ok.reduce((sum, r) => sum + (r.nodeCount ?? 0), 0);
        setActionNotice({
          tone: "ok",
          text: t("已更新 {n} 个订阅，共 {nodes} 个节点。", { n: ok.length, nodes: totalNodes }),
        });
      } else {
        setActionNotice({
          tone: failed.length === results.length ? "danger" : "warn",
          text: t("更新完成：{ok} 个成功，{fail} 个失败（{names}）", {
            ok: ok.length,
            fail: failed.length,
            names: failed.map((f) => `${f.name}${f.error ? `：${f.error}` : ""}`).join("；"),
          }),
        });
      }
      await runtime.refresh();
      const [subsList, tests] = await Promise.all([
        NodesService.listSubscriptions().catch(() => null),
        NodesService.listTests().catch(() => null),
      ]);
      if (subsList) setSubs(subsList);
      if (tests) setNodeTests(tests);
      if (!running && activeStrategy) void loadOfflineGroups(activeStrategy);
    } catch (e) {
      setActionNotice({ tone: "danger", text: errorMessage(e) });
    } finally {
      setSubBusy(false);
    }
  };

  const selectNode = async (groupID: string, nodeID: string) => {
    if (!activeStrategy) return;
    setNodePending(nodeID);
    setActionNotice(null);
    try {
      await StrategiesService.selectNode(activeStrategy, groupID, nodeID);
      await runtime.refresh();
      if (!running) await loadOfflineGroups(activeStrategy);
    } catch (e) {
      setActionNotice({ tone: "danger", text: errorMessage(e) });
    } finally {
      setNodePending(null);
    }
  };

  const closeAllConnections = async () => {
    if (!window.confirm(t("关闭全部活动连接？"))) return;
    setClosingConns(true);
    try {
      await RuntimeService.closeAllConnections();
      const snap = await RuntimeService.connections();
      setConnections(snap);
    } catch (e) {
      runtime.setError(e instanceof Error ? e.message : String(e));
    } finally {
      setClosingConns(false);
    }
  };

  const phaseLabel = status?.phase === "probing" ? t("测试中") : running ? t("运行中") : t("未运行");
  const phaseTone = status?.phase === "probing" ? "warn" : running ? "ok" : "neutral";

  return (
    <div className="mx-auto w-full max-w-5xl min-w-0 px-4 py-6 sm:px-8 sm:py-8">
      <PageHeader
        icon={<Icon name="dashboard" className="size-4" />}
        title={t("总览")}
        subtitle={t("代理状态、当前策略与出口一目了然。")}
      />

      {(error || status?.lastError) && (
        <div className="mb-4">
          <Alert tone="danger">{error || status?.lastError}</Alert>
        </div>
      )}
      {status?.systemProxyRecovered && (
        <div className="mb-4">
          <Alert tone="warn">{t("检测到上次异常退出残留的系统代理设置，已恢复为原有状态。")}</Alert>
        </div>
      )}
      {actionNotice && (
        <div className="mb-4">
          <Alert tone={actionNotice.tone} onDismiss={() => setActionNotice(null)} dismissLabel={t("关闭")}>
            {actionNotice.text}
          </Alert>
        </div>
      )}

      {!status ? (
        <div className="grid gap-4 md:grid-cols-2">
          <Skeleton className="h-56 md:col-span-2" />
          <Skeleton className="h-64" />
          <Skeleton className="h-64" />
        </div>
      ) : (
        <div className="grid gap-4 md:grid-cols-2">
          {/* Control deck */}
          <section className="relative overflow-hidden rounded-[var(--radius-card)] border border-accent/20 bg-panel/85 shadow-card backdrop-blur-sm md:col-span-2">
            <div className="pointer-events-none absolute -top-32 -right-24 size-80 rounded-full bg-accent/20 blur-3xl" />
            <div className="pointer-events-none absolute -bottom-28 -left-20 size-64 rounded-full bg-cyan/10 blur-3xl" />
            <div className="relative grid gap-6 p-5 lg:grid-cols-[minmax(0,1fr)_320px]">
              <div className="flex flex-col gap-5">
                <div className="flex items-center gap-4">
                  <span className="relative grid size-[68px] shrink-0 place-items-center">
                    {running && (
                      <span className="animate-ping-ring absolute inset-0 rounded-full bg-ok/25" aria-hidden="true" />
                    )}
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() => void toggleProxy()}
                      aria-label={running ? t("停止代理") : t("开启代理")}
                      title={running ? t("停止代理") : t("开启代理")}
                      className={cn(
                        "relative grid size-[68px] place-items-center rounded-full text-white ring-1 ring-white/20 transition-[transform,filter,box-shadow] duration-200 hover:brightness-110 active:scale-[0.95] disabled:cursor-not-allowed disabled:opacity-60",
                        running
                          ? "bg-gradient-to-br from-ok to-cyan shadow-[0_12px_34px_-8px_var(--color-ok)]"
                          : "bg-gradient-to-br from-accent to-cyan shadow-[0_12px_34px_-8px_var(--color-accent)]",
                      )}
                    >
                      <Icon name="power" className="size-7" strokeWidth={2.1} />
                    </button>
                  </span>
                  <div className="min-w-0">
                    <div className="flex flex-wrap items-center gap-2">
                      <h2 className="text-[20px] leading-tight font-semibold tracking-tight text-fg">
                        {running ? t("代理运行中") : phaseLabel}
                      </h2>
                      <Badge tone={phaseTone} dot>
                        {phaseLabel}
                      </Badge>
                      {running && status.tun && <Badge tone="cyan">TUN</Badge>}
                    </div>
                    <div className="mt-1.5 flex flex-wrap items-center gap-2 text-[12px] text-muted">
                      <span
                        className={cn(
                          "rounded-md border border-line bg-bg/50 px-2 py-0.5 font-mono text-[12px] tabular-nums",
                          running ? "text-fg" : "text-muted",
                        )}
                      >
                        {listenHost}:{currentPort}
                      </span>
                      <CopyButton text={`${listenHost}:${currentPort}`} label={t("复制端口")} />
                      <IconButton icon="edit" label={t("修改端口")} size="sm" onClick={openPortModal} />
                      <span>{running ? t("本地混合端口") : t("本地混合端口（下次启动使用）")}</span>
                      {allowLanChecked && <Badge tone="cyan">{t("局域网可见")}</Badge>}
                    </div>
                    <p className="mt-2 text-[12px] leading-relaxed text-muted">
                      {running ? t("点击电源按钮可停止代理。") : t("点击电源按钮开启代理。")}
                    </p>
                  </div>
                </div>

                <div>
                  <div className="flex items-center gap-1.5 text-[12px] font-medium text-muted">
                    <Icon name="route" className="size-3.5" />
                    {t("策略")}
                  </div>
                  <div className="mt-2 flex flex-wrap gap-1.5">
                    {strategies.map((s) => {
                      const active = strategy === s.id;
                      return (
                        <button
                          key={s.id}
                          type="button"
                          disabled={busy}
                          onClick={() => void runtime.setStrategy(s.id)}
                          title={s.description || s.name}
                          aria-pressed={active}
                          className={cn(
                            "inline-flex items-center gap-1.5 rounded-lg border px-3 py-1.5 text-[12px] font-medium transition-[background-color,border-color,color,box-shadow] duration-150 disabled:opacity-50",
                            active
                              ? "border-accent/50 bg-accent/10 text-accent shadow-[0_0_16px_-6px_var(--color-accent)]"
                              : "border-line bg-panel-2/50 text-muted hover:border-line-strong hover:text-fg",
                          )}
                        >
                          {s.name}
                          {!s.builtin && <span className="size-1.5 rounded-full bg-current opacity-70" aria-hidden="true" />}
                        </button>
                      );
                    })}
                  </div>
                  <p className="mt-2 text-[12px] leading-relaxed text-muted">
                    {strategyMeta?.description || t("在「代理组」页管理出口，在「策略」页编辑路由规则，切换后立即生效。")}
                  </p>
                </div>
              </div>

              <div className="flex flex-col justify-center gap-1 rounded-xl border border-line bg-bg/40 p-1.5">
                <div className="flex items-start justify-between gap-3 rounded-lg px-3 py-2.5">
                  <div className="flex min-w-0 items-start gap-2.5">
                    <span className="mt-0.5 grid size-7 shrink-0 place-items-center rounded-lg border border-line bg-panel text-muted">
                      <Icon name="layers" className="size-3.5" />
                    </span>
                    <div>
                      <div className="text-[13px] font-medium text-fg">{t("TUN 模式")}</div>
                      <p className="mt-0.5 text-[11px] leading-relaxed text-muted">
                        {t("接管全部系统流量，切换会重启内核。")}
                      </p>
                    </div>
                  </div>
                  <div className="pt-1">
                    <Toggle checked={tunChecked} disabled={busy} onChange={() => void toggleTun()} label={t("TUN 模式")} />
                  </div>
                </div>
                <div className="h-px bg-line" />
                <div className="flex items-start justify-between gap-3 rounded-lg px-3 py-2.5">
                  <div className="flex min-w-0 items-start gap-2.5">
                    <span className="mt-0.5 grid size-7 shrink-0 place-items-center rounded-lg border border-line bg-panel text-muted">
                      <Icon name="shield" className="size-3.5" />
                    </span>
                    <div>
                      <div className="text-[13px] font-medium text-fg">{t("设为系统代理")}</div>
                      <p className="mt-0.5 text-[11px] leading-relaxed text-muted">
                        {t("开启代理时同时设置系统代理。")}
                      </p>
                    </div>
                  </div>
                  <div className="pt-1">
                    <Toggle
                      checked={sysChecked}
                      disabled={busy || !sysSupported}
                      onChange={() => void toggleSystemProxy()}
                      label={t("设为系统代理")}
                    />
                  </div>
                </div>
                {!sysSupported && (
                  <p className="px-3 pb-2 text-[11px] leading-relaxed text-muted">
                    {t("当前平台暂不支持自动设置系统代理，可在系统设置中手动填写上面的本地端口。")}
                  </p>
                )}
              </div>
            </div>
          </section>

          <Card
            className="md:col-span-2"
            icon={<Icon name="zap" className="size-4" />}
            title={t("快捷操作")}
            subtitle={t("高频操作无需离开总览页即可完成。")}
          >
            <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
              <div className="flex flex-col justify-between gap-3 rounded-xl border border-line bg-panel-2/30 p-3.5">
                <div className="flex items-start gap-2.5">
                  <span className="grid size-8 shrink-0 place-items-center rounded-lg border border-accent/25 bg-accent/10 text-accent">
                    <Icon name="link" className="size-4" />
                  </span>
                  <div className="min-w-0">
                    <div className="text-[13px] font-medium text-fg">{t("混合端口")}</div>
                    <div className="mt-0.5 truncate font-mono text-[12px] text-muted tabular-nums">
                      {listenHost}:{currentPort}
                    </div>
                  </div>
                </div>
                <div className="flex items-center gap-1.5">
                  <button type="button" onClick={openPortModal} className={cn(smallBtnCls, smBtn)}>
                    <Icon name="edit" className="size-3" />
                    {t("修改端口")}
                  </button>
                  <CopyButton text={`${listenHost}:${currentPort}`} label={t("复制端口")} />
                </div>
              </div>

              <div className="flex flex-col justify-between gap-3 rounded-xl border border-line bg-panel-2/30 p-3.5">
                <div className="flex items-start justify-between gap-2">
                  <div className="flex min-w-0 items-start gap-2.5">
                    <span className="grid size-8 shrink-0 place-items-center rounded-lg border border-cyan/25 bg-cyan/10 text-cyan">
                      <Icon name="wifi" className="size-4" />
                    </span>
                    <div className="min-w-0">
                      <div className="text-[13px] font-medium text-fg">{t("局域网可见")}</div>
                      <p className="mt-0.5 text-[11px] leading-relaxed text-muted">
                        {t("允许局域网设备共享此代理。")}
                      </p>
                    </div>
                  </div>
                  <div className="pt-1">
                    <Toggle
                      checked={allowLanChecked}
                      disabled={lanBusy || busy}
                      onChange={() => void toggleAllowLan()}
                      label={t("局域网可见")}
                    />
                  </div>
                </div>
                <div className="text-[11px] text-faint">
                  {allowLanChecked
                    ? t("其他设备可用 {host}:{port} 连接", { host: listenHost, port: currentPort })
                    : t("仅监听本机 127.0.0.1")}
                </div>
              </div>

              <div className="flex flex-col justify-between gap-3 rounded-xl border border-line bg-panel-2/30 p-3.5">
                <div className="flex items-start gap-2.5">
                  <span className="grid size-8 shrink-0 place-items-center rounded-lg border border-ok/25 bg-ok/10 text-ok">
                    <Icon name="refresh" className="size-4" />
                  </span>
                  <div className="min-w-0">
                    <div className="text-[13px] font-medium text-fg">{t("更新订阅")}</div>
                    <p className="mt-0.5 text-[11px] leading-relaxed text-muted">
                      {t("{n} 个启用的订阅", { n: enabledSubs })}
                    </p>
                  </div>
                </div>
                <div>
                  <button
                    type="button"
                    disabled={subBusy}
                    onClick={() => void refreshSubscriptions()}
                    className={cn(smallBtnCls, smBtn)}
                  >
                    {subBusy ? <Spinner className="size-3" /> : <Icon name="refresh" className="size-3" />}
                    {subBusy ? t("更新中…") : t("一键更新")}
                  </button>
                </div>
              </div>

              <div className="flex flex-col justify-between gap-3 rounded-xl border border-line bg-panel-2/30 p-3.5">
                <div className="flex items-start gap-2.5">
                  <span className="grid size-8 shrink-0 place-items-center rounded-lg border border-line bg-panel text-muted">
                    <Icon name="layers" className="size-4" />
                  </span>
                  <div className="min-w-0">
                    <div className="text-[13px] font-medium text-fg">{t("代理组与策略")}</div>
                    <p className="mt-0.5 text-[11px] leading-relaxed text-muted">
                      {t("编辑地区正则、选路方式与路由规则。")}
                    </p>
                  </div>
                </div>
                <div className="flex flex-wrap items-center gap-1.5">
                  <button
                    type="button"
                    disabled={!onNavigate}
                    onClick={() => onNavigate?.("groups")}
                    className={cn(smallBtnCls, smBtn)}
                  >
                    <Icon name="layers" className="size-3" />
                    {t("代理组")}
                  </button>
                  <button
                    type="button"
                    disabled={!onNavigate}
                    onClick={() => onNavigate?.("strategies")}
                    className={cn(smallBtnCls, smBtn)}
                  >
                    <Icon name="route" className="size-3" />
                    {t("策略")}
                  </button>
                </div>
              </div>
            </div>
          </Card>

          <Card
            icon={<Icon name="activity" className="size-4" />}
            title={t("实时流量")}
            subtitle={running ? t("每秒钟更新，蓝色为下行，绿色虚线为上行。") : t("开启代理后显示实时速率。")}
          >
            <div className="grid grid-cols-2 gap-3">
              <div className="rounded-xl border border-line bg-panel-2/40 p-3">
                <div className="flex items-center gap-1.5 text-[11px] font-medium text-muted">
                  <Icon name="download" className="size-3.5 text-accent" />
                  {t("下行")}
                </div>
                <div className="mt-1.5 font-mono text-[22px] leading-none font-semibold tracking-tight text-fg tabular-nums">
                  {traffic ? formatRate(traffic.down) : "—"}
                </div>
              </div>
              <div className="rounded-xl border border-line bg-panel-2/40 p-3">
                <div className="flex items-center gap-1.5 text-[11px] font-medium text-muted">
                  <Icon name="upload" className="size-3.5 text-ok" />
                  {t("上行")}
                </div>
                <div className="mt-1.5 font-mono text-[22px] leading-none font-semibold tracking-tight text-fg tabular-nums">
                  {traffic ? formatRate(traffic.up) : "—"}
                </div>
              </div>
            </div>
            {running ? (
              <>
                <TrafficSparkline samples={samples} />
                {traffic && (
                  <p className="mt-2 font-mono text-[11px] text-muted tabular-nums">
                    {t("累计 ↓ {down} · ↑ {up}", {
                      down: formatBytes(traffic.downTotal),
                      up: formatBytes(traffic.upTotal),
                    })}
                  </p>
                )}
              </>
            ) : (
              <div className="mt-4 flex h-24 items-center justify-center rounded-xl border border-dashed border-line text-[12px] text-muted">
                {t("开启代理后显示实时速率。")}
              </div>
            )}
          </Card>

          <Card
            icon={<Icon name="cpu" className="size-4" />}
            title={t("内核")}
            subtitle={t("内嵌代理内核运行态。")}
          >
            <dl className="space-y-2.5 text-[13px]">
              {[
                [t("状态"), phaseLabel, false],
                [t("内核"), status.kernel || "mihomo", true],
                [t("版本"), status.kernelVersion || "—", true],
                [t("混合端口"), running ? String(status.mixedPort) : "—", true],
                [t("测速端口"), running ? String(status.probePort) : "—", true],
                [t("启动时间"), running ? formatTime(status.startedAt) : "—", true],
              ].map(([label, value, mono]) => (
                <div key={String(label)} className="flex items-center justify-between gap-3">
                  <dt className="shrink-0 text-muted">{label}</dt>
                  <dd className={cn("truncate text-right text-fg", mono && "font-mono text-[12px] tabular-nums")}>
                    {value}
                  </dd>
                </div>
              ))}
            </dl>
          </Card>

          <Card
            className="md:col-span-2"
            icon={<Icon name="route" className="size-4" />}
            title={t("出口与代理组")}
            subtitle={
              running
                ? t("手动选择组可直接切换节点；自动组由内核按延迟选择。")
                : t("代理未运行：选择会保存并在下次开启后生效。")
            }
            actions={
              onNavigate ? (
                <button
                  type="button"
                  onClick={() => onNavigate("groups")}
                  className={cn(smallBtnCls, smBtn)}
                >
                  <Icon name="layers" className="size-3" />
                  {t("管理代理组")}
                </button>
              ) : undefined
            }
          >
            {(running ? (status.groups ?? []) : offlineGroups).length > 0 ? (
              <ul className="divide-y divide-line">
                {(running ? (status.groups ?? []) : offlineGroups).map((g) => (
                  <GroupRow
                    key={g.id || g.name}
                    group={g}
                    busy={busy || nodePending !== null}
                    pendingNodeId={nodePending}
                    tests={nodeTests}
                    onSelect={(groupID, nodeID) => void selectNode(groupID, nodeID)}
                  />
                ))}
              </ul>
            ) : (
              <div className="flex flex-col items-center gap-2 rounded-xl border border-dashed border-line bg-panel-2/30 px-4 py-8 text-center">
                <Icon name="route" className="size-5 text-faint" />
                <p className="max-w-md text-[13px] leading-relaxed text-muted">
                  {running
                    ? t("当前策略没有代理组，流量按规则直连或拒绝。")
                    : t("当前策略没有代理组，或尚未加载。前往策略页为规则添加代理组出口。")}
                </p>
                <div className="mt-1 flex flex-wrap justify-center gap-2">
                  {onNavigate && (
                    <>
                      <button
                        type="button"
                        onClick={() => onNavigate("strategies")}
                        className={cn(smallBtnCls, smBtn)}
                      >
                        {t("前往策略页")}
                      </button>
                      <button
                        type="button"
                        onClick={() => onNavigate("groups")}
                        className={cn(smallBtnCls, smBtn)}
                      >
                        {t("管理代理组")}
                      </button>
                    </>
                  )}
                </div>
              </div>
            )}
          </Card>

          <ConnectionsCard
            running={running}
            snapshot={connections}
            closing={closingConns}
            onCloseAll={() => void closeAllConnections()}
          />
        </div>
      )}

      {portOpen && (
        <Modal
          title={t("修改混合端口")}
          onClose={() => {
            if (!portBusy) setPortOpen(false);
          }}
          footer={
            <>
              <button
                type="button"
                disabled={portBusy}
                onClick={() => setPortOpen(false)}
                className={smallBtnCls}
              >
                {t("取消")}
              </button>
              <button type="button" disabled={portBusy} onClick={() => void savePort()} className={primaryBtnCls}>
                {portBusy ? <Spinner className="border-white/40 border-t-white" /> : <Icon name="check" className="size-3.5" />}
                {portBusy ? t("保存中…") : t("保存并应用")}
              </button>
            </>
          }
        >
          <form
            className="space-y-3"
            onSubmit={(e) => {
              e.preventDefault();
              if (!portBusy) void savePort();
            }}
          >
            <p className="text-[12px] leading-relaxed text-muted">
              {running
                ? t("代理正在运行，保存后内核会重启并切换到新端口，系统代理状态会自动保留。")
                : t("端口将在下次开启代理时使用。")}
            </p>
            <PortInput
              value={portDraft}
              onChange={setPortDraft}
              disabled={portBusy}
              ariaLabel={t("本地混合端口")}
              placeholder="7890"
            />
            {portError && <Alert tone="danger">{portError}</Alert>}
          </form>
        </Modal>
      )}
    </div>
  );
}
