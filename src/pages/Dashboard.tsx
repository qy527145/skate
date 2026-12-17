import { useEffect, useState } from "react";
import { SettingsService, type GroupView, type TrafficSample } from "../mygo";
import { Card, PageHeader } from "../components/Card";
import { useRuntime } from "../stores/useRuntime";
import { formatBytes, formatRate, formatTime } from "../lib/format";

const STRATEGIES = [
  { id: "rule", label: "规则", hint: "局域网地址直连，其余流量自动选择延迟最低的节点。" },
  { id: "global", label: "全局", hint: "所有流量都经「全部节点」中手动选择的节点。" },
  { id: "direct", label: "直连", hint: "不使用任何节点，所有流量直接连接。" },
];

const GROUP_TYPE_LABEL: Record<string, string> = {
  select: "手动选择",
  "url-test": "自动测速",
  fallback: "故障转移",
  "load-balance": "负载均衡",
};

function Toggle({
  checked,
  disabled,
  onChange,
  label,
}: {
  checked: boolean;
  disabled?: boolean;
  onChange: () => void;
  label: string;
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={label}
      disabled={disabled}
      onClick={onChange}
      className={`relative h-[22px] w-[38px] shrink-0 rounded-full transition-colors disabled:cursor-not-allowed disabled:opacity-40 ${
        checked ? "bg-accent" : "bg-line"
      }`}
    >
      <span
        className={`absolute top-[2px] size-[18px] rounded-full bg-white shadow-sm transition-transform ${
          checked ? "translate-x-[18px]" : "translate-x-[2px]"
        }`}
      />
    </button>
  );
}

function GroupRow({
  group,
  busy,
  onSelect,
}: {
  group: GroupView;
  busy: boolean;
  onSelect: (group: string, node: string) => void;
}) {
  return (
    <li className="flex items-center gap-3 py-2.5">
      <div className="min-w-0 flex-1">
        <div className="flex items-center gap-2">
          <span className="truncate text-[13px] font-medium">{group.name}</span>
          <span className="rounded bg-panel-2 px-1.5 py-0.5 text-[11px] text-muted">
            {GROUP_TYPE_LABEL[group.type] ?? group.type}
          </span>
        </div>
        {group.type !== "select" && (
          <p className="mt-0.5 truncate text-xs text-muted">当前：{group.now || "—"}</p>
        )}
      </div>
      {group.type === "select" ? (
        <select
          value={group.all?.includes(group.now) ? group.now : (group.all?.[0] ?? "")}
          disabled={busy || !group.all?.length}
          onChange={(e) => onSelect(group.name, e.target.value)}
          className="max-w-56 rounded-lg border border-line bg-panel-2 px-2 py-1 text-[12px] outline-none focus:border-accent disabled:opacity-50"
        >
          {(group.all ?? []).map((name) => (
            <option key={name} value={name}>
              {name}
            </option>
          ))}
        </select>
      ) : (
        <span className="max-w-56 truncate rounded-lg bg-panel-2 px-2 py-1 text-[12px] text-muted">
          {group.now || "—"}
        </span>
      )}
    </li>
  );
}

function TrafficSparkline({ samples }: { samples: TrafficSample[] }) {
  if (samples.length < 2) {
    return <p className="mt-3 text-xs text-muted">等待流量数据…</p>;
  }
  const w = 240;
  const h = 56;
  const max = Math.max(1, ...samples.map((s) => Math.max(s.up, s.down)));
  const points = (key: "up" | "down") =>
    samples
      .map((s, i) => {
        const x = (i / Math.max(1, samples.length - 1)) * w;
        const y = h - 2 - (s[key] / max) * (h - 4);
        return `${x.toFixed(1)},${y.toFixed(1)}`;
      })
      .join(" ");
  return (
    <svg viewBox={`0 0 ${w} ${h}`} preserveAspectRatio="none" className="mt-3 h-14 w-full" aria-hidden="true">
      <polyline points={points("down")} fill="none" stroke="var(--color-accent)" strokeWidth="1.5" />
      <polyline points={points("up")} fill="none" stroke="#10b981" strokeWidth="1.5" strokeDasharray="3 2" />
    </svg>
  );
}

export function Dashboard() {
  const runtime = useRuntime();
  const { status, error, busy, traffic, samples } = runtime;
  const [prefSystemProxy, setPrefSystemProxy] = useState(false);
  const [prefLoaded, setPrefLoaded] = useState(false);

  useEffect(() => {
    SettingsService.all()
      .then((all) => {
        setPrefSystemProxy(all.systemProxy === "1");
        setPrefLoaded(true);
      })
      .catch(() => setPrefLoaded(true));
  }, []);

  const strategy = status?.strategy ?? "rule";
  const strategyMeta = STRATEGIES.find((s) => s.id === strategy) ?? STRATEGIES[0]!;
  const running = status?.running ?? false;
  const sysSupported = status?.systemProxySupported ?? false;
  const sysChecked = running ? (status?.systemProxy ?? false) : prefLoaded && prefSystemProxy;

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

  const phaseLabel = status?.phase === "probing" ? "测试中" : running ? "运行中" : "未运行";
  const phaseClass =
    status?.phase === "probing"
      ? "bg-amber-500/15 text-amber-700 dark:text-amber-400"
      : running
        ? "bg-emerald-500/15 text-emerald-700 dark:text-emerald-400"
        : "bg-panel-2 text-muted";

  return (
    <div className="mx-auto max-w-4xl px-8 py-7">
      <PageHeader title="总览" subtitle="代理状态、当前策略与出口一目了然。" />

      {(error || status?.lastError) && (
        <p className="mb-4 rounded-lg border border-red-500/30 bg-red-500/10 px-3 py-2 text-[13px] text-red-600 dark:text-red-400">
          {error || status?.lastError}
        </p>
      )}
      {status?.systemProxyRecovered && (
        <p className="mb-4 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-[13px] text-amber-700 dark:text-amber-400">
          检测到上次异常退出残留的系统代理设置，已恢复为原有状态。
        </p>
      )}

      {!status ? (
        <p className="py-10 text-center text-[13px] text-muted">加载中…</p>
      ) : (
        <div className="grid gap-4 md:grid-cols-2">
          <Card className="md:col-span-2" title="代理" subtitle="开启后会在本机提供 HTTP / SOCKS5 混合端口。">
            <div className="mt-4 flex flex-wrap items-center gap-3">
              <button
                type="button"
                disabled={busy}
                onClick={() => void toggleProxy()}
                className={`inline-flex items-center gap-2 rounded-xl px-4 py-2 text-[14px] font-medium text-white transition-opacity disabled:opacity-50 ${
                  running ? "bg-red-600 hover:bg-red-700" : "bg-accent hover:opacity-90"
                }`}
              >
                <span className={`size-2 rounded-full ${running ? "bg-white" : "bg-white/80"}`} />
                {busy ? "处理中…" : running ? "停止代理" : "开启代理"}
              </button>
              <span className={`rounded-full px-2.5 py-1 text-xs font-medium ${phaseClass}`}>{phaseLabel}</span>
              <span className="font-mono text-xs text-muted">
                {running && status.mixedPort ? `127.0.0.1:${status.mixedPort}` : "本地端口启动后分配"}
              </span>
              <div className="ml-auto flex items-center gap-2.5">
                <span className="text-[13px] text-muted">设为系统代理</span>
                <Toggle
                  checked={sysChecked}
                  disabled={busy || !sysSupported}
                  onChange={() => void toggleSystemProxy()}
                  label="设为系统代理"
                />
              </div>
            </div>
            {!sysSupported && (
              <p className="mt-2 text-xs text-muted">当前平台暂不支持自动设置系统代理，可在系统设置中手动填写上面的本地端口。</p>
            )}

            <div className="mt-5 border-t border-line pt-4">
              <div className="flex items-center justify-between gap-3">
                <span className="text-[13px] font-medium">策略</span>
                <div className="inline-flex rounded-lg border border-line bg-panel-2 p-0.5">
                  {STRATEGIES.map((s) => (
                    <button
                      key={s.id}
                      type="button"
                      disabled={busy}
                      onClick={() => void runtime.setStrategy(s.id)}
                      className={`rounded-md px-3 py-1 text-[12px] font-medium transition-colors disabled:opacity-50 ${
                        strategy === s.id ? "bg-panel text-fg shadow-sm" : "text-muted hover:text-fg"
                      }`}
                    >
                      {s.label}
                    </button>
                  ))}
                </div>
              </div>
              <p className="mt-2 text-xs text-muted">{strategyMeta.hint}</p>
            </div>
          </Card>

          <Card title="实时流量" subtitle={running ? "每秒钟更新，蓝色为下行，绿色虚线为上行。" : "开启代理后显示实时速率。"}>
            <div className="mt-4 grid grid-cols-2 gap-4">
              <div>
                <div className="text-xs text-muted">下行</div>
                <div className="mt-0.5 font-mono text-xl font-semibold tabular-nums">
                  {traffic ? formatRate(traffic.down) : "—"}
                </div>
              </div>
              <div>
                <div className="text-xs text-muted">上行</div>
                <div className="mt-0.5 font-mono text-xl font-semibold tabular-nums">
                  {traffic ? formatRate(traffic.up) : "—"}
                </div>
              </div>
            </div>
            {running ? (
              <>
                <TrafficSparkline samples={samples} />
                {traffic && (
                  <p className="mt-1 font-mono text-[11px] text-muted">
                    累计 ↓ {formatBytes(traffic.downTotal)} · ↑ {formatBytes(traffic.upTotal)}
                  </p>
                )}
              </>
            ) : (
              <div className="mt-4 h-14 rounded-lg bg-panel-2/60" />
            )}
          </Card>

          <Card title="内核" subtitle="内嵌 mihomo 运行态。">
            <dl className="mt-3 grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-[13px]">
              <dt className="text-muted">状态</dt>
              <dd>{phaseLabel}</dd>
              <dt className="text-muted">版本</dt>
              <dd className="font-mono">{status.kernelVersion || "—"}</dd>
              <dt className="text-muted">混合端口</dt>
              <dd className="font-mono">{running ? status.mixedPort : "—"}</dd>
              <dt className="text-muted">测速端口</dt>
              <dd className="font-mono">{running ? status.probePort : "—"}</dd>
              <dt className="text-muted">启动时间</dt>
              <dd className="font-mono">{running ? formatTime(status.startedAt) : "—"}</dd>
            </dl>
          </Card>

          <Card className="md:col-span-2" title="出口与代理组" subtitle="手动选择组可直接切换节点；自动组由内核按延迟选择。">
            {running && status.groups && status.groups.length > 0 ? (
              <ul className="mt-2 divide-y divide-line">
                {status.groups.map((g) => (
                  <GroupRow
                    key={g.name}
                    group={g}
                    busy={busy}
                    onSelect={(group, node) => void runtime.selectGroup(group, node)}
                  />
                ))}
              </ul>
            ) : (
              <p className="mt-3 text-[13px] text-muted">
                {running ? "当前策略没有代理组，流量按规则直连或拒绝。" : "开启代理后在这里显示各组与当前出口。"}
              </p>
            )}
          </Card>
        </div>
      )}
    </div>
  );
}
