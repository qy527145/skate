import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { NodesService, type Node as NodeModel, type NodePatch, type NodeTest, type Subscription } from "../mygo";
import { PageHeader } from "../components/Card";
import { EmptyState } from "../components/EmptyState";
import { ImportDialog } from "../components/ImportDialog";
import { ContextMenu, type MenuAction } from "../components/ContextMenu";
import { Modal } from "../components/Modal";
import { Toggle } from "../components/Toggle";
import { Icon, type IconName } from "../components/Icon";
import {
  Alert,
  Badge,
  Field,
  IconButton,
  Segmented,
  Spinner,
  cn,
  inputCls,
  primaryBtnCls,
  smallBtnCls,
} from "../components/ui";
import { t, useT } from "../lib/i18n";
import { useNodes, type TestKind } from "../stores/useNodes";
import { errorMessage, formatBytes, formatMbps, formatTime, latencyClass, speedClass } from "../lib/format";
import { protocolLabel } from "../lib/strategy";

const KIND_LABEL: Record<TestKind, string> = {
  tcping: "TCP 测活",
  delay: "延迟测试",
  speed: "测速",
};

type SortKey = "default" | "delay" | "speed";

/** The primary latency shown on a row: real delay test first, then TCP. */
function primaryDelay(test?: Record<string, NodeTest>): { ms: number; value: number; error: string; kind: "delay" | "tcping" } | null {
  const d = test?.delay;
  const tc = test?.tcping;
  if (d && !d.error && d.value > 0) return { ms: Math.round(d.value), value: d.value, error: "", kind: "delay" };
  if (tc && !tc.error && tc.value > 0) return { ms: Math.round(tc.value), value: tc.value, error: "", kind: "tcping" };
  const failed = d?.error || tc?.error;
  if (!failed) return null;
  return { ms: Infinity, value: Number.POSITIVE_INFINITY, error: failed, kind: d?.error ? "delay" : "tcping" };
}

/**
 * Sort rank for a node: smaller is better.
 * 0 = has a value, 1 = failed, 2 = never tested. Untested nodes always sort
 * after tested ones so a fresh result list reads top-down.
 */
function sortRank(key: SortKey, tr?: Record<string, NodeTest>): { group: number; value: number } {
  if (key === "speed") {
    const s = tr?.speed;
    if (!s) return { group: 2, value: 0 };
    if (s.error || !(s.value > 0)) return { group: 1, value: 0 };
    return { group: 0, value: -s.value };
  }
  const p = primaryDelay(tr);
  if (!p) return { group: 2, value: 0 };
  if (p.ms === Infinity) return { group: 1, value: 0 };
  return { group: 0, value: p.value };
}

function RowStatus({ test }: { test?: Record<string, NodeTest> }) {
  const primary = primaryDelay(test);
  const speed = test?.speed;
  const hasSpeed = speed && !speed.error && speed.value > 0;
  const speedText = hasSpeed ? `${formatMbps(speed.value)}` : "";
  if (!primary) {
    if (hasSpeed) {
      return (
        <span
          className={cn(
            "inline-flex shrink-0 items-center gap-1 rounded-md border px-1.5 py-0.5 font-mono text-[11px] font-medium tabular-nums",
            speedClass(speed.error, speed.value),
          )}
          title={`${t("测速")} ${speedText}`}
        >
          <Icon name="gauge" className="size-3" />
          {speedText}
        </span>
      );
    }
    return <span className="shrink-0 font-mono text-[12px] text-faint">—</span>;
  }
  if (primary.ms === Infinity) {
    return (
      <span
        className="inline-flex shrink-0 items-center gap-1 rounded-md border border-danger/25 bg-danger/8 px-1.5 py-0.5 text-[11px] font-medium text-danger"
        title={primary.error}
      >
        <Icon name="alert" className="size-3" />
        {t("超时")}
      </span>
    );
  }
  const at = (primary.kind === "delay" ? test?.delay?.testedAt : test?.tcping?.testedAt) || 0;
  const title = `${t(primary.kind === "delay" ? "延迟测试" : "TCP 测活")} ${primary.ms} ms${at ? ` · ${formatTime(at)}` : ""}`;
  return (
    <span className="inline-flex shrink-0 items-center justify-end gap-1.5">
      {hasSpeed && (
        <span
          className={cn(
            "rounded-md border px-1.5 py-0.5 font-mono text-[11px] font-medium tabular-nums",
            speedClass(speed.error, speed.value),
          )}
          title={`${t("测速")} ${speedText}`}
        >
          {speedText}
        </span>
      )}
      <span
        className={cn(
          "inline-flex h-6 min-w-[52px] items-center justify-center rounded-md border px-1.5 font-mono text-[12px] font-medium tabular-nums",
          latencyClass(undefined, primary.value),
        )}
        title={title}
      >
        {primary.ms} ms
      </span>
    </span>
  );
}

/** Detail table for the node parameter modal. */
function detailRows(n: NodeModel): { label: string; value: string; mask?: boolean }[] {
  const rows: { label: string; value: string; mask?: boolean }[] = [
    { label: t("地址"), value: `${n.server}:${n.port}` },
    { label: t("协议"), value: protocolLabel(n.protocol) },
  ];
  if (n.uuid) rows.push({ label: "UUID", value: n.uuid, mask: true });
  if (n.password) rows.push({ label: t("密码"), value: n.password, mask: true });
  if (n.method) rows.push({ label: t("加密方式"), value: n.method });
  if (n.flow) rows.push({ label: "Flow", value: n.flow });
  if (n.security) rows.push({ label: "VMess 加密", value: n.security });
  if (n.alterId) rows.push({ label: "AlterID", value: String(n.alterId) });
  if (n.plugin) rows.push({ label: t("插件"), value: n.pluginOpts ? `${n.plugin} (${n.pluginOpts})` : n.plugin });
  rows.push({ label: t("传输"), value: n.transport?.type || "tcp" });
  if (n.transport?.host) rows.push({ label: "Host", value: n.transport.host });
  if (n.transport?.path) rows.push({ label: "Path", value: n.transport.path });
  if (n.transport?.serviceName) rows.push({ label: "ServiceName", value: n.transport.serviceName });
  if (n.transport?.mode) rows.push({ label: "Mode", value: n.transport.mode });
  if (n.transport?.headerType) rows.push({ label: "HeaderType", value: n.transport.headerType });
  if (n.tls?.enabled) rows.push({ label: "TLS", value: "ON" });
  if (n.tls?.sni) rows.push({ label: "SNI", value: n.tls.sni });
  if (n.tls?.insecure) rows.push({ label: t("跳过证书验证"), value: t("开启") });
  if (n.tls?.fingerprint) rows.push({ label: "Fingerprint", value: n.tls.fingerprint });
  if (n.tls?.alpn?.length) rows.push({ label: "ALPN", value: n.tls.alpn.join(", ") });
  if (n.tls?.publicKey) rows.push({ label: "PublicKey", value: n.tls.publicKey, mask: true });
  if (n.tls?.shortId) rows.push({ label: "ShortID", value: n.tls.shortId });
  if (n.tls?.spiderX) rows.push({ label: "SpiderX", value: n.tls.spiderX });
  if (n.extra && Object.keys(n.extra).length > 0) {
    for (const [k, v] of Object.entries(n.extra)) {
      rows.push({ label: k, value: typeof v === "string" ? v : JSON.stringify(v) });
    }
  }
  return rows;
}

function maskText(s: string) {
  if (s.length <= 8) return "•".repeat(s.length);
  return `${s.slice(0, 4)}…${s.slice(-4)}`;
}

/** Read field helper for the edit form. */
function fieldValue(n: NodeModel) {
  return {
    name: n.name,
    server: n.server,
    port: String(n.port),
    transportType: n.transport?.type || "tcp",
    transportHost: n.transport?.host ?? "",
    transportPath: n.transport?.path ?? "",
    serviceName: n.transport?.serviceName ?? "",
    headerType: n.transport?.headerType ?? "",
    mode: n.transport?.mode ?? "",
    tlsEnabled: !!n.tls?.enabled,
    sni: n.tls?.sni ?? "",
    insecure: !!n.tls?.insecure,
    fingerprint: n.tls?.fingerprint ?? "",
    alpn: (n.tls?.alpn ?? []).join(", "),
  };
}

type EditForm = ReturnType<typeof fieldValue>;

export function Nodes() {
  const { t } = useT();
  const { loading, error, nodes, subscriptions, tests, task, reload, runTest, cancelTest, clearError } = useNodes();
  const [importTab, setImportTab] = useState<"subscription" | "links" | null>(null);
  const [query, setQuery] = useState("");
  const [sortKey, setSortKey] = useState<SortKey>("default");
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState<string | null>(null);
  const [menu, setMenu] = useState<{ x: number; y: number; node: NodeModel } | null>(null);
  const [detailNode, setDetailNode] = useState<NodeModel | null>(null);
  const [editNode, setEditNode] = useState<NodeModel | null>(null);
  const [editForm, setEditForm] = useState<EditForm | null>(null);
  const [editError, setEditError] = useState<string | null>(null);
  const [savingNode, setSavingNode] = useState(false);
  const [reveal, setReveal] = useState<Record<string, boolean>>({});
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

  // Group by subscription; inside each group apply the chosen sort.
  const grouped = useMemo(() => {
    const bySub = new Map<string, NodeModel[]>();
    for (const n of filtered) {
      const key = n.subscriptionId || "";
      const list = bySub.get(key) ?? [];
      list.push(n);
      bySub.set(key, list);
    }
    const entries = [...bySub.entries()].map(([key, list]) => {
      if (sortKey === "default") return [key, list] as const;
      const sorted = [...list].sort((a, b) => {
        const ra = sortRank(sortKey, tests[a.id]);
        const rb = sortRank(sortKey, tests[b.id]);
        if (ra.group !== rb.group) return ra.group - rb.group;
        if (ra.value !== rb.value) return ra.value - rb.value;
        return a.name.localeCompare(b.name);
      });
      return [key, sorted] as const;
    });
    return entries.sort((a, b) => subName(a[0] || undefined).localeCompare(subName(b[0] || undefined)));
  }, [filtered, sortKey, tests, subName]);

  const hasSortableResults = useMemo(
    () => nodes.some((n) => !!tests[n.id]?.delay || !!tests[n.id]?.tcping || !!tests[n.id]?.speed),
    [nodes, tests],
  );

  const startTest = (kind: TestKind) => {
    setNotice(null);
    void runTest(kind, []);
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

  const openDetail = (n: NodeModel) => {
    setDetailNode(n);
    setReveal({});
  };

  const openEdit = (n: NodeModel) => {
    setEditNode(n);
    setEditForm(fieldValue(n));
    setEditError(null);
  };

  const saveEditNode = async () => {
    if (!editNode || !editForm) return;
    setSavingNode(true);
    setEditError(null);
    try {
      const patch: NodePatch = {
        name: editForm.name,
        server: editForm.server,
        port: Number(editForm.port),
        transport: {
          type: editForm.transportType,
          host: editForm.transportHost,
          path: editForm.transportPath,
          serviceName: editForm.serviceName,
          headerType: editForm.headerType,
          mode: editForm.mode,
        },
        tls: {
          enabled: editForm.tlsEnabled,
          sni: editForm.sni,
          insecure: editForm.insecure,
          fingerprint: editForm.fingerprint,
          alpn: editForm.alpn,
        },
      };
      await NodesService.updateNode(editNode.id, patch);
      await reload();
      setEditNode(null);
      setNotice(t("节点已更新"));
    } catch (e) {
      setEditError(errorMessage(e));
    } finally {
      setSavingNode(false);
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

  const pct = task && task.total > 0 ? Math.min(100, (task.done / task.total) * 100) : 0;

  const testActions: { kind: TestKind; label: string; icon: IconName; title: string }[] = [
    { kind: "tcping", label: "TCP 测活", icon: "activity", title: t("直接探测节点服务器的 TCP 端口是否可达") },
    { kind: "delay", label: "延迟测试", icon: "zap", title: t("通过内核向测试地址发起请求，测量真实代理延迟") },
    { kind: "speed", label: "测速", icon: "gauge", title: t("经探针节点下载测速文件，耗时较长，可随时取消") },
  ];

  const menuActions = useCallback(
    (n: NodeModel): MenuAction[] => [
      { id: "detail", label: t("节点详情"), icon: <Icon name="info" className="size-3.5 text-muted" />, onSelect: () => openDetail(n) },
      { id: "edit", label: t("编辑节点"), icon: <Icon name="edit" className="size-3.5 text-muted" />, onSelect: () => openEdit(n) },
      { id: "test", label: t("延迟测试此节点"), icon: <Icon name="zap" className="size-3.5 text-accent" />, dividerBefore: true, onSelect: () => void runTest("delay", [n.id]) },
      { id: "speed", label: t("测速此节点"), icon: <Icon name="gauge" className="size-3.5 text-accent" />, onSelect: () => void runTest("speed", [n.id]) },
      {
        id: "toggle",
        label: n.enabled ? t("停用") : t("启用"),
        icon: <Icon name={n.enabled ? "x" : "check"} className="size-3.5 text-muted" />,
        dividerBefore: true,
        onSelect: () => void toggleNode(n.id, !n.enabled),
      },
      { id: "delete", label: t("删除"), icon: <Icon name="trash" className="size-3.5" />, danger: true, dividerBefore: true, onSelect: () => void removeNode(n.id) },
    ],
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [],
  );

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
            <span className="text-[12px] text-muted">{t("共 {n} 个节点", { n: nodes.length })}</span>
            <SegmentSort value={sortKey} onChange={setSortKey} disabled={!hasSortableResults} />
            <div className="ml-auto flex flex-wrap items-center gap-1.5">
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
                    return (
                      <li
                        key={n.id}
                        onContextMenu={(e) => {
                          e.preventDefault();
                          const rect = (e.currentTarget as HTMLElement).getBoundingClientRect();
                          const x = e.clientX || rect.left + 24;
                          const y = e.clientY || rect.top + 12;
                          setMenu({ x, y, node: n });
                        }}
                        className={cn(
                          "group flex cursor-default items-center gap-3 px-3.5 py-2.5 transition-colors hover:bg-panel-2/40",
                          !n.enabled && "opacity-55",
                        )}
                      >
                        <div className="min-w-0 flex-1">
                          <div className="truncate text-[13px] font-medium text-fg">{n.name}</div>
                          <div className="mt-0.5 flex items-center gap-1.5 font-mono text-[11px] text-faint">
                            <span className="uppercase">{n.protocol}</span>
                            <span className="text-faint/60">·</span>
                            <span className="truncate">{n.server}:{n.port}</span>
                          </div>
                        </div>
                        <RowStatus test={tr} />
                      </li>
                    );
                  })}
                </ul>
              </section>
            ))}
          </div>
          <p className="mt-3 px-1 text-[11px] leading-relaxed text-faint">
            {t("右键节点可查看参数、编辑、单测、启停或删除。未选中节点时测试会作用于全部启用节点。")}
          </p>
        </>
      )}

      {menu && (
        <ContextMenu
          x={menu.x}
          y={menu.y}
          actions={menuActions(menu.node)}
          onClose={() => setMenu(null)}
          ariaLabel={t("节点操作")}
        />
      )}

      {detailNode && (
        <Modal
          title={t("节点详情")}
          onClose={() => setDetailNode(null)}
          footer={
            <>
              <button type="button" onClick={() => setDetailNode(null)} className={smallBtnCls}>
                {t("关闭")}
              </button>
              <button
                type="button"
                onClick={() => {
                  const n = detailNode;
                  setDetailNode(null);
                  openEdit(n);
                }}
                className={primaryBtnCls}
              >
                <Icon name="edit" className="size-3.5" />
                {t("编辑节点")}
              </button>
            </>
          }
        >
          <div className="space-y-3">
            <div>
              <div className="text-[14px] font-semibold text-fg">{detailNode.name}</div>
              <div className="mt-0.5 font-mono text-[11px] text-faint">{detailNode.id}</div>
            </div>
            <div className="overflow-hidden rounded-xl border border-line">
              <dl className="divide-y divide-line">
                {detailRows(detailNode).map((row) => (
                  <div key={row.label} className="flex items-start justify-between gap-3 px-3.5 py-2 text-[12px]">
                    <dt className="shrink-0 text-muted">{row.label}</dt>
                    <dd className="flex min-w-0 items-center gap-1.5 text-right font-mono text-fg">
                      {row.mask && !reveal[row.label] ? (
                        <>
                          <span className="truncate">{maskText(row.value)}</span>
                          <button
                            type="button"
                            onClick={() => setReveal((r) => ({ ...r, [row.label]: !r[row.label] }))}
                            className="shrink-0 text-[11px] text-accent hover:underline"
                          >
                            {t("显示")}
                          </button>
                        </>
                      ) : (
                        <span className="break-all">{row.value}</span>
                      )}
                    </dd>
                  </div>
                ))}
              </dl>
            </div>
            <p className="text-[11px] leading-relaxed text-faint">
              {t("上述参数来自节点当前配置；需要调整地址、端口、传输或 TLS 时请使用「编辑节点」。")}
            </p>
          </div>
        </Modal>
      )}

      {editNode && editForm && (
        <Modal
          title={t("编辑节点")}
          onClose={() => {
            if (!savingNode) setEditNode(null);
          }}
          footer={
            <>
              <button
                type="button"
                disabled={savingNode}
                onClick={() => setEditNode(null)}
                className={smallBtnCls}
              >
                {t("取消")}
              </button>
              <button type="button" disabled={savingNode} onClick={() => void saveEditNode()} className={primaryBtnCls}>
                {savingNode ? <Spinner className="border-white/40 border-t-white" /> : <Icon name="check" className="size-3.5" />}
                {savingNode ? t("保存中…") : t("保存")}
              </button>
            </>
          }
        >
          <form
            className="space-y-3.5"
            onSubmit={(e) => {
              e.preventDefault();
              if (!savingNode) void saveEditNode();
            }}
          >
            {editError && <Alert tone="danger">{editError}</Alert>}
            <div className="grid gap-3 sm:grid-cols-2">
              <Field label={t("节点名称")} className="sm:col-span-2">
                <input
                  value={editForm.name}
                  onChange={(e) => setEditForm({ ...editForm, name: e.target.value })}
                  className={inputCls}
                />
              </Field>
              <Field label={t("服务器地址")}>
                <input
                  value={editForm.server}
                  onChange={(e) => setEditForm({ ...editForm, server: e.target.value })}
                  className={cn(inputCls, "font-mono text-[12px]")}
                />
              </Field>
              <Field label={t("端口")}>
                <input
                  value={editForm.port}
                  inputMode="numeric"
                  onChange={(e) => setEditForm({ ...editForm, port: e.target.value.replace(/[^0-9]/g, "").slice(0, 5) })}
                  className={cn(inputCls, "font-mono text-[12px]")}
                />
              </Field>
            </div>

            <div className="rounded-xl border border-line bg-panel-2/30 p-3.5">
              <div className="mb-2.5 text-[12px] font-medium text-muted">{t("传输方式")}</div>
              <div className="grid gap-3 sm:grid-cols-2">
                <Field label={t("传输类型")}>
                  <select
                    value={editForm.transportType}
                    onChange={(e) => setEditForm({ ...editForm, transportType: e.target.value })}
                    className={cn(inputCls, "font-mono text-[12px]")}
                  >
                    {["tcp", "ws", "grpc", "http", "h2", "quic", "httpupgrade", "xhttp"].map((x) => (
                      <option key={x} value={x}>
                        {x}
                      </option>
                    ))}
                  </select>
                </Field>
                {(editForm.transportType === "ws" ||
                  editForm.transportType === "http" ||
                  editForm.transportType === "h2" ||
                  editForm.transportType === "httpupgrade" ||
                  editForm.transportType === "xhttp") && (
                  <>
                    <Field label="Host">
                      <input
                        value={editForm.transportHost}
                        onChange={(e) => setEditForm({ ...editForm, transportHost: e.target.value })}
                        className={cn(inputCls, "font-mono text-[12px]")}
                      />
                    </Field>
                    <Field label="Path">
                      <input
                        value={editForm.transportPath}
                        onChange={(e) => setEditForm({ ...editForm, transportPath: e.target.value })}
                        className={cn(inputCls, "font-mono text-[12px]")}
                      />
                    </Field>
                  </>
                )}
                {editForm.transportType === "grpc" && (
                  <Field label="ServiceName">
                    <input
                      value={editForm.serviceName}
                      onChange={(e) => setEditForm({ ...editForm, serviceName: e.target.value })}
                      className={cn(inputCls, "font-mono text-[12px]")}
                    />
                  </Field>
                )}
                {editForm.transportType === "xhttp" && (
                  <Field label="Mode">
                    <input
                      value={editForm.mode}
                      onChange={(e) => setEditForm({ ...editForm, mode: e.target.value })}
                      className={cn(inputCls, "font-mono text-[12px]")}
                    />
                  </Field>
                )}
              </div>
            </div>

            <div className="rounded-xl border border-line bg-panel-2/30 p-3.5">
              <div className="mb-2.5 flex items-center justify-between gap-3">
                <span className="text-[12px] font-medium text-muted">{t("TLS")}</span>
                <Toggle
                  checked={editForm.tlsEnabled}
                  onChange={() => setEditForm({ ...editForm, tlsEnabled: !editForm.tlsEnabled })}
                  label={t("启用 TLS")}
                />
              </div>
              {editForm.tlsEnabled && (
                <div className="grid gap-3 sm:grid-cols-2">
                  <Field label="SNI">
                    <input
                      value={editForm.sni}
                      onChange={(e) => setEditForm({ ...editForm, sni: e.target.value })}
                      className={cn(inputCls, "font-mono text-[12px]")}
                    />
                  </Field>
                  <Field label="Fingerprint">
                    <input
                      value={editForm.fingerprint}
                      onChange={(e) => setEditForm({ ...editForm, fingerprint: e.target.value })}
                      placeholder="chrome"
                      className={cn(inputCls, "font-mono text-[12px]")}
                    />
                  </Field>
                  <Field label="ALPN">
                    <input
                      value={editForm.alpn}
                      onChange={(e) => setEditForm({ ...editForm, alpn: e.target.value })}
                      placeholder="h2, http/1.1"
                      className={cn(inputCls, "font-mono text-[12px]")}
                    />
                  </Field>
                  <div className="flex items-center justify-between gap-3 sm:col-span-2">
                    <div>
                      <div className="text-[12px] font-medium text-fg">{t("跳过证书验证")}</div>
                      <p className="mt-0.5 text-[11px] text-muted">{t("仅在自签名或测试节点上使用，会降低安全性。")}</p>
                    </div>
                    <Toggle
                      checked={editForm.insecure}
                      onChange={() => setEditForm({ ...editForm, insecure: !editForm.insecure })}
                      label={t("跳过证书验证")}
                    />
                  </div>
                </div>
              )}
            </div>
          </form>
        </Modal>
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

function SegmentSort({
  value,
  onChange,
  disabled,
}: {
  value: SortKey;
  onChange: (v: SortKey) => void;
  disabled?: boolean;
}) {
  const { t } = useT();
  const opts: { id: SortKey; label: string }[] = [
    { id: "default", label: t("默认") },
    { id: "delay", label: t("按延迟") },
    { id: "speed", label: t("按测速") },
  ];
  return (
    <Segmented
      value={value}
      options={opts.map((o) => ({ ...o, disabled }))}
      onChange={onChange}
      ariaLabel={t("排序方式")}
    />
  );
}
