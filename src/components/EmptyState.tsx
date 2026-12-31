import type { ReactNode } from "react";

export function EmptyState({
  icon,
  title,
  description,
  actions,
}: {
  icon?: ReactNode;
  title: string;
  description: string;
  actions?: ReactNode;
}) {
  return (
    <div className="flex flex-col items-center rounded-[var(--radius-card)] border border-dashed border-line bg-panel/40 px-6 py-12 text-center">
      <div className="mb-3.5 grid size-11 place-items-center rounded-xl border border-line bg-panel-2/60 text-accent">
        {icon ?? (
          <svg viewBox="0 0 24 24" className="size-5" fill="none" stroke="currentColor" strokeWidth="1.8">
            <path d="M12 5v14M5 12h14" strokeLinecap="round" />
          </svg>
        )}
      </div>
      <h2 className="text-[14px] font-semibold text-fg">{title}</h2>
      <p className="mt-1 max-w-sm text-[12.5px] leading-relaxed text-muted text-pretty">{description}</p>
      {actions && <div className="mt-4 flex flex-wrap justify-center gap-2">{actions}</div>}
    </div>
  );
}
