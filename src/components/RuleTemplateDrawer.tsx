import { useEffect, useMemo, useState } from "react";
import { RuleTemplateService, type RuleTemplate, type Strategy, type StrategyDetail } from "../mygo";
import { Modal } from "./Modal";
import { Icon } from "./Icon";
import { Badge, Spinner, cn, inputCls, primaryBtnCls, smallBtnCls, type Tone } from "./ui";
import { describeRule, type GroupRef } from "../lib/strategy";
import { useRuleSetNames } from "../lib/ruleSetNames";
import { errorMessage } from "../lib/format";
import { t } from "../lib/i18n";

const CATEGORY_ORDER = ["cn", "ads", "ai", "google", "streaming", "dev", "lan", "custom"];

const CATEGORY_TONE: Record<string, Tone> = {
  cn: "ok",
  ads: "danger",
  ai: "accent",
  google: "accent",
  streaming: "cyan",
  dev: "neutral",
  lan: "warn",
  custom: "accent",
};

/**
 * RuleTemplateDrawer lists the rule template library for the strategy being
 * edited, lets the user pick several templates and appends them in one save
 * (or copies a built-in strategy first).
 */
export function RuleTemplateDrawer({
  open,
  onClose,
  strategy,
  strategyID,
  groups,
  builtin,
  onApplied,
}: {
  open: boolean;
  onClose: () => void;
  strategy: Strategy;
  strategyID: string;
  groups: GroupRef[];
  builtin: boolean;
  onApplied: (detail: StrategyDetail, message: string) => void;
}) {  const ruleSetNames = useRuleSetNames();

  const [templates, setTemplates] = useState<RuleTemplate[] | null>(null);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [filter, setFilter] = useState("all");
  const [position, setPosition] = useState<"last" | "first">("first");
  const [copyBuiltin, setCopyBuiltin] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const strategyKey = useMemo(() => JSON.stringify(strategy), [strategy]);

  useEffect(() => {
    if (!open) return;
    let alive = true;
    setError(null);
    RuleTemplateService.list(strategyID, strategy)
      .then((list) => {
        if (!alive) return;
        setTemplates(list);
        setSelected((prev) => {
          // Drop selections that no longer exist.
          const ids = new Set(list.map((x) => x.id));
          return new Set([...prev].filter((id) => ids.has(id)));
        });
      })
      .catch((e) => {
        if (alive) setError(errorMessage(e));
      });
    return () => {
      alive = false;
    };
  }, [open, strategyID, strategyKey, strategy]);

  const categories = useMemo(() => {
    if (!templates) return [];
    const present = new Set(templates.map((x) => x.category));
    return CATEGORY_ORDER.filter((c) => present.has(c));
  }, [templates]);

  const visible = useMemo(() => {
    const list = templates ?? [];
    return filter === "all" ? list : list.filter((x) => x.category === filter);
  }, [templates, filter]);

  const toggle = (id: string) => {
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };

  const apply = async () => {
    if (selected.size === 0) return;
    setSaving(true);
    setError(null);
    try {
      const ordered = (templates ?? []).filter((x) => selected.has(x.id)).map((x) => x.id);
      const res = await RuleTemplateService.apply(strategyID, ordered, copyBuiltin, position);
      const added = res.added?.length ?? 0;
      const dup = res.duplicate?.length ?? 0;
      const skipped = res.skipped?.length ?? 0;
      let msg = added > 0 ? t("已添加 {n} 条模板规则", { n: added }) : t("没有添加新的规则");
      if (dup > 0) msg += "，" + t("{n} 条已存在已跳过", { n: dup });
      if (skipped > 0) msg += "，" + t("{n} 条不可用已跳过", { n: skipped });
      onApplied(res.detail, msg);
      onClose();
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setSaving(false);
    }
  };

  if (!open) return null;

  return (
    <Modal
      title={t("从模板添加规则")}
      onClose={saving ? () => {} : onClose}
      footer={
        <>
          <button type="button" onClick={onClose} disabled={saving} className={smallBtnCls}>
            {t("取消")}
          </button>
          <button
            type="button"
            disabled={saving || selected.size === 0}
            onClick={() => void apply()}
            className={primaryBtnCls}
          >
            {saving ? <Spinner className="border-white/40 border-t-white" /> : <Icon name="plus" className="size-3.5" />}
            {saving ? t("保存中…") : t("添加选中规则（{n}）", { n: selected.size })}
          </button>
        </>
      }
    >
      <div className="space-y-3.5">
        <p className="text-[12px] leading-relaxed text-muted">
          {t("模板是常见的分流规则组合（国内直连、广告拦截、AI 与流媒体走代理等）。勾选后追加到当前路由策略并自动保存，可随时再调整顺序或删除。")}
        </p>

        <div className="flex flex-wrap items-center gap-1.5">
          {(["all", ...categories] as const).map((c) => (
            <button
              key={c}
              type="button"
              onClick={() => setFilter(c)}
              aria-pressed={filter === c}
              className={cn(
                "rounded-full border px-2.5 py-1 text-[11px] font-medium transition-colors",
                filter === c
                  ? "border-accent/50 bg-accent/10 text-accent"
                  : "border-line bg-panel-2/50 text-muted hover:text-fg",
              )}
            >
              {c === "all" ? t("全部") : (templates?.find((x) => x.category === c)?.categoryLabel ?? c)}
            </button>
          ))}
        </div>

        <div className="max-h-80 space-y-1.5 overflow-y-auto pr-1">
          {templates === null && (
            <p className="flex items-center gap-2 py-6 text-center text-[12px] text-muted">
              <Spinner /> {t("加载中…")}
            </p>
          )}
          {visible.map((tpl) => {
            const checked = selected.has(tpl.id);
            const disabled = !!tpl.missingRuleSet;
            const desc = describeRule({ id: tpl.id, enabled: true, match: tpl.match, action: tpl.action }, groups, ruleSetNames);
            return (
              <label
                key={tpl.id}
                className={cn(
                  "flex cursor-pointer items-start gap-3 rounded-xl border p-3 transition-colors",
                  disabled
                    ? "cursor-not-allowed border-line bg-panel-2/20 opacity-55"
                    : checked
                      ? "border-accent/50 bg-accent/[0.06]"
                      : "border-line bg-panel-2/30 hover:border-line-strong",
                )}
              >
                <input
                  type="checkbox"
                  checked={checked}
                  disabled={disabled}
                  onChange={() => toggle(tpl.id)}
                  className="mt-0.5 size-3.5 shrink-0 accent-[var(--color-accent)]"
                />
                <span className="min-w-0 flex-1">
                  <span className="flex flex-wrap items-center gap-1.5">
                    <span className="text-[13px] font-medium text-fg">{tpl.title}</span>
                    <Badge tone={CATEGORY_TONE[tpl.category] ?? "neutral"}>{tpl.categoryLabel}</Badge>
                    {disabled && <Badge tone="warn">{t("规则集缺失")}</Badge>}
                  </span>
                  <span className="mt-0.5 block text-[11px] leading-relaxed text-muted">{tpl.description}</span>
                  <span className="mt-1 block font-mono text-[11px] leading-relaxed text-faint">{desc}</span>
                  {tpl.missingRuleSet && (
                    <span className="mt-0.5 block text-[11px] text-warn">
                      {t("引用的规则集 {id} 不存在或已停用，请先到「规则集」页启用。", { id: tpl.missingRuleSet })}
                    </span>
                  )}
                </span>
              </label>
            );
          })}
        </div>

        <div className="grid gap-3 rounded-xl border border-line bg-panel-2/30 p-3 sm:grid-cols-2">
          <div>
            <div className="mb-1.5 text-[12px] font-medium text-muted">{t("插入位置")}</div>
            <div className="flex gap-1.5">
              {(
                [
                  ["last", t("追加到末尾")],
                  ["first", t("插到最前")],
                ] as const
              ).map(([pos, label]) => (
                <button
                  key={pos}
                  type="button"
                  aria-pressed={position === pos}
                  onClick={() => setPosition(pos)}
                  className={cn(
                    "rounded-lg border px-2.5 py-1 text-[12px] font-medium transition-colors",
                    position === pos
                      ? "border-accent/50 bg-accent/10 text-accent"
                      : "border-line-strong bg-panel-2/50 text-muted hover:text-fg",
                  )}
                >
                  {label}
                </button>
              ))}
            </div>
          </div>
          {builtin && (
            <label className="flex items-start gap-2 text-[12px] text-muted">
              <input
                type="checkbox"
                checked={copyBuiltin}
                onChange={(e) => setCopyBuiltin(e.target.checked)}
                className="mt-0.5 size-3.5 shrink-0 accent-[var(--color-accent)]"
              />
              <span>{t("复制为自定义路由策略后再添加（不改动内置路由策略）")}</span>
            </label>
          )}
        </div>

        {error && (
          <p className={cn(inputCls, "border-danger/30 bg-danger/8 text-danger")}>{error}</p>
        )}
      </div>
    </Modal>
  );
}
