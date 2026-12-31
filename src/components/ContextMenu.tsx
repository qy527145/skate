import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { cn } from "./ui";

export interface MenuAction {
  id: string;
  label: string;
  /** Optional secondary text shown right-aligned (shortcut or extra context). */
  hint?: string;
  icon?: ReactNode;
  danger?: boolean;
  disabled?: boolean;
  dividerBefore?: boolean;
  onSelect: () => void;
}

export interface MenuHeader {
  title: string;
  subtitle?: string;
}

/**
 * A floating menu positioned at the pointer (right-click) or an anchor
 * element. Rendered in a portal so it always paints above cards and modals.
 * Supports keyboard navigation: ArrowUp/ArrowDown, Home/End, Enter/Space,
 * Escape. Closes on outside pointer down, scroll and window resize.
 */
export function ContextMenu({
  x,
  y,
  actions,
  header,
  onClose,
  ariaLabel,
}: {
  x: number;
  y: number;
  actions: MenuAction[];
  header?: MenuHeader;
  onClose: () => void;
  ariaLabel?: string;
}) {
  const ref = useRef<HTMLDivElement>(null);
  const itemRefs = useRef<(HTMLButtonElement | null)[]>([]);
  const [pos, setPos] = useState({ x, y, ready: false });
  const [activeIdx, setActiveIdx] = useState(-1);

  const enabledIdx = actions.map((a, i) => (a.disabled ? -1 : i)).filter((i) => i >= 0);

  // Keep the menu inside the viewport.
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const rect = el.getBoundingClientRect();
    const maxX = window.innerWidth - rect.width - 8;
    const maxY = window.innerHeight - rect.height - 8;
    setPos({ x: Math.max(8, Math.min(x, maxX)), y: Math.max(8, Math.min(y, maxY)), ready: true });
  }, [x, y]);

  // Move keyboard focus into the menu so arrows/Enter work immediately.
  useEffect(() => {
    ref.current?.focus({ preventScroll: true });
  }, []);

  useEffect(() => {
    const onPointer = (e: MouseEvent | TouchEvent) => {
      if (ref.current && !ref.current.contains(e.target as globalThis.Node)) onClose();
    };
    document.addEventListener("mousedown", onPointer);
    document.addEventListener("touchstart", onPointer);
    window.addEventListener("scroll", onClose, true);
    window.addEventListener("resize", onClose);
    return () => {
      document.removeEventListener("mousedown", onPointer);
      document.removeEventListener("touchstart", onPointer);
      window.removeEventListener("scroll", onClose, true);
      window.removeEventListener("resize", onClose);
    };
  }, [onClose]);

  const step = (dir: 1 | -1) => {
    if (enabledIdx.length === 0) return;
    const cur = enabledIdx.indexOf(activeIdx);
    const next =
      cur < 0
        ? dir === 1
          ? 0
          : enabledIdx.length - 1
        : (cur + dir + enabledIdx.length) % enabledIdx.length;
    const idx = enabledIdx[next];
    if (idx === undefined) return;
    setActiveIdx(idx);
    itemRefs.current[idx]?.scrollIntoView({ block: "nearest" });
  };

  const onKeyDown = (e: React.KeyboardEvent<HTMLDivElement>) => {
    switch (e.key) {
      case "ArrowDown":
        e.preventDefault();
        step(1);
        break;
      case "ArrowUp":
        e.preventDefault();
        step(-1);
        break;
      case "Home": {
        e.preventDefault();
        const first = enabledIdx[0];
        if (first !== undefined) setActiveIdx(first);
        break;
      }
      case "End": {
        e.preventDefault();
        const last = enabledIdx[enabledIdx.length - 1];
        if (last !== undefined) setActiveIdx(last);
        break;
      }
      case "Enter":
      case " ": {
        const action = actions[activeIdx];
        if (action && !action.disabled) {
          e.preventDefault();
          onClose();
          action.onSelect();
        }
        break;
      }
      case "Escape":
        e.preventDefault();
        onClose();
        break;
      case "Tab":
        e.preventDefault();
        onClose();
        break;
    }
  };

  return createPortal(
    <div
      ref={ref}
      role="menu"
      tabIndex={-1}
      aria-label={ariaLabel}
      onKeyDown={onKeyDown}
      onContextMenu={(e) => e.preventDefault()}
      style={{ left: pos.x, top: pos.y, visibility: pos.ready ? "visible" : "hidden" }}
      className="animate-pop-in fixed z-[70] min-w-52 max-w-80 cursor-default overflow-hidden rounded-xl border border-line-strong/80 bg-panel/95 p-1.5 shadow-pop outline-none backdrop-blur-xl select-none"
    >
      {header && (
        <div className="px-2.5 pt-1.5 pb-2">
          <div className="truncate text-[12px] font-semibold text-fg">{header.title}</div>
          {header.subtitle && (
            <div className="mt-0.5 truncate font-mono text-[11px] text-faint">{header.subtitle}</div>
          )}
        </div>
      )}
      {actions.map((a, i) => (
        <div key={a.id}>
          {(a.dividerBefore || (i === 0 && header)) && <div className="my-1 h-px bg-line" />}
          <button
            ref={(el) => {
              itemRefs.current[i] = el;
            }}
            type="button"
            role="menuitem"
            disabled={a.disabled}
            tabIndex={-1}
            onMouseEnter={() => !a.disabled && setActiveIdx(i)}
            onMouseLeave={() => setActiveIdx((cur) => (cur === i ? -1 : cur))}
            onClick={() => {
              onClose();
              a.onSelect();
            }}
            className={cn(
              "flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-left text-[13px] transition-colors disabled:pointer-events-none disabled:opacity-40",
              a.danger
                ? activeIdx === i
                  ? "bg-danger/12 text-danger"
                  : "text-danger"
                : activeIdx === i
                  ? "bg-panel-2 text-fg"
                  : "text-fg",
            )}
          >
            {a.icon}
            <span className="min-w-0 flex-1 truncate">{a.label}</span>
            {a.hint && <span className="shrink-0 font-mono text-[11px] text-faint">{a.hint}</span>}
          </button>
        </div>
      ))}
    </div>,
    document.body,
  );
}
