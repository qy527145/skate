import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { Icon } from "./Icon";
import { Spinner, cn, inputCls } from "./ui";
import { t } from "../lib/i18n";

export interface NodePickerOption {
  id: string;
  name: string;
  meta?: ReactNode;
  disabled?: boolean;
}

/**
 * Searchable single-select picker used for switching nodes inside a proxy
 * group. The menu stays inside the component tree so callers can pass rich
 * row metadata such as latency badges.
 */
export function NodePicker({
  value,
  options,
  onChange,
  disabled,
  pending,
  placeholder,
  searchPlaceholder,
  emptyText,
  ariaLabel,
  className,
  menuClassName,
  triggerClassName,
  leadingDot = true,
}: {
  value: string;
  options: NodePickerOption[];
  onChange: (id: string) => void | Promise<void>;
  disabled?: boolean;
  pending?: string | null;
  placeholder?: string;
  searchPlaceholder?: string;
  emptyText?: string;
  ariaLabel?: string;
  className?: string;
  menuClassName?: string;
  triggerClassName?: string;
  leadingDot?: boolean;
}) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const rootRef = useRef<HTMLDivElement>(null);
  const current = options.find((o) => o.id === value);
  const busy = !!pending;

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return options;
    return options.filter((o) => o.name.toLowerCase().includes(q));
  }, [options, query]);

  useEffect(() => {
    if (!open) return;
    const onPointer = (e: MouseEvent | TouchEvent) => {
      if (rootRef.current && !rootRef.current.contains(e.target as globalThis.Node)) setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.stopPropagation();
        setOpen(false);
      }
    };
    document.addEventListener("mousedown", onPointer);
    document.addEventListener("touchstart", onPointer);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onPointer);
      document.removeEventListener("touchstart", onPointer);
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);

  useEffect(() => {
    if (!open) setQuery("");
  }, [open]);

  const choose = async (id: string) => {
    if (busy) return;
    if (id === value) {
      setOpen(false);
      return;
    }
    await onChange(id);
    setOpen(false);
  };

  return (
    <div ref={rootRef} className={cn("relative w-full", className)}>
      <button
        type="button"
        disabled={disabled || busy}
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-label={ariaLabel ?? placeholder ?? t("选择节点")}
        onClick={() => setOpen((o) => !o)}
        className={cn(
          "flex h-9 w-full min-w-0 items-center justify-between gap-2 rounded-lg border border-line-strong bg-bg/50 px-3 text-left text-[13px] text-fg outline-none transition-[border-color,box-shadow,background-color] duration-150 hover:border-accent/50 focus-visible:border-accent focus-visible:shadow-[0_0_0_3px_var(--focus-ring)] disabled:cursor-not-allowed disabled:opacity-50",
          open && "border-accent bg-bg shadow-[0_0_0_3px_var(--focus-ring)]",
          triggerClassName,
        )}
      >
        <span className="flex min-w-0 items-center gap-2">
          {leadingDot && <span className="size-1.5 shrink-0 rounded-full bg-accent" aria-hidden="true" />}
          <span className={cn("truncate", !current && "text-muted")}>
            {current ? current.name : (placeholder ?? t("请选择节点"))}
          </span>
        </span>
        <span className="flex shrink-0 items-center gap-1.5">
          {busy && <Spinner className="size-3" />}
          <Icon
            name="chevronDown"
            className={cn("size-3.5 text-muted transition-transform duration-150", open && "rotate-180")}
          />
        </span>
      </button>

      {open && (
        <div
          className={cn(
            "absolute right-0 z-40 mt-1.5 w-full min-w-[260px] max-w-[min(380px,calc(100vw-2rem))] overflow-hidden rounded-xl border border-line-strong bg-panel shadow-pop",
            menuClassName,
          )}
        >
          <div className="border-b border-line p-2">
            <div className="relative">
              <Icon
                name="search"
                className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-faint"
              />
              <input
                autoFocus
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder={searchPlaceholder ?? t("搜索节点…")}
                aria-label={searchPlaceholder ?? t("搜索节点…")}
                className={cn(inputCls, "h-8 py-0 pr-2 pl-8 text-[12px]")}
              />
            </div>
          </div>
          <ul role="listbox" className="max-h-64 overflow-y-auto p-1">
            {filtered.length === 0 ? (
              <li className="px-2 py-4 text-center text-[12px] text-muted">{emptyText ?? t("没有匹配的节点")}</li>
            ) : (
              filtered.map((o) => {
                const active = o.id === value;
                return (
                  <li key={o.id || "__empty"} role="option" aria-selected={active}>
                    <button
                      type="button"
                      disabled={o.disabled || busy}
                      onClick={() => void choose(o.id)}
                      className={cn(
                        "flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-left text-[12px] transition-colors disabled:opacity-45",
                        active ? "bg-accent/10 text-accent" : "text-fg hover:bg-panel-2",
                      )}
                    >
                      <span className="min-w-0 flex-1 truncate">{o.name}</span>
                      {o.meta && <span className="flex shrink-0 items-center">{o.meta}</span>}
                      {pending === o.id ? (
                        <Spinner className="size-3 shrink-0" />
                      ) : active ? (
                        <Icon name="check" className="size-3.5 shrink-0 text-accent" />
                      ) : null}
                    </button>
                  </li>
                );
              })
            )}
          </ul>
        </div>
      )}
    </div>
  );
}
