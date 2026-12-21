import { useEffect, useId, useRef, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { t } from "../lib/i18n";
import { Icon } from "./Icon";
import { cn } from "./ui";

let overlayCount = 0;

/** Keep the page behind an overlay from scrolling with the wheel or keyboard. */
export function lockPageScroll(): () => void {
  overlayCount += 1;
  document.documentElement.classList.add("overlay-open");
  return () => {
    overlayCount = Math.max(0, overlayCount - 1);
    if (overlayCount === 0) document.documentElement.classList.remove("overlay-open");
  };
}

const MODAL_SIZES = {
  sm: "max-w-md",
  md: "max-w-2xl",
  lg: "max-w-3xl",
  xl: "max-w-4xl",
} as const;

export type ModalSize = keyof typeof MODAL_SIZES;

export function Modal({
  title,
  onClose,
  children,
  footer,
  size = "md",
}: {
  title: string;
  onClose: () => void;
  children: ReactNode;
  footer?: ReactNode;
  size?: ModalSize;
}) {
  const dialogRef = useRef<HTMLDivElement>(null);
  const titleId = useId();
  // Keep the latest onClose in a ref: callers usually pass an inline arrow
  // function, so depending on it directly would re-run the focus effect on
  // every render and pull focus back out of the first input while typing.
  const onCloseRef = useRef(onClose);
  onCloseRef.current = onClose;

  useEffect(() => {
    const previous = document.activeElement as HTMLElement | null;
    const root = dialogRef.current;
    if (!root) return;
    const unlock = lockPageScroll();

    // Focus the first form control (or the dialog itself if there is none)
    // so typing can start immediately.
    const firstField = root.querySelector<HTMLElement>(
      'input:not([disabled]):not([type="hidden"]), textarea:not([disabled]), select:not([disabled])',
    );
    (firstField ?? root).focus();
    // Select any existing text so typing replaces it.
    if (firstField instanceof HTMLInputElement && firstField.value) {
      firstField.select();
    }

    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.stopPropagation();
        onCloseRef.current();
        return;
      }
      if (e.key !== "Tab") return;
      const focusable = Array.from(
        root.querySelectorAll<HTMLElement>(
          'button:not([disabled]), [href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])',
        ),
      ).filter((el) => el.offsetParent !== null);
      if (focusable.length === 0) {
        e.preventDefault();
        return;
      }
      const first = focusable[0]!;
      const last = focusable[focusable.length - 1]!;
      const active = document.activeElement;
      if (e.shiftKey && (active === first || active === root)) {
        e.preventDefault();
        last.focus();
      } else if (!e.shiftKey && active === last) {
        e.preventDefault();
        first.focus();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => {
      window.removeEventListener("keydown", onKey);
      unlock();
      previous?.focus?.();
    };
  }, []);

  return createPortal(
    <div
      className="animate-backdrop-in fixed inset-0 z-[60] flex items-center justify-center bg-black/45 p-3 backdrop-blur-[2px] sm:p-6"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div
        ref={dialogRef}
        tabIndex={-1}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        className={cn(
          "animate-modal-in flex max-h-[min(88dvh,880px)] w-full flex-col overflow-hidden rounded-2xl border border-line-strong bg-panel shadow-pop outline-none",
          MODAL_SIZES[size],
        )}
      >
        <header className="flex shrink-0 items-center justify-between gap-3 border-b border-line px-5 py-3.5">
          <h2 id={titleId} className="min-w-0 truncate text-[15px] font-semibold tracking-tight text-fg">
            {title}
          </h2>
          <button
            type="button"
            onClick={onClose}
            aria-label={t("关闭")}
            title={t("关闭")}
            className="grid size-7 shrink-0 place-items-center rounded-lg text-muted transition-colors hover:bg-panel-2 hover:text-fg"
          >
            <Icon name="x" className="size-4" />
          </button>
        </header>
        <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain px-5 py-4">{children}</div>
        {footer && (
          <footer className="flex shrink-0 flex-wrap items-center justify-end gap-2 border-t border-line bg-panel-2/40 px-5 py-3">
            {footer}
          </footer>
        )}
      </div>
    </div>,
    document.body,
  );
}
