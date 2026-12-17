import { useMemo, useState } from "react";
import { NodesService, type NodeTest } from "../mygo";
import { PageHeader } from "../components/Card";
import { EmptyState } from "../components/EmptyState";
import { ImportDialog } from "../components/ImportDialog";
import { useNodes, type TestKind } from "../stores/useNodes";
import { errorMessage, formatBytes, formatMbps, formatTime, latencyClass, speedClass } from "../lib/format";

const KIND_LABEL: Record<TestKind, string> = {
  tcping: "TCP 测活",
  delay: "延迟测试",
  speed: "测速",
};

function ResultBadge({ label, test, speed }: { label: string; test?: NodeTest; speed?: boolean }) {
  if (!test) {
    return (
      <span className="rounded-full bg-panel-2 px-2 py-0.5 text-[11px] text-muted" title="尚未测试">
        {label} —
      </span>
    );
  }
  const cls = speed ? speedClass(test.error, test.value) : latencyClass(test.error, test.value);
  const valueText = speed ? formatMbps(test.value) : `${Math.round(test.value)} ms`;
  const text = test.error ? `${label} 失败` : `${label} ${valueText}`;
  const title = test.error
    ? `${test.error}${test.testedAt ? ` · ${formatTime(test.testedAt)}` : ""}`
    : `${valueText}${test.testedAt ? ` · ${formatTime(test.testedAt)}` : ""}`;
  return (
    <span className={`rounded-full px-2 py-0.5 font-mono text-[11px] font-medium ${cls}`} title={title}>
      {text}
    </span>
  );
}

export function Nodes() {
  const { loading, error, nodes, subscriptions, tests, task, reload, runTest, cancelTest, clearError } = useNodes();
  const [importTab, setImportTab] = useState<"subscription" | "links" | null>(null);
  const [query, setQuery] = useState("");
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState<string | null>(null);

  const subName = useMemo(() => {
    const m = new Map(subscriptions.map((s) => [s.id, s.name]));
    return (id?: string) => (id ? m.get(id) ?? "未知订阅" : "手动导入");
  }, [subscriptions]);

  const nodeName = useMemo(() => {
    const m = new Map(nodes.map((n) => [n.id, n.name]));
    return (id?: string) => (id ? m.get(id) ?? id : "");
  }, [nodes]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return nodes;
    return nodes.filter(
      (n) =>
        n.name.toLowerCase().includes(q) ||
        n.server.toLowerCase().includes(q) ||
        n.protocol.toLowerCase().includes(q),
    );
  }, [nodes, query]);

  const grouped = useMemo(() => {
    const groups = new Map<string, typeof nodes>();
    for (const n of filtered) {
      const key = n.subscriptionId || "";
      const list = groups.get(key) ?? [];
      list.push(n);
      groups.set(key, list);
    }
    return [...groups.entries()].sort((a, b) => subName(a[0] || undefined).localeCompare(subName(b[0] || undefined)));
  }, [filtered, subName]);

  const toggle = (id: string) => {
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };

  const startTest = (kind: TestKind) => {
    setNotice(null);
    void runTest(kind, [...selected]);
  };

  const toggleNode = async (id: string, enabled: boolean) => {
    try {
      await NodesService.setNodeEnabled(id, enabled);
      await reload();
    } catch (e) {
      setNotice(errorMessage(e));
    }
  };

  const removeNode = async (id: string) => {
    try {
      await NodesService.deleteNode(id);
      await reload();
    } catch (e) {
      setNotice(errorMessage(e));
    }
  };

  const removeSub = async (id: string, name: string) => {
    if (!window.confirm(`删除订阅「${name}」及其所有节点？`)) return;
    try {
      await NodesService.deleteSubscription(id);
      await reload();
    } catch (e) {
      setNotice(errorMessage(e));
    }
  };

  const enabledCount = useMemo(() => nodes.filter((n) => n.enabled).length, [nodes]);
  const scopeText = selected.size > 0 ? `已选 ${selected.size} 个` : `全部启用（${enabledCount} 个）`;
  const pct = task && task.total > 0 ? Math.min(100, (task.done / task.total) * 100) : 0;

  return (
    <div className="mx-auto max-w-5xl px-8 py-7">
      <div className="flex items-start justify-between gap-4">
        <PageHeader title="节点" subtitle="导入订阅或单条链接，测活后选择可用节点。" />
        <div className="mt-1 flex gap-2">
          <button
            type="button"
            onClick={() => setImportTab("subscription")}
            className="rounded-lg bg-accent px-3 py-1.5 text-[13px] font-medium text-white hover:opacity-90"
          >
            导入订阅
          </button>
          <button
            type="button"
            onClick={() => setImportTab("links")}
            className="rounded-lg border border-line bg-panel px-3 py-1.5 text-[13px] font-medium hover:border-accent"
          >
            导入节点链接
          </button>
        </div>
      </div>

      {error && (
        <div className="mb-4 flex items-center gap-3 rounded-lg border border-red-500/30 bg-red-500/10 px-3 py-2 text-[13px] text-red-600 dark:text-red-400">
          <span className="min-w-0 flex-1">{error}</span>
          <button type="button" onClick={clearError} className="shrink-0 text-xs underline-offset-2 hover:underline">
            关闭
          </button>
        </div>
      )}
      {notice && (
        <p className="mb-4 rounded-lg border border-line bg-panel px-3 py-2 text-[13px] text-muted">{notice}</p>
      )}

      {subscriptions.length > 0 && (
        <div className="mb-5 space-y-2">
          {subscriptions.map((sub) => (
            <div
              key={sub.id}
              className="flex items-center gap-3 rounded-[var(--radius-card)] border border-line bg-panel px-4 py-3"
            >
              <div className="min-w-0 flex-1">
                <div className="flex items-center gap-2">
                  <h3 className="truncate text-[14px] font-medium">{sub.name}</h3>
                  <span className="rounded bg-panel-2 px-1.5 py-0.5 text-[11px] text-muted">{sub.nodeCount} 个节点</span>
                </div>
                <p className="mt-0.5 truncate font-mono text-[11px] text-muted">{sub.url}</p>
                {sub.lastError && <p className="mt-1 text-xs text-red-600 dark:text-red-400">{sub.lastError}</p>}
                {sub.info.total > 0 && (
                  <p className="mt-1 text-xs text-muted">
                    已用 {formatBytes(sub.info.upload + sub.info.download)} / {formatBytes(sub.info.total)}
                    {sub.info.expire ? ` · 到期 ${new Date(sub.info.expire * 1000).toLocaleDateString()}` : ""}
                  </p>
                )}
              </div>
              <button
                type="button"
                onClick={async () => {
                  setBusy(true);
                  try {
                    await NodesService.refreshSubscription(sub.id);
                    await reload();
                  } catch (e) {
                    setNotice(errorMessage(e));
                  } finally {
                    setBusy(false);
                  }
                }}
                disabled={busy}
                className="rounded-lg border border-line px-2.5 py-1 text-xs hover:border-accent disabled:opacity-40"
              >
                刷新
              </button>
              <button
                type="button"
                onClick={() => void removeSub(sub.id, sub.name)}
                className="rounded-lg px-2.5 py-1 text-xs text-muted hover:bg-red-500/10 hover:text-red-600"
              >
                删除
              </button>
            </div>
          ))}
        </div>
      )}

      {loading ? (
        <p className="py-10 text-center text-[13px] text-muted">加载中…</p>
      ) : nodes.length === 0 ? (
        <EmptyState
          title="还没有节点"
          description="导入一个订阅链接，或粘贴节点分享链接。导入前会先解析预览，确认后再保存。"
        />
      ) : (
        <>
          <div className="mb-3 flex flex-wrap items-center gap-2">
            <input
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="搜索名称、地址或协议"
              className="w-60 rounded-lg border border-line bg-panel px-3 py-1.5 text-[13px] outline-none focus:border-accent"
            />
            <span className="text-xs text-muted">
              共 {nodes.length} 个节点 · 测试范围：{scopeText}
            </span>
            <div className="ml-auto flex items-center gap-2">
              {selected.size > 0 && (
                <button
                  type="button"
                  onClick={() => setSelected(new Set())}
                  className="text-xs text-muted hover:text-fg"
                >
                  清除选择（{selected.size}）
                </button>
              )}
              <button
                type="button"
                disabled={!!task}
                onClick={() => startTest("tcping")}
                title="直接探测节点服务器的 TCP 端口是否可达"
                className="rounded-lg border border-line bg-panel px-3 py-1.5 text-[13px] font-medium hover:border-accent disabled:opacity-40"
              >
                TCP 测活
              </button>
              <button
                type="button"
                disabled={!!task}
                onClick={() => startTest("delay")}
                title="通过内核向测试地址发起请求，测量真实代理延迟"
                className="rounded-lg border border-line bg-panel px-3 py-1.5 text-[13px] font-medium hover:border-accent disabled:opacity-40"
              >
                延迟测试
              </button>
              <button
                type="button"
                disabled={!!task}
                onClick={() => startTest("speed")}
                title="经探针节点下载测速文件，耗时较长，可随时取消"
                className="rounded-lg border border-line bg-panel px-3 py-1.5 text-[13px] font-medium hover:border-accent disabled:opacity-40"
              >
                测速
              </button>
            </div>
          </div>

          {task && (
            <div className="mb-3 rounded-[var(--radius-card)] border border-line bg-panel px-4 py-3">
              <div className="flex items-center gap-3">
                <span className="text-[13px] font-medium">{KIND_LABEL[task.kind]}</span>
                <span className="truncate text-xs text-muted">
                  {task.total > 0 ? `${task.done} / ${task.total}` : "准备中…"}
                  {task.current ? ` · ${nodeName(task.current)}` : ""}
                  {task.kind === "speed" && task.total > 0 && task.done < task.total ? " · 正在测速" : ""}
                </span>
                <button
                  type="button"
                  onClick={cancelTest}
                  className="ml-auto shrink-0 rounded-lg border border-line px-2.5 py-1 text-xs text-muted hover:border-red-500/50 hover:text-red-600"
                >
                  取消
                </button>
              </div>
              <div className="mt-2 h-1.5 overflow-hidden rounded-full bg-panel-2">
                {task.total > 0 ? (
                  <div
                    className="h-full rounded-full bg-accent transition-[width] duration-300 ease-out"
                    style={{ width: `${pct}%` }}
                  />
                ) : (
                  <div className="h-full w-1/3 animate-pulse rounded-full bg-accent" />
                )}
              </div>
            </div>
          )}

          <div className="space-y-5">
            {grouped.map(([subId, list]) => (
              <section key={subId || "manual"}>
                <h3 className="mb-1.5 px-1 text-xs font-medium text-muted">{subName(subId || undefined)}</h3>
                <ul className="divide-y divide-line overflow-hidden rounded-[var(--radius-card)] border border-line bg-panel">
                  {list.map((n) => {
                    const tr = tests[n.id] ?? {};
                    const checked = selected.has(n.id);
                    return (
                      <li
                        key={n.id}
                        className={`flex items-center gap-3 px-3.5 py-2.5 ${n.enabled ? "" : "opacity-50"}`}
                      >
                        <input
                          type="checkbox"
                          checked={checked}
                          onChange={() => toggle(n.id)}
                          aria-label={`选择 ${n.name}`}
                          className="accent-[var(--color-accent)]"
                        />
                        <span className="w-14 shrink-0 rounded bg-panel-2 px-1.5 py-0.5 text-center font-mono text-[11px] text-muted">
                          {n.protocol}
                        </span>
                        <span className="min-w-0 flex-1 truncate text-[13px]">{n.name}</span>
                        <span className="hidden w-44 shrink-0 truncate font-mono text-[11px] text-muted lg:block">
                          {n.server}:{n.port}
                        </span>
                        <div className="flex shrink-0 items-center gap-1.5">
                          <ResultBadge label="TCP" test={tr.tcping} />
                          <ResultBadge label="延迟" test={tr.delay} />
                          <ResultBadge label="测速" test={tr.speed} speed />
                        </div>
                        <button
                          type="button"
                          onClick={() => void toggleNode(n.id, !n.enabled)}
                          className="rounded-md px-2 py-1 text-[11px] text-muted hover:bg-panel-2 hover:text-fg"
                        >
                          {n.enabled ? "停用" : "启用"}
                        </button>
                        <button
                          type="button"
                          onClick={() => void removeNode(n.id)}
                          className="rounded-md px-2 py-1 text-[11px] text-muted hover:bg-red-500/10 hover:text-red-600"
                        >
                          删除
                        </button>
                      </li>
                    );
                  })}
                </ul>
              </section>
            ))}
          </div>
        </>
      )}

      {importTab && (
        <ImportDialog
          defaultTab={importTab}
          onClose={() => setImportTab(null)}
          onImported={() => {
            setNotice("导入成功");
            void reload();
          }}
        />
      )}
    </div>
  );
}
