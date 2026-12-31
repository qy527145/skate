import { useCallback, useEffect, useId, useMemo, useRef, useState } from "react";
import {
  CaptureService,
  GroupsService,
  NodesService,
  ProbeService,
  RuleSetService,
  RuntimeService,
  SettingsService,
  StrategiesService,
  type Connection,
  type ConnectionsSnapshot,
  type GroupMember,
  type GroupView,
  type NodeTest,
  type RuleSet,
  type StrategyDetail,
  type StrategySummary,
  type Subscription,
  type TestProgress,
  type TrafficSample,
} from "../mygo";
import { Channel } from "../lib/rpc";
import { Modal } from "../components/Modal";
import { RuleTestPanel, insertRuleAt, type AddRulePayload } from "../components/RuleTestPanel";
import { SearchPicker } from "../components/Popover";
import { Toggle } from "../components/Toggle";
import { Icon } from "../components/Icon";
import {
  Alert,
  Badge,
  CopyButton,
  IconButton,
  PortInput,
  Segmented,
  Skeleton,
  Spinner,
  cn,
  inputCls,
  primaryBtnCls,
  smallBtnCls,
} from "../components/ui";
import type { PageId } from "../components/Sidebar";
import { useRuntime } from "../stores/useRuntime";
import { errorMessage, formatBytes, formatRate } from "../lib/format";
import { primaryDelay } from "../lib/latency";
import type { GroupRef } from "../lib/strategy";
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

function DelayBadge({ test }: { test?: Record<string, NodeTest> }) {
  const primary = primaryDelay(test);
  if (!primary) return null;
  if (primary.ms === Infinity) {
    return (
      <Badge tone="danger" className="rounded-md px-1.5 py-0 text-[10px]" title={primary.error}>
        {t("失败")}
      </Badge>
    );
  }
  const tone = primary.value <= 200 ? "ok" : primary.value <= 500 ? "warn" : "danger";
  const title = `${t(primary.kind === "delay" ? "延迟测试" : "TCP 测活")} ${primary.ms} ms`;
  return (
    <Badge tone={tone} className="rounded-md px-1.5 py-0 font-mono text-[10px] tabular-nums" title={title}>
      {primary.ms} ms
    </Badge>
  );
}

type QuickTestKind = "tcping" | "delay";

function GroupRow({
  group,
  busy,
  pendingNodeId,
  tests,
  testingNodes,
  onSelect,
  onTestNode,
  onTestNodes,
}: {
  group: GroupView;
  busy: boolean;
  pendingNodeId: string | null;
  tests: Record<string, Record<string, NodeTest>>;
  testingNodes: Record<string, QuickTestKind>;
  onSelect: (groupID: string, nodeID: string) => void;
  onTestNode: (nodeID: string, kind: QuickTestKind) => void;
  onTestNodes: (nodeIDs: string[], kind: QuickTestKind) => void;
}) {
  const members = group.members ?? [];
  const kind = kindOfGroup(group);
  const isSelect = kind === "select" || kind === "fallback";
  const rowCls = "grid grid-cols-[minmax(0,112px)_minmax(0,1fr)] items-center gap-2.5 py-1.5";
  const metaCls = "flex min-w-0 flex-col gap-0.5";
  if (!isSelect) {
    return (
      <li className={rowCls}>
        <div className={metaCls}>
          <span className="truncate text-[12px] font-medium text-fg">{group.name}</span>
          <span className="truncate text-[10px] text-faint">
            {t(GROUP_TYPE_LABEL[group.type] ?? group.type)} · {t("{n} 个节点", { n: members.length })}
          </span>
        </div>
        <span className="inline-flex h-7 min-w-0 items-center gap-2 rounded-lg border border-line bg-bg/50 px-2.5 text-[12px] text-muted">
          <span className="min-w-0 truncate font-medium text-fg">{group.now || "—"}</span>
          <DelayBadge test={tests[group.exitNodeId ?? group.nowNodeId ?? ""]} />
        </span>
      </li>
    );
  }
  const entryId = (m: GroupMember) => m.nodeId ?? m.groupId ?? "";
  const quickTestBtnCls =
    "grid size-6 place-items-center rounded-md text-muted transition-colors hover:bg-panel hover:text-fg disabled:pointer-events-none disabled:opacity-45";
  const options = members
    .filter((m) => !!entryId(m))
    .map((m) => {
      const nodeID = m.nodeId ?? "";
      const testing = nodeID ? testingNodes[nodeID] : undefined;
      return {
        id: entryId(m),
        name: m.name,
        meta: m.groupId ? (
          <Badge tone="accent" className="rounded-md">
            {t("代理组")}
          </Badge>
        ) : testing ? (
          <Spinner className="size-3" />
        ) : (
          <DelayBadge test={tests[nodeID]} />
        ),
        actions: nodeID ? (
          <>
            <button
              type="button"
              className={quickTestBtnCls}
              disabled={!!testing}
              aria-label={t("TCP 测活")}
              title={t("TCP 测活")}
              onClick={(e) => {
                e.stopPropagation();
                onTestNode(nodeID, "tcping");
              }}
            >
              <Icon name="activity" className="size-3.5" />
            </button>
            <button
              type="button"
              className={quickTestBtnCls}
              disabled={!!testing}
              aria-label={t("延迟测试")}
              title={t("延迟测试")}
              onClick={(e) => {
                e.stopPropagation();
                onTestNode(nodeID, "delay");
              }}
            >
              <Icon name="zap" className="size-3.5" />
            </button>
          </>
        ) : undefined,
      };
    });
  const currentMember = members.find((m) => entryId(m) === group.nowNodeId);
  const currentName = currentMember?.name || group.now || "";
  const testableIDs = members.map((m) => m.nodeId ?? "").filter(Boolean);
  const pendingIDs = testableIDs.filter((id) => !testingNodes[id]);
  const toolbarBtnCls =
    "inline-flex h-6 items-center gap-1 rounded-md px-1.5 text-[11px] text-muted transition-colors hover:bg-panel-2 hover:text-fg disabled:pointer-events-none disabled:opacity-45";
  const toolbar = testableIDs.length > 0 ? (
    <>
      <button
        type="button"
        className={toolbarBtnCls}
        disabled={pendingIDs.length === 0}
        title={t("对列表内全部节点进行 TCP 测活")}
        onClick={() => onTestNodes(pendingIDs, "tcping")}
      >
        <Icon name="activity" className="size-3.5" />
        {t("全部测活")}
      </button>
      <button
        type="button"
        className={toolbarBtnCls}
        disabled={pendingIDs.length === 0}
        title={t("对列表内全部节点进行延迟测试")}
        onClick={() => onTestNodes(pendingIDs, "delay")}
      >
        <Icon name="zap" className="size-3.5" />
        {t("全部延迟")}
      </button>
    </>
  ) : undefined;
  return (
    <li className={rowCls}>
      <div className={metaCls}>
        <span className="truncate text-[12px] font-medium text-fg">{group.name}</span>
        <span className="truncate text-[10px] text-faint">
          {t(GROUP_TYPE_LABEL[group.type] ?? group.type)} · {t("{n} 个节点", { n: members.length })}
        </span>
      </div>
      {members.length > 0 ? (
        <SearchPicker
          ariaLabel={t("切换「{name}」的节点", { name: group.name })}
          popoverLabel={t("切换「{name}」的节点", { name: group.name })}
          mode="select"
          selectedId={group.nowNodeId ?? ""}
          options={options}
          onSelect={(nodeID) => onSelect(group.id, nodeID)}
          disabled={busy}
          searchPlaceholder={t("搜索节点…")}
          emptyText={t("没有匹配的节点")}
          toolbar={toolbar}
          width={380}
          triggerClassName="flex h-7 w-full items-center justify-between gap-2 rounded-lg border border-line-strong bg-bg/70 px-2.5 text-left text-[12px] text-fg outline-none transition-[border-color,box-shadow,background-color] hover:bg-bg focus-visible:border-accent focus-visible:shadow-[0_0_0_3px_var(--focus-ring)] disabled:opacity-50"
          trigger={
            <>
              <span className="flex min-w-0 flex-1 items-center gap-2">
                {pendingNodeId ? <Spinner className="size-3.5 shrink-0" /> : null}
                <span className="truncate">{currentName || "—"}</span>
                <DelayBadge test={tests[group.exitNodeId ?? group.nowNodeId ?? ""]} />
              </span>
              <Icon name="chevronDown" className="size-3.5 shrink-0 text-muted" />
            </>
          }
        />
      ) : (
        <div className="px-3">
          <Badge tone="warn">{t("组内没有可用节点")}</Badge>
        </div>
      )}
    </li>
  );
}

function TrafficSparkline({ samples, heightClass = "h-28" }: { samples: TrafficSample[]; heightClass?: string }) {
  const id = useId().replace(/[^a-zA-Z0-9_-]/g, "");
  if (samples.length < 2) {
    return (
      <div
        className={cn(
          heightClass,
          "flex items-center justify-center rounded-xl border border-dashed border-line bg-bg/30 text-[12px] text-muted",
        )}
      >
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
  const lastPoint = (key: "up" | "down") => {
    const last = samples[samples.length - 1]!;
    return {
      x: ((samples.length - 1) / Math.max(1, samples.length - 1)) * w,
      y: h - 4 - (last[key] / max) * (h - 12),
    };
  };
  const downEnd = lastPoint("down");
  const upEnd = lastPoint("up");
  return (
    <svg viewBox={`0 0 ${w} ${h}`} preserveAspectRatio="none" className={cn(heightClass, "w-full")} aria-hidden="true">
      <defs>
        <linearGradient id={`down-${id}`} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" stopColor="var(--color-accent)" stopOpacity="0.24" />
          <stop offset="100%" stopColor="var(--color-accent)" stopOpacity="0" />
        </linearGradient>
        <linearGradient id={`up-${id}`} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" stopColor="var(--color-ok)" stopOpacity="0.2" />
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
      <circle cx={downEnd.x} cy={downEnd.y} r="2.4" fill="var(--color-accent)" stroke="var(--color-panel)" strokeWidth="1.2" vectorEffect="non-scaling-stroke" />
      <circle cx={upEnd.x} cy={upEnd.y} r="2" fill="var(--color-ok)" stroke="var(--color-panel)" strokeWidth="1.2" vectorEffect="non-scaling-stroke" />
    </svg>
  );
}

function ToggleLine({
  icon,
  title,
  description,
  children,
}: {
  icon: "layers" | "shield" | "wifi" | "search";
  title: string;
  description: string;
  children: React.ReactNode;
}) {
  return (
    <div className="flex items-center justify-between gap-3 px-2.5 py-2">
      <div className="flex min-w-0 items-center gap-2.5">
        <span className="grid size-7 shrink-0 place-items-center rounded-lg border border-line bg-panel text-muted">
          <Icon name={icon} className="size-3.5" />
        </span>
        <div className="min-w-0">
          <div className="text-[12px] leading-tight font-medium text-fg">{title}</div>
          <p className="mt-0.5 truncate text-[11px] leading-snug text-muted" title={description}>
            {description}
          </p>
        </div>
      </div>
      <span className="shrink-0">{children}</span>
    </div>
  );
}

function formatDateTime(unixSeconds?: number) {
  if (!unixSeconds) return "—";
  return new Date(unixSeconds * 1000).toLocaleString([], {
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
  });
}

function HoverInfo({
  children,
  content,
  wide = false,
}: {
  children: React.ReactNode;
  content: React.ReactNode;
  wide?: boolean;
}) {
  return (
    <span className="group/update relative inline-flex">
      {children}
      <span
        role="tooltip"
        className={cn(
          "pointer-events-none invisible absolute top-full right-0 z-40 mt-1.5 rounded-lg border border-line-strong/80 bg-panel p-2.5 text-left text-[11px] shadow-pop opacity-0 transition-opacity duration-150 group-hover/update:visible group-hover/update:opacity-100 group-focus-within/update:visible group-focus-within/update:opacity-100",
          wide ? "w-72" : "w-64",
        )}
      >
        {content}
      </span>
    </span>
  );
}

function connectionHost(c: Connection) {
  return `${c.host || c.destIp || "—"}${c.destPort ? `:${c.destPort}` : ""}`;
}

function connectionElapsed(c: Connection, tf: (zh: string, params?: Record<string, string | number>) => string) {
  if (!c.start) return "";
  const start = Date.parse(c.start);
  if (!Number.isFinite(start)) return "";
  const secs = Math.max(0, Math.floor((Date.now() - start) / 1000));
  if (secs < 60) return tf("{s} 秒", { s: secs });
  const mins = Math.floor(secs / 60);
  if (mins < 60) return tf("{m} 分 {s} 秒", { m: mins, s: secs % 60 });
  return tf("{h} 时 {m} 分", { h: Math.floor(mins / 60), m: mins % 60 });
}

function ConnectionsPanel({
  running,
  onNavigate,
}: {
  running: boolean;
  onNavigate?: (p: PageId) => void;
}) {
  const { t } = useT();
  const [snapshot, setSnapshot] = useState<ConnectionsSnapshot | null>(null);
  const [query, setQuery] = useState("");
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

  const connections = snapshot?.connections ?? [];
  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    const list = q
      ? connections.filter((c) =>
          [c.host, c.destIp, c.processPath, c.rule, c.rulePayload, ...(c.chains ?? [])]
            .filter(Boolean)
            .some((v) => String(v).toLowerCase().includes(q)),
        )
      : connections;
    return [...list].sort((a, b) => b.download + b.upload - (a.download + a.upload));
  }, [connections, query]);

  return (
    <div className="flex min-h-0 flex-1 flex-col p-4">
      <div className="flex flex-wrap items-center gap-2">
        <div className="relative min-w-40 flex-1">
          <Icon name="search" className="pointer-events-none absolute top-1/2 left-3 size-3.5 -translate-y-1/2 text-faint" />
          <input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={t("筛选主机、进程、规则或出口…")}
            aria-label={t("筛选活动连接")}
            className={cn(inputCls, "h-8 py-0 pl-8 text-[12px]")}
          />
        </div>
        <span className="text-[11px] text-faint">{t("{n} 条活动连接", { n: connections.length })}</span>
        {onNavigate && (
          <button
            type="button"
            onClick={() => onNavigate("connections")}
            className={cn(smallBtnCls, "h-7 px-2.5 text-[12px]")}
          >
            {t("查看全部")}
            <Icon name="chevronRight" className="size-3" />
          </button>
        )}
      </div>
      {!running ? (
        <div className="mt-3 flex flex-1 items-center justify-center rounded-xl border border-dashed border-line bg-bg/30 text-[12px] text-muted">
          {t("开启代理后显示活动连接。")}
        </div>
      ) : filtered.length === 0 ? (
        <div className="mt-3 flex flex-1 items-center justify-center rounded-xl border border-dashed border-line bg-bg/30 text-[12px] text-muted">
          {query.trim() ? t("没有匹配的活动连接") : t("当前没有活动连接")}
        </div>
      ) : (
        <ul className="mt-2 min-h-0 flex-1 divide-y divide-line overflow-y-auto pr-1">
          {filtered.slice(0, 200).map((c) => (
            <li key={c.id} className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-3 py-2">
              <div className="min-w-0">
                <div className="flex min-w-0 items-center gap-1.5">
                  <span className="truncate font-mono text-[12px] text-fg" title={connectionHost(c)}>
                    {connectionHost(c)}
                  </span>
                  <span className="shrink-0 rounded border border-line bg-panel-2/60 px-1 font-mono text-[10px] uppercase text-muted">
                    {c.network}
                  </span>
                </div>
                <div className="mt-0.5 flex min-w-0 items-center gap-1.5 text-[11px] text-faint">
                  <span className="truncate" title={c.rule ?? ""}>
                    {c.rule ? (c.rulePayload ? `${c.rule}(${c.rulePayload})` : c.rule) : (c.chains ?? []).slice().reverse().join(" → ") || "—"}
                  </span>
                  {c.chains?.[0] && (
                    <span className="shrink-0 rounded bg-accent/10 px-1 text-accent">{c.chains[0]}</span>
                  )}
                </div>
              </div>
              <div className="flex shrink-0 items-center gap-3 font-mono text-[11px] tabular-nums">
                <span className="text-muted">{formatBytes(c.download + c.upload)}</span>
                <span className="w-16 text-right text-faint">{connectionElapsed(c, t)}</span>
              </div>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

export function Dashboard({ onNavigate }: { onNavigate?: (p: PageId) => void }) {
  useT();
  const runtime = useRuntime();
  const { status, error, busy, traffic, samples } = runtime;
  const [prefSystemProxy, setPrefSystemProxy] = useState(false);
  const [prefTun, setPrefTun] = useState(false);
  const [prefGateway, setPrefGateway] = useState(false);
  const [prefGatewayIfaces, setPrefGatewayIfaces] = useState("");
  const [prefGatewayCidrs, setPrefGatewayCidrs] = useState("");
  const [prefCapture, setPrefCapture] = useState(false);
  const [prefAllowLan, setPrefAllowLan] = useState(false);
  const [prefPort, setPrefPort] = useState(7890);
  const [prefLoaded, setPrefLoaded] = useState(false);
  const [strategies, setStrategies] = useState<StrategySummary[]>([]);
  const [subs, setSubs] = useState<Subscription[]>([]);
  const [nodeTests, setNodeTests] = useState<Record<string, Record<string, NodeTest>>>({});
  const [offlineGroups, setOfflineGroups] = useState<GroupView[]>([]);
  const [nodePending, setNodePending] = useState<string | null>(null);
  const [testingNodes, setTestingNodes] = useState<Record<string, QuickTestKind>>({});
  const testChansRef = useRef(new Map<string, Channel<TestProgress>>());
  const [portOpen, setPortOpen] = useState(false);
  const [portDraft, setPortDraft] = useState("");
  const [portError, setPortError] = useState<string | null>(null);
  const [portBusy, setPortBusy] = useState(false);
  const [subBusy, setSubBusy] = useState(false);
  const [ruleSetBusy, setRuleSetBusy] = useState(false);
  const [lanBusy, setLanBusy] = useState(false);
  const [actionNotice, setActionNotice] = useState<{ tone: "ok" | "warn" | "danger"; text: string } | null>(null);
  const [strategyDetail, setStrategyDetail] = useState<StrategyDetail | null>(null);
  const [groupRefs, setGroupRefs] = useState<GroupRef[]>([]);
  const [leftTab, setLeftTab] = useState<"test" | "connections">("connections");
  const [ruleSetList, setRuleSetList] = useState<RuleSet[]>([]);
  const [ruleSetInterval, setRuleSetInterval] = useState(0);

  useEffect(() => {
    const chans = testChansRef.current;
    return () => {
      for (const ch of chans.values()) ch.close();
      chans.clear();
    };
  }, []);

  useEffect(() => {
    SettingsService.all()
      .then((all) => {
        setPrefSystemProxy(all.systemProxy === "1");
        setPrefTun(all.tunMode === "1");
        setPrefGateway(all.gatewayMode === "1");
        setPrefGatewayIfaces(all.gatewayInterfaces || "");
        setPrefGatewayCidrs(all.gatewayLanCidrs || "");
        setPrefCapture(all.captureEnabled === "1");
        setPrefAllowLan(all.allowLan === "1");
        const parsed = Number(all.mixedPort);
        setPrefPort(Number.isInteger(parsed) && parsed > 0 && parsed <= 65535 ? parsed : 7890);
        const rsInterval = Number(all.ruleSetRefreshMinutes);
        setRuleSetInterval(Number.isFinite(rsInterval) && rsInterval > 0 ? rsInterval : 0);
        setPrefLoaded(true);
      })
      .catch(() => setPrefLoaded(true));
    RuleSetService.list()
      .then(setRuleSetList)
      .catch(() => {});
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
  const loadStrategyDetail = useCallback(async (id: string) => {
    if (!id) {
      setStrategyDetail(null);
      return;
    }
    try {
      setStrategyDetail(await StrategiesService.get(id));
    } catch {
      setStrategyDetail(null);
    }
  }, []);
  useEffect(() => {
    void loadStrategyDetail(activeStrategy);
  }, [activeStrategy, loadStrategyDetail]);
  useEffect(() => {
    GroupsService.list()
      .then(setGroupRefs)
      .catch(() => {});
  }, []);
  const addRuleFromDashboard = useCallback(
    async (payload: AddRulePayload): Promise<string | null> => {
      const detail = strategyDetail;
      if (!detail) return t("当前没有可用的路由策略");
      try {
        let targetID = detail.strategy.id;
        let base = detail.strategy;
        if (payload.copyBuiltin) {
          const cp = await StrategiesService.copy(base.id);
          targetID = cp.strategy.id;
          base = {
            ...base,
            id: cp.strategy.id,
            name: cp.strategy.name,
            builtin: false,
            basedOn: cp.strategy.basedOn || base.id,
          };
        }
        const next = insertRuleAt(base, payload.rule, payload.position, payload.hitRuleIndex);
        const res = await StrategiesService.save(next);
        if (!res.ok) {
          if (payload.copyBuiltin) await StrategiesService.delete(targetID).catch(() => {});
          return res.error ?? t("保存失败，请检查路由策略内容");
        }
        if (payload.copyBuiltin) {
          await runtime.setStrategy(targetID);
          setActionNotice({ tone: "ok", text: t("已复制为「{name}」并添加规则", { name: res.detail.strategy.name }) });
        } else {
          setActionNotice({ tone: "ok", text: t("已添加规则并保存到「{name}」", { name: res.detail.strategy.name }) });
        }
        await loadStrategies();
        await loadStrategyDetail(targetID);
        await runtime.refresh();
        return null;
      } catch (e) {
        return errorMessage(e);
      }
    },
    [strategyDetail, runtime, loadStrategies, loadStrategyDetail],
  );

  const running = status?.running ?? false;
  const sysSupported = status?.systemProxySupported ?? false;
  const sysChecked = running ? (status?.systemProxy ?? false) : prefLoaded && prefSystemProxy;
  const tunChecked = running ? (status?.tun ?? false) : prefLoaded && prefTun;
  const gatewaySupported = status?.gatewaySupported ?? false;
  const gatewayChecked = running ? (status?.gateway ?? false) : prefLoaded && prefGateway;
  const captureChecked = running ? (status?.captureEnabled ?? false) : prefLoaded && prefCapture;
  const allowLanChecked = status?.allowLan ?? (prefLoaded && prefAllowLan);
  const currentPort = running && status?.mixedPort ? status.mixedPort : prefPort;
  const listenHost = allowLanChecked ? status?.lanIp || "0.0.0.0" : "127.0.0.1";

  const loadOfflineGroups = useCallback(async (strategyID: string) => {
    if (!strategyID) {
      setOfflineGroups([]);
      return;
    }
    try {
      const detail: StrategyDetail = await StrategiesService.get(strategyID);
      const previews = new Map((detail.validation.groups ?? []).map((p) => [p.groupId, p]));
      const groupNames = new Map((detail.strategy.groups ?? []).map((g) => [g.id, g.name]));
      const selections = detail.selections ?? {};
      const groups: GroupView[] = (detail.strategy.groups ?? [])
        .filter((g) => g.mode === "select")
        .map((g) => {
          const p = previews.get(g.id);
          const refIds = p?.groupIds ?? [];
          // A select group that references other groups lists them separately
          // (refIds), so only its own nodes belong in ownNodes; everything
          // else is the fully resolved preview.
          const ownNodes = refIds.length > 0 ? (p?.ownNodes ?? []) : (p?.nodes ?? p?.ownNodes ?? []);
          const members: GroupMember[] = [
            ...ownNodes.map((n) => ({ nodeId: n.id, name: n.name })),
            ...refIds.map((id) => ({ groupId: id, name: groupNames.get(id) ?? id })),
          ];
          const entryId = (m: GroupMember) => m.nodeId ?? m.groupId ?? "";
          const chosen =
            selections[g.id] || g.defaultNodeId || (members[0] ? entryId(members[0]) : "");
          const now = members.find((m) => entryId(m) === chosen)?.name ?? "";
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

  const refreshRuleSets = async () => {
    setRuleSetBusy(true);
    setActionNotice(null);
    try {
      const updated = await RuleSetService.refreshRemote([]);
      setRuleSetList(await RuleSetService.list().catch(() => ruleSetList));
      setActionNotice({ tone: "ok", text: t("已刷新 {n} 个远程规则集", { n: updated.length }) });
    } catch (e) {
      setActionNotice({ tone: "danger", text: errorMessage(e) });
    } finally {
      setRuleSetBusy(false);
    }
  };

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

  const toggleGateway = async () => {
    const next = !gatewayChecked;
    const res = await runtime.setGateway(next, prefGatewayIfaces, prefGatewayCidrs);
    if (res) setPrefGateway(!!res.gateway);
  };

  const toggleCapture = async () => {
    if (running) {
      const res = await runtime.setCaptureAndMitmweb(!status?.captureEnabled);
      if (res) setPrefCapture(!!res.captureEnabled);
    } else {
      const next = !prefCapture;
      setPrefCapture(next);
      void SettingsService.set("captureEnabled", next ? "1" : "0").catch(() => {});
      // Starting/stopping capture while the proxy is stopped still manages
      // the local mitmweb process so it is ready when the proxy starts.
      if (next) {
        await CaptureService.start().catch((e) => setActionNotice({ tone: "warn", text: errorMessage(e) }));
      } else {
        await CaptureService.stop().catch(() => {});
      }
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

  // Quick-test one or more nodes from the group picker without leaving the
  // overview page. Results stream back through ProbeService and update the
  // latency badge in place.
  const testNodes = useCallback((nodeIDs: string[], kind: QuickTestKind) => {
    const chans = testChansRef.current;
    const ids = nodeIDs.filter((id) => id && !chans.has(id));
    if (ids.length === 0) return;
    const ch = new Channel<TestProgress>();
    for (const id of ids) chans.set(id, ch);
    setTestingNodes((prev) => {
      const next = { ...prev };
      for (const id of ids) next[id] = kind;
      return next;
    });
    const call = kind === "tcping" ? ProbeService.testTCPing(ids, ch) : ProbeService.testDelay(ids, ch);
    void (async () => {
      try {
        for await (const p of ch) {
          if (p.started || !p.nodeId) continue;
          const tr: NodeTest = {
            nodeId: p.nodeId,
            kind: p.kind,
            value: p.value,
            error: p.error ?? "",
            testedAt: p.testedAt ?? Math.floor(Date.now() / 1000),
          };
          setNodeTests((prev) => ({
            ...prev,
            [p.nodeId as string]: { ...(prev[p.nodeId as string] ?? {}), [p.kind]: tr },
          }));
        }
      } catch {
        // Channel closed on cancel/unmount.
      } finally {
        for (const id of ids) {
          if (chans.get(id) === ch) chans.delete(id);
        }
        setTestingNodes((prev) => {
          let changed = false;
          const next = { ...prev };
          for (const id of ids) {
            if (id in next) {
              delete next[id];
              changed = true;
            }
          }
          return changed ? next : prev;
        });
      }
    })();
    call.catch((e: unknown) => {
      setActionNotice({ tone: "danger", text: errorMessage(e) });
    });
  }, []);
  const testNode = useCallback(
    (nodeID: string, kind: QuickTestKind) => testNodes([nodeID], kind),
    [testNodes],
  );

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

  const remoteRuleSets = useMemo(
    () => ruleSetList.filter((rs) => rs.enabled !== false && rs.source?.type === "remote"),
    [ruleSetList],
  );
  const subscriptionStats = useMemo(() => {
    const enabled = subs.filter((s) => s.enabled !== false);
    const nowSec = Math.floor(Date.now() / 1000);
    const items = enabled.map((s) => {
      const updated = s.updatedAt || 0;
      const minutes = s.refreshMinutes ?? 0;
      const next = minutes > 0 ? (updated > 0 ? updated + minutes * 60 : nowSec) : 0;
      return { id: s.id, name: s.name, updatedAt: updated, minutes, next };
    });
    let last = 0;
    let next = 0;
    for (const item of items) {
      if (item.updatedAt > last) last = item.updatedAt;
      if (item.next > 0 && (!next || item.next < next)) next = item.next;
    }
    return { count: enabled.length, last, next, items };
  }, [subs]);
  const ruleSetStats = useMemo(() => {
    let last = 0;
    let next = 0;
    for (const rs of remoteRuleSets) {
      const updated = rs.updatedAt || 0;
      if (updated > last) last = updated;
      if (ruleSetInterval > 0) {
        const due = updated > 0 ? updated + ruleSetInterval * 60 : Math.floor(Date.now() / 1000);
        if (!next || due < next) next = due;
      }
    }
    return { count: remoteRuleSets.length, last, next };
  }, [remoteRuleSets, ruleSetInterval]);

  const phaseLabel = status?.phase === "probing" ? t("测试中") : running ? t("运行中") : t("未运行");
  const phaseTone = status?.phase === "probing" ? "warn" : running ? "ok" : "neutral";
  const [groupRank, setGroupRank] = useState<Map<string, number>>(new Map());
  useEffect(() => {
    GroupsService.list()
      .then((list) => setGroupRank(new Map(list.map((g, i) => [g.id, i]))))
      .catch(() => {});
  }, []);
  const groupsView = useMemo(() => {
    const raw = running ? (status?.groups ?? []) : offlineGroups;
    if (groupRank.size === 0) return raw;
    return [...raw].sort((a, b) => {
      const ra = groupRank.get(a.id);
      const rb = groupRank.get(b.id);
      if (ra !== undefined && rb !== undefined) return ra - rb;
      if (ra !== undefined) return -1;
      if (rb !== undefined) return 1;
      return 0;
    });
  }, [running, status?.groups, offlineGroups, groupRank]);

  return (
    <div className="mx-auto flex h-full w-full max-w-[1400px] min-w-0 flex-col gap-3 px-4 py-4 sm:px-6 lg:h-dvh lg:overflow-hidden lg:px-8">
      <header className="flex shrink-0 flex-wrap items-center gap-x-3 gap-y-1">
        <div className="flex items-center gap-2">
          <span className="grid size-7 place-items-center rounded-lg border border-accent/20 bg-accent/10 text-accent">
            <Icon name="dashboard" className="size-3.5" />
          </span>
          <h1 className="text-[17px] leading-tight font-semibold tracking-[-0.02em] text-balance text-fg">
            {t("总览")}
          </h1>
        </div>
        <p className="text-[12px] leading-relaxed text-pretty text-muted">
          {t("代理状态、当前路由策略与出口一目了然。")}
        </p>
      </header>

      {(error || status?.lastError) && (
        <div className="shrink-0">
          <Alert tone="danger">{error || status?.lastError}</Alert>
        </div>
      )}
      {status?.systemProxyRecovered && (
        <div className="shrink-0">
          <Alert tone="warn">{t("检测到上次异常退出残留的系统代理设置，已恢复为原有状态。")}</Alert>
        </div>
      )}
      {actionNotice && (
        <div className="shrink-0">
          <Alert tone={actionNotice.tone} onDismiss={() => setActionNotice(null)} dismissLabel={t("关闭")}>
            {actionNotice.text}
          </Alert>
        </div>
      )}

      {!status ? (
        <div className="grid min-h-0 flex-1 gap-3 lg:grid-cols-[minmax(0,1fr)_380px]">
          <div className="flex min-h-0 flex-col gap-3">
            <Skeleton className="min-h-0 flex-1" />
            <Skeleton className="h-24 shrink-0" />
          </div>
          <div className="flex min-h-0 flex-col gap-3">
            <Skeleton className="h-56 shrink-0" />
            <Skeleton className="min-h-0 flex-1" />
          </div>
        </div>
      ) : (
        <>
          {/* Control strip: power, status, strategy and quick actions */}
          <section className="card-surface hero-panel flex shrink-0 flex-wrap items-center gap-x-4 gap-y-2.5 rounded-[var(--radius-card)] border border-line bg-panel px-4 py-3 shadow-card">
            <div className="flex min-w-0 items-center gap-3">
              <span className="relative grid size-12 shrink-0 place-items-center">
                <span
                  className={cn(
                    "absolute inset-0 rounded-full border transition-colors duration-200",
                    running ? "border-ok/30" : "border-line",
                  )}
                  aria-hidden="true"
                />
                {running && (
                  <span className="animate-ping-ring absolute inset-0 rounded-full bg-ok/20" aria-hidden="true" />
                )}
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => void toggleProxy()}
                  aria-label={running ? t("停止代理") : t("开启代理")}
                  title={running ? t("停止代理") : t("开启代理")}
                  className={cn(
                    "relative grid size-12 place-items-center rounded-full text-white transition-[transform,filter,box-shadow] duration-200 hover:brightness-110 active:scale-[0.95] disabled:cursor-not-allowed disabled:opacity-60",
                    running
                      ? "bg-ok shadow-[0_8px_20px_-8px_var(--color-ok),inset_0_1px_0_rgba(255,255,255,0.28)]"
                      : "bg-accent shadow-[0_8px_20px_-8px_var(--color-accent),inset_0_1px_0_rgba(255,255,255,0.28)]",
                  )}
                >
                  <Icon name="power" className="size-5" strokeWidth={2.2} />
                </button>
              </span>
              <div className="min-w-0">
                <div className="flex flex-wrap items-center gap-1.5">
                  <h2 className="text-[17px] leading-tight font-semibold tracking-[-0.02em] text-fg">
                    {running ? t("代理运行中") : phaseLabel}
                  </h2>
                  {status.phase === "probing" && (
                    <Badge tone={phaseTone} dot>
                      {phaseLabel}
                    </Badge>
                  )}
                  {running && status.tun && <Badge tone="cyan">TUN</Badge>}
                  {running && status.gateway && <Badge tone="cyan">{t("网关")}</Badge>}
                </div>
                <div className="mt-1 flex flex-wrap items-center gap-1 text-[11px] text-muted">
                  <span
                    className={cn(
                      "rounded-md border border-line bg-bg/60 px-1.5 py-0.5 font-mono text-[11px] tabular-nums",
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
              </div>
            </div>

            <div className="hidden h-10 w-px shrink-0 bg-line xl:block" aria-hidden="true" />

            <div className="min-w-0 flex-1 basis-64">
              <div className="flex items-center gap-2">
                <span className="flex shrink-0 items-center gap-1 text-[11px] font-medium text-muted">
                  <Icon name="route" className="size-3.5" />
                  {t("路由策略")}
                </span>
                <div className="flex min-w-0 flex-wrap gap-1">
                  {strategies.map((sItem) => {
                    const active = strategy === sItem.id;
                    return (
                      <button
                        key={sItem.id}
                        type="button"
                        disabled={busy}
                        onClick={() => void runtime.setStrategy(sItem.id)}
                        title={sItem.description || sItem.name}
                        aria-pressed={active}
                        className={cn(
                          "inline-flex h-6 items-center gap-1 rounded-md border px-2 text-[11px] font-medium transition-[background-color,border-color,color] duration-150 disabled:opacity-50",
                          active
                            ? "border-accent/45 bg-accent/10 text-accent"
                            : "border-line bg-panel-2/50 text-muted hover:border-line-strong hover:bg-panel-2 hover:text-fg",
                        )}
                      >
                        {sItem.name}
                        {!sItem.builtin && <span className="size-1 rounded-full bg-current opacity-70" aria-hidden="true" />}
                      </button>
                    );
                  })}
                </div>
              </div>
              <p
                className="mt-1 truncate text-[11px] leading-relaxed text-muted"
                title={strategyMeta?.description || undefined}
              >
                {strategyMeta?.description || t("在「代理组」页管理出口，在「路由策略」页编辑路由规则，切换后立即生效。")}
              </p>
            </div>

            <div className="flex shrink-0 flex-wrap items-center gap-1.5">
              <HoverInfo
                wide
                content={
                  <div className="space-y-2">
                    <div className="flex items-center justify-between gap-2">
                      <span className="font-medium text-fg">{t("订阅更新")}</span>
                      <span className="font-mono text-[10px] text-faint">
                        {t("{n} 个启用", { n: subscriptionStats.count })}
                      </span>
                    </div>
                    {subscriptionStats.items.length === 0 ? (
                      <p className="text-muted">{t("暂无启用的订阅")}</p>
                    ) : (
                      <div className="max-h-64 space-y-1.5 overflow-y-auto">
                        {subscriptionStats.items.map((item) => (
                          <div
                            key={item.id}
                            className="rounded-md border border-line bg-panel-2/40 px-2 py-1.5"
                          >
                            <div className="flex items-center justify-between gap-2">
                              <span className="min-w-0 truncate font-medium text-fg">{item.name}</span>
                              <span className="shrink-0 font-mono text-[10px] text-faint">
                                {item.minutes > 0 ? t("每 {n} 分钟", { n: item.minutes }) : t("手动更新")}
                              </span>
                            </div>
                            <div className="mt-0.5 flex items-center justify-between gap-3">
                              <span className="text-muted">{t("上次更新")}</span>
                              <span className="font-mono text-fg">{formatDateTime(item.updatedAt)}</span>
                            </div>
                            <div className="flex items-center justify-between gap-3">
                              <span className="text-muted">{t("下次自动更新")}</span>
                              <span className="font-mono text-fg">
                                {item.next ? formatDateTime(item.next) : t("未开启")}
                              </span>
                            </div>
                          </div>
                        ))}
                      </div>
                    )}
                  </div>
                }
              >
                <button
                  type="button"
                  disabled={subBusy}
                  onClick={() => void refreshSubscriptions()}
                  aria-label={t("更新订阅")}
                  className={cn(smallBtnCls, "h-7 px-2.5 text-[12px]")}
                >
                  {subBusy ? <Spinner className="size-3" /> : <Icon name="refresh" className="size-3" />}
                  {subBusy ? t("更新中…") : t("更新订阅")}
                </button>
              </HoverInfo>
              <HoverInfo
                content={
                  <div className="space-y-1">
                    <div className="flex items-center justify-between gap-2">
                      <span className="font-medium text-fg">{t("规则集更新")}</span>
                      <span className="font-mono text-[10px] text-faint">
                        {t("{n} 个远程", { n: ruleSetStats.count })}
                      </span>
                    </div>
                    <div className="flex items-center justify-between gap-3">
                      <span className="text-muted">{t("上次更新")}</span>
                      <span className="font-mono text-fg">{formatDateTime(ruleSetStats.last)}</span>
                    </div>
                    <div className="flex items-center justify-between gap-3">
                      <span className="text-muted">{t("下次自动更新")}</span>
                      <span className="font-mono text-fg">
                        {ruleSetStats.next ? formatDateTime(ruleSetStats.next) : t("未开启")}
                      </span>
                    </div>
                  </div>
                }
              >
                <button
                  type="button"
                  disabled={ruleSetBusy}
                  onClick={() => void refreshRuleSets()}
                  aria-label={t("更新规则集")}
                  className={cn(smallBtnCls, "h-7 px-2.5 text-[12px]")}
                >
                  {ruleSetBusy ? <Spinner className="size-3" /> : <Icon name="database" className="size-3" />}
                  {ruleSetBusy ? t("更新中…") : t("更新规则集")}
                </button>
              </HoverInfo>
            </div>
          </section>

          <div className="grid min-h-0 flex-1 gap-3 lg:grid-cols-[minmax(0,1fr)_380px]">
            {/* Left: route test / active connections tabs + traffic */}
            <div className="flex min-h-0 flex-col gap-3">
              <section className="flex min-h-0 flex-1 flex-col overflow-hidden rounded-[var(--radius-card)] border border-line bg-panel shadow-card">
                <header className="flex shrink-0 flex-wrap items-center gap-x-3 gap-y-1.5 border-b border-line px-4 py-2">
                  <Segmented
                    value={leftTab}
                    onChange={setLeftTab}
                    size="sm"
                    ariaLabel={t("路由测试与活动连接")}
                    options={[
                      { id: "connections" as const, label: t("活动连接") },
                      { id: "test" as const, label: t("路由测试") },
                    ]}
                  />
                  <p className="min-w-0 flex-1 truncate text-[11px] text-muted">
                    {leftTab === "test"
                      ? t("快速查看当前策略命中哪条规则、走哪个出口；结果不对可直接添加为规则。")
                      : t("实时查看当前经过内核的活动连接、规则与出口。")}
                  </p>
                  {onNavigate && (
                    <button
                      type="button"
                      onClick={() => onNavigate("strategies")}
                      className={cn(smallBtnCls, "h-6.5 shrink-0 px-2.5 text-[11.5px]")}
                    >
                      <Icon name="route" className="size-3" />
                      {t("路由策略")}
                    </button>
                  )}
                </header>
                {leftTab === "test" ? (
                  strategyDetail ? (
                    <RuleTestPanel
                      key={strategyDetail.strategy.id}
                      embedded
                      strategy={strategyDetail.strategy}
                      groups={groupRefs}
                      strategyID={strategyDetail.strategy.id}
                      strategyName={strategyDetail.strategy.name}
                      builtin={!!strategyDetail.strategy.builtin}
                      validation={strategyDetail.validation}
                      onAddRule={addRuleFromDashboard}
                      className="min-h-0 flex-1 overflow-hidden"
                    />
                  ) : (
                    <div className="flex min-h-0 flex-1 items-center justify-center text-[12px] text-muted">
                      <Spinner className="mr-1.5 size-3.5" />
                      {t("正在加载当前路由策略…")}
                    </div>
                  )
                ) : (
                  <ConnectionsPanel running={running} onNavigate={onNavigate} />
                )}
              </section>

              <section className="shrink-0 rounded-[var(--radius-card)] border border-line bg-panel px-4 py-3 shadow-card">
                <div className="flex items-center gap-4">
                  <div className="flex shrink-0 items-center gap-4">
                    <div>
                      <div className="flex items-center gap-1 text-[11px] text-muted">
                        <Icon name="download" className="size-3 text-accent" />
                        {t("下行")}
                      </div>
                      <div className="mt-1 font-mono text-[18px] leading-none font-semibold tracking-[-0.02em] text-fg tabular-nums">
                        {traffic ? formatRate(traffic.down) : "—"}
                      </div>
                    </div>
                    <div>
                      <div className="flex items-center gap-1 text-[11px] text-muted">
                        <Icon name="upload" className="size-3 text-ok" />
                        {t("上行")}
                      </div>
                      <div className="mt-1 font-mono text-[18px] leading-none font-semibold tracking-[-0.02em] text-fg tabular-nums">
                        {traffic ? formatRate(traffic.up) : "—"}
                      </div>
                    </div>
                  </div>
                  <div className="min-w-0 flex-1">
                    {running ? (
                      <>
                        <TrafficSparkline samples={samples} heightClass="h-14" />
                        {traffic && (
                          <p className="mt-1 text-right font-mono text-[10px] text-faint tabular-nums">
                            {t("累计 ↓ {down} · ↑ {up}", {
                              down: formatBytes(traffic.downTotal),
                              up: formatBytes(traffic.upTotal),
                            })}
                          </p>
                        )}
                      </>
                    ) : (
                      <div className="flex h-14 items-center justify-center rounded-xl border border-dashed border-line bg-bg/30 text-[12px] text-muted">
                        {t("开启代理后显示实时速率。")}
                      </div>
                    )}
                  </div>
                </div>
              </section>
            </div>

            {/* Right: toggles + exit groups */}
            <div className="flex min-h-0 flex-col gap-3">
              <section className="shrink-0 rounded-[var(--radius-card)] border border-line bg-bg/40 p-1.5 shadow-card">
                <ToggleLine
                  icon="layers"
                  title={t("TUN 模式")}
                  description={gatewayChecked ? t("网关模式已强制启用 TUN。") : t("接管全部系统流量，切换会重启内核。")}
                >
                  <Toggle
                    checked={tunChecked || gatewayChecked}
                    disabled={busy || gatewayChecked}
                    onChange={() => void toggleTun()}
                    label={t("TUN 模式")}
                  />
                </ToggleLine>
                <div className="mx-2 h-px bg-line/80" />
                {gatewaySupported && (
                  <>
                    <ToggleLine
                      icon="wifi"
                      title={t("局域网网关模式")}
                      description={t("接管局域网设备、本机与本地容器流量（自动识别主路由/旁路由）；接口与网段在设置中自动推算。")}
                    >
                      <Toggle
                        checked={gatewayChecked}
                        disabled={busy}
                        onChange={() => void toggleGateway()}
                        label={t("局域网网关模式")}
                      />
                    </ToggleLine>
                    <div className="mx-2 h-px bg-line/80" />
                  </>
                )}
                <ToggleLine
                  icon="search"
                  title={t("抓包")}
                  description={
                    captureChecked
                      ? running && !status?.capture
                        ? t("抓包端口未启动，已回落到默认路由。")
                        : t("捕获流量交给本机 mitmweb 解密，再按策略路由。")
                      : t("将命中范围的流量交给本机 mitmweb 解密。")
                  }
                >
                  <Toggle
                    checked={captureChecked}
                    disabled={busy}
                    onChange={() => void toggleCapture()}
                    label={t("抓包")}
                  />
                </ToggleLine>
                <div className="mx-2 h-px bg-line/80" />
                <ToggleLine icon="shield" title={t("设为系统代理")} description={t("开启代理时同时设置系统代理。")}>
                  <Toggle
                    checked={sysChecked}
                    disabled={busy || !sysSupported}
                    onChange={() => void toggleSystemProxy()}
                    label={t("设为系统代理")}
                  />
                </ToggleLine>
                {!sysSupported && (
                  <p
                    className="truncate px-2.5 pb-2 text-[10px] text-muted"
                    title={t("当前平台暂不支持自动设置系统代理，可在系统设置中手动填写上面的本地端口。")}
                  >
                    {t("当前平台暂不支持自动设置系统代理，可在系统设置中手动填写上面的本地端口。")}
                  </p>
                )}
                <div className="mx-2 h-px bg-line/80" />
                <ToggleLine
                  icon="wifi"
                  title={t("局域网可见")}
                  description={
                    allowLanChecked
                      ? t("其他设备可用 {host}:{port} 连接", { host: listenHost, port: currentPort })
                      : t("仅监听本机 127.0.0.1")
                  }
                >
                  <Toggle
                    checked={allowLanChecked}
                    disabled={lanBusy || busy}
                    onChange={() => void toggleAllowLan()}
                    label={t("局域网可见")}
                  />
                </ToggleLine>
              </section>

              <section className="flex min-h-0 flex-1 flex-col rounded-[var(--radius-card)] border border-line bg-panel shadow-card">
                <header className="flex shrink-0 items-center justify-between gap-2 border-b border-line px-4 py-2.5">
                  <div className="min-w-0">
                    <h2 className="flex items-center gap-1.5 text-[13px] leading-tight font-semibold text-fg">
                      <Icon name="route" className="size-3.5 text-muted" />
                      {t("出口与代理组")}
                    </h2>
                    <p
                      className="mt-0.5 truncate text-[11px] text-muted"
                      title={
                        running
                          ? t("手动选择组点击节点栏即可切换；自动组由内核按延迟选择。")
                          : t("代理未运行：选择会保存并在下次开启后生效。")
                      }
                    >
                      {running
                        ? t("点击节点栏切换出口；自动组由内核按延迟选择。")
                        : t("代理未运行：选择会保存并在下次开启后生效。")}
                    </p>
                  </div>
                  {onNavigate && (
                    <button
                      type="button"
                      onClick={() => onNavigate("groups")}
                      className={cn(smallBtnCls, "h-7 shrink-0 px-2.5 text-[12px]")}
                    >
                      <Icon name="layers" className="size-3" />
                      {t("管理代理组")}
                    </button>
                  )}
                </header>
                <div className="min-h-0 flex-1 overflow-y-auto px-4 py-1.5">
                  {groupsView.length > 0 ? (
                    <ul className="divide-y divide-line">
                      {groupsView.map((g) => (
                        <GroupRow
                          key={g.id || g.name}
                          group={g}
                          busy={busy || nodePending !== null}
                          pendingNodeId={nodePending}
                          tests={nodeTests}
                          testingNodes={testingNodes}
                          onSelect={(groupID, nodeID) => void selectNode(groupID, nodeID)}
                          onTestNode={testNode}
                          onTestNodes={testNodes}
                        />
                      ))}
                    </ul>
                  ) : (
                    <div className="flex flex-col items-center gap-2 px-4 py-6 text-center">
                      <Icon name="route" className="size-5 text-faint" />
                      <p className="max-w-md text-[12px] leading-relaxed text-muted">
                        {running
                          ? t("当前路由策略没有代理组，流量按规则直连或拒绝。")
                          : t("当前路由策略没有代理组，或尚未加载。前往路由策略页为规则添加代理组出口。")}
                      </p>
                      <div className="mt-1 flex flex-wrap justify-center gap-2">
                        {onNavigate && (
                          <>
                            <button
                              type="button"
                              onClick={() => onNavigate("strategies")}
                              className={smallBtnCls}
                            >
                              {t("前往路由策略页")}
                            </button>
                            <button
                              type="button"
                              onClick={() => onNavigate("groups")}
                              className={smallBtnCls}
                            >
                              {t("管理代理组")}
                            </button>
                          </>
                        )}
                      </div>
                    </div>
                  )}
                </div>
              </section>
            </div>
          </div>
        </>
      )}

      {portOpen && (
        <Modal
          title={t("修改混合端口")}
          size="sm"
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
