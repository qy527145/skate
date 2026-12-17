import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  NodesService,
  StrategiesService,
  type Group,
  type GroupOptions,
  type Match,
  type Node,
  type Rule,
  type Strategy,
  type StrategyDetail,
  type StrategySummary,
  type Subscription,
  type Validation,
} from "../mygo";
import { PageHeader } from "../components/Card";
import { ActionEditor, MatchEditor, dangerBtnCls, inputCls, primaryBtnCls, smallBtnCls } from "../components/RuleEditors";
import { RuleTestPanel, insertRuleAt, type AddRulePayload } from "../components/RuleTestPanel";
import { errorMessage } from "../lib/format";
import {
  MODE_META,
  MODE_ORDER,
  PROTOCOLS,
  describeRule,
  emptyMatch,
  localID,
  protocolLabel,
} from "../lib/strategy";
import { t, useT } from "../lib/i18n";

function linesValues(text: string): string[] {
  return text.split(/\r?\n/);
}

function trimAll(values: string[] | undefined): string[] {
  return (values ?? []).map((v) => v.trim()).filter(Boolean);
}

function errorPathsFor(v: Validation | null, section: string, index: number): Set<string> {
  const out = new Set<string>();
  if (!v) return out;
  for (const e of v.errors) {
    if (e.section === section && e.index === index && e.field) out.add(e.field);
  }
  return out;
}

function FieldErrorText({ text }: { text?: string }) {
  if (!text) return null;
  return <p className="mt-1 text-[12px] text-red-600 dark:text-red-400">{text}</p>;
}

function fieldError(errors: Set<string>, field: string): string | undefined {
  for (const e of errors) {
    if (e === field || e.startsWith(field + ".") || e.startsWith(field + "[")) return e;
  }
  return undefined;
}

// ---------- Group editor ----------

function GroupCard({
  group,
  index,
  onChange,
  onRemove,
  previewNodes,
  subscriptions,
  enabledNodes,
  errors,
}: {
  group: Group;
  index: number;
  onChange: (g: Group) => void;
  onRemove: () => void;
  previewNodes: Node[];
  subscriptions: Subscription[];
  enabledNodes: Node[];
  errors: ReturnType<typeof errorPathsFor>;
}) {
  const [nodeToAdd, setNodeToAdd] = useState("");
  const src = group.source ?? {};
  const manualIDs = src.nodeIds ?? [];
  const previewIDs = useMemo(() => new Set(previewNodes.map((n) => n.id)), [previewNodes]);
  const addable = enabledNodes.filter((n) => !manualIDs.includes(n.id) && !previewIDs.has(n.id));
  const modeMeta = MODE_META[group.mode] ?? { label: group.mode, desc: "" };
  const setSource = (patch: Partial<Group["source"]>) => onChange({ ...group, source: { ...src, ...patch } });
  const setOptions = (patch: Partial<GroupOptions>) =>
    onChange({ ...group, options: { ...(group.options ?? {}), ...patch } });

  const toggleIn = (list: string[], value: string): string[] =>
    list.includes(value) ? list.filter((v) => v !== value) : [...list, value];

  return (
    <section
      id={`group-card-${index}`}
      className={`rounded-[var(--radius-card)] border bg-panel p-4 ${
        errors.size > 0 ? "border-red-500/50" : "border-line"
      }`}
    >
      <div className="flex items-center gap-2">
        <span className="grid size-6 shrink-0 place-items-center rounded-full bg-panel-2 text-[11px] font-medium text-muted">
          {index + 1}
        </span>
        <input
          value={group.name}
          onChange={(e) => onChange({ ...group, name: e.target.value })}
          placeholder={t("代理组名称")}
          aria-label={t("代理组名称")}
          className={`${inputCls} max-w-64 font-medium`}
        />
        <span className="ml-auto text-[12px] text-muted">{t("命中 {n} 个节点", { n: previewNodes.length })}</span>
        <button type="button" onClick={onRemove} className={dangerBtnCls}>
          {t("删除组")}
        </button>
      </div>
      <FieldErrorText text={fieldError(errors, "name")} />

      <div className="mt-3">
        <div className="text-[12px] text-muted">{t("组内模式")}</div>
        <div className="mt-1.5 flex flex-wrap gap-1.5">
          {MODE_ORDER.map((mode) => (
            <button
              key={mode}
              type="button"
              onClick={() => onChange({ ...group, mode })}
              className={`rounded-lg border px-2.5 py-1 text-[12px] font-medium ${
                group.mode === mode ? "border-accent bg-accent/10 text-accent" : "border-line bg-panel-2 text-muted hover:text-fg"
              }`}
            >
              {MODE_META[mode] ? t(MODE_META[mode].label) : mode}
            </button>
          ))}
        </div>
        <p className="mt-1.5 text-[12px] text-muted">{t(modeMeta.desc)}</p>
        <FieldErrorText text={fieldError(errors, "mode")} />
      </div>

      {group.mode !== "select" && (
        <div className="mt-3 grid gap-3 rounded-lg border border-line bg-panel-2/40 p-3 sm:grid-cols-2">
          <div className="sm:col-span-2">
            <label className="text-[12px] text-muted">{t("测试地址")}</label>
            <input
              value={group.options?.url ?? ""}
              onChange={(e) => setOptions({ url: e.target.value })}
              placeholder="https://www.gstatic.com/generate_204"
              className={`${inputCls} mt-1 font-mono text-[12px]`}
            />
            <FieldErrorText text={fieldError(errors, "options.url")} />
          </div>
          <div>
            <label className="text-[12px] text-muted">{t("测试间隔（秒）")}</label>
            <input
              type="number"
              min={1}
              value={group.options?.intervalSec ?? ""}
              onChange={(e) => setOptions({ intervalSec: Number(e.target.value) || 0 })}
              className={`${inputCls} mt-1`}
            />
            <FieldErrorText text={fieldError(errors, "options.intervalSec")} />
          </div>
          <div>
            <label className="text-[12px] text-muted">{t("单次超时（毫秒）")}</label>
            <input
              type="number"
              min={1}
              value={group.options?.timeoutMs ?? ""}
              onChange={(e) => setOptions({ timeoutMs: Number(e.target.value) || 0 })}
              className={`${inputCls} mt-1`}
            />
            <FieldErrorText text={fieldError(errors, "options.timeoutMs")} />
          </div>
          {group.mode === "url-test" && (
            <div>
              <label className="text-[12px] text-muted">{t("容差（毫秒）")}</label>
              <input
                type="number"
                min={0}
                value={group.options?.toleranceMs ?? ""}
                onChange={(e) => setOptions({ toleranceMs: Number(e.target.value) || 0 })}
                className={`${inputCls} mt-1`}
              />
              <p className="mt-1 text-[11px] text-muted">{t("新节点比当前节点快超过该值时才切换，避免频繁抖动。")}</p>
              <FieldErrorText text={fieldError(errors, "options.toleranceMs")} />
            </div>
          )}
        </div>
      )}

      <div className="mt-3 grid gap-3 sm:grid-cols-2">
        <div>
          <label className="text-[12px] text-muted">{t("包含正则（每行一个，任一命中；留空表示全部节点）")}</label>
          <textarea
            rows={2}
            value={(src.includeRegex ?? []).join("\n")}
            onChange={(e) => setSource({ includeRegex: linesValues(e.target.value) })}
            placeholder={t("正则示例：^香港|^HK\n^日本")}
            className={`${inputCls} mt-1 resize-y font-mono text-[12px]`}
          />
          <FieldErrorText text={fieldError(errors, "source.includeRegex")} />
        </div>
        <div>
          <label className="text-[12px] text-muted">{t("排除正则（每行一个，命中则排除）")}</label>
          <textarea
            rows={2}
            value={(src.excludeRegex ?? []).join("\n")}
            onChange={(e) => setSource({ excludeRegex: linesValues(e.target.value) })}
            placeholder={t("正则示例：过期|剩余|官网")}
            className={`${inputCls} mt-1 resize-y font-mono text-[12px]`}
          />
          <FieldErrorText text={fieldError(errors, "source.excludeRegex")} />
        </div>
      </div>

      <div className="mt-3 grid gap-3 sm:grid-cols-2">
        <div>
          <div className="text-[12px] text-muted">{t("限定订阅（不选表示全部）")}</div>
          {subscriptions.length === 0 ? (
            <p className="mt-1 text-[12px] text-muted/70">{t("还没有订阅")}</p>
          ) : (
            <div className="mt-1 flex flex-wrap gap-1.5">
              {subscriptions.map((sub) => {
                const active = (src.subscriptionIds ?? []).includes(sub.id);
                return (
                  <button
                    key={sub.id}
                    type="button"
                    onClick={() => setSource({ subscriptionIds: toggleIn(src.subscriptionIds ?? [], sub.id) })}
                    className={`rounded-full border px-2 py-0.5 text-[12px] ${
                      active ? "border-accent bg-accent/10 text-accent" : "border-line bg-panel-2 text-muted"
                    }`}
                  >
                    {sub.name || t("未命名订阅")}
                  </button>
                );
              })}
            </div>
          )}
        </div>
        <div>
          <div className="text-[12px] text-muted">{t("限定协议（不选表示全部）")}</div>
          <div className="mt-1 flex flex-wrap gap-1.5">
            {PROTOCOLS.map((p) => {
              const active = (src.protocols ?? []).includes(p.id);
              return (
                <button
                  key={p.id}
                  type="button"
                  onClick={() => setSource({ protocols: toggleIn(src.protocols ?? [], p.id) })}
                  className={`rounded-full border px-2 py-0.5 text-[12px] ${
                    active ? "border-accent bg-accent/10 text-accent" : "border-line bg-panel-2 text-muted"
                  }`}
                >
                  {p.label}
                </button>
              );
            })}
          </div>
        </div>
      </div>

      <div className="mt-3">
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-[12px] text-muted">{t("手动补充节点")}</span>
          <select
            value={nodeToAdd}
            onChange={(e) => setNodeToAdd(e.target.value)}
            className="rounded-lg border border-line bg-panel-2 px-2 py-1 text-[12px] outline-none focus:border-accent"
          >
            <option value="">{t("选择要补充的节点…")}</option>
            {addable.map((n) => (
              <option key={n.id} value={n.id}>
                {n.name}
              </option>
            ))}
          </select>
          <button
            type="button"
            disabled={!nodeToAdd}
            onClick={() => {
              if (!nodeToAdd) return;
              setSource({ nodeIds: [...manualIDs, nodeToAdd] });
              setNodeToAdd("");
            }}
            className={smallBtnCls}
          >
            {t("+ 补充")}
          </button>
          {manualIDs.length > 0 && (
            <span className="ml-auto text-[11px] text-muted">{t("已固定 {n} 个", { n: manualIDs.length })}</span>
          )}
        </div>
        {manualIDs.length > 0 && (
          <div className="mt-1.5 flex flex-wrap gap-1.5">
            {manualIDs.map((id) => {
              const node = enabledNodes.find((n) => n.id === id);
              return (
                <span
                  key={id}
                  className="inline-flex items-center gap-1 rounded-full border border-line bg-panel-2 px-2 py-0.5 text-[12px]"
                >
                  {node ? node.name : t("已停用/不存在")}
                  <button
                    type="button"
                    aria-label={t("移除固定节点")}
                    onClick={() => setSource({ nodeIds: manualIDs.filter((x) => x !== id) })}
                    className="text-muted hover:text-fg"
                  >
                    ×
                  </button>
                </span>
              );
            })}
          </div>
        )}
      </div>

      {previewNodes.length > 0 && group.mode === "select" && (
        <div className="mt-3 flex items-center gap-2">
          <label className="text-[12px] text-muted">{t("默认选中节点")}</label>
          <select
            value={(group.defaultNodeId && previewNodes.some((n) => n.id === group.defaultNodeId) ? group.defaultNodeId : "") ?? ""}
            onChange={(e) => onChange({ ...group, defaultNodeId: e.target.value })}
            className="max-w-64 rounded-lg border border-line bg-panel-2 px-2 py-1 text-[12px] outline-none focus:border-accent"
          >
            <option value="">{t("组内第一个节点")}</option>
            {previewNodes.map((n) => (
              <option key={n.id} value={n.id}>
                {n.name}
              </option>
            ))}
          </select>
          <span className="text-[11px] text-muted">{t("运行时可随时在总览页切换")}</span>
        </div>
      )}

      <div className="mt-3 rounded-lg border border-line bg-panel-2/40 px-3 py-2">
        <div className="flex items-center gap-2 text-[12px]">
          <span className="text-muted">{t("命中节点预览")}</span>
          <span className={`font-medium ${previewNodes.length === 0 ? "text-red-600 dark:text-red-400" : "text-fg"}`}>
            {previewNodes.length}
          </span>
          <span className="text-muted">{t("个")}</span>
        </div>
        {previewNodes.length === 0 ? (
          <p className="mt-1 text-[12px] text-red-600 dark:text-red-400">
            {fieldError(errors, "source") ? t("没有匹配到任何启用的节点，请检查包含/排除正则或先启用节点。") : t("正在计算…")}
          </p>
        ) : (
          <div className="mt-1.5 flex flex-wrap gap-1.5">
            {previewNodes.slice(0, 40).map((n) => (
              <span key={n.id} className="rounded bg-panel px-1.5 py-0.5 text-[11px]">
                {n.name}
                <span className="ml-1 text-muted">{protocolLabel(n.protocol)}</span>
              </span>
            ))}
            {previewNodes.length > 40 && <span className="text-[11px] text-muted">{t("…共 {n} 个", { n: previewNodes.length })}</span>}
          </div>
        )}
      </div>
    </section>
  );
}

// ---------- Rule editor ----------

function RuleCard({
  rule,
  index,
  total,
  groups,
  expanded,
  onToggleExpand,
  onChange,
  onRemove,
  onDuplicate,
  onMove,
  onDragStart,
  onDrop,
  errors,
}: {
  rule: Rule;
  index: number;
  total: number;
  groups: Group[];
  expanded: boolean;
  onToggleExpand: () => void;
  onChange: (r: Rule) => void;
  onRemove: () => void;
  onDuplicate: () => void;
  onMove: (dir: -1 | 1) => void;
  onDragStart: () => void;
  onDrop: () => void;
  errors: ReturnType<typeof errorPathsFor>;
}) {
  const [dragOver, setDragOver] = useState(false);
  return (
    <div
      id={`rule-card-${index}`}
      onDragOver={(e) => {
        e.preventDefault();
        setDragOver(true);
      }}
      onDragLeave={() => setDragOver(false)}
      onDrop={(e) => {
        e.preventDefault();
        setDragOver(false);
        onDrop();
      }}
      className={`rounded-[var(--radius-card)] border bg-panel transition-colors ${
        errors.size > 0 ? "border-red-500/50" : dragOver ? "border-accent" : "border-line"
      }`}
    >
      <div className="flex items-center gap-2 px-3 py-2.5">
        <span
          draggable
          onDragStart={(e) => {
            e.dataTransfer.effectAllowed = "move";
            onDragStart();
          }}
          title={t("拖动调整顺序")}
          className="cursor-grab select-none px-0.5 text-muted hover:text-fg active:cursor-grabbing"
        >
          ⋮⋮
        </span>
        <span className="grid size-6 shrink-0 place-items-center rounded-full bg-panel-2 text-[11px] font-medium text-muted">
          {index + 1}
        </span>
        <button
          type="button"
          onClick={onToggleExpand}
          className="min-w-0 flex-1 truncate text-left text-[13px]"
          title={describeRule(rule, groups)}
        >
          <span className={rule.enabled ? "" : "text-muted line-through"}>{describeRule(rule, groups)}</span>
        </button>
        <label className="flex shrink-0 items-center gap-1.5 text-[12px] text-muted" title={t("启用 / 停用")}>
          <input
            type="checkbox"
            checked={rule.enabled}
            onChange={(e) => onChange({ ...rule, enabled: e.target.checked })}
            className="accent-[var(--color-accent)]"
          />
          {rule.enabled ? t("启用") : t("停用")}
        </label>
        <button type="button" onClick={onToggleExpand} className={smallBtnCls}>
          {expanded ? t("收起") : t("编辑")}
        </button>
        <button type="button" onClick={onDuplicate} className={smallBtnCls} title={t("复制规则")}>
          {t("复制")}
        </button>
        <button
          type="button"
          onClick={() => onMove(-1)}
          disabled={index === 0}
          className={smallBtnCls}
          title={t("上移")}
          aria-label={t("上移")}
        >
          ↑
        </button>
        <button
          type="button"
          onClick={() => onMove(1)}
          disabled={index === total - 1}
          className={smallBtnCls}
          title={t("下移")}
          aria-label={t("下移")}
        >
          ↓
        </button>
        <button type="button" onClick={onRemove} className={dangerBtnCls}>
          {t("删除")}
        </button>
      </div>
      {expanded && (
        <div className="space-y-3 border-t border-line px-3 py-3">
          <MatchEditor match={rule.match} onChange={(m) => onChange({ ...rule, match: m })} depth={0} />
          {errors.size > 0 && (
            <div className="flex flex-wrap gap-1.5">
              {[...errors].map((p) => (
                <span key={p} className="rounded bg-red-500/10 px-1.5 py-0.5 font-mono text-[11px] text-red-600 dark:text-red-400">
                  {p}
                </span>
              ))}
            </div>
          )}
          <div className="border-t border-line pt-2.5">
            <ActionEditor
              action={rule.action}
              groups={groups}
              allowReject
              onChange={(a) => onChange({ ...rule, action: a })}
            />
          </div>
        </div>
      )}
    </div>
  );
}

// ---------- Page ----------

export function Strategies() {
  useT();
  const [list, setList] = useState<StrategySummary[]>([]);
  const [selectedID, setSelectedID] = useState<string>("");
  const [loaded, setLoaded] = useState<Strategy | null>(null);
  const [detail, setDetail] = useState<StrategyDetail | null>(null);
  const [draft, setDraft] = useState<Strategy | null>(null);
  const [validation, setValidation] = useState<Validation | null>(null);
  const [nodes, setNodes] = useState<Node[]>([]);
  const [subs, setSubs] = useState<Subscription[]>([]);
  const [tab, setTab] = useState<"groups" | "rules">("groups");
  const [expandedRule, setExpandedRule] = useState<string | null>(null);
  const [showErrors, setShowErrors] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [dragRuleIndex, setDragRuleIndex] = useState<number | null>(null);
  const [ruleQuery, setRuleQuery] = useState("");
  const [ruleAction, setRuleAction] = useState("all");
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
    try {
      const d = await StrategiesService.get(id);
      setSelectedID(id);
      setDetail(d);
      setLoaded(d.strategy);
      setDraft(d.strategy);
      setValidation(d.validation);
      setTab(d.strategy.groups.length > 0 ? "groups" : "rules");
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

  const previews = useMemo(() => {
    const map = new Map<string, Node[]>();
    for (const p of validation?.groups ?? []) map.set(p.groupId, p.nodes);
    return map;
  }, [validation]);

  // Previews come from the debounced live validation; while a brand-new group
  // has not been validated yet the card shows "正在计算…".
  const previewsFor = useCallback(
    (groupID: string): Node[] => previews.get(groupID) ?? [],
    [previews],
  );

  const enabledNodes = useMemo(() => nodes.filter((n) => n.enabled), [nodes]);

  const groupedErrors = useMemo(() => {
    const groups = new Map<number, Set<string>>();
    const rules = new Map<number, Set<string>>();
    if (validation && showErrors) {
      for (const e of validation.errors) {
        if (e.section === "group" && e.index >= 0) {
          const set = groups.get(e.index) ?? new Set<string>();
          if (e.field) set.add(e.field);
          groups.set(e.index, set);
        }
        if (e.section === "rule" && e.index >= 0) {
          const set = rules.get(e.index) ?? new Set<string>();
          if (e.field) set.add(e.field);
          rules.set(e.index, set);
        }
      }
    }
    return { groups, rules };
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
      setNotice(t("已设为当前策略"));
      await loadList();
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  }, [dirty, loadList, save, selectedID]);

  const copyStrategy = useCallback(async () => {
    if (!selectedID) return;
    if (dirty && !window.confirm(t("当前修改尚未保存，复制将使用已保存的版本。继续吗？"))) return;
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
  }, [dirty, loadList, openStrategy, selectedID]);

  const restoreBuiltin = useCallback(async () => {
    if (!selectedID) return;
    if (!window.confirm(t("确定把内置策略恢复为默认内容吗？你的修改将丢失。"))) return;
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
  }, [loadList, selectedID]);

  const deleteStrategy = useCallback(async () => {
    if (!selectedID) return;
    if (!window.confirm(t("确定删除这个自定义策略吗？此操作不可撤销。"))) return;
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
  }, [loadList, openStrategy, selectedID]);

  const switchStrategy = useCallback(
    async (id: string) => {
      if (id === selectedID) return;
      if (dirty && !window.confirm(t("有尚未保存的修改，确定放弃并切换吗？"))) return;
      await openStrategy(id);
    },
    [dirty, openStrategy, selectedID],
  );

  const addRuleFromTest = useCallback(
    async (payload: AddRulePayload): Promise<string | null> => {
      if (!draft || !selectedID) return t("当前没有打开的策略");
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
            return res.error ?? t("保存失败，请检查策略内容");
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
      setTab("rules");
      const saved = await save(next);
      if (!saved) return t("保存失败，请先修正草稿中的问题（已定位到编辑器）");
      return null;
    },
    [draft, loadList, openStrategy, save, selectedID],
  );

  const focusError = useCallback((e: Validation["errors"][number]) => {
    if (e.section === "group") {
      setTab("groups");
      if (e.index >= 0) {
        requestAnimationFrame(() => {
          document.getElementById(`group-card-${e.index}`)?.scrollIntoView({ behavior: "smooth", block: "center" });
        });
      }
    } else if (e.section === "rule") {
      setTab("rules");
      if (e.itemId) setExpandedRule(e.itemId);
      if (e.index >= 0) {
        requestAnimationFrame(() => {
          document.getElementById(`rule-card-${e.index}`)?.scrollIntoView({ behavior: "smooth", block: "center" });
        });
      }
    } else if (e.section === "final") {
      setTab("rules");
      requestAnimationFrame(() => {
        document.getElementById("final-card")?.scrollIntoView({ behavior: "smooth", block: "center" });
      });
    }
  }, []);

  // Group operations
  const setGroup = (index: number, g: Group) =>
    updateDraft((s) => ({ ...s, groups: s.groups.map((x, i) => (i === index ? g : x)) }));
  const removeGroup = (index: number) =>
    updateDraft((s) => ({ ...s, groups: s.groups.filter((_, i) => i !== index) }));
  const addGroup = () =>
    updateDraft((s) => ({
      ...s,
      groups: [
        ...s.groups,
        { id: localID("g"), name: t("新代理组"), source: { includeRegex: [".*"] }, mode: "select", options: {} },
      ],
    }));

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
  const dropRule = (targetIndex: number) =>
    updateDraft((s) => {
      if (dragRuleIndex === null || dragRuleIndex === targetIndex) return s;
      const rules = [...s.rules];
      const [item] = rules.splice(dragRuleIndex, 1);
      if (!item) return s;
      rules.splice(targetIndex, 0, item);
      return { ...s, rules };
    });
  const addRule = () =>
    updateDraft((s) => {
      const id = localID("r");
      setExpandedRule(id);
      setTab("rules");
      return {
        ...s,
        rules: [
          ...s.rules,
          {
            id,
            enabled: true,
            match: emptyMatch("domain_suffix"),
            action: { type: "proxy", groupId: s.groups[0]?.id ?? "" },
          },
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
        return describeRule(rule, draft.groups).toLowerCase().includes(q);
      });
  }, [draft, ruleQuery, ruleAction]);

  return (
    <div className="mx-auto max-w-6xl px-8 py-7">
      <PageHeader
        title={t("策略")}
        subtitle={t("一套策略由代理组与路由规则组成。内置「规则 / 全局 / 直连」与自定义策略结构相同，可编辑、恢复默认或复制。")}
      />

      {error && (
        <p className="mb-4 rounded-lg border border-red-500/30 bg-red-500/10 px-3 py-2 text-[13px] text-red-600 dark:text-red-400">
          {error}
        </p>
      )}
      {notice && !error && (
        <p className="mb-4 rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-3 py-2 text-[13px] text-emerald-700 dark:text-emerald-400">
          {notice}
        </p>
      )}

      <div className="grid gap-4 lg:grid-cols-[250px_minmax(0,1fr)]">
        {/* Strategy list */}
        <aside className="space-y-2">
          {list.map((s) => (
            <button
              key={s.id}
              type="button"
              onClick={() => void switchStrategy(s.id)}
              className={`w-full rounded-[var(--radius-card)] border p-3 text-left transition-colors ${
                s.id === selectedID
                  ? "border-accent bg-accent/5"
                  : "border-line bg-panel hover:border-accent/50"
              }`}
            >
              <div className="flex items-center gap-2">
                <span className="truncate text-[13px] font-medium">{s.name}</span>
                {s.active && (
                  <span className="shrink-0 rounded-full bg-emerald-500/15 px-1.5 py-0.5 text-[10px] font-medium text-emerald-700 dark:text-emerald-400">
                    {t("当前")}
                  </span>
                )}
                <span className="ml-auto shrink-0 rounded bg-panel-2 px-1.5 py-0.5 text-[10px] text-muted">
                  {s.builtin ? (s.edited ? t("内置·已修改") : t("内置")) : t("自定义")}
                </span>
              </div>
              {s.description && <p className="mt-1 line-clamp-2 text-[12px] leading-relaxed text-muted">{s.description}</p>}
              <p className="mt-1.5 text-[11px] text-muted">
                {t("{groups} 个代理组 · {rules} 条规则", { groups: s.groupCount, rules: s.ruleCount })}
              </p>
              {s.id === selectedID && dirty && <p className="mt-1 text-[11px] text-amber-600 dark:text-amber-400">{t("有未保存的修改")}</p>}
            </button>
          ))}
          <p className="px-1 pt-1 text-[11px] leading-relaxed text-muted">
            {t("想创建自定义策略？在右侧点「复制」以当前策略为模板。")}
          </p>
        </aside>

        {/* Editor */}
        {!draft ? (
          <div className="rounded-[var(--radius-card)] border border-dashed border-line p-10 text-center text-[13px] text-muted">
            {t("加载中…")}
          </div>
        ) : (
          <div className="min-w-0 space-y-4">
            <section className="rounded-[var(--radius-card)] border border-line bg-panel p-4">
              <div className="flex flex-wrap items-center gap-2">
                <input
                  value={draft.name}
                  onChange={(e) => updateDraft((s) => ({ ...s, name: e.target.value }))}
                  placeholder={t("策略名称")}
                  aria-label={t("策略名称")}
                  className={`${inputCls} max-w-60 text-[15px] font-semibold`}
                />
                {detail?.active && (
                  <span className="rounded-full bg-emerald-500/15 px-2 py-0.5 text-[11px] font-medium text-emerald-700 dark:text-emerald-400">
                    {t("当前生效")}
                  </span>
                )}
                {selectedSummary?.builtin ? (
                  <span className="rounded bg-panel-2 px-2 py-0.5 text-[11px] text-muted">
                    {t("内置策略")}{detail?.edited ? t("（已修改）") : ""}
                  </span>
                ) : (
                  <span className="rounded bg-panel-2 px-2 py-0.5 text-[11px] text-muted">{t("自定义策略")}</span>
                )}
                {dirty && <span className="text-[12px] text-amber-600 dark:text-amber-400">{t("未保存")}</span>}
                <div className="ml-auto flex flex-wrap gap-2">
                  {!detail?.active && (
                    <button type="button" disabled={busy} onClick={() => void activate()} className={`${smallBtnCls} px-3`}>
                      {dirty ? t("保存并激活") : t("激活")}
                    </button>
                  )}
                  <button type="button" disabled={busy || !dirty} onClick={() => void save()} className={primaryBtnCls}>
                    {busy ? t("处理中…") : t("保存")}
                  </button>
                </div>
              </div>
              <input
                value={draft.description ?? ""}
                onChange={(e) => updateDraft((s) => ({ ...s, description: e.target.value }))}
                placeholder={t("一句话说明这个策略做什么（可选）")}
                aria-label={t("策略说明")}
                className={`${inputCls} mt-2 text-[12px]`}
              />
              {validation && !validation.valid && !showErrors && (
                <p className="mt-1.5 text-[12px] text-amber-600 dark:text-amber-400">
                  {t("草稿有 {n} 处问题，保存时会逐项定位。", { n: validation.errors.length })}
                </p>
              )}
              <div className="mt-2 flex flex-wrap gap-2">
                <button type="button" disabled={busy} onClick={() => void copyStrategy()} className={smallBtnCls}>
                  {t("复制为新策略")}
                </button>
                {canRestore && (
                  <button type="button" disabled={busy} onClick={() => void restoreBuiltin()} className={smallBtnCls}>
                    {t("恢复默认")}
                  </button>
                )}
                {selectedSummary && !selectedSummary.builtin && (
                  <button type="button" disabled={busy} onClick={() => void deleteStrategy()} className={dangerBtnCls}>
                    {t("删除策略")}
                  </button>
                )}
              </div>
            </section>

            {showErrors && validation && !validation.valid && (
              <section className="rounded-[var(--radius-card)] border border-red-500/40 bg-red-500/5 p-3">
                <div className="text-[13px] font-medium text-red-600 dark:text-red-400">
                  {t("有 {n} 处需要修改：", { n: validation.errors.length })}
                </div>
                <ul className="mt-1.5 space-y-1">
                  {validation.errors.map((e, i) => (
                    <li key={i}>
                      <button
                        type="button"
                        onClick={() => focusError(e)}
                        className="text-left text-[12px] text-red-600 hover:underline dark:text-red-400"
                      >
                        <span className="text-muted">
                          {e.section === "group"
                            ? t("代理组 {n}：", { n: e.index + 1 })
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

            <RuleTestPanel
              key={selectedID}
              strategy={draft}
              strategyID={selectedID}
              strategyName={draft.name}
              builtin={!!selectedSummary?.builtin}
              validation={validation}
              onAddRule={addRuleFromTest}
            />

            <div className="flex items-center gap-1 rounded-lg border border-line bg-panel-2 p-0.5">
              {(
                [
                  ["groups", t("代理组（{n}）", { n: draft.groups.length })],
                  ["rules", t("路由规则（{n}）", { n: draft.rules.length })],
                ] as const
              ).map(([id, label]) => (
                <button
                  key={id}
                  type="button"
                  onClick={() => setTab(id)}
                  className={`rounded-md px-3 py-1.5 text-[13px] font-medium transition-colors ${
                    tab === id ? "bg-panel text-fg shadow-sm" : "text-muted hover:text-fg"
                  }`}
                >
                  {label}
                </button>
              ))}
            </div>

            {tab === "groups" && (
              <div className="space-y-3">
                {draft.groups.length === 0 && (
                  <div className="rounded-[var(--radius-card)] border border-dashed border-line p-8 text-center text-[13px] text-muted">
                    {t("这个策略没有代理组，规则只能直连或拒绝。需要分流到节点时请先新建代理组。")}
                  </div>
                )}
                {draft.groups.map((g, i) => (
                  <GroupCard
                    key={g.id || i}
                    group={g}
                    index={i}
                    onChange={(ng) => setGroup(i, ng)}
                    onRemove={() => removeGroup(i)}
                    previewNodes={previewsFor(g.id)}
                    subscriptions={subs}
                    enabledNodes={enabledNodes}
                    errors={groupedErrors.groups.get(i) ?? new Set<string>()}
                  />
                ))}
                <button type="button" onClick={addGroup} className={`${smallBtnCls} px-3 py-1.5`}>
                  {t("+ 新建代理组")}
                </button>
              </div>
            )}

            {tab === "rules" && (
              <div className="space-y-2.5">
                <p className="text-[12px] text-muted">
                  {t("规则从上到下依次匹配，命中第一条后按它的动作转发；可拖动左侧 ⋮⋮ 调整顺序。")}
                </p>
                {draft.rules.length === 0 && (
                  <div className="rounded-[var(--radius-card)] border border-dashed border-line p-8 text-center text-[13px] text-muted">
                    {t("还没有规则，所有流量都会使用下面的默认出口。")}
                  </div>
                )}
                {draft.rules.length > 0 && (
                  <div className="flex flex-wrap items-center gap-2">
                    <input
                      value={ruleQuery}
                      onChange={(e) => setRuleQuery(e.target.value)}
                      placeholder={t("搜索规则（域名、关键词、动作…）")}
                      className={`${inputCls} max-w-64 py-1 text-[12px]`}
                    />
                    <select
                      value={ruleAction}
                      onChange={(e) => setRuleAction(e.target.value)}
                      className="rounded-lg border border-line bg-panel-2 px-2 py-1 text-[12px] outline-none focus:border-accent"
                    >
                      <option value="all">{t("全部动作")}</option>
                      <option value="proxy">{t("走代理组")}</option>
                      <option value="direct">{t("直连")}</option>
                      <option value="reject">{t("拒绝")}</option>
                    </select>
                    {(ruleQuery || ruleAction !== "all") && (
                      <span className="text-[12px] text-muted">
                        {t("显示 {a} / {b} 条", { a: visibleRules.length, b: draft.rules.length })}
                      </span>
                    )}
                  </div>
                )}
                {draft.rules.length > 0 && visibleRules.length === 0 && (
                  <div className="rounded-[var(--radius-card)] border border-dashed border-line p-6 text-center text-[12px] text-muted">
                    {t("没有符合筛选条件的规则。")}
                  </div>
                )}
                {visibleRules.map(({ rule: r, index: i }) => (
                  <RuleCard
                    key={r.id || i}
                    rule={r}
                    index={i}
                    total={draft.rules.length}
                    groups={draft.groups}
                    expanded={expandedRule === r.id}
                    onToggleExpand={() => setExpandedRule(expandedRule === r.id ? null : r.id)}
                    onChange={(nr) => setRule(i, nr)}
                    onRemove={() => removeRule(i)}
                    onDuplicate={() => duplicateRule(i)}
                    onMove={(dir) => moveRule(i, dir)}
                    onDragStart={() => setDragRuleIndex(i)}
                    onDrop={() => {
                      dropRule(i);
                      setDragRuleIndex(null);
                    }}
                    errors={groupedErrors.rules.get(i) ?? new Set<string>()}
                  />
                ))}
                <button type="button" onClick={addRule} className={`${smallBtnCls} px-3 py-1.5`}>
                  {t("+ 添加规则")}
                </button>

                <section
                  id="final-card"
                  className={`mt-4 rounded-[var(--radius-card)] border bg-panel p-4 ${
                    showErrors && validation?.errors.some((e) => e.section === "final") ? "border-red-500/50" : "border-line"
                  }`}
                >
                  <div className="text-[13px] font-medium">{t("默认出口")}</div>
                  <p className="mt-0.5 text-[12px] text-muted">{t("以上规则都没有命中时，流量走这里。")}</p>
                  <div className="mt-3">
                    <ActionEditor
                      action={draft.final}
                      groups={draft.groups}
                      allowReject={false}
                      onChange={(a) => updateDraft((s) => ({ ...s, final: a }))}
                      error={
                        showErrors
                          ? validation?.errors.find((e) => e.section === "final")?.message
                          : undefined
                      }
                    />
                  </div>
                </section>
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  );
}
