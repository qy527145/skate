import { useEffect, useState } from "react";
import { RuleSetService, type Action, type Match, type RuleSet } from "../mygo";
import { MATCH_TYPES, convertMatchType, emptyMatch, matchTypeMeta, type GroupRef } from "../lib/strategy";
import { t } from "../lib/i18n";
import { useRuleSetList, useRuleSetNames } from "../lib/ruleSetNames";
import { Icon } from "./Icon";
import { Badge, Select, Spinner, cn, dangerBtnCls, inputCls, primaryBtnCls, smBtn, smallBtnCls } from "./ui";
import { errorMessage } from "../lib/format";

export { dangerBtnCls, inputCls, primaryBtnCls, smallBtnCls };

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
        <label className="text-[12px] font-medium text-muted">{t("条件类型")}</label>
        <Select
          value={match.type}
          onChange={(e) => onChange(convertMatchType(match, e.target.value))}
          className="w-44"
        >
          {types.map((mt) => (
            <option key={mt.type} value={mt.type}>
              {t(mt.label)}
            </option>
          ))}
        </Select>
      </div>

      {meta.kind === "values" && (
        <div>
          <textarea
            rows={meta.type === "ip_cidr" || meta.type === "ip_suffix" || meta.type === "ip_wildcard" || meta.type === "ip_port" || meta.type === "port" || meta.type === "port_range" ? 2 : 3}
            value={(match.values ?? []).join("\n")}
            onChange={(e) => setValues(linesValues(e.target.value))}
            placeholder={meta.placeholder}
            className={cn(inputCls, "resize-y font-mono text-[12px]")}
          />
          {meta.hint && <p className="mt-1.5 text-[11px] leading-relaxed text-faint">{t(meta.hint)}</p>}
          {(match.type === "ip_cidr" || match.type === "ip_suffix" || match.type === "ip_wildcard" || match.type === "ip_port") && (
            <label className="mt-2 flex items-center gap-2 text-[12px] text-muted">
              <input
                type="checkbox"
                checked={!!match.noResolve}
                onChange={(e) => onChange({ ...match, noResolve: e.target.checked })}
                className="size-3.5 accent-[var(--color-accent)]"
              />
              {t("不解析域名后匹配（no-resolve，避免触发 DNS 解析）")}
            </label>
          )}
        </div>
      )}

      {meta.kind === "value" && match.type === "rule_set" && (
        <RuleSetSelect value={match.value ?? ""} onChange={(value) => onChange({ ...match, value })} hint={meta.hint} />
      )}

      {meta.kind === "value" && match.type !== "rule_set" && (
        <div>
          <input
            value={match.value ?? ""}
            onChange={(e) => onChange({ ...match, value: e.target.value })}
            placeholder={meta.placeholder}
            className={cn(inputCls, "font-mono")}
          />
          {meta.hint && <p className="mt-1.5 text-[11px] leading-relaxed text-faint">{t(meta.hint)}</p>}
        </div>
      )}

      {meta.kind === "network" && (
        <div className="flex gap-1.5">
          {["tcp", "udp"].map((proto) => {
            const checked = (match.values ?? []).includes(proto);
            return (
              <button
                key={proto}
                type="button"
                aria-pressed={checked}
                onClick={() => {
                  const cur = match.values ?? [];
                  const next = checked ? cur.filter((v) => v !== proto) : [...cur, proto];
                  setValues(next);
                }}
                className={cn(
                  "rounded-lg border px-3 py-1.5 text-[12px] font-medium transition-colors",
                  checked
                    ? "border-accent/50 bg-accent/10 text-accent"
                    : "border-line-strong bg-panel-2/50 text-muted hover:text-fg",
                )}
              >
                {proto.toUpperCase()}
              </button>
            );
          })}
        </div>
      )}

      {meta.kind === "logical" && (
        <div className="space-y-2.5 rounded-xl border border-line bg-panel-2/40 p-3">
          <div className="inline-flex flex-wrap items-center gap-0.5 rounded-lg border border-line bg-panel/70 p-0.5">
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
                aria-pressed={(match.op ?? "and") === op}
                onClick={() => {
                  const rules = match.rules ?? [];
                  onChange({
                    ...match,
                    op,
                    rules:
                      op === "not"
                        ? rules.slice(0, 1)
                        : rules.length < 2
                          ? [...rules, emptyMatch("domain_suffix")]
                          : rules,
                  });
                }}
                className={cn(
                  "rounded-md px-2.5 py-1 text-[12px] font-medium transition-colors",
                  (match.op ?? "and") === op ? "bg-panel text-fg shadow-sm ring-1 ring-line-strong" : "text-muted hover:text-fg",
                )}
              >
                {label}
              </button>
            ))}
          </div>
          {(match.rules ?? []).map((sub, i) => (
            <div key={i} className="rounded-xl border border-line bg-panel p-3">
              <div className="mb-2 flex items-center justify-between">
                <span className="text-[11px] font-medium text-muted">{t("子条件 {n}", { n: i + 1 })}</span>
                <button
                  type="button"
                  onClick={() => onChange({ ...match, rules: (match.rules ?? []).filter((_, j) => j !== i) })}
                  className={cn(smallBtnCls, smBtn)}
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
              className={cn(smallBtnCls, smBtn)}
            >
              <Icon name="plus" className="size-3" />
              {t("添加子条件")}
            </button>
          )}
          {(match.op ?? "and") === "and" && (match.rules ?? []).length < 2 && (
            <p className="text-[11px] text-warn">{t("AND 至少需要两个子条件。")}</p>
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
  groups: GroupRef[];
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
      <div className="flex flex-wrap items-center gap-2">
        <span className="text-[12px] font-medium text-muted">{t("动作")}</span>
        <div className="inline-flex flex-wrap items-center gap-0.5 rounded-lg border border-line bg-panel-2/60 p-0.5">
          {options.map((o) => (
            <button
              key={o.type}
              type="button"
              aria-pressed={action.type === o.type}
              onClick={() =>
                onChange({
                  type: o.type,
                  groupId:
                    o.type === "proxy"
                      ? (groups.find((g) => g.id === action.groupId)?.id ?? groups[0]?.id ?? "")
                      : "",
                })
              }
              className={cn(
                "rounded-md px-2.5 py-1 text-[12px] font-medium transition-colors",
                action.type === o.type
                  ? o.type === "reject"
                    ? "bg-danger/10 text-danger shadow-sm ring-1 ring-danger/30"
                    : "bg-panel text-fg shadow-sm ring-1 ring-line-strong"
                  : "text-muted hover:text-fg",
              )}
            >
              {o.label}
            </button>
          ))}
        </div>
        {action.type === "proxy" && (
          <Select
            value={groupExists ? action.groupId : ""}
            onChange={(e) => onChange({ ...action, groupId: e.target.value })}
            className="w-44"
          >
            {!groupExists && <option value="">{t("请选择代理组")}</option>}
            {groups.map((g) => (
              <option key={g.id} value={g.id}>
                {g.name || t("未命名组")}
              </option>
            ))}
          </Select>
        )}
      </div>
      {action.type === "proxy" && groups.length === 0 && (
        <p className="text-[11px] text-warn">{t("还没有可用的代理组，请先到「代理组」页创建。")}</p>
      )}
      {error && <p className="text-[11px] text-danger">{error}</p>}
    </div>
  );
}


// ---------- Rule set select ----------

function RuleSetSelect({
  value,
  onChange,
  hint,
}: {
  value: string;
  onChange: (v: string) => void;
  hint?: string;
}) {
  const sets = useRuleSetList();
  const names = useRuleSetNames();
  const list = sets ?? [];
  const loading = sets === null;
  const known = value !== "" && list.some((r) => r.id === value);
  const [detailOpen, setDetailOpen] = useState(false);
  const [detail, setDetail] = useState<RuleSet | null>(null);
  const [detailLoading, setDetailLoading] = useState(false);
  const [detailError, setDetailError] = useState<string | null>(null);

  useEffect(() => {
    if (!detailOpen || !value) {
      setDetail(null);
      setDetailError(null);
      return;
    }
    let alive = true;
    setDetail(null);
    setDetailLoading(true);
    setDetailError(null);
    RuleSetService.preview(value, 80)
      .then((rs) => {
        if (alive) setDetail(rs);
      })
      .catch((e) => {
        if (alive) setDetailError(errorMessage(e));
      })
      .finally(() => {
        if (alive) setDetailLoading(false);
      });
    return () => {
      alive = false;
    };
  }, [detailOpen, value]);

  const sourceType = detail?.source?.type ?? "";
  const sourceLine =
    sourceType === "remote"
      ? (detail?.source?.url ?? "")
      : sourceType === "local"
        ? (detail?.source?.path ?? "")
        : (detail?.source?.note ?? "");
  const sourceLabel =
    sourceType === "remote"
      ? t("远程")
      : sourceType === "local"
        ? t("本地")
        : sourceType === "builtin"
          ? t("内置")
          : t("手动");
  const sourceTone = sourceType === "remote" ? "accent" : sourceType === "local" ? "warn" : "neutral";

  return (
    <div>
      <div className="flex items-center gap-2">
        <Select value={value} onChange={(e) => onChange(e.target.value)} className="min-w-0 flex-1 font-mono">
          <option value="">{t("请选择规则集")}</option>
          {loading && value && (
            <option value={value}>
              {names[value] ? t("规则集「{name}」", { name: names[value] }) : t("加载中…")}
            </option>
          )}
          {!loading && !known && value && <option value={value}>{t("{id}（未找到）", { id: value })}</option>}
          {list.map((r) => (
            <option key={r.id} value={r.id}>
              {r.name} · {r.kind === "ipcidr" ? "IP" : "域名"} · {r.entryCount ?? 0} {t("条")}
            </option>
          ))}
        </Select>
        <button
          type="button"
          disabled={!value || loading}
          onClick={() => setDetailOpen((v) => !v)}
          aria-expanded={detailOpen}
          className={cn(smallBtnCls, smBtn, "shrink-0", detailOpen && "border-accent/40 text-accent")}
        >
          <Icon name="info" className="size-3.5" />
          {detailOpen ? t("收起") : t("详情")}
        </button>
      </div>
      {detailOpen && value && (
        <div className="mt-2 rounded-lg border border-line bg-panel-2/25 p-3">
          {detailLoading && !detail ? (
            <p className="flex items-center gap-1.5 text-[11.5px] text-muted">
              <Spinner className="size-3" />
              {t("加载规则集详情…")}
            </p>
          ) : detailError ? (
            <p className="text-[11.5px] text-danger">{detailError}</p>
          ) : detail ? (
            <>
              <div className="flex flex-wrap items-center gap-1.5">
                <span className="text-[12.5px] font-medium text-fg">{detail.name}</span>
                <Badge tone={detail.kind === "ipcidr" ? "warn" : "cyan"}>
                  {detail.kind === "ipcidr" ? t("IP 段") : t("域名")}
                </Badge>
                <Badge tone="neutral">{t("{n} 条", { n: detail.entryCount ?? 0 })}</Badge>
                <Badge tone={sourceTone}>{sourceLabel}</Badge>
                {detail.enabled === false && <Badge>{t("已停用")}</Badge>}
                <span className="ml-auto font-mono text-[10.5px] text-faint">{detail.id}</span>
              </div>
              {sourceLine && (
                <p
                  className="mt-1 truncate font-mono text-[10.5px] text-faint"
                  title={sourceLine}
                >
                  {t("来源：")}
                  {sourceLine}
                </p>
              )}
              <p className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-0.5 text-[10.5px] text-faint">
                {detail.source?.format && detail.source.format !== "auto" && (
                  <span>{t("格式：{format}", { format: detail.source.format })}</span>
                )}
                {detail.updatedAt ? (
                  <span>
                    {t("更新于 {time}", { time: new Date(detail.updatedAt * 1000).toLocaleString() })}
                  </span>
                ) : null}
              </p>
              <div className="mt-2 border-t border-line pt-2">
                <div className="mb-1 flex items-center justify-between gap-2 text-[10.5px] text-faint">
                  <span>{t("规则条目预览")}</span>
                  <span className="font-mono">
                    {t("显示 {shown} / 共 {total} 条", {
                      shown: detail.entries?.length ?? 0,
                      total: detail.entryCount ?? 0,
                    })}
                  </span>
                </div>
                {(detail.entries?.length ?? 0) > 0 ? (
                  <ul className="grid max-h-44 grid-cols-1 gap-x-4 gap-y-0.5 overflow-y-auto pr-1 font-mono text-[11px] leading-relaxed text-muted sm:grid-cols-2">
                    {(detail.entries ?? []).map((entry, i) => (
                      <li key={`${entry}-${i}`} className="truncate" title={entry}>
                        {entry}
                      </li>
                    ))}
                  </ul>
                ) : (
                  <p className="text-[11px] text-faint">{t("（暂无条目）")}</p>
                )}
              </div>
            </>
          ) : null}
        </div>
      )}
      {list.length === 0 && sets && (
        <p className="mt-1.5 text-[11px] text-faint">
          {t("还没有规则集，请先到「规则集」页创建或启用。")}
        </p>
      )}
      {hint && <p className="mt-1.5 text-[11px] leading-relaxed text-faint">{t(hint)}</p>}
    </div>
  );
}
