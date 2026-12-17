import { useMemo, useState } from "react";
import { NodesService } from "../mygo";
import { PageHeader } from "../components/Card";
import { EmptyState } from "../components/EmptyState";
import { ImportDialog } from "../components/ImportDialog";
import { useNodes } from "../stores/useNodes";

function latencyClass(error?: string, value?: number) {
  if (error) return "bg-red-500/12 text-red-600 dark:text-red-400";
  if (value == null) return "bg-panel-2 text-muted";
  if (value < 150) return "bg-emerald-500/15 text-emerald-700 dark:text-emerald-400";
  if (value < 400) return "bg-amber-500/15 text-amber-700 dark:text-amber-400";
  return "bg-orange-500/15 text-orange-700 dark:text-orange-400";
}

function TestBadge({ test }: { test?: { value: number; error: string } }) {
  if (!test) return <span className="text-xs text-muted">未测</span>;
  if (test.error) {
    return (
      <span className={`rounded-full px-2 py-0.5 text-[11px] font-medium ${latencyClass(test.error)}`} title={test.error}>
        不可用
      </span>
    );
  }
  return (
    <span className={`rounded-full px-2 py-0.5 font-mono text-[11px] font-medium ${latencyClass(undefined, test.value)}`}>
      {Math.round(test.value)} ms
    </span>
  );
}

function formatBytes(n: number) {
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

export function Nodes() {
  const { loading, error, nodes, subscriptions, tests, reload, testTCPing } = useNodes();
  const [importTab, setImportTab] = useState<"subscription" | "links" | null>(null);
  const [query, setQuery] = useState("");
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState<string | null>(null);

  const subName = useMemo(() => {
    const m = new Map(subscriptions.map((s) => [s.id, s.name]));
    return (id?: string) => (id ? m.get(id) ?? "未知订阅" : "手动导入");
  }, [subscriptions]);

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

  const runTest = async () => {
    setBusy(true);
    setNotice(null);
    try {
      await testTCPing([...selected]);
      setNotice(selected.size > 0 ? `TCP 测试完成（${selected.size} 个节点）` : "TCP 测试完成（全部启用节点）");
    } finally {
      setBusy(false);
    }
  };

  const toggleNode = async (id: string, enabled: boolean) => {
    try {
      await NodesService.setNodeEnabled(id, enabled);
      await reload();
    } catch (e) {
      setNotice(String(e));
    }
  };

  const removeNode = async (id: string) => {
    try {
      await NodesService.deleteNode(id);
      await reload();
    } catch (e) {
      setNotice(String(e));
    }
  };

  const removeSub = async (id: string, name: string) => {
    if (!window.confirm(`删除订阅「${name}」及其所有节点？`)) return;
    try {
      await NodesService.deleteSubscription(id);
      await reload();
    } catch (e) {
      setNotice(String(e));
    }
  };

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
        <p className="mb-4 rounded-lg border border-red-500/30 bg-red-500/10 px-3 py-2 text-[13px] text-red-600 dark:text-red-400">
          {error}
        </p>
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
                    setNotice(String(e));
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
            <span className="text-xs text-muted">共 {nodes.length} 个节点</span>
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
                disabled={busy}
                onClick={() => void runTest()}
                className="rounded-lg border border-line bg-panel px-3 py-1.5 text-[13px] font-medium hover:border-accent disabled:opacity-40"
              >
                {busy ? "测试中…" : selected.size > 0 ? `TCP 测活（${selected.size}）` : "TCP 测活（全部启用）"}
              </button>
            </div>
          </div>

          <div className="space-y-5">
            {grouped.map(([subId, list]) => (
              <section key={subId || "manual"}>
                <h3 className="mb-1.5 px-1 text-xs font-medium text-muted">{subName(subId || undefined)}</h3>
                <ul className="divide-y divide-line overflow-hidden rounded-[var(--radius-card)] border border-line bg-panel">
                  {list.map((n) => {
                    const test = tests[n.id]?.tcping;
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
                        <span className="hidden w-48 shrink-0 truncate font-mono text-[11px] text-muted md:block">
                          {n.server}:{n.port}
                        </span>
                        <TestBadge test={test} />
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
