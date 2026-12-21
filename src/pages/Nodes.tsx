import { useEffect, useMemo, useRef, useState } from "react";
import { NodesService, type NodeTest, type Subscription } from "../mygo";
import { PageHeader } from "../components/Card";
import { EmptyState } from "../components/EmptyState";
import { ImportDialog } from "../components/ImportDialog";
import { Modal } from "../components/Modal";
import { Toggle } from "../components/Toggle";
import { Icon, type IconName } from "../components/Icon";
import {
  Alert,
  Badge,
  Field,
  IconButton,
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

/** The single number shown on a row: latency from a real delay test, else TCP. */
function primaryDelay(test?: Record<string, NodeTest>): { text: string; tone: string; title: string; kind: "delay" | "tcping" } | null {
  const d = test?.delay;
  if (d && !d.error && d.value > 0) {
    const ms = Math.round(d.value);
    return {
      text: `${ms} ms`,
      tone: latencyClass(d.error, d.value),
      title: `${t("延迟测试")} ${ms} ms${d.testedAt ? ` · ${formatTime(d.testedAt)}` : ""}`,
      kind: "delay",
    };
  }
  const tc = test?.tcping;
  if (tc && !tc.error && tc.value > 0) {
    const ms = Math.round(tc.value);
    return {
      text: `${ms} ms`,
      tone: latencyClass(tc.error, tc.value),
      title: `${t("TCP 测活")} ${ms} ms${tc.testedAt ? ` · ${formatTime(tc.testedAt)}` : ""}`,
      kind: "tcping",
    };
  }
  return null;
}

function RowStatus({ test }: { test?: Record<string, NodeTest> }) {
  const primary = primaryDelay(test);
  const speed = test?.speed;
  const failed = test?.delay?.error || test?.tcping?.error;
  if (primary) {
    return (
      <span
        className={cn(
          "inline-flex shrink-0 items-center justify-end gap-1.5 font-mono text-[12px] font-medium tabular-nums",
          primary.tone,
        )}
        title={primary.title}
      >
        {speed && !speed.error && speed.value > 0 && (
          <span className={cn("text-[10px]", speedClass(speed.error, speed.value))}>↓{formatMbps(speed.value)}</span>
        )}
        <span>{primary.text}</span>
      </span>
    );
  }
  if (failed) {
    const err = test?.delay?.error || test?.tcping?.error || "";
    const at = test?.delay?.testedAt || test?.tcping?.testedAt;
    return (
      <span
        className="inline-flex shrink-0 items-center gap-1 rounded-md border border-danger/25 bg-danger/8 px-1.5 py-0.5 text-[11px] font-medium text-danger"
        title={`${t("失败")}${err ? ` · ${err}` : ""}${at ? ` · ${formatTime(at)}` : ""}`}
      >
        <Icon name="alert" className="size-3" />
        {t("超时")}
      </span>
    );
  }
  return <span className="shrink-0 font-mono text-[12px] text-faint">—</span>;
}

function RowMenu({
  node,
  onTest,
  onToggleEnable,
  onDelete,
}: {
  node: { id: string; enabled: boolean };
  onTest: (id: string) => void;
  onToggleEnable: () => void;
  onDelete: () => void;
}) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent | TouchEvent) => {
      if (!ref.current?.contains(e.target as globalThis.Node)) setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setOpen(false);
    };
    document.addEventListener("mousedown", onDown);
    document.addEventListener("touchstart", onDown);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDown);
      document.removeEventListener("touchstart", onDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);

  const item =
    "flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-left text-[12px] text-fg transition-colors hover:bg-panel-2";

  return (
    <div ref={ref} className="relative shrink-0">
      <button
        type="button"
        aria-label={t("更多操作")}
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={() => setOpen((o) => !o)}
        className="grid size-7 place-items-center rounded-lg text-faint transition-colors hover:bg-panel-2 hover:text-fg"
      >
        <Icon name="more" className="size-4" />
      </button>
      {open && (
        <div
          role="menu"
          className="absolute right-0 z-40 mt-1 w-36 overflow-hidden rounded-xl border border-line-strong bg-panel p-1 shadow-pop"
        >
          <button
            type="button"
            role="menuitem"
            className={item}
            onClick={() => {
              setOpen(false);
              onTest(node.id);
            }}
          >
            <Icon name="zap" className="size-3.5 text-accent" />
            {t("测试此节点")}
          </button>
          <button
            type="button"
            role="menuitem"
            className={item}
            onClick={() => {
              setOpen(false);
              onToggleEnable();
            }}
          >
            <Icon name={node.enabled ? "x" : "check"} className="size-3.5 text-muted" />
            {node.enabled ? t("停用") : t("启用")}
          </button>
          <div className="my-1 h-px bg-line" />
          <button
            type="button"
            role="menuitem"
            className={cn(item, "text-danger hover:bg-danger/10")}
            onClick={() => {
              setOpen(false);
              onDelete();
            }}
          >
            <Icon name="trash" className="size-3.5" />
            {t("删除")}
          </button>
        </div>
      )}
    </div>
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

  const testActions: { kind: TestKind; label: string; icon: IconName; title: string }[] = [
    { kind: "tcping", label: "TCP 测活", icon: "activity", title: t("直接探测节点服务器的 TCP 端口是否可达") },
    { kind: "delay", label: "延迟测试", icon: "zap", title: t("通过内核向测试地址发起请求，测量真实代理延迟") },
    { kind: "speed", label: "测速", icon: "gauge", title: t("经探针节点下载测速文件，耗时较长，可随时取消") },
  ];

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
            <h2 className="flex items-center gap-1.5 text-[14px] font-semibold tracking-tight text-fg">
              <Icon name="wifi" className="size-4 text-accent" />
              {t("订阅")}
            </h2>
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
              {t("共 {n} 个节点", { n: nodes.length })}
              {selected.size > 0 && (
                <>
                  {" · "}
                  <span className="font-medium text-accent">{t("已选 {n} 个", { n: selected.size })}</span>
                </>
              )}
            </span>
            <div className="ml-auto flex flex-wrap items-center gap-1.5">
              {selected.size > 0 && (
                <button
                  type="button"
                  onClick={() => setSelected(new Set())}
                  className="rounded-lg px-2 py-1 text-[12px] text-muted transition-colors hover:bg-panel-2 hover:text-fg"
                >
                  {t("清除选择")}
                </button>
              )}
              {testActions.map((a) => (
                <button
                  key={a.kind}
                  type="button"
                  disabled={!!task}
                  onClick={() => startTest(a.kind)}
                  title={a.title}
                  className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-line bg-panel/70 px-2.5 text-[12px] font-medium text-fg transition-colors hover:border-line-strong hover:bg-panel-2 disabled:opacity-40"
                >
                  <Icon name={a.icon} className="size-3.5 text-accent" />
                  {t(a.label)}
                </button>
              ))}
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

          <div className="space-y-5">
            {grouped.map(([subId, list]) => (
              <section key={subId || "manual"}>
                <div className="mb-2 flex items-center gap-2 px-1">
                  <h3 className="text-[12px] font-semibold tracking-wide text-muted uppercase">
                    {subName(subId || undefined)}
                  </h3>
                  <span className="text-[11px] text-faint">{list.length}</span>
                </div>
                <ul className="divide-y divide-line overflow-hidden rounded-[var(--radius-card)] border border-line bg-panel/85 shadow-card backdrop-blur-sm">
                  {list.map((n) => {
                    const tr = tests[n.id] ?? {};
                    const checked = selected.has(n.id);
                    return (
                      <li
                        key={n.id}
                        className={cn(
                          "group flex items-center gap-3 px-3.5 py-2.5 transition-colors hover:bg-panel-2/40",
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
                        <div className="min-w-0 flex-1">
                          <div className="truncate text-[13px] font-medium text-fg">{n.name}</div>
                          <div className="mt-0.5 flex items-center gap-1.5 font-mono text-[11px] text-faint">
                            <span className="uppercase">{n.protocol}</span>
                            <span className="text-faint/60">·</span>
                            <span className="truncate">{n.server}:{n.port}</span>
                          </div>
                        </div>
                        <RowStatus test={tr} />
                        <RowMenu
                          node={{ id: n.id, enabled: n.enabled }}
                          onTest={(id) => void runTest("delay", [id])}
                          onToggleEnable={() => void toggleNode(n.id, !n.enabled)}
                          onDelete={() => void removeNode(n.id)}
                        />
                      </li>
                    );
                  })}
                </ul>
              </section>
            ))}
          </div>
          <p className="mt-3 px-1 text-[11px] leading-relaxed text-faint">
            {t("勾选要测试的节点，再选择测试方式（未勾选则测试全部启用节点）。行尾的数字为最近一次延迟测试结果，失败时显示红色提示。")}
          </p>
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
