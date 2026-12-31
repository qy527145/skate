import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  GroupsService,
  NodesService,
  type Group,
  type GroupDetail,
  type GroupOptions,
  type GroupSummary,
  type GroupValidation,
  type Node,
  type Subscription,
} from "../mygo";
import { PageHeader } from "../components/Card";
import { Icon, type IconName } from "../components/Icon";
import { SearchPicker, type PickerOption } from "../components/Popover";
import { ContextMenu, type MenuAction } from "../components/ContextMenu";
import { useConfirm } from "../components/Confirm";
import {
  Alert,
  Badge,
  IconButton,
  Spinner,
  cn,
  dangerBtnCls,
  inputCls,
  primaryBtnCls,
  smBtn,
  smallBtnCls,
} from "../components/ui";
import { KIND_META, KIND_ORDER, PROTOCOLS, kindOf, modeForKind, protocolLabel, type GroupKind } from "../lib/strategy";
import { errorMessage } from "../lib/format";
import { t, useT } from "../lib/i18n";

const KIND_ICONS: Record<GroupKind, IconName> = {
  select: "sliders",
  auto: "gauge",
  fallback: "shield",
};

const KIND_TONES: Record<GroupKind, "accent" | "cyan" | "ok"> = {
  select: "accent",
  auto: "cyan",
  fallback: "ok",
};

const REGION_PRESETS: { label: string; regex: string }[] = [
  { label: "香港", regex: "(?i)(香港|hong\\s*kong|\\bHK\\b|🇭🇰)" },
  { label: "台湾", regex: "(?i)(台湾|台灣|台北|taiwan|taipei|\\bTW\\b|🇹🇼)" },
  { label: "日本", regex: "(?i)(日本|东京|東京|大阪|名古屋|japan|tokyo|osaka|nagoya|\\bJP\\b|🇯🇵)" },
  { label: "新加坡", regex: "(?i)(新加坡|狮城|獅城|singapore|\\bSG\\b|🇸🇬)" },
  {
    label: "美国",
    regex:
      "(?i)(美国|美國|洛杉矶|洛杉磯|圣何塞|聖何塞|硅谷|矽谷|纽约|紐約|西雅图|西雅圖|芝加哥|达拉斯|達拉斯|united\\s*states|\\bUSA?\\b|🇺🇸)",
  },
  { label: "韩国", regex: "(?i)(韩国|韓國|首尔|首爾|korea|seoul|\\bKR\\b|🇰🇷)" },
  { label: "英国", regex: "(?i)(英国|英國|伦敦|倫敦|united\\s*kingdom|\\bUK\\b|🇬🇧)" },
  { label: "德国", regex: "(?i)(德国|德國|法兰克福|法蘭克福|germany|frankfurt|\\bDE\\b|🇩🇪)" },
];

const DEFAULT_EXCLUDE_REGEX = "过期|剩余流量|官网|到期|重置|套餐";

const EXCLUDE_PRESETS: { label: string; regex: string }[] = [
  { label: "订阅信息", regex: DEFAULT_EXCLUDE_REGEX },
];

function fieldMessages(v: GroupValidation | null, field: string): string[] {
  return (v?.errors ?? [])
    .filter((e) => e.path === field || e.path.startsWith(field + ".") || e.path.startsWith(field + "["))
    .map((e) => e.message);
}

function FieldErrors({ v, field }: { v: GroupValidation | null; field: string }) {
  const msgs = fieldMessages(v, field);
  if (msgs.length === 0) return null;
  return (
    <div className="mt-1.5 space-y-1">
      {msgs.map((m, i) => (
        <p key={i} className="text-[12px] text-danger">
          {m}
        </p>
      ))}
    </div>
  );
}

function FormLabel({ children }: { children: React.ReactNode }) {
  return <span className="mb-1.5 block text-[12px] font-medium text-muted">{children}</span>;
}

function SectionHeader({
  icon,
  tone = "accent",
  title,
  desc,
  actions,
}: {
  icon: IconName;
  tone?: "accent" | "cyan" | "ok";
  title: string;
  desc?: string;
  actions?: React.ReactNode;
}) {
  const toneCls =
    tone === "cyan"
      ? "border-cyan/25 bg-cyan/10 text-cyan"
      : tone === "ok"
        ? "border-ok/25 bg-ok/10 text-ok"
        : "border-accent/25 bg-accent/10 text-accent";
  return (
    <div className="mb-3 flex flex-wrap items-start gap-2">
      <span className={cn("grid size-7 shrink-0 place-items-center rounded-lg border", toneCls)}>
        <Icon name={icon} className="size-3.5" />
      </span>
      <div className="min-w-0 flex-1">
        <div className="text-[13px] font-semibold text-fg">{title}</div>
        {desc && <p className="mt-0.5 text-[11px] leading-relaxed text-muted">{desc}</p>}
      </div>
      {actions}
    </div>
  );
}

function RegexListEditor({
  values,
  onChange,
  placeholder,
  addLabel,
  presets,
  errors,
  ariaLabel,
}: {
  values: string[];
  onChange: (next: string[]) => void;
  placeholder?: string;
  addLabel: string;
  presets?: { label: string; regex: string }[];
  errors?: string[];
  ariaLabel?: string;
}) {
  const [rows, setRows] = useState<string[]>(values);
  const emitted = useRef(JSON.stringify(values));

  useEffect(() => {
    const incoming = JSON.stringify(values);
    if (incoming !== emitted.current) {
      emitted.current = incoming;
      setRows(values);
    }
  }, [values]);

  const commit = (next: string[]) => {
    setRows(next);
    const clean = next.map((v) => v.trim()).filter(Boolean);
    emitted.current = JSON.stringify(clean);
    onChange(clean);
  };

  const update = (index: number, value: string) => {
    commit(rows.map((r, i) => (i === index ? value : r)));
  };

  const remove = (index: number) => {
    commit(rows.filter((_, i) => i !== index));
  };

  const togglePreset = (regex: string) => {
    if (values.includes(regex)) onChange(values.filter((v) => v !== regex));
    else onChange([...values, regex]);
  };

  return (
    <div className="min-w-0">
      <div className="space-y-2">
        {rows.length === 0 && (
          <p className="rounded-lg border border-dashed border-line px-3 py-2.5 text-[12px] leading-relaxed text-muted">
            {placeholder ?? t("还没有规则，点击下方按钮添加。")}
          </p>
        )}
        {rows.map((row, i) => (
          <div key={i} className="flex items-center gap-2">
            <span className="grid h-8 w-7 shrink-0 place-items-center rounded-lg border border-line bg-panel-2/50 font-mono text-[10px] text-faint tabular-nums">
              {i + 1}
            </span>
            <input
              value={row}
              onChange={(e) => update(i, e.target.value)}
              onBlur={() => {
                if (!row.trim()) commit(rows.filter((_, idx) => idx !== i));
              }}
              placeholder={placeholder}
              aria-label={ariaLabel ? `${ariaLabel} ${i + 1}` : undefined}
              spellCheck={false}
              className={cn(inputCls, "h-8 min-w-0 flex-1 py-0 font-mono text-[12px]")}
            />
            <IconButton icon="x" label={t("移除")} size="sm" tone="danger" onClick={() => remove(i)} />
          </div>
        ))}
      </div>
      {errors && errors.length > 0 && (
        <div className="mt-1.5 space-y-1">
          {errors.map((m, i) => (
            <p key={i} className="text-[12px] text-danger">
              {m}
            </p>
          ))}
        </div>
      )}
      <div className="mt-2.5 flex flex-wrap items-center gap-x-3 gap-y-2">
        <button type="button" onClick={() => setRows((r) => [...r, ""])} className={cn(smallBtnCls, smBtn)}>
          <Icon name="plus" className="size-3" />
          {addLabel}
        </button>
        {presets && presets.length > 0 && (
          <div className="flex min-w-0 flex-wrap items-center gap-1.5">
            <span className="text-[11px] text-faint">{t("快捷预设：")}</span>
            {presets.map((p) => {
              const active = values.includes(p.regex);
              return (
                <button
                  key={p.label}
                  type="button"
                  aria-pressed={active}
                  title={p.regex}
                  onClick={() => togglePreset(p.regex)}
                  className={cn(
                    "inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[11px] transition-colors",
                    active
                      ? "border-accent/50 bg-accent/10 text-accent"
                      : "border-line-strong bg-panel-2/50 text-muted hover:border-accent/40 hover:text-fg",
                  )}
                >
                  <Icon name={active ? "check" : "plus"} className="size-2.5" />
                  {t(p.label)}
                </button>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
}

/** Sentinel stored in GroupSource.SubscriptionIDs for manually imported nodes. */
const MANUAL_SUB = "__manual__";

export function Groups() {
  useT();
  const confirm = useConfirm();
  const [list, setList] = useState<GroupSummary[]>([]);
  const [listQuery, setListQuery] = useState("");
  const [nodes, setNodes] = useState<Node[]>([]);
  const [subs, setSubs] = useState<Subscription[]>([]);
  const [selectedID, setSelectedID] = useState("");
  const [detail, setDetail] = useState<GroupDetail | null>(null);
  const [loaded, setLoaded] = useState<Group | null>(null);
  const [draft, setDraft] = useState<Group | null>(null);
  const [validation, setValidation] = useState<GroupValidation | null>(null);
  const [isNew, setIsNew] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [previewQuery, setPreviewQuery] = useState("");
  const [menu, setMenu] = useState<{ x: number; y: number } | null>(null);
  const validateSeq = useRef(0);

  const dirty = useMemo(
    () => isNew || (!!draft && !!loaded && JSON.stringify(draft) !== JSON.stringify(loaded)),
    [draft, isNew, loaded],
  );

  const loadList = useCallback(async () => {
    const l = await GroupsService.list();
    setList(l);
    return l;
  }, []);

  const openGroup = useCallback(async (id: string) => {
    setError(null);
    setNotice(null);
    setPreviewQuery("");
    try {
      const d = await GroupsService.get(id);
      setIsNew(false);
      setSelectedID(id);
      setDetail(d);
      setLoaded(d.group);
      setDraft(d.group);
      setValidation(d.validation);
    } catch (e) {
      setError(errorMessage(e));
    }
  }, []);

  useEffect(() => {
    (async () => {
      try {
        const [l, ns, ss] = await Promise.all([
          loadList(),
          NodesService.listNodes(),
          NodesService.listSubscriptions(),
        ]);
        setNodes(ns);
        setSubs(ss);
        const initial = l.find((g) => kindOf(g.kind ?? g.mode) === "select") ?? l[0];
        if (initial) await openGroup(initial.id);
      } catch (e) {
        setError(errorMessage(e));
      }
    })();
  }, [loadList, openGroup]);

  useEffect(() => {
    if (!draft) return;
    const seq = ++validateSeq.current;
    const timer = setTimeout(() => {
      GroupsService.validate(draft)
        .then((v) => {
          if (seq === validateSeq.current) setValidation(v);
        })
        .catch(() => {});
    }, 300);
    return () => clearTimeout(timer);
  }, [draft]);

  const updateDraft = useCallback((updater: (g: Group) => Group) => {
    setDraft((prev) => (prev ? updater(prev) : prev));
    setNotice(null);
  }, []);

  const patch = (p: Partial<Group>) => updateDraft((g) => ({ ...g, ...p }));
  const patchSource = (p: Partial<Group["source"]>) =>
    updateDraft((g) => ({ ...g, source: { ...(g.source ?? {}), ...p } }));
  const patchOptions = (p: Partial<GroupOptions>) =>
    updateDraft((g) => ({ ...g, options: { ...(g.options ?? {}), ...p } }));

  const basis = useMemo(() => new Map(nodes.map((n) => [n.id, n])), [nodes]);
  const groupNameByID = useMemo(() => new Map(list.map((g) => [g.id, g.name])), [list]);

  const preview = validation?.preview ?? [];
  const enabledNodes = useMemo(() => nodes.filter((n) => n.enabled), [nodes]);
  const manualNodeCount = useMemo(() => enabledNodes.filter((n) => !n.subscriptionId).length, [enabledNodes]);
  const subNodeCounts = useMemo(() => {
    const m = new Map<string, number>();
    for (const n of enabledNodes) {
      if (!n.subscriptionId) continue;
      m.set(n.subscriptionId, (m.get(n.subscriptionId) ?? 0) + 1);
    }
    return m;
  }, [enabledNodes]);
  const manualIDs = draft?.source?.nodeIds ?? [];
  const kind = draft ? kindOf(draft.mode) : "select";
  const subName = useMemo(() => new Map(subs.map((s) => [s.id, s.name])), [subs]);

  const filteredList = useMemo(() => {
    const q = listQuery.trim().toLowerCase();
    if (!q) return list;
    return list.filter((g) => {
      const k = kindOf(g.kind ?? g.mode);
      const meta = KIND_META[k];
      return g.name.toLowerCase().includes(q) || t(meta.label).toLowerCase().includes(q) || k.includes(q);
    });
  }, [list, listQuery]);

  const filteredPreview = useMemo(() => {
    const q = previewQuery.trim().toLowerCase();
    if (!q) return preview;
    return preview.filter(
      (n) => n.name.toLowerCase().includes(q) || n.server.toLowerCase().includes(q) || n.protocol.includes(q),
    );
  }, [preview, previewQuery]);

  const toggleIn = (values: string[], v: string) =>
    values.includes(v) ? values.filter((x) => x !== v) : [...values, v];

  const save = useCallback(async () => {
    if (!draft) return;
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const res = await GroupsService.save(draft);
      setValidation(res.detail.validation);
      if (!res.ok) {
        setError(res.error ?? t("保存失败，请根据提示修改"));
        return;
      }
      setIsNew(false);
      setSelectedID(res.detail.group.id);
      setDetail(res.detail);
      setLoaded(res.detail.group);
      setDraft(res.detail.group);
      setNotice(t("已保存"));
      await loadList();
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  }, [draft, loadList]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "s") {
        e.preventDefault();
        if (dirty && !busy) void save();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [dirty, busy, save]);

  useEffect(() => {
    if (!dirty) return;
    const handler = (e: BeforeUnloadEvent) => {
      e.preventDefault();
      e.returnValue = "";
    };
    window.addEventListener("beforeunload", handler);
    return () => window.removeEventListener("beforeunload", handler);
  }, [dirty]);

  const copyGroup = useCallback(async () => {
    if (!selectedID) return;
    if (
      dirty &&
      !(await confirm({
        title: t("复制代理组"),
        message: t("当前修改尚未保存，复制将使用已保存的版本。继续吗？"),
        confirmLabel: t("继续复制"),
      }))
    )
      return;
    setBusy(true);
    setError(null);
    try {
      const d = await GroupsService.copy(selectedID);
      await loadList();
      await openGroup(d.group.id);
      setNotice(t("已复制为「{name}」", { name: d.group.name }));
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  }, [confirm, dirty, loadList, openGroup, selectedID]);

  const restoreBuiltin = useCallback(async () => {
    if (!selectedID) return;
    if (
      !(await confirm({
        title: t("恢复默认"),
        message: t("确定把内置代理组恢复为默认内容吗？你的修改将丢失。"),
        confirmLabel: t("恢复默认"),
        danger: true,
      }))
    )
      return;
    setBusy(true);
    setError(null);
    try {
      const d = await GroupsService.restoreBuiltin(selectedID);
      setDetail(d);
      setLoaded(d.group);
      setDraft(d.group);
      setValidation(d.validation);
      setNotice(t("已恢复默认"));
      await loadList();
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  }, [confirm, loadList, selectedID]);

  const deleteGroup = useCallback(async () => {
    if (!selectedID) return;
    if (
      !(await confirm({
        title: t("删除代理组"),
        message: t("确定删除这个自定义代理组吗？此操作不可撤销。"),
        confirmLabel: t("删除"),
        danger: true,
      }))
    )
      return;
    setBusy(true);
    setError(null);
    try {
      await GroupsService.delete(selectedID);
      const l = await loadList();
      const next = l[0];
      if (next) await openGroup(next.id);
      else {
        setSelectedID("");
        setDetail(null);
        setLoaded(null);
        setDraft(null);
      }
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  }, [confirm, loadList, openGroup, selectedID]);

  const switchGroup = useCallback(
    async (id: string) => {
      if (id === selectedID && !isNew) return;
      if (
        dirty &&
        !(await confirm({
          title: t("切换代理组"),
          message: t("有尚未保存的修改，确定放弃并切换吗？"),
          confirmLabel: t("放弃并切换"),
          danger: true,
        }))
      )
        return;
      await openGroup(id);
    },
    [confirm, dirty, isNew, openGroup, selectedID],
  );

  const newGroup = useCallback(async () => {
    if (
      dirty &&
      !(await confirm({
        title: t("新建代理组"),
        message: t("有尚未保存的修改，确定放弃并新建吗？"),
        confirmLabel: t("放弃并新建"),
        danger: true,
      }))
    )
      return;
    const names = new Set(list.map((g) => g.name));
    let name = t("新代理组");
    for (let n = 2; names.has(name); n++) name = t("新代理组 {n}", { n });
    const blank: Group = {
      id: "",
      name,
      mode: modeForKind("select"),
      source: { includeRegex: [], excludeRegex: [DEFAULT_EXCLUDE_REGEX] },
      options: {},
    };
    setError(null);
    setNotice(null);
    setIsNew(true);
    setSelectedID("");
    setDetail(null);
    setLoaded(null);
    setDraft(blank);
    setValidation(null);
    setPreviewQuery("");
  }, [confirm, dirty, list]);

  const selectedSummary = list.find((g) => g.id === selectedID);
  const canRestore = !!selectedSummary?.builtin && !!selectedSummary?.edited;
  const usedBy = detail?.usedBy ?? [];
  const strategyUsage = usedBy.filter((u) => !u.strategyId.startsWith("group:"));
  const groupUsage = usedBy.filter((u) => u.strategyId.startsWith("group:"));
  const warnings = validation?.warnings ?? [];
  const includeErrors = fieldMessages(validation, "source.includeRegex");
  const excludeErrors = fieldMessages(validation, "source.excludeRegex");

  const sourceIDs = draft?.options?.sources ?? [];
  const nodeRefIDs = draft?.source?.groupIds ?? [];

  const kindMeta = KIND_META[kind];

  const refGroupOptions = useMemo<PickerOption[]>(
    () =>
      nodeRefIDs
        .map((id) => list.find((g) => g.id === id))
        .filter((g): g is GroupSummary => !!g)
        .map((g) => ({
          id: g.id,
          name: g.name,
          meta: (
            <Badge tone="accent" className="shrink-0 rounded-md">
              {t("代理组")}
            </Badge>
          ),
        })),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [list, nodeRefIDs.join(",")],
  );

  const defaultNodeOptions = useMemo<PickerOption[]>(() => {
    const ownNodes = kind === "select" && nodeRefIDs.length > 0 ? (validation?.ownPreview ?? []) : preview;
    return [
      { id: "", name: t("组内第一个出口（默认）") },
      ...ownNodes.map((n) => ({
        id: n.id,
        name: n.name,
        sub: `${n.server}:${n.port}`,
        meta: (
          <Badge tone="cyan" className="shrink-0 rounded-md">
            {protocolLabel(n.protocol)}
          </Badge>
        ),
      })),
      ...refGroupOptions,
    ];
  }, [preview, kind, validation?.ownPreview, refGroupOptions]);
  const currentDefault = defaultNodeOptions.find((o) => o.id === (draft?.defaultNodeId ?? "")) ?? defaultNodeOptions[0];

  const moreActions: MenuAction[] = [];
  if (!isNew) {
    moreActions.push({
      id: "copy",
      label: t("复制为新组"),
      icon: <Icon name="copy" className="size-3.5 text-muted" />,
      disabled: busy,
      onSelect: () => void copyGroup(),
    });
    if (canRestore) {
      moreActions.push({
        id: "restore",
        label: t("恢复默认"),
        icon: <Icon name="refresh" className="size-3.5 text-muted" />,
        disabled: busy,
        onSelect: () => void restoreBuiltin(),
      });
    }
    if (selectedSummary && !selectedSummary.builtin) {
      moreActions.push({
        id: "delete",
        label: t("删除代理组"),
        icon: <Icon name="trash" className="size-3.5" />,
        danger: true,
        disabled: busy || usedBy.length > 0,
        dividerBefore: true,
        onSelect: () => void deleteGroup(),
      });
    }
  }

  return (
    <div className="mx-auto w-full max-w-7xl min-w-0 px-4 py-5 sm:px-8 sm:py-6">
      <PageHeader
        icon={<Icon name="layers" className="size-4" />}
        title={t("代理组")}
        subtitle={t("用正则、订阅、协议筛选节点或引用其它代理组，再决定组内怎么选出口。路由策略的规则引用这些组作为出口。")}
        actions={
          <button type="button" onClick={() => void newGroup()} className={primaryBtnCls}>
            <Icon name="plus" className="size-3.5" />
            {t("新建代理组")}
          </button>
        }
      />

      {error && (
        <div className="mb-4">
          <Alert tone="danger" onDismiss={() => setError(null)} dismissLabel={t("关闭")}>
            {error}
          </Alert>
        </div>
      )}
      {notice && !error && (
        <div className="mb-4">
          <Alert tone="ok" onDismiss={() => setNotice(null)} dismissLabel={t("关闭")}>
            {notice}
          </Alert>
        </div>
      )}

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-[248px_minmax(0,1fr)]">
        {/* Group list */}
        <aside className="min-w-0 space-y-2 lg:sticky lg:top-6 lg:self-start">
          <div className="flex items-center justify-between px-1">
            <span className="text-[12px] font-medium text-muted">{t("代理组库")}</span>
            <span className="font-mono text-[11px] text-faint tabular-nums">{list.length}</span>
          </div>
          <div className="relative">
            <Icon
              name="search"
              className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-faint"
            />
            <input
              value={listQuery}
              onChange={(e) => setListQuery(e.target.value)}
              placeholder={t("搜索代理组…")}
              aria-label={t("搜索代理组…")}
              className={cn(inputCls, "h-8 py-0 pr-2 pl-8 text-[12px]")}
            />
          </div>
          <div className="max-h-[calc(100dvh-14rem)] space-y-1.5 overflow-y-auto pr-1">
            {filteredList.length === 0 ? (
              <p className="rounded-xl border border-dashed border-line px-3 py-5 text-center text-[12px] text-muted">
                {t("没有匹配的代理组")}
              </p>
            ) : (
              filteredList.map((g) => {
                const selected = !isNew && g.id === selectedID;
                const k = kindOf(g.kind ?? g.mode);
                const meta = KIND_META[k];
                return (
                  <button
                    key={g.id}
                    type="button"
                    onClick={() => void switchGroup(g.id)}
                    aria-current={selected ? "true" : undefined}
                    className={cn(
                      "relative w-full overflow-hidden rounded-xl border p-3 text-left transition-[border-color,background-color] duration-150",
                      selected
                        ? "border-accent/50 bg-accent/[0.07]"
                        : "border-line bg-panel hover:border-accent/30 hover:bg-panel-2/50",
                    )}
                  >
                    {selected && (
                      <span className="absolute top-2.5 bottom-2.5 left-0 w-[3px] rounded-r-full bg-accent" />
                    )}
                    <div className="flex items-center gap-2">
                      <span className="min-w-0 truncate text-[13px] font-medium text-fg">{g.name}</span>
                      {g.builtin && (
                        <Badge tone={g.edited ? "warn" : "neutral"}>{g.edited ? t("已修改") : t("内置")}</Badge>
                      )}
                      {!g.builtin && <Badge>{t("自定义")}</Badge>}
                    </div>
                    <div className="mt-1.5 flex flex-wrap items-center gap-1.5 text-[11px] text-faint">
                      <span>{t(meta.label)}</span>
                      <span>·</span>
                      <span className={g.memberCount === 0 ? "text-warn" : "text-muted"}>
                        {t("{n} 个节点", { n: g.memberCount })}
                      </span>
                      {g.usedBy.length > 0 && (
                        <>
                          <span>·</span>
                          <span className="text-accent">{t("被 {n} 处引用", { n: g.usedBy.length })}</span>
                        </>
                      )}
                    </div>
                  </button>
                );
              })
            )}
          </div>
          <p className="flex items-start gap-1.5 px-1 pt-1 text-[11px] leading-relaxed text-faint">
            <Icon name="info" className="mt-0.5 size-3.5 shrink-0" />
            {t("代理组描述「出口用什么节点」；路由策略描述「什么流量走哪个出口」。")}
          </p>
        </aside>

        {/* Editor */}
        {!draft ? (
          <div className="flex items-center justify-center gap-2 rounded-[var(--radius-card)] border border-dashed border-line p-10 text-[13px] text-muted">
            <Spinner />
            {t("加载中…")}
          </div>
        ) : (
          <div className="min-w-0 space-y-4">
            <section className="glass-panel sticky top-0 z-20 min-w-0 rounded-[var(--radius-card)] border border-line-strong/80 p-4 shadow-card">
              <div className="flex flex-wrap items-center gap-2">
                <input
                  value={draft.name}
                  onChange={(e) => patch({ name: e.target.value })}
                  placeholder={t("代理组名称")}
                  aria-label={t("代理组名称")}
                  className={cn(inputCls, "h-8 min-w-0 flex-1 basis-48 py-0 text-[14px] font-semibold")}
                />
                {detail?.builtin ? (
                  <Badge>
                    {t("内置代理组")}
                    {detail.edited ? t("（已修改）") : ""}
                  </Badge>
                ) : (
                  <Badge>{isNew ? t("新建代理组") : t("自定义代理组")}</Badge>
                )}
                <Badge tone={preview.length === 0 ? "warn" : "ok"}>
                  {t("命中 {n} 个节点", { n: preview.length })}
                </Badge>
                <div className="ml-auto flex items-center gap-2">
                  {dirty && (
                    <span className="flex items-center gap-1.5 text-[12px] text-warn">
                      <span className="size-1.5 rounded-full bg-warn" />
                      {t("未保存")}
                    </span>
                  )}
                  <button
                    type="button"
                    disabled={busy || !dirty}
                    onClick={() => void save()}
                    className={primaryBtnCls}
                    title={t("保存（⌘S / Ctrl+S）")}
                  >
                    {busy ? <Spinner className="border-white/40 border-t-white" /> : <Icon name="check" className="size-3.5" />}
                    {busy ? t("处理中…") : t("保存")}
                  </button>
                  {moreActions.length > 0 && (
                    <IconButton
                      icon="more"
                      label={t("更多操作")}
                      onClick={(e) => {
                        const r = e.currentTarget.getBoundingClientRect();
                        setMenu({ x: r.right - 176, y: r.bottom + 4 });
                      }}
                    />
                  )}
                </div>
              </div>
              <FieldErrors v={validation} field="name" />

              <div className="mt-3 flex flex-wrap items-center gap-x-3 gap-y-1.5 border-t border-line pt-2.5 text-[11px] text-muted">
                <span className="inline-flex items-center gap-1.5">
                  <Icon name={KIND_ICONS[kind]} className="size-3.5 text-faint" />
                  {t(kindMeta.label)}
                </span>
                {(strategyUsage.length > 0 || groupUsage.length > 0) && (
                  <>
                    <span className="text-faint">|</span>
                    {strategyUsage.length > 0 && (
                      <span className="flex flex-wrap items-center gap-1.5">
                        <span>{t("被这些路由策略引用：")}</span>
                        {strategyUsage.map((u) => (
                          <Badge key={u.strategyId} tone={u.active ? "ok" : "neutral"} dot={u.active}>
                            {u.strategyName}
                          </Badge>
                        ))}
                      </span>
                    )}
                    {groupUsage.length > 0 && (
                      <span className="flex flex-wrap items-center gap-1.5">
                        <span>{t("被这些代理组引用：")}</span>
                        {groupUsage.map((u) => (
                          <Badge key={u.strategyId} tone="accent">
                            {u.strategyName}
                          </Badge>
                        ))}
                      </span>
                    )}
                  </>
                )}
                <span className="ml-auto inline-flex items-center gap-1.5 text-faint">
                  {dirty ? (
                    <>
                      <span className="size-1.5 rounded-full bg-warn" />
                      {t("有未保存的修改")}
                    </>
                  ) : (
                    <>
                      <Icon name="check" className="size-3 text-ok" />
                      {t("所有修改已保存")}
                    </>
                  )}
                </span>
              </div>
            </section>

            <section className="card-surface min-w-0 rounded-[var(--radius-card)] border border-line bg-panel p-4 shadow-card">
              <SectionHeader
                icon={KIND_ICONS[kind]}
                title={t("组内选路方式")}
                desc={t("决定这个组如何从成员里选出一个出口。")}
              />
              <div role="radiogroup" aria-label={t("组内选路方式")} className="grid gap-2 sm:grid-cols-3">
                {KIND_ORDER.map((k) => {
                  const active = kind === k;
                  const meta = KIND_META[k];
                  return (
                    <button
                      key={k}
                      type="button"
                      role="radio"
                      aria-checked={active}
                      onClick={() => {
                        if (k === kind) return;
                        const nextMode = modeForKind(k);
                        updateDraft((g) => ({
                          ...g,
                          mode: nextMode,
                          options:
                            k === "select"
                              ? {}
                              : k === "fallback"
                                ? { sources: g.options?.sources ?? [] }
                                : { url: g.options?.url, intervalSec: g.options?.intervalSec, toleranceMs: g.options?.toleranceMs, timeoutMs: g.options?.timeoutMs },
                          source: k === "fallback" ? {} : { ...(g.source ?? {}) },
                        }));
                      }}
                      className={cn(
                        "flex items-start gap-2.5 rounded-xl border p-3 text-left transition-[border-color,background-color,box-shadow] duration-150",
                        active
                          ? "border-accent/50 bg-accent/[0.07] shadow-[0_0_0_3px_var(--focus-ring)]"
                          : "border-line bg-panel-2/30 hover:border-line-strong hover:bg-panel-2/50",
                      )}
                    >
                      <span
                        className={cn(
                          "grid size-7 shrink-0 place-items-center rounded-lg border",
                          active ? "border-accent/30 bg-accent/10 text-accent" : "border-line bg-panel text-muted",
                        )}
                      >
                        <Icon name={KIND_ICONS[k]} className="size-3.5" />
                      </span>
                      <span className="min-w-0">
                        <span className={cn("block text-[13px] font-medium", active ? "text-fg" : "text-muted")}>
                          {t(meta.label)}
                        </span>
                        <span className="mt-0.5 block text-[11px] leading-relaxed text-muted">{t(meta.desc)}</span>
                      </span>
                    </button>
                  );
                })}
              </div>
              <FieldErrors v={validation} field="mode" />

              {kind === "select" && (
                <div className="mt-4 border-t border-line pt-3.5">
                  <div className="mb-1.5 flex flex-wrap items-center justify-between gap-2">
                    <span className="text-[12px] font-medium text-muted">{t("默认出口")}</span>
                    <span className="text-[11px] text-faint">{t("总览页与规则测试会把它作为这个组的初始出口")}</span>
                  </div>
                  {defaultNodeOptions.length > 1 ? (
                    <SearchPicker
                      ariaLabel={t("默认选中出口")}
                      mode="select"
                      selectedId={draft.defaultNodeId ?? ""}
                      options={defaultNodeOptions}
                      onSelect={(id) => patch({ defaultNodeId: id })}
                      searchPlaceholder={t("搜索节点…")}
                      emptyText={t("没有匹配的节点")}
                      width={420}
                      triggerClassName={cn(
                        "flex h-8 w-full max-w-xl items-center justify-between gap-2 rounded-lg border border-line-strong bg-bg/70 px-3 text-left text-[13px] text-fg outline-none transition-[border-color,box-shadow,background-color] hover:bg-bg focus-visible:border-accent focus-visible:shadow-[0_0_0_3px_var(--focus-ring)]",
                      )}
                      trigger={
                        <>
                          <span className="flex min-w-0 flex-1 items-center gap-2">
                            <span className="truncate">{currentDefault?.name ?? ""}</span>
                            {currentDefault?.meta}
                          </span>
                          <Icon name="chevronDown" className="size-3.5 shrink-0 text-muted" />
                        </>
                      }
                    />
                  ) : (
                    <p className="rounded-xl border border-dashed border-line px-3 py-3 text-[12px] text-muted">
                      {t("还没有可选的出口，先在下方添加节点来源或引用代理组。")}
                    </p>
                  )}
                </div>
              )}

              {kind === "auto" && (
                <div className="mt-4 grid gap-3.5 rounded-xl border border-line bg-panel-2/30 p-3.5 sm:grid-cols-3">
                  <div className="min-w-0 sm:col-span-3">
                    <FormLabel>{t("测试地址")}</FormLabel>
                    <input
                      value={draft.options?.url ?? ""}
                      onChange={(e) => patchOptions({ url: e.target.value })}
                      placeholder="https://www.gstatic.com/generate_204"
                      className={cn(inputCls, "font-mono text-[12px]")}
                    />
                    <FieldErrors v={validation} field="options.url" />
                  </div>
                  <div className="min-w-0">
                    <FormLabel>{t("测试间隔（秒）")}</FormLabel>
                    <input
                      type="number"
                      min={1}
                      value={draft.options?.intervalSec ?? ""}
                      onChange={(e) => patchOptions({ intervalSec: Number(e.target.value) || 0 })}
                      className={cn(inputCls, "font-mono tabular-nums")}
                    />
                    <FieldErrors v={validation} field="options.intervalSec" />
                  </div>
                  <div className="min-w-0">
                    <FormLabel>{t("单次超时（毫秒）")}</FormLabel>
                    <input
                      type="number"
                      min={1}
                      value={draft.options?.timeoutMs ?? ""}
                      onChange={(e) => patchOptions({ timeoutMs: Number(e.target.value) || 0 })}
                      className={cn(inputCls, "font-mono tabular-nums")}
                    />
                    <FieldErrors v={validation} field="options.timeoutMs" />
                  </div>
                  <div className="min-w-0">
                    <FormLabel>{t("容差（毫秒）")}</FormLabel>
                    <input
                      type="number"
                      min={0}
                      value={draft.options?.toleranceMs ?? ""}
                      onChange={(e) => patchOptions({ toleranceMs: Number(e.target.value) || 0 })}
                      className={cn(inputCls, "font-mono tabular-nums")}
                    />
                    <FieldErrors v={validation} field="options.toleranceMs" />
                  </div>
                </div>
              )}
            </section>

            <div className="grid min-w-0 gap-4 xl:grid-cols-[minmax(0,1fr)_300px]">
              {kind === "fallback" ? (
                <section className="card-surface min-w-0 rounded-[var(--radius-card)] border border-line bg-panel p-4 shadow-card">
                  <SectionHeader
                    icon="shield"
                    tone="ok"
                    title={t("来源组（按顺序）")}
                    desc={t("从上到下依次尝试，流量使用第一个可用的来源组里的当前节点。")}
                  />
                  <div className="space-y-2">
                    {sourceIDs.length === 0 && (
                      <p className="rounded-xl border border-dashed border-line px-3 py-5 text-center text-[12px] text-muted">
                        {t("还没有来源组，点击下方按钮添加。")}
                      </p>
                    )}
                    {sourceIDs.map((sid, i) => {
                      const g = list.find((x) => x.id === sid);
                      return (
                        <div
                          key={sid + i}
                          className="flex items-center gap-2 rounded-xl border border-line bg-bg/30 px-3 py-2"
                        >
                          <span className="grid h-7 w-6 shrink-0 place-items-center rounded-lg border border-line bg-panel-2/60 font-mono text-[11px] text-faint tabular-nums">
                            {i + 1}
                          </span>
                          <span className="min-w-0 flex-1 truncate text-[13px] font-medium text-fg">
                            {g?.name ?? sid}
                          </span>
                          {g && (
                            <Badge tone={KIND_TONES[kindOf(g.kind ?? g.mode)]} className="shrink-0">
                              {t(KIND_META[kindOf(g.kind ?? g.mode)].label)}
                            </Badge>
                          )}
                          <button
                            type="button"
                            aria-label={t("上移")}
                            title={t("上移")}
                            disabled={i === 0}
                            onClick={() =>
                              patchOptions({
                                sources: sourceIDs.map((x, j) =>
                                  j === i ? (sourceIDs[i - 1] ?? x) : j === i - 1 ? (sourceIDs[i] ?? x) : x,
                                ),
                              })
                            }
                            className="grid size-7 shrink-0 place-items-center rounded-lg text-muted transition-colors hover:bg-panel-2 hover:text-fg disabled:pointer-events-none disabled:opacity-30"
                          >
                            <Icon name="arrowUp" className="size-3.5" />
                          </button>
                          <button
                            type="button"
                            aria-label={t("下移")}
                            title={t("下移")}
                            disabled={i === sourceIDs.length - 1}
                            onClick={() =>
                              patchOptions({
                                sources: sourceIDs.map((x, j) =>
                                  j === i ? (sourceIDs[i + 1] ?? x) : j === i + 1 ? (sourceIDs[i] ?? x) : x,
                                ),
                              })
                            }
                            className="grid size-7 shrink-0 place-items-center rounded-lg text-muted transition-colors hover:bg-panel-2 hover:text-fg disabled:pointer-events-none disabled:opacity-30"
                          >
                            <Icon name="arrowDown" className="size-3.5" />
                          </button>
                          <IconButton
                            icon="x"
                            label={t("移除")}
                            size="sm"
                            tone="danger"
                            onClick={() => patchOptions({ sources: sourceIDs.filter((x, j) => j !== i) })}
                          />
                        </div>
                      );
                    })}
                  </div>
                  <FieldErrors v={validation} field="options.sources" />
                  <div className="mt-2.5">
                    <SearchPicker
                      mode="add"
                      ariaLabel={t("添加来源组")}
                      popoverLabel={t("添加来源组")}
                      trigger={
                        <>
                          <Icon name="plus" className="size-3" />
                          {t("添加来源组")}
                        </>
                      }
                      triggerClassName={cn(smallBtnCls, smBtn)}
                      disabled={
                        list.filter(
                          (g) =>
                            g.id !== draft.id &&
                            !sourceIDs.includes(g.id) &&
                            (g.kind ?? kindOf(g.mode)) !== "fallback",
                        ).length === 0
                      }
                      options={list
                        .filter(
                          (g) =>
                            g.id !== draft.id &&
                            !sourceIDs.includes(g.id) &&
                            (g.kind ?? kindOf(g.mode)) !== "fallback",
                        )
                        .map((g) => ({
                          id: g.id,
                          name: g.name,
                          sub: t("{n} 个节点", { n: g.memberCount }),
                          meta: (
                            <Badge tone={KIND_TONES[kindOf(g.kind ?? g.mode)]} className="shrink-0 rounded-md">
                              {t(KIND_META[kindOf(g.kind ?? g.mode)].label)}
                            </Badge>
                          ),
                        }))}
                      onSelect={(id) => patchOptions({ sources: [...sourceIDs, id] })}
                      searchPlaceholder={t("搜索代理组…")}
                      emptyText={t("没有可添加的代理组")}
                      width={320}
                    />
                  </div>
                  <p className="mt-2 flex items-start gap-1.5 text-[11px] leading-relaxed text-faint">
                    <Icon name="info" className="mt-0.5 size-3.5 shrink-0" />
                    {t("被引用的组不能再引用本组（保存时会校验循环引用）。")}
                  </p>
                </section>
              ) : (
                <section className="card-surface min-w-0 rounded-[var(--radius-card)] border border-line bg-panel p-4 shadow-card">
                  <SectionHeader
                    icon="search"
                    title={t("节点来源")}
                    desc={
                      kind === "select"
                        ? t("可以用正则、订阅、协议筛选节点，也可以引用其它代理组作为可切换的出口。")
                        : t("可以用正则、订阅、协议筛选节点，也可以引用其它代理组；结果会合并去重。")
                    }
                  />

                  <div className="space-y-4">
                    <div className="min-w-0">
                      <FormLabel>{t("包含规则（任一命中；留空表示全部节点）")}</FormLabel>
                      <RegexListEditor
                        values={draft.source?.includeRegex ?? []}
                        onChange={(includeRegex) => patchSource({ includeRegex })}
                        placeholder="香港|HK"
                        addLabel={t("添加规则")}
                        presets={REGION_PRESETS}
                        errors={includeErrors}
                        ariaLabel={t("包含规则")}
                      />
                    </div>
                    <div className="min-w-0 border-t border-line pt-3.5">
                      <FormLabel>{t("排除规则（命中则排除）")}</FormLabel>
                      <RegexListEditor
                        values={draft.source?.excludeRegex ?? []}
                        onChange={(excludeRegex) => patchSource({ excludeRegex })}
                        placeholder="过期|剩余流量|官网"
                        addLabel={t("添加规则")}
                        presets={EXCLUDE_PRESETS}
                        errors={excludeErrors}
                        ariaLabel={t("排除规则")}
                      />
                    </div>

                    {(() => {
                      const selectedSubs = draft.source?.subscriptionIds ?? [];
                      const items = [
                        ...subs.map((s) => ({ id: s.id, name: s.name, count: subNodeCounts.get(s.id) ?? 0 })),
                        ...(manualNodeCount > 0 || selectedSubs.includes(MANUAL_SUB)
                          ? [{ id: MANUAL_SUB, name: t("手动导入"), count: manualNodeCount }]
                          : []),
                      ];
                      if (items.length === 0) return null;
                      return (
                        <div className="border-t border-line pt-3.5">
                          <FormLabel>{t("限定订阅（不选表示全部）")}</FormLabel>
                          <div className="flex flex-wrap gap-1.5">
                            {items.map((item) => {
                              const on = selectedSubs.includes(item.id);
                              return (
                                <button
                                  key={item.id}
                                  type="button"
                                  aria-pressed={on}
                                  onClick={() => patchSource({ subscriptionIds: toggleIn(selectedSubs, item.id) })}
                                  className={cn(
                                    "inline-flex items-center gap-1.5 rounded-full border px-2.5 py-1 text-[12px] transition-colors",
                                    on
                                      ? "border-accent/50 bg-accent/10 text-accent"
                                      : "border-line-strong bg-panel-2/50 text-muted hover:text-fg",
                                  )}
                                >
                                  {item.name}
                                  <span className="font-mono text-[11px] tabular-nums opacity-65">{item.count}</span>
                                </button>
                              );
                            })}
                          </div>
                        </div>
                      );
                    })()}

                    <div className="border-t border-line pt-3.5">
                      <FormLabel>{t("限定协议（不选表示全部）")}</FormLabel>
                      <div className="flex flex-wrap gap-1.5">
                        {PROTOCOLS.map((p) => {
                          const on = (draft.source?.protocols ?? []).includes(p.id);
                          return (
                            <button
                              key={p.id}
                              type="button"
                              aria-pressed={on}
                              onClick={() => patchSource({ protocols: toggleIn(draft.source?.protocols ?? [], p.id) })}
                              className={cn(
                                "rounded-full border px-2.5 py-1 text-[12px] transition-colors",
                                on
                                  ? "border-accent/50 bg-accent/10 text-accent"
                                  : "border-line-strong bg-panel-2/50 text-muted hover:text-fg",
                              )}
                            >
                              {p.label}
                            </button>
                          );
                        })}
                      </div>
                    </div>

                    <div className="border-t border-line pt-3.5">
                      <FormLabel>{t("引用其它代理组")}</FormLabel>
                      <div className="flex flex-wrap items-center gap-1.5">
                        {nodeRefIDs.map((id) => (
                          <span
                            key={id}
                            className="inline-flex max-w-full items-center gap-1 rounded-full border border-accent/40 bg-accent/10 py-0.5 pr-1 pl-2.5 text-[12px] text-fg"
                          >
                            <Icon name="layers" className="size-3 text-accent" />
                            <span className="truncate">{groupNameByID.get(id) ?? id}</span>
                            <button
                              type="button"
                              aria-label={t("移除")}
                              onClick={() =>
                                patchSource({ groupIds: (draft.source?.groupIds ?? []).filter((x) => x !== id) })
                              }
                              className="shrink-0 rounded-full p-0.5 text-muted transition-colors hover:text-danger"
                            >
                              <Icon name="x" className="size-3" />
                            </button>
                          </span>
                        ))}
                        <SearchPicker
                          mode="add"
                          ariaLabel={t("引用代理组")}
                          popoverLabel={t("引用代理组")}
                          trigger={
                            <>
                              <Icon name="plus" className="size-3" />
                              {t("引用代理组")}
                            </>
                          }
                          triggerClassName={cn(smallBtnCls, smBtn)}
                          options={list
                            .filter(
                              (g) =>
                                g.id !== draft.id &&
                                !nodeRefIDs.includes(g.id) &&
                                kindOf(g.kind ?? g.mode) !== "fallback",
                            )
                            .map((g) => ({
                              id: g.id,
                              name: g.name,
                              sub: t("{n} 个节点", { n: g.memberCount }),
                              meta: (
                                <Badge tone={KIND_TONES[kindOf(g.kind ?? g.mode)]} className="shrink-0 rounded-md">
                                  {t(KIND_META[kindOf(g.kind ?? g.mode)].label)}
                                </Badge>
                              ),
                            }))}
                          onSelect={(id) => patchSource({ groupIds: [...nodeRefIDs, id] })}
                          searchPlaceholder={t("搜索代理组…")}
                          emptyText={t("没有可添加的代理组")}
                          width={320}
                        />
                      </div>
                      <FieldErrors v={validation} field="source.groupIds" />
                      <p className="mt-1.5 text-[11px] leading-relaxed text-faint">
                        {kind === "select"
                          ? t("引用组会作为本组的可选出口，切换本组时会跟随该组当前的节点；被引用的组不能再引用本组，否则会校验为循环引用。")
                          : t("引用组的成员会加入本组；被引用的组不能再引用本组，否则会校验为循环引用。")}
                      </p>
                    </div>

                    <div className="border-t border-line pt-3.5">
                      <FormLabel>{t("手动补充节点")}</FormLabel>
                      <div className="flex flex-wrap items-center gap-1.5">
                        {manualIDs.map((id) => {
                          const n = basis.get(id);
                          return (
                            <span
                              key={id}
                              className="inline-flex max-w-full items-center gap-1 rounded-full border border-accent/40 bg-accent/10 py-0.5 pr-1 pl-2.5 text-[12px] text-fg"
                            >
                              <span className="truncate">{n?.name ?? id}</span>
                              <button
                                type="button"
                                aria-label={t("移除")}
                                onClick={() =>
                                  patchSource({ nodeIds: (draft.source?.nodeIds ?? []).filter((x) => x !== id) })
                                }
                                className="shrink-0 rounded-full p-0.5 text-muted transition-colors hover:text-danger"
                              >
                                <Icon name="x" className="size-3" />
                              </button>
                            </span>
                          );
                        })}
                        <SearchPicker
                          mode="add"
                          ariaLabel={t("添加节点")}
                          popoverLabel={t("添加节点")}
                          trigger={
                            <>
                              <Icon name="plus" className="size-3" />
                              {t("添加节点")}
                            </>
                          }
                          triggerClassName={cn(smallBtnCls, smBtn)}
                          disabled={enabledNodes.filter((n) => !manualIDs.includes(n.id)).length === 0}
                          options={enabledNodes
                            .filter((n) => !manualIDs.includes(n.id))
                            .map((n) => ({
                              id: n.id,
                              name: n.name,
                              sub: `${n.server}:${n.port}`,
                              meta: (
                                <Badge tone="cyan" className="shrink-0 rounded-md">
                                  {protocolLabel(n.protocol)}
                                </Badge>
                              ),
                            }))}
                          onSelect={(id) => patchSource({ nodeIds: [...manualIDs, id] })}
                          searchPlaceholder={t("搜索节点…")}
                          emptyText={t("没有可添加的节点")}
                          width={340}
                        />
                      </div>
                      <p className="mt-1.5 text-[11px] leading-relaxed text-faint">
                        {t("选择「手动导入」可限定为未归入任何订阅的节点；手动补充的节点始终包含，不受筛选影响。")}
                      </p>
                    </div>
                  </div>
                </section>
              )}

              {/* Live preview */}
              <aside className="min-w-0 xl:sticky xl:top-[7.5rem] xl:self-start">
                <section className="card-surface min-w-0 rounded-[var(--radius-card)] border border-line bg-panel p-4 shadow-card">
                  <div className="mb-3 flex items-start gap-2">
                    <span className="grid size-7 shrink-0 place-items-center rounded-lg border border-cyan/25 bg-cyan/10 text-cyan">
                      <Icon name="globe" className="size-3.5" />
                    </span>
                    <div className="min-w-0 flex-1">
                      <div className="text-[13px] font-semibold text-fg">{t("成员预览")}</div>
                      <p className="mt-0.5 text-[11px] text-muted">{t("实时计算最终包含的启用节点。")}</p>
                    </div>
                    <Badge tone={preview.length === 0 ? "warn" : "ok"}>
                      {t("命中 {n} 个节点", { n: preview.length })}
                    </Badge>
                  </div>

                  {warnings.length > 0 && (
                    <div className="mb-3">
                      <Alert tone="warn">
                        {warnings.map((w, i) => (
                          <p key={i}>{w.message}</p>
                        ))}
                      </Alert>
                    </div>
                  )}

                  {kind === "fallback" && sourceIDs.length > 0 && (
                    <div className="mb-3 flex flex-wrap items-center gap-1.5 text-[12px] text-muted">
                      <span>{t("执行顺序：")}</span>
                      {sourceIDs.map((sid, i) => (
                        <span key={sid} className="inline-flex items-center gap-1.5">
                          {i > 0 && <Icon name="chevronRight" className="size-3 text-faint" />}
                          <span className="rounded-md border border-line bg-panel-2/60 px-2 py-0.5 text-fg">
                            {groupNameByID.get(sid) ?? sid}
                          </span>
                        </span>
                      ))}
                    </div>
                  )}

                  {preview.length === 0 ? (
                    <p className="rounded-xl border border-dashed border-line px-3 py-5 text-center text-[12px] leading-relaxed text-muted">
                      {kind === "fallback"
                        ? t("这些来源组目前都没有可用节点。请先为来源组添加节点或调整它们的来源。")
                        : t("当前没有匹配到任何启用的节点。调整包含规则，或先在「节点」页启用节点。")}
                    </p>
                  ) : (
                    <>
                      {preview.length > 8 && (
                        <div className="relative mb-2">
                          <Icon
                            name="search"
                            className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-faint"
                          />
                          <input
                            value={previewQuery}
                            onChange={(e) => setPreviewQuery(e.target.value)}
                            placeholder={t("在成员中搜索…")}
                            aria-label={t("在成员中搜索…")}
                            className={cn(inputCls, "h-8 py-0 pr-2 pl-8 text-[12px]")}
                          />
                        </div>
                      )}
                      {filteredPreview.length === 0 ? (
                        <p className="rounded-xl border border-dashed border-line px-3 py-4 text-center text-[12px] text-muted">
                          {t("没有匹配的节点")}
                        </p>
                      ) : (
                        <div className="max-h-[min(60vh,520px)] space-y-1 overflow-y-auto pr-1">
                          {filteredPreview.map((n) => (
                            <div
                              key={n.id}
                              className="flex items-center gap-2 rounded-lg border border-line bg-bg/30 px-2.5 py-1.5 text-[12px]"
                            >
                              <span className="min-w-0 flex-1 truncate text-fg">{n.name}</span>
                              <Badge tone="cyan" className="shrink-0 rounded-md">
                                {protocolLabel(n.protocol)}
                              </Badge>
                            </div>
                          ))}
                        </div>
                      )}
                    </>
                  )}
                </section>
              </aside>
            </div>
          </div>
        )}
      </div>

      {menu && (
        <ContextMenu
          x={menu.x}
          y={menu.y}
          actions={moreActions}
          onClose={() => setMenu(null)}
          ariaLabel={t("代理组操作")}
        />
      )}
    </div>
  );
}
