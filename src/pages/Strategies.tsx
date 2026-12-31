import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  GroupsService,
  StrategiesService,
  type GroupSummary,
  type Match,
  type Rule,
  type Strategy,
  type StrategyDetail,
  type StrategySummary,
  type Validation,
} from "../mygo";
import { PageHeader } from "../components/Card";
import { ActionEditor, MatchEditor, dangerBtnCls, inputCls, primaryBtnCls, smallBtnCls } from "../components/RuleEditors";
import { RuleTestPanel, insertRuleAt, type AddRulePayload } from "../components/RuleTestPanel";
import { RuleTemplateDrawer } from "../components/RuleTemplateDrawer";
import { ContextMenu, type MenuAction } from "../components/ContextMenu";
import { useConfirm } from "../components/Confirm";
import { Icon } from "../components/Icon";
import { Toggle } from "../components/Toggle";
import {
  Alert,
  Badge,
  IconButton,
  Select,
  Spinner,
  cn,
  iconBtnCls,
  smBtn,
  type Tone,
} from "../components/ui";
import { errorMessage } from "../lib/format";
import { actionLabel, describeMatch, describeRule, emptyMatch, localID, type GroupRef } from "../lib/strategy";
import { useRuleSetNames } from "../lib/ruleSetNames";
import { t, useT } from "../lib/i18n";

function errorPathsFor(v: Validation | null, section: string, index: number): Set<string> {
  const out = new Set<string>();
  if (!v) return out;
  for (const e of v.errors) {
    if (e.section === section && e.index === index && e.field) out.add(e.field);
  }
  return out;
}

function actionTone(type: string): Tone {
  if (type === "proxy") return "accent";
  if (type === "reject") return "danger";
  return "neutral";
}

// ---------- Rule editor ----------

function RuleCard({
  rule,
  index,
  total,
  groups,
  ruleSetNames,
  expanded,
  onToggleExpand,
  onChange,
  onRemove,
  onDuplicate,
  onMove,
  onDragStart,
  onDragEnd,
  onDrop,
  dragging,
  dragActive,
  errors,
}: {
  rule: Rule;
  index: number;
  total: number;
  groups: GroupRef[];
  ruleSetNames: Record<string, string>;
  expanded: boolean;
  onToggleExpand: () => void;
  onChange: (r: Rule) => void;
  onRemove: () => void;
  onDuplicate: () => void;
  onMove: (dir: -1 | 1) => void;
  onDragStart: () => void;
  onDragEnd: () => void;
  onDrop: (position: "before" | "after") => void;
  dragging: boolean;
  dragActive: boolean;
  errors: ReturnType<typeof errorPathsFor>;
}) {
  const [dropPos, setDropPos] = useState<"before" | "after" | null>(null);
  const [menu, setMenu] = useState<{ x: number; y: number } | null>(null);

  // Clear any stale insertion indicator once a drag ends anywhere.
  useEffect(() => {
    if (!dragActive) setDropPos(null);
  }, [dragActive]);

  const dropSide = (e: React.DragEvent<HTMLDivElement>): "before" | "after" => {
    const rect = e.currentTarget.getBoundingClientRect();
    return e.clientY < rect.top + rect.height / 2 ? "before" : "after";
  };

  const actions: MenuAction[] = [
    {
      id: "duplicate",
      label: t("复制规则"),
      icon: <Icon name="copy" className="size-3.5 text-muted" />,
      onSelect: onDuplicate,
    },
    {
      id: "up",
      label: t("上移"),
      icon: <Icon name="arrowUp" className="size-3.5 text-muted" />,
      disabled: index === 0,
      dividerBefore: true,
      onSelect: () => onMove(-1),
    },
    {
      id: "down",
      label: t("下移"),
      icon: <Icon name="arrowDown" className="size-3.5 text-muted" />,
      disabled: index === total - 1,
      onSelect: () => onMove(1),
    },
    {
      id: "remove",
      label: t("删除规则"),
      icon: <Icon name="trash" className="size-3.5" />,
      danger: true,
      dividerBefore: true,
      onSelect: onRemove,
    },
  ];

  return (
    <div
      id={`rule-card-${index}`}
      onDragOver={(e) => {
        if (dragging) return;
        e.preventDefault();
        e.dataTransfer.dropEffect = "move";
        setDropPos(dropSide(e));
      }}
      onDragLeave={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as globalThis.Node | null)) setDropPos(null);
      }}
      onDrop={(e) => {
        if (dragging) return;
        e.preventDefault();
        const pos = dropPos ?? dropSide(e);
        setDropPos(null);
        onDrop(pos);
      }}
      className={cn(
        "relative scroll-mt-28 transition-[background-color,opacity]",
        dragging && "opacity-45",
        errors.size > 0
          ? "bg-danger/[0.04]"
          : expanded
            ? "bg-panel-2/30"
            : "bg-panel hover:bg-panel-2/40",
      )}
    >
      {dropPos && (
        <div
          aria-hidden="true"
          className={cn(
            "pointer-events-none absolute right-0 left-0 z-10 h-[3px] bg-accent shadow-[0_0_0_3px_color-mix(in_srgb,var(--color-accent)_22%,transparent)]",
            dropPos === "before" ? "top-0" : "bottom-0",
          )}
        >
          <span className="absolute top-1/2 left-2 size-2.5 -translate-y-1/2 rounded-full border-2 border-bg bg-accent" />
        </div>
      )}
      <div
        className="flex items-center gap-1 px-3 py-2"
        onContextMenu={(e) => {
          e.preventDefault();
          e.stopPropagation();
          setMenu({ x: e.clientX, y: e.clientY });
        }}
      >
        <span
          draggable
          onDragStart={(e) => {
            e.dataTransfer.effectAllowed = "move";
            e.dataTransfer.setData("text/plain", String(index));
            onDragStart();
          }}
          onDragEnd={onDragEnd}
          title={t("拖动调整顺序：放到目标规则的上沿或下沿")}
          aria-label={t("拖动调整顺序")}
          className="inline-flex shrink-0 cursor-grab touch-none items-center rounded-md px-1.5 py-1.5 text-muted transition-colors select-none hover:bg-panel-2 hover:text-fg active:cursor-grabbing"
        >
          <Icon name="grip" className="size-4" />
        </span>
        <span
          className={cn(
            "grid size-6 shrink-0 place-items-center rounded-md font-mono text-[10px] font-semibold",
            errors.size > 0
              ? "border border-danger/35 bg-danger/10 text-danger"
              : rule.enabled
                ? "border border-accent/25 bg-accent/10 text-accent"
                : "bg-panel-2 text-faint",
          )}
        >
          {index + 1}
        </span>
        <Toggle
          size="sm"
          checked={rule.enabled}
          onChange={() => onChange({ ...rule, enabled: !rule.enabled })}
          label={t("启用 / 停用")}
        />
        <button
          type="button"
          onClick={onToggleExpand}
          className="min-w-0 flex-1 rounded-md px-2 py-1 text-left text-[13px] outline-none focus-visible:ring-2 focus-visible:ring-accent/60"
          title={describeMatch(rule.match, 0, ruleSetNames)}
        >
          <span className={cn("block truncate", rule.enabled ? "text-fg" : "text-muted line-through")}>
            {describeMatch(rule.match, 0, ruleSetNames)}
          </span>
        </button>
        <Badge tone={actionTone(rule.action.type)} className="hidden shrink-0 rounded-md sm:inline-flex">
          {actionLabel(rule.action, groups)}
        </Badge>
        <button
          type="button"
          onClick={onToggleExpand}
          aria-label={expanded ? t("收起") : t("编辑")}
          aria-expanded={expanded}
          title={expanded ? t("收起") : t("编辑")}
          className={cn(iconBtnCls, "size-7")}
        >
          <Icon
            name="chevronDown"
            className={cn("size-4 transition-transform duration-150", expanded && "rotate-180")}
          />
        </button>
        <IconButton
          icon="more"
          label={t("更多操作")}
          size="sm"
          onClick={(e) => {
            const r = e.currentTarget.getBoundingClientRect();
            setMenu({ x: r.right - 176, y: r.bottom + 4 });
          }}
        />
      </div>
      {expanded && (
        <div className="space-y-3.5 border-t border-line px-4 py-4">
          <MatchEditor match={rule.match} onChange={(m) => onChange({ ...rule, match: m })} depth={0} />
          {errors.size > 0 && (
            <div className="flex flex-wrap gap-1.5">
              {[...errors].map((p) => (
                <span key={p} className="rounded-md border border-danger/25 bg-danger/10 px-1.5 py-0.5 font-mono text-[11px] text-danger">
                  {p}
                </span>
              ))}
            </div>
          )}
          <div className="border-t border-line pt-3.5">
            <ActionEditor
              action={rule.action}
              groups={groups}
              allowReject
              onChange={(a) => onChange({ ...rule, action: a })}
            />
          </div>
        </div>
      )}
      {menu && (
        <ContextMenu
          x={menu.x}
          y={menu.y}
          actions={actions}
          header={{ title: `${index + 1}. ${describeMatch(rule.match, 0, ruleSetNames)}` }}
          onClose={() => setMenu(null)}
          ariaLabel={t("规则操作")}
        />
      )}
    </div>
  );
}

// ---------- Page ----------

export function Strategies({ onNavigate }: { onNavigate?: (page: "groups") => void }) {  const ruleSetNames = useRuleSetNames();

  useT();
  const confirm = useConfirm();
  const [list, setList] = useState<StrategySummary[]>([]);
  const [groups, setGroups] = useState<GroupSummary[]>([]);
  const [selectedID, setSelectedID] = useState<string>("");
  const [loaded, setLoaded] = useState<Strategy | null>(null);
  const [detail, setDetail] = useState<StrategyDetail | null>(null);
  const [draft, setDraft] = useState<Strategy | null>(null);
  const [templateOpen, setTemplateOpen] = useState(false);
  const [validation, setValidation] = useState<Validation | null>(null);
  const [expandedRule, setExpandedRule] = useState<string | null>(null);
  const [showErrors, setShowErrors] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [dragRuleIndex, setDragRuleIndex] = useState<number | null>(null);
  const [ruleQuery, setRuleQuery] = useState("");
  const [ruleAction, setRuleAction] = useState("all");
  const [menu, setMenu] = useState<{ x: number; y: number } | null>(null);
  const validateSeq = useRef(0);

  const dirty = useMemo(
    () => !!draft && !!loaded && JSON.stringify(draft) !== JSON.stringify(loaded),
    [draft, loaded],
  );

  const loadList = useCallback(async () => {
    const l = await StrategiesService.list();
    setList(l);
    return l;
  }, []);

  const openStrategy = useCallback(async (id: string) => {
    setError(null);
    setNotice(null);
    setShowErrors(false);
    setExpandedRule(null);
    setRuleQuery("");
    setRuleAction("all");
    try {
      const d = await StrategiesService.get(id);
      setSelectedID(id);
      setDetail(d);
      setLoaded(d.strategy);
      setDraft(d.strategy);
      setValidation(d.validation);
    } catch (e) {
      setError(errorMessage(e));
    }
  }, []);

  useEffect(() => {
    (async () => {
      try {
        const [l, gs] = await Promise.all([loadList(), GroupsService.list()]);
        setGroups(gs);
        const initial = l.find((s) => s.active) ?? l[0];
        if (initial) await openStrategy(initial.id);
      } catch (e) {
        setError(errorMessage(e));
      }
    })();
  }, [loadList, openStrategy]);

  // Debounced live validation (recomputes group previews while editing).
  useEffect(() => {
    if (!draft) return;
    const seq = ++validateSeq.current;
    const timer = setTimeout(() => {
      StrategiesService.validate(draft)
        .then((v) => {
          if (seq === validateSeq.current) setValidation(v);
        })
        .catch(() => {});
    }, 300);
    return () => clearTimeout(timer);
  }, [draft]);

  const updateDraft = useCallback((updater: (s: Strategy) => Strategy) => {
    setDraft((prev) => (prev ? updater(prev) : prev));
    setNotice(null);
  }, []);

  const groupedErrors = useMemo(() => {
    const rules = new Map<number, Set<string>>();
    if (validation && showErrors) {
      for (const e of validation.errors) {
        if (e.section === "rule" && e.index >= 0) {
          const set = rules.get(e.index) ?? new Set<string>();
          if (e.field) set.add(e.field);
          rules.set(e.index, set);
        }
      }
    }
    return rules;
  }, [validation, showErrors]);

  const save = useCallback(
    async (override?: Strategy): Promise<StrategyDetail | null> => {
      const target = override ?? draft;
      if (!target) return null;
      setBusy(true);
      setError(null);
      setNotice(null);
      try {
        const res = await StrategiesService.save(target);
        setValidation(res.detail.validation);
        if (!res.ok) {
          setDetail(res.detail);
          setDraft(res.detail.strategy);
          setShowErrors(true);
          setError(res.error ?? t("保存失败，请根据提示修改"));
          return null;
        }
        setDetail(res.detail);
        setLoaded(res.detail.strategy);
        setDraft(res.detail.strategy);
        setShowErrors(false);
        setNotice(override ? t("已添加规则并保存") : t("已保存"));
        await loadList();
        return res.detail;
      } catch (e) {
        setError(errorMessage(e));
        return null;
      } finally {
        setBusy(false);
      }
    },
    [draft, loadList],
  );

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

  const activate = useCallback(async () => {
    if (!selectedID) return;
    if (dirty) {
      const saved = await save();
      if (!saved) return;
    }
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      await StrategiesService.setActive(selectedID);
      setNotice(t("已设为当前路由策略"));
      await loadList();
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  }, [dirty, loadList, save, selectedID]);

  const copyStrategy = useCallback(async () => {
    if (!selectedID) return;
    if (
      dirty &&
      !(await confirm({
        title: t("复制路由策略"),
        message: t("当前修改尚未保存，复制将使用已保存的版本。继续吗？"),
        confirmLabel: t("继续复制"),
      }))
    )
      return;
    setBusy(true);
    setError(null);
    try {
      const d = await StrategiesService.copy(selectedID);
      await loadList();
      await openStrategy(d.strategy.id);
      setNotice(t("已复制为「{name}」", { name: d.strategy.name }));
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  }, [confirm, dirty, loadList, openStrategy, selectedID]);

  const restoreBuiltin = useCallback(async () => {
    if (!selectedID) return;
    if (
      !(await confirm({
        title: t("恢复默认"),
        message: t("确定把内置路由策略恢复为默认内容吗？你的修改将丢失。"),
        confirmLabel: t("恢复默认"),
        danger: true,
      }))
    )
      return;
    setBusy(true);
    setError(null);
    try {
      const d = await StrategiesService.restoreBuiltin(selectedID);
      setDetail(d);
      setLoaded(d.strategy);
      setDraft(d.strategy);
      setValidation(d.validation);
      setShowErrors(false);
      setNotice(t("已恢复默认"));
      await loadList();
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  }, [confirm, loadList, selectedID]);

  const deleteStrategy = useCallback(async () => {
    if (!selectedID) return;
    if (
      !(await confirm({
        title: t("删除路由策略"),
        message: t("确定删除这个自定义路由策略吗？此操作不可撤销。"),
        confirmLabel: t("删除"),
        danger: true,
      }))
    )
      return;
    setBusy(true);
    setError(null);
    try {
      await StrategiesService.delete(selectedID);
      const l = await loadList();
      const next = l.find((s) => s.active) ?? l[0];
      if (next) await openStrategy(next.id);
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  }, [confirm, loadList, openStrategy, selectedID]);

  const switchStrategy = useCallback(
    async (id: string) => {
      if (id === selectedID) return;
      if (
        dirty &&
        !(await confirm({
          title: t("切换路由策略"),
          message: t("有尚未保存的修改，确定放弃并切换吗？"),
          confirmLabel: t("放弃并切换"),
          danger: true,
        }))
      )
        return;
      await openStrategy(id);
    },
    [confirm, dirty, openStrategy, selectedID],
  );

  const addRuleFromTest = useCallback(
    async (payload: AddRulePayload): Promise<string | null> => {
      if (!draft || !selectedID) return t("当前没有打开的路由策略");
      if (payload.copyBuiltin) {
        try {
          setBusy(true);
          setError(null);
          setNotice(null);
          const cp = await StrategiesService.copy(selectedID);
          const base: Strategy = {
            ...draft,
            id: cp.strategy.id,
            name: cp.strategy.name,
            builtin: false,
            basedOn: cp.strategy.basedOn || selectedID,
          };
          const next = insertRuleAt(base, payload.rule, payload.position, payload.hitRuleIndex);
          const res = await StrategiesService.save(next);
          if (!res.ok) {
            await StrategiesService.delete(cp.strategy.id).catch(() => {});
            return res.error ?? t("保存失败，请检查路由策略内容");
          }
          await loadList();
          await openStrategy(cp.strategy.id);
          setNotice(t("已复制为「{name}」并添加规则", { name: cp.strategy.name }));
          return null;
        } catch (e) {
          return errorMessage(e);
        } finally {
          setBusy(false);
        }
      }
      const next = insertRuleAt(draft, payload.rule, payload.position, payload.hitRuleIndex);
      setDraft(next);
      const saved = await save(next);
      if (!saved) return t("保存失败，请先修正草稿中的问题（已定位到编辑器）");
      return null;
    },
    [draft, loadList, openStrategy, save, selectedID],
  );

  const focusError = useCallback(
    (e: Validation["errors"][number]) => {
      if (e.section === "group") {
        onNavigate?.("groups");
      } else if (e.section === "rule") {
        if (e.itemId) setExpandedRule(e.itemId);
        if (e.index >= 0) {
          requestAnimationFrame(() => {
            document.getElementById(`rule-card-${e.index}`)?.scrollIntoView({ behavior: "smooth", block: "center" });
          });
        }
      } else if (e.section === "final") {
        requestAnimationFrame(() => {
          document.getElementById("final-card")?.scrollIntoView({ behavior: "smooth", block: "center" });
        });
      }
    },
    [onNavigate],
  );

  // Rule operations
  const setRule = (index: number, r: Rule) =>
    updateDraft((s) => ({ ...s, rules: s.rules.map((x, i) => (i === index ? r : x)) }));
  const removeRule = (index: number) => updateDraft((s) => ({ ...s, rules: s.rules.filter((_, i) => i !== index) }));
  const duplicateRule = (index: number) =>
    updateDraft((s) => {
      const src = s.rules[index];
      if (!src) return s;
      const copy: Rule = { ...src, id: localID("r"), match: JSON.parse(JSON.stringify(src.match)) as Match };
      return { ...s, rules: [...s.rules.slice(0, index + 1), copy, ...s.rules.slice(index + 1)] };
    });
  const moveRule = (index: number, dir: -1 | 1) =>
    updateDraft((s) => {
      const target = index + dir;
      if (target < 0 || target >= s.rules.length) return s;
      const rules = [...s.rules];
      const [item] = rules.splice(index, 1);
      if (!item) return s;
      rules.splice(target, 0, item);
      return { ...s, rules };
    });
  const dropRule = (targetIndex: number, position: "before" | "after") =>
    updateDraft((s) => {
      if (dragRuleIndex === null || dragRuleIndex === targetIndex) return s;
      const from = dragRuleIndex;
      let insertAt = position === "before" ? targetIndex : targetIndex + 1;
      const rules = [...s.rules];
      const [item] = rules.splice(from, 1);
      if (!item) return s;
      if (insertAt > from) insertAt -= 1;
      if (insertAt === from) return s;
      rules.splice(insertAt, 0, item);
      return { ...s, rules };
    });
  const addRule = () =>
    updateDraft((s) => {
      const id = localID("r");
      setExpandedRule(id);
      const defaultGroup = groups.find((g) => g.mode === "select")?.id ?? groups[0]?.id ?? "";
      return {
        ...s,
        rules: [
          {
            id,
            enabled: true,
            match: emptyMatch("domain_suffix"),
            action: defaultGroup ? { type: "proxy", groupId: defaultGroup } : { type: "direct" },
          },
          ...s.rules,
        ],
      };
    });

  const selectedSummary = list.find((s) => s.id === selectedID);
  const canRestore = !!selectedSummary?.builtin && !!selectedSummary?.edited;

  const visibleRules = useMemo(() => {
    if (!draft) return [];
    const q = ruleQuery.trim().toLowerCase();
    return draft.rules
      .map((rule, index) => ({ rule, index }))
      .filter(({ rule }) => {
        if (ruleAction !== "all" && rule.action.type !== ruleAction) return false;
        if (!q) return true;
        return describeRule(rule, groups, ruleSetNames).toLowerCase().includes(q);
      });
  }, [draft, groups, ruleQuery, ruleAction, ruleSetNames]);

  const moreActions: MenuAction[] = [];
  if (!dirty) {
    // Menu stays available even with unsaved edits; actions confirm themselves.
  }
  moreActions.push({
    id: "copy",
    label: t("复制为新路由策略"),
    icon: <Icon name="copy" className="size-3.5 text-muted" />,
    disabled: busy,
    onSelect: () => void copyStrategy(),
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
      label: t("删除路由策略"),
      icon: <Icon name="trash" className="size-3.5" />,
      danger: true,
      disabled: busy,
      dividerBefore: true,
      onSelect: () => void deleteStrategy(),
    });
  }

  return (
    <div className="mx-auto w-full max-w-7xl min-w-0 px-4 py-6 sm:px-8 sm:py-8">
      <PageHeader
        icon={<Icon name="route" className="size-4" />}
        title={t("路由策略")}
        subtitle={t("路由策略决定流量走哪个出口：规则从上到下匹配，命中的第一条决定去向；没命中就走默认出口。")}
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
        {/* Strategy list */}
        <aside className="space-y-1.5 lg:sticky lg:top-6 lg:self-start">
          <div className="flex items-center justify-between gap-2 px-1 pb-1">
            <span className="text-[12px] font-medium text-muted">
              {t("路由策略库")}
              <span className="ml-1.5 font-mono text-[11px] font-normal text-faint tabular-nums">{list.length}</span>
            </span>
            <button
              type="button"
              disabled={busy || !selectedID}
              onClick={() => void copyStrategy()}
              title={t("复制为新路由策略")}
              className={smallBtnCls + " " + smBtn}
            >
              <Icon name="copy" className="size-3" />
              {t("复制")}
            </button>
          </div>
          {list.map((s) => {
            const selected = s.id === selectedID;
            return (
              <button
                key={s.id}
                type="button"
                onClick={() => void switchStrategy(s.id)}
                aria-current={selected ? "true" : undefined}
                className={cn(
                  "relative w-full overflow-hidden rounded-xl border p-3 text-left transition-[border-color,background-color] duration-150 outline-none focus-visible:ring-2 focus-visible:ring-accent/60",
                  selected
                    ? "border-accent/50 bg-accent/[0.07]"
                    : "border-line bg-panel hover:border-accent/30 hover:bg-panel-2/50",
                )}
              >
                {selected && (
                  <span className="absolute top-2.5 bottom-2.5 left-0 w-[3px] rounded-r-full bg-accent" />
                )}
                <div className="flex items-center gap-2">
                  <span className="truncate text-[13px] font-medium text-fg">{s.name}</span>
                  {s.active && (
                    <Badge tone="ok" dot>
                      {t("当前")}
                    </Badge>
                  )}
                  <span className="ml-auto shrink-0 rounded-md border border-line bg-panel-2/70 px-1.5 py-0.5 text-[10px] text-muted">
                    {s.builtin ? (s.edited ? t("内置·已修改") : t("内置")) : t("自定义")}
                  </span>
                </div>
                {s.description && (
                  <p className="mt-1 line-clamp-2 text-[12px] leading-relaxed text-muted">{s.description}</p>
                )}
                <p className="mt-1.5 text-[11px] text-faint">
                  {t("引用 {groups} 个代理组 · {rules} 条规则", { groups: s.groupCount, rules: s.ruleCount })}
                </p>
                {selected && dirty && (
                  <p className="mt-1 flex items-center gap-1 text-[11px] text-warn">
                    <span className="size-1.5 rounded-full bg-warn" />
                    {t("有未保存的修改")}
                  </p>
                )}
              </button>
            );
          })}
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
                  onChange={(e) => updateDraft((s) => ({ ...s, name: e.target.value }))}
                  placeholder={t("路由策略名称")}
                  aria-label={t("路由策略名称")}
                  className={cn(inputCls, "h-8 min-w-0 flex-1 basis-48 py-0 text-[14px] font-semibold sm:max-w-72")}
                />
                {detail?.active && (
                  <Badge tone="ok" dot>
                    {t("当前生效")}
                  </Badge>
                )}
                {selectedSummary?.builtin ? (
                  <Badge>
                    {t("内置路由策略")}
                    {detail?.edited ? t("（已修改）") : ""}
                  </Badge>
                ) : (
                  <Badge>{t("自定义路由策略")}</Badge>
                )}
                <div className="ml-auto flex flex-wrap items-center gap-2">
                  {dirty && (
                    <span className="flex items-center gap-1.5 text-[12px] text-warn">
                      <span className="size-1.5 rounded-full bg-warn" />
                      {t("未保存")}
                    </span>
                  )}
                  {!detail?.active && (
                    <button type="button" disabled={busy} onClick={() => void activate()} className={smallBtnCls}>
                      <Icon name="zap" className="size-3.5" />
                      {dirty ? t("保存并激活") : t("激活")}
                    </button>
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
              <input
                value={draft.description ?? ""}
                onChange={(e) => updateDraft((s) => ({ ...s, description: e.target.value }))}
                placeholder={t("一句话说明这个路由策略做什么（可选）")}
                aria-label={t("路由策略说明")}
                className={cn(inputCls, "mt-2.5 text-[12px]")}
              />
              {validation && !validation.valid && !showErrors && (
                <p className="mt-2 flex items-center gap-1.5 text-[12px] text-warn">
                  <Icon name="alert" className="size-3.5 shrink-0" />
                  {t("草稿有 {n} 处问题，保存时会逐项定位。", { n: validation.errors.length })}
                </p>
              )}
            </section>

            {showErrors && validation && !validation.valid && (
              <section className="rounded-[var(--radius-card)] border border-danger/40 bg-danger/[0.05] p-4">
                <div className="flex items-center gap-2 text-[13px] font-semibold text-danger">
                  <Icon name="alert" className="size-4" />
                  {t("有 {n} 处需要修改：", { n: validation.errors.length })}
                </div>
                <ul className="mt-2 space-y-1">
                  {validation.errors.map((e, i) => (
                    <li key={i}>
                      <button
                        type="button"
                        onClick={() => focusError(e)}
                        className="text-left text-[12px] text-danger hover:underline"
                      >
                        <span className="text-muted">
                          {e.section === "group"
                            ? t("代理组：")
                            : e.section === "rule"
                              ? t("规则 {n}：", { n: e.index + 1 })
                              : e.section === "final"
                                ? t("默认出口：")
                                : t("基本信息：")}
                        </span>
                        {e.message}
                      </button>
                    </li>
                  ))}
                </ul>
              </section>
            )}

            <section
              id="final-card"
              className={cn(
                "card-surface scroll-mt-28 rounded-[var(--radius-card)] border bg-panel p-4 shadow-card",
                showErrors && validation?.errors.some((e) => e.section === "final") ? "border-danger/50" : "border-line",
              )}
            >
              <div className="flex flex-wrap items-center gap-x-4 gap-y-3">
                <div className="flex min-w-0 flex-1 basis-56 items-center gap-2.5">
                  <span className="grid size-8 shrink-0 place-items-center rounded-lg border border-cyan/25 bg-cyan/10 text-cyan">
                    <Icon name="shield" className="size-4" />
                  </span>
                  <div className="min-w-0">
                    <div className="text-[13px] font-semibold text-fg">{t("默认出口")}</div>
                    <p className="mt-0.5 text-[11px] leading-relaxed text-muted">
                      {t("所有规则都没有命中时，流量走这里。")}
                    </p>
                  </div>
                </div>
                <div className="min-w-0 shrink-0">
                  <ActionEditor
                    action={draft.final}
                    groups={groups}
                    allowReject={false}
                    onChange={(a) => updateDraft((s) => ({ ...s, final: a }))}
                    error={
                      showErrors ? validation?.errors.find((e) => e.section === "final")?.message : undefined
                    }
                  />
                </div>
              </div>
            </section>

            <RuleTestPanel
              key={selectedID}
              strategy={draft}
              groups={groups}
              strategyID={selectedID}
              strategyName={draft.name}
              builtin={!!selectedSummary?.builtin}
              validation={validation}
              onAddRule={addRuleFromTest}
            />

            <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
              <h3 className="shrink-0 text-[13px] font-semibold text-fg">
                {t("路由规则")}
                <span className="ml-1.5 font-mono text-[12px] font-normal text-faint tabular-nums">
                  {draft.rules.length}
                </span>
              </h3>
              <p className="flex min-w-0 flex-1 items-start gap-1.5 text-[11px] leading-relaxed text-faint">
                <Icon name="info" className="mt-0.5 size-3.5 shrink-0" />
                <span>{t("规则从上到下依次匹配，命中第一条后按它的动作转发；拖动左侧 ⋮⋮ 到目标规则上沿或下沿，可插到它前面或后面。出口可选择任意代理组。")}</span>
              </p>
            </div>

            <RuleTemplateDrawer
              open={templateOpen}
              onClose={() => setTemplateOpen(false)}
              strategy={draft}
              strategyID={selectedID}
              groups={groups}
              builtin={!!selectedSummary?.builtin}
              onApplied={(detail, message) => {
                setDetail(detail);
                setLoaded(detail.strategy);
                setDraft(detail.strategy);
                setValidation(detail.validation);
                setNotice(message);
                void loadList();
                if (detail.strategy.id !== selectedID) {
                  setSelectedID(detail.strategy.id);
                }
              }}
            />

            <div className="flex flex-wrap items-center gap-2">
              {draft.rules.length > 0 && (
                <>
                  <div className="relative min-w-48 flex-1 sm:max-w-64">
                    <Icon name="search" className="pointer-events-none absolute top-1/2 left-3 size-3.5 -translate-y-1/2 text-faint" />
                    <input
                      value={ruleQuery}
                      onChange={(e) => setRuleQuery(e.target.value)}
                      placeholder={t("搜索规则（域名、关键词、动作…）")}
                      aria-label={t("搜索规则（域名、关键词、动作…）")}
                      className={cn(inputCls, "h-8 py-0 pr-8 pl-8 text-[12px]")}
                    />
                    {ruleQuery && (
                      <button
                        type="button"
                        onClick={() => setRuleQuery("")}
                        aria-label={t("清除搜索")}
                        className="absolute top-1/2 right-2 grid size-5 -translate-y-1/2 place-items-center rounded text-faint transition-colors hover:bg-panel-2 hover:text-fg"
                      >
                        <Icon name="x" className="size-3" />
                      </button>
                    )}
                  </div>
                  <Select
                    value={ruleAction}
                    onChange={(e) => setRuleAction(e.target.value)}
                    aria-label={t("全部动作")}
                    className="w-28 [&_select]:h-8 [&_select]:text-[12px]"
                  >
                    <option value="all">{t("全部动作")}</option>
                    <option value="proxy">{t("走代理组")}</option>
                    <option value="direct">{t("直连")}</option>
                    <option value="reject">{t("拒绝")}</option>
                  </Select>
                  {(ruleQuery || ruleAction !== "all") && (
                    <span className="text-[12px] text-muted">
                      {t("显示 {a} / {b} 条", { a: visibleRules.length, b: draft.rules.length })}
                    </span>
                  )}
                </>
              )}
              <div className="ml-auto flex flex-wrap items-center gap-1.5">
                <button type="button" onClick={() => onNavigate?.("groups")} className={smallBtnCls}>
                  <Icon name="layers" className="size-3.5" />
                  {t("管理代理组")}
                </button>
                <button type="button" onClick={() => setTemplateOpen(true)} className={smallBtnCls}>
                  <Icon name="layers" className="size-3.5" />
                  {t("从模板添加规则")}
                </button>
                <button type="button" onClick={addRule} className={primaryBtnCls}>
                  <Icon name="plus" className="size-3.5" />
                  {t("添加规则")}
                </button>
              </div>
            </div>

            {draft.rules.length === 0 ? (
              <div className="rounded-[var(--radius-card)] border border-dashed border-line bg-panel/40 p-8 text-center text-[13px] text-muted">
                {t("还没有规则，所有流量都会使用默认出口。")}
              </div>
            ) : visibleRules.length === 0 ? (
              <div className="rounded-[var(--radius-card)] border border-dashed border-line p-6 text-center text-[12px] text-muted">
                {t("没有符合筛选条件的规则。")}
              </div>
            ) : (
              <div className="card-surface divide-y divide-line overflow-hidden rounded-[var(--radius-card)] border border-line bg-panel shadow-card">
                {visibleRules.map(({ rule: r, index: i }) => (
                  <RuleCard
                    key={r.id || i}
                    rule={r}
                    index={i}
                    total={draft.rules.length}
                    groups={groups}
                    ruleSetNames={ruleSetNames}
                    expanded={expandedRule === r.id}
                    onToggleExpand={() => setExpandedRule(expandedRule === r.id ? null : r.id)}
                    onChange={(nr) => setRule(i, nr)}
                    onRemove={() => removeRule(i)}
                    onDuplicate={() => duplicateRule(i)}
                    onMove={(dir) => moveRule(i, dir)}
                    onDragStart={() => setDragRuleIndex(i)}
                    onDragEnd={() => setDragRuleIndex(null)}
                    onDrop={(position) => {
                      dropRule(i, position);
                      setDragRuleIndex(null);
                    }}
                    dragging={dragRuleIndex === i}
                    dragActive={dragRuleIndex !== null}
                    errors={groupedErrors.get(i) ?? new Set<string>()}
                  />
                ))}
              </div>
            )}

          </div>
        )}
      </div>

      {menu && (
        <ContextMenu
          x={menu.x}
          y={menu.y}
          actions={moreActions}
          onClose={() => setMenu(null)}
          ariaLabel={t("路由策略操作")}
        />
      )}
    </div>
  );
}
