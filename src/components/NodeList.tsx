import { useMemo, useState, type ReactNode } from "react";
import { Icon } from "./Icon";
import { Spinner, cn, inputCls } from "./ui";
import { t } from "../lib/i18n";

export interface NodeListOption {
  id: string;
  name: string;
  meta?: ReactNode;
  disabled?: boolean;
}

/**
 * Inline single-select node list: clicking a row immediately selects it,
 * without a dropdown menu that can be clipped or hidden behind other cards.
 */
export function NodeList({
  value,
  options,
  onChange,
  disabled,
  pending,
  emptyText,
  searchPlaceholder,
  ariaLabel,
  searchThreshold = 8,
  maxHeightClassName = "max-h-56",
  className,
}: {
  value: string;
  options: NodeListOption[];
  onChange: (id: string) => void | Promise<void>;
  disabled?: boolean;
  pending?: string | null;
  emptyText?: string;
  searchPlaceholder?: string;
  ariaLabel?: string;
  searchThreshold?: number;
  maxHeightClassName?: string;
  className?: string;
}) {
  const [query, setQuery] = useState("");
  const showSearch = options.length > searchThreshold;
  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return options;
    return options.filter((o) => o.name.toLowerCase().includes(q));
  }, [options, query]);

  return (
    <div className={cn("min-w-0", className)}>
      {showSearch && (
        <div className="relative mb-2">
          <Icon
            name="search"
            className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-faint"
          />
          <input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={searchPlaceholder ?? t("搜索节点…")}
            aria-label={searchPlaceholder ?? t("搜索节点…")}
            className={cn(inputCls, "h-8 py-0 pr-2 pl-8 text-[12px]")}
          />
        </div>
      )}
      {filtered.length === 0 ? (
        <p className="rounded-lg border border-dashed border-line px-3 py-3 text-center text-[12px] text-muted">
          {emptyText ?? t("没有匹配的节点")}
        </p>
      ) : (
        <ul
          role="listbox"
          aria-label={ariaLabel}
          className={cn("space-y-1 overflow-y-auto pr-1", maxHeightClassName)}
        >
          {filtered.map((o) => {
            const active = o.id === value;
            const busy = pending === o.id;
            return (
              <li key={o.id || "__none"} role="option" aria-selected={active}>
                <button
                  type="button"
                  disabled={disabled || o.disabled || !!pending}
                  onClick={() => {
                    if (!active) void onChange(o.id);
                  }}
                  className={cn(
                    "flex w-full items-center gap-2 rounded-lg border px-2.5 py-1.5 text-left text-[12px] transition-colors disabled:cursor-not-allowed disabled:opacity-50",
                    active
                      ? "border-accent/45 bg-accent/10 text-accent"
                      : "border-line bg-bg/30 text-fg hover:border-accent/30 hover:bg-panel-2/60",
                  )}
                >
                  <span
                    className={cn(
                      "grid size-4 shrink-0 place-items-center rounded-full border",
                      active ? "border-accent bg-accent text-white" : "border-line-strong",
                    )}
                    aria-hidden="true"
                  >
                    {active && <Icon name="check" className="size-2.5" strokeWidth={3} />}
                  </span>
                  <span className="min-w-0 flex-1 truncate">{o.name}</span>
                  {o.meta && <span className="flex shrink-0 items-center gap-1">{o.meta}</span>}
                  {busy && <Spinner className="size-3 shrink-0" />}
                </button>
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}
