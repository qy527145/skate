import { useState, type ButtonHTMLAttributes, type ReactNode, type SelectHTMLAttributes } from "react";
import { Icon, type IconName } from "./Icon";

export function cn(...parts: Array<string | false | null | undefined>): string {
  return parts.filter(Boolean).join(" ");
}

export const inputCls =
  "w-full rounded-lg border border-line-strong bg-bg/70 px-3 py-[5px] text-[13px] leading-5 text-fg outline-none transition-[border-color,box-shadow,background-color] duration-150 placeholder:text-faint hover:border-line-strong hover:bg-bg focus:border-accent focus:bg-bg focus:shadow-[0_0_0_3px_var(--focus-ring)] disabled:cursor-not-allowed disabled:opacity-50";

export const btnBase =
  "inline-flex select-none items-center justify-center gap-1.5 whitespace-nowrap rounded-lg text-[13px] font-medium transition-[background-color,border-color,color,box-shadow,transform,filter,opacity] duration-150 ease-out active:scale-[0.98] disabled:pointer-events-none disabled:opacity-45 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent/60 focus-visible:ring-offset-2 focus-visible:ring-offset-bg";

const primaryBtnCore =
  "bg-solid text-white shadow-[0_1px_2px_rgba(0,0,0,0.18),inset_0_1px_0_rgba(255,255,255,0.18)] hover:brightness-110 active:brightness-95";
export const primaryBtnCls = cn(btnBase, "h-8 px-3.5", primaryBtnCore);
export const primarySmallBtnCls = cn(btnBase, "h-8 px-3", primaryBtnCore);
export const smallBtnCls = cn(
  btnBase,
  "h-8 px-3 border border-line-strong bg-panel text-fg shadow-[0_1px_1px_rgba(0,0,0,0.03)] hover:border-accent/40 hover:bg-panel-2 active:bg-panel-3",
);
export const ghostBtnCls = cn(btnBase, "h-8 px-2.5 text-muted hover:bg-panel-2 hover:text-fg");
export const dangerBtnCls = cn(
  btnBase,
  "h-8 px-3 border border-danger/30 bg-danger/8 text-danger hover:border-danger/50 hover:bg-danger/14",
);
export const smBtn = "h-7 px-2.5 text-[12px]";
export const iconBtnCls = cn(btnBase, "size-8 p-0 text-muted hover:bg-panel-2 hover:text-fg");

export function IconButton({
  icon,
  label,
  onClick,
  disabled,
  tone = "default",
  size = "md",
  className,
}: {
  icon: IconName;
  label: string;
  onClick?: (e: React.MouseEvent<HTMLButtonElement>) => void;
  disabled?: boolean;
  tone?: "default" | "danger";
  size?: "sm" | "md";
  className?: string;
}) {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      disabled={disabled}
      onClick={onClick}
      className={cn(
        iconBtnCls,
        size === "sm" && "size-7",
        tone === "danger" && "hover:bg-danger/10 hover:text-danger",
        className,
      )}
    >
      <Icon name={icon} className={size === "sm" ? "size-3.5" : "size-4"} />
    </button>
  );
}

export type Tone = "neutral" | "accent" | "cyan" | "ok" | "warn" | "danger";

const TONE_BADGE: Record<Tone, string> = {
  neutral: "border-line bg-panel-2/80 text-muted",
  accent: "border-accent/25 bg-accent/10 text-accent",
  cyan: "border-cyan/25 bg-cyan/10 text-cyan",
  ok: "border-ok/25 bg-ok/10 text-ok",
  warn: "border-warn/25 bg-warn/10 text-warn",
  danger: "border-danger/25 bg-danger/10 text-danger",
};

export function Badge({
  tone = "neutral",
  dot,
  title,
  children,
  className,
}: {
  tone?: Tone;
  dot?: boolean;
  title?: string;
  children: ReactNode;
  className?: string;
}) {
  return (
    <span
      title={title}
      className={cn(
        "inline-flex items-center gap-1 whitespace-nowrap rounded-full border px-2 py-0.5 text-[11px] leading-[1.35] font-medium",
        TONE_BADGE[tone],
        className,
      )}
    >
      {dot && <span className="size-1.5 rounded-full bg-current" />}
      {children}
    </span>
  );
}

const TONE_ALERT: Record<"danger" | "ok" | "warn" | "info", string> = {
  danger: "border-danger/25 bg-danger/8 text-danger",
  ok: "border-ok/25 bg-ok/8 text-ok",
  warn: "border-warn/25 bg-warn/8 text-warn",
  info: "border-accent/25 bg-accent/8 text-accent",
};

export function Alert({
  tone,
  children,
  onDismiss,
  dismissLabel,
}: {
  tone: "danger" | "ok" | "warn" | "info";
  children: ReactNode;
  onDismiss?: () => void;
  dismissLabel?: string;
}) {
  const icon: IconName = tone === "ok" ? "check" : tone === "warn" ? "alert" : tone === "info" ? "info" : "alert";
  return (
    <div
      role={tone === "danger" ? "alert" : "status"}
      className={cn(
        "animate-fade-up flex items-start gap-2.5 rounded-xl border px-3.5 py-2.5 text-[13px] leading-relaxed shadow-[inset_0_1px_0_rgba(255,255,255,0.04)]",
        TONE_ALERT[tone],
      )}
    >
      <Icon name={icon} className="mt-0.5 size-4 shrink-0" />
      <div className="min-w-0 flex-1 break-words">{children}</div>
      {onDismiss && (
        <button
          type="button"
          onClick={onDismiss}
          aria-label={dismissLabel}
          title={dismissLabel}
          className="-mr-1.5 grid size-6 shrink-0 place-items-center rounded-md opacity-70 transition-[opacity,background-color] hover:bg-current/10 hover:opacity-100"
        >
          <Icon name="x" className="size-3.5" />
        </button>
      )}
    </div>
  );
}

export function Select({
  className,
  children,
  ...props
}: SelectHTMLAttributes<HTMLSelectElement>) {
  return (
    <span className={cn("relative inline-flex", className)}>
      <select
        {...props}
        className="h-8 w-full cursor-pointer appearance-none rounded-lg border border-line-strong bg-bg/70 py-0 pr-8 pl-3 text-[13px] leading-5 text-fg outline-none transition-[border-color,box-shadow,background-color] duration-150 hover:bg-bg focus:border-accent focus:bg-bg focus:shadow-[0_0_0_3px_var(--focus-ring)] disabled:cursor-not-allowed disabled:opacity-50"
      >
        {children}
      </select>
      <Icon
        name="chevronDown"
        className="pointer-events-none absolute top-1/2 right-2.5 size-3.5 -translate-y-1/2 text-muted"
      />
    </span>
  );
}

export function PortInput({
  value,
  onChange,
  onCommit,
  disabled,
  ariaLabel,
  placeholder,
  className,
  prefix = "127.0.0.1:",
}: {
  value: string;
  onChange: (value: string) => void;
  onCommit?: () => void;
  disabled?: boolean;
  ariaLabel?: string;
  placeholder?: string;
  className?: string;
  prefix?: string;
}) {
  return (
    <div
      className={cn(
        "flex h-8 w-full min-w-0 items-center overflow-hidden rounded-lg border border-line-strong bg-bg/70 transition-[border-color,box-shadow,background-color] duration-150 focus-within:border-accent focus-within:bg-bg focus-within:shadow-[0_0_0_3px_var(--focus-ring)]",
        disabled && "opacity-50",
        className,
      )}
    >
      <span className="shrink-0 select-none pl-3 font-mono text-[11px] text-faint">{prefix}</span>
      <input
        value={value}
        disabled={disabled}
        inputMode="numeric"
        pattern="[0-9]*"
        autoComplete="off"
        spellCheck={false}
        aria-label={ariaLabel}
        placeholder={placeholder}
        onChange={(e) => onChange(e.target.value.replace(/[^0-9]/g, "").slice(0, 5))}
        onBlur={() => {
          if (!disabled) onCommit?.();
        }}
        onKeyDown={(e) => {
          if (e.key === "Enter" && !disabled) {
            e.preventDefault();
            onCommit?.();
            const form = e.currentTarget.closest("form");
            if (form) form.requestSubmit();
          }
        }}
        className="min-w-0 flex-1 bg-transparent py-0 pr-3 pl-1.5 font-mono text-[13px] leading-5 tabular-nums text-fg outline-none placeholder:text-faint disabled:cursor-not-allowed"
      />
    </div>
  );
}

export function Field({
  label,
  hint,
  children,
  className,
}: {
  label: string;
  hint?: string;
  children: ReactNode;
  className?: string;
}) {
  return (
    <label className={cn("block min-w-0", className)}>
      <span className="mb-1.5 block text-[12px] leading-4 font-medium text-muted">{label}</span>
      {children}
      {hint && <span className="mt-1.5 block text-[11px] leading-relaxed text-faint">{hint}</span>}
    </label>
  );
}

export function Segmented<T extends string>({
  value,
  options,
  onChange,
  className,
  ariaLabel,
  fill,
  size = "default",
}: {
  value: T;
  options: { id: T; label: ReactNode; disabled?: boolean }[];
  onChange: (v: T) => void;
  className?: string;
  ariaLabel?: string;
  fill?: boolean;
  size?: "default" | "sm";
}) {
  return (
    <div
      role="group"
      aria-label={ariaLabel}
      className={cn(
        "inline-flex flex-wrap items-center gap-0.5 rounded-xl border border-line bg-panel-2/70 p-0.5 shadow-[inset_0_1px_2px_rgba(0,0,0,0.04)]",
        className,
      )}
    >
      {options.map((o) => {
        const active = value === o.id;
        return (
          <button
            key={o.id}
            type="button"
            aria-pressed={active}
            disabled={o.disabled}
            onClick={() => onChange(o.id)}
            className={cn(
              "inline-flex items-center gap-1.5 rounded-[9px] font-medium whitespace-nowrap transition-[background-color,color,box-shadow] duration-150 disabled:cursor-not-allowed disabled:opacity-40",
              size === "sm" ? "h-6 px-2.5 text-[11.5px]" : "h-7 px-3 text-[12px]",
              fill && "flex-1 justify-center",
              active
                ? "bg-panel text-fg shadow-[0_1px_2px_rgba(0,0,0,0.14)] ring-1 ring-line-strong/70"
                : "text-muted hover:text-fg",
            )}
          >
            {o.label}
          </button>
        );
      })}
    </div>
  );
}

export function CopyButton({
  text,
  label,
  className,
}: {
  text: string;
  label: string;
  className?: string;
}) {
  const [copied, setCopied] = useState(false);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(text);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1500);
    } catch {
      // Clipboard unavailable.
    }
  };
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      onClick={() => void copy()}
      className={cn(iconBtnCls, "size-7", copied && "text-ok", className)}
    >
      <Icon name={copied ? "check" : "copy"} className="size-3.5" />
    </button>
  );
}

export function Spinner({ className }: { className?: string }) {
  return (
    <span
      aria-hidden="true"
      className={cn(
        "inline-block size-3.5 animate-spin rounded-full border-2 border-line-strong border-t-accent",
        className,
      )}
    />
  );
}

export function Skeleton({ className }: { className?: string }) {
  return <div aria-hidden="true" className={cn("skeleton-shimmer rounded-lg", className)} />;
}

export function ToggleRow({
  title,
  description,
  icon,
  children,
}: {
  title: string;
  description?: string;
  icon?: IconName;
  children: ReactNode;
}) {
  return (
    <div className="flex items-start justify-between gap-4 px-4 py-3.5 transition-colors hover:bg-panel-2/30">
      <div className="flex min-w-0 items-start gap-3">
        {icon && (
          <span className="mt-0.5 grid size-7 shrink-0 place-items-center rounded-lg border border-line bg-panel-2/70 text-muted">
            <Icon name={icon} className="size-3.5" />
          </span>
        )}
        <div className="min-w-0">
          <div className="text-[13px] font-medium text-fg">{title}</div>
          {description && <p className="mt-0.5 text-[11px] leading-relaxed text-muted">{description}</p>}
        </div>
      </div>
      <div className="shrink-0 pt-0.5">{children}</div>
    </div>
  );
}

export type { ButtonHTMLAttributes };
