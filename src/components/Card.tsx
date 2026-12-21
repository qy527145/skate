import type { ReactNode } from "react";
import { cn } from "./ui";

export function Card({
  id,
  title,
  subtitle,
  icon,
  actions,
  children,
  className = "",
  bodyClassName = "",
}: {
  id?: string;
  title?: string;
  subtitle?: string;
  icon?: ReactNode;
  actions?: ReactNode;
  children: ReactNode;
  className?: string;
  bodyClassName?: string;
}) {
  const hasHeader = Boolean(title || subtitle || actions || icon);
  return (
    <section
      id={id}
      className={cn(
        "relative min-w-0 max-w-full scroll-mt-6 rounded-[var(--radius-card)] border border-line bg-panel shadow-card",
        className,
      )}
    >
      {hasHeader && (
        <header className="flex flex-wrap items-start gap-x-3 gap-y-2 px-5 pt-4">
          {icon && (
            <span className="mt-0.5 grid size-8 shrink-0 place-items-center rounded-lg border border-line bg-panel-2 text-muted">
              {icon}
            </span>
          )}
          <div className="min-w-0 flex-1 basis-48">
            {title && <h2 className="text-[14px] font-semibold tracking-tight text-fg text-balance">{title}</h2>}
            {subtitle && <p className="mt-0.5 text-[12px] leading-relaxed text-muted text-pretty">{subtitle}</p>}
          </div>
          {actions && <div className="ml-auto flex min-w-0 shrink-0 flex-wrap items-center justify-end gap-2">{actions}</div>}
        </header>
      )}
      <div className={cn("min-w-0", hasHeader ? "px-5 pt-4 pb-5" : "p-5", bodyClassName)}>{children}</div>
    </section>
  );
}

export function PageHeader({
  title,
  subtitle,
  icon,
  actions,
}: {
  title: string;
  subtitle?: string;
  icon?: ReactNode;
  actions?: ReactNode;
}) {
  return (
    <header className="mb-5 flex flex-wrap items-end justify-between gap-4">
      <div className="min-w-0">
        <h1 className="flex items-center gap-2.5 text-[21px] leading-tight font-semibold tracking-tight text-fg text-balance">
          {icon && (
            <span className="grid size-8 shrink-0 place-items-center rounded-xl border border-accent/25 bg-accent/10 text-accent">
              {icon}
            </span>
          )}
          {title}
        </h1>
        {subtitle && (
          <p className="mt-1.5 max-w-2xl text-[13px] leading-relaxed text-muted text-pretty">{subtitle}</p>
        )}
      </div>
      {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
    </header>
  );
}
