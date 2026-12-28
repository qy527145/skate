import { useRef, useState, type ReactNode } from "react";
import { Icon, type IconName } from "./Icon";
import { AnchoredPopover } from "./Popover";
import { Spinner, cn } from "./ui";
import { useT } from "../lib/i18n";

export type CaptureMenuTone = "neutral" | "active" | "warn";

const TRIGGER_TONE: Record<CaptureMenuTone, string> = {
  neutral: "border-line/80 bg-panel-2/40 text-muted hover:border-accent/35 hover:bg-panel-2 hover:text-fg",
  active: "border-accent/45 bg-accent/10 text-accent hover:bg-accent/15",
  warn: "border-warn/40 bg-warn/10 text-warn hover:bg-warn/15",
};

const HEADER_TONE: Record<CaptureMenuTone, string> = {
  neutral: "border-line bg-panel-2 text-muted",
  active: "border-accent/35 bg-accent/10 text-accent",
  warn: "border-warn/35 bg-warn/10 text-warn",
};

export function CaptureMenu({
  tone,
  icon,
  busy,
  disabled,
  title,
  subtitle,
  ariaLabel,
  tooltip,
  label,
  children,
}: {
  tone: CaptureMenuTone;
  icon: IconName;
  busy?: boolean;
  disabled?: boolean;
  title: string;
  subtitle?: string;
  ariaLabel: string;
  tooltip?: string;
  label?: string;
  children: (close: () => void) => ReactNode;
}) {
  const { t } = useT();
  const [open, setOpen] = useState(false);
  const anchorRef = useRef<HTMLButtonElement>(null);
  const close = () => setOpen(false);

  return (
    <>
      <button
        ref={anchorRef}
        type="button"
        disabled={disabled}
        aria-haspopup="menu"
        aria-expanded={open}
        aria-label={ariaLabel}
        title={tooltip ?? ariaLabel}
        onClick={() => setOpen((o) => !o)}
        className={cn(
          "inline-flex h-7 shrink-0 items-center gap-1.5 rounded-lg border px-2 text-[12px] font-medium whitespace-nowrap transition-[background-color,border-color,color] duration-150 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent/60 focus-visible:ring-offset-2 focus-visible:ring-offset-bg disabled:cursor-not-allowed disabled:opacity-45",
          TRIGGER_TONE[tone],
        )}
      >
        {busy ? <Spinner className="size-3.5" /> : <Icon name={icon} className="size-3.5 shrink-0" />}
        <span className="hidden sm:inline">{label ?? t("抓包")}</span>
        <Icon
          name="chevronDown"
          className={cn("size-3 shrink-0 opacity-60 transition-transform duration-150", open && "rotate-180")}
        />
      </button>
      <AnchoredPopover
        anchorRef={anchorRef}
        open={open}
        onClose={close}
        width={304}
        align="end"
        role="menu"
        ariaLabel={ariaLabel}
      >
        <div className="p-1.5">
          <div className="flex items-start gap-2.5 px-2.5 pt-1.5 pb-2">
            <span
              className={cn(
                "mt-0.5 grid size-7 shrink-0 place-items-center rounded-lg border",
                HEADER_TONE[tone],
              )}
            >
              <Icon name={tone === "warn" ? "eyeOff" : icon} className="size-3.5" />
            </span>
            <div className="min-w-0">
              <div className="truncate text-[12px] font-semibold tracking-tight text-fg" title={title}>
                {title}
              </div>
              {subtitle && (
                <div className="mt-0.5 text-[11px] leading-relaxed text-muted">{subtitle}</div>
              )}
            </div>
          </div>
          <div className="mx-1 my-1 h-px bg-line" />
          {children(close)}
        </div>
      </AnchoredPopover>
    </>
  );
}

export function CaptureMenuItem({
  icon,
  label,
  hint,
  active,
  tone = "default",
  disabled,
  onClick,
}: {
  icon: IconName;
  label: string;
  hint?: string;
  active?: boolean;
  tone?: "default" | "warn";
  disabled?: boolean;
  onClick: () => void;
}) {
  return (
    <button
      type="button"
      role="menuitem"
      disabled={disabled}
      onClick={onClick}
      className={cn(
        "flex w-full items-start gap-2.5 rounded-lg px-2.5 py-2 text-left transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent/60 disabled:cursor-not-allowed disabled:opacity-45",
        active ? "bg-accent/8" : "hover:bg-panel-2",
      )}
    >
      <span
        className={cn(
          "mt-0.5 grid size-6 shrink-0 place-items-center rounded-md border",
          active
            ? "border-accent/35 bg-accent/10 text-accent"
            : tone === "warn"
              ? "border-warn/35 bg-warn/10 text-warn"
              : "border-line bg-panel-2/60 text-muted",
        )}
      >
        <Icon name={icon} className="size-3.5" />
      </span>
      <span className="min-w-0 flex-1">
        <span
          className={cn(
            "flex items-center gap-1.5 text-[12px] font-medium",
            active ? "text-accent" : tone === "warn" ? "text-warn" : "text-fg",
          )}
        >
          <span className="min-w-0 truncate">{label}</span>
          {active && <Icon name="check" className="size-3 shrink-0" strokeWidth={2.4} />}
        </span>
        {hint && (
          <span className="mt-0.5 block text-pretty text-[11px] leading-relaxed text-muted">{hint}</span>
        )}
      </span>
    </button>
  );
}

export function CaptureMenuDivider() {
  return <div className="mx-1 my-1 h-px bg-line" />;
}
