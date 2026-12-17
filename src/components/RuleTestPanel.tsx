import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  RuleTestService,
  type Action,
  type Candidate,
  type Exit,
  type Match,
  type Rule,
  type RuleTestResult,
  type Strategy,
  type Validation,
} from "../mygo";
import { ActionEditor, MatchEditor, inputCls, primaryBtnCls, smallBtnCls } from "./RuleEditors";
import { Modal } from "./Modal";
import { describeRule, localID } from "../lib/strategy";
import { errorMessage } from "../lib/format";

export type InsertPosition = "first" | "before" | "last";

export interface AddRulePayload {
  rule: Rule;
  position: InsertPosition;
  hitRuleIndex: number;
  copyBuiltin: boolean;
}

/** insertRuleAt returns a copy of s with rule inserted at the chosen position. */
export function insertRuleAt(s: Strategy, rule: Rule, position: InsertPosition, hitRuleIndex: number): Strategy {
  const rules = [...s.rules];
  const next: Rule = { ...rule, id: rule.id || localID("r") };
  if (position === "first") {
    rules.unshift(next);
  } else if (position === "last") {
    rules.push(next);
  } else {
    const at = hitRuleIndex >= 0 && hitRuleIndex <= rules.length ? hitRuleIndex : rules.length;
    rules.splice(at, 0, next);
  }
  return { ...s, rules };
}

const STATUS_META: Record<string, { label: string; cls: string }> = {
  match: { label: "命中", cls: "bg-emerald-500/15 text-emerald-700 dark:text-emerald-400" },
  miss: { label: "未命中", cls: "bg-panel-2 text-muted" },
  skipped: { label: "跳过", cls: "bg-amber-500/15 text-amber-700 dark:text-amber-400" },
};

function actionBadgeCls(type: string): string {
  if (type === "proxy") return "border-accent/40 bg-accent/10 text-accent";
  if (type === "reject") return "border-red-500/30 bg-red-500/10 text-red-600 dark:text-red-400";
  return "border-line bg-panel-2 text-muted";
}

function sourceLabel(source?: string): string {
  switch (source) {
    case "manual":
      return "手动选择";
    case "default":
      return "默认选中";
    case "first":
      return "组内第一个";
    case "auto":
      return "自动选择";
    default:
      return "";
  }
}

function ExitCard({ exit }: { exit: Exit }) {
  return (
    <div className="rounded-xl border border-line bg-panel-2/40 p-3">
      <div className="flex flex-wrap items-center gap-2">
        <span className="text-[12px] font-medium text-muted">最终出口</span>
        {exit.actionType === "proxy" ? (
          <>
            <span className="rounded border border-accent/40 bg-accent/10 px-1.5 py-0.5 text-[12px] font-medium text-accent">
              {exit.groupName || "代理组"}
            </span>
            {exit.nodeName ? (
              <span className="text-[13px] font-medium">→ {exit.nodeName}</span>
            ) : (
              <span className="text-[12px] text-muted">→ 运行时决定</span>
            )}
            {exit.nodeSource && (
              <span className="rounded bg-panel px-1.5 py-0.5 text-[11px] text-muted">{sourceLabel(exit.nodeSource)}</span>
            )}
          </>
        ) : (
          <span className={`rounded border px-1.5 py-0.5 text-[12px] font-medium ${actionBadgeCls(exit.actionType === "direct" ? "direct" : "reject")}`}>
            {exit.actionType === "direct" ? "直连" : exit.actionType === "reject" ? "拒绝" : "无法确定"}
          </span>
        )}
      </div>
      {exit.note && <p className="mt-1 text-[12px] text-muted">{exit.note}</p>}
      {exit.candidates && exit.candidates.length > 0 && (
        <div className="mt-2 flex flex-wrap gap-1.5">
          {exit.candidates.map((c: Candidate) => (
            <span
              key={c.nodeId}
              className={`inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[11px] ${
                c.nodeId === exit.nodeId ? "border-accent/50 bg-accent/10 text-fg" : "border-line bg-panel text-muted"
              }`}
            >
              {c.name}
              {c.hasDelay && c.delayMs ? <span className="font-mono">{c.delayMs}ms</span> : null}
              {c.alive === false && <span className="text-red-500">不可用</span>}
            </span>
          ))}
        </div>
      )}
    </div>
  );
}

function ChainView({ result }: { result: RuleTestResult }) {
  const ev = result.evaluation;
  return (
    <div className="space-y-2">
      <div className="max-h-80 space-y-1 overflow-y-auto pr-1">
        {ev.steps.map((step, i) => {
          const meta = STATUS_META[step.status] ?? STATUS_META.miss!;
          const hit = step.status === "match";
          return (
            <div
              key={`${step.ruleId}-${i}`}
              className={`flex items-start gap-2 rounded-lg border px-2.5 py-2 ${
                hit ? "border-accent/50 bg-accent/5" : "border-line bg-panel"
              }`}
            >
              <span className="mt-0.5 grid size-5 shrink-0 place-items-center rounded-full bg-panel-2 text-[11px] font-medium text-muted">
                {step.index + 1}
              </span>
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-1.5">
                  <span className="text-[13px]">{step.summary}</span>
                  <span className={`rounded-full px-1.5 py-0.5 text-[10px] font-medium ${meta.cls}`}>{meta.label}</span>
                </div>
                {step.detail && <p className="mt-0.5 text-[11px] text-muted">{step.detail}</p>}
              </div>
              <span className={`shrink-0 rounded border px-1.5 py-0.5 text-[11px] ${actionBadgeCls(step.action.type)}`}>
                {step.actionText}
              </span>
            </div>
          );
        })}
        {ev.steps.length === 0 && (
          <p className="rounded-lg border border-dashed border-line px-3 py-3 text-[12px] text-muted">这个策略没有启用的规则。</p>
        )}
        {ev.usedFinal && (
          <div className="flex items-center gap-2 rounded-lg border border-line bg-panel px-2.5 py-2 text-[12px] text-muted">
            <span>未命中任何规则，使用默认出口</span>
            <span className={`ml-auto rounded border px-1.5 py-0.5 text-[11px] ${actionBadgeCls(ev.action.type)}`}>
              {ev.actionText}
            </span>
          </div>
        )}
      </div>
    </div>
  );
}

function AddRuleDrawer({
  open,
  onClose,
  input,
  network,
  resolve,
  strategy,
  strategyID,
  strategyName,
  builtin,
  baseResult,
  onAddRule,
}: {
  open: boolean;
  onClose: () => void;
  input: string;
  network: string;
  resolve: boolean;
  strategy: Strategy;
  strategyID: string;
  strategyName: string;
  builtin: boolean;
  baseResult: RuleTestResult;
  onAddRule: (payload: AddRulePayload) => Promise<string | null>;
}) {
  const [match, setMatch] = useState<Match | null>(null);
  const [action, setAction] = useState<Action>({ type: "direct" });
  const [position, setPosition] = useState<InsertPosition>("first");
  const [suggestError, setSuggestError] = useState<string | null>(null);
  const [preview, setPreview] = useState<RuleTestResult | null>(null);
  const [previewError, setPreviewError] = useState<string | null>(null);
  const [previewing, setPreviewing] = useState(false);
  const [saving, setSaving] = useState(false);
  const [saveError, setSaveError] = useState<string | null>(null);
  const previewSeq = useRef(0);

  const hitIndex = baseResult.evaluation.hitIndex;

  useEffect(() => {
    if (!open) return;
    setSuggestError(null);
    setPreview(null);
    setSaveError(null);
    setPosition(hitIndex >= 0 ? "before" : "first");
    setAction(
      strategy.groups.length > 0
        ? { type: "proxy", groupId: baseResult.evaluation.action.groupId || strategy.groups[0]?.id || "" }
        : { type: "direct" },
    );
    let cancelled = false;
    RuleTestService.suggest({ input, network })
      .then((sug) => {
        if (cancelled) return;
        setMatch(sug.match);
      })
      .catch((e) => {
        if (cancelled) return;
        setSuggestError(errorMessage(e));
        setMatch({ type: "domain_suffix", values: [] });
      });
    return () => {
      cancelled = true;
    };
    // Only re-run when the drawer opens for a new input.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, input, network]);

  const trialStrategy = useMemo(() => {
    if (!match) return null;
    const rule: Rule = { id: localID("r"), enabled: true, match, action };
    const built = insertRuleAt(strategy, rule, position, hitIndex);
    // Find the inserted rule's index in the trial strategy.
    const insertedIndex = built.rules.findIndex((r) => r.id === rule.id);
    return { strategy: built, rule, insertedIndex };
  }, [action, hitIndex, match, position, strategy]);

  useEffect(() => {
    if (!open || !trialStrategy) return;
    const seq = ++previewSeq.current;
    setPreviewing(true);
    setPreviewError(null);
    const timer = setTimeout(() => {
      RuleTestService.test({
        input,
        network,
        resolve,
        strategy: trialStrategy.strategy,
        strategyId: strategyID,
      })
        .then((res) => {
          if (seq !== previewSeq.current) return;
          setPreview(res);
        })
        .catch((e) => {
          if (seq !== previewSeq.current) return;
          setPreviewError(errorMessage(e));
          setPreview(null);
        })
        .finally(() => {
          if (seq === previewSeq.current) setPreviewing(false);
        });
    }, 250);
    return () => clearTimeout(timer);
  }, [open, trialStrategy, input, network, resolve, strategyID]);

  if (!open) return null;

  const canSave = !!match && !saving && !(action.type === "proxy" && strategy.groups.length === 0);

  const submit = async (copyBuiltin: boolean) => {
    if (!match) return;
    setSaving(true);
    setSaveError(null);
    try {
      const err = await onAddRule({
        rule: { id: localID("r"), enabled: true, match, action },
        position,
        hitRuleIndex: hitIndex,
        copyBuiltin,
      });
      if (!err) onClose();
      else setSaveError(err);
    } catch (e) {
      setSaveError(errorMessage(e));
    } finally {
      setSaving(false);
    }
  };

  const hitStep = baseResult.evaluation.steps.find((s) => s.index === hitIndex);
  const insertedHit =
    preview && trialStrategy && preview.evaluation.hitIndex === trialStrategy.insertedIndex;

  return (
    <Modal
      title="添加为规则"
      onClose={saving ? () => {} : onClose}
      footer={
        <>
          <button type="button" onClick={onClose} disabled={saving} className={smallBtnCls}>
            取消
          </button>
          {builtin && (
            <button
              type="button"
              disabled={!canSave}
              onClick={() => void submit(true)}
              className={smallBtnCls}
              title="复制为自定义策略，不影响内置策略"
            >
              复制为自定义策略并保存
            </button>
          )}
          <button type="button" disabled={!canSave} onClick={() => void submit(false)} className={primaryBtnCls}>
            {saving ? "保存中…" : builtin ? "保存并修改内置策略" : `保存到「${strategyName}」`}
          </button>
        </>
      }
    >
      <div className="space-y-4">
        {builtin && (
          <p className="rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-[12px] text-amber-700 dark:text-amber-400">
            当前是内置策略「{strategyName}」，直接保存会修改它（可随时在策略页恢复默认）；也可以复制为自定义策略后再保存。
          </p>
        )}
        {suggestError && (
          <p className="rounded-lg border border-red-500/30 bg-red-500/10 px-3 py-2 text-[12px] text-red-600 dark:text-red-400">
            无法根据输入生成建议：{suggestError}
          </p>
        )}

        <div>
          <div className="mb-1.5 text-[12px] font-medium text-muted">条件（已按输入预填，可修改）</div>
          {match ? (
            <MatchEditor match={match} onChange={setMatch} depth={0} />
          ) : (
            <p className="text-[12px] text-muted">正在生成建议…</p>
          )}
        </div>

        <div>
          <div className="mb-1.5 text-[12px] font-medium text-muted">动作</div>
          <ActionEditor action={action} groups={strategy.groups} allowReject onChange={setAction} />
        </div>

        <div>
          <div className="mb-1.5 text-[12px] font-medium text-muted">插入位置</div>
          <div className="flex flex-wrap gap-1.5">
            {(
              [
                ["first", "最前（优先匹配）"],
                ["before", hitStep ? `在命中规则 ${hitIndex + 1} 之前` : "在命中规则之前"],
                ["last", "最后（默认出口之前）"],
              ] as const
            ).map(([pos, label]) => {
              const disabled = pos === "before" && hitIndex < 0;
              return (
                <button
                  key={pos}
                  type="button"
                  disabled={disabled}
                  onClick={() => setPosition(pos)}
                  className={`rounded-lg border px-2.5 py-1 text-[12px] font-medium disabled:cursor-not-allowed disabled:opacity-40 ${
                    position === pos ? "border-accent bg-accent/10 text-accent" : "border-line bg-panel-2 text-muted"
                  }`}
                >
                  {label}
                </button>
              );
            })}
          </div>
          {hitIndex < 0 && (
            <p className="mt-1 text-[11px] text-muted">当前输入没有命中任何规则，只能插到最前或最后。</p>
          )}
        </div>

        <div className="rounded-xl border border-line bg-panel-2/40 p-3">
          <div className="mb-1.5 flex items-center gap-2 text-[12px] font-medium text-muted">
            应用后的测试结果
            {previewing && <span className="text-[11px] font-normal">计算中…</span>}
          </div>
          {previewError && (
            <p className="text-[12px] text-red-600 dark:text-red-400">{previewError}</p>
          )}
          {!preview && !previewError && <p className="text-[12px] text-muted">正在预览…</p>}
          {preview && trialStrategy && match && (
            <div className="space-y-2">
              <p className="text-[12px]">
                {insertedHit ? (
                  <>
                    命中新规则：<span className="font-medium">{describeRule(trialStrategy.rule, strategy.groups)}</span>
                  </>
                ) : preview.evaluation.usedFinal ? (
                  <>未命中新规则，仍使用默认出口</>
                ) : (
                  <>
                    仍被原有规则拦截：<span className="font-medium">{preview.evaluation.steps.find((s) => s.index === preview.evaluation.hitIndex)?.summary}</span>
                    （新规则排在它后面）
                  </>
                )}
              </p>
              <ExitCard exit={preview.exit} />
              <details className="text-[12px]">
                <summary className="cursor-pointer text-muted">查看完整规则链</summary>
                <div className="mt-2">
                  <ChainView result={preview} />
                </div>
              </details>
            </div>
          )}
        </div>

        {saveError && (
          <p className="rounded-lg border border-red-500/30 bg-red-500/10 px-3 py-2 text-[12px] text-red-600 dark:text-red-400">
            {saveError}
          </p>
        )}
      </div>
    </Modal>
  );
}

export function RuleTestPanel({
  strategy,
  strategyID,
  strategyName,
  builtin,
  validation,
  onAddRule,
}: {
  strategy: Strategy;
  strategyID: string;
  strategyName: string;
  builtin: boolean;
  validation: Validation | null;
  onAddRule: (payload: AddRulePayload) => Promise<string | null>;
}) {
  const [input, setInput] = useState("");
  const [network, setNetwork] = useState("tcp");
  const [resolve, setResolve] = useState(false);
  const [testing, setTesting] = useState(false);
  const [result, setResult] = useState<RuleTestResult | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [drawerOpen, setDrawerOpen] = useState(false);
  const seq = useRef(0);
  const lastQuery = useRef<{ input: string; network: string; resolve: boolean } | null>(null);
  const strategyKey = useMemo(() => JSON.stringify(strategy), [strategy]);

  const runTest = useCallback(
    async (opts?: { input?: string; network?: string; resolve?: boolean; silent?: boolean }) => {
      const q = {
        input: (opts?.input ?? input).trim(),
        network: opts?.network ?? network,
        resolve: opts?.resolve ?? resolve,
      };
      if (!q.input) {
        setResult(null);
        setError(null);
        setDrawerOpen(false);
        return;
      }
      const id = ++seq.current;
      lastQuery.current = q;
      if (!opts?.silent) setTesting(true);
      setError(null);
      try {
        const res = await RuleTestService.test({
          input: q.input,
          network: q.network,
          resolve: q.resolve,
          strategy,
          strategyId: strategyID,
        });
        if (id !== seq.current) return;
        setResult(res);
      } catch (e) {
        if (id !== seq.current) return;
        setResult(null);
        setError(errorMessage(e));
      } finally {
        if (id === seq.current) setTesting(false);
      }
    },
    [input, network, resolve, strategy, strategyID],
  );

  // Re-run the current test when the draft strategy changes so the chain
  // reflects unsaved edits.
  useEffect(() => {
    if (!lastQuery.current) return;
    const timer = setTimeout(() => {
      void runTest({ ...lastQuery.current!, silent: true });
    }, 450);
    return () => clearTimeout(timer);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [strategyKey, strategyID]);

  const testDisabled = testing || input.trim() === "";

  return (
    <section className="rounded-[var(--radius-card)] border border-line bg-panel p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h2 className="text-[15px] font-semibold">规则测试</h2>
          <p className="mt-0.5 text-[12px] text-muted">
            输入域名、网址、IP 或 IP:端口，查看当前编辑中的策略如何匹配、最终走哪个出口。
          </p>
        </div>
        <span className="rounded bg-panel-2 px-2 py-0.5 text-[11px] text-muted">
          {result?.running ? "已结合运行中的内核" : "离线测试"}
        </span>
      </div>

      <form
        className="mt-3 flex flex-wrap items-center gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          if (!testDisabled) void runTest();
        }}
      >
        <input
          value={input}
          onChange={(e) => setInput(e.target.value)}
          placeholder="例如 example.com、https://a.example.com:8443/path、1.2.3.4:443"
          aria-label="规则测试输入"
          className={`${inputCls} min-w-64 flex-1 font-mono text-[12px]`}
        />
        <select
          value={network}
          onChange={(e) => setNetwork(e.target.value)}
          aria-label="网络类型"
          className="rounded-lg border border-line bg-panel-2 px-2 py-1.5 text-[12px] outline-none focus:border-accent"
        >
          <option value="tcp">TCP</option>
          <option value="udp">UDP</option>
        </select>
        <label className="flex items-center gap-1.5 text-[12px] text-muted">
          <input
            type="checkbox"
            checked={resolve}
            onChange={(e) => setResolve(e.target.checked)}
            className="accent-[var(--color-accent)]"
          />
          解析域名后匹配 IP 规则
        </label>
        <button type="submit" disabled={testDisabled} className={primaryBtnCls}>
          {testing ? "测试中…" : "测试"}
        </button>
      </form>

      {error && (
        <p className="mt-3 rounded-lg border border-red-500/30 bg-red-500/10 px-3 py-2 text-[12px] text-red-600 dark:text-red-400">
          {error}
        </p>
      )}

      {result && (
        <div className="mt-3 space-y-3">
          <div className="flex flex-wrap items-center gap-1.5 text-[12px]">
            <span className="rounded bg-panel-2 px-2 py-0.5">
              主机 <span className="font-mono">{result.input.host}</span>
            </span>
            {result.input.port ? (
              <span className="rounded bg-panel-2 px-2 py-0.5">
                端口 <span className="font-mono">{result.input.port}</span>
              </span>
            ) : (
              <span className="rounded bg-panel-2 px-2 py-0.5 text-muted">端口未知</span>
            )}
            <span className="rounded bg-panel-2 px-2 py-0.5 uppercase">{result.input.network}</span>
            {result.input.ip && (
              <span className="rounded bg-panel-2 px-2 py-0.5">
                IP <span className="font-mono">{result.input.ip}</span>
                <span className="ml-1 text-muted">
                  （{result.input.ipFrom === "literal" ? "输入 IP" : "DNS 解析"}）
                </span>
              </span>
            )}
          </div>

          {result.resolved.source === "unresolved" && (
            <p className="text-[12px] text-muted">
              未解析域名：依赖 IP 的规则会显示为「跳过」。需要对比 IP 规则时可勾选上方“解析域名后匹配 IP 规则”。
            </p>
          )}
          {result.resolved.attempted && result.resolved.error && (
            <p className="rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-[12px] text-amber-700 dark:text-amber-400">
              域名解析失败：{result.resolved.error}。IP 类规则仍按「跳过」处理。
            </p>
          )}
          {result.resolved.source === "dns" && !result.resolved.error && (
            <p className="text-[12px] text-muted">
              已通过系统 DNS 解析为{" "}
              <span className="font-mono">{(result.resolved.ips ?? []).join(", ")}</span>
              （使用 {result.resolved.used} 匹配，耗时 {result.resolved.durationMs ?? 0}ms）
            </p>
          )}
          {result.evaluation.skippedIp && !result.input.ip && (
            <p className="text-[12px] text-amber-600 dark:text-amber-400">
              有 IP 相关规则因缺少 IP 被跳过，勾选“解析域名后匹配 IP 规则”可重新测试。
            </p>
          )}

          <ChainView result={result} />
          <ExitCard exit={result.exit} />

          <div className="flex flex-wrap items-center justify-between gap-2">
            <p className="text-[12px] text-muted">
              结果和预期不一致？把这次输入直接变成一条规则，放在合适的位置。
            </p>
            <button
              type="button"
              onClick={() => setDrawerOpen(true)}
              disabled={!!validation && validation.errors.some((e) => e.section === "general")}
              className={smallBtnCls}
            >
              结果不对？添加为规则
            </button>
          </div>

          <AddRuleDrawer
            open={drawerOpen}
            onClose={() => setDrawerOpen(false)}
            input={lastQuery.current?.input ?? input}
            network={lastQuery.current?.network ?? network}
            resolve={lastQuery.current?.resolve ?? resolve}
            strategy={strategy}
            strategyID={strategyID}
            strategyName={strategyName}
            builtin={builtin}
            baseResult={result}
            onAddRule={async (payload) => {
              const err = await onAddRule(payload);
              if (!err) {
                setDrawerOpen(false);
                void runTest();
              }
              return err;
            }}
          />
        </div>
      )}
    </section>
  );
}
