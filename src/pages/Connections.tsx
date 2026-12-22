import { useCallback, useEffect, useMemo, useState } from "react";
import {
  RuntimeService,
  type Connection,
  type ConnectionsSnapshot,
} from "../mygo";
import { Card, PageHeader } from "../components/Card";
import { EmptyState } from "../components/EmptyState";
import { Icon } from "../components/Icon";
import { useConfirm } from "../components/Confirm";
import { Alert, Spinner, cn, inputCls, smallBtnCls } from "../components/ui";
import { useRuntime } from "../stores/useRuntime";
import { errorMessage, formatBytes } from "../lib/format";
import { useT } from "../lib/i18n";

const MAX_ROWS = 200;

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
    c.rule,
    c.rulePayload,
    ...(c.chains ?? []),
    c.chains?.length ? [...c.chains].reverse().join(" → ") : "",
  ];
  return parts.filter(Boolean).join(" ").toLowerCase();
}

export function Connections() {
  const { t } = useT();
  const confirm = useConfirm();
  const runtime = useRuntime();
  const running = runtime.status?.running ?? false;
  const [snapshot, setSnapshot] = useState<ConnectionsSnapshot | null>(null);
  const [query, setQuery] = useState("");
  const [refreshing, setRefreshing] = useState(false);
  const [closing, setClosing] = useState(false);
  const [error, setError] = useState<string | null>(null);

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

  const shown = filtered.slice(0, MAX_ROWS);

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

  return (
    <div className="mx-auto w-full max-w-6xl min-w-0 px-4 py-6 sm:px-8 sm:py-8">
      <PageHeader
        icon={<Icon name="activity" className="size-4" />}
        title={t("活动连接")}
        subtitle={t("实时查看经代理转发的连接、命中规则与出站链路。每 2 秒自动刷新。")}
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

      <div className="sticky top-0 z-20 -mx-4 mb-4 border-b border-line bg-bg px-4 py-3 sm:-mx-8 sm:px-8">
        <div className="flex flex-wrap items-center gap-2">
          <div className="relative min-w-56 flex-1 sm:max-w-md">
            <Icon name="search" className="pointer-events-none absolute top-1/2 left-3 size-3.5 -translate-y-1/2 text-faint" />
            <input
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder={t("搜索主机、IP、端口、规则或出站链路")}
              aria-label={t("搜索主机、IP、端口、规则或出站链路")}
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
          <span className="text-[12px] text-muted tabular-nums">
            {query.trim()
              ? t("匹配 {n} 条", { n: filtered.length })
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
          description={t("开启代理后，这里会实时显示活动的连接、命中规则与出站链路。")}
        />
      ) : list.length === 0 ? (
        <p className="rounded-[var(--radius-card)] border border-dashed border-line px-4 py-10 text-center text-[13px] text-muted">
          {t("暂无活动连接。")}
        </p>
      ) : filtered.length === 0 ? (
        <p className="rounded-[var(--radius-card)] border border-dashed border-line px-4 py-10 text-center text-[13px] text-muted">
          {t("没有符合搜索条件的连接。")}
        </p>
      ) : (
        <Card bodyClassName="p-0">
          <div className="hidden gap-4 border-b border-line px-4 py-2 text-[11px] font-medium text-faint md:grid md:grid-cols-[minmax(0,1.6fr)_minmax(0,1.1fr)_minmax(0,1fr)_auto]">
            <span>{t("主机")}</span>
            <span>{t("规则")}</span>
            <span>{t("出站链路")}</span>
            <span className="text-right">{t("流量")}</span>
          </div>
          <ul className="divide-y divide-line">
            {shown.map((c) => {
              const rule = connRule(c);
              const chain = connChain(c);
              return (
                <li
                  key={c.id}
                  className="grid gap-1.5 px-4 py-2.5 text-[12px] transition-colors hover:bg-panel-2/40 md:grid-cols-[minmax(0,1.6fr)_minmax(0,1.1fr)_minmax(0,1fr)_auto] md:items-center md:gap-4"
                >
                  <div className="min-w-0">
                    <div className="flex items-center gap-1.5">
                      <span className="shrink-0 rounded border border-line bg-panel-2/60 px-1 py-0.5 font-mono text-[10px] uppercase text-muted">
                        {c.network || "—"}
                      </span>
                      <span className="truncate font-mono text-[12px] text-fg">{connAddress(c)}</span>
                    </div>
                    {(c.type || c.processPath || c.sourceIp) && (
                      <div className="mt-0.5 truncate text-[11px] text-faint">
                        {[c.type, c.sourceIp ? `${c.sourceIp}${c.sourcePort ? `:${c.sourcePort}` : ""}` : undefined, c.processPath]
                          .filter(Boolean)
                          .join(" · ")}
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
            })}
          </ul>
          {filtered.length > shown.length && (
            <p className="border-t border-line px-4 py-2 text-[11px] text-faint">
              {t("仅显示前 {n} 条", { n: shown.length })}
            </p>
          )}
        </Card>
      )}

      <p className="mt-3 px-1 text-[11px] leading-relaxed text-faint">
        {t("搜索支持多个关键词（空格分隔，同时匹配）；可按主机、IP、端口、规则、出站链路或进程名定位。")}
      </p>
    </div>
  );
}
