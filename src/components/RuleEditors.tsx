import type { Action, Group, Match } from "../mygo";
import { MATCH_TYPES, convertMatchType, emptyMatch, matchTypeMeta } from "../lib/strategy";
import { t } from "../lib/i18n";

export const inputCls =
  "w-full rounded-lg border border-line bg-panel-2 px-2.5 py-1.5 text-[13px] outline-none transition-colors placeholder:text-muted/70 focus:border-accent";
export const smallBtnCls =
  "rounded-lg border border-line bg-panel-2 px-2 py-1 text-[12px] text-muted transition-colors hover:text-fg disabled:cursor-not-allowed disabled:opacity-40";
export const primaryBtnCls =
  "rounded-lg bg-accent px-3 py-1.5 text-[13px] font-medium text-white transition-opacity hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-50";
export const dangerBtnCls =
  "rounded-lg border border-red-500/30 px-2 py-1 text-[12px] text-red-600 transition-colors hover:bg-red-500/10 disabled:cursor-not-allowed disabled:opacity-40 dark:text-red-400";

function linesValues(text: string): string[] {
  return text.split(/\r?\n/);
}

// ---------- Match editor ----------

export function MatchEditor({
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
  const types = allowLogical ? MATCH_TYPES : MATCH_TYPES.filter((mt) => mt.type !== "logical");

  const setValues = (vals: string[]) => onChange({ ...match, values: vals });

  return (
    <div className="space-y-2.5">
      <div className="flex flex-wrap items-center gap-2">
        <label className="text-[12px] text-muted">{t("条件类型")}</label>
        <select
          value={match.type}
          onChange={(e) => onChange(convertMatchType(match, e.target.value))}
          className="rounded-lg border border-line bg-panel-2 px-2 py-1 text-[13px] outline-none focus:border-accent"
        >
          {types.map((mt) => (
            <option key={mt.type} value={mt.type}>
              {t(mt.label)}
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
          {meta.hint && <p className="mt-1 text-[11px] text-muted">{t(meta.hint)}</p>}
          {match.type === "ip_cidr" && (
            <label className="mt-1.5 flex items-center gap-2 text-[12px] text-muted">
              <input
                type="checkbox"
                checked={!!match.noResolve}
                onChange={(e) => onChange({ ...match, noResolve: e.target.checked })}
                className="accent-[var(--color-accent)]"
              />
              {t("不解析域名后匹配（no-resolve，避免触发 DNS 解析）")}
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
          {meta.hint && <p className="mt-1 text-[11px] text-muted">{t(meta.hint)}</p>}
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
                ["and", t("AND 同时满足")],
                ["or", t("OR 满足任一")],
                ["not", t("NOT 不满足")],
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
                <span className="text-[11px] text-muted">{t("子条件 {n}", { n: i + 1 })}</span>
                <button
                  type="button"
                  onClick={() => onChange({ ...match, rules: (match.rules ?? []).filter((_, j) => j !== i) })}
                  className={smallBtnCls}
                >
                  {t("移除")}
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
              {t("+ 添加子条件")}
            </button>
          )}
          {(match.op ?? "and") === "and" && (match.rules ?? []).length < 2 && (
            <p className="text-[11px] text-amber-600 dark:text-amber-400">{t("AND 至少需要两个子条件。")}</p>
          )}
        </div>
      )}
    </div>
  );
}

// ---------- Action editor ----------

export function ActionEditor({
  action,
  groups,
  allowReject,
  onChange,
  error,
}: {
  action: Action;
  groups: Group[];
  allowReject: boolean;
  onChange: (a: Action) => void;
  error?: string;
}) {
  const options: { type: string; label: string }[] = [
    { type: "proxy", label: t("走代理组") },
    { type: "direct", label: t("直连") },
    ...(allowReject ? [{ type: "reject", label: t("拒绝") }] : []),
  ];
  // If the referenced group vanished (e.g. deleted), fall back to no selection
  // so the select stays controlled.
  const groupExists = groups.some((g) => g.id === action.groupId);
  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center gap-1.5">
        <span className="mr-1 text-[12px] text-muted">{t("动作")}</span>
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
            {!groupExists && <option value="">{t("请选择代理组")}</option>}
            {groups.map((g) => (
              <option key={g.id} value={g.id}>
                {g.name || t("未命名组")}
              </option>
            ))}
          </select>
        )}
      </div>
      {action.type === "proxy" && groups.length === 0 && (
        <p className="text-[11px] text-amber-600 dark:text-amber-400">{t("当前策略还没有代理组，请先在「代理组」中新建。")}</p>
      )}
      {error && <p className="text-[11px] text-red-600 dark:text-red-400">{error}</p>}
    </div>
  );
}

