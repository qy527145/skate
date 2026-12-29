import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { NodesService, type Node as NodeModel, type NodePatch, type NodeTest, type Subscription } from "../mygo";
import { PageHeader } from "../components/Card";
import { EmptyState } from "../components/EmptyState";
import { ImportDialog } from "../components/ImportDialog";
import { UserAgentField } from "../components/UserAgentField";
import { ContextMenu, type MenuAction } from "../components/ContextMenu";
import { Modal } from "../components/Modal";
import { Toggle } from "../components/Toggle";
import { QrCodeModal } from "../components/QrCode";
import { Icon, type IconName } from "../components/Icon";
import { useConfirm } from "../components/Confirm";
import {
  Alert,
  Badge,
  Field,
  IconButton,
  Segmented,
  Select,
  Spinner,
  cn,
  dangerBtnCls,
  inputCls,
  primaryBtnCls,
  smBtn,
  smallBtnCls,
} from "../components/ui";
import { t, useT } from "../lib/i18n";
import { useNodes, type TestKind } from "../stores/useNodes";
import { errorMessage, formatBytes, formatMbps, formatTime, latencyClass, speedClass } from "../lib/format";
import { primaryDelay } from "../lib/latency";
import { protocolLabel } from "../lib/strategy";

const KIND_LABEL: Record<TestKind, string> = {
  tcping: "TCP 测活",
  delay: "延迟测试",
  speed: "测速",
};

/** Sentinel tab key for the combined "all nodes" view. */
const ALL_TAB = "\u0000all";

type SortKey = "default" | "delay" | "speed";
type StatusFilter = "all" | "enabled" | "disabled";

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
        {primary.error === "超时" ? t("超时") : t("失败")}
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

const TRANSPORT_TYPES = ["tcp", "ws", "grpc", "http", "h2", "quic", "httpupgrade", "xhttp"];

export function Nodes() {
  const { t } = useT();
  const confirm = useConfirm();
  const { loading, error, nodes, subscriptions, tests, task, reload, runTest, cancelTest, clearError } = useNodes();
  const [importTab, setImportTab] = useState<"subscription" | "links" | null>(null);
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<StatusFilter>("all");
  const [activeTab, setActiveTab] = useState<string | null>(null);
  const [sortKey, setSortKey] = useState<SortKey>("default");
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState<string | null>(null);
  const [menu, setMenu] = useState<{ x: number; y: number; node: NodeModel } | null>(null);
  const [subMenu, setSubMenu] = useState<{ x: number; y: number; sub: Subscription } | null>(null);
  const [detailNode, setDetailNode] = useState<NodeModel | null>(null);
  const [copiedLink, setCopiedLink] = useState<string | null>(null);
  const [qrCode, setQrCode] = useState<{ title: string; subtitle?: string; value: string } | null>(null);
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
  const [selecting, setSelecting] = useState(false);
  const [selected, setSelected] = useState<Set<string>>(() => new Set());
  const [deletingSelected, setDeletingSelected] = useState(false);

  const subName = useMemo(() => {
    const m = new Map(subscriptions.map((s) => [s.id, s.name]));
    return (id?: string) => (id ? m.get(id) ?? t("未知订阅") : t("手动导入"));
  }, [subscriptions, t]);

  const nodeName = useMemo(() => {
    const m = new Map(nodes.map((n) => [n.id, n.name]));
    return (id?: string) => (id ? m.get(id) ?? id : "");
  }, [nodes]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    return nodes.filter((n) => {
      if (filter === "enabled" && !n.enabled) return false;
      if (filter === "disabled" && n.enabled) return false;
      if (!q) return true;
      return (
        n.name.toLowerCase().includes(q) ||
        n.server.toLowerCase().includes(q) ||
        n.protocol.toLowerCase().includes(q)
      );
    });
  }, [nodes, query, filter]);

  // Tabs: "all" first, then one per subscription (in subscription order),
  // manual nodes last as their own group. Built from the full pool so tabs
  // stay stable while filtering; counts reflect the current filter.
  const tabs = useMemo(() => {
    const pool = new Map<string, number>();
    for (const n of nodes) {
      const key = n.subscriptionId || "";
      pool.set(key, (pool.get(key) ?? 0) + 1);
    }
    const keys: string[] = [ALL_TAB];
    for (const s of subscriptions) {
      if (pool.has(s.id) && !keys.includes(s.id)) keys.push(s.id);
    }
    for (const key of pool.keys()) {
      if (key !== "" && !keys.includes(key)) keys.push(key);
    }
    if (pool.has("")) keys.push("");
    const counts = new Map<string, number>([[ALL_TAB, filtered.length]]);
    for (const n of filtered) {
      const key = n.subscriptionId || "";
      counts.set(key, (counts.get(key) ?? 0) + 1);
    }
    return { keys, counts };
  }, [nodes, filtered, subscriptions]);

  const activeKey = activeTab !== null && tabs.keys.includes(activeTab) ? activeTab : ALL_TAB;

  // Nodes of the active tab, then apply the chosen sort.
  const activeNodes = useMemo(() => {
    const list = activeKey === ALL_TAB ? filtered : filtered.filter((n) => (n.subscriptionId || "") === activeKey);
    if (sortKey === "default") return list;
    return [...list].sort((a, b) => {
      const ra = sortRank(sortKey, tests[a.id]);
      const rb = sortRank(sortKey, tests[b.id]);
      if (ra.group !== rb.group) return ra.group - rb.group;
      if (ra.value !== rb.value) return ra.value - rb.value;
      return a.name.localeCompare(b.name);
    });
  }, [filtered, activeKey, sortKey, tests]);

  const hasSortableResults = useMemo(
    () => nodes.some((n) => !!tests[n.id]?.delay || !!tests[n.id]?.tcping || !!tests[n.id]?.speed),
    [nodes, tests],
  );

  const enabledCount = useMemo(() => nodes.filter((n) => n.enabled).length, [nodes]);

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

  const removeNode = async (n: NodeModel) => {
    const ok = await confirm({
      title: t("删除节点"),
      message: t("确定从节点池删除「{name}」吗？依赖它的代理组将不再包含该节点。", { name: n.name }),
      confirmLabel: t("删除"),
      danger: true,
    });
    if (!ok) return;
    try {
      await NodesService.deleteNode(n.id);
      await reload();
    } catch (e) {
      setNotice(errorMessage(e));
    }
  };

  const openDetail = (n: NodeModel) => {
    setDetailNode(n);
    setCopiedLink(null);
    setReveal({});
  };

  // Batch selection: the selection is keyed by node ID and pruned whenever the
  // node pool changes, so a refresh or delete never leaves stale IDs behind.
  useEffect(() => {
    setSelected((prev) => {
      if (prev.size === 0) return prev;
      const alive = new Set(nodes.map((n) => n.id));
      let changed = false;
      const next = new Set<string>();
      for (const id of prev) {
        if (alive.has(id)) next.add(id);
        else changed = true;
      }
      return changed ? next : prev;
    });
  }, [nodes]);

  const exitSelecting = () => {
    setSelecting(false);
    setSelected(new Set());
  };

  const toggleSelected = (id: string) => {
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };

  const activeNodeIds = useMemo(() => activeNodes.map((n) => n.id), [activeNodes]);
  const allActiveSelected = activeNodeIds.length > 0 && activeNodeIds.every((id) => selected.has(id));
  const toggleSelectAllVisible = () => {
    setSelected((prev) => {
      const next = new Set(prev);
      if (allActiveSelected) {
        for (const id of activeNodeIds) next.delete(id);
      } else {
        for (const id of activeNodeIds) next.add(id);
      }
      return next;
    });
  };

  const removeSelected = async () => {
    const ids = [...selected];
    if (ids.length === 0) return;
    const ok = await confirm({
      title: t("批量删除节点"),
      message: t("确定从节点池删除选中的 {n} 个节点吗？依赖它们的代理组将不再包含这些节点。", { n: ids.length }),
      confirmLabel: t("删除"),
      danger: true,
    });
    if (!ok) return;
    setDeletingSelected(true);
    setNotice(null);
    try {
      const n = await NodesService.deleteNodes(ids);
      setSelected(new Set());
      await reload();
      setNotice(t("已删除 {n} 个节点", { n }));
    } catch (e) {
      setNotice(errorMessage(e));
    } finally {
      setDeletingSelected(false);
    }
  };

  const copyShareLink = async (n: NodeModel) => {
    try {
      const link = await NodesService.shareLink(n.id);
      await navigator.clipboard.writeText(link);
      setNotice(t("已复制节点链接"));
      setCopiedLink(n.id);
      window.setTimeout(() => setCopiedLink((cur) => (cur === n.id ? null : cur)), 1500);
    } catch (e) {
      setNotice(errorMessage(e));
    }
  };

  const copyText = async (text: string, okMessage: string) => {
    try {
      await navigator.clipboard.writeText(text);
      setNotice(okMessage);
    } catch (e) {
      setNotice(errorMessage(e));
    }
  };

  const cloneNode = async (n: NodeModel) => {
    try {
      const clone = await NodesService.cloneNode(n.id);
      await reload();
      setNotice(t("已克隆节点「{name}」", { name: clone.name }));
    } catch (e) {
      setNotice(errorMessage(e));
    }
  };

  const showNodeQr = async (n: NodeModel) => {
    try {
      const link = await NodesService.shareLink(n.id);
      setQrCode({ title: n.name, subtitle: `${n.server}:${n.port}`, value: link });
    } catch (e) {
      setNotice(errorMessage(e));
    }
  };

  const showSubQr = (sub: Subscription) => {
    setQrCode({ title: sub.name, subtitle: t("订阅链接"), value: sub.url });
  };

  // Ctrl+V / Cmd+V anywhere on the node page (outside inputs and modals)
  // imports share links from the OS clipboard straight into the node pool,
  // matching V2RayN's paste-to-add workflow.
  const nodesRef = useRef(nodes);
  nodesRef.current = nodes;
  const tRef = useRef(t);
  tRef.current = t;
  const pasteBusyRef = useRef(false);

  useEffect(() => {
    const onPaste = (e: ClipboardEvent) => {
      const target = e.target as HTMLElement | null;
      if (target) {
        if (target.isContentEditable) return;
        const tag = target.tagName;
        if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT") return;
      }
      if (document.querySelector('[role="dialog"]')) return;
      const text = e.clipboardData?.getData("text/plain") ?? "";
      if (!text || !text.includes("://")) return;
      e.preventDefault();
      if (pasteBusyRef.current) return;
      pasteBusyRef.current = true;
      void (async () => {
        try {
          const existing = new Set(
            nodesRef.current.filter((n) => !n.subscriptionId).map((n) => n.fingerprint ?? ""),
          );
          const res = await NodesService.importLinks(text);
          const fresh = new Set(
            (res.nodes ?? [])
              .map((n) => n.fingerprint ?? "")
              .filter((fp) => fp !== "" && !existing.has(fp)),
          );
          const failed = (res.errors ?? []).length;
          if (fresh.size > 0) await reload();
          if (fresh.size === 0) {
            setNotice(tRef.current("剪贴板中的节点已存在，未新增"));
          } else if (failed > 0) {
            setNotice(
              tRef.current("已粘贴导入 {n} 个节点，{failed} 条无效", { n: fresh.size, failed }),
            );
          } else {
            setNotice(tRef.current("已粘贴导入 {n} 个节点", { n: fresh.size }));
          }
        } catch (err) {
          setNotice(errorMessage(err));
        } finally {
          pasteBusyRef.current = false;
        }
      })();
    };
    window.addEventListener("paste", onPaste);
    return () => window.removeEventListener("paste", onPaste);
  }, [reload]);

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
    const ok = await confirm({
      title: t("删除订阅"),
      message: t("删除订阅「{name}」及其所有节点？", { name }),
      confirmLabel: t("删除"),
      danger: true,
    });
    if (!ok) return;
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

  const openNodeMenu = (n: NodeModel, x: number, y: number) => {
    setSubMenu(null);
    setMenu({ x, y, node: n });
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
      {
        id: "copyLink",
        label: t("复制分享链接"),
        icon: <Icon name="copy" className="size-3.5 text-muted" />,
        onSelect: () => void copyShareLink(n),
      },
      {
        id: "copyAddr",
        label: t("复制地址"),
        icon: <Icon name="copy" className="size-3.5 text-muted" />,
        onSelect: () => void copyText(`${n.server}:${n.port}`, t("已复制节点地址")),
      },
      {
        id: "qrcode",
        label: t("二维码"),
        icon: <Icon name="qr" className="size-3.5 text-muted" />,
        onSelect: () => void showNodeQr(n),
      },
      {
        id: "clone",
        label: t("克隆节点"),
        icon: <Icon name="layers" className="size-3.5 text-muted" />,
        onSelect: () => void cloneNode(n),
      },
      { id: "edit", label: t("编辑节点"), icon: <Icon name="edit" className="size-3.5 text-muted" />, onSelect: () => openEdit(n) },
      { id: "tcping", label: t("TCP 测活此节点"), icon: <Icon name="activity" className="size-3.5 text-accent" />, dividerBefore: true, onSelect: () => void runTest("tcping", [n.id]) },
      { id: "test", label: t("延迟测试此节点"), icon: <Icon name="zap" className="size-3.5 text-accent" />, onSelect: () => void runTest("delay", [n.id]) },
      { id: "speed", label: t("测速此节点"), icon: <Icon name="gauge" className="size-3.5 text-accent" />, onSelect: () => void runTest("speed", [n.id]) },
      {
        id: "toggle",
        label: n.enabled ? t("停用") : t("启用"),
        icon: <Icon name={n.enabled ? "x" : "check"} className="size-3.5 text-muted" />,
        dividerBefore: true,
        onSelect: () => void toggleNode(n.id, !n.enabled),
      },
      { id: "delete", label: t("删除"), icon: <Icon name="trash" className="size-3.5" />, danger: true, dividerBefore: true, onSelect: () => void removeNode(n) },
    ],
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [],
  );

  const subMenuActions = useCallback(
    (sub: Subscription): MenuAction[] => [
      {
        id: "refresh",
        label: t("刷新订阅"),
        icon: <Icon name="refresh" className="size-3.5 text-muted" />,
        disabled: busy,
        onSelect: () => void refreshOne(sub.id),
      },
      {
        id: "copyUrl",
        label: t("复制订阅链接"),
        icon: <Icon name="copy" className="size-3.5 text-muted" />,
        onSelect: () => void copyText(sub.url, t("已复制订阅链接")),
      },
      {
        id: "qrcode",
        label: t("二维码"),
        icon: <Icon name="qr" className="size-3.5 text-muted" />,
        onSelect: () => showSubQr(sub),
      },
      {
        id: "edit",
        label: t("编辑订阅"),
        icon: <Icon name="edit" className="size-3.5 text-muted" />,
        onSelect: () => openEditSub(sub),
      },
      {
        id: "delete",
        label: t("删除订阅"),
        icon: <Icon name="trash" className="size-3.5" />,
        danger: true,
        dividerBefore: true,
        onSelect: () => void removeSub(sub.id, sub.name),
      },
    ],
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [busy],
  );

  const openSubMenu = (sub: Subscription, x: number, y: number) => {
    setMenu(null);
    setSubMenu({ x, y, sub });
  };

  return (
    <div className="mx-auto w-full max-w-6xl min-w-0 px-4 py-6 sm:px-8 sm:py-8">
      <PageHeader
        icon={<Icon name="globe" className="size-4" />}
        title={t("节点")}
        subtitle={t("订阅和自定义链接导入的节点都在同一个节点池里；代理组按正则从这里挑选成员。")}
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
          <div className="mb-2.5 flex flex-wrap items-center justify-between gap-2">
            <h2 className="flex items-center gap-1.5 text-[13px] font-semibold text-fg">
              <Icon name="wifi" className="size-4 text-accent" />
              {t("订阅")}
              <span className="font-normal text-faint">{subscriptions.length}</span>
            </h2>
            <button type="button" disabled={busy} onClick={() => void refreshAll()} className={cn(smallBtnCls, smBtn)}>
              {busy ? <Spinner className="size-3" /> : <Icon name="refresh" className="size-3" />}
              {t("刷新全部")}
            </button>
          </div>
          <div className="grid gap-3 lg:grid-cols-2">
            {subscriptions.map((sub) => {
              const used = sub.info.upload + sub.info.download;
              const pctUsed = sub.info.total > 0 ? Math.min(100, (used / sub.info.total) * 100) : 0;
              return (
                <div
                  key={sub.id}
                  onContextMenu={(e) => {
                    e.preventDefault();
                    e.stopPropagation();
                    openSubMenu(sub, e.clientX, e.clientY);
                  }}
                  className={cn(
                    "rounded-[var(--radius-card)] border border-line bg-panel p-4 shadow-card transition-colors",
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
                        <Badge tone="neutral">
                          {sub.nodeCount} {t("个节点")}
                        </Badge>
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
                            {t("到期")}{" "}
                            <span className="font-mono text-fg tabular-nums">
                              {new Date(sub.info.expire * 1000).toLocaleDateString()}
                            </span>
                          </span>
                        ) : null}
                      </div>
                      <div className="mt-1.5 h-1.5 overflow-hidden rounded-full bg-panel-2">
                        <div
                          className="h-full rounded-full bg-accent transition-[width] duration-500 ease-out"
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
          title={t("节点池还是空的")}
          description={t("导入订阅链接或粘贴节点分享链接；在页面按 Ctrl+V 可直接把剪贴板中的节点加入节点池。")}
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
      ) : (
        <>
          <div className="sticky top-0 z-20 -mx-4 mb-4 space-y-2.5 border-b border-line bg-bg px-4 py-3 sm:-mx-8 sm:px-8">
            {/* Row 1: filter and sort */}
            <div className="flex flex-wrap items-center gap-2">
              <div className="relative min-w-44 flex-1 sm:max-w-xs">
                <Icon name="search" className="pointer-events-none absolute top-1/2 left-3 size-3.5 -translate-y-1/2 text-faint" />
                <input
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                  placeholder={t("搜索名称、地址或协议")}
                  aria-label={t("搜索名称、地址或协议")}
                  className={cn(inputCls, "h-8 py-0 pl-8 text-[12px]")}
                />
              </div>
              <Segmented
                size="sm"
                value={filter}
                onChange={setFilter}
                ariaLabel={t("状态筛选")}
                options={[
                  { id: "all", label: t("全部") },
                  { id: "enabled", label: t("已启用") },
                  { id: "disabled", label: t("已停用") },
                ]}
              />
              <span className="text-[12px] text-muted tabular-nums">
                {t("共 {n} 个节点", { n: nodes.length })}
                {enabledCount !== nodes.length ? ` · ${t("已启用 {n}", { n: enabledCount })}` : ""}
              </span>
              <div className="ml-auto flex items-center gap-1.5">
                <SegmentSort value={sortKey} onChange={setSortKey} disabled={!hasSortableResults} />
              </div>
            </div>

            {/* Row 2: subscription tabs and batch test actions */}
            <div className="flex flex-wrap items-center gap-x-2 gap-y-1.5">
              {tabs.keys.length > 0 && (
                <div
                  role="tablist"
                  aria-label={t("按订阅分组")}
                  className="flex min-w-[180px] flex-1 items-center gap-1.5 overflow-x-auto py-0.5 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
                >
                  {tabs.keys.map((key) => {
                    const active = key === activeKey;
                    const count = tabs.counts.get(key) ?? 0;
                    const isAll = key === ALL_TAB;
                    const isManual = key === "";
                    return (
                      <button
                        key={key || "__manual"}
                        type="button"
                        role="tab"
                        aria-selected={active}
                        onClick={() => setActiveTab(key)}
                        onContextMenu={(e) => {
                          if (isAll || isManual) return;
                          const sub = subscriptions.find((s) => s.id === key);
                          if (!sub) return;
                          e.preventDefault();
                          e.stopPropagation();
                          openSubMenu(sub, e.clientX, e.clientY);
                        }}
                        className={cn(
                          "inline-flex h-8 max-w-60 shrink-0 items-center gap-1.5 rounded-lg border px-3 text-[12px] font-medium transition-colors",
                          active
                            ? "border-accent/45 bg-accent/10 text-accent"
                            : "border-line bg-panel text-muted hover:border-accent/30 hover:text-fg",
                        )}
                      >
                        <Icon name={isAll ? "globe" : isManual ? "link" : "wifi"} className="size-3.5 shrink-0" />
                        <span className="truncate">{isAll ? t("全部节点") : subName(key || undefined)}</span>
                        <span className="shrink-0 font-mono text-[11px] tabular-nums opacity-70">{count}</span>
                      </button>
                    );
                  })}
                </div>
              )}
              <div
                role="group"
                aria-label={t("批量测试")}
                className="ml-auto flex shrink-0 items-center gap-0.5 rounded-xl border border-line bg-panel p-0.5"
              >
                {testActions.map((a) => (
                  <button
                    key={a.kind}
                    type="button"
                    disabled={!!task}
                    onClick={() => startTest(a.kind)}
                    title={a.title}
                    className="inline-flex h-7 items-center gap-1.5 rounded-lg px-2.5 text-[12px] font-medium text-muted transition-colors hover:bg-panel-2 hover:text-fg disabled:pointer-events-none disabled:opacity-45"
                  >
                    <Icon name={a.icon} className="size-3.5 text-accent" />
                    {t(a.label)}
                  </button>
                ))}
                <span className="mx-0.5 h-4 w-px bg-line" aria-hidden="true" />
                <button
                  type="button"
                  onClick={() => (selecting ? exitSelecting() : setSelecting(true))}
                  aria-pressed={selecting}
                  className={cn(
                    "inline-flex h-7 items-center gap-1.5 rounded-lg px-2.5 text-[12px] font-medium transition-colors",
                    selecting
                      ? "bg-accent/12 text-accent"
                      : "text-muted hover:bg-panel-2 hover:text-fg",
                  )}
                >
                  <Icon name={selecting ? "x" : "check"} className="size-3.5" />
                  {selecting ? t("完成选择") : t("批量选择")}
                </button>
              </div>
            </div>
            {selecting && (
              <div
                role="region"
                aria-label={t("批量操作")}
                className="flex flex-wrap items-center gap-2 rounded-xl border border-accent/25 bg-accent/[0.06] px-2.5 py-1.5"
              >
                <label className="inline-flex cursor-pointer items-center gap-2 text-[12px] font-medium text-fg">
                  <input
                    type="checkbox"
                    checked={allActiveSelected}
                    onChange={toggleSelectAllVisible}
                    aria-label={allActiveSelected ? t("取消全选") : t("全选")}
                    className="size-3.5 accent-[var(--color-accent)]"
                  />
                  {allActiveSelected ? t("取消全选") : t("全选")}
                </label>
                <span className="text-[12px] text-muted tabular-nums">
                  {t("已选 {n} 个", { n: selected.size })}
                </span>
                <button
                  type="button"
                  disabled={selected.size === 0 || deletingSelected}
                  onClick={() => void removeSelected()}
                  className={cn(dangerBtnCls, smBtn, "ml-auto")}
                >
                  {deletingSelected ? <Spinner className="size-3" /> : <Icon name="trash" className="size-3.5" />}
                  {t("删除所选")}
                </button>
              </div>
            )}
          </div>

          {task && (
            <div className="mb-4 rounded-[var(--radius-card)] border border-accent/25 bg-accent/[0.06] px-4 py-3">
              <div className="flex items-center gap-3">
                <Spinner />
                <span className="text-[13px] font-medium text-fg">{t(KIND_LABEL[task.kind as TestKind])}</span>
                <span className="truncate font-mono text-[12px] text-muted tabular-nums">
                  {task.total > 0 ? `${task.done} / ${task.total}` : t("准备中…")}
                  {task.current ? ` · ${nodeName(task.current)}` : ""}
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
                    className="h-full rounded-full bg-accent transition-[width] duration-300 ease-out"
                    style={{ width: `${pct}%` }}
                  />
                ) : (
                  <div className="h-full w-1/3 animate-pulse rounded-full bg-accent" />
                )}
              </div>
            </div>
          )}

          {activeNodes.length === 0 ? (
            <div className="rounded-[var(--radius-card)] border border-dashed border-line px-4 py-10 text-center text-[13px] text-muted">
              {t("没有符合筛选条件的节点。")}
            </div>
          ) : (
            <div className="space-y-5">
              <section>
                <ul className="divide-y divide-line overflow-hidden rounded-[var(--radius-card)] border border-line bg-panel shadow-card">
                    {activeNodes.map((n) => {
                      const tr = tests[n.id] ?? {};
                      return (
                        <li
                          key={n.id}
                          onContextMenu={(e) => {
                            if (selecting) return;
                            e.preventDefault();
                            e.stopPropagation();
                            const rect = (e.currentTarget as HTMLElement).getBoundingClientRect();
                            const x = e.clientX || rect.left + 24;
                            const y = e.clientY || rect.top + 12;
                            openNodeMenu(n, x, y);
                          }}
                          className={cn(
                            "group flex items-center gap-2 px-3 py-1.5 transition-colors hover:bg-panel-2/50",
                            !n.enabled && !selecting && "opacity-60",
                            selecting && selected.has(n.id) && "bg-accent/[0.07]",
                          )}
                        >
                          {selecting && (
                            <input
                              type="checkbox"
                              checked={selected.has(n.id)}
                              onChange={() => toggleSelected(n.id)}
                              aria-label={t("选择「{name}」", { name: n.name })}
                              className="size-3.5 shrink-0 cursor-pointer accent-[var(--color-accent)]"
                            />
                          )}
                          <button
                            type="button"
                            onClick={() => (selecting ? toggleSelected(n.id) : openDetail(n))}
                            title={selecting ? t("单击选中或取消") : t("查看节点详情")}
                            className="flex min-w-0 flex-1 items-center gap-3 rounded-lg py-1.5 text-left outline-none focus-visible:ring-2 focus-visible:ring-accent/60"
                          >
                            <span className="grid h-6 w-12 shrink-0 place-items-center rounded-md border border-line bg-panel-2/70 font-mono text-[9px] font-medium uppercase tracking-wide text-muted">
                              {protocolLabel(n.protocol)}
                            </span>
                            <span className="min-w-0 flex-1">
                              <span className="flex items-center gap-1.5">
                                <span className="truncate text-[13px] font-medium text-fg">{n.name}</span>
                                {!n.enabled && <Badge className="shrink-0">{t("已停用")}</Badge>}
                              </span>
                              <span className="mt-0.5 block truncate font-mono text-[11px] text-faint">
                                {n.server}:{n.port}
                              </span>
                            </span>
                          </button>
                          <RowStatus test={tr} />
                          <IconButton
                            icon="more"
                            label={t("更多操作")}
                            size="sm"
                            onClick={(e) => {
                              const r = e.currentTarget.getBoundingClientRect();
                              openNodeMenu(n, r.right - 176, r.bottom + 4);
                            }}
                          />
                        </li>
                      );
                    })}
                </ul>
              </section>
            </div>
          )}
          <p className="mt-3 px-1 text-[11px] leading-relaxed text-faint">
            {selecting
              ? t("点击节点或复选框选中；可全选当前列表并批量删除所选节点。")
              : t("点击节点查看详情；右键节点或订阅可复制、测试、编辑、启停或删除。按 Ctrl+V 可直接粘贴节点分享链接，批量测试作用于全部启用节点。")}
          </p>
        </>
      )}

      {menu && (
        <ContextMenu
          x={menu.x}
          y={menu.y}
          actions={menuActions(menu.node)}
          header={{ title: menu.node.name, subtitle: `${menu.node.server}:${menu.node.port}` }}
          onClose={() => setMenu(null)}
          ariaLabel={t("节点操作")}
        />
      )}

      {subMenu && (
        <ContextMenu
          x={subMenu.x}
          y={subMenu.y}
          actions={subMenuActions(subMenu.sub)}
          header={{ title: subMenu.sub.name, subtitle: subMenu.sub.url }}
          onClose={() => setSubMenu(null)}
          ariaLabel={t("订阅操作")}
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
                onClick={() => void copyShareLink(detailNode)}
                className={smallBtnCls}
              >
                <Icon name={copiedLink === detailNode.id ? "check" : "copy"} className="size-3.5" />
                {copiedLink === detailNode.id ? t("已复制") : t("复制分享链接")}
              </button>
              <button
                type="button"
                onClick={() => {
                  const id = detailNode.id;
                  setDetailNode(null);
                  void runTest("delay", [id]);
                }}
                className={smallBtnCls}
              >
                <Icon name="zap" className="size-3.5 text-accent" />
                {t("延迟测试")}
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
          <div className="space-y-4">
            <div className="flex flex-wrap items-start justify-between gap-3">
              <div className="min-w-0">
                <div className="truncate text-[15px] font-semibold text-fg">{detailNode.name}</div>
                <div className="mt-0.5 truncate font-mono text-[11px] text-faint">{detailNode.id}</div>
              </div>
              <div className="flex shrink-0 items-center gap-1.5">
                <Badge tone="cyan" className="rounded-md">
                  {protocolLabel(detailNode.protocol)}
                </Badge>
                <Badge tone={detailNode.enabled ? "ok" : "neutral"} dot>
                  {detailNode.enabled ? t("已启用") : t("已停用")}
                </Badge>
              </div>
            </div>
            <div className="grid gap-2 sm:grid-cols-2">
              <div className="rounded-xl border border-line bg-panel-2/40 px-3.5 py-2.5">
                <div className="text-[11px] text-muted">{t("地址")}</div>
                <div className="mt-0.5 truncate font-mono text-[12px] text-fg">
                  {detailNode.server}:{detailNode.port}
                </div>
              </div>
              <div className="rounded-xl border border-line bg-panel-2/40 px-3.5 py-2.5">
                <div className="text-[11px] text-muted">{t("来源")}</div>
                <div className="mt-0.5 truncate text-[12px] text-fg">
                  {subName(detailNode.subscriptionId || undefined)}
                </div>
              </div>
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
            className="space-y-4"
            onSubmit={(e) => {
              e.preventDefault();
              if (!savingNode) void saveEditNode();
            }}
          >
            {editError && <Alert tone="danger">{editError}</Alert>}
            <section className="space-y-3">
              <h3 className="text-[12px] font-semibold text-fg">{t("基本信息")}</h3>
              <Field label={t("节点名称")}>
                <input
                  value={editForm.name}
                  onChange={(e) => setEditForm({ ...editForm, name: e.target.value })}
                  className={inputCls}
                />
              </Field>
              <div className="grid gap-3 sm:grid-cols-[minmax(0,1fr)_120px]">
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
            </section>

            <section className="rounded-xl border border-line bg-panel-2/30 p-4">
              <h3 className="mb-3 text-[12px] font-semibold text-fg">{t("传输方式")}</h3>
              <div className="grid gap-3 sm:grid-cols-2">
                <Field label={t("传输类型")}>
                  <Select
                    className="w-full"
                    value={editForm.transportType}
                    onChange={(e) => setEditForm({ ...editForm, transportType: e.target.value })}
                  >
                    {TRANSPORT_TYPES.map((x) => (
                      <option key={x} value={x}>
                        {x}
                      </option>
                    ))}
                  </Select>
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
            </section>

            <section className="rounded-xl border border-line bg-panel-2/30 p-4">
              <div className="flex items-center justify-between gap-3">
                <div>
                  <h3 className="text-[12px] font-semibold text-fg">TLS</h3>
                  <p className="mt-0.5 text-[11px] text-muted">{t("启用后配置 SNI、指纹与证书校验。")}</p>
                </div>
                <Toggle
                  checked={editForm.tlsEnabled}
                  onChange={() => setEditForm({ ...editForm, tlsEnabled: !editForm.tlsEnabled })}
                  label={t("启用 TLS")}
                />
              </div>
              {editForm.tlsEnabled && (
                <div className="mt-4 grid gap-3 sm:grid-cols-2">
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
            </section>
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
            <UserAgentField value={editUA} onChange={setEditUA} />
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
                  <p className="mt-0.5 text-[11px] text-muted">{t("启用后参与定时刷新与一键更新。")}</p>
                </div>
                <Toggle checked={editEnabled} onChange={() => setEditEnabled((v) => !v)} label={t("自动刷新")} />
              </div>
            </div>
          </div>
        </Modal>
      )}

      {qrCode && (
        <QrCodeModal
          title={qrCode.title}
          subtitle={qrCode.subtitle}
          value={qrCode.value}
          onClose={() => setQrCode(null)}
        />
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
      size="sm"
      value={value}
      options={opts.map((o) => ({ ...o, disabled }))}
      onChange={onChange}
      ariaLabel={t("排序方式")}
    />
  );
}
