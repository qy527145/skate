import { useMemo, useState } from "react";
import { NodesService, type NodeTest, type Subscription } from "../mygo";
import { PageHeader } from "../components/Card";
import { EmptyState } from "../components/EmptyState";
import { ImportDialog } from "../components/ImportDialog";
import { Modal } from "../components/Modal";
import { Toggle } from "../components/Toggle";
import { Icon } from "../components/Icon";
import {
  Alert,
  Badge,
  Field,
  IconButton,
  Select,
  Spinner,
  cn,
  inputCls,
  primaryBtnCls,
  smallBtnCls,
} from "../components/ui";
import { t, useT } from "../lib/i18n";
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
      <span
        className="inline-flex h-5 min-w-[64px] items-center justify-center rounded-md border border-line bg-panel-2/50 px-1.5 font-mono text-[10px] text-faint"
        title={t("尚未测试")}
      >
        {label} —
      </span>
    );
  }
  const cls = speed ? speedClass(test.error, test.value) : latencyClass(test.error, test.value);
  const valueText = speed ? formatMbps(test.value) : `${Math.round(test.value)} ms`;
  const text = test.error ? `${label} ${t("失败")}` : `${label} ${valueText}`;
  const title = test.error
    ? `${test.error}${test.testedAt ? ` · ${formatTime(test.testedAt)}` : ""}`
    : `${valueText}${test.testedAt ? ` · ${formatTime(test.testedAt)}` : ""}`;
  return (
    <span
      className={cn(
        "inline-flex h-5 min-w-[64px] items-center justify-center rounded-md border px-1.5 font-mono text-[10px] font-medium tabular-nums",
        cls,
      )}
      title={title}
    >
      {text}
    </span>
  );
}

export function Nodes() {
  const { t } = useT();
  const { loading, error, nodes, subscriptions, tests, task, reload, runTest, cancelTest, clearError } = useNodes();
  const [importTab, setImportTab] = useState<"subscription" | "links" | null>(null);
  const [query, setQuery] = useState("");
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState<string | null>(null);
  const [editSub, setEditSub] = useState<Subscription | null>(null);
  const [editName, setEditName] = useState("");
  const [editUA, setEditUA] = useState("");
  const [editUseProxy, setEditUseProxy] = useState(false);
  const [editEnabled, setEditEnabled] = useState(true);
  const [savingSub, setSavingSub] = useState(false);

  const subName = useMemo(() => {
    const m = new Map(subscriptions.map((s) => [s.id, s.name]));
    return (id?: string) => (id ? m.get(id) ?? t("未知订阅") : t("手动导入"));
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

  const toggleAll = (list: typeof nodes) => {
    setSelected((prev) => {
      const allSelected = list.length > 0 && list.every((n) => prev.has(n.id));
      const next = new Set(prev);
      if (allSelected) list.forEach((n) => next.delete(n.id));
      else list.forEach((n) => next.add(n.id));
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
    if (!window.confirm(t("删除订阅「{name}」及其所有节点？", { name }))) return;
    try {
      await NodesService.deleteSubscription(id);
      await reload();
    } catch (e) {
      setNotice(errorMessage(e));
    }
  };

  const openEditSub = (sub: Subscription) => {
    setEditSub(sub);
    setEditName(sub.name);
    setEditUA(sub.userAgent ?? "");
    setEditUseProxy(!!sub.useProxy);
    setEditEnabled(sub.enabled !== false);
  };

  const saveEditSub = async () => {
    if (!editSub) return;
    setSavingSub(true);
    setNotice(null);
    try {
      await NodesService.updateSubscription(editSub.id, editName, editUA, editUseProxy, editEnabled);
      await reload();
      setEditSub(null);
      setNotice(t("订阅设置已更新"));
    } catch (e) {
      setNotice(errorMessage(e));
    } finally {
      setSavingSub(false);
    }
  };

  const refreshAll = async () => {
    setBusy(true);
    setNotice(null);
    try {
      const results = await NodesService.refreshSubscriptions(false);
      const ok = results.filter((r) => r.ok).length;
      const failed = results.filter((r) => !r.ok);
      await reload();
      if (failed.length > 0) {
        setNotice(t("已刷新 {ok} 个订阅，{failed} 个失败：{error}", { ok, failed: failed.length, error: failed[0]?.error ?? "" }));
      } else {
        setNotice(t("已刷新 {n} 个订阅", { n: ok }));
      }
    } catch (e) {
      setNotice(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };

  const refreshOne = async (id: string) => {
    setBusy(true);
    setNotice(null);
    try {
      await NodesService.refreshSubscription(id);
      await reload();
    } catch (e) {
      setNotice(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };

  const enabledCount = useMemo(() => nodes.filter((n) => n.enabled).length, [nodes]);
  const scopeText =
    selected.size > 0 ? t("已选 {n} 个", { n: selected.size }) : t("全部启用（{n} 个）", { n: enabledCount });
  const pct = task && task.total > 0 ? Math.min(100, (task.done / task.total) * 100) : 0;

  return (
    <div className="mx-auto w-full max-w-6xl min-w-0 px-4 py-6 sm:px-8 sm:py-8">
      <PageHeader
        icon={<Icon name="globe" className="size-4" />}
        title={t("节点")}
        subtitle={t("导入订阅或单条链接，测活后选择可用节点。")}
        actions={
          <>
            <button type="button" onClick={() => setImportTab("links")} className={smallBtnCls}>
              <Icon name="link" className="size-3.5" />
              {t("导入节点链接")}
            </button>
            <button type="button" onClick={() => setImportTab("subscription")} className={primaryBtnCls}>
              <Icon name="plus" className="size-3.5" />
              {t("导入订阅")}
            </button>
          </>
        }
      />

      {error && (
        <div className="mb-4">
          <Alert tone="danger" onDismiss={clearError} dismissLabel={t("关闭")}>
            {error}
          </Alert>
        </div>
      )}
      {notice && (
        <div className="mb-4">
          <Alert tone="info" onDismiss={() => setNotice(null)} dismissLabel={t("关闭")}>
            {notice}
          </Alert>
        </div>
      )}

      {subscriptions.length > 0 && (
        <section className="mb-6">
          <div className="mb-2.5 flex flex-wrap items-center justify-between gap-2 px-0.5">
            <div>
              <h2 className="flex items-center gap-1.5 text-[14px] font-semibold tracking-tight text-fg">
                <Icon name="wifi" className="size-4 text-accent" />
                {t("订阅")}
              </h2>
              <p className="mt-0.5 text-[11px] text-muted">{t("自动刷新间隔可在设置页配置。")}</p>
            </div>
            <button type="button" disabled={busy} onClick={() => void refreshAll()} className={smallBtnCls}>
              {busy ? <Spinner /> : <Icon name="refresh" className="size-3.5" />}
              {t("刷新全部")}
            </button>
          </div>
          <div className="grid gap-2.5 lg:grid-cols-2">
            {subscriptions.map((sub) => {
              const used = sub.info.upload + sub.info.download;
              const pctUsed = sub.info.total > 0 ? Math.min(100, (used / sub.info.total) * 100) : 0;
              return (
                <div
                  key={sub.id}
                  className={cn(
                    "rounded-[var(--radius-card)] border border-line bg-panel/85 p-4 shadow-card backdrop-blur-sm transition-colors",
                    sub.enabled === false && "opacity-60",
                  )}
                >
                  <div className="flex items-start gap-2.5">
                    <span className="mt-0.5 grid size-8 shrink-0 place-items-center rounded-lg border border-line bg-panel-2 text-accent">
                      <Icon name="wifi" className="size-4" />
                    </span>
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <h3 className="truncate text-[13px] font-semibold text-fg">{sub.name}</h3>
                        <Badge tone="neutral">{sub.nodeCount} {t("个节点")}</Badge>
                        {sub.useProxy && <Badge tone="accent">{t("经代理拉取")}</Badge>}
                        {sub.enabled === false && <Badge>{t("已停用")}</Badge>}
                      </div>
                      <p className="mt-1 truncate font-mono text-[11px] text-faint">{sub.url}</p>
                      {sub.userAgent && <p className="mt-0.5 truncate text-[11px] text-faint">UA: {sub.userAgent}</p>}
                      {sub.lastError && <p className="mt-1 text-[11px] leading-relaxed text-danger">{sub.lastError}</p>}
                    </div>
                    <div className="flex shrink-0 items-center gap-0.5">
                      <IconButton
                        icon="refresh"
                        label={t("刷新")}
                        size="sm"
                        disabled={busy}
                        onClick={() => void refreshOne(sub.id)}
                      />
                      <IconButton icon="edit" label={t("编辑订阅")} size="sm" onClick={() => openEditSub(sub)} />
                      <IconButton
                        icon="trash"
                        label={t("删除")}
                        size="sm"
                        tone="danger"
                        onClick={() => void removeSub(sub.id, sub.name)}
                      />
                    </div>
                  </div>
                  {sub.info.total > 0 && (
                    <div className="mt-3">
                      <div className="flex items-center justify-between gap-2 text-[11px] text-muted">
                        <span>
                          {t("已用")}{" "}
                          <span className="font-mono text-fg tabular-nums">
                            {formatBytes(used)} / {formatBytes(sub.info.total)}
                          </span>
                        </span>
                        {sub.info.expire ? (
                          <span>
                            {t("到期")} <span className="font-mono text-fg tabular-nums">{new Date(sub.info.expire * 1000).toLocaleDateString()}</span>
                          </span>
                        ) : null}
                      </div>
                      <div className="mt-1.5 h-1.5 overflow-hidden rounded-full bg-panel-2">
                        <div
                          className="h-full rounded-full bg-gradient-to-r from-accent to-cyan transition-[width] duration-500 ease-out"
                          style={{ width: `${pctUsed}%` }}
                        />
                      </div>
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        </section>
      )}

      {loading ? (
        <div className="flex items-center justify-center gap-2 py-16 text-[13px] text-muted">
          <Spinner />
          {t("加载中…")}
        </div>
      ) : nodes.length === 0 ? (
        <EmptyState
          icon={<Icon name="globe" className="size-5" />}
          title={t("还没有节点")}
          description={t("导入一个订阅链接，或粘贴节点分享链接。导入前会先解析预览，确认后再保存。")}
          actions={
            <button type="button" onClick={() => setImportTab("subscription")} className={primaryBtnCls}>
              <Icon name="plus" className="size-3.5" />
              {t("导入订阅")}
            </button>
          }
        />
      ) : (
        <>
          <div className="mb-3 flex flex-wrap items-center gap-2">
            <div className="relative w-64">
              <Icon name="search" className="pointer-events-none absolute top-1/2 left-3 size-3.5 -translate-y-1/2 text-faint" />
              <input
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder={t("搜索名称、地址或协议")}
                className={cn(inputCls, "h-8 py-0 pl-8 text-[12px]")}
              />
            </div>
            <span className="text-[12px] text-muted">
              {t("共 {n} 个节点", { n: nodes.length })} · {t("测试范围：")}
              <span className={cn("font-medium", selected.size > 0 ? "text-accent" : "text-fg")}>{scopeText}</span>
            </span>
            <div className="ml-auto flex flex-wrap items-center gap-1.5">
              {selected.size > 0 && (
                <button
                  type="button"
                  onClick={() => setSelected(new Set())}
                  className="rounded-lg px-2 py-1 text-[12px] text-muted transition-colors hover:bg-panel-2 hover:text-fg"
                >
                  {t("清除选择（{n}）", { n: selected.size })}
                </button>
              )}
              <div className="flex items-center gap-1 rounded-xl border border-line bg-panel/70 p-1">
                {(
                  [
                    ["tcping", "TCP 测活", t("直接探测节点服务器的 TCP 端口是否可达")],
                    ["delay", "延迟测试", t("通过内核向测试地址发起请求，测量真实代理延迟")],
                    ["speed", "测速", t("经探针节点下载测速文件，耗时较长，可随时取消")],
                  ] as const
                ).map(([kind, label, title]) => (
                  <button
                    key={kind}
                    type="button"
                    disabled={!!task}
                    onClick={() => startTest(kind)}
                    title={title}
                    className="inline-flex h-7 items-center gap-1.5 rounded-lg px-2.5 text-[12px] font-medium text-fg transition-colors hover:bg-panel-2 disabled:opacity-40"
                  >
                    <Icon name={kind === "speed" ? "gauge" : kind === "delay" ? "zap" : "activity"} className="size-3.5 text-accent" />
                    {t(label)}
                  </button>
                ))}
              </div>
            </div>
          </div>

          {task && (
            <div className="mb-3 rounded-[var(--radius-card)] border border-accent/25 bg-accent/[0.06] px-4 py-3">
              <div className="flex items-center gap-3">
                <Spinner />
                <span className="text-[13px] font-medium text-fg">{t(KIND_LABEL[task.kind])}</span>
                <span className="truncate font-mono text-[12px] text-muted tabular-nums">
                  {task.total > 0 ? `${task.done} / ${task.total}` : t("准备中…")}
                  {task.current ? ` · ${nodeName(task.current)}` : ""}
                  {task.kind === "speed" && task.total > 0 && task.done < task.total ? ` · ${t("正在测速")}` : ""}
                </span>
                <button
                  type="button"
                  onClick={cancelTest}
                  className="ml-auto shrink-0 rounded-lg border border-line-strong px-2.5 py-1 text-[12px] text-muted transition-colors hover:border-danger/50 hover:text-danger"
                >
                  {t("取消")}
                </button>
              </div>
              <div className="mt-2.5 h-1.5 overflow-hidden rounded-full bg-panel-2">
                {task.total > 0 ? (
                  <div
                    className="h-full rounded-full bg-gradient-to-r from-accent to-cyan transition-[width] duration-300 ease-out"
                    style={{ width: `${pct}%` }}
                  />
                ) : (
                  <div className="h-full w-1/3 animate-pulse rounded-full bg-accent" />
                )}
              </div>
            </div>
          )}

          <div className="space-y-6">
            {grouped.map(([subId, list]) => {
              const allChecked = list.length > 0 && list.every((n) => selected.has(n.id));
              return (
                <section key={subId || "manual"}>
                  <div className="mb-2 flex items-center gap-2 px-1">
                    <h3 className="text-[12px] font-semibold tracking-wide text-muted uppercase">
                      {subName(subId || undefined)}
                    </h3>
                    <span className="text-[11px] text-faint">{list.length}</span>
                    <button
                      type="button"
                      onClick={() => toggleAll(list)}
                      className="ml-auto text-[11px] text-muted transition-colors hover:text-fg"
                    >
                      {allChecked ? t("取消全选") : t("全选")}
                    </button>
                  </div>
                  <ul className="divide-y divide-line overflow-hidden rounded-[var(--radius-card)] border border-line bg-panel/85 shadow-card backdrop-blur-sm">
                    {list.map((n) => {
                      const tr = tests[n.id] ?? {};
                      const checked = selected.has(n.id);
                      return (
                        <li
                          key={n.id}
                          className={cn(
                            "group flex flex-wrap items-center gap-3 px-3.5 py-2.5 transition-colors hover:bg-panel-2/40",
                            !n.enabled && "opacity-55",
                            checked && "bg-accent/[0.04]",
                          )}
                        >
                          <input
                            type="checkbox"
                            checked={checked}
                            onChange={() => toggle(n.id)}
                            aria-label={t("选择 {name}", { name: n.name })}
                            className="size-3.5 shrink-0 accent-[var(--color-accent)]"
                          />
                          <span className="w-16 shrink-0 rounded-md border border-line bg-panel-2 px-1.5 py-0.5 text-center font-mono text-[10px] font-medium uppercase text-muted">
                            {n.protocol}
                          </span>
                          <div className="min-w-0 flex-1">
                            <div className="truncate text-[13px] font-medium text-fg">{n.name}</div>
                            <div className="mt-0.5 truncate font-mono text-[11px] text-faint lg:hidden">
                              {n.server}:{n.port}
                            </div>
                          </div>
                          <span className="hidden w-44 shrink-0 truncate font-mono text-[11px] text-muted lg:block">
                            {n.server}:{n.port}
                          </span>
                          <div className="flex shrink-0 items-center gap-1">
                            <ResultBadge label="TCP" test={tr.tcping} />
                            <ResultBadge label={t("延迟")} test={tr.delay} />
                            <ResultBadge label={t("测速")} test={tr.speed} speed />
                          </div>
                          <div className="flex shrink-0 items-center gap-1 pl-1">
                            <Toggle
                              checked={n.enabled}
                              onChange={() => void toggleNode(n.id, !n.enabled)}
                              label={n.enabled ? t("停用") : t("启用")}
                            />
                            <IconButton
                              icon="trash"
                              label={t("删除")}
                              size="sm"
                              tone="danger"
                              onClick={() => void removeNode(n.id)}
                            />
                          </div>
                        </li>
                      );
                    })}
                  </ul>
                </section>
              );
            })}
          </div>
        </>
      )}

      {editSub && (
        <Modal
          title={t("编辑订阅")}
          onClose={() => setEditSub(null)}
          footer={
            <>
              <button type="button" onClick={() => setEditSub(null)} className={smallBtnCls}>
                {t("取消")}
              </button>
              <button type="button" disabled={savingSub} onClick={() => void saveEditSub()} className={primaryBtnCls}>
                {savingSub ? t("保存中…") : t("保存")}
              </button>
            </>
          }
        >
          <div className="space-y-3.5">
            <Field label={t("订阅名称")}>
              <input value={editName} onChange={(e) => setEditName(e.target.value)} className={inputCls} />
            </Field>
            <Field label={t("User-Agent（可选，默认 clash.meta）")}>
              <input
                value={editUA}
                onChange={(e) => setEditUA(e.target.value)}
                placeholder="clash.meta"
                className={cn(inputCls, "font-mono text-[12px]")}
              />
            </Field>
            <div className="divide-y divide-line rounded-xl border border-line bg-panel-2/30 px-3.5">
              <div className="flex items-center justify-between gap-3 py-3">
                <div>
                  <div className="text-[13px] font-medium text-fg">{t("经本地代理拉取")}</div>
                  <p className="mt-0.5 text-[11px] text-muted">{t("经本地代理拉取（需先开启代理）")}</p>
                </div>
                <Toggle checked={editUseProxy} onChange={() => setEditUseProxy((v) => !v)} label={t("经代理拉取")} />
              </div>
              <div className="flex items-center justify-between gap-3 py-3">
                <div>
                  <div className="text-[13px] font-medium text-fg">{t("自动刷新")}</div>
                  <p className="mt-0.5 text-[11px] text-muted">{t("启用")}</p>
                </div>
                <Toggle checked={editEnabled} onChange={() => setEditEnabled((v) => !v)} label={t("自动刷新")} />
              </div>
            </div>
          </div>
        </Modal>
      )}

      {importTab && (
        <ImportDialog
          defaultTab={importTab}
          onClose={() => setImportTab(null)}
          onImported={() => {
            setNotice(t("导入成功"));
            void reload();
          }}
        />
      )}
    </div>
  );
}
