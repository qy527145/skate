import { useCallback, useEffect, useId, useMemo, useState } from "react";
import {
  RuntimeService,
  SettingsService,
  StrategiesService,
  type ConnectionsSnapshot,
  type GroupView,
  type StrategySummary,
  type TrafficSample,
} from "../mygo";
import { Card, PageHeader } from "../components/Card";
import { Toggle } from "../components/Toggle";
import { Icon } from "../components/Icon";
import {
  Alert,
  Badge,
  CopyButton,
  Select,
  Skeleton,
  cn,
  smBtn,
  smallBtnCls,
} from "../components/ui";
import type { PageId } from "../components/Sidebar";
import { useRuntime } from "../stores/useRuntime";
import { formatBytes, formatRate, formatTime } from "../lib/format";
import { t, useT } from "../lib/i18n";

const GROUP_TYPE_LABEL: Record<string, string> = {
  select: "手动选择",
  "url-test": "自动测优",
  fallback: "故障转移",
  "load-balance": "负载均衡",
};

function GroupRow({
  group,
  busy,
  onSelect,
}: {
  group: GroupView;
  busy: boolean;
  onSelect: (groupID: string, nodeID: string) => void;
}) {
  const members = group.members ?? [];
  const isSelect = group.type === "select";
  return (
    <li className="flex flex-wrap items-center gap-3 py-3 first:pt-0 last:pb-0">
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-2">
          <span className="truncate text-[13px] font-medium text-fg">{group.name}</span>
          <Badge tone={isSelect ? "accent" : "cyan"}>{t(GROUP_TYPE_LABEL[group.type] ?? group.type)}</Badge>
        </div>
        {!isSelect && (
          <p className="mt-1 truncate text-[11px] text-muted">
            {t("当前")} <span className="font-medium text-fg">{group.now || "—"}</span>
          </p>
        )}
      </div>
      {isSelect && members.length > 0 ? (
        <Select
          value={group.nowNodeId ?? ""}
          disabled={busy}
          onChange={(e) => onSelect(group.id, e.target.value)}
          className="w-56 max-w-full"
        >
          {!group.nowNodeId && <option value="">{group.now || t("请选择节点")}</option>}
          {members.map((m) => (
            <option key={m.nodeId} value={m.nodeId}>
              {m.name}
            </option>
          ))}
        </Select>
      ) : (
        <Badge tone="neutral" className="max-w-56 truncate rounded-lg px-2.5 py-1 font-mono text-[12px]">
          {group.now || "—"}
        </Badge>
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
  const [prefLoaded, setPrefLoaded] = useState(false);
  const [strategies, setStrategies] = useState<StrategySummary[]>([]);
  const [connections, setConnections] = useState<ConnectionsSnapshot | null>(null);
  const [closingConns, setClosingConns] = useState(false);

  useEffect(() => {
    SettingsService.all()
      .then((all) => {
        setPrefSystemProxy(all.systemProxy === "1");
        setPrefTun(all.tunMode === "1");
        setPrefLoaded(true);
      })
      .catch(() => setPrefLoaded(true));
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
    <div className="mx-auto max-w-5xl px-8 py-8">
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
                      {running && status.mixedPort ? (
                        <>
                          <span className="rounded-md border border-line bg-bg/50 px-2 py-0.5 font-mono text-[12px] text-fg tabular-nums">
                            127.0.0.1:{status.mixedPort}
                          </span>
                          <CopyButton text={`127.0.0.1:${status.mixedPort}`} label={t("复制端口")} />
                          <span>{t("本地混合端口")}</span>
                        </>
                      ) : (
                        <span>{t("本地端口启动后分配")}</span>
                      )}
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
            subtitle={t("手动选择组可直接切换节点；自动组由内核按延迟选择。")}
          >
            {running && status.groups && status.groups.length > 0 ? (
              <ul className="divide-y divide-line">
                {status.groups.map((g) => (
                  <GroupRow
                    key={g.id || g.name}
                    group={g}
                    busy={busy}
                    onSelect={(groupID, nodeID) => void runtime.selectNode(groupID, nodeID)}
                  />
                ))}
              </ul>
            ) : (
              <div className="flex flex-col items-center gap-2 rounded-xl border border-dashed border-line bg-panel-2/30 px-4 py-8 text-center">
                <Icon name="route" className="size-5 text-faint" />
                <p className="max-w-md text-[13px] leading-relaxed text-muted">
                  {running
                    ? t("当前策略没有代理组，流量按规则直连或拒绝。")
                    : t("开启代理后在这里显示各组与当前出口。")}
                </p>
                {onNavigate && (
                  <button
                    type="button"
                    onClick={() => onNavigate("strategies")}
                    className={cn(smallBtnCls, smBtn, "mt-1")}
                  >
                    {t("前往策略页")}
                  </button>
                )}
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
    </div>
  );
}
