import { useEffect, useId, useRef, useState, type FormEvent } from "react";
import { Icon, type IconName } from "../components/Icon";
import { cn } from "../components/ui";
import { AuthService } from "../lib/auth";
import { SettingsService } from "../mygo";
import { useI18nStore, useT, type Lang } from "../lib/i18n";

const RESET_COMMAND = "skate serve --reset-password";

function BrandMark({ className = "size-10" }: { className?: string }) {
  return (
    <span
      className={cn(
        "grid shrink-0 place-items-center rounded-2xl bg-gradient-to-br from-accent to-cyan text-white shadow-[0_10px_28px_-10px_var(--color-accent)]",
        className,
      )}
    >
      <svg viewBox="0 0 24 24" className="size-[55%]" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round">
        <path d="M4 16c3-1 5-5 8-5s5 4 8 3" />
        <path d="M4 9c3-1 5-5 8-5s5 4 8 3" opacity=".55" />
      </svg>
    </span>
  );
}

function PasswordInput({
  label,
  value,
  onChange,
  placeholder,
  autoComplete,
  autoFocus,
  disabled,
}: {
  label: string;
  value: string;
  onChange: (value: string) => void;
  placeholder?: string;
  autoComplete?: string;
  autoFocus?: boolean;
  disabled?: boolean;
}) {
  const id = useId();
  const [show, setShow] = useState(false);
  const { t } = useT();
  return (
    <div className="space-y-1.5">
      <label htmlFor={id} className="block text-[12px] font-medium text-muted">
        {label}
      </label>
      <div
        className={cn(
          "group relative flex items-center rounded-xl border border-line-strong bg-panel/80 transition-[border-color,box-shadow,background-color] duration-150",
          "focus-within:border-accent focus-within:bg-panel focus-within:shadow-[0_0_0_4px_var(--focus-ring)]",
          disabled && "opacity-60",
        )}
      >
        <Icon name="lock" className="pointer-events-none absolute left-3.5 size-4 text-faint" />
        <input
          id={id}
          type={show ? "text" : "password"}
          value={value}
          onChange={(e) => onChange(e.target.value)}
          placeholder={placeholder}
          autoComplete={autoComplete}
          autoFocus={autoFocus}
          disabled={disabled}
          spellCheck={false}
          className="h-11 w-full bg-transparent pr-11 pl-10 text-[14px] text-fg outline-none placeholder:text-faint"
        />
        <button
          type="button"
          tabIndex={-1}
          aria-label={show ? t("隐藏密码") : t("显示密码")}
          title={show ? t("隐藏密码") : t("显示密码")}
          onClick={() => setShow((s) => !s)}
          disabled={disabled}
          className="absolute right-2 grid size-8 place-items-center rounded-lg text-faint transition-colors hover:bg-panel-2 hover:text-fg"
        >
          <Icon name={show ? "eyeOff" : "eye"} className="size-4" />
        </button>
      </div>
    </div>
  );
}

function Requirement({ ok, label }: { ok: boolean; label: string }) {
  return (
    <span className={cn("inline-flex items-center gap-1 transition-colors", ok ? "text-ok" : "text-faint")}>
      <span
        className={cn(
          "grid size-3.5 place-items-center rounded-full border transition-colors",
          ok ? "border-ok/60 bg-ok/15" : "border-line-strong bg-transparent",
        )}
      >
        {ok && <Icon name="check" className="size-2.5" strokeWidth={2.6} />}
      </span>
      {label}
    </span>
  );
}

function LangToggle() {
  const { lang, setLang } = useT();
  const options: { id: Lang; label: string }[] = [
    { id: "zh", label: "中文" },
    { id: "en", label: "EN" },
  ];
  return (
    <div className="inline-flex items-center rounded-full border border-line bg-panel/70 p-0.5 backdrop-blur">
      {options.map((opt) => (
        <button
          key={opt.id}
          type="button"
          onClick={() => useI18nStore.getState().setLang(opt.id)}
          className={cn(
            "rounded-full px-2.5 py-1 text-[11px] font-medium transition-colors",
            lang === opt.id ? "bg-accent/12 text-accent" : "text-muted hover:text-fg",
          )}
          aria-pressed={lang === opt.id}
        >
          {opt.label}
        </button>
      ))}
    </div>
  );
}

const FEATURES: { icon: IconName; title: string; desc: string }[] = [
  {
    icon: "globe",
    title: "节点与订阅",
    desc: "多协议节点统一管理，订阅自动刷新、批量测速与选择。",
  },
  {
    icon: "route",
    title: "路由策略",
    desc: "可视化编辑分组与规则，随时测试每个域名会走哪条出口。",
  },
  {
    icon: "activity",
    title: "实时观测",
    desc: "流量速率、活动连接、抓包与响应改写，一屏掌控。",
  },
];

export function AuthPage({
  mode,
  onAuthenticated,
}: {
  mode: "setup" | "login";
  onAuthenticated: () => void;
}) {
  const { t, lang, setLang } = useT();
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [forgotOpen, setForgotOpen] = useState(false);
  const [copied, setCopied] = useState(false);
  const [langTouched, setLangTouched] = useState(false);
  const errorRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    if (error) errorRef.current?.scrollIntoView({ block: "nearest" });
  }, [error]);

  // Track explicit language switches so a chosen language survives login.
  useEffect(() => {
    const unsubscribe = useI18nStore.subscribe((state, prev) => {
      if (state.lang !== prev.lang) setLangTouched(true);
    });
    return unsubscribe;
  }, []);

  const passwordOk = password.trim().length >= 6;
  const matchOk = confirm.length > 0 && confirm === password;
  const canSubmit = mode === "setup" ? passwordOk && matchOk : password.length > 0;

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (busy) return;
    setError(null);
    if (mode === "setup") {
      if (!passwordOk) {
        setError(t("管理密码至少需要 6 位字符"));
        return;
      }
      if (!matchOk) {
        setError(t("两次输入的密码不一致"));
        return;
      }
    } else if (!password) {
      setError(t("请输入管理密码"));
      return;
    }
    setBusy(true);
    try {
      if (mode === "setup") {
        await AuthService.setup(password);
      } else {
        await AuthService.login(password);
      }
      if (langTouched) {
        await SettingsService.set("language", lang).catch(() => {});
      }
      onAuthenticated();
    } catch (err) {
      setError(err instanceof Error ? err.message : t("操作失败，请重试"));
      setPassword("");
      if (mode === "setup") setConfirm("");
    } finally {
      setBusy(false);
    }
  };

  const copyCommand = async () => {
    try {
      await navigator.clipboard.writeText(RESET_COMMAND);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1600);
    } catch {
      // Clipboard may be unavailable over plain HTTP; the command is visible.
    }
  };

  const isSetup = mode === "setup";

  return (
    <div className="relative flex h-dvh w-screen overflow-hidden bg-bg text-fg">
      <div aria-hidden className="pointer-events-none absolute inset-0 overflow-hidden">
        <div className="auth-orb auth-orb-a" />
        <div className="auth-orb auth-orb-b" />
        <div className="auth-grid absolute inset-0" />
      </div>

      <div className="relative z-10 mx-auto grid h-full w-full max-w-[1240px] lg:grid-cols-[1.05fr_0.95fr]">
        <aside className="hidden flex-col justify-between px-12 py-12 lg:flex xl:px-16">
          <div className="flex items-center gap-3">
            <BrandMark className="size-11" />
            <div>
              <div className="text-[20px] leading-tight font-semibold tracking-tight">skate</div>
              <div className="mt-0.5 text-[12px] text-faint">{t("本地代理控制台")}</div>
            </div>
          </div>

          <div className="max-w-[440px]">
            <span className="inline-flex items-center gap-1.5 rounded-full border border-accent/25 bg-accent/8 px-3 py-1 text-[11px] font-medium text-accent">
              <Icon name="shield" className="size-3.5" />
              {t("仅本地与服务端校验，凭据加密保存")}
            </span>
            <h1 className="mt-5 text-[34px] leading-[1.18] font-semibold tracking-tight text-fg">
              {t("把网络交给自己掌控")}
            </h1>
            <p className="mt-3 text-[14px] leading-relaxed text-muted">
              {t("代理、分流、抓包与改写，一个干净的控制台全部搞定。")}
            </p>

            <ul className="mt-9 space-y-5">
              {FEATURES.map((f) => (
                <li key={f.icon} className="flex items-start gap-3.5">
                  <span className="mt-0.5 grid size-9 shrink-0 place-items-center rounded-xl border border-line bg-panel/80 text-accent shadow-card">
                    <Icon name={f.icon} className="size-4" />
                  </span>
                  <div>
                    <div className="text-[13px] font-medium text-fg">{t(f.title)}</div>
                    <p className="mt-0.5 text-[12px] leading-relaxed text-muted">{t(f.desc)}</p>
                  </div>
                </li>
              ))}
            </ul>
          </div>

          <div className="flex items-center gap-2 text-[11px] text-faint">
            <span className="size-1.5 rounded-full bg-ok" />
            {t("Web 控制台")}
            <span className="text-line-strong">·</span>
            skate {t("本地优先")}
          </div>
        </aside>

        <main className="flex min-h-0 flex-col overflow-y-auto px-5 py-8 sm:px-10">
          <div className="flex items-center justify-between">
            <div className="flex items-center gap-2.5 lg:hidden">
              <BrandMark className="size-9" />
              <span className="text-[17px] font-semibold tracking-tight">skate</span>
            </div>
            <div className="ml-auto">
              <LangToggle />
            </div>
          </div>

          <div className="flex flex-1 items-center justify-center py-8">
            <div key={mode} className="animate-fade-up w-full max-w-[380px]">
              <div className="mb-8">
                <div className="grid size-11 place-items-center rounded-2xl border border-accent/25 bg-accent/10 text-accent">
                  <Icon name={isSetup ? "shield" : "lock"} className="size-5" />
                </div>
                <h2 className="mt-5 text-[24px] leading-tight font-semibold tracking-tight text-fg">
                  {isSetup ? t("设置管理密码") : t("欢迎回来")}
                </h2>
                <p className="mt-2 text-[13px] leading-relaxed text-muted">
                  {isSetup
                    ? t("首次使用 Web 控制台，请先设置一个管理密码。之后每次访问都需要用它登录。")
                    : t("请输入管理密码，登录后即可管理代理与路由。")}
                </p>
              </div>

              {error && (
                <div
                  ref={errorRef}
                  role="alert"
                  className="auth-shake mb-4 flex items-start gap-2.5 rounded-xl border border-danger/30 bg-danger/8 px-3.5 py-3 text-[12px] leading-relaxed text-danger"
                >
                  <Icon name="alert" className="mt-0.5 size-4 shrink-0" />
                  <span className="min-w-0 flex-1 break-words">{error}</span>
                </div>
              )}

              <form onSubmit={(e) => void submit(e)} className="space-y-4" noValidate>
                <PasswordInput
                  label={t("管理密码")}
                  value={password}
                  onChange={(v) => {
                    setPassword(v);
                    if (error) setError(null);
                  }}
                  placeholder={isSetup ? t("至少 6 位字符") : t("请输入管理密码")}
                  autoComplete={isSetup ? "new-password" : "current-password"}
                  autoFocus
                  disabled={busy}
                />
                {isSetup && (
                  <PasswordInput
                    label={t("确认密码")}
                    value={confirm}
                    onChange={(v) => {
                      setConfirm(v);
                      if (error) setError(null);
                    }}
                    placeholder={t("再次输入管理密码")}
                    autoComplete="new-password"
                    disabled={busy}
                  />
                )}

                {isSetup && (
                  <div className="flex flex-wrap items-center gap-x-4 gap-y-1.5 text-[11px]">
                    <Requirement ok={passwordOk} label={t("至少 6 位字符")} />
                    <Requirement ok={matchOk} label={t("两次输入一致")} />
                  </div>
                )}

                <button
                  type="submit"
                  disabled={busy || (isSetup && !canSubmit)}
                  className={cn(
                    "mt-1 inline-flex h-11 w-full items-center justify-center gap-2 rounded-xl bg-accent text-[14px] font-medium text-white",
                    "shadow-[0_10px_24px_-12px_var(--color-accent)] transition-[filter,transform,opacity] duration-150",
                    "hover:brightness-110 active:scale-[0.985] disabled:pointer-events-none disabled:opacity-50",
                    "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent/60 focus-visible:ring-offset-2 focus-visible:ring-offset-bg",
                  )}
                >
                  {busy && <span aria-hidden="true" className="size-4 animate-spin rounded-full border-2 border-white/30 border-t-white" />}
                  {busy
                    ? isSetup
                      ? t("设置中…")
                      : t("登录中…")
                    : isSetup
                      ? t("设置并登录")
                      : t("登录")}
                </button>
              </form>

              <div className="mt-6 border-t border-line pt-5">
                {isSetup ? (
                  <p className="text-[12px] leading-relaxed text-muted">
                    {t("忘记密码时，可在运行服务端的机器上执行以下命令重置，然后重新设置。")}
                  </p>
                ) : (
                  <button
                    type="button"
                    onClick={() => setForgotOpen((v) => !v)}
                    aria-expanded={forgotOpen}
                    className="inline-flex items-center gap-1 text-[12px] font-medium text-muted transition-colors hover:text-fg"
                  >
                    <Icon name="key" className="size-3.5" />
                    {t("忘记密码？")}
                    <Icon
                      name="chevronDown"
                      className={cn("size-3.5 transition-transform duration-200", forgotOpen && "rotate-180")}
                    />
                  </button>
                )}

                {(!isSetup ? forgotOpen : true) && (
                  <div className={cn(!isSetup && "animate-fade-up mt-3")}>
                    <p className="text-[12px] leading-relaxed text-muted">
                      {t("在运行 skate 服务端的机器上执行以下命令清除密码，重启服务后刷新本页即可重新设置。")}
                    </p>
                    <div className="mt-2.5 flex items-center gap-2 rounded-xl border border-line bg-panel/80 py-2 pr-2 pl-3">
                      <code className="min-w-0 flex-1 truncate font-mono text-[12px] text-fg">{RESET_COMMAND}</code>
                      <button
                        type="button"
                        onClick={() => void copyCommand()}
                        className="inline-flex h-7 shrink-0 items-center gap-1 rounded-lg border border-line bg-panel px-2 text-[11px] text-muted transition-colors hover:border-accent/40 hover:text-fg"
                      >
                        <Icon name={copied ? "check" : "copy"} className="size-3" />
                        {copied ? t("已复制") : t("复制")}
                      </button>
                    </div>
                  </div>
                )}
              </div>
            </div>
          </div>

          <div className="text-center text-[11px] text-faint lg:hidden">
            skate · {t("本地代理控制台")}
          </div>
        </main>
      </div>
    </div>
  );
}
