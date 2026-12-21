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
import { NodeList } from "../components/NodeList";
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

const EXCLUDE_PRESETS: { label: string; regex: string }[] = [
  { label: "订阅信息", regex: "过期|剩余流量|官网|到期|重置|套餐" },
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

function ManualNodePicker({
  addable,
  onAdd,
}: {
  addable: Node[];
  onAdd: (id: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const rootRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const onPointer = (e: MouseEvent | TouchEvent) => {
      if (rootRef.current && !rootRef.current.contains(e.target as globalThis.Node)) setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setOpen(false);
    };
    document.addEventListener("mousedown", onPointer);
    document.addEventListener("touchstart", onPointer);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onPointer);
      document.removeEventListener("touchstart", onPointer);
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);

  useEffect(() => {
    if (!open) setQuery("");
  }, [open]);

  useEffect(() => {
    if (open && addable.length === 0) setOpen(false);
  }, [addable.length, open]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return addable;
    return addable.filter((n) => n.name.toLowerCase().includes(q));
  }, [addable, query]);

  return (
    <div ref={rootRef} className="relative">
      <button
        type="button"
        disabled={addable.length === 0}
        aria-expanded={open}
        aria-haspopup="listbox"
        onClick={() => setOpen((o) => !o)}
        className={cn(smallBtnCls, smBtn)}
      >
        <Icon name={open ? "x" : "plus"} className="size-3" />
        {t("添加节点")}
      </button>
      {open && (
        <div className="absolute left-0 z-30 mt-1.5 w-[min(320px,calc(100vw-2rem))] overflow-hidden rounded-xl border border-line-strong bg-panel shadow-pop">
          <div className="border-b border-line p-2">
            <div className="relative">
              <Icon
                name="search"
                className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-faint"
              />
              <input
                autoFocus
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder={t("搜索节点…")}
                aria-label={t("搜索节点…")}
                className={cn(inputCls, "h-8 py-0 pr-2 pl-8 text-[12px]")}
              />
            </div>
          </div>
          <ul role="listbox" className="max-h-56 overflow-y-auto p-1">
            {filtered.length === 0 ? (
              <li className="px-2 py-3 text-center text-[12px] text-muted">{t("没有可添加的节点")}</li>
            ) : (
              filtered.map((n) => (
                <li key={n.id}>
                  <button
                    type="button"
                    onClick={() => onAdd(n.id)}
                    className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-left text-[12px] text-fg transition-colors hover:bg-panel-2"
                  >
                    <span className="min-w-0 flex-1 truncate">{n.name}</span>
                    <Badge tone="cyan" className="shrink-0 rounded-md">
                      {protocolLabel(n.protocol)}
                    </Badge>
                    <Icon name="plus" className="size-3.5 shrink-0 text-muted" />
                  </button>
                </li>
              ))
            )}
          </ul>
        </div>
      )}
    </div>
  );
}

export function Groups() {
  useT();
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
  const manualIDs = draft?.source?.nodeIds ?? [];
  const kind = draft ? kindOf(draft.mode) : "select";
  const subName = useMemo(() => new Map(subs.map((s) => [s.id, s.name])), [subs]);

  const filteredList = useMemo(() => {
    const q = listQuery.trim().toLowerCase();
    if (!q) return list;
    return list.filter((g) => {
      const k = kindOf(g.kind ?? g.mode);
      const meta = KIND_META[k];
      return (
        g.name.toLowerCase().includes(q) ||
        t(meta.label).toLowerCase().includes(q) ||
        k.includes(q)
      );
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
    if (dirty && !window.confirm(t("当前修改尚未保存，复制将使用已保存的版本。继续吗？"))) return;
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
  }, [dirty, loadList, openGroup, selectedID]);

  const restoreBuiltin = useCallback(async () => {
    if (!selectedID) return;
    if (!window.confirm(t("确定把内置代理组恢复为默认内容吗？你的修改将丢失。"))) return;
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
  }, [loadList, selectedID]);

  const deleteGroup = useCallback(async () => {
    if (!selectedID) return;
    if (!window.confirm(t("确定删除这个自定义代理组吗？此操作不可撤销。"))) return;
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
  }, [loadList, openGroup, selectedID]);

  const switchGroup = useCallback(
    async (id: string) => {
      if (id === selectedID && !isNew) return;
      if (dirty && !window.confirm(t("有尚未保存的修改，确定放弃并切换吗？"))) return;
      await openGroup(id);
    },
    [dirty, isNew, openGroup, selectedID],
  );

  const newGroup = useCallback(() => {
    if (dirty && !window.confirm(t("有尚未保存的修改，确定放弃并新建吗？"))) return;
    const names = new Set(list.map((g) => g.name));
    let name = t("新代理组");
    for (let n = 2; names.has(name); n++) name = t("新代理组 {n}", { n });
    const blank: Group = {
      id: "",
      name,
      mode: "select",
      source: { includeRegex: [] },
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
  }, [dirty, list]);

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

  return (
    <div className="mx-auto w-full max-w-6xl min-w-0 px-4 py-6 sm:px-8 sm:py-8">
      <PageHeader
        icon={<Icon name="layers" className="size-4" />}
        title={t("代理组")}
        subtitle={t("按节点筛选或引用其它组来构建出口，再决定组内如何选择节点。策略的规则和默认出口直接引用这里的代理组。")}
        actions={
          <button type="button" onClick={newGroup} className={primaryBtnCls}>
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

      <div className="grid grid-cols-[200px_minmax(0,1fr)] gap-3 sm:grid-cols-[230px_minmax(0,1fr)] sm:gap-4 lg:grid-cols-[260px_minmax(0,1fr)] xl:grid-cols-[280px_minmax(0,1fr)]">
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
          <div className="max-h-[calc(100dvh-16rem)] space-y-2 overflow-y-auto pr-1">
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
                      "relative w-full overflow-hidden rounded-[var(--radius-card)] border p-3 text-left shadow-card transition-[border-color,background-color] duration-150",
                      selected
                        ? "border-accent/50 bg-accent/[0.07]"
                        : "border-line bg-panel/80 hover:border-accent/30 hover:bg-panel",
                    )}
                  >
                    {selected && (
                      <span className="absolute top-3 bottom-3 left-0 w-[3px] rounded-r-full bg-accent shadow-[0_0_8px_var(--color-accent)]" />
                    )}
                    <div className="flex items-center gap-2">
                      <span className="min-w-0 truncate text-[13px] font-semibold text-fg">{g.name}</span>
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
            {t("代理组描述「出口用什么节点」；策略描述「什么流量走哪个出口」。内置组可以直接复制后改成自己的规则。")}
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
            <section className="sticky top-0 z-20 min-w-0 rounded-[var(--radius-card)] border border-line bg-panel/95 p-4 shadow-card backdrop-blur">
              <div className="flex flex-wrap items-center gap-2">
                <input
                  value={draft.name}
                  onChange={(e) => patch({ name: e.target.value })}
                  placeholder={t("代理组名称")}
                  aria-label={t("代理组名称")}
                  className={cn(inputCls, "h-9 min-w-0 flex-1 basis-48 text-[15px] font-semibold")}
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
              </div>
              <FieldErrors v={validation} field="name" />

              <div className="mt-3 flex flex-wrap items-center gap-2 border-t border-line pt-3">
                <button
                  type="button"
                  disabled={busy || isNew}
                  onClick={() => void copyGroup()}
                  className={cn(smallBtnCls, smBtn)}
                >
                  <Icon name="copy" className="size-3" />
                  {t("复制为新组")}
                </button>
                {canRestore && (
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => void restoreBuiltin()}
                    className={cn(smallBtnCls, smBtn)}
                  >
                    <Icon name="refresh" className="size-3" />
                    {t("恢复默认")}
                  </button>
                )}
                {selectedSummary && !selectedSummary.builtin && (
                  <button
                    type="button"
                    disabled={busy || usedBy.length > 0}
                    title={usedBy.length > 0 ? t("代理组正被引用，无法删除") : undefined}
                    onClick={() => void deleteGroup()}
                    className={cn(dangerBtnCls, smBtn)}
                  >
                    <Icon name="trash" className="size-3" />
                    {t("删除代理组")}
                  </button>
                )}
                <span className="ml-auto flex items-center gap-1.5 text-[11px] text-faint">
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
              {(strategyUsage.length > 0 || groupUsage.length > 0) && (
                <div className="mt-3 flex flex-wrap items-center gap-1.5 rounded-xl border border-line bg-panel-2/40 px-3 py-2 text-[12px] text-muted">
                  {strategyUsage.length > 0 && (
                    <>
                      <span>{t("被这些策略引用：")}</span>
                      {strategyUsage.map((u) => (
                        <Badge key={u.strategyId} tone={u.active ? "ok" : "neutral"} dot={u.active}>
                          {u.strategyName}
                        </Badge>
                      ))}
                    </>
                  )}
                  {groupUsage.length > 0 && (
                    <>
                      {strategyUsage.length > 0 && <span className="text-faint">|</span>}
                      <span>{t("被这些代理组引用：")}</span>
                      {groupUsage.map((u) => (
                        <Badge key={u.strategyId} tone="accent">
                          {u.strategyName}
                        </Badge>
                      ))}
                    </>
                  )}
                </div>
              )}
            </section>

            <section className="min-w-0 rounded-[var(--radius-card)] border border-line bg-panel/85 p-4 shadow-card backdrop-blur-sm">
              <div className="mb-3">
                <div className="text-[13px] font-semibold text-fg">{t("组内选路方式")}</div>
                <p className="mt-0.5 text-[11px] leading-relaxed text-muted">
                  {t("决定这个组如何从成员里选出一个出口。")}
                </p>
              </div>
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
                          source: k === "fallback" ? {} : { ...(g.source ?? {}), groupIds: k === "select" ? undefined : g.source?.groupIds },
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
                <div className="mt-4">
                  <div className="mb-1.5 flex flex-wrap items-center justify-between gap-2">
                    <span className="text-[12px] font-medium text-muted">{t("默认选中节点")}</span>
                    <span className="text-[11px] text-faint">{t("点击列表中的节点即可设为默认")}</span>
                  </div>
                  {preview.length > 0 ? (
                    <NodeList
                      className="max-w-xl"
                      value={draft.defaultNodeId ?? ""}
                      options={[
                        { id: "", name: t("组内第一个节点（默认）") },
                        ...preview.map((n) => ({
                          id: n.id,
                          name: n.name,
                          meta: (
                            <Badge tone="cyan" className="shrink-0 rounded-md">
                              {protocolLabel(n.protocol)}
                            </Badge>
                          ),
                        })),
                      ]}
                      onChange={(id) => patch({ defaultNodeId: id })}
                      ariaLabel={t("默认选中节点")}
                      maxHeightClassName="max-h-56"
                    />
                  ) : (
                    <p className="rounded-xl border border-dashed border-line px-3 py-3 text-[12px] text-muted">
                      {t("还没有可选的节点，先在下方添加节点来源。")}
                    </p>
                  )}
                  <p className="mt-1.5 text-[11px] leading-relaxed text-faint">
                    {t("默认选中节点在总览页、规则测试里都会作为这个组的初始出口。")}
                  </p>
                </div>
              )}

              {kind === "auto" && (
                <div className="mt-4 grid gap-3.5 rounded-xl border border-line bg-panel-2/30 p-3.5 sm:grid-cols-2">
                  <div className="min-w-0 sm:col-span-2">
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

            {kind === "fallback" ? (
              <section className="min-w-0 rounded-[var(--radius-card)] border border-line bg-panel/85 p-4 shadow-card backdrop-blur-sm">
                <div className="mb-3 flex items-center gap-2">
                  <span className="grid size-7 place-items-center rounded-lg border border-ok/25 bg-ok/10 text-ok">
                    <Icon name="shield" className="size-3.5" />
                  </span>
                  <div>
                    <div className="text-[13px] font-semibold text-fg">{t("来源组（按顺序）")}</div>
                    <p className="mt-0.5 text-[11px] leading-relaxed text-muted">
                      {t("从上到下依次尝试，流量使用第一个可用的来源组里的当前节点。来源组可以是手动选择或自动测优组。")}
                    </p>
                  </div>
                </div>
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
                          disabled={i === 0}
                          onClick={() =>
                            patchOptions({
                              sources: sourceIDs.map((x, j) =>
                                j === i ? (sourceIDs[i - 1] ?? x) : j === i - 1 ? (sourceIDs[i] ?? x) : x,
                              ),
                            })
                          }
                          className={cn(
                            "grid size-7 shrink-0 place-items-center rounded-lg text-muted transition-colors hover:bg-panel-2 hover:text-fg disabled:pointer-events-none disabled:opacity-30",
                          )}
                        >
                          <Icon name="arrowUp" className="size-3.5" />
                        </button>
                        <button
                          type="button"
                          aria-label={t("下移")}
                          disabled={i === sourceIDs.length - 1}
                          onClick={() =>
                            patchOptions({
                              sources: sourceIDs.map((x, j) =>
                                j === i ? (sourceIDs[i + 1] ?? x) : j === i + 1 ? (sourceIDs[i] ?? x) : x,
                              ),
                            })
                          }
                          className={cn(
                            "grid size-7 shrink-0 place-items-center rounded-lg text-muted transition-colors hover:bg-panel-2 hover:text-fg disabled:pointer-events-none disabled:opacity-30",
                          )}
                        >
                          <Icon name="arrowDown" className="size-3.5" />
                        </button>
                        <IconButton
                          icon="x"
                          label={t("移除")}
                          size="sm"
                          tone="danger"
                          onClick={() =>
                            patchOptions({ sources: sourceIDs.filter((x, j) => j !== i) })
                          }
                        />
                      </div>
                    );
                  })}
                </div>
                <FieldErrors v={validation} field="options.sources" />
                <div className="mt-2.5">
                  <SourcePicker
                    candidates={list.filter(
                      (g) =>
                        g.id !== draft.id &&
                        !sourceIDs.includes(g.id) &&
                        (g.kind ?? kindOf(g.mode)) !== "fallback",
                    )}
                    onAdd={(id) => patchOptions({ sources: [...sourceIDs, id] })}
                    addLabel={t("添加来源组")}
                  />
                </div>
                <p className="mt-2 flex items-start gap-1.5 text-[11px] leading-relaxed text-faint">
                  <Icon name="info" className="mt-0.5 size-3.5 shrink-0" />
                  {t("被引用的组不能再引用本组（保存时会校验循环引用）。")}
                </p>
              </section>
            ) : (
              <section className="min-w-0 rounded-[var(--radius-card)] border border-line bg-panel/85 p-4 shadow-card backdrop-blur-sm">
                <div className="mb-3 flex items-center gap-2">
                  <span className="grid size-7 place-items-center rounded-lg border border-accent/25 bg-accent/10 text-accent">
                    <Icon name="search" className="size-3.5" />
                  </span>
                  <div>
                    <div className="text-[13px] font-semibold text-fg">{t("节点来源")}</div>
                    <p className="mt-0.5 text-[11px] leading-relaxed text-muted">
                      {t("可以用正则、订阅、协议筛选节点，也可以引用其它代理组；这些来源的结果会合并去重。")}
                    </p>
                  </div>
                </div>

                <div className="grid gap-4 sm:grid-cols-2">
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
                  <div className="min-w-0">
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
                </div>

                {subs.length > 0 && (
                  <div className="mt-4">
                    <FormLabel>{t("限定订阅（不选表示全部）")}</FormLabel>
                    <div className="flex flex-wrap gap-1.5">
                      {subs.map((s) => {
                        const on = (draft.source?.subscriptionIds ?? []).includes(s.id);
                        return (
                          <button
                            key={s.id}
                            type="button"
                            aria-pressed={on}
                            onClick={() =>
                              patchSource({ subscriptionIds: toggleIn(draft.source?.subscriptionIds ?? [], s.id) })
                            }
                            className={cn(
                              "rounded-full border px-2.5 py-1 text-[12px] transition-colors",
                              on
                                ? "border-accent/50 bg-accent/10 text-accent"
                                : "border-line-strong bg-panel-2/50 text-muted hover:text-fg",
                            )}
                          >
                            {s.name}
                          </button>
                        );
                      })}
                    </div>
                  </div>
                )}

                <div className="mt-4">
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

                <div className="mt-4">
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
                    <SourcePicker
                      candidates={list.filter(
                        (g) =>
                          g.id !== draft.id &&
                          !nodeRefIDs.includes(g.id) &&
                          kindOf(g.kind ?? g.mode) !== "fallback",
                      )}
                      onAdd={(id) => patchSource({ groupIds: [...nodeRefIDs, id] })}
                      addLabel={t("引用代理组")}
                    />
                  </div>
                  <FieldErrors v={validation} field="source.groupIds" />
                  <p className="mt-1.5 text-[11px] leading-relaxed text-faint">
                    {t("引用组的成员会加入本组；被引用的组不能再引用本组，否则会校验为循环引用。")}
                  </p>
                </div>

                <div className="mt-4">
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
                    <ManualNodePicker
                      addable={enabledNodes.filter((n) => !manualIDs.includes(n.id))}
                      onAdd={(id) => patchSource({ nodeIds: [...manualIDs, id] })}
                    />
                  </div>
                  <p className="mt-1.5 text-[11px] leading-relaxed text-faint">
                    {t("手动补充的节点不受正则、订阅和协议筛选影响。")}
                  </p>
                </div>
              </section>
            )}

            <section className="min-w-0 rounded-[var(--radius-card)] border border-line bg-panel/85 p-4 shadow-card backdrop-blur-sm">
              <div className="mb-3 flex flex-wrap items-center gap-2">
                <span className="grid size-7 place-items-center rounded-lg border border-cyan/25 bg-cyan/10 text-cyan">
                  <Icon name="globe" className="size-3.5" />
                </span>
                <div className="min-w-0 flex-1">
                  <div className="text-[13px] font-semibold text-fg">{t("成员预览")}</div>
                  <p className="mt-0.5 text-[11px] text-muted">
                    {t("实时计算这个组最终包含的启用节点。")}
                  </p>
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
                    <div className="max-h-72 space-y-1 overflow-y-auto pr-1">
                      {filteredPreview.map((n) => (
                        <div
                          key={n.id}
                          className="flex items-center gap-2.5 rounded-lg border border-line bg-bg/30 px-3 py-1.5 text-[12px]"
                        >
                          <span className="min-w-0 flex-1 truncate font-medium text-fg">{n.name}</span>
                          <Badge tone="cyan" className="shrink-0 rounded-md">
                            {protocolLabel(n.protocol)}
                          </Badge>
                          <span className="hidden shrink-0 font-mono text-[11px] text-faint sm:inline">
                            {n.server}:{n.port}
                          </span>
                          {n.subscriptionId && subName.get(n.subscriptionId) && (
                            <span className="hidden max-w-28 shrink-0 truncate text-[11px] text-muted md:inline">
                              {subName.get(n.subscriptionId)}
                            </span>
                          )}
                        </div>
                      ))}
                    </div>
                  )}
                </>
              )}
            </section>
          </div>
        )}
      </div>
    </div>
  );
}

function SourcePicker({
  candidates,
  onAdd,
  addLabel,
}: {
  candidates: GroupSummary[];
  onAdd: (id: string) => void;
  addLabel: string;
}) {
  const [query, setQuery] = useState("");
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
  const filtered = candidates.filter((g) => g.name.toLowerCase().includes(query.trim().toLowerCase()));
  return (
    <div ref={ref} className="relative inline-block">
      <button
        type="button"
        disabled={candidates.length === 0}
        aria-expanded={open}
        aria-haspopup="listbox"
        onClick={() => {
          setOpen((o) => !o);
          setQuery("");
        }}
        className={cn(smallBtnCls, smBtn)}
      >
        <Icon name={open ? "x" : "plus"} className="size-3" />
        {addLabel}
      </button>
      {open && (
        <div className="absolute left-0 z-30 mt-1.5 w-[min(300px,calc(100vw-2rem))] overflow-hidden rounded-xl border border-line-strong bg-panel shadow-pop">
          <div className="border-b border-line p-2">
            <div className="relative">
              <Icon
                name="search"
                className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-faint"
              />
              <input
                autoFocus
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder={t("搜索代理组…")}
                className={cn(inputCls, "h-8 py-0 pr-2 pl-8 text-[12px]")}
              />
            </div>
          </div>
          <ul role="listbox" className="max-h-56 overflow-y-auto p-1">
            {filtered.length === 0 ? (
              <li className="px-2 py-3 text-center text-[12px] text-muted">{t("没有可添加的代理组")}</li>
            ) : (
              filtered.map((g) => (
                <li key={g.id}>
                  <button
                    type="button"
                    onClick={() => onAdd(g.id)}
                    className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-left text-[12px] text-fg transition-colors hover:bg-panel-2"
                  >
                    <span className="min-w-0 flex-1 truncate">{g.name}</span>
                    <Badge tone={KIND_TONES[kindOf(g.kind ?? g.mode)]} className="shrink-0 rounded-md">
                      {t(KIND_META[kindOf(g.kind ?? g.mode)].label)}
                    </Badge>
                    <Icon name="plus" className="size-3.5 shrink-0 text-muted" />
                  </button>
                </li>
              ))
            )}
          </ul>
        </div>
      )}
    </div>
  );
}
