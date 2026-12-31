import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
  type RefObject,
} from "react";
import { createPortal } from "react-dom";
import { Icon } from "./Icon";
import { cn, inputCls } from "./ui";

/**
 * AnchoredPopover renders a portal panel next to an existing trigger element.
 * The trigger owns open state and accessibility attributes; this component
 * handles placement, outside-click dismissal, Escape, and position tracking.
 */
export function AnchoredPopover({
  anchorRef,
  open,
  onClose,
  width = 300,
  align = "end",
  role = "dialog",
  ariaLabel,
  className,
  children,
}: {
  anchorRef: RefObject<HTMLElement | null>;
  open: boolean;
  onClose: () => void;
  width?: number;
  align?: "start" | "end";
  role?: "dialog" | "menu";
  ariaLabel: string;
  className?: string;
  children: ReactNode;
}) {
  const popRef = useRef<HTMLDivElement>(null);
  const onCloseRef = useRef(onClose);
  onCloseRef.current = onClose;
  const [pos, setPos] = useState({ left: 0, top: 0, originX: 0, originY: 0, ready: false });

  const update = useCallback(() => {
    const anchor = anchorRef.current;
    const el = popRef.current;
    if (!anchor || !el) return;
    const r = anchor.getBoundingClientRect();
    const pw = el.offsetWidth || width;
    const ph = el.offsetHeight;
    const vw = window.innerWidth;
    const vh = window.innerHeight;
    const margin = 8;
    const gap = 6;
    let left = align === "end" ? r.right - pw : r.left;
    left = Math.max(margin, Math.min(left, vw - pw - margin));
    const spaceBelow = vh - r.bottom - margin;
    const spaceAbove = r.top - margin;
    const placement = spaceBelow >= Math.min(ph, 220) || spaceBelow >= spaceAbove ? "bottom" : "top";
    let top = placement === "bottom" ? r.bottom + gap : r.top - gap - ph;
    top = Math.max(margin, Math.min(top, vh - ph - margin));
    const originX =
      align === "end"
        ? Math.max(0, Math.min(pw, r.right - left))
        : Math.max(0, Math.min(pw, r.left - left));
    const originY = placement === "bottom" ? 0 : ph;
    setPos({ left, top, originX, originY, ready: true });
  }, [anchorRef, width, align]);

  useLayoutEffect(() => {
    if (!open) {
      setPos((p) => (p.ready ? { ...p, ready: false } : p));
      return;
    }
    update();
    const el = popRef.current;
    if (!el || typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(update);
    observer.observe(el);
    return () => observer.disconnect();
  }, [open, update]);

  useEffect(() => {
    if (!open) return;
    const onPointer = (e: MouseEvent | TouchEvent) => {
      const t = e.target as globalThis.Node;
      if (popRef.current?.contains(t) || anchorRef.current?.contains(t)) return;
      onCloseRef.current();
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.stopPropagation();
        onCloseRef.current();
        anchorRef.current?.focus();
      }
    };
    document.addEventListener("mousedown", onPointer);
    document.addEventListener("touchstart", onPointer);
    document.addEventListener("keydown", onKey);
    window.addEventListener("resize", update);
    const onScroll = (e: Event) => {
      const t = e.target as globalThis.Node | null;
      if (t && (popRef.current?.contains(t) || anchorRef.current?.contains(t))) return;
      update();
    };
    window.addEventListener("scroll", onScroll, true);
    const timer = window.setTimeout(() => popRef.current?.focus(), 0);
    return () => {
      document.removeEventListener("mousedown", onPointer);
      document.removeEventListener("touchstart", onPointer);
      document.removeEventListener("keydown", onKey);
      window.removeEventListener("resize", update);
      window.removeEventListener("scroll", onScroll, true);
      window.clearTimeout(timer);
    };
  }, [open, update, anchorRef]);

  useEffect(() => {
    if (!open) return;
    let raf = 0;
    let last = "";
    const tick = () => {
      const anchor = anchorRef.current;
      if (anchor) {
        const r = anchor.getBoundingClientRect();
        const sig = `${r.left},${r.top},${r.right},${r.bottom}`;
        if (sig !== last) {
          last = sig;
          update();
        }
      }
      raf = window.requestAnimationFrame(tick);
    };
    raf = window.requestAnimationFrame(tick);
    return () => window.cancelAnimationFrame(raf);
  }, [open, anchorRef, update]);

  if (!open) return null;

  return createPortal(
    <div
      ref={popRef}
      tabIndex={-1}
      role={role}
      aria-label={ariaLabel}
      style={{
        left: pos.left,
        top: pos.top,
        width,
        maxWidth: "calc(100vw - 16px)",
        transformOrigin: `${pos.originX}px ${pos.originY}px`,
        visibility: pos.ready ? "visible" : "hidden",
      }}
      className={cn(
        "animate-pop-in fixed z-[70] overflow-hidden rounded-2xl border border-line-strong/80 bg-panel/95 shadow-pop outline-none backdrop-blur-xl",
        className,
      )}
    >
      {children}
    </div>,
    document.body,
  );
}

export interface PickerOption {
  id: string;
  name: string;
  meta?: ReactNode;
  /** Extra controls rendered beside the option; clicks do not select it. */
  actions?: ReactNode;
  sub?: string;
  keywords?: string;
  disabled?: boolean;
}

/**
 * A searchable picker rendered in a portal with fixed positioning. Because the
 * menu lives on document.body it is never clipped by, or painted underneath,
 * a sibling card (the bug with inline absolute dropdowns inside blurred cards).
 */
export function SearchPicker({
  trigger,
  triggerClassName,
  triggerTitle,
  ariaLabel,
  disabled,
  options,
  selectedId,
  onSelect,
  mode = "select",
  searchPlaceholder,
  emptyText,
  width = 320,
  searchThreshold = 5,
  popoverLabel,
  toolbar,
}: {
  trigger: ReactNode;
  triggerClassName?: string;
  triggerTitle?: string;
  ariaLabel: string;
  disabled?: boolean;
  options: PickerOption[];
  selectedId?: string;
  onSelect: (id: string) => void;
  mode?: "select" | "add";
  searchPlaceholder?: string;
  emptyText?: string;
  width?: number;
  searchThreshold?: number;
  popoverLabel?: string;
  /** Extra controls pinned below the search box, above the option list. */
  toolbar?: ReactNode;
}) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [active, setActive] = useState(0);
  const [pos, setPos] = useState({ left: 0, top: 0, originX: 0, originY: 0, ready: false });
  const anchorRef = useRef<HTMLButtonElement>(null);
  const popRef = useRef<HTMLDivElement>(null);
  const searchRef = useRef<HTMLInputElement>(null);

  const showSearch = options.length > searchThreshold || options.length > 8;
  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return options;
    return options.filter(
      (o) =>
        o.name.toLowerCase().includes(q) ||
        (o.sub ?? "").toLowerCase().includes(q) ||
        (o.keywords ?? "").toLowerCase().includes(q),
    );
  }, [options, query]);

  const update = useCallback(() => {
    const anchor = anchorRef.current;
    const el = popRef.current;
    if (!anchor || !el) return;
    const r = anchor.getBoundingClientRect();
    const pw = el.offsetWidth;
    const ph = el.offsetHeight;
    const vw = window.innerWidth;
    const vh = window.innerHeight;
    const margin = 8;
    const gap = 6;
    const left = Math.max(margin, Math.min(r.left, vw - pw - margin));
    const spaceBelow = vh - r.bottom - margin;
    const spaceAbove = r.top - margin;
    const placement = spaceBelow >= Math.min(ph, 240) || spaceBelow >= spaceAbove ? "bottom" : "top";
    let top = placement === "bottom" ? r.bottom + gap : r.top - gap - ph;
    top = Math.max(margin, Math.min(top, vh - ph - margin));
    const originX = Math.max(0, Math.min(pw, r.left + Math.min(r.width / 2, 72) - left));
    const originY = placement === "bottom" ? 0 : ph;
    setPos({ left, top, originX, originY, ready: true });
  }, []);

  useLayoutEffect(() => {
    if (!open) return;
    update();
  }, [open, update, filtered.length, showSearch]);

  useEffect(() => {
    if (!open) return;
    const onPointer = (e: MouseEvent | TouchEvent) => {
      const t = e.target as globalThis.Node;
      if (popRef.current?.contains(t) || anchorRef.current?.contains(t)) return;
      setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.stopPropagation();
        setOpen(false);
        anchorRef.current?.focus();
      }
    };
    const onScroll = (e: Event) => {
      const t = e.target as globalThis.Node | null;
      if (t && (popRef.current?.contains(t) || anchorRef.current?.contains(t))) return;
      update();
    };
    document.addEventListener("mousedown", onPointer);
    document.addEventListener("touchstart", onPointer);
    document.addEventListener("keydown", onKey);
    window.addEventListener("resize", update);
    window.addEventListener("scroll", onScroll, true);
    return () => {
      document.removeEventListener("mousedown", onPointer);
      document.removeEventListener("touchstart", onPointer);
      document.removeEventListener("keydown", onKey);
      window.removeEventListener("resize", update);
      window.removeEventListener("scroll", onScroll, true);
    };
  }, [open, update]);

  useEffect(() => {
    if (!open) return;
    setQuery("");
    const selected = options.findIndex((o) => o.id === selectedId);
    setActive(selected >= 0 ? selected : 0);
    const timer = window.setTimeout(() => searchRef.current?.focus(), 0);
    return () => window.clearTimeout(timer);
    // Reset only when the menu opens.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);

  const choose = (id: string) => {
    setOpen(false);
    onSelect(id);
  };

  const onSearchKey = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      setActive((i) => Math.min(Math.max(0, filtered.length - 1), i + 1));
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      setActive((i) => Math.max(0, i - 1));
    } else if (e.key === "Enter") {
      e.preventDefault();
      const opt = filtered[active];
      if (opt && !opt.disabled) choose(opt.id);
    }
  };

  return (
    <>
      <button
        ref={anchorRef}
        type="button"
        disabled={disabled}
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-label={ariaLabel}
        title={triggerTitle}
        onClick={() => setOpen((o) => !o)}
        onKeyDown={(e) => {
          if (e.key === "ArrowDown" && !open) {
            e.preventDefault();
            setOpen(true);
          }
        }}
        className={triggerClassName}
      >
        {trigger}
      </button>
      {open &&
        createPortal(
          <div
            ref={popRef}
            role="listbox"
            aria-label={popoverLabel ?? ariaLabel}
            style={{
              left: pos.left,
              top: pos.top,
              width,
              transformOrigin: `${pos.originX}px ${pos.originY}px`,
              visibility: pos.ready ? "visible" : "hidden",
            }}
            className="animate-pop-in fixed z-[70] overflow-hidden rounded-2xl border border-line-strong/80 bg-panel/95 shadow-pop backdrop-blur-xl"
          >
            {showSearch && (
              <div className="border-b border-line p-2.5">
                <div className="relative">
                  <Icon
                    name="search"
                    className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-faint"
                  />
                  <input
                    ref={searchRef}
                    value={query}
                    onChange={(e) => {
                      setQuery(e.target.value);
                      setActive(0);
                    }}
                    onKeyDown={onSearchKey}
                    placeholder={searchPlaceholder}
                    aria-label={searchPlaceholder}
                    className={cn(inputCls, "h-8 py-0 pr-2 pl-8 text-[12px]")}
                  />
                </div>
              </div>
            )}
            {toolbar && (
              <div className="flex items-center gap-1.5 border-b border-line px-2 py-1.5">{toolbar}</div>
            )}
            <ul className="max-h-[min(320px,50dvh)] overflow-y-auto overscroll-contain p-1">
              {filtered.length === 0 ? (
                <li className="px-2 py-6 text-center text-[12px] text-muted">{emptyText}</li>
              ) : (
                filtered.map((o, i) => {
                  const selected = mode === "select" && o.id === selectedId;
                  const highlighted = i === active;
                  return (
                    <li key={o.id || "__empty"} role="option" aria-selected={selected}>
                      <div
                        onMouseEnter={() => setActive(i)}
                        className={cn(
                          "flex items-center gap-1 rounded-lg transition-colors",
                          highlighted ? "bg-panel-2/80" : "",
                        )}
                      >
                      <button
                        type="button"
                        disabled={o.disabled}
                        onClick={() => choose(o.id)}
                        className={cn(
                          "flex min-w-0 flex-1 items-center gap-2 rounded-lg px-2.5 py-1.5 text-left text-[12px] transition-colors disabled:pointer-events-none disabled:opacity-45",
                          "text-fg",
                        )}
                      >
                        {mode === "select" && (
                          <span
                            className={cn(
                              "grid size-4 shrink-0 place-items-center rounded-full border",
                              selected ? "border-solid bg-solid text-white" : "border-line-strong",
                            )}
                            aria-hidden="true"
                          >
                            {selected && <Icon name="check" className="size-2.5" strokeWidth={3} />}
                          </span>
                        )}
                        <span className="min-w-0 flex-1">
                          <span className="block truncate">{o.name}</span>
                          {o.sub && <span className="mt-0.5 block truncate font-mono text-[11px] text-faint">{o.sub}</span>}
                        </span>
                        {o.meta && <span className="flex shrink-0 items-center gap-1">{o.meta}</span>}
                        {mode === "add" && <Icon name="plus" className="size-3.5 shrink-0 text-faint" />}
                      </button>
                      {o.actions && (
                        <span
                          className="flex shrink-0 items-center gap-0.5 pr-1.5"
                          onClick={(e) => e.stopPropagation()}
                        >
                          {o.actions}
                        </span>
                      )}
                      </div>
                    </li>
                  );
                })
              )}
            </ul>
          </div>,
          document.body,
        )}
    </>
  );
}
