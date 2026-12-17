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
import { errorMessage } from "../lib/format";
import {
  MATCH_TYPES,
  MODE_META,
  MODE_ORDER,
  PROTOCOLS,
  convertMatchType,
  describeRule,
  emptyMatch,
  localID,
  matchTypeMeta,
  protocolLabel,
} from "../lib/strategy";

const inputCls =
  "w-full rounded-lg border border-line bg-panel-2 px-2.5 py-1.5 text-[13px] outline-none transition-colors placeholder:text-muted/70 focus:border-accent";
const smallBtnCls =
  "rounded-lg border border-line bg-panel-2 px-2 py-1 text-[12px] text-muted transition-colors hover:text-fg disabled:cursor-not-allowed disabled:opacity-40";
const primaryBtnCls =
  "rounded-lg bg-accent px-3 py-1.5 text-[13px] font-medium text-white transition-opacity hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-50";
const dangerBtnCls =
  "rounded-lg border border-red-500/30 px-2 py-1 text-[12px] text-red-600 transition-colors hover:bg-red-500/10 disabled:cursor-not-allowed disabled:opacity-40 dark:text-red-400";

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

// ---------- Match editor ----------

function MatchEditor({
  match,
  onChange,
  depth,
}: {
  match: Match;
  onChange: (m: Match) => void;
  depth: number;
}) {
  const meta = matchTypeMeta(match.type);
  const allowLogical = depth < 2 && match.type !== "logical";
  const types = allowLogical ? MATCH_TYPES : MATCH_TYPES.filter((t) => t.type !== "logical");

  const setValues = (vals: string[]) => onChange({ ...match, values: vals });

  return (
    <div className="space-y-2.5">
      <div className="flex flex-wrap items-center gap-2">
        <label className="text-[12px] text-muted">条件类型</label>
        <select
          value={match.type}
          onChange={(e) => onChange(convertMatchType(match, e.target.value))}
          className="rounded-lg border border-line bg-panel-2 px-2 py-1 text-[13px] outline-none focus:border-accent"
        >
          {types.map((t) => (
            <option key={t.type} value={t.type}>
              {t.label}
            </option>
          ))}
        </select>
      </div>

      {meta.kind === "values" && (
        <div>
          <textarea
            rows={meta.type === "ip_cidr" || meta.type === "port" || meta.type === "port_range" ? 2 : 3}
            value={(match.values ?? []).join("\n")}
            onChange={(e) => setValues(linesValues(e.target.value))}
            placeholder={meta.placeholder}
            className={`${inputCls} resize-y font-mono text-[12px]`}
          />
          {meta.hint && <p className="mt-1 text-[11px] text-muted">{meta.hint}</p>}
          {match.type === "ip_cidr" && (
            <label className="mt-1.5 flex items-center gap-2 text-[12px] text-muted">
              <input
                type="checkbox"
                checked={!!match.noResolve}
                onChange={(e) => onChange({ ...match, noResolve: e.target.checked })}
                className="accent-[var(--color-accent)]"
              />
              不解析域名后匹配（no-resolve，避免触发 DNS 解析）
            </label>
          )}
        </div>
      )}

      {meta.kind === "value" && (
        <div>
          <input
            value={match.value ?? ""}
            onChange={(e) => onChange({ ...match, value: e.target.value })}
            placeholder={meta.placeholder}
            className={`${inputCls} font-mono`}
          />
          {meta.hint && <p className="mt-1 text-[11px] text-muted">{meta.hint}</p>}
        </div>
      )}

      {meta.kind === "network" && (
        <div className="flex gap-2">
          {["tcp", "udp"].map((proto) => {
            const checked = (match.values ?? []).includes(proto);
            return (
              <button
                key={proto}
                type="button"
                onClick={() => {
                  const cur = match.values ?? [];
                  const next = checked ? cur.filter((v) => v !== proto) : [...cur, proto];
                  setValues(next);
                }}
                className={`rounded-lg border px-3 py-1 text-[12px] font-medium ${
                  checked ? "border-accent bg-accent/10 text-accent" : "border-line bg-panel-2 text-muted"
                }`}
              >
                {proto.toUpperCase()}
              </button>
            );
          })}
        </div>
      )}

      {meta.kind === "logical" && (
        <div className="space-y-2 rounded-lg border border-line bg-panel-2/40 p-2.5">
          <div className="flex flex-wrap items-center gap-2">
            {(
              [
                ["and", "AND 同时满足"],
                ["or", "OR 满足任一"],
                ["not", "NOT 不满足"],
              ] as const
            ).map(([op, label]) => (
              <button
                key={op}
                type="button"
                onClick={() => {
                  const rules = match.rules ?? [];
                  onChange({
                    ...match,
                    op,
                    rules: op === "not" ? rules.slice(0, 1) : rules.length < 2 ? [...rules, emptyMatch("domain_suffix")] : rules,
                  });
                }}
                className={`rounded-md px-2.5 py-1 text-[12px] font-medium ${
                  (match.op ?? "and") === op ? "bg-panel text-fg shadow-sm" : "text-muted hover:text-fg"
                }`}
              >
                {label}
              </button>
            ))}
          </div>
          {(match.rules ?? []).map((sub, i) => (
            <div key={i} className="rounded-lg border border-line bg-panel p-2.5">
              <div className="mb-1.5 flex items-center justify-between">
                <span className="text-[11px] text-muted">子条件 {i + 1}</span>
                <button
                  type="button"
                  onClick={() => onChange({ ...match, rules: (match.rules ?? []).filter((_, j) => j !== i) })}
                  className={smallBtnCls}
                >
                  移除
                </button>
              </div>
              <MatchEditor
                match={sub}
                depth={depth + 1}
                onChange={(nm) => {
                  const rules = [...(match.rules ?? [])];
                  rules[i] = nm;
                  onChange({ ...match, rules });
                }}
              />
            </div>
          ))}
          {(match.op ?? "and") !== "not" && (
            <button
              type="button"
              onClick={() => onChange({ ...match, rules: [...(match.rules ?? []), emptyMatch("domain_suffix")] })}
              className={smallBtnCls}
            >
              + 添加子条件
            </button>
          )}
          {(match.op ?? "and") === "and" && (match.rules ?? []).length < 2 && (
            <p className="text-[11px] text-amber-600 dark:text-amber-400">AND 至少需要两个子条件。</p>
          )}
        </div>
      )}
    </div>
  );
}

// ---------- Action editor ----------

function ActionEditor({
  action,
  groups,
  allowReject,
  onChange,
  error,
}: {
  action: Strategy["final"];
  groups: Group[];
  allowReject: boolean;
  onChange: (a: Strategy["final"]) => void;
  error?: string;
}) {
  const options: { type: string; label: string }[] = [
    { type: "proxy", label: "走代理组" },
    { type: "direct", label: "直连" },
    ...(allowReject ? [{ type: "reject", label: "拒绝" }] : []),
  ];
  // If the referenced group vanished (e.g. deleted), fall back to no selection
  // so the select stays controlled.
  const groupExists = groups.some((g) => g.id === action.groupId);
  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center gap-1.5">
        <span className="mr-1 text-[12px] text-muted">动作</span>
        {options.map((o) => (
          <button
            key={o.type}
            type="button"
            onClick={() =>
              onChange({
                type: o.type,
                groupId: o.type === "proxy" ? (groups.find((g) => g.id === action.groupId)?.id ?? groups[0]?.id ?? "") : "",
              })
            }
            className={`rounded-lg border px-2.5 py-1 text-[12px] font-medium ${
              action.type === o.type ? "border-accent bg-accent/10 text-accent" : "border-line bg-panel-2 text-muted"
            }`}
          >
            {o.label}
          </button>
        ))}
        {action.type === "proxy" && (
          <select
            value={groupExists ? action.groupId : ""}
            onChange={(e) => onChange({ ...action, groupId: e.target.value })}
            className="ml-1 rounded-lg border border-line bg-panel-2 px-2 py-1 text-[13px] outline-none focus:border-accent"
          >
            {!groupExists && <option value="">请选择代理组</option>}
            {groups.map((g) => (
              <option key={g.id} value={g.id}>
                {g.name || "未命名组"}
              </option>
            ))}
          </select>
        )}
      </div>
      {action.type === "proxy" && groups.length === 0 && (
        <p className="text-[11px] text-amber-600 dark:text-amber-400">当前策略还没有代理组，请先在「代理组」中新建。</p>
      )}
      {error && <p className="text-[11px] text-red-600 dark:text-red-400">{error}</p>}
    </div>
  );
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
          placeholder="代理组名称"
          aria-label="代理组名称"
          className={`${inputCls} max-w-64 font-medium`}
        />
        <span className="ml-auto text-[12px] text-muted">命中 {previewNodes.length} 个节点</span>
        <button type="button" onClick={onRemove} className={dangerBtnCls}>
          删除组
        </button>
      </div>
      <FieldErrorText text={fieldError(errors, "name")} />

      <div className="mt-3">
        <div className="text-[12px] text-muted">组内模式</div>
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
              {MODE_META[mode]?.label ?? mode}
            </button>
          ))}
        </div>
        <p className="mt-1.5 text-[12px] text-muted">{modeMeta.desc}</p>
        <FieldErrorText text={fieldError(errors, "mode")} />
      </div>

      {group.mode !== "select" && (
        <div className="mt-3 grid gap-3 rounded-lg border border-line bg-panel-2/40 p-3 sm:grid-cols-2">
          <div className="sm:col-span-2">
            <label className="text-[12px] text-muted">测试地址</label>
            <input
              value={group.options?.url ?? ""}
              onChange={(e) => setOptions({ url: e.target.value })}
              placeholder="https://www.gstatic.com/generate_204"
              className={`${inputCls} mt-1 font-mono text-[12px]`}
            />
            <FieldErrorText text={fieldError(errors, "options.url")} />
          </div>
          <div>
            <label className="text-[12px] text-muted">测试间隔（秒）</label>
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
            <label className="text-[12px] text-muted">单次超时（毫秒）</label>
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
              <label className="text-[12px] text-muted">容差（毫秒）</label>
              <input
                type="number"
                min={0}
                value={group.options?.toleranceMs ?? ""}
                onChange={(e) => setOptions({ toleranceMs: Number(e.target.value) || 0 })}
                className={`${inputCls} mt-1`}
              />
              <p className="mt-1 text-[11px] text-muted">新节点比当前节点快超过该值时才切换，避免频繁抖动。</p>
              <FieldErrorText text={fieldError(errors, "options.toleranceMs")} />
            </div>
          )}
        </div>
      )}

      <div className="mt-3 grid gap-3 sm:grid-cols-2">
        <div>
          <label className="text-[12px] text-muted">包含正则（每行一个，任一命中；留空表示全部节点）</label>
          <textarea
            rows={2}
            value={(src.includeRegex ?? []).join("\n")}
            onChange={(e) => setSource({ includeRegex: linesValues(e.target.value) })}
            placeholder={"^香港|^HK\n^日本"}
            className={`${inputCls} mt-1 resize-y font-mono text-[12px]`}
          />
          <FieldErrorText text={fieldError(errors, "source.includeRegex")} />
        </div>
        <div>
          <label className="text-[12px] text-muted">排除正则（每行一个，命中则排除）</label>
          <textarea
            rows={2}
            value={(src.excludeRegex ?? []).join("\n")}
            onChange={(e) => setSource({ excludeRegex: linesValues(e.target.value) })}
            placeholder={"过期|剩余|官网"}
            className={`${inputCls} mt-1 resize-y font-mono text-[12px]`}
          />
          <FieldErrorText text={fieldError(errors, "source.excludeRegex")} />
        </div>
      </div>

      <div className="mt-3 grid gap-3 sm:grid-cols-2">
        <div>
          <div className="text-[12px] text-muted">限定订阅（不选表示全部）</div>
          {subscriptions.length === 0 ? (
            <p className="mt-1 text-[12px] text-muted/70">还没有订阅</p>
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
                    {sub.name || "未命名订阅"}
                  </button>
                );
              })}
            </div>
          )}
        </div>
        <div>
          <div className="text-[12px] text-muted">限定协议（不选表示全部）</div>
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
          <span className="text-[12px] text-muted">手动补充节点</span>
          <select
            value={nodeToAdd}
            onChange={(e) => setNodeToAdd(e.target.value)}
            className="rounded-lg border border-line bg-panel-2 px-2 py-1 text-[12px] outline-none focus:border-accent"
          >
            <option value="">选择要补充的节点…</option>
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
            + 补充
          </button>
          {manualIDs.length > 0 && (
            <span className="ml-auto text-[11px] text-muted">已固定 {manualIDs.length} 个</span>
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
                  {node ? node.name : "已停用/不存在"}
                  <button
                    type="button"
                    aria-label="移除固定节点"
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
          <label className="text-[12px] text-muted">默认选中节点</label>
          <select
            value={(group.defaultNodeId && previewNodes.some((n) => n.id === group.defaultNodeId) ? group.defaultNodeId : "") ?? ""}
            onChange={(e) => onChange({ ...group, defaultNodeId: e.target.value })}
            className="max-w-64 rounded-lg border border-line bg-panel-2 px-2 py-1 text-[12px] outline-none focus:border-accent"
          >
            <option value="">组内第一个节点</option>
            {previewNodes.map((n) => (
              <option key={n.id} value={n.id}>
                {n.name}
              </option>
            ))}
          </select>
          <span className="text-[11px] text-muted">运行时可随时在总览页切换</span>
        </div>
      )}

      <div className="mt-3 rounded-lg border border-line bg-panel-2/40 px-3 py-2">
        <div className="flex items-center gap-2 text-[12px]">
          <span className="text-muted">命中节点预览</span>
          <span className={`font-medium ${previewNodes.length === 0 ? "text-red-600 dark:text-red-400" : "text-fg"}`}>
            {previewNodes.length}
          </span>
          <span className="text-muted">个</span>
        </div>
        {previewNodes.length === 0 ? (
          <p className="mt-1 text-[12px] text-red-600 dark:text-red-400">
            {fieldError(errors, "source") ? "没有匹配到任何启用的节点，请检查包含/排除正则或先启用节点。" : "正在计算…"}
          </p>
        ) : (
          <div className="mt-1.5 flex flex-wrap gap-1.5">
            {previewNodes.slice(0, 40).map((n) => (
              <span key={n.id} className="rounded bg-panel px-1.5 py-0.5 text-[11px]">
                {n.name}
                <span className="ml-1 text-muted">{protocolLabel(n.protocol)}</span>
              </span>
            ))}
            {previewNodes.length > 40 && <span className="text-[11px] text-muted">…共 {previewNodes.length} 个</span>}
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
          title="拖动调整顺序"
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
        <label className="flex shrink-0 items-center gap-1.5 text-[12px] text-muted" title="启用 / 停用">
          <input
            type="checkbox"
            checked={rule.enabled}
            onChange={(e) => onChange({ ...rule, enabled: e.target.checked })}
            className="accent-[var(--color-accent)]"
          />
          {rule.enabled ? "启用" : "停用"}
        </label>
        <button type="button" onClick={onToggleExpand} className={smallBtnCls}>
          {expanded ? "收起" : "编辑"}
        </button>
        <button type="button" onClick={onDuplicate} className={smallBtnCls} title="复制规则">
          复制
        </button>
        <button
          type="button"
          onClick={() => onMove(-1)}
          disabled={index === 0}
          className={smallBtnCls}
          title="上移"
          aria-label="上移"
        >
          ↑
        </button>
        <button
          type="button"
          onClick={() => onMove(1)}
          disabled={index === total - 1}
          className={smallBtnCls}
          title="下移"
          aria-label="下移"
        >
          ↓
        </button>
        <button type="button" onClick={onRemove} className={dangerBtnCls}>
          删除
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

  const save = useCallback(async (): Promise<StrategyDetail | null> => {
    if (!draft) return null;
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const res = await StrategiesService.save(draft);
      setValidation(res.detail.validation);
      if (!res.ok) {
        setDetail(res.detail);
        setDraft(res.detail.strategy);
        setShowErrors(true);
        setError(res.error ?? "保存失败，请根据提示修改");
        return null;
      }
      setDetail(res.detail);
      setLoaded(res.detail.strategy);
      setDraft(res.detail.strategy);
      setShowErrors(false);
      setNotice("已保存");
      await loadList();
      return res.detail;
    } catch (e) {
      setError(errorMessage(e));
      return null;
    } finally {
      setBusy(false);
    }
  }, [draft, loadList]);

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
      setNotice("已设为当前策略");
      await loadList();
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  }, [dirty, loadList, save, selectedID]);

  const copyStrategy = useCallback(async () => {
    if (!selectedID) return;
    if (dirty && !window.confirm("当前修改尚未保存，复制将使用已保存的版本。继续吗？")) return;
    setBusy(true);
    setError(null);
    try {
      const d = await StrategiesService.copy(selectedID);
      await loadList();
      await openStrategy(d.strategy.id);
      setNotice(`已复制为「${d.strategy.name}」`);
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  }, [dirty, loadList, openStrategy, selectedID]);

  const restoreBuiltin = useCallback(async () => {
    if (!selectedID) return;
    if (!window.confirm("确定把内置策略恢复为默认内容吗？你的修改将丢失。")) return;
    setBusy(true);
    setError(null);
    try {
      const d = await StrategiesService.restoreBuiltin(selectedID);
      setDetail(d);
      setLoaded(d.strategy);
      setDraft(d.strategy);
      setValidation(d.validation);
      setShowErrors(false);
      setNotice("已恢复默认");
      await loadList();
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  }, [loadList, selectedID]);

  const deleteStrategy = useCallback(async () => {
    if (!selectedID) return;
    if (!window.confirm("确定删除这个自定义策略吗？此操作不可撤销。")) return;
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
      if (dirty && !window.confirm("有尚未保存的修改，确定放弃并切换吗？")) return;
      await openStrategy(id);
    },
    [dirty, openStrategy, selectedID],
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
        { id: localID("g"), name: "新代理组", source: { includeRegex: [".*"] }, mode: "select", options: {} },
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
        title="策略"
        subtitle="一套策略由代理组与路由规则组成。内置「规则 / 全局 / 直连」与自定义策略结构相同，可编辑、恢复默认或复制。"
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
                    当前
                  </span>
                )}
                <span className="ml-auto shrink-0 rounded bg-panel-2 px-1.5 py-0.5 text-[10px] text-muted">
                  {s.builtin ? (s.edited ? "内置·已修改" : "内置") : "自定义"}
                </span>
              </div>
              {s.description && <p className="mt-1 line-clamp-2 text-[12px] leading-relaxed text-muted">{s.description}</p>}
              <p className="mt-1.5 text-[11px] text-muted">
                {s.groupCount} 个代理组 · {s.ruleCount} 条规则
              </p>
              {s.id === selectedID && dirty && <p className="mt-1 text-[11px] text-amber-600 dark:text-amber-400">有未保存的修改</p>}
            </button>
          ))}
          <p className="px-1 pt-1 text-[11px] leading-relaxed text-muted">
            想创建自定义策略？在右侧点「复制」以当前策略为模板。
          </p>
        </aside>

        {/* Editor */}
        {!draft ? (
          <div className="rounded-[var(--radius-card)] border border-dashed border-line p-10 text-center text-[13px] text-muted">
            加载中…
          </div>
        ) : (
          <div className="min-w-0 space-y-4">
            <section className="rounded-[var(--radius-card)] border border-line bg-panel p-4">
              <div className="flex flex-wrap items-center gap-2">
                <input
                  value={draft.name}
                  onChange={(e) => updateDraft((s) => ({ ...s, name: e.target.value }))}
                  placeholder="策略名称"
                  aria-label="策略名称"
                  className={`${inputCls} max-w-60 text-[15px] font-semibold`}
                />
                {detail?.active && (
                  <span className="rounded-full bg-emerald-500/15 px-2 py-0.5 text-[11px] font-medium text-emerald-700 dark:text-emerald-400">
                    当前生效
                  </span>
                )}
                {selectedSummary?.builtin ? (
                  <span className="rounded bg-panel-2 px-2 py-0.5 text-[11px] text-muted">
                    内置策略{detail?.edited ? "（已修改）" : ""}
                  </span>
                ) : (
                  <span className="rounded bg-panel-2 px-2 py-0.5 text-[11px] text-muted">自定义策略</span>
                )}
                {dirty && <span className="text-[12px] text-amber-600 dark:text-amber-400">未保存</span>}
                <div className="ml-auto flex flex-wrap gap-2">
                  {!detail?.active && (
                    <button type="button" disabled={busy} onClick={() => void activate()} className={`${smallBtnCls} px-3`}>
                      {dirty ? "保存并激活" : "激活"}
                    </button>
                  )}
                  <button type="button" disabled={busy || !dirty} onClick={() => void save()} className={primaryBtnCls}>
                    {busy ? "处理中…" : "保存"}
                  </button>
                </div>
              </div>
              <input
                value={draft.description ?? ""}
                onChange={(e) => updateDraft((s) => ({ ...s, description: e.target.value }))}
                placeholder="一句话说明这个策略做什么（可选）"
                aria-label="策略说明"
                className={`${inputCls} mt-2 text-[12px]`}
              />
              {validation && !validation.valid && !showErrors && (
                <p className="mt-1.5 text-[12px] text-amber-600 dark:text-amber-400">
                  草稿有 {validation.errors.length} 处问题，保存时会逐项定位。
                </p>
              )}
              <div className="mt-2 flex flex-wrap gap-2">
                <button type="button" disabled={busy} onClick={() => void copyStrategy()} className={smallBtnCls}>
                  复制为新策略
                </button>
                {canRestore && (
                  <button type="button" disabled={busy} onClick={() => void restoreBuiltin()} className={smallBtnCls}>
                    恢复默认
                  </button>
                )}
                {selectedSummary && !selectedSummary.builtin && (
                  <button type="button" disabled={busy} onClick={() => void deleteStrategy()} className={dangerBtnCls}>
                    删除策略
                  </button>
                )}
              </div>
            </section>

            {showErrors && validation && !validation.valid && (
              <section className="rounded-[var(--radius-card)] border border-red-500/40 bg-red-500/5 p-3">
                <div className="text-[13px] font-medium text-red-600 dark:text-red-400">
                  有 {validation.errors.length} 处需要修改：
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
                            ? `代理组 ${e.index + 1}：`
                            : e.section === "rule"
                              ? `规则 ${e.index + 1}：`
                              : e.section === "final"
                                ? "默认出口："
                                : "基本信息："}
                        </span>
                        {e.message}
                      </button>
                    </li>
                  ))}
                </ul>
              </section>
            )}

            <div className="flex items-center gap-1 rounded-lg border border-line bg-panel-2 p-0.5">
              {(
                [
                  ["groups", `代理组（${draft.groups.length}）`],
                  ["rules", `路由规则（${draft.rules.length}）`],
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
                    这个策略没有代理组，规则只能直连或拒绝。需要分流到节点时请先新建代理组。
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
                  + 新建代理组
                </button>
              </div>
            )}

            {tab === "rules" && (
              <div className="space-y-2.5">
                <p className="text-[12px] text-muted">
                  规则从上到下依次匹配，命中第一条后按它的动作转发；可拖动左侧 ⋮⋮ 调整顺序。
                </p>
                {draft.rules.length === 0 && (
                  <div className="rounded-[var(--radius-card)] border border-dashed border-line p-8 text-center text-[13px] text-muted">
                    还没有规则，所有流量都会使用下面的默认出口。
                  </div>
                )}
                {draft.rules.length > 0 && (
                  <div className="flex flex-wrap items-center gap-2">
                    <input
                      value={ruleQuery}
                      onChange={(e) => setRuleQuery(e.target.value)}
                      placeholder="搜索规则（域名、关键词、动作…）"
                      className={`${inputCls} max-w-64 py-1 text-[12px]`}
                    />
                    <select
                      value={ruleAction}
                      onChange={(e) => setRuleAction(e.target.value)}
                      className="rounded-lg border border-line bg-panel-2 px-2 py-1 text-[12px] outline-none focus:border-accent"
                    >
                      <option value="all">全部动作</option>
                      <option value="proxy">走代理组</option>
                      <option value="direct">直连</option>
                      <option value="reject">拒绝</option>
                    </select>
                    {(ruleQuery || ruleAction !== "all") && (
                      <span className="text-[12px] text-muted">
                        显示 {visibleRules.length} / {draft.rules.length} 条
                      </span>
                    )}
                  </div>
                )}
                {draft.rules.length > 0 && visibleRules.length === 0 && (
                  <div className="rounded-[var(--radius-card)] border border-dashed border-line p-6 text-center text-[12px] text-muted">
                    没有符合筛选条件的规则。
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
                  + 添加规则
                </button>

                <section
                  id="final-card"
                  className={`mt-4 rounded-[var(--radius-card)] border bg-panel p-4 ${
                    showErrors && validation?.errors.some((e) => e.section === "final") ? "border-red-500/50" : "border-line"
                  }`}
                >
                  <div className="text-[13px] font-medium">默认出口</div>
                  <p className="mt-0.5 text-[12px] text-muted">以上规则都没有命中时，流量走这里。</p>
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
